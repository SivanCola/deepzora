package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/fileutil"
	"github.com/SivanCola/deepzora/internal/plugincenter"
)

// ErrTargetNotEmpty refuses to adopt an existing non-empty target home when no
// prior migration manifest proves ownership of that directory.
var ErrTargetNotEmpty = errors.New("migration: target home already contains data without a migration manifest")

// UpgradeOutcome describes what one idempotent upgrade invocation decided.
type UpgradeOutcome string

const (
	UpgradeSkipped    UpgradeOutcome = "skipped"
	UpgradeMigrated   UpgradeOutcome = "migrated"
	UpgradeResumed    UpgradeOutcome = "resumed"
	UpgradeCompleted  UpgradeOutcome = "completed"
	UpgradeRolledBack UpgradeOutcome = "rolled_back"
)

// UpgradeOptions configures a copy-only legacy upgrade for a desktop start.
type UpgradeOptions struct {
	SourceRoot string
	TargetRoot string
	WorkDir    string
	Repository plugincenter.Repository
	PublicKeys []minisign.PublicKey
	Host       plugincenter.HostEnvironment
	Fault      func(step string) error
	Now        func() time.Time
}

// UpgradeModule is the receipt projection of one installed official module.
type UpgradeModule struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Enabled bool   `json:"enabled"`
}

// UpgradeReceipt records the last successful orchestration result for a home.
type UpgradeReceipt struct {
	SchemaVersion int             `json:"schemaVersion"`
	Outcome       UpgradeOutcome  `json:"outcome"`
	Stage         Stage           `json:"stage"`
	SourceRoot    string          `json:"sourceRoot"`
	TargetRoot    string          `json:"targetRoot"`
	RecordedAt    string          `json:"recordedAt"`
	Modules       []UpgradeModule `json:"modules,omitempty"`
}

// UpgradeResult returns both the manifest and the installed module lock entries.
type UpgradeResult struct {
	Outcome  UpgradeOutcome           `json:"outcome"`
	Manifest *Manifest                `json:"manifest,omitempty"`
	Modules  []plugincenter.LockEntry `json:"modules,omitempty"`
	Receipt  *UpgradeReceipt          `json:"receipt,omitempty"`
}

// LegacyDataPresent reports whether root contains any non-lock regular file.
// Empty directories and a lone migration writer lock do not trigger an upgrade.
func LegacyDataPresent(root string) bool {
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return false
	}
	found := false
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if path == filepath.Join(root, ".migration-legacy-writer.lock") || filepath.Ext(entry.Name()) == ".lock" {
			return nil
		}
		found = true
		return filepath.SkipAll
	})
	return found
}

// Upgrade performs one idempotent upgrade decision and execution. It skips
// when no manifest exists and the source has no legacy data, resumes an
// interrupted migration, refuses unowned non-empty targets, and installs all
// official modules implied by usage after the migration completes.
func Upgrade(ctx context.Context, opts UpgradeOptions) (*UpgradeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	source, err := filepath.Abs(opts.SourceRoot)
	if err != nil {
		return nil, err
	}
	target, err := filepath.Abs(opts.TargetRoot)
	if err != nil {
		return nil, err
	}
	work := opts.WorkDir
	if work == "" {
		work = filepath.Join(filepath.Dir(target), ".deepzora-migration")
	}
	if work, err = filepath.Abs(work); err != nil {
		return nil, err
	}
	manifestPath := filepath.Join(work, "manifest.json")
	priorManifest := false
	if info, statErr := os.Stat(manifestPath); statErr == nil && info.Mode().IsRegular() {
		priorManifest = true
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return nil, statErr
	}
	if !priorManifest {
		if !LegacyDataPresent(source) {
			return &UpgradeResult{Outcome: UpgradeSkipped}, nil
		}
		entries, readErr := os.ReadDir(target)
		if readErr == nil && len(entries) > 0 {
			return nil, ErrTargetNotEmpty
		}
		if readErr != nil && !os.IsNotExist(readErr) {
			return nil, readErr
		}
	}

	migrator, err := New(Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work, Fault: opts.Fault, Now: opts.Now,
	})
	if err != nil {
		return nil, err
	}
	outcome := UpgradeMigrated
	if priorManifest {
		prior, loadErr := migrator.loadManifest()
		if loadErr != nil {
			return nil, loadErr
		}
		outcome = UpgradeResumed
		if prior.Stage == StageCompleted {
			outcome = UpgradeCompleted
		} else if prior.Stage == StageRolledBack {
			outcome = UpgradeRolledBack
		}
		if outcome == UpgradeRolledBack {
			now := time.Now
			if opts.Now != nil {
				now = opts.Now
			}
			receipt := &UpgradeReceipt{
				SchemaVersion: 1, Outcome: outcome, Stage: prior.Stage,
				SourceRoot: source, TargetRoot: target,
				RecordedAt: now().UTC().Format(time.RFC3339),
			}
			if err := writeUpgradeReceipt(work, receipt); err != nil {
				return nil, err
			}
			return &UpgradeResult{Outcome: outcome, Manifest: prior, Receipt: receipt}, nil
		}
	}
	manifest, err := migrator.Run(ctx)
	if err != nil {
		return nil, err
	}
	if manifest.Stage != StageCompleted {
		return nil, fmt.Errorf("migration: upgrade finished at stage %q", manifest.Stage)
	}

	var modules []plugincenter.LockEntry
	if opts.Repository != nil {
		modules, err = InstallUsedOfficialModules(ctx, OfficialModuleInstallOptions{
			Home: target, Repository: opts.Repository, PublicKeys: opts.PublicKeys,
			Host: opts.Host, Usage: manifest.Usage,
		})
		if err != nil {
			return nil, err
		}
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	receipt := &UpgradeReceipt{
		SchemaVersion: 1, Outcome: outcome, Stage: manifest.Stage,
		SourceRoot: source, TargetRoot: target,
		RecordedAt: now().UTC().Format(time.RFC3339),
	}
	for _, entry := range modules {
		receipt.Modules = append(receipt.Modules, UpgradeModule{
			ID: entry.Descriptor.ID, Version: entry.Descriptor.Version, Enabled: entry.Enabled,
		})
	}
	if err := writeUpgradeReceipt(work, receipt); err != nil {
		return nil, err
	}
	return &UpgradeResult{Outcome: outcome, Manifest: manifest, Modules: modules, Receipt: receipt}, nil
}

func writeUpgradeReceipt(work string, receipt *UpgradeReceipt) error {
	if err := os.MkdirAll(work, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.AtomicWriteFileStrict(filepath.Join(work, "upgrade-receipt.json"), append(raw, '\n'), 0o600)
}
