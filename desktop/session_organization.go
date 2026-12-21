package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

type SessionOrganizationWorkspace struct {
	Scope         string `json:"scope"`
	WorkspaceRoot string `json:"workspaceRoot,omitempty"`
}
type SessionOrganizationSnapshot struct {
	Revision           uint64         `json:"revision"`
	Applied            bool           `json:"applied"`
	ManualOrderEnabled bool           `json:"manualOrderEnabled"`
	Order              []string       `json:"order"`
	Groups             []desktopGroup `json:"groups"`
}
type SessionOrganizationMutation struct {
	Kind     string           `json:"kind"`
	Target   *SessionSelector `json:"target,omitempty"`
	Anchor   *SessionSelector `json:"anchor,omitempty"`
	Position string           `json:"position,omitempty"`
	GroupID  string           `json:"groupId,omitempty"`
	Title    string           `json:"title,omitempty"`
	// SortMode is the activity order the sidebar shows while no manual order exists.
	SortMode string `json:"sortMode,omitempty"`
}

func organizationSnapshot(o workspacestate.Organization, applied bool) SessionOrganizationSnapshot {
	groups := []desktopGroup{}
	for _, g := range o.Groups {
		groups = append(groups, desktopGroup{ID: g.ID, Title: g.Title, SessionKeys: append([]string{}, g.Members...)})
	}
	return SessionOrganizationSnapshot{Revision: o.Revision, Applied: applied, ManualOrderEnabled: o.ManualOrderEnabled, Order: append([]string{}, o.Order...), Groups: groups}
}

// Keep organization membership aligned with the current workspace registry.
func (a *App) ensureSessionOrganization(scope, root string) (string, workspacestate.Organization, error) {
	return a.ensureSessionOrganizationContext(a.bootContext(), scope, root)
}

func (a *App) ensureSessionOrganizationContext(ctx context.Context, scope, root string) (string, workspacestate.Organization, error) {
	scope, root, err := normalizeOrganizationTarget(scope, root)
	if err != nil {
		return "", workspacestate.Organization{}, err
	}
	id, err := a.resolveDesktopWorkspaceID(ctx, scope, root)
	if err != nil {
		return "", workspacestate.Organization{}, err
	}
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return "", workspacestate.Organization{}, err
	}
	w, exists := snapshot.Workspace(id)
	if !exists {
		id, err = a.ensureDesktopWorkspace(ctx, scope, root)
		if err != nil {
			return "", workspacestate.Organization{}, err
		}
		snapshot, err = a.workspaceRegistry().VerifySnapshot(ctx)
		if err != nil {
			return "", workspacestate.Organization{}, err
		}
		w, _ = snapshot.Workspace(id)
	}
	update := func(o *workspacestate.Organization) error {
		known := make(map[string]bool, len(o.Order))
		for _, key := range o.Order {
			known[key] = true
		}
		for _, sid := range w.SessionIDs {
			if err := ctx.Err(); err != nil {
				return err
			}
			key := workspacestate.SessionKey(sid)
			if !known[key] {
				o.Order = append(o.Order, key)
				known[key] = true
			}
		}
		return nil
	}
	if w.Organization != nil {
		// Workspace returned an isolated copy. The only possible change here
		// is appending previously unseen members.
		before := len(w.Organization.Order)
		if err := update(w.Organization); err != nil {
			return "", workspacestate.Organization{}, err
		}
		if len(w.Organization.Order) == before {
			return id, *w.Organization, nil
		}
	}
	o, _, err := a.workspaceRegistry().UpdateOrganization(ctx, id, nil, update)
	return id, o, err
}

func workspaceSourceAliases(state workspacestate.State, workspaceID string) map[string][]string {
	result := map[string][]string{}
	for topic, id := range state.Workspaces[workspaceID].TopicOwners(state.Presentation) {
		if id != "" {
			result[id] = []string{"topic\x00" + topic}
		}
	}
	return result
}

func sourceAliases(state workspacestate.State, workspaceID, sessionID string) []string {
	return append([]string{}, workspaceSourceAliases(state, workspaceID)[sessionID]...)
}

func (a *App) GetSessionOrganization(workspace SessionOrganizationWorkspace) (SessionOrganizationSnapshot, error) {
	_, o, err := a.ensureSessionOrganization(workspace.Scope, workspace.WorkspaceRoot)
	return organizationSnapshot(o, err == nil), err
}

func (a *App) UpdateSessionOrganization(workspace SessionOrganizationWorkspace, expectedRevision uint64, mutation SessionOrganizationMutation) (SessionOrganizationSnapshot, error) {
	// Group edits address either a group or one explicit source. Only moving
	// in a manual order needs the complete relative order of other sources.
	id, current, err := a.ensureSessionOrganization(workspace.Scope, workspace.WorkspaceRoot)
	if err != nil {
		return SessionOrganizationSnapshot{}, err
	}
	var shown []string
	if mutation.Kind == "move" && !current.ManualOrderEnabled {
		if shown, err = a.shownSessionOrder(workspace.Scope, workspace.WorkspaceRoot, mutation.SortMode); err != nil {
			return SessionOrganizationSnapshot{}, err
		}
	}
	resolved := []SessionTarget{}
	resolve := func(selector *SessionSelector) (string, error) {
		if selector == nil {
			return "", newSessionOperationError("target_not_found", "Select a session.")
		}
		target, e := a.resolveSessionTarget(*selector)
		if e != nil {
			return "", e
		}
		targetWorkspaceID, e := a.resolveDesktopWorkspaceID(a.bootContext(), target.Scope, target.WorkspaceRoot)
		if e != nil {
			return "", e
		}
		if targetWorkspaceID != id {
			return "", newSessionOperationError("target_changed", "The session moved to another workspace.")
		}
		var ref *session.SessionRef
		if target.SessionRef.SessionID != "" {
			ref = &target.SessionRef
		} else {
			return "", workspacestate.ErrMutationConflict
		}
		resolved = append(resolved, target)
		return projectNodeSessionKey(ProjectNode{Session: ref, SessionPath: target.SessionPath}), nil
	}
	key, anchor := "", ""
	if mutation.Kind == "move" || mutation.Kind == "set-group" {
		key, err = resolve(mutation.Target)
		if err != nil {
			return SessionOrganizationSnapshot{}, err
		}
	}
	if mutation.Kind == "move" {
		anchor, err = resolve(mutation.Anchor)
		if err != nil {
			return SessionOrganizationSnapshot{}, err
		}
	}
	o, applied, err := a.workspaceRegistry().UpdateOrganizationWithState(a.bootContext(), id, &expectedRevision, func(state *workspacestate.State, o *workspacestate.Organization) error {
		if mutation.Kind == "move" && !o.ManualOrderEnabled {
			seedManualOrder(o, shown)
		}
		return applyResolvedOrganizationMutation(state, id, o, resolved, mutation, key, anchor)
	})
	if err == nil && applied {
		a.emitProjectTreeMetadataChanged()
	}
	return organizationSnapshot(o, applied), err
}

// shownSessionOrder lists a workspace in the activity order the sidebar is
// showing, so the first manual move starts from what the user was looking at.
func (a *App) shownSessionOrder(scope, root, sortMode string) ([]string, error) {
	keys := []string{}
	req := ProjectTopicPageRequest{Scope: scope, WorkspaceRoot: root, Limit: 200, SortMode: sortMode}
	for {
		page, err := a.unifiedProjectTopics(req)
		a.ReleaseReadSnapshot(page.SnapshotID)
		if err != nil {
			return nil, err
		}
		for _, node := range page.Items {
			keys = append(keys, projectNodeSessionKey(node))
		}
		if page.NextCursor == "" {
			return keys, nil
		}
		if page.NextCursor == req.Cursor {
			return nil, fmt.Errorf("session order cursor did not advance")
		}
		req.Cursor = page.NextCursor
	}
}

// seedManualOrder replaces the attach order, which is oldest first and never
// what the sidebar showed, with the shown order. Unlisted keys keep their place
// after the listed ones.
func seedManualOrder(o *workspacestate.Organization, shown []string) {
	rank := make(map[string]int, len(shown))
	for i, key := range shown {
		if _, ok := rank[key]; !ok {
			rank[key] = i
		}
	}
	slices.SortStableFunc(o.Order, func(left, right string) int {
		l, lok := rank[left]
		r, rok := rank[right]
		switch {
		case lok && rok:
			return l - r
		case lok:
			return -1
		case rok:
			return 1
		}
		return 0
	})
}

// Run inside the registry transaction: resolution precedes the write lock, so
// source adoption and lifecycle changes must be checked again at commit time.
func applyResolvedOrganizationMutation(state *workspacestate.State, workspaceID string, o *workspacestate.Organization, resolved []SessionTarget, mutation SessionOrganizationMutation, key, anchor string) error {
	for _, target := range resolved {
		if target.SessionRef.SessionID == "" {
			return workspacestate.ErrMutationConflict
		}
		current := state.SessionStates[target.SessionRef.SessionID]
		if current.Lifecycle != workspacestate.Active || current.Generation != target.LifecycleGeneration || !slices.Contains(state.Workspaces[workspaceID].SessionIDs, target.SessionRef.SessionID) {
			return workspacestate.ErrMutationConflict
		}
	}
	if mutation.Kind == "set-group" && !slices.Contains(o.Order, key) {
		o.Order = append(o.Order, key)
	}
	return applyOrganizationMutation(o, mutation, key, anchor)
}

func applyOrganizationMutation(o *workspacestate.Organization, mutation SessionOrganizationMutation, key, anchor string) error {
	switch mutation.Kind {
	case "reset-order":
		// Keep the recorded order and groups; time sorting ignores ranks while disabled.
		o.ManualOrderEnabled = false
	case "move":
		if key == anchor {
			return nil
		}
		if !slices.Contains(o.Order, key) || !slices.Contains(o.Order, anchor) {
			return workspacestate.ErrMutationConflict
		}
		if mutation.Position != "before" && mutation.Position != "after" {
			return fmt.Errorf("invalid position")
		}
		o.Order = slices.DeleteFunc(o.Order, func(v string) bool { return v == key })
		i := slices.Index(o.Order, anchor)
		if i < 0 {
			return workspacestate.ErrMutationConflict
		}
		if mutation.Position == "after" {
			i++
		}
		o.Order = slices.Insert(o.Order, i, key)
		o.ManualOrderEnabled = true
	case "set-group":
		if !slices.Contains(o.Order, key) {
			return workspacestate.ErrMutationConflict
		}
		found := mutation.GroupID == ""
		for _, g := range o.Groups {
			found = found || g.ID == mutation.GroupID
		}
		if !found {
			return workspacestate.ErrMutationConflict
		}
		for i := range o.Groups {
			o.Groups[i].Members = slices.DeleteFunc(o.Groups[i].Members, func(v string) bool { return v == key })
			if o.Groups[i].ID == mutation.GroupID {
				o.Groups[i].Members = append(o.Groups[i].Members, key)
			}
		}
	case "create-group":
		if len(o.Groups) >= maxSessionGroups {
			return fmt.Errorf("group limit exceeded")
		}
		if err := validateSessionGroups([]desktopGroup{{ID: mutation.GroupID, Title: mutation.Title}}); err != nil {
			return err
		}
		if strings.TrimSpace(mutation.GroupID) == "" || strings.TrimSpace(mutation.Title) == "" {
			return fmt.Errorf("group id and title required")
		}
		for _, g := range o.Groups {
			if g.ID == mutation.GroupID {
				return workspacestate.ErrMutationConflict
			}
		}
		o.Groups = append(o.Groups, workspacestate.OrganizationGroup{ID: mutation.GroupID, Title: strings.TrimSpace(mutation.Title), Members: []string{}})
	case "rename-group", "delete-group":
		if mutation.Kind == "rename-group" {
			if err := validateSessionGroups([]desktopGroup{{ID: mutation.GroupID, Title: mutation.Title}}); err != nil {
				return err
			}
		}
		index := slices.IndexFunc(o.Groups, func(g workspacestate.OrganizationGroup) bool { return g.ID == mutation.GroupID })
		if index < 0 {
			return workspacestate.ErrMutationConflict
		}
		if mutation.Kind == "delete-group" {
			o.Groups = slices.Delete(o.Groups, index, index+1)
		} else {
			if strings.TrimSpace(mutation.Title) == "" {
				return fmt.Errorf("title required")
			}
			o.Groups[index].Title = strings.TrimSpace(mutation.Title)
		}
	default:
		return fmt.Errorf("unsupported organization mutation")
	}
	return nil
}
