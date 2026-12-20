package service

import (
	"os"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

// enableDesktopModuleForTest records an official optional module as installed
// and enabled for fixtures that exercise its direct desktop host APIs.
func enableDesktopModuleForTest(t *testing.T, id modules.ID) {
	t.Helper()
	home := config.DeepzoraHomeDir()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := pluginpkg.InstalledPlugin{
		Name:    string(id),
		Source:  "plugincenter:" + modules.OfficialArtifactID(id),
		Root:    "plugins/" + string(id),
		Version: "0.1.0",
		Enabled: true,
	}
	// Upsert holds pluginpkg's state lock so a concurrent LoadInstalled
	// reconciliation cannot overwrite the recorded module with stale state.
	if err := pluginpkg.Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
}

// enableDesktopTeamModuleForTest records the official Team module as installed
// and enabled for fixtures that exercise Team host APIs.
func enableDesktopTeamModuleForTest(t *testing.T) {
	t.Helper()
	enableDesktopModuleForTest(t, modules.Team)
}

func enableDesktopBotsModuleForTest(t *testing.T) {
	t.Helper()
	enableDesktopModuleForTest(t, modules.Team)
	enableDesktopModuleForTest(t, modules.Bots)
}

func enableDesktopBrowserModuleForTest(t *testing.T) {
	t.Helper()
	enableDesktopModuleForTest(t, modules.Browser)
}

func enableDesktopSchedulerModuleForTest(t *testing.T) {
	t.Helper()
	enableDesktopModuleForTest(t, modules.Scheduler)
}
