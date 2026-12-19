package migration

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/plugincenter"
)

// OfficialModuleIDsForUsage maps legacy usage markers to the official module
// artifacts that must be installed and enabled after migration. Existing
// third-party plugins are never replaced; plugincenter resolves and installs
// declared dependencies (for example bots requires team).
func OfficialModuleIDsForUsage(usage Usage) []string {
	var ids []string
	if usage.BrowserProfile {
		ids = append(ids, "official/browser")
	}
	if usage.TeamRoster {
		ids = append(ids, "official/team")
	}
	if usage.HeartbeatTasks {
		ids = append(ids, "official/scheduler")
	}
	if usage.BotChannels {
		ids = append(ids, "official/bots")
	}
	return ids
}

// OfficialModuleInstallOptions configures post-migration automatic module
// installation for one target home.
type OfficialModuleInstallOptions struct {
	Home       string
	Repository plugincenter.Repository
	PublicKeys []minisign.PublicKey
	Host       plugincenter.HostEnvironment
	Usage      Usage
}

// InstallUsedOfficialModules installs every official module implied by the
// migration usage report. Already installed artifacts are left untouched so a
// manually disabled module is not re-enabled by a repeated upgrade. Installed
// dependencies are reported together with their root artifacts.
func InstallUsedOfficialModules(ctx context.Context, opts OfficialModuleInstallOptions) ([]plugincenter.LockEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	home := strings.TrimSpace(opts.Home)
	if home == "" {
		return nil, fmt.Errorf("migration: official module install requires target home")
	}
	if opts.Repository == nil {
		return nil, fmt.Errorf("migration: official module install requires repository")
	}
	host := opts.Host
	if strings.TrimSpace(host.Platform) == "" {
		host.Platform = runtime.GOOS
	}
	if strings.TrimSpace(host.Arch) == "" {
		host.Arch = runtime.GOARCH
	}
	if strings.TrimSpace(host.HostProtocol) == "" {
		host.HostProtocol = plugincenter.DefaultHostProtocol
	}
	center, err := plugincenter.New(plugincenter.Options{
		Home: home,
		Keys: append([]minisign.PublicKey(nil), opts.PublicKeys...),
		Host: host,
	})
	if err != nil {
		return nil, err
	}
	existing, err := center.Installed()
	if err != nil {
		return nil, err
	}
	installed := make(map[string]bool, len(existing))
	for _, entry := range existing {
		installed[entry.Descriptor.ID] = true
	}
	for _, id := range OfficialModuleIDsForUsage(opts.Usage) {
		if installed[id] {
			continue
		}
		plan, err := center.Plan(ctx, opts.Repository, plugincenter.InstallRequest{ID: id})
		if err != nil {
			return nil, fmt.Errorf("migration: plan official module %s: %w", id, err)
		}
		if _, err := center.Apply(ctx, opts.Repository, plugincenter.InstallRequest{ID: id, PlanID: plan.PlanID}); err != nil {
			return nil, fmt.Errorf("migration: install official module %s: %w", id, err)
		}
		for _, action := range plan.Actions {
			if action.Operation != "keep" {
				installed[action.ID] = true
			}
		}
	}
	return center.Installed()
}
