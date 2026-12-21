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

	"github.com/SivanCola/deepzora/internal/filelock"
)

func seedLegacySource(t *testing.T) string {
	t.Helper()
	source := t.TempDir()
	files := map[string]string{
		"config.toml":                         "default_model = \"x\"\n",
		".env":                                "DEEPSEEK_API_KEY=secret-token\n",
		"sessions/s1/transcript.jsonl":        "{\"role\":\"user\",\"text\":\"hi\"}\n",
		"sessions/s1/inbox-pending.json":      "{\"pending\":true}\n",
		"memory/facts.json":                   "{\"facts\":[\"a\"]}\n",
		"plugins/legacy/deepzora-plugin.json": "{\"name\":\"legacy\"}",
		"plugin-packages.json":                "{\"plugins\":[]}",
		"bot-channels/connections.json":       "[{\"id\":\"bot-1\",\"name\":\"Bot\",\"provider\":\"telegram\"}]\n",
		"team/roster.json":                    "{\"agents\":[{\"id\":\"a-1\"}],\"groups\":[]}\n",
		"heartbeat-tasks.json":                "{\"tasks\":[{\"id\":\"task-1\",\"enabled\":true}]}\n",
		"browser/profile/Default/Cookies":     "binary-cookie-data",
	}
	for rel, body := range files {
		path := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o600)
		if rel == "config.toml" || rel == "sessions/s1/transcript.jsonl" {
			mode = 0o644
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	return source
}

func migrationDirs(t *testing.T, source string) (target, work string) {
	t.Helper()
	parent := t.TempDir()
	return filepath.Join(parent, "new-home"), filepath.Join(parent, "migration-work")
}

func TestPlanAndRunCopyWithUsageAndSecretPreservation(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work, Now: func() time.Time { return time.Unix(1700000000, 0).UTC() }})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := m.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) == 0 || plan.TransactionID == "" {
		t.Fatalf("plan = %+v", plan)
	}
	if !plan.Usage.HeartbeatTasks || !plan.Usage.Plugins || !plan.Usage.PendingApprovals {
		t.Fatalf("usage = %+v", plan.Usage)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatal("Plan wrote to work directory")
	}
	manifest, err := m.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("stage = %q", manifest.Stage)
	}
	for _, rel := range []string{"config.toml", ".env", "sessions/s1/transcript.jsonl", "team/roster.json", "heartbeat-tasks.json", "browser/profile/Default/Cookies"} {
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
	// Re-running is idempotent and does not duplicate writes.
	if again, err := m.Run(context.Background()); err != nil || again.Stage != StageCompleted {
		t.Fatalf("rerun = %+v, %v", again, err)
	}
}

func TestStopOldRefusesWhileLegacyWriterLockHeld(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	release, err := filelock.Acquire(context.Background(), m.opts.OldWriterLock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopOld(context.Background()); !errors.Is(err, ErrOldWriterActive) {
		t.Fatalf("StopOld with held writer lock = %v", err)
	}
	release()
	if manifest, err := m.StopOld(context.Background()); err != nil || manifest.Stage != StageOldStopped {
		t.Fatalf("StopOld after release = %+v %v", manifest, err)
	}
}

func TestStopOldRefusesHeldLegacyRuntimeLock(t *testing.T) {
	source := seedLegacySource(t)
	lockPath := filepath.Join(source, "desktop-sessions-v5", "by-id", "session-1", "writer.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockPath, []byte("legacy-lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	release, err := filelock.Acquire(context.Background(), lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopOld(context.Background()); !errors.Is(err, ErrOldWriterActive) {
		t.Fatalf("StopOld with held session writer lock = %v", err)
	}
	release()
	if manifest, err := m.StopOld(context.Background()); err != nil || manifest.Stage != StageOldStopped {
		t.Fatalf("StopOld after runtime lock release = %+v %v", manifest, err)
	}
}

func TestTakeoverRefusesHeldLegacyRuntimeLock(t *testing.T) {
	source := seedLegacySource(t)
	lockPath := filepath.Join(source, "desktop", "workspace-state-v1.json.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockPath, []byte("legacy-lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.VerifyCopy(context.Background()); err != nil {
		t.Fatal(err)
	}
	release, err := filelock.Acquire(context.Background(), lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Takeover(context.Background()); !errors.Is(err, ErrOldWriterActive) {
		t.Fatalf("Takeover with held legacy workspace lock = %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("blocked takeover created target: %v", err)
	}
	release()
	if manifest, err := m.Takeover(context.Background()); err != nil || manifest.Stage != StageNewActive {
		t.Fatalf("Takeover after runtime lock release = %+v %v", manifest, err)
	}
}

func TestUnreadableCredentialFailsClosedWithoutPlaintextFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 000 does not make files unreadable on Windows")
	}
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	secret := filepath.Join(source, ".env")
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(secret, 0o600) })
	if os.Geteuid() == 0 {
		t.Skip("root can read mode 000 files")
	}
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); !errors.Is(err, ErrCredentialUnreadable) {
		t.Fatalf("Prepare with unreadable .env = %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("failed migration created target")
	}
	if _, err := os.Stat(filepath.Join(work, "manifest.json")); !os.IsNotExist(err) {
		t.Fatal("failed migration persisted manifest")
	}
}

func TestInterruptionAfterRenameResumesWithoutOverwrite(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	crashed := false
	m, err := New(Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Fault: func(step string) error {
			if step == "after-rename" && !crashed {
				crashed = true
				return errors.New("simulated power loss")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(context.Background()); err == nil {
		t.Fatal("run did not report injected crash")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("target was not moved before crash")
	}
	manifest, err := m.Resume(context.Background())
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("resume stage = %q", manifest.Stage)
	}
	if body, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(body) != "default_model = \"x\"\n" {
		t.Fatalf("resumed target config = %q err=%v", body, err)
	}
}

func TestInterruptionBeforeTakeoverKeepsPreparedStagingAndResumes(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	crashed := false
	m, err := New(Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Fault: func(step string) error {
			if step == "before-takeover" && !crashed {
				crashed = true
				return errors.New("simulated interruption")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(context.Background()); err == nil {
		t.Fatal("expected injected crash")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("target created before takeover completed")
	}
	manifest, err := m.Resume(context.Background())
	if err != nil || manifest.Stage != StageCompleted {
		t.Fatalf("Resume = %+v, %v", manifest, err)
	}
}

func TestDiskFullDuringStagingRemovesStagingAndResumes(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	faulted := false
	m, err := New(Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Fault: func(step string) error {
			if step == "copy:.env" && !faulted {
				faulted = true
				return errors.New("no space left on device")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err == nil || !strings.Contains(err.Error(), "no space left on device") {
		t.Fatalf("Prepare with disk full = %v", err)
	}
	if !faulted {
		t.Fatal("disk-full fault was not injected")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("disk-full staging failure created target data")
	}
	if _, err := os.Stat(filepath.Join(work, "manifest.json")); !os.IsNotExist(err) {
		t.Fatal("disk-full staging failure persisted manifest")
	}
	if _, err := os.Stat(filepath.Join(work, "staging")); !os.IsNotExist(err) {
		t.Fatal("disk-full staging failure left partial staging directory")
	}
	if body, err := os.ReadFile(filepath.Join(source, ".env")); err != nil || string(body) != "DEEPSEEK_API_KEY=secret-token\n" {
		t.Fatalf("disk-full staging failure changed source credentials: %q err=%v", body, err)
	}
	manifest, err := m.Run(context.Background())
	if err != nil {
		t.Fatalf("resume after disk-full staging failure: %v", err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("resumed stage = %q", manifest.Stage)
	}
	if body, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(body) != "default_model = \"x\"\n" {
		t.Fatalf("resumed target config = %q err=%v", body, err)
	}
}

func TestConcurrentMigrationFailsWhileWorkLockHeld(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := filelock.Acquire(context.Background(), filepath.Join(work, "migration.lock"))
	if err != nil {
		t.Fatal(err)
	}
	lockedCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if _, err := m.Run(lockedCtx); err == nil {
		release()
		t.Fatal("concurrent migration ignored the held work lock")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		release()
		t.Fatal("blocked migration created target data")
	}
	if _, err := os.Stat(filepath.Join(work, "manifest.json")); !os.IsNotExist(err) {
		release()
		t.Fatal("blocked migration wrote manifest")
	}
	release()
	manifest, err := m.Run(context.Background())
	if err != nil {
		t.Fatalf("migration after lock release: %v", err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("stage after lock release = %q", manifest.Stage)
	}
}

func TestDiskFullDuringRollbackCopyKeepsTargetAndRetries(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "rust-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	newState := filepath.Join(target, "rust-desktop", "new-state.json")
	if err := os.WriteFile(newState, []byte("new-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	faulted := false
	m, err = New(Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Fault: func(step string) error {
			if step == "rollback-copy:rust-desktop/new-state.json" && !faulted {
				faulted = true
				return errors.New("no space left on device")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Rollback(context.Background()); err == nil || !strings.Contains(err.Error(), "no space left on device") {
		t.Fatalf("Rollback with disk full = %v", err)
	}
	if !faulted {
		t.Fatal("rollback disk-full fault was not injected")
	}
	if body, err := os.ReadFile(newState); err != nil || string(body) != "new-only" {
		t.Fatalf("failed rollback changed target data: %q err=%v", body, err)
	}
	manifest, err := m.loadManifest()
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stage == StageRolledBack || manifest.Rollback != nil {
		t.Fatalf("failed rollback persisted rollback state: %+v", manifest)
	}
	manifest, err = m.Rollback(context.Background())
	if err != nil {
		t.Fatalf("retry rollback: %v", err)
	}
	if manifest.Stage != StageRolledBack || manifest.Rollback == nil {
		t.Fatalf("retried rollback manifest = %+v", manifest)
	}
	if body, err := os.ReadFile(filepath.Join(manifest.Rollback.NewVersionBackup, "rust-desktop", "new-state.json")); err != nil || string(body) != "new-only" {
		t.Fatalf("retried rollback backup = %q err=%v", body, err)
	}
	if _, err := os.Stat(filepath.Join(manifest.Rollback.LegacyCompatibleCopy, "rust-desktop", "new-state.json")); !os.IsNotExist(err) {
		t.Fatal("retried rollback legacy copy included new-only data")
	}
}

func TestDiskFullDuringRollbackLegacyCopyKeepsTargetAndRetries(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "rust-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "rust-desktop", "new-state.json"), []byte("new-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "memory", "new-facts.json"), []byte("new-memory"), 0o600); err != nil {
		t.Fatal(err)
	}
	faulted := false
	m, err = New(Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Fault: func(step string) error {
			if step == "rollback-legacy-copy:memory/new-facts.json" && !faulted {
				faulted = true
				return errors.New("no space left on device")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Rollback(context.Background()); err == nil || !strings.Contains(err.Error(), "no space left on device") {
		t.Fatalf("Rollback legacy copy with disk full = %v", err)
	}
	if !faulted {
		t.Fatal("rollback legacy-copy disk-full fault was not injected")
	}
	if body, err := os.ReadFile(filepath.Join(target, "memory", "new-facts.json")); err != nil || string(body) != "new-memory" {
		t.Fatalf("failed rollback changed target memory data: %q err=%v", body, err)
	}
	manifest, err := m.loadManifest()
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stage == StageRolledBack || manifest.Rollback != nil {
		t.Fatalf("failed legacy-copy rollback persisted rollback state: %+v", manifest)
	}
	manifest, err = m.Rollback(context.Background())
	if err != nil {
		t.Fatalf("retry rollback: %v", err)
	}
	if manifest.Stage != StageRolledBack || manifest.Rollback == nil {
		t.Fatalf("retried rollback manifest = %+v", manifest)
	}
	if body, err := os.ReadFile(filepath.Join(manifest.Rollback.LegacyCompatibleCopy, "memory", "new-facts.json")); err != nil || string(body) != "new-memory" {
		t.Fatalf("retried legacy-compatible copy = %q err=%v", body, err)
	}
	if _, err := os.Stat(filepath.Join(manifest.Rollback.LegacyCompatibleCopy, "rust-desktop", "new-state.json")); !os.IsNotExist(err) {
		t.Fatal("retried legacy-compatible copy included new-only data")
	}
}

func TestVerifyCopyRejectsTamperedStaging(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	staged := filepath.Join(work, "staging", "config.toml")
	if err := os.WriteFile(staged, []byte("tampered staging data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.VerifyCopy(context.Background()); !errors.Is(err, ErrVerification) {
		t.Fatalf("VerifyCopy with tampered staging = %v, want ErrVerification", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("tampered staging created target data")
	}
	manifest, err := m.loadManifest()
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stage != StageOldStopped {
		t.Fatalf("tampered staging advanced manifest stage to %q", manifest.Stage)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatalf("re-prepare after tamper: %v", err)
	}
	manifest, err = m.Run(context.Background())
	if err != nil {
		t.Fatalf("run after re-prepare: %v", err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("stage after re-prepare = %q", manifest.Stage)
	}
	if body, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(body) != "default_model = \"x\"\n" {
		t.Fatalf("target config after re-prepare = %q err=%v", body, err)
	}
}

func TestRollbackPreservesNewDataAndWritesLegacyCompatibleCopy(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	// New version writes new-only data plus updates a legacy-compatible file.
	if err := os.MkdirAll(filepath.Join(target, "rust-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "rust-desktop", "new-state.json"), []byte("new-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "memory", "new-facts.json"), []byte("new-memory"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest, err := m.Rollback(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stage != StageRolledBack || manifest.Rollback == nil {
		t.Fatalf("rollback manifest = %+v", manifest)
	}
	if body, err := os.ReadFile(filepath.Join(manifest.Rollback.NewVersionBackup, "rust-desktop", "new-state.json")); err != nil || string(body) != "new-only" {
		t.Fatalf("new-version backup missing new data: %q %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(manifest.Rollback.LegacyCompatibleCopy, "rust-desktop", "new-state.json")); !os.IsNotExist(err) {
		t.Fatal("legacy-compatible copy included new-only data")
	}
	if body, err := os.ReadFile(filepath.Join(manifest.Rollback.LegacyCompatibleCopy, "memory", "new-facts.json")); err != nil || string(body) != "new-memory" {
		t.Fatalf("legacy-compatible copy missing compatible new data: %q %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(manifest.Rollback.LegacyCompatibleCopy, ".env")); err != nil {
		t.Fatal("legacy-compatible copy missing credentials")
	}
	// Original legacy source stays untouched as the rollback authority.
	if body, err := os.ReadFile(filepath.Join(source, "config.toml")); err != nil || string(body) != "default_model = \"x\"\n" {
		t.Fatalf("legacy source changed: %q %v", body, err)
	}
}

func TestPlanClassifiesLegacyV4AndDesktopSessionLayouts(t *testing.T) {
	source := t.TempDir()
	files := map[string]struct {
		body string
		mode os.FileMode
	}{
		"projects/@797ae702/sessions-v4/s1/events.frames":       {"frames", 0o600},
		"projects/@797ae702/sessions-v4/s1/manifest.json":       {"{}", 0o600},
		"projects/@797ae702/sessions-v4/s1/inbox/manifest.json": {"{\"items\":[{\"id\":\"pending-1\"}]}", 0o600},
		"desktop-sessions-v5/by-id/s2/manifest.json":            {"{}", 0o600},
		"desktop/workspace-state-v1.json":                       {"{\"workspaces\":[]}", 0o600},
		"desktop/session-ui-v1.sqlite":                          {"sqlite", 0o600},
		"desktop-tabs.json":                                     {"{\"tabs\":[]}", 0o600},
		"archive/old.jsonl":                                     {"archived", 0o644},
		"stats/2026-12-20.jsonl":                                {"{\"source\":\"cli\"}\n", 0o644},
	}
	for rel, file := range files {
		path := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file.body), file.mode); err != nil {
			t.Fatal(err)
		}
	}
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := m.Plan()
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := map[string]string{
		"projects/@797ae702/sessions-v4/s1/events.frames":       "sessions",
		"projects/@797ae702/sessions-v4/s1/manifest.json":       "sessions",
		"projects/@797ae702/sessions-v4/s1/inbox/manifest.json": "sessions",
		"desktop-sessions-v5/by-id/s2/manifest.json":            "sessions",
		"desktop/workspace-state-v1.json":                       "sessions",
		"desktop/session-ui-v1.sqlite":                          "sessions",
		"desktop-tabs.json":                                     "sessions",
		"archive/old.jsonl":                                     "archive",
		"stats/2026-12-20.jsonl":                                "stats",
	}
	if len(plan.Items) != len(wantKinds) {
		t.Fatalf("plan items = %d, want %d", len(plan.Items), len(wantKinds))
	}
	for _, item := range plan.Items {
		if want := wantKinds[item.Path]; item.Kind != want {
			t.Fatalf("kind[%s] = %q, want %q", item.Path, item.Kind, want)
		}
	}
	if !plan.Usage.PendingApprovals {
		t.Fatalf("legacy inbox did not mark PendingApprovals: %+v", plan.Usage)
	}
	manifest, err := m.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("stage = %q", manifest.Stage)
	}
	for rel, file := range files {
		got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel)))
		if err != nil || string(got) != file.body {
			t.Fatalf("migrated %s = %q err=%v", rel, got, err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel)))
			if err != nil || info.Mode().Perm() != file.mode {
				t.Fatalf("mode %s = %v err=%v, want %v", rel, info.Mode().Perm(), err, file.mode)
			}
		}
	}
}

func TestStopOldRefusesSourceChangedAfterPrepare(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "config.toml"), []byte("default_model = \"y\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopOld(context.Background()); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("StopOld after source mutation = %v, want ErrSourceChanged", err)
	}
	manifest, err := m.Run(context.Background())
	if err != nil {
		t.Fatalf("Run re-prepare after source mutation: %v", err)
	}
	if manifest.Stage != StageCompleted {
		t.Fatalf("stage = %q", manifest.Stage)
	}
	if body, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(body) != "default_model = \"y\"\n" {
		t.Fatalf("target kept stale prepared content: %q err=%v", body, err)
	}
}

func TestTakeoverRefusesRestartedLegacyWriter(t *testing.T) {
	source := seedLegacySource(t)
	target, work := migrationDirs(t, source)
	m, err := New(Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.StopOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.VerifyCopy(context.Background()); err != nil {
		t.Fatal(err)
	}
	release, err := filelock.Acquire(context.Background(), m.opts.OldWriterLock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Takeover(context.Background()); !errors.Is(err, ErrOldWriterActive) {
		release()
		t.Fatalf("Takeover with restarted legacy writer = %v, want ErrOldWriterActive", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		release()
		t.Fatalf("blocked takeover mutated target: %v", err)
	}
	release()
	manifest, err := m.Takeover(context.Background())
	if err != nil || manifest.Stage != StageNewActive {
		t.Fatalf("Takeover after writer stopped = %+v, %v", manifest, err)
	}
	if _, err := os.Stat(filepath.Join(target, "config.toml")); err != nil {
		t.Fatalf("target missing after takeover: %v", err)
	}
}

func TestEmptyLegacyUsageCollectionsDoNotMarkModulesUsed(t *testing.T) {
	source := t.TempDir()
	files := map[string]string{
		"team/roster.json":                                  "{\"schemaVersion\":1,\"agents\":[],\"groups\":[]}\n",
		"bot-channels/connections.json":                     "[]\n",
		"heartbeat-tasks.json":                              "{\"schemaVersion\":2,\"tasks\":[]}\n",
		"projects/@hash/sessions-v4/s1/inbox/manifest.json": "{\"schemaVersion\":1,\"items\":[]}\n",
	}
	for rel, body := range files {
		path := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(Options{SourceRoot: source, TargetRoot: filepath.Join(t.TempDir(), "new"), WorkDir: filepath.Join(t.TempDir(), "work")})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := m.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if plan.Usage.HeartbeatTasks || plan.Usage.PendingApprovals {
		t.Fatalf("empty legacy collections were reported as module usage: %+v", plan.Usage)
	}
	if plan.Usage.Plugins {
		t.Fatalf("unrelated usage flags set: %+v", plan.Usage)
	}
}
