package migration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRunResumesAfterFaultAtEveryStateStep(t *testing.T) {
	steps := []string{
		"prepared",
		"old_stopped",
		"verified",
		"before-takeover",
		"after-rename",
		"before-state",
		"completed",
	}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			source := seedLegacySource(t)
			target, work := migrationDirs(t, source)
			fired := false
			m, err := New(Options{
				SourceRoot: source, TargetRoot: target, WorkDir: work,
				Now: func() time.Time { return time.Unix(1700000000, 0).UTC() },
				Fault: func(got string) error {
					if !fired && got == step {
						fired = true
						return errors.New("injected fault at " + step)
					}
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "injected fault at "+step) {
				t.Fatalf("first Run error = %v, want injected fault at %s", err, step)
			}
			if !fired {
				t.Fatalf("fault step %q was never reached", step)
			}
			manifest, err := m.Run(context.Background())
			if err != nil {
				t.Fatalf("retry Run after %s fault: %v", step, err)
			}
			if manifest.Stage != StageCompleted {
				t.Fatalf("retry stage = %q, want %q", manifest.Stage, StageCompleted)
			}
			for _, rel := range []string{"config.toml", ".env", "team/roster.json"} {
				want, _ := os.ReadFile(filepath.Join(source, filepath.FromSlash(rel)))
				got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel)))
				if err != nil || string(got) != string(want) {
					t.Fatalf("migrated %s = %q err=%v", rel, got, err)
				}
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(filepath.Join(target, ".env"))
				if err != nil || info.Mode().Perm() != 0o600 {
					t.Fatalf(".env mode = %v err=%v", info.Mode().Perm(), err)
				}
			}
			if _, err := os.Stat(m.stagingDir()); !os.IsNotExist(err) {
				t.Fatalf("staging directory survived completed retry: %v", err)
			}
			again, err := m.Run(context.Background())
			if err != nil || again.Stage != StageCompleted {
				t.Fatalf("idempotent rerun = %+v, %v", again, err)
			}
		})
	}
}

func TestRollbackRetriesAfterFaultAtEveryRollbackStep(t *testing.T) {
	steps := []string{"before-rollback-copy", "after-rollback-copy"}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			source := seedLegacySource(t)
			target, work := migrationDirs(t, source)
			armed := false
			fired := false
			m, err := New(Options{
				SourceRoot: source, TargetRoot: target, WorkDir: work,
				Now: func() time.Time { return time.Unix(1700000000, 0).UTC() },
				Fault: func(got string) error {
					if armed && !fired && got == step {
						fired = true
						return errors.New("injected fault at " + step)
					}
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(target, "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			armed = true
			if _, err := m.Rollback(context.Background()); err == nil || !strings.Contains(err.Error(), "injected fault at "+step) {
				t.Fatalf("first Rollback error = %v, want injected fault at %s", err, step)
			}
			if !fired {
				t.Fatalf("rollback fault step %q was never reached", step)
			}
			stored, err := m.loadManifest()
			if err != nil {
				t.Fatal(err)
			}
			if stored.Stage != StageCompleted || stored.Rollback != nil {
				t.Fatalf("manifest after failed rollback = stage %q rollback %+v", stored.Stage, stored.Rollback)
			}
			manifest, err := m.Rollback(context.Background())
			if err != nil {
				t.Fatalf("retry Rollback after %s fault: %v", step, err)
			}
			if manifest.Stage != StageRolledBack || manifest.Rollback == nil {
				t.Fatalf("retry rollback = %+v", manifest)
			}
			after, err := os.ReadFile(filepath.Join(target, "config.toml"))
			if err != nil || string(after) != string(before) {
				t.Fatalf("target changed during rollback retry: %q err=%v", after, err)
			}
			for _, rel := range []string{
				filepath.Join(manifest.Rollback.NewVersionBackup, "config.toml"),
				filepath.Join(manifest.Rollback.LegacyCompatibleCopy, "config.toml"),
			} {
				if _, err := os.Stat(rel); err != nil {
					t.Fatalf("rollback artifact %s missing: %v", rel, err)
				}
			}
			again, err := m.Rollback(context.Background())
			if err != nil || again.Stage != StageRolledBack {
				t.Fatalf("idempotent rollback rerun = %+v, %v", again, err)
			}
		})
	}
}
