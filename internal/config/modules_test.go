package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModulesConfigIsUserScopedAndNarrowsOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[modules]\ncoding = false\nscheduler = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "deepzora.toml"), []byte("[modules]\ncoding = true\nbrowser = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadForRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Modules.Coding == nil || *cfg.Modules.Coding {
		t.Fatalf("user coding=false was not preserved: %v", *cfg.Modules.Coding)
	}
	if cfg.Modules.Scheduler == nil || !*cfg.Modules.Scheduler {
		t.Fatalf("user scheduler=true missing: %+v", cfg.Modules.Scheduler)
	}
	if cfg.Modules.Browser != nil {
		t.Fatalf("project config widened modules: %+v", cfg.Modules.Browser)
	}
}

func TestModulesConfigRendersExplicitSwitchesOnly(t *testing.T) {
	cfg := Default()
	if got := RenderTOML(cfg); strings.Contains(got, "[modules]") {
		t.Fatalf("default config rendered a [modules] section:\n%s", got)
	}
	coding, scheduler := false, true
	cfg.Modules.Coding, cfg.Modules.Scheduler = &coding, &scheduler
	rendered := RenderTOML(cfg)
	if !strings.Contains(rendered, "[modules]") || !strings.Contains(rendered, "coding = false") || !strings.Contains(rendered, "scheduler = true") {
		t.Fatalf("explicit modules missing from render:\n%s", rendered)
	}
	var decoded Config
	if _, err := decodeTOMLBytes([]byte(rendered), &decoded); err != nil {
		t.Fatalf("rendered config did not decode: %v", err)
	}
	if decoded.Modules.Coding == nil || *decoded.Modules.Coding || decoded.Modules.Scheduler == nil || !*decoded.Modules.Scheduler {
		t.Fatalf("modules did not round-trip: %+v", decoded.Modules)
	}
	if project := RenderTOMLProjectDelta(cfg); strings.Contains(project, "[modules]") {
		t.Fatalf("project delta rendered user-only modules:\n%s", project)
	}
}

func TestUsesDefaultSystemPrompt(t *testing.T) {
	cfg := Default()
	if !cfg.UsesDefaultSystemPrompt() {
		t.Fatal("default prompt not detected")
	}
	cfg.Agent.SystemPrompt = "custom persona"
	if cfg.UsesDefaultSystemPrompt() {
		t.Fatal("custom prompt detected as default")
	}
	cfg = Default()
	cfg.Agent.SystemPromptFile = "prompt.md"
	if cfg.UsesDefaultSystemPrompt() {
		t.Fatal("file prompt detected as default")
	}
}
