package acpcommand

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/acp"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/tool"

	_ "github.com/SivanCola/deepzora/internal/tool/builtin"
)

const acpTestProviderKind = "acp-test-provider"

func init() {
	provider.RegisterReasoning(acpTestProviderKind, func(cfg provider.Config) provider.ReasoningCapability {
		return provider.DeclaredReasoning(cfg, provider.ReasoningOptions(""))
	})
	provider.Register(acpTestProviderKind, func(cfg provider.Config) (provider.Provider, error) {
		return &acpTestProvider{cfg: cfg}, nil
	})
}

func TestACPBuiltinToolsKeepSessionLevelBuiltins(t *testing.T) {
	dir := t.TempDir()
	tools := toolMap(acpBuiltinTools(&config.Config{}, dir, []string{dir}))
	for _, name := range []string{
		"todo_write",
		"job_output",
		"job_kill",
		"move_file",
		"notebook_edit",
	} {
		if tools[name] == nil {
			t.Fatalf("ACP workspace tools missing %q; got %v", name, toolNames(tools))
		}
	}
	if tools["complete_step"] != nil || tools["review_report"] != nil {
		t.Fatalf("ACP exposed retired proof tools; got %v", toolNames(tools))
	}
}

func TestACPInitializesWithoutAPIKey(t *testing.T) {
	isolateCLIConfigHome(t)
	t.Setenv("DEEPSEEK_API_KEY", "")
	oldStdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}` + "\n")
	_ = w.Close()
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = oldStdin
		_ = r.Close()
	})

	out := captureStdout(t, func() {
		if rc := Run(nil, "test-version"); rc != 0 {
			t.Fatalf("Run --acp initialize rc = %d, want 0", rc)
		}
	})
	if !strings.Contains(out, `"protocolVersion":1`) || !strings.Contains(out, `"name":"deepzora"`) {
		t.Fatalf("initialize output = %s", out)
	}
}

func TestACPRejectsInvalidSupervisorFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--planner=maybe"},
		{"--sandbox-network=maybe"},
		{"--sandbox-bash=maybe"},
	} {
		if rc := Run(args, "test-version"); rc != 2 {
			t.Fatalf("Run(%v) rc = %d, want 2", args, rc)
		}
	}
}

func TestACPSupervisorRuntimeStateUsesHardOverrides(t *testing.T) {
	isolateCLIConfigHome(t)
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "deepzora.toml"), []byte(`
[agent]
planner_model = "configured-planner"

[sandbox]
network = true
bash = "off"

allow_write = ["../outside"]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, project)
	off := false
	factory := &acpFactory{
		plannerOff: true, networkOverride: &off, bashOverride: "enforce", workspaceOnly: true,
	}
	state, err := factory.SessionRuntimeState(context.Background(), acp.SessionRuntimeStateParams{
		Cwd: project, Model: "configured-planner",
	})
	if err != nil {
		t.Fatalf("SessionRuntimeState: %v", err)
	}
	if state.PlannerMode != "off" || state.Sandbox.Mode != "enforce" || state.Sandbox.NetworkEnabled {
		t.Fatalf("runtime overrides = %+v", state)
	}
	if len(state.Sandbox.WriteRoots) != 1 || state.Sandbox.WriteRoots[0] != project || state.Sandbox.WorkspaceRoot != project {
		t.Fatalf("workspace confinement = %+v", state.Sandbox)
	}
}

func TestACPSupervisorRuntimeStateDegradesWhenSandboxIsUnavailable(t *testing.T) {
	isolateCLIConfigHome(t)
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "deepzora.toml"), []byte("[sandbox]\nbash = \"enforce\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, project)
	unavailable := func() bool { return false }
	params := acp.SessionRuntimeStateParams{Cwd: project}

	state, err := (&acpFactory{
		bashOverride: "enforce", sandboxAvailable: unavailable,
	}).SessionRuntimeState(context.Background(), params)
	if err != nil {
		t.Fatalf("default ACP startup must report unavailable sandbox instead of failing: %v", err)
	}
	if state.Sandbox.Mode != "enforce" || state.Sandbox.Available {
		t.Fatalf("degraded sandbox state = %+v", state.Sandbox)
	}

	_, err = (&acpFactory{
		bashOverride: "enforce", requireSandbox: true, sandboxAvailable: unavailable,
	}).SessionRuntimeState(context.Background(), params)
	if err == nil || !strings.Contains(err.Error(), "sandbox unavailable") {
		t.Fatalf("explicit enforce must fail closed, got %v", err)
	}
}

func TestEffectiveACPPlannerModeIsIndependentOfExecutionMode(t *testing.T) {
	cfg := config.Default()
	cfg.Agent.PlannerModel = "planner/planner-model"
	cfg.Providers = []config.ProviderEntry{
		{Name: "executor", Kind: "openai", Model: "executor-model"},
		{Name: "planner", Kind: "openai", Model: "planner-model"},
	}
	if got := effectiveACPPlannerMode(cfg, false, "executor/executor-model"); got != "on" {
		t.Fatalf("split-model planner mode = %q, want on", got)
	}
	if got := effectiveACPPlannerMode(cfg, true, "executor/executor-model"); got != "off" {
		t.Fatalf("disabled planner mode = %q, want off", got)
	}
	if got := effectiveACPPlannerMode(cfg, false, "planner/planner-model"); got != "off" {
		t.Fatalf("same-model planner mode = %q, want off", got)
	}
	cfg.Agent.PlannerModel = ""
	if got := effectiveACPPlannerMode(cfg, false, "executor/executor-model"); got != "off" {
		t.Fatalf("missing planner model = %q, want off", got)
	}
}

func TestACPFactoryLoadsSessionCwdProjectConfig(t *testing.T) {
	home := isolateCLIConfigHome(t)
	if _, err := config.SetCredential("DEEPZORA_TEST_KEY", "test-key"); err != nil {
		t.Fatalf("SetCredential: %v", err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "deepzora.toml"), []byte(`
default_model = "local"

[[providers]]
name = "local"
kind = "acp-test-provider"
base_url = "http://example.invalid"
models = ["fake-model"]
api_key_env = "DEEPZORA_TEST_KEY"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, project)
	cmdDir := filepath.Join(project, ".deepzora", "commands")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "acp-only.md"), []byte("ACP project command"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(home); err != nil {
		t.Fatal(err)
	}

	ctrl, err := (&acpFactory{}).NewSession(context.Background(), acp.SessionParams{Cwd: project, Sink: event.Discard})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer ctrl.Close()

	for _, cmd := range ctrl.Commands() {
		if cmd.Name == "acp-only" {
			return
		}
	}
	t.Fatalf("ACP session did not load project command from cwd; commands=%v", ctrl.Commands())
}

func TestACPFactoryRejectsExplicitEffortForUnsupportedModel(t *testing.T) {
	isolateCLIConfigHome(t)
	if _, err := config.SetCredential("DEEPZORA_TEST_KEY", "test-key"); err != nil {
		t.Fatalf("SetCredential: %v", err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "deepzora.toml"), []byte(`
default_model = "reasoner/reasoning-model"

[[providers]]
name = "reasoner"
kind = "acp-test-provider"
base_url = "http://example.invalid"
models = ["reasoning-model"]
api_key_env = "DEEPZORA_TEST_KEY"
supported_efforts = ["low", "high"]

[[providers]]
name = "plain"
kind = "acp-test-provider"
base_url = "http://example.invalid"
models = ["plain-model"]
api_key_env = "DEEPZORA_TEST_KEY"
effort = "high"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, project)

	high := "high"
	state, err := (&acpFactory{}).SessionConfigState(context.Background(), acp.SessionConfigStateParams{
		Cwd:            project,
		Model:          "reasoner/reasoning-model",
		EffortOverride: &high,
	})
	if err != nil {
		t.Fatalf("reasoning SessionConfigState: %v", err)
	}
	if state.EffortOverride == nil || *state.EffortOverride != "high" {
		t.Fatalf("reasoning effort override = %v, want high", state.EffortOverride)
	}

	state, err = (&acpFactory{}).SessionConfigState(context.Background(), acp.SessionConfigStateParams{
		Cwd:            project,
		Model:          "plain/plain-model",
		EffortOverride: &high,
	})
	if err == nil {
		t.Fatal("explicit unsupported selection was silently cleared")
	}
}

func TestACPSubagentProviderResolverHonorsProfile(t *testing.T) {
	cfg := config.Default()
	cfg.Providers = []config.ProviderEntry{
		{
			Name:             "parent",
			Kind:             acpTestProviderKind,
			Model:            "parent-model",
			ContextWindow:    111,
			SupportedEfforts: []string{"low", "high"},
		},
		{
			Name:             "sub",
			Kind:             acpTestProviderKind,
			Models:           []string{"sub-model"},
			Default:          "sub-model",
			ContextWindow:    222,
			SupportedEfforts: []string{"low", "high"},
		},
	}
	parent, ok := cfg.ResolveModel("parent")
	if !ok {
		t.Fatal("parent model did not resolve")
	}

	resolve := newACPSubagentProviderResolver(cfg, parent, netclient.ProxySpec{})
	prov, _, ctxWin, err := resolve("sub/sub-model", "high")
	if err != nil {
		t.Fatalf("resolve sub profile: %v", err)
	}
	got := prov.(*acpTestProvider).cfg
	if got.Model != "sub-model" || got.Extra["effort"] != "high" || ctxWin != 222 {
		t.Fatalf("resolved profile = model:%q effort:%v ctx:%d, want sub-model/high/222", got.Model, got.Extra["effort"], ctxWin)
	}

	prov, _, ctxWin, err = resolve("", "low")
	if err != nil {
		t.Fatalf("resolve effort-only profile: %v", err)
	}
	got = prov.(*acpTestProvider).cfg
	if got.Model != "parent-model" || got.Extra["effort"] != "low" || ctxWin != 111 {
		t.Fatalf("effort-only profile = model:%q effort:%v ctx:%d, want parent-model/low/111", got.Model, got.Extra["effort"], ctxWin)
	}
}

func TestACPSubagentProviderResolverRejectsInvalidEffort(t *testing.T) {
	cfg := config.Default()
	cfg.Providers = []config.ProviderEntry{{
		Name:             "parent",
		Kind:             acpTestProviderKind,
		Model:            "parent-model",
		SupportedEfforts: []string{"low", "high"},
	}}
	parent, ok := cfg.ResolveModel("parent")
	if !ok {
		t.Fatal("parent model did not resolve")
	}

	resolve := newACPSubagentProviderResolver(cfg, parent, netclient.ProxySpec{})
	if _, _, _, err := resolve("", "max"); err == nil {
		t.Fatal("invalid effort should fail before ACP task falls back to the parent profile")
	}
}

func toolMap(tools []tool.Tool) map[string]tool.Tool {
	out := make(map[string]tool.Tool, len(tools))
	for _, t := range tools {
		out[t.Name()] = t
	}
	return out
}

func toolNames(tools map[string]tool.Tool) []string {
	out := make([]string, 0, len(tools))
	for name := range tools {
		out = append(out, name)
	}
	return out
}

type acpTestProvider struct {
	cfg provider.Config
}

func (p *acpTestProvider) Name() string { return p.cfg.Name }

func (p *acpTestProvider) Stream(context.Context, provider.Request) (<-chan provider.Chunk, error) {
	ch := make(chan provider.Chunk, 1)
	ch <- provider.Chunk{Type: provider.ChunkDone}
	close(ch)
	return ch, nil
}

func TestACPSessionBootOptionsAppliesApplicationRestrictions(t *testing.T) {
	dir := t.TempDir()
	ceiling := []string{"read_file", "write_file"}
	builtins := []string{"read_file", "write_file"}
	factory := &acpFactory{}
	opts, err := factory.sessionBootOptions(acp.SessionParams{
		Cwd: dir,
		Application: &acp.SessionApplicationConfig{
			SchemaVersion:  1,
			Preset:         "docs-assistant",
			ToolCeiling:    &ceiling,
			BuiltinTools:   &builtins,
			Modules:        map[string]bool{"browser": false, "team": false},
			PermissionMode: "read-only",
		},
		UI: &acp.SessionUIConfig{Surfaces: []string{"text", "tool_cards"}},
	})
	if err != nil {
		t.Fatalf("sessionBootOptions: %v", err)
	}
	if opts.AgentPreset != "docs-assistant" {
		t.Fatalf("preset = %q", opts.AgentPreset)
	}
	if opts.ToolCeiling == nil || len(opts.ToolCeiling) != 2 {
		t.Fatalf("tool ceiling = %#v", opts.ToolCeiling)
	}
	if opts.BuiltinTools == nil || len(opts.BuiltinTools.Enabled) != 2 {
		t.Fatalf("builtin tools = %#v", opts.BuiltinTools)
	}
	if opts.BrowserTools != nil {
		t.Fatal("browser module restriction did not disable browser tools")
	}
	// Explicit empty lists must survive as non-nil selections.
	emptyCeiling := []string{}
	emptyBuiltins := []string{}
	opts, err = factory.sessionBootOptions(acp.SessionParams{
		Cwd: dir,
		Application: &acp.SessionApplicationConfig{
			SchemaVersion: 1,
			ToolCeiling:   &emptyCeiling,
			BuiltinTools:  &emptyBuiltins,
			Modules:       map[string]bool{"browser": true},
		},
	})
	if err != nil {
		t.Fatalf("sessionBootOptions empty: %v", err)
	}
	if opts.ToolCeiling == nil || len(opts.ToolCeiling) != 0 || opts.BuiltinTools == nil || len(opts.BuiltinTools.Enabled) != 0 {
		t.Fatalf("explicit empty restrictions lost: ceiling=%#v builtins=%#v", opts.ToolCeiling, opts.BuiltinTools)
	}
	if opts.BrowserTools == nil {
		t.Fatal("browser module allowed but provider missing")
	}
	// Resuming an existing session points the preset resolver at the durable
	// session identity.
	resume, err := factory.sessionBootOptions(acp.SessionParams{Cwd: dir, SessionID: "existing"})
	if err != nil {
		t.Fatalf("resume sessionBootOptions: %v", err)
	}
	if resume.AgentPresetSource == nil || resume.AgentPresetSource.SessionID != "existing" {
		t.Fatalf("resume preset source = %#v", resume.AgentPresetSource)
	}
	// Legacy callers without application config keep the existing browser and
	// unrestricted tool behavior.
	legacy, err := factory.sessionBootOptions(acp.SessionParams{Cwd: dir})
	if err != nil {
		t.Fatalf("legacy sessionBootOptions: %v", err)
	}
	if legacy.ToolCeiling != nil || legacy.BuiltinTools != nil || legacy.BrowserTools == nil {
		t.Fatalf("legacy options changed: %#v", legacy)
	}
}
