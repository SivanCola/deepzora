package service

import (
	"errors"

	"github.com/SivanCola/deepzora/internal/session"
)

// ForkForTab forks the requested source tab even if focus changes before the
// backend begins processing the request. The fork becomes active only while the
// source tab still owns focus, so a later tab selection remains authoritative.
func (a *App) ForkForTab(tabID string, turn int) (TabMeta, error) {
	result, err := a.forkForTabWithOptions(tabID, turn, false)
	return result.Tab, err
}

// ForkWorktreeForTab forks the requested source tab into an isolated Git worktree.
func (a *App) ForkWorktreeForTab(tabID string, turn int) (ForkWorktreeResultView, error) {
	return a.forkForTabWithOptions(tabID, turn, true)
}

func (a *App) SummarizeFromForTab(tabID string, turn int) error {
	tab, ctrl := a.tabAndCtrlByID(tabID)
	if a.tabIsReadOnly(tab) {
		return readOnlyChannelErr()
	}
	if ctrl == nil {
		return nil
	}
	return ctrl.SummarizeFrom(a.ctx, turn)
}

func (a *App) SummarizeUpToForTab(tabID string, turn int) error {
	tab, ctrl := a.tabAndCtrlByID(tabID)
	if a.tabIsReadOnly(tab) {
		return readOnlyChannelErr()
	}
	if ctrl == nil {
		return nil
	}
	return ctrl.SummarizeUpTo(a.ctx, turn)
}

// RenameSession renames a durable session identified by the current route.
func (a *App) RenameSession(path, title string) error {
	id, ok := parseSessionRoute(path)
	if !ok {
		return errors.New("session version is unavailable")
	}
	return a.RenameCanonicalSession(session.SessionRef{HostID: localDesktopHostID, SessionID: id}, title)
}

// onSessionTitleChanged projects the committed title from the current event log.
// Reading the log keeps a delayed callback from publishing an older title.
func (a *App) onSessionTitleChanged(_, sessionID, _ string) error {
	a.topicTitleMutationMu.Lock()
	defer a.topicTitleMutationMu.Unlock()
	ref := session.SessionRef{HostID: localDesktopHostID, SessionID: sessionID}
	if err := validateLocalSessionRef(ref); err != nil {
		return err
	}
	info, err := a.desktopSessionService("").Query().Stat(a.bootContext(), ref)
	if err != nil {
		return err
	}
	a.publishCanonicalSessionTitle(ref, info.Title)
	return nil
}

func (a *App) openChannelSessionForTranscript(tabID, path string, limit int, includeHistory bool) (HistoryPage, error) {
	page, err := a.resumeSessionForTranscript(tabID, path, limit, includeHistory)
	if err == nil {
		a.setTabReadOnly(tabID, true)
	}
	return page, err
}

func (a *App) runRebindCandidateHook(stage string) error {
	if a == nil || a.rebindCandidateHook == nil {
		return nil
	}
	return a.rebindCandidateHook(stage)
}

// PreviewSession reads a saved session for display only. It does not snapshot or
// swap the active controller, so the history drawer can call it while a turn runs.
func (a *App) PreviewSession(path string) ([]HistoryMessage, error) {
	target, err := a.resolveSessionTargetWithArchived(SessionSelector{SessionPath: path}, true)
	if err != nil {
		return nil, err
	}
	messages, err := a.desktopSessionService("").Query().History(a.bootContext(), target.SessionRef)
	if err != nil {
		return nil, err
	}
	return historyMessagesFromProvider(messages, historyReplayUserContent, nil), nil
}
