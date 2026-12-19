package boot

import (
	"io"
	"os"
	"strings"

	"github.com/SivanCola/deepzora/internal/skill"
	"github.com/SivanCola/deepzora/internal/skill/skillwatch"
)

// watchSkillsEnabled reports whether production controllers own physical
// watchers. Package fixtures opt out so they cannot exhaust descriptors, while
// store watcher tests opt in explicitly.
func watchSkillsEnabled() bool {
	return !strings.HasSuffix(strings.TrimSuffix(os.Args[0], ".exe"), ".test")
}

// watchSkillsEnabled lets one instance opt out of spawning the shared watcher
// helper while legacy callers keep the process-argument default.
func (opts Options) watchSkillsEnabled() bool {
	if opts.DisableSkillWatch {
		return false
	}
	return watchSkillsEnabled()
}

func newSkillWatchService(enabled bool, stderr io.Writer, processEnv ...func() []string) *skillwatch.Service {
	if !enabled {
		return nil
	}
	opts := skillwatch.Options{Stderr: stderr}
	if len(processEnv) > 0 && processEnv[0] != nil {
		opts.ProcessEnv = processEnv[0]
	}
	return skillwatch.NewService(opts)
}

// buildSkillWatchService picks the one watch service a build's enabled and
// all-skill stores share: the caller's host-lifetime service when supplied
// (hostOwned), otherwise one this build owns and closes.
func buildSkillWatchService(shared *skillwatch.Service, enabled bool, stderr io.Writer, processEnv ...func() []string) (svc *skillwatch.Service, hostOwned bool) {
	if shared != nil {
		return shared, true
	}
	return newSkillWatchService(enabled, stderr, processEnv...), false
}

// NewHostSkillWatchService returns a caller-owned watcher that every controller
// on one host can share, or nil when watching is disabled. Pass it as
// Options.SharedSkillWatchService and close it once the host's controllers are
// gone: Build then subscribes each controller to it instead of creating one
// service — and one helper process — per build.
func NewHostSkillWatchService(stderr io.Writer) *skillwatch.Service {
	return newSkillWatchService(watchSkillsEnabled(), stderr)
}

// closeSkillsWithWatcher closes this build's skill stores, and the watch service
// only when this build owns it. A caller-supplied service outlives the build:
// the caller closes it, and closing it here would tear down the helper process
// other controllers on the same host are still watching through.
func closeSkillsWithWatcher(primary, all *skill.Store, watchService **skillwatch.Service, hostOwned bool) {
	closeSkillStores(primary, all)
	if *watchService != nil && !hostOwned {
		_ = (*watchService).Close()
	}
	*watchService = nil
}
