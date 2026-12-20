// Package boot assembles a ready-to-drive control.Controller from configuration:
// it loads config, resolves the model(s), builds the tool registry (built-ins +
// plugins), wires the permission gate, and constructs the executor — optionally
// wrapping it in a two-model Coordinator. It is the one place that turns "what the
// user configured" into "a Controller a frontend can drive", so every frontend —
// the terminal TUI, the HTTP/SSE server, the desktop webview — shares the exact
// same assembly instead of each re-deriving it. Frontends pass only a sink and a
// couple of run knobs; everything else comes from config.
package boot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/SivanCola/deepzora/internal/ablation"
	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/capability"
	"github.com/SivanCola/deepzora/internal/command"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/environment"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/extension"
	"github.com/SivanCola/deepzora/internal/extension/dispatch"
	"github.com/SivanCola/deepzora/internal/extension/protocol"
	"github.com/SivanCola/deepzora/internal/extension/providerext"
	"github.com/SivanCola/deepzora/internal/extension/sidecar"
	"github.com/SivanCola/deepzora/internal/extension/uihub"
	"github.com/SivanCola/deepzora/internal/gitcmd"
	"github.com/SivanCola/deepzora/internal/guardian"
	"github.com/SivanCola/deepzora/internal/history"
	"github.com/SivanCola/deepzora/internal/hook"
	"github.com/SivanCola/deepzora/internal/imageinput"
	"github.com/SivanCola/deepzora/internal/installsource"
	"github.com/SivanCola/deepzora/internal/jobs"
	"github.com/SivanCola/deepzora/internal/lsp"
	"github.com/SivanCola/deepzora/internal/mcplaunch"
	"github.com/SivanCola/deepzora/internal/memory"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/outputstyle"
	"github.com/SivanCola/deepzora/internal/permission"
	"github.com/SivanCola/deepzora/internal/persistentshell"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/productdocs"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sandbox"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/sessioncontext"
	"github.com/SivanCola/deepzora/internal/sessiontemp"
	"github.com/SivanCola/deepzora/internal/skill"
	"github.com/SivanCola/deepzora/internal/skill/skillwatch"
	"github.com/SivanCola/deepzora/internal/stats"
	"github.com/SivanCola/deepzora/internal/subagentpersist"
	"github.com/SivanCola/deepzora/internal/taskmonitor"
	"github.com/SivanCola/deepzora/internal/tool"
	"github.com/SivanCola/deepzora/internal/tool/builtin"
	"github.com/SivanCola/deepzora/internal/tool/sessiontool"
)

// ErrUnknownModel is returned by Build when the configured model can't be
// resolved to a provider — e.g. a default_model left over from a renamed or
// removed provider. Callers can detect it (errors.Is) to re-run setup.
var ErrUnknownModel = errors.New("unknown model")

// Options carries the per-run knobs a frontend chooses; everything else is
// read from configuration. Model "" falls back to default_model; MaxSteps 0
// uses automatic execution; RequireKey fails fast on a missing key.
// BuiltinToolSelection overrides [tools].enabled for one engine instance.
// A nil pointer inherits the configured list and its legacy empty-means-all
// contract. A non-nil selection with an empty Enabled list registers no
// built-in tools at all.
type BuiltinToolSelection struct {
	Enabled []string
}

type Options struct {
	// Modules overrides module availability for this instance. Nil calls
	// ModuleResolver (when provided) or keeps all modules enabled for direct
	// legacy assembly callers.
	Modules *modules.Selection
	// ModuleResolver computes module availability after config resolution.
	ModuleResolver func(*config.Config) *modules.Selection
	// Paths isolates configuration, sessions, caches, memory and archives for
	// one embedded engine instance. Nil keeps the legacy process-wide paths.
	Paths *config.InstancePaths
	// HostSecretPaths adds host-owned credential namespaces protected only for
	// this engine instance. Hosts that keep secrets outside Deepzora's default
	// home (for example Desktop team slots) pass them here instead of mutating
	// the process-wide secrets registry.
	HostSecretPaths []string
	// ToolCeiling caps every tool this instance may register or execute. Nil
	// means no application ceiling. Entries use agent-preset syntax (exact
	// names, globs, mcp:<server>, mcp:*); presets and modules can only narrow
	// it further. An empty non-nil slice admits no tools at all.
	ToolCeiling []string
	// LookupEnv supplies environment reads used during assembly (currently the
	// SHELL label). Nil keeps the process environment; hosts/SDKs can inject a
	// private map so two engine instances do not depend on process env changes.
	LookupEnv func(string) string
	// BuiltinTools replaces the configured built-in tool selection for this
	// engine instance. Non-nil with an empty Enabled list disables all built-in
	// tools explicitly; non-built-in tools (MCP, plugins, modules) are separate.
	BuiltinTools *BuiltinToolSelection
	// ToolCatalog supplies the built-in tool templates for this engine instance.
	// Nil uses the process-wide default catalog. Hosts can pass a cloned catalog
	// with instance-specific tool removals/additions.
	ToolCatalog *tool.Catalog
	// TeamSeat is supplied only by the local Desktop Team host.
	TeamSeat        control.TeamSeat
	BackgroundScope *jobs.SessionBackgroundScope
	Model           string
	MaxSteps        int
	MaxStepsKey     string
	RequireKey      bool
	Sink            event.Sink
	// EffortOverride is a session-local reasoning effort override. Nil means use
	// the resolved provider config; a non-nil empty string means provider default.
	EffortOverride *string
	// EffortModel binds an inherited override to its original model. Empty
	// means this build received an explicit selection for Options.Model.
	EffortModel string
	// ConfigSnapshot is an optional, caller-owned immutable configuration for
	// this assembly. Desktop passes the snapshot used to resolve the selection
	// so a concurrent settings edit cannot change another role halfway through.
	ConfigSnapshot *config.Config
	// PermissionAllow adds process-local allow rules (for example CLI
	// --allowed-tools). They override configured ask rules but never deny rules
	// and are not persisted.
	PermissionAllow []string
	// AdditionalDirs grants this session's file writers and sandboxed shell
	// access to extra directories without changing persisted sandbox config.
	AdditionalDirs []string
	// Stderr is the writer for diagnostic warnings and plugin subprocess
	// stderr output. When nil, defaults to os.Stderr. Interactive terminal
	// frontends must provide a private diagnostic writer (or io.Discard) so
	// background output cannot corrupt the TUI's terminal raw mode.
	Stderr io.Writer
	// WorkspaceRoot is the project root directory for config, skills, memory,
	// commands, hooks, and tool confinement. When empty, the current working
	// directory is used (CLI default). Desktop tabs pass their project root here
	// so each tab loads its own config/skills/hooks without changing the process
	// cwd — enabling concurrent multi-project sessions.
	WorkspaceRoot string
	// StatsSource labels this frontend's usage records (desktop/cli/serve).
	// Empty disables usage recording for this controller.
	StatsSource string
	TaskStore   taskmonitor.WriteStore // Authoritative store, never a SQLite catalog.
	// OnConfigLoadWarnings accepts resilient-loader warnings. Returning true
	// lets boot suppress the duplicate migration diagnostic.
	OnConfigLoadWarnings func([]string) bool
	// ExtraPlugins are session-scoped MCP servers supplied by a host transport
	// (for example ACP session/new). They are connected eagerly for this
	// controller but are not persisted to deepzora.toml.
	ExtraPlugins []plugin.Spec
	// DisableFullTrustPlugins keeps an embedded application from starting
	// plugin- or configuration-declared full-trust processes: installed v2
	// extension runtimes, command hooks, and local stdio MCP servers. Skills,
	// commands, prompts, themes, remote HTTP/SSE MCP servers, and explicit
	// host-supplied ExtraPlugins/Options.MCPServers remain available.
	DisableFullTrustPlugins bool
	// ExtraTools are in-process tools supplied by the embedding host. They are
	// registered under the instance's tool admission (application ToolCeiling
	// and preset) and reached through use_capability as tool:<name>, leaving
	// the provider-visible schema stable. Names must not shadow built-ins,
	// host-control/team tools, or the mcp__ namespace.
	ExtraTools []tool.Tool
	// SessionDir overrides where persisted chat transcripts are written. When
	// empty, the shared CLI/global session directory is used.
	SessionDir string
	// SessionService is shared by all controllers on one host. Rebuild injects
	// the previous service/runtime so model changes keep the immutable session
	// identity and writer owned by the same SessionRuntime.
	SessionService       *session.Service
	SessionCreateService *session.Service
	SessionRuntime       *session.Runtime
	SessionCreateOptions session.CreateOptions
	// SessionToolScope restricts shared-catalog reads to current host membership.
	SessionToolScope sessiontool.Scope
	// HistorySources adds host-authorized catalogs for global history search.
	HistorySources []history.Source
	// AgentPreset is the initial selection when no session identity is inherited.
	AgentPreset string
	// AgentPresetOverride explicitly selects a preset on a blank session.
	// Empty and "default" both select the default; history locks selection.
	AgentPresetOverride *string
	// AgentPresetSource reads identity before assembly without binding the
	// controller. The host subsequently opens this ref with OpenSession.
	AgentPresetSource *session.SessionRef
	// SharedHost is an optional plugin.Host shared across controllers for the
	// same workspace root. When set, boot.Build reuses its running clients
	// instead of creating new subprocesses, and the caller manages the host's
	// lifecycle. When nil, Build creates and owns a new host as before.
	SharedHost *plugin.Host
	// SharedSkillWatchService is a caller-owned host watcher; nil gives Build its own.
	SharedSkillWatchService *skillwatch.Service
	// MCPHostProfile is the capability surface for hosts Build creates;
	// ignored when SharedHost is set (it fixed its own profile).
	MCPHostProfile plugin.HostProfile
	// ApprovalTimeout bounds how long a tool-approval or ask prompt blocks for a
	// user decision. Zero (default) waits forever — correct for an interactive
	// terminal. Headless/bot frontends pass a positive value so an unanswered
	// prompt can't wedge the session indefinitely (#4626, #4402).
	ApprovalTimeout time.Duration
	// HeadlessApprovalMode selects the non-interactive tool-approval contract
	// (control.ToolApprovalWorkspaceWrite/DontAsk/Yolo) applied to every headless-only gate
	// this boot constructs: the top-level executor, delegated children,
	// writer-capable skill sub-agents, and the planner runner. Empty (or "ask")
	// keeps the default fail-closed headless gate. Callers that later call
	// Controller.ApplyHeadlessApprovalMode with a
	// different mode than they passed here should also pass it here, or
	// sub-agent gates will not match the parent executor's mode.
	HeadlessApprovalMode string
	OnSessionRotation    func(context.Context, control.SessionRotationRequest) (control.SessionRotationPlan, error)
	BeforeInboxDispatch  func(*control.Controller) (func(), error)
	// OnSessionTitleChanged lets a host project the committed event-log title
	// into current presentation state and refresh notifications after the current
	// conversation renames itself through set_session_title.
	OnSessionTitleChanged sessiontool.TitleChangedFunc
	// FileOverlay and TerminalRunner let a host transport (ACP) serve file
	// content from editor buffers and run foreground bash in a host terminal.
	// Both only change where tool I/O happens — tool names, descriptions, and
	// schemas stay byte-identical, so the provider-visible surface is unchanged.
	FileOverlay    builtin.FileOverlay
	TerminalRunner builtin.TerminalRunner
	// DisableSkillWatch suppresses OS file-watch helpers for this build. SDK
	// hosts default to no background watcher so the library never starts a
	// second executable for the host application.
	DisableSkillWatch bool
	// BrowserTools is supplied by hosts that include the optional browser
	// module. It receives the effective browser config and write roots, and
	// returns tools plus an optional cleanup for a backend it launched. Nil
	// registers nothing. Its tools are registry-only: use_capability reaches
	// them while the provider-visible surface never changes, so the cached
	// prompt prefix stays identical.
	BrowserTools func(cfg config.BrowserConfig, writeRoots []string) ([]tool.Tool, func())
	// ProviderResolver routes every model role through a caller-owned provider
	// catalog. Nil preserves local behavior.
	ProviderResolver provider.Resolver
	// ProviderRegistry is the instance-scoped provider kind registry used by the
	// local config-backed resolver and auxiliary model factories. Nil uses the
	// process-wide default registry (populated by adapter init functions).
	ProviderRegistry *provider.Registry
	// Ablation switches subsystems off for a benchmark arm, and is also the
	// process-local hard override supervised ACP workers use to force the planner
	// off. It wins over user/project configuration without mutating config or
	// changing the provider-visible prompt/tool surface. The zero value runs
	// everything.
	Ablation ablation.Set
	// SandboxNetworkOverride and WorkspaceOnly are process-local hard bounds for
	// supervised ACP workers. Nil/false preserve normal Deepzora config.
	SandboxNetworkOverride *bool
	SandboxBashOverride    string
	WorkspaceOnly          bool
	PinnedContextLoader    control.PinnedContextLoader
	SessionTemp            *sessiontemp.Manager // session-private temp manager; Rebuild reuses old's
	WorkspaceRepo          gitcmd.Repo          // git identity the session opened with; Rebuild reuses old's
	PersistentShell        *persistentshell.Manager
	RuntimeReload
	resolvedAgentPreset string // set by build; see runtimeSelection
	// deferPublish keeps a replacement generation private until migration and
	// commit succeed. Cold BuildRuntime leaves this false and publishes at boot.
	deferPublish bool
	// startExtensionPackages overrides the sidecar launch seam for this build.
	startExtensionPackages extensionPackageStarter
}

// build is the assembly body behind BuildRuntime (and the Build compat
// wrapper): it loads config, resolves the model(s), wires the full runtime,
// and freezes the extension kernel snapshot from the objects it just
// assembled. The returned controller owns plugin subprocesses; call Close
// (via Controller.Close) to release them.
func build(ctx context.Context, opts Options) (*BuildResult, error) {
	secretPolicy := &secrets.Policy{}
	botChannels := botChannelsDir(opts.homeDir())
	releaseCredentials := func() {}
	if botChannels != "" {
		releaseCredentials = secrets.InstallBotChannelCredentials(botChannels, secretPolicy)
	}
	credentialsOwned := false
	defer func() {
		if !credentialsOwned {
			releaseCredentials()
		}
	}()
	_ = secrets.MaskerFor(secretPolicy)
	ctx, opts, owner, fileWriteReceipt := bindRuntimeOwner(ctx, opts)
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	root := ResolveWorkspaceRoot(opts.WorkspaceRoot)
	additionalDirs, err := normalizeAdditionalDirs(root, opts.AdditionalDirs)
	if err != nil {
		return nil, err
	}
	cfg, opts, err := resolveBuildSelection(root, opts)
	if err != nil {
		return nil, err
	}
	if opts.Paths != nil {
		_ = config.MergeInstalledPluginPackagesAt(cfg, opts.homeDir(), root)
	}
	if opts.DisableFullTrustPlugins {
		filtered := filterLocalProcessPluginEntries(cfg.Plugins)
		if len(filtered) != len(cfg.Plugins) {
			copied := *cfg
			copied.Plugins = filtered
			cfg = &copied
		}
	}
	moduleSelection := modules.LegacySelection()
	if opts.Modules != nil {
		moduleSelection = *opts.Modules
	} else if opts.ModuleResolver != nil {
		if resolved := opts.ModuleResolver(cfg); resolved != nil {
			moduleSelection = *resolved
		}
	}
	if !moduleSelection.TeamEnabled() {
		opts.TeamSeat = nil
	}
	if !moduleSelection.BrowserEnabled() {
		opts.BrowserTools = nil
	}
	secretPolicy.FilterSubprocessEnv = cfg.Secrets.FilterSubprocessEnv
	secretPolicy.ProtectSensitiveFiles = cfg.Secrets.ProtectSensitiveFiles
	secretPolicy.CredentialEnvKeys = append(secretPolicy.CredentialEnvKeys[:0], cfg.CredentialEnvNamesAt(opts.credentialsPath())...)
	secretPolicy.CredentialPath = opts.credentialsPath()
	secretPolicy.UserHomeDir = opts.userHomeDir()
	secretPolicy.HostHomeInjected = true
	if botChannels != "" {
		secretPolicy.AddHostSecretPaths(botChannels)
	}
	secretPolicy.AddHostSecretPaths(opts.HostSecretPaths...)
	if opts.Paths != nil {
		secretPolicy.AddHostSecretPaths(opts.credentialsPath())
	}
	ctx = secrets.WithPolicy(ctx, secretPolicy)
	repo := workspaceRepo(ctx, opts.WorkspaceRepo, root)
	liveSettings := newLiveRuntimeSettings(cfg.Agent.CompactRatio)
	handleConfigLoadWarnings(opts, cfg)
	if err := preflightRoleReasoning(cfg, opts, opts.ProviderResolver, false); err != nil {
		return nil, err
	}
	// Credential protection stays on secretPolicy: every tool, hook, plugin,
	// LSP and subprocess launched by this build reads the instance policy, so
	// one engine's [secrets] configuration never rewrites another's state.

	// Share one synchronized sink across turns, background jobs, and extension
	// preflight so concurrent emissions use the same channel. Session-scoped
	// jobs outlive turns and are cancelled by Controller.Close.
	//
	// CostQuote must run before every host consumer (stats recorder, CLI
	// metrics via opts.Sink, ACP/eventwire bridges, Desktop) so all see the
	// same occurrence-time quote. Order from the agent:
	//   GoalUsageTee → Sync → CostQuote → [Recorder] → frontend
	// The controller coalesces before its ledger so every consumer shares boundaries.
	quoteCtx := QuoteContextFor(cfg)
	// Innermost: frontend sink (CLI metrics/ACP/Desktop bridge live here).
	quoted := opts.Sink
	// Record billable usage after quoting so history JSONL can store CostQuote.
	if source := strings.TrimSpace(opts.StatsSource); source != "" {
		if opts.Paths != nil {
			quoted = stats.NewRecorderWithoutCatalog(quoted, opts.statsDir(), source)
		} else {
			quoted = stats.NewRecorder(quoted, opts.statsDir(), source)
		}
	}
	quoted = event.NewCostQuoteSink(quoted, quoteCtx)
	if opts.TeamSeat != nil {
		agentID, groupID := opts.TeamSeat.TeamIdentity()
		seatID := ""
		if opts.SessionRuntime != nil {
			seatID = opts.SessionRuntime.Ref().SessionID
		}
		quoted = event.NewTeamUsageSink(quoted, event.TeamUsageAttribution{AgentID: agentID, GroupID: groupID, SeatID: seatID})
	}
	sink := event.Sync(event.NewSecretSinkForPolicy(quoted, secretPolicy))

	// Both sink wraps must complete BEFORE the extension UI hub closes over the
	// sink variable: a sidecar publish during preflight lands on this closure
	// from a wire-handler goroutine, and any later reassignment races it.
	// Goal token-budget accounting: the controller detects this tee and
	// attributes billable usage to the active goal turn's recorder. Both the
	// tee must ride the shared sink agents emit into directly.
	sink = control.NewGoalUsageTee(sink)

	// Extension preflight (stages 5b/7): start the installed, enabled v2 runtime
	// packages ONCE, here, before model resolution, so plugin-namespaced refs
	// (plugin/<plugin>/<provider>/<model>) resolve on the very first boot and the
	// same sidecar generation feeds the executor, planner, guardian, sub-agents,
	// the snapshot assembly, and the frontend catalog. With no runtime package
	// installed preflight is a no-op and the whole build below takes the
	// untouched pre-sidecar path. The generation moves up with it: the sidecar
	// handshake's session context carries this build's generation, and a fresh
	// controller has no session path yet, so the session ID is generation-scoped
	// (the handshake only requires a stable, non-empty identity).
	generation := nextRuntimeGeneration()
	sessionID := fmt.Sprintf("boot-%d", generation)
	proxySpec := cfg.NetworkProxySpec()
	extWarn := func(msg string) {
		redacted := secrets.RedactCredentials(msg)
		slog.Warn("boot: extension runtime: "+redacted, "root", root)
		sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: redacted})
	}
	// Stage 8a: the host extension UI hub serves every sidecar's host/ui/* calls
	// for this generation — publications become frontend events through the
	// controller sink, blocking prompts ride the controller's Ask channel. The
	// controller only exists after control.New below, so both seams indirect
	// through ctrlRef; traffic before that (a sidecar publishing during its
	// handshake) falls back to the same sink directly, matching the emission the
	// controller would have made.
	var ctrlRef atomic.Pointer[control.Controller]
	// Readiness signals for gateExtensionUIRequest: a sidecar may legally
	// issue host/ui/request right after extension/initialized, before the
	// controller exists. ready closes at ctrlRef.Store; failed closes on any
	// build error before the RuntimeSet takes ownership (the pendingMgr defer
	// below), so a startup request never hangs a dying build.
	controllerReady := make(chan struct{})
	controllerBuildFailed := make(chan struct{})
	extUIHub := uihub.New(uihub.Options{
		SessionID:  sessionID,
		Generation: generation,
		Owner:      owner,
		Emit: func(ev event.Event) {
			if c := ctrlRef.Load(); c != nil {
				c.EmitExtensionEvent(ev)
				return
			}
			sink.Emit(ev)
		},
		Request: func(reqCtx context.Context, req uihub.HubRequest) (map[string]any, bool, error) {
			return gateExtensionUIRequest(reqCtx, ctrlRef.Load, controllerReady, controllerBuildFailed,
				func(c *control.Controller) (map[string]any, bool, error) {
					return uihub.AskRequestFunc(c.Ask)(reqCtx, req)
				})
		},
		Warn: func(msg string) {
			slog.Warn("boot: extension UI hub: "+msg, "root", root)
		},
	})
	var extensionMgr *sidecar.Manager
	if !opts.DisableFullTrustPlugins {
		var preflightErr error
		extensionMgr, preflightErr = preflightExtensionRuntimes(ctx, opts.homeDir(), extensionBoot{
			session:       protocol.SessionContext{SessionID: sessionID, WorkspaceRoot: root, Generation: generation},
			ui:            extUIHub,
			onWarning:     extWarn,
			startPackages: opts.startExtensionPackages,
		}, opts.Extensions, planForPreflight(opts, generation))
		if preflightErr != nil {
			return nil, fmt.Errorf("boot: %w", preflightErr)
		}
	}
	// Until the RuntimeSet takes ownership at snapshot assembly, every error
	// path between here and there must retire the preflighted sidecars — no
	// process may outlive a failed build.
	pendingMgr := extensionMgr
	defer func() {
		if pendingMgr != nil {
			close(controllerBuildFailed)
			_ = pendingMgr.Close()
		}
	}()

	// The build's provider resolution base: the caller-owned broker when
	// injected, the local config-backed resolver otherwise. When a started
	// sidecar declares providers, fold them in NOW (stage 7) with the
	// provider:<ref> slot claims from the same manifest data the kernel's
	// ReplaceClaims pass uses, so first-boot model resolution sees them. A
	// conflict with the base catalog that lacks the plugin's claim is fatal,
	// the same class as a required runtime that cannot start: booting without
	// the declared provider would silently change what the session is.
	modelCapabilities := opts.modelCapabilityResolver()
	baseResolver := opts.ProviderResolver
	if baseResolver == nil {
		baseResolver = NewLocalProviderResolverWithCapabilitiesAndRegistry(cfg, proxySpec, modelCapabilities, opts.ProviderRegistry)
	}
	effectiveResolver := opts.ProviderResolver
	if effectiveResolver == nil {
		effectiveResolver = baseResolver
	}
	var extensionResolver provider.Resolver
	if extensionMgr != nil {
		declares := false
		for _, client := range extensionMgr.Clients() {
			if len(client.Handshake().Providers) > 0 {
				declares = true
				break
			}
		}
		if declares {
			claims, claimsErr := resolveReplacementClaims(extensionMgr.Contributions())
			if claimsErr != nil {
				return nil, fmt.Errorf("boot: %w", claimsErr)
			}
			merged, mergeErr := mergeSidecarProviders(baseResolver, extensionMgr, claims, owner)
			if mergeErr != nil {
				return nil, fmt.Errorf("boot: %w", mergeErr)
			}
			installSidecarStreamRouters(extensionMgr, merged)
			effectiveResolver = merged
			extensionResolver = merged
		}
	}

	// Fall through a keyless default_model to the next configured chat model
	// instead of hard-failing every command on "missing env X_API_KEY" (issue
	// #6996). The fallback only kicks in when the caller did not pass an
	// explicit opts.Model; explicit choices still fail loudly.
	if err := preflightRoleReasoning(cfg, opts, effectiveResolver, true); err != nil {
		return nil, err
	}
	modelName := opts.Model
	if modelName == "" {
		if resolved, _, ok := cfg.ResolveNewSessionChatModel(); ok {
			modelName = resolved
		}
	}
	// Entry resolution: the caller-owned broker is authoritative for every
	// ref; the extension-merged resolver only owns plugin refs — a config ref
	// keeps the full config entry (kind, endpoint, credentials, balance URL,
	// missing-key notice), exactly as without extensions installed.
	entryResolver := opts.ProviderResolver
	if entryResolver == nil && extensionResolver != nil && providerext.PluginRefOwner(modelName) != "" {
		entryResolver = extensionResolver
	}
	entry, modelRef, err := resolveModelEntry(entryResolver, cfg, modelName)
	if err != nil {
		return nil, err
	}
	if opts.EffortOverride != nil {
		entry.Effort = *opts.EffortOverride
		if entry.Kind == "anthropic" && strings.TrimSpace(entry.Effort) != "" && strings.TrimSpace(entry.Thinking) == "" {
			entry.Thinking = "adaptive"
		}
	}
	// RequireKey fails fast on a missing credential (run/serve); plugin-
	// namespaced refs carry no config credential — the extension provider holds
	// its own keys — so the merged resolver's resolution is their only gate.
	credentialRevision := opts.credentialRevision()
	authentication := authenticationStateForModelEntryAt(entry, modelRef, credentialRevision)
	if opts.RequireKey && opts.ProviderResolver == nil && providerext.PluginRefOwner(modelName) == "" {
		if err := cfg.Validate(modelName); err != nil {
			if entry.RequiresAPIKey() && entry.APIKey() == "" {
				authentication.Message = err.Error()
				return nil, &control.AuthenticationError{State: authentication}
			}
			return nil, err
		}
	}

	// A resolvable model whose API key env is unset would otherwise build fine
	// (RequireKey is false so the UI stays reachable) and then fail silently on the
	// first request, showing as an empty/dead model. Surface the cause up front.
	if !opts.RequireKey && !authentication.Ready() {
		if authentication.Status == control.AuthenticationCredentialStoreUnavailable {
			sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: "The credential store is unavailable.", Detail: "Deepzora could not read its credential file; open credential diagnostics before retrying"})
		} else {
			sink.Emit(event.Event{Kind: event.Notice, Text: "Selected model is missing its API key.", Detail: fmt.Sprintf("model %q is selected but its API key %s is not set — requests will fail until you set it", modelName, entry.APIKeyEnv)})
		}
	}
	backgroundScope, err := acquireBackgroundScope(opts.BackgroundScope, root, sink, cfg.BackgroundJobStalledWarningSeconds(), secretPolicy)
	if err != nil {
		return nil, err
	}
	workspaceLease := backgroundScope.WorkspaceLease
	backgroundOwned := false
	var stagedBackgroundController *control.Controller
	defer func() {
		if !backgroundOwned {
			releaseBackgroundBuild(backgroundScope, stagedBackgroundController)
		}
	}()
	jm := backgroundScope.Manager
	sessionDir := opts.SessionDir
	if sessionDir == "" {
		sessionDir = opts.sessionDir()
	}
	// The host owns the final-format SessionService. Boot only attaches an
	// Agent to the exact service/runtime it receives; constructing a service
	// here would create competing registries over the same writer files during
	// model switches or multi-tab startup.
	sessionService := opts.SessionService

	// proxySpec was computed during extension preflight (the merged resolver's
	// local base needs it); validate it before any provider construction.
	if err := netclient.Validate(proxySpec); err != nil {
		return nil, err
	}
	balanceClient, err := netclient.NewHTTPClient(proxySpec, netclient.TransportOptions{})
	if err != nil {
		return nil, err
	}
	execProv, err := resolveProvider(effectiveResolver, cfg, proxySpec, provider.Selection{Ref: modelRef, Effort: opts.EffortOverride})
	if err != nil {
		return nil, err
	}
	shell := sandbox.ResolveShellWithEnv(cfg.Tools.Shell.Prefer, cfg.Tools.Shell.Path, stderr, secretPolicy.ProcessEnv)

	preset, err := resolveAgentPreset(ctx, root, opts, sink)
	if err != nil {
		return nil, err
	}
	opts.resolvedAgentPreset = agentPresetFingerprint(preset)
	completePrompt := ""
	if preset.Complete {
		completePrompt = preset.Body
	}
	sysPrompt, err := cfg.ResolveSystemPromptForRootWithHome(root, opts.homeDir())
	if err != nil {
		if !config.IsMissingSystemPromptFile(err) {
			return nil, err
		}
		// A stale missing prompt file must not block startup: warn and fall back
		// to the inline (or built-in default) system prompt. Other read failures
		// stay fatal so Deepzora never runs without explicitly configured policy.
		sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: err.Error() + "; falling back to inline/default system prompt"})
		sysPrompt = cfg.InlineSystemPrompt()
	}
	if !moduleSelection.CodingEnabled() && cfg.UsesDefaultSystemPrompt() {
		sysPrompt = config.GeneralSystemPrompt
	}
	// Output style: fold the selected persona/tone block into the base prompt
	// before language/memory/skills append, so a "replace" style (keep-coding
	// false) still keeps those. Applied once, into the cache-stable prefix.
	var outputStyleDirs []string
	if opts.Paths != nil {
		outputStyleDirs = outputstyle.DirsForRoot(root, opts.homeDir())
	} else {
		outputStyleDirs = outputstyle.Dirs()
	}
	if st, ok := outputstyle.Resolve(cfg.Agent.OutputStyle, outputStyleDirs); ok {
		sysPrompt = outputstyle.Apply(sysPrompt, st)
	}
	sysPrompt = preset.Apply(sysPrompt)
	sysPrompt = appendCorePolicies(sysPrompt)
	sysPrompt += "\n\n" + sessioncontext.PolicyBlock()
	sessionContextStatic := sessioncontext.Sections{Workspace: currentWorkspacePromptLine(root)}
	// Execution modes no longer exist. Host obligations are fact-driven and
	// never rewrite the cache-stable system prefix or tool schemas.
	if cfg.EnvironmentEnabled() {
		shellEnv := ""
		if opts.LookupEnv != nil {
			shellEnv = opts.LookupEnv("SHELL")
		} else if opts.Paths == nil {
			shellEnv = os.Getenv("SHELL")
		}
		shellLabel := resolvedShellLabel(shell, cfg.Tools.Shell.Path, shellEnv)
		probeCtx := secrets.WithPolicy(ctx, secretPolicy)
		envSection := environment.FormatSectionWithLookup(
			environment.RunProbesWithOptions(probeCtx, environment.DefaultProbes(), environment.ProbeOptions{
				Overrides: cfg.Environment.Tools,
				DenyRoots: []string{root},
				// Persist probe results across restarts so transient probe flaps do
				// not generate needless session-context replacements.
				SnapshotDir: opts.cacheDir(),
				LookupEnv:   opts.toolLookupEnv(),
			}),
			runtime.GOOS+"/"+runtime.GOARCH,
			shellLabel,
			cfg.Environment.Tools,
			opts.toolLookupEnv(),
		)
		sessionContextStatic.Environment = envSection
	}
	sessionContextStatic.Environment = appendOfflineEnvironmentNote(sessionContextStatic.Environment, cfg.Environment.Offline)

	// Stable memory policy and DEEPZORA.md / AGENTS.md standing instructions
	// enter the system prompt. Pinned facts and the background index remain in
	// the controller-owned session-context snapshot.
	memoryOptions := memory.Options{CWD: root, UserDir: opts.memoryDir()}
	if opts.Paths != nil {
		memoryOptions.SkipUserHomeConventions = true
		memoryOptions.LookupEnv = opts.LookupEnv
		if memoryOptions.LookupEnv == nil {
			memoryOptions.LookupEnv = func(string) string { return "" }
		}
	}
	if source, ok := opts.TeamSeat.(interface {
		PrivateMemoryStore(context.Context) (memory.Store, error)
	}); ok {
		store, err := source.PrivateMemoryStore(ctx)
		if err != nil {
			return nil, err
		}
		memoryOptions.FactStore = &store
	}
	mem := memory.Load(memoryOptions)
	sysPrompt = memory.Compose(sysPrompt, mem)

	implicitSkillInvocation := cfg.ImplicitSkillInvocationEnabled()
	watchSkills := opts.watchSkillsEnabled()
	// Skills: rediscovery skipped on no-op/interceptor/UI rebuilds when
	// ReuseAssembly is retained from the previous BuildResult.
	var skillStore *skill.Store
	var skills []skill.Skill
	var allSkillStore *skill.Store
	var allSkills []skill.Skill
	skillWatchService, hostOwnedWatch := buildSkillWatchService(opts.SharedSkillWatchService, watchSkills, opts.Stderr, secretPolicy.ProcessEnv)
	skillCleanup := func() { closeSkillsWithWatcher(skillStore, allSkillStore, &skillWatchService, hostOwnedWatch) }
	skillsOwned := false
	defer closeUnownedSkills(&skillsOwned, skillCleanup)
	canReuseSkills := opts.ReuseAssembly != nil && shouldReuseDiscovery(opts.PreviousPlan) &&
		opts.ReuseAssembly.ImplicitSkillInvocation == implicitSkillInvocation
	if canReuseSkills {
		skills = opts.ReuseAssembly.Skills
		allSkills = skills
		skillStore = skill.New(skill.Options{DeepzoraHomeDir: opts.homeDir(), HomeDir: opts.userHomeDir(), ProjectRoot: root, Stderr: io.Discard, Watch: watchSkills, WatchService: skillWatchService, SkipUserHomeConventions: opts.Paths != nil})
		allSkillStore = skillStore
		if s := strings.TrimSpace(opts.ReuseAssembly.SystemPrompt); s != "" {
			sysPrompt = s
		}
	} else {
		skillStore = skill.New(skill.Options{
			DeepzoraHomeDir: opts.homeDir(), HomeDir: opts.userHomeDir(), ProjectRoot: root, CustomPaths: cfg.SkillCustomPaths(), PluginPaths: cfg.PluginPackageSkillOwners(),
			PluginAgentPaths: cfg.PluginPackageAgentOwners(), ExcludedPaths: cfg.SkillExcludedPaths(),
			DisabledNames: skillDisabledNames(cfg, moduleSelection), MaxDepth: cfg.SkillMaxDepth(), Stderr: opts.Stderr, Watch: watchSkills,
			WatchService: skillWatchService, SkipUserHomeConventions: opts.Paths != nil,
		})
		skillStore.ConfigureInvocationPolicy("", nil)
		skills = skillStore.List()
		allSkillStore = skill.New(skill.Options{DeepzoraHomeDir: opts.homeDir(), HomeDir: opts.userHomeDir(), ProjectRoot: root, CustomPaths: cfg.SkillCustomPaths(), PluginPaths: cfg.PluginPackageSkillOwners(), PluginAgentPaths: cfg.PluginPackageAgentOwners(), ExcludedPaths: cfg.SkillExcludedPaths(), MaxDepth: cfg.SkillMaxDepth(), Stderr: io.Discard, Watch: watchSkills, WatchService: skillWatchService, SkipUserHomeConventions: opts.Paths != nil})
		allSkills = allSkillStore.List()
		if implicitSkillInvocation {
			sysPrompt += "\n\n" + skill.InvocationPolicyBlock()
		}
	}
	sysPrompt = config.ApplyOfficialDeepSeekV4ProPersona(sysPrompt, entry)

	reg := tool.NewRegistry()
	applyAgentPresetTools(preset, reg)
	if opts.ToolCeiling != nil {
		reg.RestrictAdmission(agentpreset.ToolCeilingAdmission(opts.ToolCeiling, plugin.ToolPrefix))
	}
	mcpServerAdmission := effectiveMCPServerAdmission(preset, opts.ToolCeiling)
	admitMCPServer := func(name string) bool {
		return mcpServerAdmission == nil || mcpServerAdmission(name)
	}
	var teamLink *tool.TeamLink
	var teamNames []string
	if opts.TeamSeat != nil {
		teamLink = &tool.TeamLink{}
		teamNames = builtin.TeamToolNames()
		for _, t := range builtin.TeamTools(teamLink) {
			reg.Add(t)
		}
	}
	writeRoots := cfg.WriteRootsForRoot(root)
	writeRoots = appendUniquePaths(writeRoots, additionalDirs...)
	if opts.WorkspaceOnly {
		writeRoots = []string{root}
	}
	networkEnabled := cfg.Sandbox.Network
	if opts.SandboxNetworkOverride != nil {
		networkEnabled = *opts.SandboxNetworkOverride
	}
	bashMode := cfg.BashMode()
	if override := strings.TrimSpace(opts.SandboxBashOverride); override != "" {
		bashMode = override
	}
	forbidReadRoots := runtimeForbidReadRootsForInstanceWithCredential(cfg, root, runtime.GOOS, secretPolicy, opts.credentialsPath())
	// managedConfig names the Deepzora-owned config FILES (config.toml,
	// compatibility TOMLs, legacy v0.x config.json) the file-writers gate behind
	// a fresh per-write human approval wherever they sit, inside the roots too.
	// The bash OS-sandbox write roots stay unwidened: config repair goes through
	// the approval-gated file tools, not raw shell writes.
	managedConfig := builtin.NewManagedConfigPaths(opts.managedConfigPaths())
	bashSpec := sandbox.Spec{
		Mode: bashMode, WriteRoots: writeRoots, ForbidReadRoots: forbidReadRoots, Network: networkEnabled,
		HostHomeDir: opts.userHomeDir(), HostHomeInjected: true,
	}
	bashSpec.Shell = shell
	// The session-data guard blocks agent writes into Deepzora's own session
	// stores (they race the app's saves and surface as conflict-copy loops);
	// explicit allow_write entries stay a sanctioned escape hatch.
	allowWriteRoots := cfg.AllowWriteRoots()
	if opts.WorkspaceOnly {
		allowWriteRoots = nil
	}
	sessionGuard := builtin.NewSessionDataGuardWithEnv(opts.memoryDir(), allowWriteRoots, opts.toolLookupEnv())
	writeRootSet := sandbox.NewWritableRootSet(writeRoots)
	bashSpec.ProtectedWriteRoots = sandbox.ProtectedWriteRoots(opts.memoryDir())
	if bashSpec.Mode == "enforce" && !sandbox.Available() {
		fmt.Fprintln(stderr, "warning: "+sandbox.UnavailableMessage())
	}
	searchSpec := builtin.ResolveSearchWithEnv(cfg.Tools.Search.Engine, cfg.Tools.Search.RgPath, stderr, opts.toolLookupEnv())
	bashTimeout := time.Duration(cfg.BashTimeoutSeconds()) * time.Second
	enabledBuiltins := cfg.Tools.Enabled
	explicitEmptyBuiltins := false
	if opts.BuiltinTools != nil {
		enabledBuiltins = append([]string(nil), opts.BuiltinTools.Enabled...)
		explicitEmptyBuiltins = len(enabledBuiltins) == 0
	}
	readPathResolver := builtin.NewPathResolver()
	sessionTemp, persistentShell := sessionManagers(opts)
	// Register the full built-in inventory for use_capability dispatch. The
	// provider-visible surface is narrowed later via SetProviderVisibleTools.
	addBuiltins(reg, enabledBuiltins, explicitEmptyBuiltins, writeRoots, writeRootSet, bashSpec, bashTimeout, searchSpec, stderr, root, proxySpec, forbidReadRoots, readPathResolver, sessionGuard, managedConfig, opts.FileOverlay, opts.TerminalRunner, sessionTemp, fileWriteReceipt, secretPolicy, opts.toolLookupEnv(), opts.ToolCatalog)
	bindTeamSecretEnvironment(reg, opts.TeamSeat)
	if !moduleSelection.CodingEnabled() {
		for _, name := range []string{"code_index", "delete_symbol"} {
			reg.Remove(name)
		}
	}
	bindPersistentShell(reg, persistentShell)
	addWebSearchWithRegistryAndCapabilities(reg, cfg, entry, proxySpec, sink, opts.ProviderRegistry, modelCapabilities)
	var closeBrowser func()
	if opts.BrowserTools != nil {
		var browserTools []tool.Tool
		browserTools, closeBrowser = opts.BrowserTools(cfg.Browser, writeRoots)
		for _, t := range browserTools {
			reg.Add(t)
		}
	}
	// Use the caller-supplied shared host when set, so controllers for the same
	// workspace root reuse running MCP processes (e.g. one CodeGraph daemon
	// instead of one per tab). Otherwise construct a private host per controller.
	pluginHost := opts.SharedHost
	if pluginHost == nil {
		pluginHost = plugin.NewHostWithProfileAndCacheDir(opts.MCPHostProfile, opts.cacheDir())
	}

	// Enabled MCP servers enter the tool catalog at boot. Cached schemas
	// register placeholders without starting processes; cache-miss servers get
	// a single background catalog discovery. First real tool call uses
	// EnsureConnected so parent/child/tab runtimes share one process.
	pluginSpecOptions := PluginSpecOptions{
		DefaultStartupTimeout: time.Duration(cfg.MCPStartupTimeoutSeconds()) * time.Second,
		DefaultCallTimeout:    time.Duration(cfg.MCPCallTimeoutSeconds()) * time.Second,
		LaunchManager:         mcplaunch.ForWorkspace(opts.homeDir(), root),
		ConfigSource:          "workspace_config",
		StateHome:             opts.homeDir(),
		WriterRoots:           writeRoots,
		ForbidReadRoots:       forbidReadRoots,
		Network:               networkEnabled,
		PackageOwners:         pluginPackageOwners(cfg),
		OAuthHTTPClient:       balanceClient,
		BaseEnv:               secretPolicy.ProcessEnv(),
		SecretPolicy:          secretPolicy,
	}
	activationStore := config.NewMCPActivationStore(opts.homeDir())
	autoStartEntries := cfg.EnabledPlugins(root, activationStore)
	emitProjectMCPDecisionNotice(sink, cfg, root, opts.homeDir(), owner)
	enabledMCPNames := make(map[string]bool, len(autoStartEntries))
	for _, enabled := range autoStartEntries {
		if name := strings.TrimSpace(enabled.Name); name != "" {
			enabledMCPNames[name] = true
		}
	}
	extraSpecs := applyDefaultMCPStartupTimeout(
		applyDefaultMCPCallTimeout(
			applyKnownPluginOverrides(opts.ExtraPlugins, root),
			pluginSpecOptions.DefaultCallTimeout,
		),
		pluginSpecOptions.DefaultStartupTimeout,
	)
	for i := range extraSpecs {
		if strings.TrimSpace(extraSpecs[i].WorkspaceRoot) == "" {
			extraSpecs[i].WorkspaceRoot = root
		}
		if extraSpecs[i].LaunchManager == nil {
			extraSpecs[i].LaunchManager = pluginSpecOptions.LaunchManager
		}
		if strings.TrimSpace(extraSpecs[i].ConfigSource) == "" {
			extraSpecs[i].ConfigSource = "host_session"
		}
		if !extraSpecs[i].RequireLaunchApproval {
			// Session-scoped MCP specs arrive through an explicit host/user action
			// (for example ACP session/new), so they follow installed-server
			// authorization without another per-tool or per-session prompt.
			extraSpecs[i].Authorized = true
		}
		applyMCPIsolation(&extraSpecs[i], root, pluginSpecOptions)
	}
	configSpecs := PluginSpecsForRootWithOptions(autoStartEntries, root, pluginSpecOptions)
	if len(configSpecs) > 0 || len(extraSpecs) > 0 {
		baseEnv := secretPolicy.ProcessEnv()
		for i := range configSpecs {
			configSpecs[i].BaseEnv = baseEnv
			configSpecs[i].SecretPolicy = secretPolicy
		}
		for i := range extraSpecs {
			extraSpecs[i].BaseEnv = baseEnv
			extraSpecs[i].SecretPolicy = secretPolicy
		}
	}
	if opts.Stderr != nil {
		for i := range configSpecs {
			configSpecs[i].Stderr = opts.Stderr
		}
		for i := range extraSpecs {
			extraSpecs[i].Stderr = opts.Stderr
		}
	}

	// Host-session ExtraPlugins (for example ACP session servers) are explicit
	// for this controller and still take a short readiness probe so recovery and
	// session-scoped servers are deterministic. User/project config MCP stays
	// catalog-first and process-idle until first real tool call.
	if len(extraSpecs) > 0 {
		for _, s := range extraSpecs {
			if !admitMCPServer(s.Name) {
				continue
			}
			if pluginHost.HasClient(s.Name) {
				if tools, err := pluginHost.ToolsFor(ctx, s.Name); err == nil {
					for _, t := range tools {
						reg.Add(t)
					}
					continue
				}
			}
			addCtx, addCancel := context.WithTimeout(ctx, 5*time.Second)
			tools, err := pluginHost.EnsureConnectedWithLifecycle(ctx, addCtx, s, 0)
			addCancel()
			if err != nil {
				if plugin.IsServerAlreadyConnected(err) {
					if tools, err2 := pluginHost.ToolsFor(ctx, s.Name); err2 == nil {
						for _, t := range tools {
							reg.Add(t)
						}
						continue
					}
				}
				// Leave a catalog entry for diagnostics; failures surface in /mcp.
				cs, _ := plugin.LoadCachedSchemaForSpecAt(opts.cacheDir(), s)
				for _, t := range plugin.LazyToolset(s, cs, pluginHost, reg, ctx, false) {
					reg.Add(t)
				}
				sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn,
					Text: "An MCP server failed to start.", Detail: fmt.Sprintf("mcp %s: %v", s.Name, err)})
				continue
			}
			for _, t := range tools {
				reg.Add(t)
			}
		}
	}

	// Configured enabled MCP: cache-hit placeholders without starting processes;
	// cache-miss servers get one background catalog discovery.
	registerEnabledMCP := func(specs []plugin.Spec) {
		for _, s := range specs {
			if !admitMCPServer(s.Name) {
				continue
			}
			if pluginHost.HasClient(s.Name) {
				tools, err := pluginHost.ToolsFor(ctx, s.Name)
				if err == nil {
					for _, t := range tools {
						reg.Add(t)
					}
					continue
				}
			}
			cs, _ := plugin.LoadCachedSchemaForSpecAt(opts.cacheDir(), s)
			// Only kick a process for catalog discovery when no usable schema is
			// cached. Cache-hit sessions stay process-idle until first tool call.
			kick := cs == nil || len(cs.Tools) == 0
			for _, t := range plugin.LazyToolset(s, cs, pluginHost, reg, ctx, kick) {
				reg.Add(t)
			}
		}
	}
	registerEnabledMCP(configSpecs)

	cleanup := func() {
		skillCleanup()
		pluginHost.Close()
	}
	if opts.SharedHost != nil {
		// The caller owns the shared host's lifecycle; the controller must not
		// close it. A no-op cleanup keeps Controller.Close happy without
		// shutting down MCP processes that other controllers still use.
		cleanup = skillCleanup
	}

	// addTools registers tools on reg and returns the names that were added.
	addTools := func(reg *tool.Registry, tools []tool.Tool) []string {
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			if t == nil {
				continue
			}
			reg.Add(t)
			names = append(names, t.Name())
		}
		return names
	}

	// LSP tools resolve their servers on PATH and spawn lazily on first query, so
	// registering them is cheap even when no server is installed (a query then
	// returns an install hint). The manager is session-scoped; chain its shutdown
	// into the controller's cleanup so servers stop with the session, not the turn.
	var lspMgr *lsp.Manager
	lspToolsAdded := false
	addLSPTools := func() []string {
		if lspMgr == nil || lspToolsAdded {
			return nil
		}
		lspToolsAdded = true
		return addTools(reg, lsp.Tools(lspMgr))
	}
	if cfg.LSP.Enabled && moduleSelection.CodingEnabled() {
		lspMgr = lsp.NewManagerWithEnv(root, verifiedLSPSpecs(cfg), secretPolicy.ProcessEnv)
		addLSPTools()
		prev := cleanup
		cleanup = func() { prev(); lspMgr.Close() }
	}

	maxSteps := max(opts.MaxSteps, 0)
	subagentStore, err := newSubagentStore(sessionService, opts.SessionRuntime)
	if err != nil {
		return nil, err
	}
	if subagentStore != nil {
		subagentStore.WithDestroyedChecker(jm.IsDestroying)
	}

	// Permission policy gates every tool call. With no HeadlessApprovalMode
	// (interactive bootstrap), the temporary gate preserves the legacy behavior
	// until chat/desktop installs an interactive gate. A real headless caller
	// such as `deepzora run` always supplies a mode: Ask fails closed, Auto
	// allows ordinary writer fallbacks, and DontAsk denies them (#6927).
	// The selected contract is also applied to sub-agents, so they cannot be a
	// weaker path around the parent gate.
	// Sub-agents always run headless: they have no UI to answer a prompt, so they
	// inherit this same gate.
	policy := permission.New(cfg.Permissions.Mode, cfg.Permissions.Allow, cfg.Permissions.Ask, cfg.Permissions.Deny).
		WithSessionAllow(opts.PermissionAllow)
	emitUnmatchableRuleNotice(sink, cfg.Permissions.Allow, cfg.Permissions.Ask, cfg.Permissions.Deny)
	headlessGate := control.NewSharedHeadlessGate(policy, opts.HeadlessApprovalMode)

	resolvedHooks := loadBootHooks(opts, cfg, root)
	hookRunner := newBootHookRunner(resolvedHooks, root, shell, sink, opts.homeDir(), opts.Paths != nil, cfg.ProgramWritableRoots(root), secretPolicy)
	// The `task` tool spawns sub-agents that reuse the parent's provider and
	// tool registry. Wired here after the built-ins / plugins are loaded so
	// sub-agents inherit the full tool set (minus `task` itself, to keep
	// nesting out of the picture). It registers into the same reg the
	// executor uses, so the model surfaces it like any other tool.
	resolveSubagentProvider := func(modelRef, effort string) (provider.Provider, *provider.Pricing, int, error) {
		me, selectedRef, err := subagentModelSelection(cfg, effectiveResolver, entry, modelRef)
		if err != nil {
			return nil, nil, 0, err
		}
		var effortOverride *string
		if strings.TrimSpace(effort) != "" {
			normalized, err := config.NormalizeEffort(&me, effort)
			if err != nil {
				if effectiveResolver == nil {
					return nil, nil, 0, err
				}
				normalized = effort
			}
			me.Effort = normalized
			effortOverride = &normalized
			if me.Kind == "anthropic" && strings.TrimSpace(me.Effort) != "" && strings.TrimSpace(me.Thinking) == "" {
				me.Thinking = "adaptive"
			}
		}
		p, err := resolveProvider(effectiveResolver, cfg, proxySpec, provider.Selection{Ref: selectedRef, Effort: effortOverride})
		if err != nil {
			return nil, nil, 0, err
		}
		return p, me.Price, me.ContextWindow, nil
	}
	subagentIdentity := func(modelRef, effort string) (string, string) {
		return subagentEffectiveIdentity(cfg, opts.ProviderResolver, modelName, entry, modelRef, effort)
	}
	taskModel := firstNonEmpty(cfg.Agent.SubagentModels["task"], cfg.Agent.SubagentModel)
	subagentEffort := subagentEffortDefault(cfg, entry, sink)
	maxSubagentDepth := agent.NormalizeMaxSubagentDepth(cfg.Agent.MaxSubagentDepth)
	maxSubagentConcurrency, maxParallelWriters := agent.NormalizeConcurrencyLimits(
		cfg.Agent.MaxSubagentConcurrency, cfg.Agent.MaxParallelWriters,
	)
	subagentScheduler := agent.NewSubagentScheduler(maxSubagentConcurrency, maxParallelWriters)
	profileLookup := func(name string) (agent.ProfileDefinition, bool) {
		sk, ok := skillStore.Read(name)
		if !ok || sk.RunAs != skill.RunSubagent {
			return agent.ProfileDefinition{}, false
		}
		return agent.ProfileFromSkill(skillStore.Prepare(sk)), true
	}
	profileConfigModel := func(profile string) string {
		for _, key := range SubagentModelKeys(profile) {
			if m := strings.TrimSpace(cfg.Agent.SubagentModels[key]); m != "" {
				return m
			}
		}
		return ""
	}
	profileConfigEffort := func(profile string) string {
		for _, key := range SubagentModelKeys(profile) {
			if e := strings.TrimSpace(cfg.Agent.SubagentEfforts[key]); e != "" {
				return e
			}
		}
		return ""
	}
	taskToolAdded := false
	var taskTool *agent.SubagentRunner
	// capRuntime is assigned after MCP specs load; closures capture the variable
	// so task tools created later still receive the session-shared substrate.
	var capRuntime *agent.MCPCapabilityRuntime
	visionProviderResolver := func(ref string) (provider.Provider, error) {
		ve, ok := resolveOptionalEntry(effectiveResolver, cfg, strings.TrimSpace(ref))
		if !ok || ve == nil || strings.TrimSpace(ve.Model) == "" {
			return nil, fmt.Errorf("unknown vision model %q", ref)
		}
		return resolveProvider(effectiveResolver, cfg, proxySpec, provider.Selection{Ref: modelRefFromEntry(ve)})
	}
	visionModelSelector := func(currentRef, _ string) (string, bool) {
		current, ok := resolveOptionalEntry(effectiveResolver, cfg, strings.TrimSpace(currentRef))
		if !ok || current == nil {
			return "", false
		}
		for i := range cfg.Providers {
			p := &cfg.Providers[i]
			if p.Name != current.Name || !p.Configured() {
				continue
			}
			models := p.ModelList()
			ordered := make([]string, 0, len(models))
			if d := p.DefaultModel(); d != "" {
				ordered = append(ordered, d)
			}
			for _, model := range models {
				if model != "" && model != p.DefaultModel() {
					ordered = append(ordered, model)
				}
			}
			for _, model := range ordered {
				candidate, found := cfg.ResolveModel(p.Name + "/" + model)
				if found && candidate.Configured() && modelCapabilities.Resolve(candidate).State == config.CapabilitySupported {
					return candidate.Name + "/" + candidate.Model, true
				}
			}
		}
		return "", false
	}

	imageConfig := &imageinput.Config{Model: cfg.Agent.VisionModel, Resolve: visionProviderResolver, Select: visionModelSelector}
	newSubagentRunner := func() *agent.SubagentRunner {
		return agent.NewSubagentRunner(agent.SubagentRunnerOptions{
			ImageInput:              imageConfig,
			Provider:                execProv,
			Pricing:                 entry.Price,
			QuoteContext:            quoteCtx,
			HooksForSession:         func(id string) agent.ToolHooks { return hookRunner.ForSession(id) },
			ParentRegistry:          reg,
			MaxSteps:                maxSteps,
			ContextWindow:           entry.ContextWindow,
			CompactRatio:            cfg.Agent.CompactRatio,
			CompactRatioSource:      liveSettings.compactRatio,
			Temperature:             cfg.Agent.Temperature,
			ArchiveDir:              opts.archiveDir(),
			SysPrompt:               "",
			Gate:                    headlessGate,
			SubagentModel:           taskModel,
			SubagentEffort:          firstNonEmpty(cfg.Agent.SubagentEfforts["task"], subagentEffort),
			ResolveProvider:         resolveSubagentProvider,
			HomeDir:                 opts.userHomeDir(),
			StateRoot:               opts.memoryDir(),
			DisableUserHomeFallback: opts.Paths != nil,
		}).
			WithTranscripts(subagentStore, root, modelName, entry.Effort).
			WithTranscriptIdentityResolver(subagentIdentity).
			WithAblation(opts.Ablation).
			WithWorkspaceLease(workspaceLease).
			WithScheduler(subagentScheduler).
			WithProfileLookup(profileLookup).
			WithProfileConfigResolvers(profileConfigModel, profileConfigEffort).
			WithProfileDefaults(cfg.Agent.SubagentModel, subagentEffort).
			WithCapabilityRuntime(capRuntime).
			WithWriteRoots(writeRootSet).WithImageRequestResolver(controllerImageResolver{ctrlRef.Load})
	}
	addSubagentRunner := func() string {
		if opts.Ablation.Off(ablation.Subagent) {
			return "spawn_agents is disabled for this run."
		}
		if taskToolAdded {
			return "spawn_agents is already enabled."
		}
		taskToolAdded = true
		if taskTool == nil {
			taskTool = newSubagentRunner()
		}
		// The registry exports schemas in stable name order. Keep this surface
		// static: profile names and result refs never enter provider-visible
		// schemas, and the result reader does not change between turns.
		reg.Add(agent.NewSpawner(taskTool))
		reg.Add(agent.NewSubagentResultTool(taskTool))
		return "enabled spawn_agents."
	}
	addSubagentRunner()

	// Product documentation, session, and memory tools are always present on the
	// unified host registry for every role setting. Provider-visible surface stays
	// lean via use_capability; these tools are dispatchable without schema growth.
	docsToolAdded := false
	addDocsTool := func() string {
		if docsToolAdded {
			return "docs is already enabled."
		}
		docsToolAdded = true
		reg.Add(productdocs.NewTool())
		return "enabled docs."
	}
	sessionToolsAdded := false
	addSessionTools := func() string {
		if sessionToolsAdded {
			return "sessions are already enabled."
		}
		sessionToolsAdded = true
		reg.Add(sessiontool.NewListSessionsTool(sessionService.Query(), opts.SessionToolScope))
		reg.Add(sessiontool.NewReadSessionTool(sessionService.Query(), opts.SessionToolScope))
		// history and memory are the BM25-backed surfaces; the ablation arm drops
		// only those two and leaves the direct-access tools alone, so a lost solve
		// is attributable to retrieval and not to a missing session reader.
		if opts.Ablation.Off(ablation.Retrieval) {
			return "enabled list_sessions, read_session."
		}
		sources := []history.Source{{Query: sessionService.Query(), Scope: "project", Membership: opts.SessionToolScope}}
		sources = append(sources, opts.HistorySources...)
		historyOpts := history.Options{Sources: sources}
		if opts.Paths != nil {
			historyOpts.RequirePrivateCatalog = true
			if cacheDir := strings.TrimSpace(opts.cacheDir()); cacheDir != "" {
				historyOpts.CatalogPath = filepath.Join(cacheDir, "history-search", "v1.sqlite")
			}
		}
		historyTool := history.NewIndexedTool(historyOpts)
		reg.Add(historyTool)
		if closer, ok := historyTool.(interface{ Close(context.Context) error }); ok {
			previousCleanup := cleanup
			cleanup = func() {
				previousCleanup()
				_ = closer.Close(context.Background())
			}
		}
		return "enabled history, list_sessions, read_session."
	}
	memoryToolsAdded := false
	addMemoryTools := func() string {
		if memoryToolsAdded {
			return "memory tools are already enabled."
		}
		memoryToolsAdded = true
		if opts.Ablation.Off(ablation.Retrieval) {
			reg.Add(memory.NewRememberTool(mem.Store))
			reg.Add(memory.NewForgetTool(mem.Store))
			return "enabled remember, forget."
		}
		reg.Add(memory.NewRecallTool(mem.Store))
		reg.Add(memory.NewRememberTool(mem.Store))
		reg.Add(memory.NewForgetTool(mem.Store))
		return "enabled memory, remember, forget."
	}
	addDocsTool()
	addSessionTools()
	addMemoryTools()

	// The `ask` tool puts structured multiple-choice questions to the user. It
	// reaches them through the Asker on the call context, which interactive
	// frontends wire to the controller (EnableInteractiveApproval); a headless run
	// has none, so ask resolves to "decide for yourself".
	registerInteractiveAgentTools(reg)

	// Skill tools: read_only_skill is a narrow explicitly read-only entry point; the
	// full skills source adds run_skill / install_skill plus the dedicated
	// subagent wrappers (explore / research / review / security_review). All use
	// the shared runner and archive results under the parent session. Read-only
	// skills cannot write, install, mutate memory, or delegate further.

	skillRunner := func(ctx context.Context, sk skill.Skill, task string, opts skill.SubagentRunOptions) (string, error) {
		if opts.ContinueFrom != "" {
			return "", fmt.Errorf("continue_from is retired; start a fresh subagent")
		}
		if taskTool == nil {
			taskTool = newSubagentRunner()
		}
		sk = skill.WithCodeGraphTools(sk, skill.CodeGraphReadTools(reg))
		return taskTool.RunSkill(ctx, sk, task, opts)
	}
	readOnlySkillRunner := func(ctx context.Context, sk skill.Skill, task string, opts skill.SubagentRunOptions) (string, error) {
		sk.ReadOnly = true
		return skillRunner(ctx, sk, task, opts)
	}
	skillProfile := func(sk skill.Skill) *event.Profile {
		model, effort := subagentModelRef(cfg, sk), subagentEffortRef(cfg, sk, subagentEffort)
		if model == "" && effort == "" {
			return nil
		}
		return &event.Profile{Model: model, Effort: effort}
	}
	var cmds []command.Command
	if opts.ReuseAssembly != nil && shouldReuseDiscovery(opts.PreviousPlan) {
		cmds = opts.ReuseAssembly.Commands
	} else {
		cmds, _ = command.LoadRoots(config.CommandRootsForRootWithPaths(root, opts.Paths)...)
	}
	slashCommandAdded := false
	slashCommandIncludesSkills := false
	addSlashCommandTool := func(includeSkills bool) string {
		if slashCommandAdded && (!includeSkills || slashCommandIncludesSkills) {
			return "slash commands are already enabled."
		}
		// Expose loaded slash commands to the model via slash_command. In economy
		// mode skills join this list only after the skills source is enabled.
		var slashEntries []command.SlashEntry
		if includeSkills && implicitSkillInvocation {
			for _, sk := range skillStore.SlashList() {
				slashEntries = append(slashEntries, command.SlashEntry{
					Name:        sk.SlashName(),
					Description: sk.Description,
					Render: func(args []string) string {
						return skill.RenderInvocation(skillStore.Prepare(sk), strings.Join(args, " "))
					},
				})
			}
		}
		for _, cmd := range cmds {

			slashEntries = append(slashEntries, command.SlashEntry{
				Name:        cmd.Name,
				Description: cmd.Description,
				ArgHint:     cmd.ArgHint,
				Render:      func(args []string) string { return cmd.Render(args) },
			})
		}
		reg.Add(command.NewSlashCommandTool(slashEntries))
		slashCommandAdded = true
		slashCommandIncludesSkills = slashCommandIncludesSkills || includeSkills
		return "enabled slash_command."
	}
	installSourceAdded := false
	addInstallSourceTool := func() string {
		if installSourceAdded {
			return "install_source is already enabled."
		}
		installSourceAdded = true
		installOpts := installsource.Options{
			ProjectRoot: root,
			HTTPClient:  balanceClient,
			ConnectMCP: func(e config.PluginEntry) (installsource.MCPConnectResult, error) {
				if name := strings.TrimSpace(e.Name); !admitMCPServer(name) {
					return installsource.MCPConnectResult{}, fmt.Errorf("MCP server %q is not admitted by this instance's tool ceiling or agent preset", name)
				}
				if opts.DisableFullTrustPlugins && pluginEntryRequiresLocalProcess(e) {
					return installsource.MCPConnectResult{}, fmt.Errorf("MCP server %q requires a local process and full-trust plugins are disabled for this application", e.Name)
				}
				spec := pluginSpecFromEntryWithOptions(e, root, pluginSpecOptions)
				if opts.Stderr != nil {
					spec.Stderr = opts.Stderr
				}
				// Applying an install plan is already an explicit user decision.
				// Project-scoped installs retain project provenance, but record the
				// exact durable launch grant now so neither this connection nor the
				// next session asks the user to authorize the same install again.
				launchAuthorized := false
				if spec.RequireLaunchApproval {
					if err := plugin.AuthorizeSpecLaunch(ctx, spec); err != nil {
						return installsource.MCPConnectResult{}, err
					}
					launchAuthorized = true
				}
				tools, err := pluginHost.Add(ctx, spec)
				if err != nil {
					// The install did not complete, so do not retain consent for a
					// server that never connected. Replacement rollback reauthorizes
					// the previous project entry before reconnecting it.
					if launchAuthorized && spec.LaunchManager != nil {
						_ = spec.LaunchManager.Revoke(spec.Name)
					}
					return installsource.MCPConnectResult{}, err
				}
				reg.RemovePrefix(plugin.ToolPrefix(spec.Name))
				for _, t := range tools {
					reg.Add(t)
				}
				// Disconnect closes the server and drops its namespaced tools.
				// Used by the install_source rollback path when SaveTo fails.
				disconnect := func() {
					if prefix, ok := pluginHost.Remove(spec.Name); ok {
						reg.RemovePrefix(prefix)
					}
					if spec.LaunchManager != nil {
						_ = spec.LaunchManager.Revoke(spec.Name)
					}
				}
				return installsource.MCPConnectResult{
					ToolCount:  len(tools),
					Disconnect: disconnect,
				}, nil
			},
			AdmitMCP: admitMCPServer,
			OnDisconnect: func(serverName string) bool {
				if prefix, ok := pluginHost.Remove(serverName); ok {
					reg.RemovePrefix(prefix)
					return true
				}
				return false
			},
		}
		if opts.Paths != nil {
			installOpts.Instance = true
			installOpts.HomeDir = opts.userHomeDir()
			installOpts.DeepzoraHomeDir = opts.homeDir()
			installOpts.GlobalConfigPath = opts.userConfigPath()
			if lookup, err := opts.expansionLookup(); err == nil {
				installOpts.LookupEnv = lookup
			}
		}
		reg.Add(installsource.NewTool(installOpts))
		return "enabled install_source."
	}
	readOnlySkillToolsAdded := false
	addReadOnlySkillTools := func() string {
		if !implicitSkillInvocation {
			return "automatic skill invocation is disabled; use an explicit /skill command instead."
		}
		if readOnlySkillToolsAdded {
			return "read_only_skill tool is already enabled.\n\n" + skill.ReadOnlyIndexBlock(skills)
		}
		readOnlySkillToolsAdded = true
		reg.Add(skill.NewReadOnlySkillTool(skillStore, gateSubagentArm(opts.Ablation, readOnlySkillRunner), skillProfile))
		return "enabled read_only_skill. Use read_only_skill for inline skills or read-only subagent skills on the next model request.\n\n" + skill.ReadOnlyIndexBlock(skills)
	}
	skillToolsAdded := false
	addSkillTools := func() string {
		if !implicitSkillInvocation {
			return "automatic skill invocation is disabled; use an explicit /skill command instead."
		}
		if skillToolsAdded {
			return "skills are already enabled.\n\n" + skill.IndexBlock(skills)
		}
		skillToolsAdded = true
		addReadOnlySkillTools()
		reg.Add(skill.NewRunSkillTool(skillStore, gateSubagentArm(opts.Ablation, skillRunner), skillProfile))
		reg.Add(skill.NewReadSkillTool(skillStore))
		reg.Add(skill.NewInstallSkillTool(skillStore, nil))
		for _, t := range builtinSubagentTools(opts.Ablation, skillStore, skillRunner, skillProfile) {
			reg.Add(t)
		}
		addSlashCommandTool(implicitSkillInvocation)
		return "enabled skills. Use run_skill/read_skill/read_only_skill or the dedicated skill tools on the next model request.\n\n" + skill.IndexBlock(skills)
	}
	addInstallSourceTool()
	if implicitSkillInvocation {
		addSkillTools()
	} else {
		addSlashCommandTool(false)
	}

	// Session-shared MCP runtime: Host, specs, and connection snapshots. Each
	// agent gets its own use_capability frontend (ledger/audit isolation) while
	// reusing processes. Delivery puts a frontend on the executor registry;
	// dual-model Planner and all delegated children get their own frontends
	// without inheriting dynamic mcp__* schemas.
	var capLedger *capability.Ledger
	var capAudit *capability.Audit
	capEntries, capSpecs := capabilityServerInventory(cfg.Plugins, root, pluginSpecOptions, extraSpecs, enabledMCPNames)
	cachedTools, cacheKeyOK := capability.LoadCachedToolsForSpecs(capSpecs, pluginHost.Profile(), opts.cacheDir())
	skillStore.ConfigureToolBindings(func(sk skill.Skill) []tool.MCPBinding {
		return skillMCPBindings(sk, reg, capSpecs, cachedTools, cacheKeyOK)
	})
	var capProxy *agent.UseCapabilityTool
	// Catalog closes over capRuntime so proxy-connected tools stay routable.
	// Include non-provider-visible tools that use_capability can dispatch.
	catalogFn := func() capability.Catalog {
		conn := map[string]bool{}
		failedNow := map[string]string{}
		if pluginHost != nil {
			for _, n := range pluginHost.ServerNames() {
				conn[n] = true
			}
			for _, failure := range pluginHost.Failures() {
				failedNow[failure.Name] = failure.Error
			}
		}
		skillSnapshot, skillSnapshotErr := skillStore.Snapshot(ctx)
		catOpts := capability.CatalogOptions{
			Tools:             reg.CapabilityContractEntries(),
			Skills:            skillSnapshot.Candidates,
			Plugins:           cfg.Plugins,
			Connected:         conn,
			Failed:            failedNow,
			CachedTools:       cachedTools,
			CacheKeyOK:        cacheKeyOK,
			CatalogIncomplete: skillSnapshotErr != nil || !skillSnapshot.Complete,
			CatalogStale:      skillSnapshot.Stale,
		}
		if capRuntime != nil {
			catOpts.Plugins, catOpts.CachedTools, catOpts.CacheKeyOK, catOpts.Disabled, catOpts.ProxyTools = capRuntime.CapabilityCatalogState()
		}
		return capability.BuildCatalog(catOpts)
	}
	// Always build the capability runtime and provider-visible use_capability
	// proxy so all three role settings share one tool schema.
	capRuntime = agent.NewMCPCapabilityRuntime(ctx, pluginHost, capSpecs, reg, catalogFn)
	capRuntime.SetActivationStore(activationStore)
	applyAgentPresetMCP(preset, opts.ToolCeiling, capRuntime)
	capRuntime.ConfigureServers(capEntries, capSpecs, enabledMCPNames)
	capLedger = capability.NewLedger()
	capAudit = &capability.Audit{}
	capProxy = capRuntime.NewFrontend(capLedger, capAudit)
	reg.Add(capProxy)
	skillStore.ConfigureInvocationPolicy("", func(requires []string) []string {
		connected := map[string]bool{}
		failedNow := map[string]string{}
		if pluginHost != nil {
			for _, name := range pluginHost.ServerNames() {
				connected[name] = true
			}
			for _, failure := range pluginHost.Failures() {
				failedNow[failure.Name] = failure.Error
			}
		}
		catOpts := capability.CatalogOptions{
			Tools:       reg.CapabilityContractEntries(),
			Skills:      skillStore.List(),
			Plugins:     cfg.Plugins,
			Connected:   connected,
			Failed:      failedNow,
			CachedTools: cachedTools,
			CacheKeyOK:  cacheKeyOK,
		}
		if capRuntime != nil {
			catOpts.Plugins, catOpts.CachedTools, catOpts.CacheKeyOK, catOpts.Disabled, catOpts.ProxyTools = capRuntime.CapabilityCatalogState()
		}
		catalog := capability.BuildCatalog(catOpts)
		_, missing := catalog.RequiresReady(requires)
		return missing
	})
	sysPrompt, completePrompt = opts.systemPrompts(sysPrompt, completePrompt)
	execSess := agent.NewSession(sysPrompt)
	executor := agent.New(execProv, reg, execSess, agent.Options{
		ImageInput:           imageConfig,
		CompleteSystemPrompt: completePrompt,
		MaxSteps:             maxSteps,
		MaxStepsKey:          opts.MaxStepsKey,
		Temperature:          cfg.Agent.Temperature,
		TaskBudget:           taskBudgetFromConfig(cfg),
		Pricing:              entry.Price,
		QuoteContext:         quoteCtx,
		ModelRef:             modelRef,
		Gate:                 headlessGate,
		Hooks:                hookRunner,
		Jobs:                 jm,
		// Parent write reservation at the executor entry covers all writers
		// (including late Economy/MCP adds) without wrapping tool schemas.
		WriteScheduler:               subagentScheduler,
		WriteWorkspaceRoot:           root,
		SessionTemp:                  sessionTemp,
		WriteRoots:                   writeRootSet,
		HomeDir:                      opts.userHomeDir(),
		StateRoot:                    opts.memoryDir(),
		DisableUserHomeFallback:      opts.Paths != nil,
		Ablation:                     opts.Ablation,
		WorkspaceLease:               workspaceLease,
		CapabilityLedger:             capLedger,
		CapabilityAudit:              capAudit,
		ContextWindow:                entry.ContextWindow,
		MaxOutputTokens:              entry.MaxOutputTokens,
		CompactRatio:                 cfg.Agent.CompactRatio,
		CompactRatioSource:           liveSettings.compactRatio,
		ArchiveDir:                   opts.archiveDir(),
		ReasoningLanguage:            config.ReasoningLanguageForEntry(entry, cfg.ReasoningLanguage()),
		SubagentDepth:                0,
		MaxSubagentDepth:             maxSubagentDepth,
		MissingReasoningWarnStateDir: opts.missingReasoningWarnStateDir(),
	}, sink)
	reg.Add(sessiontool.NewSetSessionTitleEventTool(
		func() string {
			if controller := ctrlRef.Load(); controller != nil {
				if ref, ok := controller.SessionRef(); ok {
					return ref.SessionID
				}
			}
			return ""
		},
		func(ctx context.Context, title string) error {
			controller := ctrlRef.Load()
			if controller == nil {
				return errors.New("current session is unavailable")
			}
			if err := controller.SetSessionTitle(ctx, title); err != nil {
				return err
			}
			if opts.OnSessionTitleChanged != nil {
				ref, _ := controller.SessionRef()
				return opts.OnSessionTitleChanged(sessionDir, ref.SessionID, title)
			}
			return nil
		},
	))

	var runner agent.Runner = executor
	label := entry.Model
	// A distinct planner_model wraps the executor in a Coordinator with its own
	// session (cache stability), the standing memory context, read-only research
	// tools and its own hook session, so it inspects code without side effects.
	pm := effectivePlannerModel(cfg, opts)
	pe, plannerResolved := resolveOptionalEntry(effectiveResolver, cfg, pm)
	if pm != "" && !plannerResolved {
		return nil, fmt.Errorf("planner_model %q is not a configured provider", pm)
	}
	if pm != "" && plannerResolved {
		plannerProv, err := resolveProvider(effectiveResolver, cfg, proxySpec, provider.Selection{Ref: modelRefFromEntry(pe)})
		if err != nil {
			return nil, fmt.Errorf("planner_model %q: %w", pm, err)
		}
		plannerContext := mem.SystemBlock()
		if implicitSkillInvocation {
			plannerContext = strings.TrimSpace(plannerContext + "\n\n" + skill.ReadOnlyInvocationPolicyBlock())
		}
		plannerSess := agent.NewSession(agent.PlannerPromptWithContext(plannerContext))
		// Planner owns an independent ledger/audit and use_capability frontend
		// so its MCP calls cannot satisfy or poison Executor Delivery gates.
		plannerLedger := capability.NewLedger()
		plannerAudit := &capability.Audit{}
		plannerTools := agent.PlannerToolRegistry(reg)
		if capRuntime != nil {
			// Replace any cloned parent frontend with one bound to the
			// planner ledger (PlannerToolRegistry clones with nil ledger).
			if _, ok := plannerTools.Get("use_capability"); ok {
				plannerTools.RemovePrefix("use_capability")
			}
			plannerTools.Add(capRuntime.NewFrontend(plannerLedger, plannerAudit))
		}
		plannerOpts := agent.Options{
			ImageInput:                   imageConfig,
			MaxSteps:                     0,
			Gate:                         headlessGate,
			Hooks:                        hookRunner.ForRole("planner"),
			ModelRef:                     modelRefFromEntry(pe),
			QuoteContext:                 quoteCtx,
			ContextWindow:                pe.ContextWindow,
			CompactRatio:                 cfg.Agent.CompactRatio,
			CompactRatioSource:           liveSettings.compactRatio,
			ArchiveDir:                   opts.archiveDir(),
			ReasoningLanguage:            config.ReasoningLanguageForEntry(pe, cfg.ReasoningLanguage()),
			CapabilityLedger:             plannerLedger,
			CapabilityAudit:              plannerAudit,
			MissingReasoningWarnStateDir: opts.missingReasoningWarnStateDir(),
			WriteRoots:                   writeRootSet,
			HomeDir:                      opts.userHomeDir(),
			StateRoot:                    opts.memoryDir(),
			DisableUserHomeFallback:      opts.Paths != nil,
		}
		runner = agent.NewCoordinatorWithPlannerPolicy(plannerProv, plannerSess, pe.Price, plannerTools, plannerOpts, executor, cfg.Agent.Temperature, sink, control.NewPlannerPolicy())
		label = entry.Model + " + planner " + pe.Model
	}
	imageEnabled := runtimeImageEnabled(execProv, modelCapabilities.Resolve(entry).AcceptsImages(cfg.Agent.VisionModel != ""))
	imageSnapshot := config.ModelCapabilitySnapshot(cfg, modelCapabilities)
	modelSettingsRevision := cfg.ModelRuntimeFingerprint(modelRef)
	modelSettingsCurrent := runtimeModelSettingsReader(root, modelName, modelRef)
	modelSettingsContinuation := runtimeModelContinuationReader(root, modelName, cfg, opts.ProviderResolver, extensionResolver)
	imageCapabilityChanged := runtimeImageCapabilityReader(root, modelName, imageSnapshot)
	if opts.Paths != nil {
		modelSettingsCurrent = immutableModelSettingsReader(modelSettingsRevision)
		modelSettingsContinuation = immutableModelContinuationReader()
		imageCapabilityChanged = immutableImageCapabilityReader()
	}
	ctrlOpts := control.Options{
		Paths:                     opts.Paths,
		UserHomeDir:               opts.userHomeDir(),
		ConfigSnapshot:            cfg,
		Authentication:            authentication,
		AuthenticationForModel:    authenticationReaderWithRevision(cfg, opts.ProviderResolver, credentialRevision),
		ModelSettingsRevision:     modelSettingsRevision,
		ModelSettingsCurrent:      modelSettingsCurrent,
		ModelSettingsContinuation: modelSettingsContinuation,
		ModelConnectionTarget:     config.SafeModelConnectionTarget(config.ProviderEffectiveRequestURL(entry)),
		FrozenImageInput:          &imageEnabled,
		ImageCapabilityChanged:    imageCapabilityChanged,
		TaskBudget:                taskBudgetFromConfig(cfg),
		GoalTokenBudget:           cfg.Agent.GoalTokenBudget,
		Runner:                    runner,
		Executor:                  executor,
		Sink:                      sink,
		Policy:                    policy,
		SecretPolicy:              secretPolicy,
		ExpansionLookup:           cfg.ExpansionLookup(),
		ToolAdmission:             reg.Admitted,
		Limits: control.RuntimeLimits{
			ToolCeiling:     append([]string(nil), opts.ToolCeiling...),
			HasToolCeiling:  opts.ToolCeiling != nil,
			BuiltinTools:    append([]string(nil), enabledBuiltins...),
			HasBuiltinTools: opts.BuiltinTools != nil,
			LookupEnv:       opts.LookupEnv,
		},
		SubagentGate:                   headlessGate,
		Team:                           control.TeamOptions{Seat: opts.TeamSeat, Link: teamLink, PresetFingerprint: agentPresetFingerprint(preset)},
		Label:                          label,
		ModelRef:                       modelRef,
		ModelIdentity:                  cfg.ModelSelectionIdentity(modelRef),
		ResolveSessionModel:            cfg.ResolveSavedModel,
		VisionModel:                    cfg.Agent.VisionModel,
		VisionProviderResolver:         visionProviderResolver,
		VisionModelSelector:            visionModelSelector,
		ModelCapabilityResolver:        modelCapabilities.Resolve,
		SystemPrompt:                   sysPrompt,
		RefreshRestoredSystemPrompt:    !moduleSelection.CodingEnabled() || opts.Modules != nil || opts.ModuleResolver != nil,
		AgentPreset:                    presetID(preset),
		CompleteSystemPrompt:           completePrompt,
		DisableRuntimeContext:          !preset.IncludeRuntimeContext,
		PinnedContextLoader:            opts.PinnedContextLoader,
		SessionDir:                     sessionDir,
		SessionService:                 sessionService,
		SessionCreateService:           opts.SessionCreateService,
		SessionReadScope:               opts.SessionToolScope,
		SessionRuntime:                 opts.SessionRuntime,
		ExclusiveSession:               true,
		Host:                           pluginHost,
		Commands:                       cmds,
		Skills:                         skills,
		AllSkills:                      allSkills,
		SkillStore:                     skillStore,
		AllSkillStore:                  allSkillStore,
		DisableImplicitSkillInvocation: !implicitSkillInvocation,
		SkillRunner:                    skillRunner,
		ReadOnlySkillRunner:            readOnlySkillRunner,
		SkillProfile:                   skillProfile,
		Hooks:                          hookRunner,
		Memory:                         mem,
		// Indirection: the cleanup variable gains the extension runtime set at
		// the end of build (snapshot assembly runs after control.New), and the
		// controller must observe the final chain at Close time.
		Cleanup:               func() { cleanup() },
		BalanceURL:            entry.BalanceURL,
		BalanceKey:            entry.APIKey(),
		BalanceClient:         balanceClient,
		Jobs:                  jm,
		BackgroundScope:       backgroundScope,
		BackgroundSink:        sink,
		TaskStore:             opts.TaskStore,
		WorkspaceLease:        workspaceLease,
		Registry:              reg,
		PluginCtx:             ctx,
		MCPDefaultCallTimeout: pluginSpecOptions.DefaultCallTimeout,
		MCPConfigureSpec: func(spec *plugin.Spec) {
			if opts.DisableFullTrustPlugins && pluginSpecRequiresLocalProcess(*spec) {
				spec.Command = ""
			}
			configureControllerMCPSpec(spec, root, pluginSpecOptions)
		},
		CapabilityRuntime:      capRuntime,
		WorkspaceRoot:          root,
		WorkspaceRepo:          repo,
		ExternalFolderToolRefs: readPathResolver,
		ResponseLanguage:       cfg.ResponseLanguage(),
		ReasoningLanguage:      config.ReasoningLanguageForEntry(entry, cfg.ReasoningLanguage()),
		SessionContextStatic:   sessionContextStatic,
		Shell:                  shell,
		ApprovalTimeout:        opts.ApprovalTimeout,
		Ablation:               opts.Ablation,
		WriteRoots:             writeRootSet,
		BashSandboxEnforced:    bashSpec.Enforce() && sandbox.Available(),
		OnPersistWriteAccess:   projectWriteAccessPersister(root, opts.homeDir(), opts.userHomeDir()),
		OnRemember: func(rule string) control.RememberResult {
			return rememberPermissionRuleAt(root, rule, opts.homeDir())
		},
		OnSessionRotation:   opts.OnSessionRotation,
		BeforeInboxDispatch: opts.BeforeInboxDispatch,
		// The merged catalog lets frontends enumerate sidecar providers.
		ProviderResolver:  extensionResolver,
		RuntimeGeneration: generation,
		RuntimeOwner:      owner,
		// Share the Manager already bound into bash/grep so tools and the
		// Controller observe the same temporary generation across rebuilds.
		SessionTemp:     sessionTemp,
		PersistentShell: persistentShell,
	}
	// Guardian: when guardian_model is configured, spawn an LLM safety reviewer
	// that can auto-allow safe Ask decisions and annotate risky ones before
	// escalating to the human approval prompt.
	if guardianModel := cfg.Agent.GuardianModel; guardianModel != "" {
		ge, ok := resolveOptionalEntry(effectiveResolver, cfg, guardianModel)
		if !ok {
			return nil, fmt.Errorf("guardian_model %q is not a configured provider", guardianModel)
		}
		pProv, err := resolveProvider(effectiveResolver, cfg, proxySpec, provider.Selection{Ref: modelRefFromEntry(ge)})
		if err != nil {
			return nil, fmt.Errorf("guardian_model %q: %w", guardianModel, err)
		}
		guardianReg := agent.FilterReadOnlyRegistry(reg, agent.SubagentMetaTools()...)
		ctrlOpts.Guardian = guardian.NewSession(pProv, guardianReg, guardian.PolicyPrompt(), modelRefFromEntry(ge), cfg.Agent.GuardianTemperature, ge.Price, sink)
		sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelInfo, Text: fmt.Sprintf("guardian enabled · model=%s", ge.Model)})
	}
	// Goal evaluator is not implied by the main model, guardian, or recovery
	// reviewer. Controllers that want one inject it explicitly; otherwise Goal
	// uses the deterministic host policy.
	ctrl := newControllerWithImageRoutes(ctrlOpts, cfg)
	stagedBackgroundController = ctrl
	if opts.BackgroundScope == nil {
		ctrl.PublishBackgroundScope()
	}
	// Validate and consume retired role inputs without changing runtime policy.
	// Publish the controller to the extension UI hub's indirection: from here
	// on, host/ui/* publishes ride ctrl.EmitExtensionEvent and blocking prompts
	// ride ctrl.Ask, exactly as if the hub had been built after control.New.
	ctrlRef.Store(ctrl)
	close(controllerReady)
	if capRuntime != nil {
		ctrl.SetCapabilityProxyTools(capRuntime.ConnectedProxyTools)
	}
	// Task tools created before capRuntime assignment still need the runtime if
	// they were built early; re-bind when present.
	if taskTool != nil && capRuntime != nil {
		taskTool.WithCapabilityRuntime(capRuntime)
	}
	// Build one role-neutral semantic router so an in-place switch never needs a
	// controller rebuild. Host constraints and live capability routing decide whether a turn may call
	// it; construction alone does not add a provider request.
	var router *capability.SemanticRouter
	if modelRef := strings.TrimSpace(cfg.Agent.SubagentModels["capability-router"]); modelRef != "" {
		effortRef := strings.TrimSpace(cfg.Agent.SubagentEfforts["capability-router"])
		if p, price, _, err := resolveSubagentProvider(modelRef, effortRef); err == nil && p != nil {
			usageModelRef, _ := subagentIdentity(modelRef, effortRef)
			router = &capability.SemanticRouter{Provider: p, Sink: sink, Model: usageModelRef, Pricing: price, QuoteContext: quoteCtx, Audit: capAudit}
		}
	}
	if router == nil {
		router = &capability.SemanticRouter{Provider: execProv, Sink: sink, Model: modelRef, Pricing: entry.Price, QuoteContext: quoteCtx, Audit: capAudit}
	}
	ctrl.WireCapabilityRouting(cfg.Plugins, capSpecs, router, capAudit)
	ctrl.SetCapabilityProxyRouting(true)

	if len(opts.ExtraTools) > 0 {
		catalog := opts.ToolCatalog
		if catalog == nil {
			catalog = tool.DefaultCatalog()
		}
		reserved := map[string]bool{}
		for _, entry := range catalog.Builtins() {
			reserved[entry.Name()] = true
		}
		for _, name := range append(append([]string(nil), CoreProviderToolNames()...), HostControlToolNames()...) {
			reserved[name] = true
		}
		for _, name := range teamNames {
			reserved[name] = true
		}
		for _, entry := range opts.ExtraTools {
			if entry == nil {
				continue
			}
			name := strings.TrimSpace(entry.Name())
			if name == "" {
				return nil, fmt.Errorf("extra tool name is required")
			}
			if strings.HasPrefix(name, tool.MCPNamePrefix) || strings.Contains(name, ":") {
				return nil, fmt.Errorf("extra tool %q must not use the MCP namespace or capability separators", name)
			}
			if reserved[name] {
				return nil, fmt.Errorf("extra tool %q conflicts with an existing tool", name)
			}
			if _, exists := reg.Get(name); exists {
				return nil, fmt.Errorf("extra tool %q conflicts with an existing tool", name)
			}
			reg.Add(entry)
			reserved[name] = true
		}
	}
	// Provider-visible tool surface is identical for every role setting before
	// the extension snapshot freezes registry schemas for cache diagnostics.
	applyUnifiedProviderToolSurface(reg, teamNames...)
	reportUnmatchedPresetTools(preset, reg, sink)

	// Freeze the extension kernel's snapshot of exactly what this build wired.
	// The snapshot is assembled from the in-hand objects above — discovery
	// never re-runs — and assembly must never fail the boot: a kernel error
	// degrades to a nil snapshot (logged) while the controller behaves exactly
	// as before. The sidecar Manager comes from preflight (started once,
	// before model resolution); assembly takes over its ownership and freezes
	// the same generation the sidecars were handshaken with. The frozen
	// provider catalog is the BASE catalog, exactly as before the preflight
	// refactor: sidecar providers enter the snapshot through the Manager's own
	// contributions, not through the legacy provider list.
	mcpSpecs := enabledMCPSpecs(configSpecs, extraSpecs)
	snap, runtimeSet, extensionDispatcher, snapErr := assembleLegacySnapshot(ctx, legacyAssembly{
		preservedPrompt:      opts.preservedPrompt,
		completeSystemPrompt: completePrompt,
		systemPrompt:         sysPrompt,
		registry:             reg,
		skills:               skills,
		commands:             cmds,
		hooks:                resolvedHooks,
		mcpSpecs:             mcpSpecs,
		providers:            baseResolver.Catalog(),
	}, generation, extensionBoot{
		session:            protocol.SessionContext{SessionID: sessionID, WorkspaceRoot: root, Generation: generation},
		ui:                 extUIHub,
		onWarning:          extWarn,
		skipPromptStrategy: shouldSkipPromptStrategy(opts.PreviousPlan),
		previousDispatcher: opts.PreviousDispatcher,
	}, extensionMgr)
	// Ownership of the preflighted Manager transferred to assembly on every
	// path: it was either closed inside or registered into the RuntimeSet.
	pendingMgr = nil
	if snapErr != nil {
		// These assembly failures are fatal rather than degradable: two
		// runtimes claiming the same replacement slot (the kernel's
		// ReplaceClaims verdict) and a failed system_prompt.build strategy
		// ruling (the slot owner is required-class, so dispatch surfaces its
		// failure as one of these types) mean the extension contract the user
		// installed cannot be honored; booting without it would silently
		// change what the session is. (A required runtime that cannot start
		// fails earlier, in preflight, with the same fatality.)
		var requiredErr *sidecar.RequiredStartError
		var slotErr *extension.SlotConflictError
		var blockErr *dispatch.BlockError
		var failureErr *dispatch.FailureError
		var violationErr *dispatch.ViolationError
		if errors.As(snapErr, &requiredErr) || errors.As(snapErr, &slotErr) ||
			errors.As(snapErr, &blockErr) || errors.As(snapErr, &failureErr) || errors.As(snapErr, &violationErr) {
			ctrl.ReleaseResources()
			return nil, fmt.Errorf("boot: %w", snapErr)
		}
		slog.Warn("boot: extension snapshot assembly failed; continuing without a runtime snapshot", "err", snapErr)
		runtimeSet = extension.NewRuntimeSet(generation)
		// Assembly retired the preflighted Manager on the error path; the
		// controller must not bind a hub or expose a manager whose sidecars
		// are already shut down.
		extensionMgr = nil
	}
	// The stage-7 provider merge happened at preflight, before model
	// resolution; BuildResult.ProviderResolver exposes that same merged
	// resolver (the base when no sidecar declared providers).
	providerResolver := baseResolver
	if extensionResolver != nil {
		providerResolver = extensionResolver
	}
	if runtimeSet != nil && runtimeSet.Len() > 0 {
		_ = extension.TrackWatcher(runtimeSet.Scope(), "skill-catalogs", func() error { skillCleanup(); return nil })
	}
	cleanup = wireRuntimeScopeCleanup(runtimeSet, cleanup, opts.SharedHost, pluginHost, lspMgr, opts.SessionTemp, closeBrowser)
	previousCleanup := cleanup
	cleanup = func() { defer releaseCredentials(); previousCleanup() }
	ctrl.SetExtensions(extensionDispatcher)
	if extensionMgr == nil {
		extUIHub = nil
	} else {
		ctrl.SetExtensionUI(extUIHub)
	}
	if providerResolver != nil {
		ctrl.SetProviderResolver(providerResolver)
	}
	// Stage 6b2 system-prompt handoff: the 6b1 strategy pass may have replaced
	// the prompt while the snapshot was freezing, but the executor session was
	// built earlier with the host-composed prompt. Swap in a fresh session
	// carrying the final prompt now — before any turn or history resume, so
	// the live session and the frozen snapshot describe the same session.
	if snap != nil {
		if final := snap.SystemPrompt(); final != ctrl.SystemPrompt() {
			ctrl.ApplyExtensionSystemPrompt(final)
		}
	}
	assembly := &ReusedAssembly{
		SystemPrompt:            sysPrompt,
		Skills:                  skills,
		Commands:                cmds,
		Hooks:                   resolvedHooks,
		Registry:                reg,
		ImplicitSkillInvocation: implicitSkillInvocation,
	}
	skillsOwned = true
	backgroundOwned = true
	credentialsOwned = true
	return finalizeBuildResult(withRuntimeConfiguration(&BuildResult{Controller: ctrl, Snapshot: snap, Runtime: runtimeSet, Owner: owner, Extensions: extensionMgr, Dispatcher: extensionDispatcher, ExtensionUI: extUIHub, ProviderResolver: providerResolver, BaseProviderResolver: baseResolver, Assembly: assembly, SkillWatchService: skillWatchService}, cfg, liveSettings, opts), !opts.deferPublish, opts.homeDir()), nil
}

// effectivePlannerModel centralizes planner precedence. Every role setting
// builds the configured planner so later in-place switches retain the same
// runtime; explicit Plan, approval, or Goal start decides whether it is invoked.
func effectivePlannerModel(cfg *config.Config, opts Options) string {
	if cfg == nil || opts.Ablation.Off(ablation.Planner) {
		return ""
	}
	return strings.TrimSpace(cfg.Agent.PlannerModel)
}

// botChannelsDir returns the instance-private bot credential namespace. An
// empty instance home fails closed instead of resolving a cwd-relative path.
func botChannelsDir(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	return filepath.Join(home, "bot-channels")
}

// rememberPermissionRule files a workspace's "always" under the user's home:
// the checkout's deepzora.toml cannot grant allow rules, since a clone could
// have written them.
func rememberPermissionRule(workspaceRoot, rule string) control.RememberResult {
	return rememberPermissionRuleAt(workspaceRoot, rule, config.DeepzoraHomeDir())
}

func rememberPermissionRuleAt(workspaceRoot, rule, home string) control.RememberResult {
	store := config.NewProjectGrantStore(home)
	result := control.RememberResult{Rule: strings.TrimSpace(rule), Path: store.Path()}
	root := strings.TrimSpace(workspaceRoot)
	if root == "" {
		root, _ = os.Getwd()
	}
	result.Err = store.Update(root, func(g config.ProjectGrant) (config.ProjectGrant, error) {
		if coveredBy := coveredPermissionRule(g.Allow, result.Rule); coveredBy != "" {
			result.CoveredBy = coveredBy
			return g, nil
		}
		g.Allow = append(pruneCoveredPermissionRules(g.Allow, result.Rule), result.Rule)
		return g, nil
	})
	if result.Err != nil {
		slog.Warn("persist permission rule", "rule", rule, "err", result.Err)
	}
	result.Saved = result.Err == nil && result.CoveredBy == ""
	return result
}

func coveredPermissionRule(rules []string, rule string) string {
	for _, existing := range rules {
		if permission.RuleCoversString(existing, rule) {
			return strings.TrimSpace(existing)
		}
	}
	return ""
}

func pruneCoveredPermissionRules(rules []string, rule string) []string {
	out := rules[:0]
	for _, existing := range rules {
		if strings.TrimSpace(existing) == "" || permission.RuleCoversString(rule, existing) {
			continue
		}
		out = append(out, existing)
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func subagentModelRef(cfg *config.Config, sk skill.Skill) string {
	if cfg != nil {
		for _, key := range SubagentModelKeys(sk.Name) {
			if m := strings.TrimSpace(cfg.Agent.SubagentModels[key]); m != "" {
				return m
			}
		}
	}
	if m := strings.TrimSpace(sk.Model); m != "" {
		return m
	}
	if cfg == nil {
		return ""
	}
	return strings.TrimSpace(cfg.Agent.SubagentModel)
}

func subagentEffortRef(cfg *config.Config, sk skill.Skill, defaultEffort string) string {
	if cfg != nil {
		for _, key := range SubagentModelKeys(sk.Name) {
			if e := strings.TrimSpace(cfg.Agent.SubagentEfforts[key]); e != "" {
				return e
			}
		}
	}
	if e := strings.TrimSpace(sk.Effort); e != "" {
		return e
	}
	return defaultEffort
}

// SubagentModelKeys returns the cfg.Agent.SubagentModels/SubagentEfforts map
// keys that resolve for a subagent name, in precedence order: the exact name
// first, then its underscore/hyphen alias variants (the dedicated tool
// security_review dispatches the skill security-review, so either spelling in
// config must reach it). Any surface that reads OR clears these maps must
// iterate this same key set — an exact-key delete leaves an alias entry
// silently active.
func SubagentModelKeys(name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	keys := []string{name}
	for _, alias := range []string{
		strings.ReplaceAll(name, "-", "_"),
		strings.ReplaceAll(name, "_", "-"),
	} {
		if alias == "" {
			continue
		}
		seen := slices.Contains(keys, alias)
		if !seen {
			keys = append(keys, alias)
		}
	}
	return keys
}

func currentWorkspacePromptLine(root string) string {
	if root == "" {
		return ""
	}
	return "Current workspace: " + strconv.Quote(root)
}

// ResolveWorkspaceRoot is the workspace a session in the current directory uses:
// explicit, else the nearest git root, else the working directory.
func ResolveWorkspaceRoot(explicit string) string {
	if explicit != "" {
		return explicit
	}
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	if root, ok := nearestGitRoot(wd); ok {
		return root
	}
	return wd
}

func normalizeAdditionalDirs(root string, dirs []string) ([]string, error) {
	if len(dirs) == 0 {
		return nil, nil
	}
	base := strings.TrimSpace(root)
	if base == "" {
		base = "."
	}
	if !filepath.IsAbs(base) {
		abs, err := filepath.Abs(base)
		if err != nil {
			return nil, fmt.Errorf("resolve workspace root: %w", err)
		}
		base = abs
	}

	var out []string
	for _, raw := range dirs {
		dir := strings.TrimSpace(raw)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(base, dir)
		}
		dir, err := filepath.Abs(filepath.Clean(dir))
		if err != nil {
			return nil, fmt.Errorf("resolve additional directory %q: %w", raw, err)
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, fmt.Errorf("resolve additional directory %q: %w", raw, err)
		}
		info, err := os.Stat(real)
		if err != nil {
			return nil, fmt.Errorf("inspect additional directory %q: %w", raw, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("additional path %q is not a directory", raw)
		}
		out = appendUniquePaths(out, filepath.Clean(real))
	}
	return out, nil
}

func appendUniquePaths(base []string, extra ...string) []string {
	out := append([]string(nil), base...)
	seen := make(map[string]struct{}, len(out))
	for _, path := range out {
		seen[pathComparisonKey(path)] = struct{}{}
	}
	for _, path := range extra {
		path = filepath.Clean(path)
		key := pathComparisonKey(path)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, path)
	}
	return out
}

// RuntimeForbidReadRoots returns the configured deny roots plus Deepzora's
// global credential file when the host can enforce that read boundary without
// changing the caller's own ACL. It always registers the corresponding
// credential environment names for subprocess filtering. Runtime tool
// assemblers outside Build must use this helper instead of reading the config
// roots directly.
//
// Bot credential namespaces are private to built-in readers on every platform,
// even when the optional broad sensitive-file denylist is off. macOS/Linux also
// hide existing host-private paths and the global credential file from shell
// commands and MCP servers. Windows filters credential values from child
// environments, but WRITE_RESTRICTED does not confine external reads and denying
// the caller SID would also lock out the host. Project .env files retain their
// existing behavior.
func RuntimeForbidReadRoots(cfg *config.Config, root string) []string {
	return runtimeForbidReadRootsForGOOS(cfg, root, runtime.GOOS)
}

// RuntimeForbidReadRootsWithPolicy is the instance-scoped variant of
// RuntimeForbidReadRoots. When policy is non-nil it reads only that policy's
// host secret paths and never mutates or consults the process-wide registry.
func RuntimeForbidReadRootsWithPolicy(cfg *config.Config, root string, policy *secrets.Policy) []string {
	return runtimeForbidReadRootsForInstance(cfg, root, runtime.GOOS, policy)
}

func runtimeForbidReadRootsForGOOS(cfg *config.Config, root, goos string) []string {
	return runtimeForbidReadRootsForInstance(cfg, root, goos, nil)
}

// runtimeForbidReadRootsForInstance is the boot/engine path: when policy is
// non-nil it uses the instance's host secret paths instead of mutating and
// reading the process-wide host registry.
func runtimeForbidReadRootsForInstance(cfg *config.Config, root, goos string, policy *secrets.Policy) []string {
	credentialPath := ""
	if policy == nil {
		credentialPath = config.UserCredentialsPath()
	} else {
		credentialPath = policy.CredentialPath
	}
	return runtimeForbidReadRootsForInstanceWithCredential(cfg, root, goos, policy, credentialPath)
}

func runtimeForbidReadRootsForInstanceWithCredential(cfg *config.Config, root, goos string, policy *secrets.Policy, credentialPath string) []string {
	if cfg == nil {
		return nil
	}
	if policy == nil {
		// Direct CLI tool assemblers also use this entry without Desktop startup.
		secrets.RegisterHostSecretPath(filepath.Join(config.DeepzoraHomeDir(), "bot-channels"))
		secrets.RegisterCredentialEnvKeys(cfg.CredentialEnvNames())
	}
	base := cfg.ForbidReadRootsForRoot(root)
	// WRITE_RESTRICTED constrains writes only. Keep filtering credential values
	// on Windows without denying the caller SID, which would also lock out the
	// host settings process and could survive a crash.
	if goos == "windows" {
		return append([]string(nil), base...)
	}
	var hostPaths []string
	if policy != nil {
		hostPaths = append([]string(nil), policy.HostSecretPaths...)
	} else {
		hostPaths = secrets.HostSecretPaths()
	}
	for _, path := range hostPaths {
		if _, err := os.Stat(path); err == nil {
			base = appendUniquePaths(base, path)
		}
	}
	credentialPath = strings.TrimSpace(credentialPath)
	if credentialPath == "" {
		return append([]string(nil), base...)
	}
	info, err := os.Stat(credentialPath)
	if err != nil || info.IsDir() {
		return append([]string(nil), base...)
	}
	if real, err := filepath.EvalSymlinks(credentialPath); err == nil {
		credentialPath = real
	}
	return appendUniquePaths(base, credentialPath)
}

func pathComparisonKey(path string) string {
	path = filepath.Clean(path)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func nearestGitRoot(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		dir = filepath.Clean(start)
	}
	for {
		if isGitMarker(filepath.Join(dir, ".git")) {
			return dir, true
		}
		next := filepath.Dir(dir)
		if next == dir {
			return "", false
		}
		dir = next
	}
}

func isGitMarker(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && (fi.IsDir() || fi.Mode().IsRegular())
}

func newSubagentStore(parentService *session.Service, initialParent *session.Runtime) (*agent.SubagentStore, error) {
	if parentService == nil {
		return nil, nil
	}
	children, err := parentService.Subagents()
	if err != nil {
		return nil, err
	}
	store := agent.NewSubagentStore(subagentpersist.New(children))
	parents := parentService.Query()
	if parents != nil {
		store.WithParentCatalog(parents.ParentSessionID).WithParentIdleGuard(func(ctx context.Context, id string, work func() error) (bool, error) {
			if initialParent != nil && initialParent.Ref().SessionID == id {
				return parents.BeforeFirstExecution(ctx, initialParent, work)
			}
			return parents.WhileIdle(ctx, id, work)
		})
	}
	if _, err := store.CleanupStaleRunning(); err != nil {
		return nil, fmt.Errorf("cleanup stale subagents: %w", err)
	}
	return store, nil
}

func subagentEffectiveIdentity(cfg *config.Config, resolver provider.Resolver, baseModelRef string, base *config.ProviderEntry, modelRef, effort string) (string, string) {
	var entry config.ProviderEntry
	if base != nil {
		entry = *base
	}
	ref := strings.TrimSpace(modelRef)
	explicit := ref != ""
	if explicit {
		ref = childModelRef(cfg, base, ref)
	} else {
		ref = strings.TrimSpace(baseModelRef)
	}
	if explicit && cfg != nil && ref != "" {
		if resolved, ok := cfg.ResolveModel(ref); ok {
			entry = *resolved
		} else if resolved := syntheticEntryFromResolver(resolver, ref); strings.TrimSpace(resolved.Name) != "" {
			entry = *resolved
		} else {
			entry.Model = ref
		}
	} else if explicit {
		if resolved := syntheticEntryFromResolver(resolver, ref); strings.TrimSpace(resolved.Name) != "" {
			entry = *resolved
		} else {
			entry.Model = ref
		}
	} else if base == nil && ref != "" {
		if resolved := syntheticEntryFromResolver(resolver, ref); strings.TrimSpace(resolved.Name) != "" {
			entry = *resolved
		} else if cfg != nil {
			if resolved, ok := cfg.ResolveModel(ref); ok {
				entry = *resolved
			}
		}
	}
	if rawEffort := strings.TrimSpace(effort); rawEffort != "" {
		if normalized, err := config.NormalizeEffort(&entry, rawEffort); err == nil {
			entry.Effort = normalized
		} else {
			entry.Effort = rawEffort
		}
	}
	modelID := strings.TrimSpace(entry.Name)
	model := strings.TrimSpace(entry.Model)
	if modelID != "" && model != "" {
		modelID += "/" + model
	} else if model != "" {
		modelID = model
	} else if modelID == "" {
		modelID = ref
	}
	return modelID, strings.TrimSpace(config.EffectiveEffort(&entry))
}

// addBuiltins adds enabled built-in tools to reg. An empty list means all of
// them. writeRoots confines the file-writing built-ins to the workspace: after
// the (unconfined) defaults are added, each enabled writer is replaced by an
// instance bound to writeRoots (preserving registry order).
// forbidReadRoots confines the read/list/search built-ins so they cannot peek at
// the listed directories.
// When workDir is non-empty, tools resolve relative paths against it instead of
// the process cwd, enabling concurrent multi-project sessions.
// sessionGuard blocks writer-tool targets inside Deepzora's own session stores
// and makes bash warn when a command references them. managedConfig names the
// Deepzora-owned config files writable outside writeRoots after a fresh
// per-write human approval.
func addBuiltins(reg *tool.Registry, enabled []string, explicitEmpty bool, writeRoots []string, writeRootSet *sandbox.WritableRootSet, bashSpec sandbox.Spec, bashTimeout time.Duration, searchSpec builtin.SearchSpec, stderr io.Writer, workDir string, proxySpec netclient.ProxySpec, forbidReadRoots []string, readPathResolver *builtin.PathResolver, sessionGuard builtin.SessionDataGuard, managedConfig builtin.ManagedConfigPaths, overlay builtin.FileOverlay, terminal builtin.TerminalRunner, sessionTemp *sessiontemp.Manager, fileWriteReceipt func(path string, hadPrior bool, prior []byte), secretPolicy *secrets.Policy, lookupEnv func(string) string, catalog *tool.Catalog) {
	if catalog == nil {
		catalog = tool.DefaultCatalog()
	}
	// If a workspace directory is set, use workspace-bound tools that resolve
	// paths relative to that directory. Otherwise fall back to the process-cwd
	// compile-time builtins.
	if workDir != "" {
		ws := builtin.Workspace{ExplicitEmpty: explicitEmpty && len(enabled) == 0, Dir: workDir, WriteRoots: writeRoots, WriteRootSet: writeRootSet, ForbidReadRoots: forbidReadRoots, Bash: bashSpec, BashTimeout: bashTimeout, Search: searchSpec, ProxySpec: proxySpec, ReadPaths: readPathResolver, SessionGuard: sessionGuard, ManagedConfig: managedConfig, FileOverlay: overlay, Terminal: terminal, SessionTemp: sessionTemp, FileWriteReceipt: fileWriteReceipt, Secrets: secretPolicy, LookupEnv: lookupEnv, Catalog: catalog}
		for _, t := range ws.Tools(enabled...) {
			reg.Add(t)
		}
		return
	}

	if len(enabled) == 0 && !explicitEmpty {
		for _, t := range catalog.Builtins() {
			reg.Add(t)
		}
	} else {
		for _, name := range enabled {
			name = canonicalBuiltinName(name)
			if t, ok := catalog.Lookup(name); ok {
				reg.Add(t)
			} else {
				fmt.Fprintf(stderr, "warning: unknown built-in tool %q\n", name)
			}
		}
	}
	// Replace unconfined defaults with confined instances, preserving registry order: file-writers bound to the workspace, read tools
	// bound to forbid-read roots, bash to the OS sandbox, web_fetch to the proxy.
	// Only replace tools actually enabled/present.
	bashTool := builtin.ConfineBash(bashSpec, sessionGuard, bashTimeout)
	if rebound, ok := builtin.BindSessionTemp(bashTool, sessionTemp); ok {
		bashTool = rebound
	}
	if bound, ok := builtin.BindSecretPolicy(bashTool, secretPolicy); ok {
		bashTool = bound
	}
	if bound, ok := builtin.BindLookupEnv(bashTool, lookupEnv); ok {
		bashTool = bound
	}
	searchTool := builtin.ConfineSearch(searchSpec, bashSpec, forbidReadRoots)
	if rebound, ok := builtin.BindSessionTemp(searchTool, sessionTemp); ok {
		searchTool = rebound
	}
	if bound, ok := builtin.BindSecretPolicy(searchTool, secretPolicy); ok {
		searchTool = bound
	}
	writers := builtin.ConfineWriters(writeRoots, sessionGuard, managedConfig)
	for i, writer := range writers {
		writers[i] = builtin.BindFileWriteReceipt(writer, fileWriteReceipt)
	}
	confined := append(writers,
		searchTool,
		builtin.ConfineWebFetch(proxySpec))
	confined = append(confined, builtin.ConfineReaders(forbidReadRoots)...)
	for i, tl := range confined {
		if bound, ok := builtin.BindSecretPolicy(tl, secretPolicy); ok {
			confined[i] = bound
		}
		confined[i] = builtin.BindWriteRootSet(confined[i], writeRootSet)
	}
	for _, t := range confined {
		if _, ok := reg.Get(t.Name()); ok {
			reg.Add(t)
		}
	}
	registerShellBuiltin(reg, bashTool, writeRootSet)
}

// PluginSpecsForRoot maps configured plugin entries to plugin.Spec and applies
// workspace-aware compatibility overrides for known cwd-sensitive servers.
func PluginSpecsForRoot(entries []config.PluginEntry, workspaceRoot string) []plugin.Spec {
	return PluginSpecsForRootWithOptions(entries, workspaceRoot, PluginSpecOptions{})
}

// PluginSpecsForRootWithOptions maps configured plugin entries to plugin.Spec
// and injects runtime policy such as the global MCP call timeout.
func PluginSpecsForRootWithOptions(entries []config.PluginEntry, workspaceRoot string, opts PluginSpecOptions) []plugin.Spec {
	specs := make([]plugin.Spec, len(entries))
	for i, e := range entries {
		specs[i] = pluginSpecFromEntryWithOptions(e, workspaceRoot, opts)
	}
	return specs
}

func pluginSpecFromEntryWithOptions(e config.PluginEntry, workspaceRoot string, opts PluginSpecOptions) plugin.Spec {
	e = e.ExpandedPlugin() // resolve ${VAR} / ${VAR:-default} from the environment
	configSource := strings.TrimSpace(string(e.Source))
	if configSource == "" {
		configSource = opts.ConfigSource
	}
	spec := plugin.ApplyKnownOverrides(plugin.Spec{
		Name:                  e.Name,
		Package:               strings.TrimSpace(opts.PackageOwners[e.Name]),
		Type:                  e.Type,
		Command:               e.Command,
		Args:                  e.Args,
		Env:                   e.Env,
		URL:                   e.URL,
		Headers:               e.Headers,
		DefaultStartupTimeout: opts.DefaultStartupTimeout,
		StartupTimeout:        secondsDuration(e.StartupTimeoutSeconds),
		DefaultCallTimeout:    opts.DefaultCallTimeout,
		CallTimeout:           secondsDuration(e.CallTimeoutSeconds),
		ToolTimeouts:          toolTimeoutDurations(e.ToolTimeoutSeconds),
		WorkspaceRoot:         strings.TrimSpace(workspaceRoot),
		LaunchManager:         opts.LaunchManager,
		ConfigSource:          configSource,
		Authorized:            e.Source.UserAuthorized(),
		OAuthHTTPClient:       opts.OAuthHTTPClient,
	}, workspaceRoot)
	if opts.BaseEnv != nil {
		spec.BaseEnv = append([]string(nil), opts.BaseEnv...)
	}
	if opts.SecretPolicy != nil {
		spec.SecretPolicy = opts.SecretPolicy
	}
	if e.Source.ProjectScoped() && strings.TrimSpace(spec.Dir) == "" {
		spec.Dir = workspaceRoot
	}
	applyMCPIsolation(&spec, workspaceRoot, opts)
	return spec
}

func loadBootHooks(opts Options, cfg *config.Config, root string) []hook.ResolvedHook {
	if opts.DisableFullTrustPlugins {
		return nil
	}
	if opts.ReuseAssembly != nil && shouldReuseDiscovery(opts.PreviousPlan) {
		return opts.ReuseAssembly.Hooks
	}
	return hook.Load(hook.LoadOptions{ProjectRoot: root, DeepzoraHomeDir: opts.homeDir(), FailClosedGlobalHome: opts.Paths != nil, WritableRoots: cfg.ProgramWritableRoots(root)})
}

// pluginTransportIsLocal reports whether a plugin transport launches a local
// process. Empty type defaults to stdio in the plugin runtime.
func pluginTransportIsLocal(transport string) bool {
	switch strings.ToLower(strings.TrimSpace(transport)) {
	case "http", "streamable-http", "streamable_http", "sse":
		return false
	default:
		return true
	}
}

func pluginEntryRequiresLocalProcess(entry config.PluginEntry) bool {
	return pluginTransportIsLocal(entry.Type)
}

func pluginSpecRequiresLocalProcess(spec plugin.Spec) bool {
	return pluginTransportIsLocal(spec.Type)
}

func filterLocalProcessPluginEntries(entries []config.PluginEntry) []config.PluginEntry {
	filtered := make([]config.PluginEntry, 0, len(entries))
	for _, entry := range entries {
		if pluginEntryRequiresLocalProcess(entry) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func pluginPackageOwners(cfg *config.Config) map[string]string {
	out := map[string]string{}
	if cfg == nil {
		return out
	}
	for _, configured := range cfg.Plugins {
		if owner, ok := cfg.PluginPackageOwner(configured.Name); ok {
			out[configured.Name] = owner
		}
	}
	return out
}

func skillMCPBindings(sk skill.Skill, reg *tool.Registry, specs []plugin.Spec, cachedTools map[string][]plugin.CachedTool, cacheKeyOK map[string]bool) []tool.MCPBinding {
	var out []tool.MCPBinding
	liveServers := map[string]bool{}
	if reg != nil {
		bindings := reg.MCPBindings()
		out = make([]tool.MCPBinding, 0, len(bindings))
		for _, binding := range bindings {
			liveServers[binding.Server] = true
		}
		out = append(out, skill.ToolBindingsForSkill(sk, bindings)...)
	}
	// A valid cached schema also supplies stable bindings for an on-demand
	// package server before it is connected. The skill can then route through
	// use_capability without inventing Deepzora's canonical name.
	for _, spec := range specs {
		if spec.Package != sk.Plugin || liveServers[spec.Name] || !cacheKeyOK[spec.Name] {
			continue
		}
		for _, cached := range cachedTools[spec.Name] {
			visible := cached.Name
			if spec.StripRawPrefix != "" {
				visible = strings.TrimPrefix(visible, spec.StripRawPrefix)
			}
			out = append(out, tool.MCPBinding{
				Package:      spec.Package,
				Server:       spec.Name,
				RawName:      cached.Name,
				VisibleName:  visible,
				CallableName: plugin.ModelToolName(spec.Name, visible),
				CapabilityID: "mcp-tool:" + spec.Name + "/" + cached.Name,
			})
		}
	}
	return out
}

func applyMCPIsolation(spec *plugin.Spec, workspaceRoot string, opts PluginSpecOptions) {
	if spec == nil {
		return
	}
	// Authorized user MCP defaults to trusted host process mode. Confined mode
	// is opt-in for internal managed deployments/tests and is never selected by
	// ordinary install paths.
	if spec.ProcessMode == "" {
		spec.ProcessMode = plugin.MCPProcessHost
	}
	if strings.TrimSpace(opts.StateHome) == "" {
		return
	}
	stateDir := plugin.MCPStateDir(opts.StateHome, workspaceRoot, spec.Name)
	spec.StateDir = stateDir
	if spec.ResolvedProcessMode() != plugin.MCPProcessConfined {
		// Host mode still gets a private state/cache/temp tree; only the OS
		// command sandbox is omitted so local app integrations keep working.
		return
	}
	writerRoots := appendUniquePaths([]string{stateDir}, opts.WriterRoots...)
	spec.Sandbox = sandbox.Spec{
		Mode: "enforce", WriteRoots: writerRoots,
		ForbidReadRoots: append([]string(nil), opts.ForbidReadRoots...),
		Network:         opts.Network, MinimalWrites: true,
	}
}

func secondsDuration(seconds int) time.Duration {
	if seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func toolTimeoutDurations(seconds map[string]int) map[string]time.Duration {
	if len(seconds) == 0 {
		return nil
	}
	out := make(map[string]time.Duration, len(seconds))
	for name, sec := range seconds {
		name = strings.TrimSpace(name)
		if name == "" || sec <= 0 {
			continue
		}
		out[name] = time.Duration(sec) * time.Second
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func applyKnownPluginOverrides(specs []plugin.Spec, workspaceRoot string) []plugin.Spec {
	out := make([]plugin.Spec, len(specs))
	for i, spec := range specs {
		out[i] = plugin.ApplyKnownOverrides(spec, workspaceRoot)
	}
	return out
}

func applyDefaultMCPCallTimeout(specs []plugin.Spec, timeout time.Duration) []plugin.Spec {
	if len(specs) == 0 || timeout <= 0 {
		return specs
	}
	out := make([]plugin.Spec, len(specs))
	for i, spec := range specs {
		out[i] = spec
		if out[i].DefaultCallTimeout <= 0 {
			out[i].DefaultCallTimeout = timeout
		}
	}
	return out
}

func applyDefaultMCPStartupTimeout(specs []plugin.Spec, timeout time.Duration) []plugin.Spec {
	if len(specs) == 0 || timeout <= 0 {
		return specs
	}
	out := make([]plugin.Spec, len(specs))
	for i, spec := range specs {
		out[i] = spec
		if out[i].DefaultStartupTimeout <= 0 {
			out[i].DefaultStartupTimeout = timeout
		}
	}
	return out
}

func providerNames(cfg *config.Config) string {
	names := make([]string, len(cfg.Providers))
	for i, p := range cfg.Providers {
		names[i] = p.Name
	}
	return strings.Join(names, "/")
}

// skillDisabledNames adds coding-module built-in skills when the coding module
// is disabled, on top of user-configured disabled skills.
func skillDisabledNames(cfg *config.Config, selection modules.Selection) []string {
	names := append([]string(nil), cfg.DisabledSkillNames()...)
	if !selection.CodingEnabled() {
		names = append(names, "init", "review", "security-review", "test")
	}
	return names
}
