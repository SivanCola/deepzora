package service

import (
	"context"
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/tool/sessiontool"
)

func sessionRoute(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	return sessionIDRoutePrefix + id
}

func parseSessionRoute(route string) (string, bool) {
	locator := classifySessionLocator(route)
	if locator.kind != sessionLocatorCanonical {
		return "", false
	}
	return locator.ref.SessionID, true
}

// sessionToolScope uses the sidebar's current membership, including moves and
// archive changes, rather than widening a tab's tools to the shared host store.
func (a *App) sessionToolScope(dir string) sessiontool.Scope {
	return func(ctx context.Context) (map[string]bool, error) {
		return a.sessionIDsForDirectory(ctx, dir)
	}
}

func (a *App) sessionIDsForDirectory(ctx context.Context, dir string) (map[string]bool, error) {
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for workspace := range snapshot.Workspaces() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !workspaceOwnsSessionDir(workspace, dir) {
			continue
		}
		for id, lifecycle := range snapshot.Members(workspace.ID) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !strings.HasPrefix(id, "desktop-team-") && lifecycle == workspacestate.Active {
				allowed[id] = true
			}
		}
	}
	return allowed, nil
}

func workspaceOwnsSessionDir(workspace workspacestate.Workspace, dir string) bool {
	return sameDesktopPath(dir, desktopSessionDir(workspace.Root)) ||
		workspace.ID == workspacestate.GlobalWorkspaceID && sameDesktopPath(dir, config.SessionDir())
}

func (a *App) listCanonicalSessionsFromDir(dir, active string) []SessionMeta {
	ctx := a.bootContext()
	allowed, err := a.sessionIDsForDirectory(ctx, dir)
	if err != nil {
		return []SessionMeta{{Error: "workspace_registry_unavailable", TurnsState: "corrupt"}}
	}
	service := a.desktopSessionService(dir)
	if service == nil {
		return []SessionMeta{}
	}
	activeID, _ := parseSessionRoute(active)
	result := make([]SessionMeta, 0, len(allowed))
	for id := range allowed {
		if ctx.Err() != nil {
			return []SessionMeta{}
		}
		ref := session.SessionRef{HostID: service.HostID(), SessionID: id}
		info, err := service.Query().Summary(ctx, ref)
		if err != nil {
			result = append(result, SessionMeta{Path: sessionRoute(id), SessionID: id, HostID: ref.HostID, Error: "session_content_unavailable", TurnsState: "corrupt"})
			continue
		}
		result = append(result, a.historySessionMeta(info, activeID))
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].LastActivityAt == result[j].LastActivityAt {
			return result[i].SessionID < result[j].SessionID
		}
		return result[i].LastActivityAt > result[j].LastActivityAt
	})
	return result
}

func (a *App) historySessionMeta(info session.SessionInfo, activeID string) SessionMeta {
	meta := SessionMeta{
		Path: sessionRoute(info.SessionID), SessionID: info.SessionID,
		HostID: info.Ref.HostID, Codec: info.Codec, Error: info.Error,
		Title: info.Title, Turns: info.Turns, TurnsState: "valid",
		CreatedAt: unixMillis(info.CreatedAt), LastActivityAt: unixMillis(info.UpdatedAt),
		Current: info.SessionID == activeID,
	}
	if info.Error != "" {
		meta.TurnsState = "corrupt"
	} else {
		meta.Preview = info.Preview
	}
	a.mu.RLock()
	_, meta.Open = a.runtimeBySessionKey[sessionRuntimeKey(meta.Path)]
	a.mu.RUnlock()
	return meta
}

func sessionRefForRoute(service *session.Service, route string) (session.SessionRef, bool) {
	id, ok := parseSessionRoute(route)
	if !ok || service == nil {
		return session.SessionRef{}, false
	}
	return session.SessionRef{HostID: service.HostID(), SessionID: id}, true
}
