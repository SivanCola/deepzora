package workspacestate

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
)

// ReadSnapshot is an immutable, coherent view of verified registry bytes. It
// owns its maps privately; retaining it never observes a later publication.
// Verification is O(file bytes); lookups on a retained snapshot are O(1).
type ReadSnapshot struct {
	state        State
	owners       map[string]sessionMembership
	conflicts    map[string]bool
	activeTopics map[string]int
	versions     *ReadVersions
}

type sessionMembership struct {
	workspaceID string
	manualRank  int
	uniqueTopic bool
}

// SessionMetadata deliberately excludes workspace members and organization:
// resolving one address must not copy a project's entire session list.
type SessionMetadata struct {
	Workspace         Workspace
	State             SessionState
	Presentation      Presentation
	Registered        bool
	OwnershipConflict bool
	SharedTopic       bool
	// Display aliases include archived members of this workspace. SharedTopic
	// concerns active owners across the host and has different semantics.
	UniqueWorkspaceTopic bool
	ManualRank           int
}

type snapshotVerification struct {
	done     chan struct{}
	snapshot *ReadSnapshot
	err      error
	readers  int // guarded by Store.verificationMu; includes the initiating reader
}

func (s *Store) publishSnapshotLocked(body []byte, state State) {
	r := &ReadSnapshot{state: state, owners: make(map[string]sessionMembership, len(state.SessionStates)), conflicts: make(map[string]bool), activeTopics: make(map[string]int), versions: NewReadVersions(state)}
	for key, workspace := range state.Workspaces {
		ranks := workspace.Organization.ManualRanks()
		topics := workspace.TopicOwners(state.Presentation)
		for _, id := range workspace.SessionIDs {
			if _, exists := r.owners[id]; exists {
				r.conflicts[id] = true
			}
			membership := sessionMembership{workspaceID: key, manualRank: -1}
			if ranks != nil {
				if rank, ok := ranks[SessionKey(id)]; ok {
					membership.manualRank = rank
				}
			}
			if topic := state.Presentation[id].TopicID; topic != "" {
				membership.uniqueTopic = topics[topic] == id
			}
			r.owners[id] = membership
		}
	}
	for id, p := range state.Presentation {
		if p.TopicID != "" && state.SessionStates[id].Lifecycle == Active {
			r.activeTopics[p.TopicID]++
		}
	}

	s.readBody = body
	s.readSnapshot.Store(r)
}

// VerifySnapshot checks actual current bytes, including legacy writers that
// preserve generation and timestamps. Execution/mutation admission must use
// this boundary, never PublishedSnapshot alone.
func (s *Store) VerifySnapshot(ctx context.Context) (*ReadSnapshot, error) {
	if s == nil || strings.TrimSpace(s.path) == "" || s.path == "." {
		return nil, errors.New("workspace state path is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.verificationMu.Lock()
	flight := s.verification
	leader := flight == nil
	if leader {
		flight = &snapshotVerification{done: make(chan struct{})}
		s.verification = flight
	}
	flight.readers++
	s.verificationMu.Unlock()
	if leader {
		// A registry read already in flight is shared by overlapping callers.
		// One caller's cancellation cannot poison another's validation. The
		// file read is finite; no task or model lifetime is owned here.
		s.mu.Lock()
		flight.err = s.verifySnapshotLocked(context.WithoutCancel(ctx))
		if flight.err == nil {
			flight.snapshot = s.readSnapshot.Load()
		}
		s.verificationMu.Lock()
		s.verification = nil
		close(flight.done)
		s.verificationMu.Unlock()
		s.mu.Unlock()
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-flight.done:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return flight.snapshot, flight.err
	}
}

// PublishedSnapshot returns the last successful verification for display only.
// It performs no I/O and can be stale after an external writer's change.
func (s *Store) PublishedSnapshot() *ReadSnapshot {
	if s == nil {
		return nil
	}
	return s.readSnapshot.Load()
}

func (r *ReadSnapshot) Generation() uint64 { return r.state.Generation }

// HasOwnershipConflicts keeps the history readers' fail-closed rule without
// rebuilding a host-wide session-to-workspace map for every search.
func (r *ReadSnapshot) HasOwnershipConflicts() bool { return len(r.conflicts) != 0 }

// SessionStates includes archived sessions even if they no longer have a
// workspace. Members is the narrower iterator for a workspace-scoped list.
func (r *ReadSnapshot) SessionStates() iter.Seq2[string, string] {
	return func(yield func(id, lifecycle string) bool) {
		for id, state := range r.state.SessionStates {
			if !yield(id, state.Lifecycle) {
				return
			}
		}
	}
}

func (r *ReadSnapshot) WorkspaceMetadata(id string) (Workspace, bool) {
	w, ok := r.state.Workspaces[id]
	w.SessionIDs, w.Organization, w.extra = nil, nil, nil
	w.FormerRoots = slices.Clone(w.FormerRoots)
	return w, ok
}

func (r *ReadSnapshot) Session(id string) SessionMetadata {
	status, registered := r.state.SessionStates[id]
	status.extra = nil
	p := r.state.Presentation[id]
	p.extra = nil
	owner := r.owners[id]
	w, _ := r.WorkspaceMetadata(owner.workspaceID)
	others := r.activeTopics[p.TopicID]
	if status.Lifecycle == Active && p.TopicID != "" {
		others--
	}
	return SessionMetadata{Workspace: w, State: status, Presentation: p, Registered: registered,
		OwnershipConflict: r.conflicts[id], UniqueWorkspaceTopic: owner.uniqueTopic, ManualRank: owner.manualRank,
		SharedTopic: p.TopicID != "" && others > 0}
}

// Workspaces exposes workspace metadata without copying unrelated member
// lists, presentation, organization or the operation journal.
func (r *ReadSnapshot) Workspaces() iter.Seq[Workspace] {
	return func(yield func(Workspace) bool) {
		for id := range r.state.Workspaces {
			workspace, _ := r.WorkspaceMetadata(id)
			if !yield(workspace) {
				return
			}
		}
	}
}

// Members visits only the requested workspace, in registry order. A caller
// can stop at a page boundary without retaining a mutable slice of the snapshot.
func (r *ReadSnapshot) Members(workspaceID string) iter.Seq2[string, string] {
	return func(yield func(id, lifecycle string) bool) {
		for _, id := range r.state.Workspaces[workspaceID].SessionIDs {
			if !yield(id, r.state.SessionStates[id].Lifecycle) {
				return
			}
		}
	}
}

// ResolveWorkspaceID checks physical aliases against this same publication.
func (r *ReadSnapshot) ResolveWorkspaceID(root string) (string, bool, error) {
	return ResolveWorkspaceID(r.state, root)
}

// Workspace copies a single workspace including its organization and members.
func (r *ReadSnapshot) Workspace(id string) (Workspace, bool) {
	w, ok := r.state.Workspaces[id]
	return cloneWorkspace(w), ok
}

// WorkspaceProjection copies only the rows used to render one project. The
// caller may filter and reorder this projection without changing the snapshot.
func (r *ReadSnapshot) WorkspaceProjection(id string) (State, bool) {
	w, ok := r.Workspace(id)
	if !ok {
		return State{}, false
	}
	state := State{
		Version: r.state.Version, Generation: r.state.Generation, Initialized: r.state.Initialized,
		WorkspaceIDs: []string{id}, Workspaces: map[string]Workspace{id: w},
		SessionStates: make(map[string]SessionState, len(w.SessionIDs)),
		Presentation:  make(map[string]Presentation, len(w.SessionIDs)),
	}
	for _, sid := range w.SessionIDs {
		status := r.state.SessionStates[sid]
		status.extra = nil
		state.SessionStates[sid] = status
		if presentation, ok := r.state.Presentation[sid]; ok {
			presentation.extra = nil
			state.Presentation[sid] = presentation
		}
	}
	return state, true
}
