package service

import (
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// workspaceHistorySessions reads membership from the same registry as the
// sidebar. Archived sessions and sessions owned by another workspace are not
// candidates for prompt recall or memory suggestions.
func (a *App) workspaceHistorySessions(scope, root string) ([]session.SessionInfo, error) {
	ctx := a.bootContext()
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return nil, err
	}
	id := desktopWorkspaceID(scope, root)
	if strings.TrimSpace(scope) == "project" {
		persisted, found, err := snapshot.ResolveWorkspaceID(root)
		if err != nil {
			return nil, err
		}
		if found {
			id = persisted
		}
	}
	var ids []string
	for sid, lifecycle := range snapshot.Members(id) {
		if lifecycle == workspacestate.Active && !strings.HasPrefix(sid, "desktop-team-") {
			ids = append(ids, sid)
		}
	}
	infos, err := listWorkspaceSessionInfo(ctx, a.desktopSessionService("").Query(), ids)
	if err != nil {
		return nil, err
	}
	out := make([]session.SessionInfo, 0, len(infos))
	for _, info := range infos {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].SessionID > out[j].SessionID
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}
