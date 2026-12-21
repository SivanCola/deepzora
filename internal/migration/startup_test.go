package migration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/filelock"
	"github.com/SivanCola/deepzora/internal/plugincenter"
)

func seedLegacyUsageHome(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"config.toml":                     "default_model = \"m\"\n",
		".env":                            "DEEPSEEK_API_KEY=secret\n",
		"browser/profile/Default/Cookies": "cookie-data",
		"team/roster.json":                "{\"agents\":[{\"id\":\"a-1\"}],\"groups\":[]}\n",
		"heartbeat-tasks.json":            "{\"tasks\":[{\"id\":\"t-1\",\"enabled\":true}]}\n",
		"bot-channels/connections.json":   "[{\"id\":\"bot-1\",\"provider\":\"telegram\"}]\n",
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o600)
		if rel == "config.toml" || rel == "heartbeat-tasks.json" {
			mode = 0o644
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
}

func writeOfflineRepositoryDir(t *testing.T, repo plugincenter.StaticRepository) string {
	t.Helper()
	dir := t.TempDir()
	for _, desc := range repo.Descriptors {
		raw, err := json.Marshal(desc)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.ReplaceAll(desc.ID, "/", "_") + ".artifact.json"
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, desc.BundleURL), repo.Bundles[desc.Digest], 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func startupLookup(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestStartupUpgradeSkipsWithoutLegacyHome(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "new-home")
	result, err := StartupUpgrade(context.Background(), StartupOptions{
		TargetRoot: target,
		LookupEnv:  startupLookup(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Skipped || result.Outcome != "" || result.Reason != "no legacy home configured" {
		t.Fatalf("result = %+v, want skipped without legacy config", result)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("skipped startup created target: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".deepzora-migration")); !os.IsNotExist(err) {
		t.Fatalf("skipped startup created work dir: %v", err)
	}
}

func TestStartupUpgradeSkipsSameDirectory(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	seedLegacyUsageHome(t, home)
	result, err := StartupUpgrade(context.Background(), StartupOptions{
		TargetRoot: home,
		LookupEnv:  startupLookup(map[string]string{StartupLegacyHomeEnv: home}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Skipped || !strings.Contains(result.Reason, "same directory") {
		t.Fatalf("result = %+v, want same-directory skip", result)
	}
	if _, err := os.Stat(filepath.Join(root, ".deepzora-migration")); !os.IsNotExist(err) {
		t.Fatalf("same-directory skip created work dir: %v", err)
	}
}

func TestStartupUpgradeAutoDetectsDefaultLegacyHomeOnlyWhenAllowed(t *testing.T) {
	root := t.TempDir()
	fakeHome := filepath.Join(root, "user")
	legacy := filepath.Join(fakeHome, ".deepzora")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	lookup := startupLookup(map[string]string{"HOME": fakeHome})

	isolated, err := StartupUpgrade(context.Background(), StartupOptions{
		TargetRoot: target, LookupEnv: lookup, AllowDefaultLegacy: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !isolated.Skipped {
		t.Fatalf("isolated startup imported default legacy home: %+v", isolated)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("isolated startup created target: %v", err)
	}

	upgraded, err := StartupUpgrade(context.Background(), StartupOptions{
		TargetRoot: target, LookupEnv: lookup, AllowDefaultLegacy: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if upgraded.Outcome != UpgradeMigrated || upgraded.LegacyRoot != legacy {
		t.Fatalf("auto-detected upgrade = %+v", upgraded)
	}
	if body, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(body) != "default_model = \"m\"\n" {
		t.Fatalf("target config = %q %v", body, err)
	}
}

func TestStartupUpgradeMigratesAndInstallsUsedModulesFromEnvironment(t *testing.T) {
	pub, repo := officialTestRepository(t)
	repoDir := writeOfflineRepositoryDir(t, repo)
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	t.Setenv(StartupLegacyHomeEnv, legacy)
	t.Setenv(StartupOfficialRepoEnv, repoDir)
	t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", pub.String())
	t.Setenv(StartupEngineVersionEnv, "0.1.0")
	opts := StartupOptions{
		TargetRoot: target, WorkDir: work,
		Host: plugincenter.HostEnvironment{Platform: "darwin", Arch: "arm64"},
		Now:  func() time.Time { return time.Unix(1700000000, 0).UTC() },
	}
	result, err := StartupUpgrade(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != UpgradeMigrated || result.Skipped || len(result.PendingModules) != 0 {
		t.Fatalf("result = %+v", result)
	}
	var ids []string
	for _, entry := range result.Modules {
		ids = append(ids, entry.Descriptor.ID)
	}
	wantIDs := "official/bots,official/browser,official/scheduler,official/team"
	if strings.Join(ids, ",") != wantIDs {
		t.Fatalf("module ids = %v, want %s", ids, wantIDs)
	}
	if result.Receipt == nil || result.Receipt.Outcome != UpgradeMigrated || len(result.Receipt.Modules) != 4 {
		t.Fatalf("receipt = %+v", result.Receipt)
	}
	lockRaw, err := os.ReadFile(filepath.Join(target, "plugin-center.lock.json"))
	if err != nil {
		t.Fatalf("read module lock: %v", err)
	}
	if !strings.Contains(string(lockRaw), "official/browser") {
		t.Fatalf("module lock missing installed module: %s", lockRaw)
	}
	info, err := os.Stat(filepath.Join(work, "upgrade-receipt.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt stat = %v mode=%o", err, info.Mode().Perm())
	}

	// New data written by the upgraded app must survive repeated startups.
	added := filepath.Join(target, "rust-desktop", "new-state.json")
	if err := os.MkdirAll(filepath.Dir(added), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(added, []byte("new-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := StartupUpgrade(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if again.Outcome != UpgradeCompleted || len(again.Modules) != 4 {
		t.Fatalf("repeat startup = %+v", again)
	}
	if body, err := os.ReadFile(added); err != nil || string(body) != "new-only" {
		t.Fatalf("repeat startup damaged new data: %q %v", body, err)
	}
}

func TestStartupUpgradeModuleBundleFailureFailsClosedAndRetries(t *testing.T) {
	pub, repo := officialTestRepository(t)
	repoDir := writeOfflineRepositoryDir(t, repo)
	var botsDesc plugincenter.Descriptor
	var botsBundle []byte
	for _, desc := range repo.Descriptors {
		if desc.ID == "official/bots" {
			botsDesc = desc
			botsBundle = repo.Bundles[desc.Digest]
		}
	}
	if botsDesc.ID == "" {
		t.Fatal("fixture missing official/bots descriptor")
	}
	bundlePath := filepath.Join(repoDir, botsDesc.BundleURL)
	if err := os.Remove(bundlePath); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	t.Setenv(StartupLegacyHomeEnv, legacy)
	t.Setenv(StartupOfficialRepoEnv, repoDir)
	t.Setenv("DEEPZORA_PLUGIN_PUBLIC_KEYS", pub.String())
	t.Setenv(StartupEngineVersionEnv, "0.1.0")
	opts := StartupOptions{
		TargetRoot: target, WorkDir: work,
		Host: plugincenter.HostEnvironment{Platform: "darwin", Arch: "arm64"},
		Now:  func() time.Time { return time.Unix(1700000000, 0).UTC() },
	}
	if result, err := StartupUpgrade(context.Background(), opts); err == nil || result != nil {
		t.Fatalf("startup with missing module bundle = %+v, %v; want fail closed", result, err)
	}
	manifest, err := os.ReadFile(filepath.Join(work, "manifest.json"))
	if err != nil {
		t.Fatalf("failed startup lost migration manifest: %v", err)
	}
	if !strings.Contains(string(manifest), `"stage": "completed"`) {
		t.Fatalf("manifest after startup failure = %s", manifest)
	}
	if _, err := os.Stat(filepath.Join(work, "upgrade-receipt.json")); !os.IsNotExist(err) {
		t.Fatalf("failed startup wrote success receipt: %v", err)
	}
	migratedConfig, err := os.ReadFile(filepath.Join(target, "config.toml"))
	if err != nil || string(migratedConfig) != "default_model = \"m\"\n" {
		t.Fatalf("migrated config after failed startup = %q %v", migratedConfig, err)
	}
	added := filepath.Join(target, "rust-desktop", "new-state.json")
	if err := os.MkdirAll(filepath.Dir(added), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(added, []byte("new-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundlePath, botsBundle, 0o600); err != nil {
		t.Fatal(err)
	}
	resumed, err := StartupUpgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("startup retry after restoring module bundle: %v", err)
	}
	if resumed.Outcome != UpgradeCompleted || len(resumed.Modules) != 4 {
		t.Fatalf("retried startup = %+v", resumed)
	}
	if resumed.Receipt == nil || resumed.Receipt.Outcome != UpgradeCompleted || len(resumed.Receipt.Modules) != 4 {
		t.Fatalf("retried startup receipt = %+v", resumed.Receipt)
	}
	info, err := os.Stat(filepath.Join(work, "upgrade-receipt.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt stat = %v mode=%o", err, info.Mode().Perm())
	}
	if body, err := os.ReadFile(added); err != nil || string(body) != "new-only" {
		t.Fatalf("retried startup damaged new data: %q %v", body, err)
	}
}

func TestStartupUpgradeReportsPendingModulesWithoutRepository(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	t.Setenv(StartupLegacyHomeEnv, legacy)
	t.Setenv(StartupOfficialRepoEnv, "")
	result, err := StartupUpgrade(context.Background(), StartupOptions{
		TargetRoot: target, WorkDir: filepath.Join(root, "work"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != UpgradeMigrated {
		t.Fatalf("outcome = %q, want migrated", result.Outcome)
	}
	want := "official/browser,official/team,official/scheduler,official/bots"
	if strings.Join(result.PendingModules, ",") != want {
		t.Fatalf("pending modules = %v, want %s", result.PendingModules, want)
	}
	if len(result.Modules) != 0 {
		t.Fatalf("modules installed without repository: %+v", result.Modules)
	}
}

func TestStartupUpgradeFailsClosedWhenLegacyWriterActive(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	t.Setenv(StartupLegacyHomeEnv, legacy)
	t.Setenv(StartupOfficialRepoEnv, "")
	release, err := filelock.Acquire(context.Background(), filepath.Join(legacy, ".migration-legacy-writer.lock"))
	if err != nil {
		t.Fatal(err)
	}
	opts := StartupOptions{TargetRoot: target, WorkDir: work}
	if _, err := StartupUpgrade(context.Background(), opts); !errors.Is(err, ErrOldWriterActive) {
		t.Fatalf("active legacy writer error = %v, want ErrOldWriterActive", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("failed startup created target: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "upgrade-receipt.json")); !os.IsNotExist(err) {
		t.Fatalf("failed startup wrote receipt: %v", err)
	}
	release()
	resumed, err := StartupUpgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("retry after legacy writer stopped: %v", err)
	}
	if resumed.Outcome != UpgradeResumed {
		t.Fatalf("retry outcome = %q, want resumed", resumed.Outcome)
	}
}

func TestStartupUpgradeRolledBackIsTerminal(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	t.Setenv(StartupLegacyHomeEnv, legacy)
	t.Setenv(StartupOfficialRepoEnv, "")
	opts := StartupOptions{TargetRoot: target, WorkDir: work}
	if _, err := StartupUpgrade(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{SourceRoot: legacy, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Rollback(context.Background()); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	marker := filepath.Join(target, "rust-desktop", "after-rollback.json")
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := StartupUpgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("startup after rollback: %v", err)
	}
	if result.Outcome != UpgradeRolledBack || result.Manifest == nil || result.Manifest.Stage != StageRolledBack {
		t.Fatalf("after rollback result = %+v", result)
	}
	if result.Receipt == nil || result.Receipt.Outcome != UpgradeRolledBack {
		t.Fatalf("after rollback receipt = %+v", result.Receipt)
	}
	if body, err := os.ReadFile(marker); err != nil || string(body) != "kept" {
		t.Fatalf("startup after rollback modified target: %q %v", body, err)
	}
}

func TestStartupUpgradeFailsClosedOnInvalidRepository(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	seedLegacyUsageHome(t, legacy)
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	t.Setenv(StartupLegacyHomeEnv, legacy)
	t.Setenv(StartupOfficialRepoEnv, filepath.Join(root, "missing-repo"))
	if _, err := StartupUpgrade(context.Background(), StartupOptions{TargetRoot: target, WorkDir: work}); err == nil {
		t.Fatal("startup with missing official repository succeeded")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("invalid repository created target: %v", err)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatalf("invalid repository created work dir: %v", err)
	}
}
