package service

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/migration"
)

// runLegacyUpgradeBeforeShell migrates legacy user data and installs the
// official modules implied by the migrated usage report before the Electron
// shell or the --host-rpc service starts. It returns nil when no legacy home
// applies. Diagnostics go to stderr only: --host-rpc owns stdout for protocol
// frames.
func runLegacyUpgradeBeforeShell() error {
	target := config.DeepzoraHomeDir()
	if strings.TrimSpace(target) == "" {
		return nil
	}
	result, err := migration.StartupUpgrade(context.Background(), migration.StartupOptions{
		TargetRoot:         target,
		AllowDefaultLegacy: config.IsolatedHomeDir() == "",
		EngineVersion:      version,
	})
	if err != nil {
		return err
	}
	if result.Skipped {
		return nil
	}
	switch result.Outcome {
	case migration.UpgradeMigrated, migration.UpgradeResumed:
		fmt.Fprintf(os.Stderr, "deepzora-desktop: legacy data upgrade %s\n", result.Outcome)
	}
	if len(result.PendingModules) > 0 {
		fmt.Fprintf(os.Stderr, "deepzora-desktop: legacy upgrade did not install used modules %s; set %s to a signed official module repository\n",
			strings.Join(result.PendingModules, ", "), migration.StartupOfficialRepoEnv)
	}
	return nil
}
