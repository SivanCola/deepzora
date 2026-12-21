package service

import (
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/provider"
)

// applyNewSessionDefaultModel makes a freshly rotated or reused blank session
// obey the same default as EnsureBlankTab. Existing conversations keep their
// saved model until the user starts a new one.
func (a *App) applyNewSessionDefaultModel(tab *WorkspaceTab) error {
	if tab == nil {
		return nil
	}
	a.mu.RLock()
	scope := tab.Scope
	root := tab.WorkspaceRoot
	a.mu.RUnlock()
	if strings.TrimSpace(scope) != "project" {
		scope = "global"
		root = ""
	}
	defaultModel, _ := desktopNewSessionDefaults(scope, root)
	return a.alignReusableBlankTabModel(tab, defaultModel)
}

func (a *App) assignFreshSessionTopic(tab *WorkspaceTab) error {
	if tab == nil {
		return nil
	}
	topicID := newTopicID()
	a.mu.Lock()
	sessionID := tab.SessionID
	tab.TopicID = topicID
	tab.TopicTitle = defaultTopicTitle
	tab.topicTitleSource = topicTitleSourceAuto
	if current := a.tabs[tab.ID]; current == tab {
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	if err := a.workspaceRegistry().EnsureSessionTopic(a.bootContext(), sessionID, topicID, ""); err != nil {
		return err
	}
	return nil
}

func (a *App) ensureTabTopicIndexedForUserTurn(tab *WorkspaceTab) error {
	if tab == nil {
		return nil
	}
	topicID := newTopicID()
	a.mu.Lock()
	if strings.TrimSpace(tab.TopicID) != "" {
		a.mu.Unlock()
		return a.persistCanonicalTopicForTab(tab)
	}
	tab.TopicID = topicID
	tab.TopicTitle = defaultTopicTitle
	tab.topicTitleSource = topicTitleSourceAuto
	if current := a.tabs[tab.ID]; current == tab {
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	if err := a.persistCanonicalTopicForTab(tab); err != nil {
		return err
	}
	path := a.currentSessionPathFor(tab)
	a.rememberTabSessionPath(tab, path)
	a.emitProjectTreeChangedEvent()
	return nil
}

func (a *App) persistCanonicalTopicForTab(tab *WorkspaceTab) error {
	a.mu.RLock()
	sessionID, workspaceID, topicID := tab.SessionID, tab.SessionWorkspace.ID, tab.TopicID
	title := canonicalSeedTitle(tab.TopicTitle, tab.topicTitleSource)
	a.mu.RUnlock()
	if workspaceID == "" {
		return nil
	}
	return a.workspaceRegistry().EnsureSessionTopic(a.bootContext(), sessionID, topicID, title)
}

func messagesHaveConversationContent(messages []provider.Message) bool {
	for _, msg := range messages {
		if msg.Role != provider.RoleSystem {
			return true
		}
	}
	return false
}

func (a *App) clearActiveSessionRuntime(tab *WorkspaceTab, oldCtrl control.SessionAPI) (SessionClearResult, error) {
	if tab == nil || oldCtrl == nil {
		return SessionClearResult{}, fmt.Errorf("workspace is still starting")
	}
	unlockRuntime := a.lockRuntimeMutation("clear active session")
	defer unlockRuntime()
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	a.sessionRemovalMu.Lock()
	defer a.sessionRemovalMu.Unlock()

	a.mu.RLock()
	current := a.tabs[tab.ID] == tab && tab.Ctrl == oldCtrl
	a.mu.RUnlock()
	if !current {
		return SessionClearResult{}, fmt.Errorf("workspace changed while clearing the session")
	}
	_, runtime, exclusive := exclusiveSessionBinding(oldCtrl)
	if !exclusive {
		return SessionClearResult{}, fmt.Errorf("clearing requires a current session controller")
	}
	if oldCtrl.RuntimeStateSnapshot().Cancellable {
		oldCtrl.Cancel()
		if err := waitControllerStopped(oldCtrl); err != nil {
			return SessionClearResult{}, err
		}
	}
	// Cancel only the captured identity's background work. Do not rotate while
	// a process can still mutate that session's state; a timeout leaves its
	// identity bound, and the destroy gate stays held until the job exits.
	destroy := oldCtrl.BeginDestroySession(runtime.Ref().SessionID)
	if result := destroy.WaitFor(-1); result.HasTimedOut() {
		go func() {
			destroy.WaitAll()
			destroy.Finish()
		}()
		return SessionClearResult{}, fmt.Errorf("timed out waiting for session jobs to stop")
	}
	defer destroy.Finish()
	if err := oldCtrl.ClearSession(); err != nil {
		a.syncTabSessionIdentity(tab, oldCtrl)
		return SessionClearResult{}, err
	}
	a.syncTabSessionIdentity(tab, oldCtrl)
	tab.setPinnedFiles(nil)
	a.clearTabGoal(tab)
	tab.resetTelemetry(tab.currentSessionIdentity())
	a.mu.Lock()
	a.supersedeTabBuildLocked(tab)
	a.saveTabsLocked()
	a.mu.Unlock()
	a.invalidatePromptHistoryCache()
	a.notifyTabRuntimeRebuilt(tab)
	return a.bumpAndSnapshotSessionClear(tab), nil
}
