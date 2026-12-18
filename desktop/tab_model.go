package service

import (
	"fmt"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/browserhost"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/extension/providerext"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/provider"
)

// ModelInfo is one (provider, model) the bottom switcher can pick. Ref ("provider/
// model") is what SetModel takes; Provider/Model are for display.
type ModelInfo struct {
	ModelDisplayName string `json:"modelDisplayName,omitempty"`
	BrandID          string `json:"brandId,omitempty"`
	Ref              string `json:"ref"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	Current          bool   `json:"current"`
	ContextWindow    int    `json:"contextWindow,omitempty"`
	Vision           bool   `json:"vision,omitempty"`
	DisplayName      string `json:"displayName,omitempty"`
}

type EffortInfo struct {
	Options   []provider.ReasoningOption `json:"options,omitempty"`
	Supported bool                       `json:"supported"`
	Current   string                     `json:"current"`
	Default   string                     `json:"default"`
	Levels    []string                   `json:"levels"`
}

// Models flattens the configured providers into their (provider, model) pairs —
// the switcher's options — marking the active one. A vendor with a `models` list
// yields one entry per model, all sharing the same endpoint/key. Unconfigured
// providers are skipped. Result is non-nil: the frontend reads .length, so a nil
// slice (JSON null) would crash the switcher on an empty list.
func (a *App) Models() []ModelInfo {
	return a.ModelsForTab("")
}

// mergeExtensionModelInfos adds namespaced plugin models from the controller's
// merged provider catalog. Base descriptors are already represented by out;
// plugin refs need no provider-access gate because enabling the package grants
// access. A nil catalog leaves the config-backed list untouched.
func mergeExtensionModelInfos(out []ModelInfo, catalog []provider.Descriptor, curModel string) []ModelInfo {
	if len(catalog) == 0 {
		return out
	}
	seen := make(map[string]bool, len(out)+len(catalog))
	for _, info := range out {
		seen[info.Ref] = true
	}
	for _, d := range catalog {
		ref := strings.TrimSpace(d.Ref)
		owner := providerext.PluginRefOwner(ref)
		if ref == "" || owner == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		providerName := "plugin/" + owner
		model := strings.TrimPrefix(ref, providerName+"/")
		out = append(out, ModelInfo{Ref: ref, Provider: providerName, Model: model, Current: ref == curModel})
	}
	return out
}

// extensionModelDescriptor finds a plugin-namespaced ref in a controller's
// merged catalog: an exact match, or the prefix form where ref names the
// provider and the descriptor adds the model segment. Non-plugin refs never
// match — they belong to the config catalog.
func extensionModelDescriptor(catalog []provider.Descriptor, ref string) (provider.Descriptor, bool) {
	ref = strings.TrimSpace(ref)
	if providerext.PluginRefOwner(ref) == "" {
		return provider.Descriptor{}, false
	}
	for _, d := range catalog {
		if d.Ref == ref || strings.HasPrefix(d.Ref, ref+"/") {
			return d, true
		}
	}
	return provider.Descriptor{}, false
}

func modelProviderAccessAllowed(access []string, name string) bool {
	if access == nil {
		return true
	}
	name = strings.TrimSpace(name)
	for _, candidate := range access {
		if strings.TrimSpace(candidate) == name {
			return true
		}
	}
	return false
}

// providerCatalogForTab returns the tab controller's merged provider catalog
// (extension sidecar providers over the config base), or nil when the tab has
// no live controller or no sidecar declared providers.
func (a *App) providerCatalogForTab(tab *WorkspaceTab) []provider.Descriptor {
	if tab == nil {
		return nil
	}
	if ctrl := a.controllerForTab(tab); ctrl != nil {
		return ctrl.ProviderCatalog()
	}
	return nil
}

// SetModel switches the active model and carries the current conversation into the
// new model's session, so the chat continues seamlessly and subsequent turns use
// the new model. No-op if name is already active or the controller is down.
func (a *App) SetModel(name string) error {
	return a.SetModelForTab("", name)
}

type modelSwitchTiming struct {
	Total          time.Duration
	LockWait       time.Duration
	Prepare        time.Duration
	Config         time.Duration
	Snapshot       time.Duration
	Build          time.Duration
	LeaseAndResume time.Duration
	SwapAndPersist time.Duration
	Outcome        string
}

func (a *App) SetModelForTab(tabID, name string) (retErr error) {
	if name == "" {
		return nil
	}

	if a.ctx == nil {
		return nil
	}
	tab := a.tabByID(tabID)
	if tab == nil {
		return nil
	}
	pendingSequence := a.deferredRebuildSequence(tab.ID)
	a.mu.RLock()
	currentModel := tab.model
	a.mu.RUnlock()
	if name == currentModel {
		return nil
	}
	timing := modelSwitchTiming{}
	totalStarted := time.Now()
	defer a.recordModelSwitchTiming(tab.ID, &timing, totalStarted, &retErr)
	// Same build+swap shape as rebuildSetting; hold the same lock so a settings
	// rebuild (manual or from the deferred-rebuild retry loop) and a model
	// switch cannot interleave on one tab.
	stageStarted := time.Now()
	a.runtimeRebuildMu.Lock()
	timing.LockWait = time.Since(stageStarted)
	defer a.runtimeRebuildMu.Unlock()
	stageStarted = time.Now()
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	if err := a.prepareModelSwitch(tab); err != nil {
		return err
	}
	timing.Prepare = time.Since(stageStarted)
	// Snapshot the tab profile under a.mu: SetModeForTab/SetGoalForTab and the
	// event sink write these fields under the lock while this rebuild runs
	// off-lock.
	stageStarted = time.Now()
	snap := a.tabRuntimeSnapshot(tab)
	runtime := snap.normalizedRuntime()
	name, effortOverride, err := a.resolveModelSwitch(tab, snap, name)
	if err != nil {
		return err
	}
	timing.Config = time.Since(stageStarted)

	stageStarted = time.Now()
	oldCtrl := a.controllerForTab(tab)
	if oldCtrl != nil {
		if err := a.snapshotTabForAction(tab, "changing model"); err != nil {
			return err
		}
	}
	timing.Snapshot = time.Since(stageStarted)

	stageStarted = time.Now()
	newCtrl, err := a.buildModelReplacement(tab, oldCtrl, snap, name, effortOverride)
	if err != nil {
		return err
	}
	timing.Build = time.Since(stageStarted)

	configureControllerRuntime(newCtrl, oldCtrl, runtime)

	stageStarted = time.Now()
	restoredRuntime, err := normalizeRestoredControllerRuntime(newCtrl, runtime)
	if err != nil {
		discardReplacementController(newCtrl, oldCtrl)
		return err
	}
	timing.LeaseAndResume = time.Since(stageStarted)
	stageStarted = time.Now()
	a.mu.Lock()
	if err := a.validateTabReplacementLocked(tab, "switching model"); err != nil {
		// The tab was closed/replaced while we built the new controller off-lock;
		// adopting it now would leak the runtime onto an orphaned tab and pin the
		// session lease forever.
		a.mu.Unlock()
		discardReplacementController(newCtrl, oldCtrl)
		return err
	}
	if err := activateReplacementController(oldCtrl, newCtrl); err != nil {
		a.mu.Unlock()
		discardReplacementController(newCtrl, oldCtrl)
		return fmt.Errorf("switching model: activate replacement runtime: %w", err)
	}
	tab.Ctrl = newCtrl
	tab.model = name
	tab.effort = cloneStringPtr(effortOverride)
	tab.Label = newCtrl.Label()
	applyNormalizedRuntimeToTabLocked(tab, restoredRuntime)
	// Supersede any in-flight startup build: it would otherwise finish later,
	// overwrite this controller, and release/steal the tab's session lease.
	a.supersedeTabBuildLocked(tab)
	a.saveTabsLocked()
	a.mu.Unlock()
	if oldCtrl != nil {
		retireReplacedController(oldCtrl, newCtrl)
	}
	// A refresh queued during this build still owns its newer sequence.
	a.clearDeferredRebuildVersion(tab.ID, pendingSequence)
	// A model switch changes the pricing context; discard the session-local
	// automatic wallet hint and let the next balance response rebind it.
	tab.clearRuntimeDisplayCurrency()
	a.notifyTabRuntimeRebuilt(tab)
	timing.SwapAndPersist = time.Since(stageStarted)
	return nil
}

// The caller holds runtimeRebuildMu and the tab turn-start lock. Workspace
// validation may rebind the runtime, so check busy work again after attachment.
func (a *App) prepareModelSwitch(tab *WorkspaceTab) error {
	prevPath := a.sessionPathForSettingsRebuild(tab)
	if a.controllerForTab(tab) == nil && prevPath != "" {
		a.attachExistingSessionRuntime(tab, prevPath, a.ctx)
	}
	if err := rebuildControllerActiveWorkErrorFor(a.controllerForTab(tab), "model"); err != nil {
		return err
	}
	if err := a.validateTabControllerWorkspace(tab); err != nil {
		return err
	}
	prevPath = a.sessionPathForSettingsRebuild(tab)
	if a.controllerForTab(tab) == nil && prevPath != "" && a.attachExistingSessionRuntime(tab, prevPath, a.ctx) {
		if err := rebuildControllerActiveWorkErrorFor(a.controllerForTab(tab), "model"); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) resolveModelSwitch(tab *WorkspaceTab, snap tabRuntimeSnapshot, name string) (string, *string, error) {
	cfg, err := config.LoadForRoot(snap.workspaceRoot)
	if err != nil {
		return "", nil, err
	}
	if entry, ok := cfg.ResolveModel(name); ok {
		if !modelProviderAccessAllowed(cfg.Desktop.ProviderAccess, entry.Name) {
			return "", nil, fmt.Errorf("model %q is not available because provider %q is not added", name, entry.Name)
		}
		name = entry.Name + "/" + entry.Model
	} else if extension, found := extensionModelDescriptor(a.providerCatalogForTab(tab), name); found {
		name = extension.Ref
	} else {
		return "", nil, fmt.Errorf("unknown model %q", name)
	}
	return name, config.RebindSessionEffort(cfg, snap.model, name, snap.effort), nil
}

func (a *App) buildModelReplacement(tab *WorkspaceTab, oldCtrl control.SessionAPI, snap tabRuntimeSnapshot, name string, effortOverride *string) (control.SessionAPI, error) {
	// Preserve the shared plugin host across controller rebuilds — the tab
	// stays in the same workspace root, so MCP processes must not be restarted.
	sharedHost := a.lookupSharedHost(snap.sharedHostKey)

	return a.buildDesktopControllerReplacement(tab, oldCtrl, boot.Options{
		RuntimeReload:        boot.RuntimeReload{SystemPromptPolicy: boot.PreserveSystemPrompt},
		Model:                name,
		RequireKey:           false,
		StatsSource:          "desktop",
		ModuleResolver:       a.moduleResolver(),
		TaskStore:            a.taskStore(),
		OnConfigLoadWarnings: a.configLoadWarningsHandler(),
		Sink:                 snap.sink,
		WorkspaceRoot:        snap.workspaceRoot,
		SessionDir:           sessionDirForSnapshot(snap),
		SessionService:       a.desktopSessionService(sessionDirForSnapshot(snap)),
		EffortOverride:       cloneStringPtr(effortOverride),
		SharedHost:           sharedHost, BrowserTools: browserhost.Provider(a.browserExecutorForRuntime(tab.ID, snap.sink)),
		SharedSkillWatchService: a.sharedSkillWatchService(),
		MCPHostProfile:          plugin.HostProfileDesktopApps,
		PinnedContextLoader:     pinnedContextLoader(snap.workspaceRoot),
		BeforeInboxDispatch:     a.beforeInboxDispatch,
		OnSessionTitleChanged:   a.onSessionTitleChanged,
		// Keep the private temporary directory across model switches (#7575).
		SessionTemp: sessionTempFromController(oldCtrl),
	})
}
