package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/historycatalog"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/subagentpersist"
)

const (
	historySessionCatalog  = "sessions"
	historySubagentCatalog = "subagents"
)

// Search addresses include a catalog because a parent and a child can have the
// same opaque ID. Paths are private index keys, never a caller's read authority.
type historyCurrentSource struct {
	query                                                      *session.Query
	info                                                       session.SessionInfo
	catalog, parentID, scope, workspaceRoot, title, topicTitle string
	owner                                                      historySessionOwner
}

func (a *App) currentHistoryCatalogRoots() ([]historycatalog.Root, error) {
	query := a.desktopSessionService("").Query()
	child, err := query.Subagents()
	if err != nil {
		return nil, err
	}
	return []historycatalog.Root{historycatalog.CurrentRoot(query), historycatalog.CurrentRoot(child)}, nil
}

func historySearchScopeMatches(req HistorySearchRequest, scope, root string) bool {
	if req.Scope == "project" {
		return scope == "project" && sameProjectRoot(req.WorkspaceRoot, root)
	}
	if req.Scope == "global" {
		return scope == "global" || scope == "archive"
	}
	return req.WorkspaceRoot == "" || sameProjectRoot(req.WorkspaceRoot, root)
}

func (a *App) historyRegistrySnapshot(ctx context.Context) (*workspacestate.ReadSnapshot, error) {
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return nil, err
	}
	if snapshot.HasOwnershipConflicts() {
		return nil, errors.New("history: ambiguous session ownership")
	}
	return snapshot, nil
}

func (a *App) currentHistorySources(ctx context.Context, req HistorySearchRequest, admit func(historyCurrentSource) error) (map[string]historyCurrentSource, error) {
	snapshot, err := a.historyRegistrySnapshot(ctx)
	if err != nil {
		return nil, err
	}
	versions := snapshot.ReadVersions()
	query := a.desktopSessionService("").Query()
	entries, parents := map[string]historyCurrentSource{}, map[string]historyCurrentSource{}
	members := snapshot.SessionStates()
	if req.Scope == "project" && req.WorkspaceRoot != "" {
		// A project excludes archives. Resolve its membership before opening any session.
		workspaceID, found, err := snapshot.ResolveWorkspaceID(req.WorkspaceRoot)
		if err != nil {
			return nil, err
		}
		if !found {
			return entries, nil
		}
		members = snapshot.Members(workspaceID)
	}
	for id, lifecycle := range members {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		metadata := snapshot.Session(id)
		workspace := metadata.Workspace
		scope := "project"
		if workspace.ID == workspacestate.GlobalWorkspaceID {
			scope = "global"
		}
		if lifecycle == workspacestate.Archived {
			scope = "archive"
		} else if lifecycle != workspacestate.Active || workspace.ID == "" {
			continue
		}
		if !historySearchScopeMatches(req, scope, workspace.Root) {
			continue
		}
		info, err := query.Summary(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: id})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Error != "" {
			return nil, fmt.Errorf("history: session %s: %s", id, info.Error)
		}
		presentation := metadata.Presentation
		title, _ := sessionDisplayTitle(info, presentation)
		entry := historyCurrentSource{query: query, info: info, catalog: historySessionCatalog, parentID: id,
			scope: scope, workspaceRoot: workspace.Root, title: title, topicTitle: presentation.Title,
			owner: historySessionOwner{workspaceID: workspace.ID, root: workspace.Root, version: versions.Session(id), contentPresent: true}}
		if admit != nil {
			if err := admit(entry); err != nil {
				return nil, err
			}
		}
		entries[info.Path], parents[id] = entry, entry
	}
	if len(parents) == 0 || ctx.Err() != nil {
		return entries, ctx.Err()
	}
	if err := appendHistoryChildren(ctx, query, parents, entries, admit); err != nil {
		return nil, err
	}
	return entries, nil
}

// Child artifacts have separate storage. Admit them only through a parent
// included in this exact registry projection and search scope.
func appendHistoryChildren(ctx context.Context, query *session.Query, parents, entries map[string]historyCurrentSource, admit func(historyCurrentSource) error) error {
	children, err := query.Subagents()
	if err != nil {
		return err
	}
	artifacts, err := agent.ListSubagentArtifacts(children.StorageRoot())
	if err != nil {
		return err
	}
	for _, artifact := range artifacts {
		if err := ctx.Err(); err != nil {
			return err
		}
		parent, allowed := parents[artifact.Meta.ParentSession]
		if !allowed {
			continue
		}
		info, err := children.Summary(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: artifact.Ref})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Error != "" {
			return fmt.Errorf("history: child %s: %s", artifact.Ref, info.Error)
		}
		entry := parent
		entry.query, entry.info, entry.catalog = children, info, historySubagentCatalog
		entry.title = info.Title
		if admit != nil {
			if err := admit(entry); err != nil {
				return err
			}
		}
		entries[info.Path] = entry
	}
	return nil
}

type historyCurrentFence struct {
	app         *App
	entries     map[string]historyCurrentSource
	generations map[string]string
}

func (f *historyCurrentFence) validate(ctx context.Context) error {
	current, err := f.app.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return err
	}
	var children *agent.SubagentStore
	for path, entry := range f.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		member := current.Session(entry.parentID)
		if member.OwnershipConflict || member.Workspace.ID != entry.owner.workspaceID || member.Workspace.Root != entry.owner.root || current.ReadVersions().Session(entry.parentID) != entry.owner.version {
			return snapshotStale("lifecycle_changed")
		}
		if entry.catalog == historySubagentCatalog {
			if children == nil {
				service, err := f.app.desktopSessionService("").Subagents()
				if err != nil {
					return err
				}
				children = agent.NewSubagentStore(subagentpersist.New(service))
			}
			meta, err := children.LoadMeta(entry.info.SessionID)
			if err != nil || meta.ParentSession != entry.parentID {
				return snapshotStale("lifecycle_changed")
			}
			if _, err := f.app.desktopSessionService("").Query().Stat(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: entry.parentID}); err != nil {
				return snapshotStale("lifecycle_changed")
			}
		}
		generation, err := entry.query.StorageGeneration(ctx, entry.info.Ref)
		if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, os.ErrNotExist) || errors.Is(err, session.ErrStaleGeneration) {
			return snapshotStale("lifecycle_changed")
		}
		if err != nil {
			return err
		}
		if generation != f.generations[path] {
			return snapshotStale("lifecycle_changed")
		}
	}
	return nil
}

func (a *App) historyContextSource(ctx context.Context, catalog, id string) (historyCurrentSource, bool) {
	if strings.TrimSpace(id) == "" || (catalog != historySessionCatalog && catalog != historySubagentCatalog) {
		return historyCurrentSource{}, false
	}
	parentQuery := a.desktopSessionService("").Query()
	query, parentID := parentQuery, id
	if catalog == historySubagentCatalog {
		children, err := a.desktopSessionService("").Subagents()
		if err != nil {
			return historyCurrentSource{}, false
		}
		meta, err := agent.NewSubagentStore(subagentpersist.New(children)).LoadMeta(id)
		if err != nil {
			return historyCurrentSource{}, false
		}
		query, parentID = children.Query(), meta.ParentSession
	}
	current, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return historyCurrentSource{}, false
	}
	member := current.Session(parentID)
	if !member.Registered || member.OwnershipConflict {
		return historyCurrentSource{}, false
	}
	if member.State.Lifecycle != workspacestate.Archived && (member.State.Lifecycle != workspacestate.Active || member.Workspace.ID == "") {
		return historyCurrentSource{}, false
	}
	if catalog == historySubagentCatalog {
		if _, err := parentQuery.Stat(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: parentID}); err != nil {
			return historyCurrentSource{}, false
		}
	}
	info, err := query.Stat(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: id})
	if err != nil || info.Error != "" {
		return historyCurrentSource{}, false
	}
	return historyCurrentSource{query: query, info: info, catalog: catalog, parentID: parentID,
		owner: historySessionOwner{workspaceID: member.Workspace.ID, root: member.Workspace.Root, version: current.ReadVersions().Session(parentID), contentPresent: true}}, true
}
