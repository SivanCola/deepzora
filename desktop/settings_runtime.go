package service

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/SivanCola/deepzora/internal/session"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/browserhost"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/secrets"
)

// applyConfigChange mutates the user-global config and rebuilds the controller so
// the change takes effect this session. Desktop settings such as providers and
// keys are account-level, not per-project: writing them to the global config
// rather than the cwd's deepzora.toml is what lets them survive a workspace switch.
func (a *App) applyConfigChange(mutate func(*config.Config) error) error {
	_, err := a.applyConfigChangeWithWarning("settings", mutate)
	return err
}

// applySkillConfigChange edits the config file that owns the selected [skills]
// field. Project skill settings shadow the global setting at runtime, so
// writing only the user config would make the UI appear to save while the
// active project continued using its old value.
func (a *App) applySkillConfigChange(field, setting string, mutate func(*config.Config) error) error {
	return a.applySkillConfigChangeForFields([]string{field}, setting, mutate)
}

func (a *App) applySkillConfigChangeForFields(fields []string, setting string, mutate func(*config.Config) error) error {
	workspaceRoot := a.activeWorkspaceRoot()
	projectPath := config.SourcePathForRoot(workspaceRoot)
	projectOwned := strings.TrimSpace(projectPath) != "" && !config.IsUserConfigPath(projectPath)
	if projectOwned {
		projectOwned = slices.ContainsFunc(fields, func(field string) bool {
			return config.ConfigFileDefinesSkillKey(projectPath, field)
		})
	}
	if !projectOwned {
		return a.applyConfigChange(mutate)
	}
	if err := a.ensureActiveTabRebuildAllowed(setting); err != nil {
		return err
	}
	if err := func() error {
		unlock, err := config.LockConfigFileEdits(projectPath)
		if err != nil {
			return err
		}
		defer unlock()
		cfg, err := config.LoadForEditWithoutCredentialsReadOnlyStrict(projectPath)
		if err != nil {
			return err
		}
		if err := mutate(cfg); err != nil {
			return err
		}
		for _, field := range fields {
			if err := cfg.KeepProjectSkillKey(field); err != nil {
				return err
			}
		}
		return cfg.SaveTo(projectPath)
	}(); err != nil {
		return err
	}
	if err := a.rebuildSetting(setting); err != nil {
		if _, ok := a.deferredRebuildWarning(setting, err); ok {
			return nil
		}
		return err
	}
	return nil
}

func (a *App) applyConfigChangeWithWarning(setting string, mutate func(*config.Config) error) (string, error) {
	return a.applyConfigChangeWithSave(setting, mutate, func(c *config.Config, path string) error { return c.SaveTo(path) })
}

func (a *App) applyConfigChangeWithSave(setting string, mutate func(*config.Config) error, save func(*config.Config, string) error) (string, error) {
	if err := a.ensureActiveTabRebuildAllowed(setting); err != nil {
		return "", err
	}
	if err := func() error {
		// Serialize edits with applyConfigOnly. Release the edit lock before
		// the potentially slow runtime rebuild.
		unlock := config.LockUserConfigEdits()
		defer unlock()
		cfg, path, err := a.loadDesktopUserConfigForEdit()
		if err != nil {
			return err
		}
		if err := mutate(cfg); err != nil {
			return err
		}
		return save(cfg, path)
	}(); err != nil {
		return "", err
	}
	if err := a.rebuildSetting(setting); err != nil {
		if warning, ok := a.deferredRebuildWarning(setting, err); ok {
			a.refreshActiveTabMetaExtras()
			return warning, nil
		}
		return "", err
	}
	a.refreshActiveTabMetaExtras()
	return "", nil
}

// refreshActiveTabMetaExtras invalidates the cached model capability snapshot
// after a settings rebuild. In particular, changing Agent.VisionModel should
// immediately suppress the text-only image warning in the composer instead of
// waiting for the normal metadata cache TTL.
func (a *App) refreshActiveTabMetaExtras() {
	if tab := a.activeTab(); tab != nil {
		a.scheduleTabMetaExtrasRefresh(tab.ID)
	}
}

func (a *App) applyConfigOnly(mutate func(*config.Config) error) error {
	unlock := config.LockUserConfigEdits()
	defer unlock()
	cfg, path, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		return err
	}
	if err := mutate(cfg); err != nil {
		return err
	}
	return cfg.SaveTo(path)
}

func (a *App) ensureActiveTabRebuildAllowed(setting string) error {
	tab := a.activeTab()
	if tab == nil {
		return nil
	}
	if err := rebuildControllerActiveWorkErrorFor(a.controllerForTab(tab), setting); err != nil {
		return err
	}
	return nil
}

func (a *App) ensureLiveControllersRuntimeMutationAllowed(setting string) error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, tab := range a.tabs {
		if tab == nil {
			continue
		}
		if err := rebuildControllerActiveWorkErrorFor(tab.Ctrl, setting); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) deferredRebuildWarning(setting string, err error) (string, bool) {
	return a.deferredRebuildWarningForTab(setting, err, a.activeTab())
}

func (a *App) deferredRebuildWarningForTab(setting string, err error, tab *WorkspaceTab) (string, bool) {
	if err == nil || !errors.Is(err, session.ErrWriterOwned) {
		return "", false
	}
	setting = strings.TrimSpace(setting)
	if setting == "" {
		setting = "settings"
	}
	userErr := userFacingSessionLeaseError(setting, err)
	warning := fmt.Sprintf("%s saved, but the current session could not refresh yet: %s", setting, userErr.Error())
	slog.Warn("desktop: deferred settings rebuild", "setting", setting, "err", secrets.RedactError(err))
	// Bind both the warning and the retry to the tab whose refresh failed, so a
	// tab switch or a multi-tab mutation cannot misroute either one.
	if tab != nil {
		a.warnForTab(tab.ID, warning)
		a.scheduleDeferredRebuild(tab.ID, setting)
	}
	return warning, true
}

// rebuild builds a replacement controller from the (just-changed) config and
// swaps it in only after the target session lease is available. The old
// controller stays usable if the rebuild fails.
func (a *App) rebuild() error {
	return a.rebuildSetting("settings")
}

func (a *App) rebuildSetting(setting string) error {
	if a.ctx == nil {
		return nil
	}
	// Serialize with SetModelForTab and the deferred-rebuild retry loop: two
	// concurrent build+swap sequences on the same tab leak the first-swapped
	// controller and double-close the old one.
	a.runtimeRebuildMu.Lock()
	err := a.rebuildSettingLocked(setting)
	a.runtimeRebuildMu.Unlock()
	return err
}

// rebuildSettingLocked is rebuildSetting's body; callers must already hold
// runtimeRebuildMu. The deferred-rebuild retry loop calls this directly because
// it takes the lock across its lease probe.
func (a *App) rebuildSettingLocked(setting string) error {
	if a.ctx == nil {
		return nil
	}
	tab := a.activeTab()
	if tab == nil {
		// No tab means no runtime to refresh; the next tab loads the saved config.
		return nil
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	return a.rebuildSettingTurnLocked(setting, tab, false, false)
}

// rebuildSettingTurnLocked is rebuildSettingLocked's body; callers must hold
// runtimeRebuildMu and the passed tab's turnStartMu. admissionHeld is true for
// MCP lifecycle callers that also hold runtimeAdmissionMu's write side.
// reload requests a full runtime rebuild; ordinary settings can reuse unchanged
// extension subgraphs. Both preserve the current session identity.
func (a *App) rebuildSettingTurnLocked(setting string, tab *WorkspaceTab, admissionHeld bool, reload bool) error {
	return a.rebuildSettingTurnLockedWithModel(setting, tab, "", admissionHeld, reload)
}

// rebuildSettingTurnLockedWithModel optionally builds the replacement for a
// target model without changing tab.model before the swap. Provider removal
// uses this to remain failure-atomic: a failed fallback build leaves both the
// old controller and its visible model identity untouched.
func (a *App) rebuildSettingTurnLockedWithModel(setting string, tab *WorkspaceTab, modelOverride string, admissionHeld bool, reload bool) error {
	if a.shuttingDown.Load() {
		return fmt.Errorf("desktop is shutting down")
	}
	a.mu.RLock()
	closing := a.sessionRuntimeViewLocked(tab).Phase == sessionRuntimeClosing
	a.mu.RUnlock()
	if closing {
		return fmt.Errorf("session is closing")
	}
	if a.ctx == nil {
		return nil
	}
	pendingSequence := a.deferredRebuildSequence(tab.ID)
	if err := rebuildControllerActiveWorkErrorFor(a.controllerForTab(tab), setting); err != nil {
		return err
	}
	if !admissionHeld {
		if err := a.validateTabControllerWorkspace(tab); err != nil {
			return err
		}
	}
	prevPath := a.currentSessionPathFor(tab)
	if a.controllerForTab(tab) == nil && prevPath != "" {
		a.attachExistingSessionRuntime(tab, prevPath, a.ctx)
	}
	if err := rebuildControllerActiveWorkErrorFor(a.controllerForTab(tab), setting); err != nil {
		return err
	}

	oldCtrl := a.controllerForTab(tab)
	if oldCtrl != nil {
		if err := a.snapshotTabForAction(tab, "rebuilding settings"); err != nil {
			return err
		}
	}
	snap := a.tabRuntimeSnapshot(tab)
	runtime := snap.normalizedRuntime()
	model := snap.model
	var modelConfig *config.Config
	if override := strings.TrimSpace(modelOverride); override != "" {
		model = override
	}
	if cfg, err := config.LoadForRoot(snap.workspaceRoot); err == nil {
		modelConfig = cfg
		if setting == "saved model settings" {
			model, err = resolveModelSettingsRuntime(cfg, model)
			if err != nil {
				return err
			}
		} else {
			if resolved, fallback, ok := cfg.ResolveModelWithFallback(model); ok {
				if fallback && strings.TrimSpace(model) != "" {
					a.noticeForTab(tab.ID, fmt.Sprintf("model %q is no longer available; switched to %s", model, resolved))
				}
				model = resolved
			}
		}
	}
	ctrl, restoredRuntime, path, err := a.buildSettingReplacementController(tab, snap, runtime, model, oldCtrl, reload)
	if err != nil {
		if oldCtrl == nil {
			a.mu.Lock()
			leaseHeld, save := a.markTabStartupFailureLocked(tab, err, keepStartupRestore)
			a.mu.Unlock()
			a.writeTabsSaveRequest(save)
			if leaseHeld {
				a.scheduleDeferredStartupBuild(tab.ID)
			}
			a.emitReady(a.ctx)
		}
		return err
	}
	if err := validateModelSettingsReplacement(ctrl, oldCtrl); err != nil {
		return err
	}
	if err := a.runRebindCandidateHook("settings_before_authority"); err != nil {
		discardReplacementController(ctrl, oldCtrl)
		return err
	}
	a.mu.Lock()
	if err := a.validateTabReplacementLocked(tab, "rebuilding settings"); err != nil {
		a.mu.Unlock()
		discardReplacementController(ctrl, oldCtrl)
		return err
	}
	if err := activateReplacementController(oldCtrl, ctrl); err != nil {
		a.mu.Unlock()
		discardReplacementController(ctrl, oldCtrl)
		return fmt.Errorf("rebuilding settings: activate replacement runtime: %w", err)
	}
	tab.Ctrl = ctrl
	tab.modelApplication.failure = nil
	tab.effort = config.RebindSessionEffort(modelConfig, snap.model, model, snap.effort)
	tab.model = model
	tab.Label = ctrl.Label()
	applyNormalizedRuntimeToTabLocked(tab, restoredRuntime)
	clearTabStartupError(tab)
	tab.Ready = true
	// Supersede any in-flight startup build: it would otherwise finish later,
	// pass its generation check, and overwrite the controller just installed.
	a.supersedeTabBuildLocked(tab)
	a.saveTabsLocked()
	a.mu.Unlock()
	// True subgraph rebuilds reuse the same controller pointer — never Close it.
	if oldCtrl != nil && oldCtrl != ctrl {
		retireReplacedController(oldCtrl, ctrl)
	}
	a.rememberTabSessionPath(tab, path)
	a.syncTabSessionIdentity(tab, ctrl)
	a.clearDeferredRebuildVersion(tab.ID, pendingSequence)
	a.notifyTabRuntimeRebuilt(tab)
	a.emitReady(a.ctx)
	return nil
}

func (a *App) buildSettingReplacementController(tab *WorkspaceTab, snap tabRuntimeSnapshot, runtime normalizedTabRuntime, model string, oldCtrl control.SessionAPI, reload bool) (control.SessionAPI, normalizedTabRuntime, string, error) {
	opts := boot.Options{
		Model: model, RequireKey: false,
		RuntimeReload:        boot.RuntimeReload{ForceFullRebuild: reload},
		StatsSource:          "desktop",
		ModuleResolver:       a.moduleResolver(),
		TaskStore:            a.taskStore(),
		OnConfigLoadWarnings: a.configLoadWarningsHandler(),
		Sink:                 snap.sink,
		WorkspaceRoot:        snap.workspaceRoot,
		SessionDir:           sessionDirForSnapshot(snap),
		SessionService:       a.desktopSessionService(sessionDirForSnapshot(snap)),
		EffortOverride:       cloneStringPtr(snap.effort),
		EffortModel:          snap.model,
		SharedHost:           a.lookupSharedHost(snap.sharedHostKey), BrowserTools: browserhost.Provider(a.browserExecutorForRuntime(tab.ID, snap.sink)),
		SharedSkillWatchService: a.sharedSkillWatchService(),
		PinnedContextLoader:     pinnedContextLoader(snap.workspaceRoot),
		BeforeInboxDispatch:     a.beforeInboxDispatch,
		OnSessionTitleChanged:   a.onSessionTitleChanged,
	}
	ctrl, err := a.buildDesktopControllerReplacement(tab, oldCtrl, opts)
	if err != nil {
		return nil, normalizedTabRuntime{}, "", err
	}
	ctrl.EnableInteractiveApproval()
	runtime.toolApprovalMode, err = teamPermissionForController(ctrl, runtime.toolApprovalMode)
	if err != nil {
		discardReplacementController(ctrl, oldCtrl)
		return nil, normalizedTabRuntime{}, "", err
	}
	applyTabModeToController(ctrl, runtime.tabMode())
	restored, err := normalizeRestoredControllerRuntime(ctrl, runtime)
	if err != nil {
		discardReplacementController(ctrl, oldCtrl)
		return nil, normalizedTabRuntime{}, "", err
	}
	return ctrl, restored, "", nil

}

// runtimeReloadSettingLabel is the settings-style label used in busy/lease
// error text and notices for an explicit runtime reload.
const runtimeReloadSettingLabel = "runtime reload"

// ReloadRuntime rebuilds the tab's agent runtime in place — tools, skills,
// commands, hooks, providers, and MCP servers are re-discovered from the
// current config — while the session carries over (transcript, approval
// grants, goal/recovery state, shared plugin Host) via boot.Rebuild. Active
// work or a held lease queues exactly one reload on the deferred-rebuild
// loop, which runs it once the tab is idle; a failure keeps the old
// controller fully usable.
func (a *App) ReloadRuntime(tabID string) error {
	if a.ctx == nil {
		return nil
	}
	tab := a.tabByID(tabID)
	if tab == nil || tab.ID != tabID {
		return fmt.Errorf("unknown tab %q", tabID)
	}
	// Same serialization as rebuildSetting: two build+swap sequences on the
	// same tab must not interleave.
	a.runtimeRebuildMu.Lock()
	err := a.reloadRuntimeTurnLocked(tab)
	a.runtimeRebuildMu.Unlock()
	if err == nil {
		return nil
	}
	var busy *rebuildBusyError
	if errors.As(err, &busy) || errors.Is(err, session.ErrWriterOwned) {
		// Queue exactly one reload per tab (the pending map coalesces
		// duplicates); the loop retries once the work finishes or the lease
		// clears.
		a.scheduleDeferredRebuild(tab.ID, deferredRuntimeReloadLabel)
		a.noticeForTab(tab.ID, "runtime reload queued: will run when the current work finishes")
		return nil
	}
	return err
}

// reloadRuntimeTurnLocked runs the in-place runtime reload for tab; callers
// hold runtimeRebuildMu (the deferred-rebuild retry loop also drives it).
func (a *App) reloadRuntimeTurnLocked(tab *WorkspaceTab) error {
	if a.ctx == nil {
		return nil
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	return a.rebuildSettingTurnLocked(runtimeReloadSettingLabel, tab, false, true)
}
