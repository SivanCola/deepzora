package acpcommand

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/acp"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func installACPModule(t *testing.T, home, name string) {
	t.Helper()
	st, err := pluginpkg.LoadState(home)
	if err != nil {
		t.Fatal(err)
	}
	st.Plugins = append(st.Plugins, pluginpkg.InstalledPlugin{
		Name: name, Source: "plugincenter:official/" + name, Root: "plugins/" + name, Enabled: true,
	})
	if err := pluginpkg.SaveState(home, st); err != nil {
		t.Fatal(err)
	}
}

func TestACPModuleResolverAppliesInstalledStateAndSessionRestrictions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	installACPModule(t, home, "team")
	installACPModule(t, home, "scheduler")
	factory := &acpFactory{}
	opts, err := factory.sessionBootOptions(acp.SessionParams{
		Cwd: t.TempDir(),
		Application: &acp.SessionApplicationConfig{
			SchemaVersion: 1,
			Modules:       map[string]bool{"coding": false, "team": false, "scheduler": true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if opts.ModuleResolver == nil {
		t.Fatal("ACP boot options missing module resolver")
	}
	selection := opts.ModuleResolver(config.Default())
	if selection == nil {
		t.Fatal("module resolver returned nil")
	}
	if selection.CodingEnabled() {
		t.Fatal("session restriction did not disable coding")
	}
	if selection.TeamEnabled() {
		t.Fatal("session restriction did not disable installed team module")
	}
	if !selection.SchedulerEnabled() {
		t.Fatal("installed scheduler module was not enabled")
	}
	if selection.BrowserEnabled() || selection.BotsEnabled() {
		t.Fatalf("uninstalled modules enabled: %+v", selection.States())
	}
	// Legacy editors without application config still receive installed
	// modules; restrictions only narrow.
	legacy, err := factory.sessionBootOptions(acp.SessionParams{Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	legacySelection := legacy.ModuleResolver(config.Default())
	if !legacySelection.CodingEnabled() || !legacySelection.TeamEnabled() || !legacySelection.SchedulerEnabled() {
		t.Fatalf("legacy module selection = %+v", legacySelection.States())
	}
	if selection.State(modules.Coding).Source == "missing" {
		t.Fatal("coding lost its preinstalled source")
	}
}
