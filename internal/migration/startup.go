package migration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/plugincenter"
)

const (
	// StartupLegacyHomeEnv names the legacy data root that a desktop start
	// migrates before the shell or host service touches target state.
	StartupLegacyHomeEnv = "DEEPZORA_LEGACY_HOME"
	// StartupOfficialRepoEnv names the signed official module repository used
	// to install modules implied by the migrated usage report.
	StartupOfficialRepoEnv = "DEEPZORA_OFFICIAL_MODULE_REPO"
	// StartupEngineVersionEnv overrides the engine version for official module
	// compatibility checks when the build version is not a release version.
	StartupEngineVersionEnv = "DEEPZORA_OFFICIAL_ENGINE_VERSION"
)

// StartupOptions configures the pre-shell automatic legacy upgrade decision.
type StartupOptions struct {
	// TargetRoot is the resolved new-layout data home of the desktop app.
	TargetRoot string
	// WorkDir overrides the default sibling migration work directory.
	WorkDir string
	// LookupEnv reads configuration values; nil uses os.Getenv.
	LookupEnv func(string) string
	// AllowDefaultLegacy enables detecting the platform legacy default home
	// when it differs from TargetRoot. Callers running an isolated target home
	// must leave this false so they never import the shared user profile.
	AllowDefaultLegacy bool
	// EngineVersion is used for official module compatibility checks.
	EngineVersion string
	// Host overrides the module host environment; empty derives it from the
	// runtime and engine version.
	Host  plugincenter.HostEnvironment
	Now   func() time.Time
	Fault func(step string) error
}

// StartupResult describes one pre-shell startup decision. Skipped is true when
// no upgrade was attempted; Outcome is empty in that case.
type StartupResult struct {
	Outcome        UpgradeOutcome           `json:"outcome,omitempty"`
	Skipped        bool                     `json:"skipped,omitempty"`
	Reason         string                   `json:"reason,omitempty"`
	LegacyRoot     string                   `json:"legacyRoot,omitempty"`
	TargetRoot     string                   `json:"targetRoot,omitempty"`
	Manifest       *Manifest                `json:"manifest,omitempty"`
	Modules        []plugincenter.LockEntry `json:"modules,omitempty"`
	Receipt        *UpgradeReceipt          `json:"receipt,omitempty"`
	PendingModules []string                 `json:"pendingModules,omitempty"`
}

// StartupUpgrade runs the idempotent legacy upgrade decision for a desktop
// start before the shell or host service reads target data. It resolves the
// legacy root from DEEPZORA_LEGACY_HOME, or from the platform default legacy
// home when AllowDefaultLegacy is set and that directory differs from the
// target. A missing or empty legacy home skips without touching the target or
// work directories. Failures return errors so callers keep the old data and
// retry instead of starting on partial state.
func StartupUpgrade(ctx context.Context, opts StartupOptions) (*StartupResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lookup := opts.LookupEnv
	if lookup == nil {
		lookup = os.Getenv
	}
	target := strings.TrimSpace(opts.TargetRoot)
	if target == "" {
		return nil, errors.New("migration: startup upgrade requires a target root")
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	targetAbs = filepath.Clean(targetAbs)
	legacy, err := startupLegacyRoot(opts, lookup, targetAbs)
	if err != nil {
		return nil, err
	}
	if legacy == "" {
		return &StartupResult{Skipped: true, Reason: "no legacy home configured", TargetRoot: targetAbs}, nil
	}
	if legacy == targetAbs {
		return &StartupResult{Skipped: true, Reason: "legacy and target homes are the same directory", LegacyRoot: legacy, TargetRoot: targetAbs}, nil
	}
	if !LegacyDataPresent(legacy) {
		return &StartupResult{Skipped: true, Reason: "legacy home has no data", LegacyRoot: legacy, TargetRoot: targetAbs}, nil
	}
	repo, keys, host, err := startupOfficialRepository(opts, lookup)
	if err != nil {
		return nil, err
	}
	work := strings.TrimSpace(opts.WorkDir)
	if work == "" {
		work = filepath.Join(filepath.Dir(targetAbs), ".deepzora-migration")
	}
	upgraded, err := Upgrade(ctx, UpgradeOptions{
		SourceRoot: legacy, TargetRoot: targetAbs, WorkDir: work,
		Repository: repo, PublicKeys: keys, Host: host,
		Fault: opts.Fault, Now: opts.Now,
	})
	if err != nil {
		return nil, err
	}
	result := &StartupResult{
		Outcome:    upgraded.Outcome,
		LegacyRoot: legacy,
		TargetRoot: targetAbs,
		Manifest:   upgraded.Manifest,
		Modules:    upgraded.Modules,
		Receipt:    upgraded.Receipt,
	}
	if repo == nil && upgraded.Manifest != nil {
		result.PendingModules = OfficialModuleIDsForUsage(upgraded.Manifest.Usage)
	}
	return result, nil
}

func startupLegacyRoot(opts StartupOptions, lookup func(string) string, target string) (string, error) {
	if explicit := strings.TrimSpace(lookup(StartupLegacyHomeEnv)); explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		return filepath.Clean(abs), nil
	}
	if !opts.AllowDefaultLegacy {
		return "", nil
	}
	legacy := defaultLegacyHome(lookup)
	if legacy == "" {
		return "", nil
	}
	abs, err := filepath.Abs(legacy)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// defaultLegacyHome mirrors the legacy platform data root: %APPDATA%/deepzora
// on Windows and ~/.deepzora elsewhere.
func defaultLegacyHome(lookup func(string) string) string {
	if runtime.GOOS == "windows" {
		if dir := strings.TrimSpace(lookup("APPDATA")); dir != "" {
			return filepath.Join(dir, "deepzora")
		}
	}
	home := strings.TrimSpace(lookup("HOME"))
	if home == "" && runtime.GOOS == "windows" {
		home = strings.TrimSpace(lookup("USERPROFILE"))
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".deepzora")
}

func startupOfficialRepository(opts StartupOptions, lookup func(string) string) (plugincenter.Repository, []minisign.PublicKey, plugincenter.HostEnvironment, error) {
	repoSource := strings.TrimSpace(lookup(StartupOfficialRepoEnv))
	if repoSource == "" {
		return nil, nil, plugincenter.HostEnvironment{}, nil
	}
	keys, err := plugincenter.TrustedPublicKeys()
	if err != nil {
		return nil, nil, plugincenter.HostEnvironment{}, err
	}
	repo, err := plugincenter.OpenRepository(repoSource)
	if err != nil {
		return nil, nil, plugincenter.HostEnvironment{}, err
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
	if strings.TrimSpace(host.EngineVersion) == "" {
		version := strings.TrimSpace(lookup(StartupEngineVersionEnv))
		if version == "" {
			version = strings.TrimSpace(opts.EngineVersion)
		}
		host.EngineVersion = strings.TrimPrefix(version, "v")
	}
	return repo, keys, host, nil
}
