package service

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// Both recovery and the sidebar resolve current session identities through
// their durable workspace registry.
func (a *App) unifiedProjectTopics(req ProjectTopicPageRequest) (ProjectTopicPage, error) {
	return a.readProjectTopicPage(req, a.desktopSessionService("").Query())
}

func (a *App) readProjectTopicPage(req ProjectTopicPageRequest, reader workspaceSessionInfoReader) (ProjectTopicPage, error) {
	ctx, finish, err := a.beginSessionListRead(req.RequestID)
	if err != nil {
		return ProjectTopicPage{}, err
	}
	defer finish()
	req.RequestID = ""
	scope, root, err := normalizeOrganizationTarget(req.Scope, req.WorkspaceRoot)
	if err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, err
	}
	req.Scope, req.WorkspaceRoot = scope, root
	identity := req
	identity.Cursor, identity.Limit = "", 0
	binding := snapshotBinding("project-topics", []any{identity, req.pinnedOnly})
	store := &a.desktopSessions.readSnapshots
	var first *readSnapshot
	if req.Cursor == "" {
		first, err = store.buildObserved(ctx, binding, func(ctx context.Context, snap *readSnapshot) error {
			page, validate, err := a.buildProjectTopics(ctx, req, reader)
			if err != nil {
				return err
			}
			snap.validate = validate
			for _, row := range page.Items {
				if err := store.reserve(snap, 512); err != nil {
					return err
				}
				if err := store.append(ctx, snap, row); err != nil {
					return err
				}
			}
			page.Items = nil
			snap.metadata, err = json.Marshal(page)
			return err
		})
		if err != nil {
			return ProjectTopicPage{Items: []ProjectNode{}}, err
		}
	}
	items := []ProjectNode{}
	next, id, expires, meta, err := store.page(ctx, binding, req.Cursor, first, req.Limit, func(b []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row ProjectNode
		if err := json.Unmarshal(b, &row); err != nil {
			return err
		}
		items = append(items, row)
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		if first != nil {
			a.ReleaseReadSnapshot(first.id)
		}
		return ProjectTopicPage{Items: []ProjectNode{}}, err
	}
	var out ProjectTopicPage
	if err := json.Unmarshal(meta, &out); err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, err
	}
	out.Items, out.NextCursor, out.SnapshotID, out.SnapshotExpiresAt = items, next, id, expires
	return out, nil
}

func (a *App) buildProjectTopics(ctx context.Context, req ProjectTopicPageRequest, reader workspaceSessionInfoReader) (ProjectTopicPage, func(context.Context) error, error) {
	scope, root := req.Scope, req.WorkspaceRoot
	workspaceID, _, err := a.ensureSessionOrganizationContext(ctx, scope, root)
	if err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, nil, err
	}
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, nil, err
	}
	state, ok := snapshot.WorkspaceProjection(workspaceID)
	if !ok {
		return ProjectTopicPage{Items: []ProjectNode{}}, nil, workspacestate.ErrWorkspaceNotFound
	}
	workspace := state.Workspaces[workspaceID]
	org := workspacestate.Organization{}
	if workspace.Organization != nil {
		org = *workspace.Organization
	}

	return a.materializeProjectTopics(ctx, req, reader, state, workspaceID, org, snapshot.ReadVersions())
}

// projectTopicsFromProjection materializes one workspace from a caller-owned
// registry snapshot. Building sidebar shells neither changes organization
// nor reloads the registry.
func (a *App) projectTopicsFromProjection(req ProjectTopicPageRequest, state workspacestate.State, workspaceID string, org workspacestate.Organization, snapshotVersions ...*workspacestate.ReadVersions) (ProjectTopicPage, error) {
	scope, root, err := normalizeOrganizationTarget(req.Scope, req.WorkspaceRoot)
	if err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, err
	}
	req.Scope, req.WorkspaceRoot = scope, root
	identity := req
	identity.Cursor, identity.Limit = "", 0
	binding := snapshotBinding("project-topics-projection", []any{identity, req.pinnedOnly, state.Generation, org.Revision})
	store := &a.desktopSessions.readSnapshots
	var first *readSnapshot
	if req.Cursor == "" {
		first, err = store.build(a.bootContext(), binding, func(ctx context.Context, snap *readSnapshot) error {
			versions := projectionReadVersions(state, snapshotVersions)
			page, validate, err := a.materializeProjectTopics(ctx, req, a.desktopSessionService("").Query(), state, workspaceID, org, versions)
			if err != nil {
				return err
			}
			snap.validate = validate
			for _, row := range page.Items {
				if err := store.reserve(snap, 512); err != nil {
					return err
				}
				if err := store.append(ctx, snap, row); err != nil {
					return err
				}
			}
			page.Items = nil
			snap.metadata, err = json.Marshal(page)
			return err
		})
		if err != nil {
			return ProjectTopicPage{Items: []ProjectNode{}}, err
		}
	}
	items := []ProjectNode{}
	next, id, expires, meta, err := store.page(a.bootContext(), binding, req.Cursor, first, req.Limit, func(b []byte) error {
		var row ProjectNode
		if err := json.Unmarshal(b, &row); err != nil {
			return err
		}
		items = append(items, row)
		return nil
	})
	if err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, err
	}
	var out ProjectTopicPage
	if err := json.Unmarshal(meta, &out); err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, err
	}
	out.Items, out.NextCursor, out.SnapshotID, out.SnapshotExpiresAt = items, next, id, expires
	return out, nil
}

func (a *App) materializeProjectTopics(ctx context.Context, req ProjectTopicPageRequest, reader workspaceSessionInfoReader, state workspacestate.State, workspaceID string, org workspacestate.Organization, versions *workspacestate.ReadVersions) (ProjectTopicPage, func(context.Context) error, error) {
	workspace := state.Workspaces[workspaceID]
	if err := applyOrganizationGroupFilter(&req, org); err != nil {
		return ProjectTopicPage{Items: []ProjectNode{}}, nil, err
	}
	filtered, complete, err := a.indexedWorkspaceTopics(ctx, req, reader, state, workspace, org)
	if err != nil {
		return ProjectTopicPage{}, nil, err
	}
	page := ProjectTopicPage{Items: filtered, Complete: complete, Revision: state.Generation}
	// Ordinary activity and organization edits do not revoke frozen reads.
	// Membership removal, lifecycle transitions and source adoption do.
	validate := a.workspaceReadFence(versions, workspace, filtered)
	return page, func(readCtx context.Context) error {
		current, err := a.workspaceRegistry().VerifySnapshot(readCtx)
		if err != nil {
			return err
		}
		return validate(current)
	}, nil
}

func desktopSessionTimeCutoff(filter string) int64 {
	value := strings.ToLower(strings.TrimSpace(filter))
	switch value {
	case "day":
		value = "24h"
	case "week", "7d":
		value = "168h"
	case "month", "30d":
		value = "720h"
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0
	}
	return time.Now().Add(-duration).UnixMilli()
}

func projectTopicTimeCutoff(req ProjectTopicPageRequest) int64 {
	if req.timeCutoff > 0 {
		return req.timeCutoff
	}
	return desktopSessionTimeCutoff(req.TimeFilter)
}

func (a *App) unifiedProjectRevision(catalogRevision uint64) uint64 {
	state, err := a.workspaceRegistry().LoadProjection(a.bootContext())
	if err != nil {
		return catalogRevision
	}
	return catalogRevision + state.Generation
}

func (a *App) updateCanonicalTopicPresentation(topicID string, title *string, pinned *bool) (bool, error) {
	state, err := a.workspaceRegistry().LoadProjection(a.bootContext())
	if err != nil {
		return false, err
	}
	ids := []string{}
	for _, workspace := range state.Workspaces {
		for _, id := range workspace.SessionIDs {
			if state.Presentation[id].TopicID == topicID || "canonical-"+id == topicID {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	if title != nil {
		for _, id := range ids {
			ref := session.SessionRef{HostID: localDesktopHostID, SessionID: id}
			if err := a.desktopSessionService("").SetTitle(a.bootContext(), ref, *title); err != nil {
				return true, err
			}
			a.publishCanonicalSessionTitle(ref, *title)
		}
	}
	if pinned != nil {
		if err := a.workspaceRegistry().UpdatePresentation(a.bootContext(), ids, nil, pinned); err != nil {
			return true, err
		}
		a.emitProjectTreeMetadataChanged()
	}
	return true, nil
}

func (a *App) mergeCanonicalWorkspaceShells(projects []ProjectNode) []ProjectNode {
	state, versions, err := a.workspaceRegistry().LoadProjectionWithVersions(a.bootContext())
	if err != nil {
		return projects
	}
	return a.mergeCanonicalWorkspaceShellsFromProjection(projects, state, versions)
}

func (a *App) mergeCanonicalWorkspaceShellsFromProjection(projects []ProjectNode, state workspacestate.State, snapshotVersions ...*workspacestate.ReadVersions) []ProjectNode {
	versions := projectionReadVersions(state, snapshotVersions)
	workspaceIndex := workspacestate.NewWorkspaceIndex(state)
	owner := func(scope, root string) (string, bool) {
		if scope != "project" {
			_, found := state.Workspaces[workspacestate.GlobalWorkspaceID]
			return workspacestate.GlobalWorkspaceID, found
		}
		id, found, err := workspaceIndex.Resolve(root)
		return id, found && err == nil
	}
	present := map[string]bool{}
	visible := make([]ProjectNode, 0, len(projects))
	for _, project := range projects {
		if teamManagedWorkspaceRoot(project.Root) {
			continue
		}
		scope := "project"
		if project.Kind == "global_folder" {
			scope = "global"
		}
		id, found := owner(scope, project.Root)
		if workspace, ok := state.Workspaces[id]; found && ok && !workspace.Visible {
			continue
		}
		if found {
			present[id] = true
		}
		visible = append(visible, project)
	}
	projects = visible
	for _, id := range state.WorkspaceIDs {
		workspace := state.Workspaces[id]
		if !workspace.Visible || present[id] || teamManagedWorkspaceRoot(workspace.Root) {
			continue
		}
		if id == workspacestate.GlobalWorkspaceID && !globalWorkspaceHasSessions(state) {
			continue
		}
		kind, key := "project", "project_"+workspace.Root
		if id == workspacestate.GlobalWorkspaceID {
			kind, key = "global_folder", "global_folder"
		}
		projects = append(projects, ProjectNode{Key: key, Kind: kind, Root: workspace.Root, Label: workspace.Title, Children: []ProjectNode{}})
	}
	// Pinned shells must use the same canonical rows as ordinary pages. Legacy
	// shells otherwise overwrite the title/key on refresh and resurrect pins
	// for sessions whose registry lifecycle is already archived.
	for index := range projects {
		project := &projects[index]
		scope, root := "project", project.Root
		if project.Kind == "global_folder" {
			scope, root = "global", ""
		}
		req := ProjectTopicPageRequest{Scope: scope, WorkspaceRoot: root, Limit: 200, pinnedOnly: true}
		workspaceID, _ := owner(scope, root)

		pins := []ProjectNode{}
		snapshotID := ""
		for {
			page, err := a.projectTopicsFromProjection(req, state, workspaceID, workspacestate.Organization{}, versions)
			if err != nil {
				project.Health = "metadata_failed"
				break
			}
			if req.Cursor == "" {
				snapshotID = page.SnapshotID
			}
			unpinned := false
			for _, node := range page.Items {
				if node.Pinned {
					pins = append(pins, node)
				} else {
					unpinned = true
				}
			}
			if unpinned || page.NextCursor == "" {
				project.Children = pins
				break
			}
			req.Cursor = page.NextCursor
		}
		a.ReleaseReadSnapshot(snapshotID)
	}
	return projects
}

// Member sandboxes are implementation-owned workspaces, shown through Team
// navigation. User-selected project directories remain ordinary projects even
// when they also contain Team sessions.
func teamManagedWorkspaceRoot(root string) bool {
	if strings.TrimSpace(root) == "" {
		return false
	}
	base := filepath.Join(desktopTeamStore().Dir, "workspaces")
	rel, err := filepath.Rel(base, root)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// globalWorkspaceHasSessions decides whether the registry alone keeps Global
// in the sidebar. Global is never added by the user: every draft or session
// aimed at it marks it Visible, so Visible without a session is not a request.
func globalWorkspaceHasSessions(state workspacestate.State) bool {
	for _, sessionID := range state.Workspaces[workspacestate.GlobalWorkspaceID].SessionIDs {
		if lifecycle := state.SessionStates[sessionID].Lifecycle; lifecycle != workspacestate.Archived && lifecycle != workspacestate.Deleted {
			return true
		}
	}

	return false
}

func canonicalProjectSessionNode(service *session.Service, metadata workspacestate.SessionMetadata, info session.SessionInfo, title string) ProjectNode {
	workspace, presentation := metadata.Workspace, metadata.Presentation
	id := info.SessionID
	row := workspaceSessionRow(workspace.ID, id, info, true, false, service)
	ref := session.SessionRef{HostID: localDesktopHostID, SessionID: id}
	topicID := presentation.TopicID
	if topicID == "" {
		topicID = "canonical-" + id
	}
	kind := "topic"
	if workspace.ID == workspacestate.GlobalWorkspaceID {
		kind = "global_topic"
	}
	node := ProjectNode{
		Key: "canonical_" + id, Kind: kind, Label: title, Root: workspace.Root,
		TopicID: topicID, Session: &ref, SessionPath: sessionRoute(id), CanArchive: row.Health != "missing",
		Preview: row.Preview, Turns: row.Turns, TurnsState: row.MetadataStatus, Health: row.Health,
		CreatedAt: row.CreatedAt, LastActivityAt: row.UpdatedAt, ResultSequence: row.ResultSequence, Open: row.Running,
		Pinned: presentation.Pinned, SortOrder: metadata.ManualRank, Children: []ProjectNode{}, SessionOrigin: row.Origin,
		LifecycleGeneration: metadata.State.Generation,
	}
	if metadata.UniqueWorkspaceTopic {
		node.IdentityAliases = []string{"topic\x00" + presentation.TopicID}
	}
	if row.ParentSessionID != "" {
		node.ParentSession = &session.SessionRef{HostID: localDesktopHostID, SessionID: row.ParentSessionID}
	}
	return node
}
