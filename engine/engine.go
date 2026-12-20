// Package engine is the public in-process Go SDK for embedding Deepzora.
//
// An Engine owns isolated configuration (paths), model providers, a durable
// session catalog, and one or more open Sessions. It never imports the CLI,
// desktop host, embedded Web assets, or optional feature modules: embedders
// opt into those at a higher layer.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/session"

	// Built-in model protocols are selected by Provider.Kind at runtime.
	_ "github.com/SivanCola/deepzora/internal/provider/anthropic"
	_ "github.com/SivanCola/deepzora/internal/provider/openai"
	_ "github.com/SivanCola/deepzora/internal/provider/responses"
)

// Errors returned by the SDK. Callers can test them with errors.Is.
var (
	ErrClosed         = errors.New("engine: closed")
	ErrSessionClosed  = errors.New("engine: session closed")
	ErrSessionOpen    = errors.New("engine: session already open")
	ErrSessionRunning = errors.New("engine: session task already running")
	ErrTaskCancelled  = errors.New("engine: task cancelled")
)

// Provider configures one model provider for an Engine. APIKey is the direct
// credential source; when empty, APIKeyEnv is resolved through Options.LookupEnv,
// then DataDir/.env, then the process environment without mutating process env.
type Provider struct {
	Name            string
	Kind            string // "openai" (default), "anthropic", "responses", ...
	BaseURL         string
	RequestURL      string
	Model           string
	APIKey          string
	APIKeyEnv       string
	Headers         map[string]string
	ContextWindow   int
	MaxOutputTokens int
	Thinking        string
	Effort          string
	AuthHeader      bool
	NoProxy         bool
}

// Options configures one Engine instance. Workspace and DataDir are required.
// DataDir isolates config, sessions, caches, memory, archives and credentials
// from ~/.deepzora and from other Engine instances.
type Options struct {
	// Workspace is the project root the engine reads and writes.
	Workspace string
	// DataDir is the engine-owned persistence root.
	DataDir string
	// Providers declares the models available to this engine. Optional when
	// ConfigPath supplies providers.
	Providers []Provider
	// ConfigPath loads one explicit TOML configuration file (providers,
	// default_model, agent/permission/tool/module settings) without reading
	// global environment paths or the process-wide credential store. When empty
	// and DataDir/config.toml exists it is loaded automatically. DataDir/.env is
	// also read without mutating the process environment as a credential source
	// after Provider.APIKey and Options.LookupEnv. Explicit Options fields
	// override or extend the file.
	ConfigPath string
	// Model selects a default model (provider, provider/model, or bare model).
	// Empty selects the first Provider's default model.
	Model string
	// SystemPrompt overrides the default system prompt.
	SystemPrompt string
	// PermissionMode is "read-only", "workspace-write" (default), or
	// "danger-full-access". Every mode still honors explicit deny/ask rules.
	PermissionMode string
	// PermissionAsk/Deny/Allow add tool permission rules for this instance.
	PermissionAsk   []string
	PermissionDeny  []string
	PermissionAllow []string
	// ToolCeiling caps every tool the engine may register or execute. Nil means
	// no application ceiling; an empty non-nil slice admits no tools at all.
	ToolCeiling []string
	// BuiltinTools replaces the built-in tool selection. Nil keeps the default
	// (configured/all); a non-nil empty slice disables every built-in tool.
	BuiltinTools []string
	// ApprovalTimeout bounds how long a tool approval blocks. Zero waits forever.
	ApprovalTimeout time.Duration
	// EnableSkillWatch opts into filesystem watchers, which may launch a helper
	// process. It is off by default so an embedded SDK never starts a second
	// copy of the host application.
	EnableSkillWatch bool
	// LookupEnv supplies environment reads during assembly (for example SHELL).
	LookupEnv func(string) string
	// Stderr receives diagnostics. Nil discards them.
	Stderr io.Writer
	// MaxSteps optionally bounds a turn's model rounds.
	MaxSteps int
	// DisabledModules names product modules disabled for this engine
	// (coding, browser, team, scheduler, bots). Unknown names are rejected so a
	// typo cannot silently leave a module enabled. Coding is preinstalled;
	// optional modules are not loaded by the SDK unless a host wires them.
	DisabledModules []string
	// DisableFullTrustPlugins prevents this engine from starting full-trust
	// plugin processes (installed v2 extension runtimes, command hooks, and
	// local stdio MCP servers) declared in its DataDir or configuration.
	// Skills, commands, prompts, themes, remote HTTP/SSE MCP servers, and
	// explicit host-supplied MCPServers remain available.
	DisableFullTrustPlugins bool
	// MCPServers declares MCP servers supplied by the embedding application.
	// Each Session connects them explicitly as host-session servers (the same
	// path used by desktop hosts and ACP session/new), so their tools are
	// reached through use_capability without changing the stable provider tool
	// surface and without installing a desktop application.
	MCPServers []MCPServer
	// ExtraTools declares in-process tools supplied by the embedding
	// application. Every Session registers them under the instance's
	// ToolCeiling and session preset; they are reached through the stable
	// use_capability proxy as tool:<Name> and remain subject to ordinary
	// permission gates. Names must not shadow built-in, host-control, team or
	// MCP tools.
	ExtraTools []Tool
}

// Tool describes one application-supplied in-process tool attached to an
// Engine. Execute runs inside the embedding process with raw JSON arguments
// and returns text output.
type Tool struct {
	Name        string
	Description string
	// Schema is a JSON Schema object describing the tool arguments. Empty
	// defaults to {"type":"object"}.
	Schema json.RawMessage
	// ReadOnly marks the tool as safe for read-only modes.
	ReadOnly bool
	// Execute runs the tool call. It must be non-nil.
	Execute func(ctx context.Context, args json.RawMessage) (string, error)
}

// MCPServer declares one application-supplied MCP server for an Engine.
// Type selects the transport: "http"/"streamable-http" or "sse" connect to
// URL with optional static Headers; "stdio" (the default when URL is empty)
// runs Command/Args/Env as a subprocess. An empty Type infers "http" when URL
// is set and "stdio" otherwise. Supplied servers are explicit host actions and
// therefore authorized for this engine's sessions.
type MCPServer struct {
	Name    string
	Type    string
	URL     string
	Command string
	Args    []string
	Env     map[string]string
	Headers map[string]string
	// Dir optionally sets the stdio subprocess working directory. Empty keeps
	// the plugin layer's default inherited directory.
	Dir string
}

type engineConfig struct {
	cfg      *config.Config
	modelRef string
	mode     string
}

// Engine is one isolated in-process Deepzora runtime.
type Engine struct {
	opts       Options
	paths      *config.InstancePaths
	instanceID string
	hostID     string
	service    *session.Service

	mu         sync.Mutex
	closed     bool
	sessions   map[string]*Session
	subs       map[uint64]*subscriber
	nextSubID  uint64
	nextTaskID atomic.Uint64
	sequence   atomic.Uint64

	closeOnce sync.Once
	closeErr  error
}

func randomID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b[:])
}

// New validates options, prepares isolated storage, and opens the engine.
func New(ctx context.Context, opts Options) (*Engine, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.Workspace) == "" {
		return nil, errors.New("engine: Workspace is required")
	}
	workspace, err := filepath.Abs(opts.Workspace)
	if err != nil {
		return nil, fmt.Errorf("engine: workspace: %w", err)
	}
	if info, err := os.Stat(workspace); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("engine: workspace %q is not a directory", opts.Workspace)
	}
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("engine: DataDir is required")
	}
	dataDir, err := filepath.Abs(opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("engine: data dir: %w", err)
	}
	servers, err := normalizeMCPServers(opts.MCPServers)
	if err != nil {
		return nil, err
	}
	opts.MCPServers = servers
	extraTools, err := normalizeExtraTools(opts.ExtraTools)
	if err != nil {
		return nil, err
	}
	opts.ExtraTools = extraTools
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("engine: create data dir: %w", err)
	}
	if strings.TrimSpace(opts.ConfigPath) == "" {
		candidate := filepath.Join(dataDir, "config.toml")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			opts.ConfigPath = candidate
		}
	}
	if strings.TrimSpace(opts.ConfigPath) != "" {
		configPath, err := filepath.Abs(opts.ConfigPath)
		if err != nil {
			return nil, fmt.Errorf("engine: config path: %w", err)
		}
		opts.ConfigPath = configPath
	}
	mode, err := normalizePermissionMode(opts.PermissionMode)
	if err != nil {
		return nil, err
	}
	opts.Workspace = workspace
	opts.DataDir = dataDir
	opts.PermissionMode = mode
	if opts.Stderr == nil {
		opts.Stderr = io.Discard
	}
	paths := config.NewInstancePaths(dataDir)
	if strings.TrimSpace(opts.ConfigPath) != "" {
		// An explicit SDK config file is this instance's user config: keep
		// controller reads, preference writes and managed-config protections
		// pointed at that exact file instead of DataDir/config.toml.
		paths.ConfigPath = opts.ConfigPath
	}
	if _, _, err := buildEngineConfig(opts); err != nil {
		return nil, err
	}
	root := session.RootForSessionDir(paths.SessionDir)
	if root == "" {
		return nil, errors.New("engine: session dir is unavailable")
	}
	const hostID = "local"
	service, err := session.NewService(hostID, session.NewFilesystemPersistence(root))
	if err != nil {
		return nil, fmt.Errorf("engine: session service: %w", err)
	}
	return &Engine{
		opts:       opts,
		paths:      paths,
		instanceID: randomID("eng_"),
		hostID:     hostID,
		service:    service,
		sessions:   map[string]*Session{},
		subs:       map[uint64]*subscriber{},
	}, nil
}

// ID returns the unique identity stamped on every event from this engine.
func (e *Engine) ID() string { return e.instanceID }

// Workspace returns the project root.
func (e *Engine) Workspace() string { return e.opts.Workspace }

// DataDir returns the isolated persistence root.
func (e *Engine) DataDir() string { return e.paths.Root }

// Subscribe streams events for every session of this engine.
func (e *Engine) Subscribe(buffer int) (<-chan Event, func()) {
	return e.subscribe(buffer, "")
}

// Close cancels and closes every open session, shuts down the session service,
// and ends event subscriptions. It is idempotent.
func (e *Engine) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	e.closeOnce.Do(func() {
		e.mu.Lock()
		e.closed = true
		sessions := make([]*Session, 0, len(e.sessions))
		for _, s := range e.sessions {
			sessions = append(sessions, s)
		}
		e.mu.Unlock()
		var errs []error
		for _, s := range sessions {
			if err := s.closeWithContext(ctx); err != nil {
				errs = append(errs, err)
			}
		}
		if err := e.service.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
		e.mu.Lock()
		subs := make([]*subscriber, 0, len(e.subs))
		for _, sub := range e.subs {
			subs = append(subs, sub)
		}
		e.subs = map[uint64]*subscriber{}
		e.mu.Unlock()
		for _, sub := range subs {
			sub.close()
		}
		e.closeErr = errors.Join(errs...)
	})
	return e.closeErr
}
