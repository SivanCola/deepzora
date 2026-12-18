package service

import (
	"context"
	"strings"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// ListSessions returns the saved sessions newest-first for the history panel,
// marking the one the current conversation is writing to and attaching any
// user-chosen titles.
func (a *App) ListSessions() []SessionMeta {
	dir := a.activeSessionDir()
	active := ""
	if tab := a.activeTab(); tab != nil {
		active = tab.currentSessionIdentity()
	}
	return a.listSessionsFromDir(dir, active)
}

// ListSessionsForTab returns history bound to a specific tab even when a
// different tab has become active.
func (a *App) ListSessionsForTab(tabID string) []SessionMeta {
	target, err := a.taskMonitorTargetForTab(tabID)
	if err != nil {
		return []SessionMeta{}
	}
	active := target.sessionPath
	if tab := a.tabByID(tabID); tab != nil {
		active = tab.currentSessionIdentity()
	}
	return a.listSessionsFromDir(target.sessionDir, active)
}

func (a *App) listSessionsFromDir(dir, active string) []SessionMeta {
	return a.listCanonicalSessionsFromDir(dir, active)
}

// The task store identifies a candidate, not its owner. Reject unrelated
// registry entries before reading a header. Navigation checks ownership again
// when it opens the canonical session.
func (a *App) checkTaskSession(ctx context.Context, target taskMonitorTabTarget, id string) error {
	if id == "" || id != strings.TrimSpace(id) || strings.HasPrefix(id, "desktop-team-") {
		return session.ErrSessionNotFound
	}
	snapshot, err := a.workspaceRegistry().VerifySnapshot(ctx)
	if err != nil {
		return err
	}
	metadata := snapshot.Session(id)
	owner := metadata.Workspace
	if !metadata.Registered || metadata.State.Lifecycle != workspacestate.Active ||
		metadata.OwnershipConflict || owner.ID == "" ||
		(target.workspaceID != "" && owner.ID != target.workspaceID) ||
		!workspaceOwnsSessionDir(owner, target.sessionDir) {
		return session.ErrSessionNotFound
	}
	ref := session.SessionRef{HostID: localDesktopHostID, SessionID: id}
	info, err := a.desktopSessionService(target.sessionDir).Query().Stat(ctx, ref)
	if err != nil {
		return err
	}
	if info.MetadataStatus == session.MetadataFailed || info.Error != "" {
		return newSessionOperationError(sessionOperationDamaged, "The session metadata could not be read.")
	}
	_, err = verifiedSessionWorkspace(metadata, info)
	return err
}
