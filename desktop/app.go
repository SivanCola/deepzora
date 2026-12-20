package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SivanCola/deepzora/desktop/internal/browserops"
	"github.com/SivanCola/deepzora/desktop/internal/instanceidentity"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/historywork"
	"github.com/SivanCola/deepzora/internal/notify"
	"github.com/SivanCola/deepzora/internal/repair"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/skill/skillwatch"
	"github.com/SivanCola/deepzora/internal/taskmonitor"
)

// eventChannel is the host event name the frontend subscribes to for the
// agent's typed event stream. One channel carries every event kind; the payload's
// `kind` field discriminates — the desktop analogue of the serve transport's SSE
// `data:` frames.
const eventChannel = "agent:event"

func singleInstanceID() string { return instanceidentity.ForHome(config.DeepzoraHomeDir()) }

// App is the desktop frontend's command surface. Its exported methods
// (Submit/Cancel/ResolvePromptForSession/…) are registered as host RPC
// bindings. The app manages multiple WorkspaceTabs — each with its own controller
// scoped to a project workspace — and routes commands to the active tab. Events
// flow the other way: each tab's controller emits to a tabEventSink that
// forwards events tagged with tabId to the frontend as host events.
type App struct {
	localWeb          bool // Web reuses session execution without starting desktop background integrations.
	botChannels       botChannelState
	sessionExportMu   sync.Mutex
	sessionExports    map[string]*sessionExportJob
	ctx               context.Context
	host              nativeHost
	externalURLOpener func(string) error
	workspaceHub      *workspaceChangeHub
	// topicTitleMutationMu keeps the authoritative title commit and its Tab /
	// current presentation publication in the same order for manual and automatic
	// renames. It is never held by generic topic-state reads or other metadata.
	topicTitleMutationMu sync.Mutex
	// aiSessionTitleMu deduplicates explicit AI rename requests by durable
	// session identity. It never serializes different sessions.
	aiSessionTitleMu       sync.Mutex
	aiSessionTitleInFlight map[string]aiSessionTitleOperation
	// auxiliaryProviderGeneration invalidates bounded provider-only work when
	// model credentials/configuration or extension packages change. Cancellation
	// is an optimization; title CAS remains the final acceptance authority.
	auxiliaryProviderGeneration atomic.Uint64

	historyMaintenance                       historywork.Coordinator
	historyIdlePool                          session.IdlePool
	historyReaders                           desktopHistoryReaders
	catalogLifecycleMu                       sync.Mutex
	catalogCancel                            context.CancelFunc
	catalogContext                           context.Context
	catalogDone, catalogInitialReconcileDone chan struct{}
	catalogMetadataRequests                  chan struct{}        // guarded by catalogLifecycleMu
	catalogClosing                           *sessionCatalogClose // guarded by catalogLifecycleMu
	catalogRebuildMu                         sync.Mutex
	catalogRebuild                           *sessionCatalogRebuildFlight
	catalogRebuilding                        atomic.Bool
	shuttingDown                             atomic.Bool
	shutdownMu                               sync.Mutex
	shutdownCoordinator                      *desktopShutdownCoordinator
	// catalogRebuildJoinHook is test-only: it proves concurrent frontend callers
	// joined the published rebuild flight before its completion was released.
	catalogRebuildJoinHook func()
	// projectTreeCatalogRefreshHook is test-only: it proves runtime-only
	// navigation never falls back to the broad catalog refresh path.
	projectTreeCatalogRefreshHook func()

	// taskCtrl is the process-wide task-monitor control service (lazy; see
	// taskControl). One instance serializes control operations in-process.
	taskCtrl     *taskmonitor.ControlService
	taskCtrlOnce sync.Once

	// mu protects the tab map, tabOrder, activeTabID, and per-tab fields that are read
	// from bound methods. All bound methods that touch a controller use activeCtrl().
	mu          sync.RWMutex
	tabs        map[string]*WorkspaceTab
	tabOrder    []string
	activeTabID string
	readyHook   func()
	attachmentTargetState
	// tabSelectionMu serializes tab activation so a selection cannot overtake
	// the local-session snapshot that makes switching safe.
	tabSelectionMu sync.Mutex

	// Under mu, only the current activationGen and pending request/tab pair
	// may publish, prune previous tabs or signal readiness. Superseding an
	// activation invalidates every older completion.
	topicActivationState
	// activationEventHook is test-only: when set it replaces the
	// "topic:activation" runtime event emission so tests capture events
	// synchronously. Set before starting concurrent work, never mutate after.
	activationEventHook func(TopicActivationEvent)
	// tabBuildStartHook is test-only: called at the top of every tab
	// controller build (even already-superseded ones) so ordering tests can
	// gate builds. Same set-before-concurrency rule.
	tabBuildStartHook func(tabID string)
	// configLoadForRootHook is test-only: called from the background meta
	// extras refresh so tests can prove MetaForTab itself never loads config.
	configLoadForRootHook func(root string)

	// runtimeByID/runtimeBySessionKey form the process-local ownership registry.
	// App.mu guards both maps and every desktopSessionRuntime field.
	runtimeByID         map[string]*desktopSessionRuntime
	runtimeBySessionKey map[string]*desktopSessionRuntime
	// sessionServices contains one SessionID-only registry for the whole local
	// Desktop host. desktopSessions owns its persistence and navigation state.
	sessionServicesMu      sync.Mutex
	sessionServices        map[string]*session.Service
	projectSessionServices map[string]*session.Service
	teamState              desktopTeamState
	secretMaskState        appSecretMask
	// skillWatch is the one skill-watch service this host shares across every
	// controller build, so the host owns a single watcher helper process
	// instead of one per rebuild. Created on first use; closed, never cleared, at shutdown.
	skillWatchMu sync.Mutex
	skillWatch   *skillwatch.Service
	desktopPersistenceState

	// Startup readers and writers (including recovery GC) must wait until
	// tabsRestored closes. A pre-restore snapshot could replace every saved
	// tab with an empty list or delete its session.
	tabsRestored chan struct{}

	// Tests install projectTreeChangedHook before startup. Read it lock-free
	// because emitProjectTreeChanged may already hold a.mu.
	projectTreeChangedHook func()
	projectTreeRuntime     projectTreeRuntimeState
	runtimeStateProjection desktopRuntimeProjection

	// singleSurfaceMu serializes open/reuse plus visible-tab pruning for the
	// one-conversation layout so overlapping navigation cannot remove the tab
	// another navigation is still activating.
	singleSurfaceMu sync.Mutex
	// worktreeMergeMu serializes the inspect-confirm-merge/finalize mutation
	// boundary. Git identities are still revalidated after workspace leases are
	// acquired; this mutex only prevents duplicate in-process host calls.
	worktreeMergeMu sync.Mutex
	// Acquire reservations before App.mu and hold through publication.
	// Merges cover both roots. Cleanup covers the full allocation until removal.
	worktreeReservations worktreeRuntimeReservations
	// navigationIntent linearizes frontend intent publication with the final
	// merged-worktree removal before the runtime mutation barrier and App.mu.
	navigationIntent navigationIntentFence

	// Serialize visible and detached session removal through snapshot and
	// unlink. Snapshot outside a.mu while keeping concurrent deletion and
	// workspace removal away from the same files.
	sessionRemovalMu sync.Mutex

	// Serialize build/swap, teardown and MCP reconfiguration so two builds
	// cannot both publish. Acquire runtimeRebuildMu → optional extensionBuildMu
	// → runtimeAdmissionMu → App.mu → host/registry.
	runtimeRebuildMu sync.Mutex
	// Turn admission and async build publication take read access. Teardown
	// and MCP mutation take write access under runtimeRebuildMu. Readers must
	// never acquire runtimeRebuildMu, which would deadlock a queued writer.
	runtimeAdmissionMu sync.RWMutex
	appLifecycleTestHooks
	// modelSwitchTimingHook is test-only. Production diagnostics use the same
	// sanitized timing record through debug logging.
	modelSwitchTimingHook func(modelSwitchTiming)
	// rebindCandidateHook is test-only. It exposes deterministic transaction
	// boundaries without weakening the production lock order. Set it before
	// starting a rebind and never mutate it until that rebind returns.
	rebindCandidateHook func(string) error
	// providerCatalogBeforeCredentialLockHook is test-only. It pauses catalog
	// compare-and-apply after its optimistic credential snapshot but before the
	// shared credential lock and authoritative re-read.
	providerCatalogBeforeCredentialLockHook func(string)

	// tryRunMu guards tryRunCancel — the cancel handle for the single
	// in-flight settings-page subagent try run (TrySubagentProfile /
	// CancelTrySubagentProfile).
	tryRunMu     sync.Mutex
	tryRunCancel context.CancelFunc

	// updaterOperationMu guards the single native download/install operation.
	// Checks are read-only and may overlap; cache mutation and installation fail
	// fast when another updater operation is already active.
	updaterOperationMu sync.Mutex
	updaterOperationID string

	// deferredRebuild tracks tabs whose settings were saved but whose runtime
	// could not refresh because the session lease was held by another process.
	deferredRebuild deferredRebuildState

	// detachedSessions keeps live session runtimes whose visible tab was closed.
	// It is process-local by design: shutdown closes every detached controller.
	detachedSessions map[string]*WorkspaceTab

	// Share one plugin host per workspace root across tabs and controllers.
	// The first Acquire starts its MCP processes and the last Release stops them.
	sharedHosts   map[string]*sharedPluginHost
	sharedHostsMu sync.Mutex
	// extensionGeneration fences off-lock shared-host boot against MCP mutations;
	// stale generations abandon publication instead of restoring old tools.
	extensionGeneration atomic.Uint64
	extensionBuildMu    sync.RWMutex

	// tabsSaveMu serializes writes to desktop-tabs.json and its fixed .tmp path.
	tabsSaveMu             sync.Mutex
	tabsSaveVersion        uint64                     // protected by mu; assigned when collecting a snapshot
	tabsLastWrittenVersion uint64                     // protected by tabsSaveMu
	tabsFileExtra          map[string]json.RawMessage // protected by tabsSaveMu; unknown top-level persistence fields

	desktopLocale atomic.Int32
	desktopShell  desktopShellRuntimeState

	mediaTokens    *mediaTokenStore
	presentPreview *workspacePreviewOrigin

	metrics atomic.Pointer[metricsAggregator] // non-nil only when desktop.metrics is opted in; swapped live by SetDesktopMetrics

	notificationSenderOnce sync.Once
	notificationSender     notify.Sender

	runtimeEvents  asyncRuntimeEmitter
	mcpAppsSandbox mcpAppsSandbox

	// terminals owns local PTY/ConPTY sessions. It is intentionally separate
	// from chat runtimes: terminal lifecycle must never acquire App.mu or the
	// controller rebuild locks while process I/O is blocked.
	terminals *terminalManager

	modelSettingsSubmitMu     sync.Mutex
	modelSettingsReceipts     map[string]modelSettingsReceipt
	modelSettingsReceiptOrder []string

	// promptHistoryTape is a lazy, cursor-addressed view of prompt history. It
	// stores session order and per-session parsed entries only after that session is
	// reached by ↑ navigation. See ScanPromptHistory.
	promptHistoryMu   sync.Mutex
	promptHistoryTape *promptHistoryTape

	skillRootsMu    sync.Mutex
	skillRootsCache skillRootsCache

	heartbeat     *HeartbeatEngine // scheduled heartbeat tasks; nil until startup
	lifecycle     desktopLifecycleRuntime
	startupHealth desktopStartupHealth
	// hostShell is non-nil only under the Electron shell (--host-rpc).
	hostShell *hostShellBridge
	// browserExecutors are per-tab browser grants over the shell; browserOps is
	// the durable write ledger shared by all of them. Both lazily created.
	browserExecMu    sync.Mutex
	browserExecutors map[string]*hostBrowserExecutor
	browserOps       *browserops.Ledger
	// Browser operations and lifecycle invalidation have separate lock domains.
	filePreviews fileBrowserPreviewRegistry
	// browserControl is the shell-pushed switch that decides whether new
	// sessions may drive the built-in browser at all.
	browserControl browserControl
}

// jsProfilingMiddleware opts every asset response into the JS Self-Profiling
// document policy so the frontend performance monitor can attach sampled stacks
// to long-task reports. Chromium honors both the header and the API; other
// engines degrade to unattributed reports.
func (a *App) jsProfilingMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Document-Policy", "js-profiling")
			next.ServeHTTP(w, r)
		})
	}
}

// NewApp constructs the bound object. Tabs are restored in startup from the
// last session's desktop-tabs.json.
func NewApp() *App {
	a := &App{
		tabs:                    map[string]*WorkspaceTab{},
		runtimeByID:             map[string]*desktopSessionRuntime{},
		runtimeBySessionKey:     map[string]*desktopSessionRuntime{},
		sessionServices:         map[string]*session.Service{},
		aiSessionTitleInFlight:  map[string]aiSessionTitleOperation{},
		desktopPersistenceState: newDesktopPersistenceState(),
		detachedSessions:        map[string]*WorkspaceTab{},
		mediaTokens:             newMediaTokenStore(),
		presentPreview:          newWorkspacePreviewOrigin(),
		worktreeReservations: worktreeRuntimeReservations{
			cleanup: map[string]struct{}{},
			merge:   map[string]struct{}{},
		},
	}
	a.desktopShell.trayState = "probing"
	a.desktopShell.coordinator = newDesktopShellCoordinator(a)
	a.workspaceHub = newWorkspaceChangeHub(a)
	a.terminals = newTerminalManager(a)
	return a
}

func (a *App) bootContext() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

// Platform exposes the native OS to the frontend so chrome/layout affordances can
// stay platform-scoped instead of relying on browser user-agent guesses.
func (a *App) Platform() string {
	return goruntime.GOOS
}

// startup runs once the shell's renderer is up, before the frontend can issue
// any bound call. It stores the service-lifetime context, then kicks off the
// initialization in a background goroutine so the page loads immediately.
func (a *App) startup(ctx context.Context) {
	startupModules := a.desktopModuleSelection()
	if startupModules.TeamEnabled() {
		a.ensureTeamSecretMasking()
		a.restoreTeamSecrets(ctx)
	}
	a.ctx = ctx
	a.shuttingDown.Store(false)
	a.initializeDesktopSessionRoot()
	// Only the process that claimed the pre-shell diagnostics lock consumes
	// lifecycle evidence.
	initializeLifecycleDiagnostics(a)
	a.desktopShell.coordinator.start(ctx)
	a.lifecycle.tracker.markAsync("ready")
	a.enableDeferredRebuildRetry()
	// Historical bodies are prepared only when a reader requests them.
	a.mu.Lock()
	a.tabsRestored = make(chan struct{})
	a.mu.Unlock()
	a.startDesktopSessionRecovery(ctx)

	if cfg, err := config.Load(); err == nil && cfg.DesktopMetrics() && version != "dev" && !a.localWeb {
		a.metrics.Store(newMetricsAggregator(config.MemoryUserDir()))
		a.recordSettingsMetricsSnapshot(cfg)
	}
	a.recordPreviousRunDiagnostics()

	a.heartbeat = newHeartbeatEngine(a)

	go a.restoreOrBuildTabs()
	a.startModuleBackgroundServices(startupModules)
	a.startDesktopPersistenceReconciliation()
	a.registerHistoryIndexEvents()
	a.startSessionCatalog()
	if !a.localWeb {
		a.goSafe("sendStartupPing", a.sendStartupPing)
		a.goSafe("flushMetrics", a.flushMetrics)
		a.goSafe("flushPendingCrash", a.flushPendingCrash)
	}
}

// shutdown snapshots all tabs, saves the final window geometry, and closes tabs.
func (a *App) shutdown(ctx context.Context) {
	_, _ = a.requestShutdown(ctx, shutdownRequest{
		RequestID: newDesktopLifecycleRunID(),
		Reason:    shutdownReasonUserQuit,
	})
}

// domReady is called (via the shell's DOMReady hook) after the renderer
// finishes loading its DOM but before the hidden window is presented. It
// restores saved geometry, then delegates presentation to the shell
// coordinator.
func (a *App) domReady(_ context.Context) {
	if a.desktopShell.coordinator != nil {
		a.desktopShell.coordinator.markDOMReady()
	}

	a.restoreWindowGeometry()
	a.showMainWindowFrom("startup_dom_ready")
}

func (a *App) completeFrontendStartup() {
	a.markDesktopHealthy()
	ctx := a.ctx
	a.goSafe("recordHealthyConfig", func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return
		}
		if err := a.commitPendingUpdateHealth(); err != nil {
			slog.Warn("desktop: commit healthy update", "err", err)
		}
		if err := repair.RecordHealthyConfig(version); err != nil {
			slog.Debug("desktop: record last-known-good config", "err", err)
		}
	})
}

// ReportDesktopWebViewReady is the content-process heartbeat. DOMReady proves
// navigation completed; this bound call additionally proves that React and the
// host bridge are responsive after a renderer reload.
func (a *App) ReportDesktopWebViewReady() {
	if a == nil || a.shuttingDown.Load() || a.desktopShell.forceQuit.Load() {
		return
	}
	if a.desktopShell.coordinator != nil {
		first, healthy := a.desktopShell.coordinator.markFrontendHeartbeat(time.Now())
		if first {
			a.goSafe("startDesktopTrayAfterFrontendReady", func() { a.startTray() })
		}
		if healthy {
			a.completeFrontendStartup()
		}
	}
}

func (a *App) commitPendingUpdateHealth() error {
	if a == nil || strings.TrimSpace(a.startupHealth.healthyUpdateCreatedAt) == "" ||
		strings.TrimSpace(a.startupHealth.healthyUpdateTransactionID) == "" {
		return nil
	}
	return markPendingUpdateHealthyAfterReady(
		version,
		a.startupHealth.healthyUpdateCreatedAt,
		a.startupHealth.healthyUpdateTransactionID,
	)
}

// desktopStartupHealth binds diagnostics and update confirmation to one launch.
type desktopStartupHealth struct {
	// diagnosticsOwner is acquired before the shell connects so startup
	// ordering cannot let a second-instance handoff create lifecycle evidence.
	diagnosticsOwner        bool
	diagnosticsOwnerRelease func()
	diagnosticsConfigLoaded bool
	diagnosticsTelemetry    bool
	// Healthy-update identity is captured before the shell connects. A process may
	// commit only the complete probationary transaction it actually booted from,
	// never a rewritten or later same-version retry.
	healthyUpdateCreatedAt     string
	healthyUpdateTransactionID string
	// startupReady records that React rendered and the host bridge heartbeat
	// succeeded. DOM navigation alone is not application health.
	startupReady atomic.Bool
}
