package service

import (
	"log/slog"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/i18n"
)

// restoreOrBuildTabs restores the tabs from the last session, or creates a
// default Global tab on first launch.
func (a *App) restoreOrBuildTabs() {
	defer a.recoverToPending("restoreOrBuildTabs")
	// Unblock startup work gated on the restore (recovery GC) no matter how
	// this returns — including the recover path above.
	defer a.markTabsRestored()
	// Reap any orphaned codegraph processes from a previous crash or older
	// version that leaked them, so they don't accumulate across restarts.
	a.reapOrphanCodeGraph()
	ctx := a.ctx
	ensureWorkspace()

	f, tabsVersion := a.loadTabsForRestore()

	// Load i18n from the first available config.
	// Prefer DesktopLanguage (desktop UI setting) over Language (CLI setting),
	// so the user's language choice in desktop settings takes effect.
	a.loadStartupLocale()
	f, _, restoreCurrent := a.reconcileTabsBeforeRestore(ctx, f, tabsVersion)
	if !restoreCurrent {
		return
	}
	// Every surviving layout style is single-surface, and a config that failed
	// to load already took this path when the predicate could still be false.
	f = singleSurfaceTabsFile(f)
	if len(f.Tabs) > 0 {
		toBuild := make([]*WorkspaceTab, 0, len(f.Tabs))
		for _, entry := range f.Tabs {
			releaseAdmission, admissionErr := a.beginProjectRuntimeAdmission(entry.Scope, entry.WorkspaceRoot)
			if admissionErr != nil {
				continue
			}
			a.mu.Lock()
			id := a.restoredTabIDLocked(entry.ID)
			a.mu.Unlock()

			var tab *WorkspaceTab
			if entry.Scope == "project" {
				tab = a.createTabEntryWithID(entry.Scope, entry.WorkspaceRoot, entry.TopicID, id)
			} else {
				tab = a.createTabEntryWithID("global", globalTabWorkspaceRoot(), entry.TopicID, id)
			}
			tab.model = entry.Model
			tab.SessionWorkspace.ID = restoredWorkspaceID(entry)
			tab.effort = cloneStringPtr(entry.Effort)
			tab.mode = persistedTabMode(entry.Mode)
			restoreRuntime := prepareRestoredTabIdentity(tab, entry)
			if id := strings.TrimSpace(entry.SessionID); id != "" {
				tab.toolApprovalMode = a.sessionPresets.restore(id, tab.toolApprovalMode)
			} else {
				tab.toolApprovalMode = normalizeToolApprovalMode(entry.ToolApprovalMode)
			}
			tab.SessionID = strings.TrimSpace(entry.SessionID)
			tab.PendingCreateOperationID = strings.TrimSpace(entry.CreateOperationID)
			tab.persistenceExtra = cloneDesktopJSONFields(entry.extra)
			tab.ReadOnly = entry.ReadOnly
			tab.sink = &tabEventSink{tabID: tab.ID, app: a, ctx: ctx}
			a.publishRestoredTab(tab, releaseAdmission)
			if restoreRuntime {
				toBuild = append(toBuild, tab)
			}
		}
		a.finishRestoredLocalTabs(f, toBuild)
		return
	}

	// First launch intentionally has no runtime. The renderer opens a persisted
	// Global draft after this restore gate closes; the first execution creates
	// the canonical Session and Controller.
}

func (a *App) loadStartupLocale() {
	cfg, err := config.Load()
	if err != nil {
		return
	}
	lang := cfg.DesktopLanguage()
	if lang == "" {
		lang = cfg.Language
	}
	a.setDesktopLocale(i18n.DetectLanguage(lang))
}

func (a *App) createTabEntry(scope, workspaceRoot, topicID string) *WorkspaceTab {
	return a.createTabEntryWithID(scope, workspaceRoot, topicID, newTabID())
}

func desktopNewSessionDefaults(scope, workspaceRoot string) (string, string) {
	userCfg := config.LoadForEdit(config.UserConfigPath())
	modelCfg := userCfg
	if strings.TrimSpace(scope) == "project" && strings.TrimSpace(workspaceRoot) != "" {
		if cfg, err := config.LoadForRootReadOnly(workspaceRoot); err == nil {
			modelCfg = cfg
		}
	}
	return resolveNewSessionModel(modelCfg), newSessionPreset(userCfg)
}

func newSessionPreset(userCfg *config.Config) string {
	return normalizeToolApprovalMode(userCfg.DesktopDefaultToolApprovalMode())
}

// resolveNewSessionModel picks the model a fresh session starts on. A
// default_model that resolves but has no API key in the current environment
// would boot every new tab straight into the missing-key notice, so fall
// through to the first provider that is actually configured, mirroring the
// Configured() gate in Config.ResolveModelWithFallback's fallback chain. An
// allowed chat default is preserved when every eligible provider is keyless so
// the existing missing-key notice still tells the user what to fix. When no
// desktop-accessible chat model exists, the empty result lets tab startup show
// an actionable setup error instead of re-admitting an ineligible default.
func resolveNewSessionModel(cfg *config.Config) string {
	if resolved, _, ok := cfg.ResolveDesktopNewSessionModel(); ok {
		// Canonicalize the provider and model together. Different gateways may
		// expose the same model or resolve the same provider-only reference.
		if entry, found := cfg.ResolveModel(resolved); found {
			return entry.Name + "/" + entry.Model
		}
		return resolved
	}
	return ""
}

func (a *App) createTabEntryWithID(scope, workspaceRoot, topicID, id string) *WorkspaceTab {
	model, toolApprovalMode := desktopNewSessionDefaults(scope, workspaceRoot)
	return &WorkspaceTab{
		ID:               id,
		Scope:            scope,
		WorkspaceRoot:    workspaceRoot,
		SessionWorkspace: desktopTabWorkspace{ID: desktopWorkspaceID(scope, workspaceRoot)},
		TopicID:          topicID,
		TopicTitle:       a.localizedDefaultTopicTitle(),
		topicTitleSource: topicTitleSourceAuto,
		model:            model,
		mode:             tabModeForPlan(false),
		toolApprovalMode: toolApprovalMode,
		disabledMCP:      map[string]ServerView{},
	}
}

func (a *App) snapshotAllTabs() {
	a.mu.RLock()
	tabs := a.runtimeTabsLocked()
	a.mu.RUnlock()
	for _, t := range tabs {
		if err := a.snapshotTab(t); err != nil {
			slog.Warn("desktop: snapshot all tabs failed", "tab", t.ID, "err", err)
		}
	}
}
