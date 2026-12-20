package service

import (
	"os"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

// enableDesktopTeamModuleForTest records the official Team module as installed
// and enabled for fixtures that exercise Team host APIs.
func enableDesktopTeamModuleForTest(t *testing.T) {
	t.Helper()
	home := config.DeepzoraHomeDir()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	state, err := pluginpkg.LoadState(home)
	if err != nil {
		t.Fatal(err)
	}
	entry := pluginpkg.InstalledPlugin{
		Name:    "team",
		Source:  "plugincenter:official/team",
		Root:    "plugins/team",
		Version: "0.1.0",
		Enabled: true,
	}
	replaced := false
	for i := range state.Plugins {
		if state.Plugins[i].Name == entry.Name {
			state.Plugins[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		state.Plugins = append(state.Plugins, entry)
	}
	if err := pluginpkg.SaveState(home, state); err != nil {
		t.Fatal(err)
	}
}
