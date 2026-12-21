package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// SessionReferenceList contains metadata only. A missing header must not make
// the remaining matches disappear or make an incomplete search look empty.
type SessionReferenceList struct {
	Sessions   []SessionMeta `json:"sessions"`
	Incomplete bool          `json:"incomplete"`
}

func (a *App) referenceTarget(target ComposerTarget) (workspaceID, sessionID string, err error) {
	if target.Kind != "session" || target.TabID == "" {
		return "", "", errors.New("session reference target is required")
	}
	if target.Session != nil {
		if err := validateLocalSessionRef(*target.Session); err != nil {
			return "", "", err
		}
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	tab := a.tabs[target.TabID]
	if tab == nil || tab.removed || tab.SessionWorkspace.ID == "" ||
		(target.Session != nil && target.Session.SessionID != tab.SessionID) {
		return "", "", errors.New("session reference target changed")
	}
	return tab.SessionWorkspace.ID, tab.SessionID, nil
}

// ListSessionReferencesForTarget pins the lookup to the initiating Composer,
// even when another tab becomes active before the RPC reaches the host.
func (a *App) ListSessionReferencesForTarget(target ComposerTarget, requestID string) (SessionReferenceList, error) {
	if strings.TrimSpace(requestID) == "" {
		return SessionReferenceList{}, errors.New("session reference request ID is required")
	}
	ctx, cancel := context.WithCancel(a.bootContext())
	defer cancel()
	if _, exists := a.desktopSessions.referenceReads.LoadOrStore(requestID, cancel); exists {
		return SessionReferenceList{}, errors.New("duplicate session reference request")
	}
	defer a.desktopSessions.referenceReads.Delete(requestID)

	workspaceID, current, err := a.referenceTarget(target)
	if err != nil {
		return SessionReferenceList{}, err
	}
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return SessionReferenceList{}, err
	}
	state, ok := snapshot.WorkspaceProjection(workspaceID)
	workspace := state.Workspaces[workspaceID]
	if !ok || (current != "" && !slices.Contains(workspace.SessionIDs, current)) {
		return SessionReferenceList{}, errSessionWorkspaceConflict
	}
	service := a.desktopSessionService("")
	if service == nil {
		return SessionReferenceList{}, errors.New("session metadata unavailable")
	}
	result, err := a.collectSessionReferences(ctx, service.Query(), state, workspace, current)
	if err != nil {
		return SessionReferenceList{}, err
	}
	if owner, id, err := a.referenceTarget(target); err != nil || owner != workspaceID || id != current {
		return SessionReferenceList{}, errSessionWorkspaceConflict
	}
	return result, ctx.Err()
}

func (a *App) collectSessionReferences(ctx context.Context, reader workspaceSessionInfoReader, state workspacestate.State, workspace workspacestate.Workspace, current string) (SessionReferenceList, error) {
	result := SessionReferenceList{Sessions: make([]SessionMeta, 0, len(workspace.SessionIDs))}
	for _, id := range workspace.SessionIDs {
		if err := ctx.Err(); err != nil {
			return SessionReferenceList{}, err
		}
		if id == current || strings.HasPrefix(id, "desktop-team-") || state.SessionStates[id].Lifecycle != workspacestate.Active {
			continue
		}
		info, err := reader.Summary(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: id})
		if err != nil || info.Error != "" || info.MetadataStatus == session.MetadataFailed ||
			(!sameDesktopPath(info.CWD, workspace.Root) && !(workspace.ID == workspacestate.GlobalWorkspaceID && isGlobalWorkspacePath(workspace, info.CWD))) {
			result.Incomplete = true
			continue
		}
		result.Sessions = append(result.Sessions, SessionMeta{
			Path: sessionRoute(id), SessionID: id, HostID: localDesktopHostID,
			Title:   a.localizedTopicTitle(sessionDisplayTitle(info, state.Presentation[id])),
			Preview: info.Preview, Turns: info.Turns, TurnsState: info.MetadataStatus,
			CreatedAt: unixMillis(info.CreatedAt), LastActivityAt: unixMillis(info.UpdatedAt),
		})
	}
	return result, ctx.Err()
}

func (a *App) CancelSessionReferenceRead(requestID string) {
	if cancel, ok := a.desktopSessions.referenceReads.Load(requestID); ok {
		cancel.(context.CancelFunc)()
	}
}
