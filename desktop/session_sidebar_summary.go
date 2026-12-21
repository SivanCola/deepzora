package service

import (
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// GetSessionSummary uses the same durable projection as the workspace list.
// A topic, live tab, or disposable catalog cannot invent a replacement row.
func (a *App) GetSessionSummary(ref session.SessionRef) (ProjectNode, error) {
	empty := ProjectNode{Children: []ProjectNode{}}
	if err := validateLocalSessionRef(ref); err != nil {
		return empty, err
	}
	if strings.HasPrefix(ref.SessionID, "desktop-team-") {
		return empty, session.ErrSessionNotFound
	}
	ctx := a.bootContext()
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return empty, err
	}
	metadata := snapshot.Session(ref.SessionID)
	if metadata.OwnershipConflict {
		return empty, errSessionWorkspaceConflict
	}
	workspace := metadata.Workspace
	if !metadata.Registered || metadata.State.Lifecycle != workspacestate.Active || workspace.ID == "" {
		return empty, session.ErrSessionNotFound
	}
	service := a.desktopSessionService("")
	info, err := service.Query().Stat(ctx, ref)
	if err != nil {
		return empty, err
	}
	if info.MetadataStatus == session.MetadataFailed {
		return empty, newSessionOperationError(sessionOperationDamaged, "The session metadata could not be read.")
	}
	if !sameDesktopPath(info.CWD, workspace.Root) && !(workspace.ID == workspacestate.GlobalWorkspaceID && isGlobalWorkspacePath(workspace, info.CWD)) {
		return empty, errSessionWorkspaceConflict
	}
	title := a.localizedTopicTitle(sessionDisplayTitle(info, metadata.Presentation))
	return canonicalProjectSessionNode(service, metadata, info, title), nil
}
