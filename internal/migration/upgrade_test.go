package migration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
)

func TestUpgradeSkipsWithoutLegacyData(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "legacy")
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ".migration-legacy-writer.lock"), []byte("lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Upgrade(context.Background(), UpgradeOptions{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != UpgradeSkipped {
		t.Fatalf("outcome = %q, want skipped", result.Outcome)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("skipped upgrade created target: %v", err)
	}
	if _, err := os.Stat(work); !os.IsNotExist(err) {
		t.Fatalf("skipped upgrade created work dir: %v", err)
	}
}

func TestUpgradeRefusesUnownedNonEmptyTarget(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "legacy")
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	for _, dir := range []string{source, target} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "config.toml"), []byte("default_model = \"m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(target, "new-data.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Upgrade(context.Background(), UpgradeOptions{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatalf("error = %v, want ErrTargetNotEmpty", err)
	}
	if data, readErr := os.ReadFile(marker); readErr != nil || string(data) != "keep" {
		t.Fatalf("refused upgrade modified target: %q %v", data, readErr)
	}
	if _, statErr := os.Stat(filepath.Join(work, "manifest.json")); !os.IsNotExist(statErr) {
		t.Fatalf("refused upgrade wrote manifest: %v", statErr)
	}
}

func TestUpgradeResumesInterruptedMigrationAndInstallsModules(t *testing.T) {
	pub, repo := officialTestRepository(t)
	root := t.TempDir()
	source := filepath.Join(root, "legacy")
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "work")
	for rel, body := range map[string]string{
		"config.toml":                     "default_model = \"m\"\n",
		"browser/profile/Default/Cookies": "cookie-data",
		"team/roster.json":                "{\"agents\":[{\"id\":\"a-1\"}],\"groups\":[]}\n",
		"heartbeat-tasks.json":            "{\"tasks\":[{\"id\":\"t-1\",\"enabled\":true}]}\n",
		"bot-channels/connections.json":   "[{\"id\":\"bot-1\",\"provider\":\"telegram\"}]\n",
	} {
		path := filepath.Join(source, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	faulted := false
	fault := func(step string) error {
		if step == "after-rename" && !faulted {
			faulted = true
			return errors.New("injected power-loss after rename")
		}
		return nil
	}
	now := func() time.Time { return time.Unix(1700000000, 0).UTC() }
	opts := UpgradeOptions{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Repository: repo, PublicKeys: []minisign.PublicKey{pub}, Host: officialTestHost(), Fault: fault, Now: now,
	}
	if _, err := Upgrade(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "injected power-loss after rename") {
		t.Fatalf("first upgrade error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "manifest.json")); err != nil {
		t.Fatalf("interrupted upgrade did not preserve manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "upgrade-receipt.json")); !os.IsNotExist(err) {
		t.Fatalf("interrupted upgrade wrote success receipt: %v", err)
	}

	resumed, err := Upgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("resume upgrade: %v", err)
	}
	if resumed.Outcome != UpgradeResumed || resumed.Manifest.Stage != StageCompleted {
		t.Fatalf("resumed upgrade = %+v", resumed)
	}
	ids := make([]string, 0, len(resumed.Modules))
	for _, entry := range resumed.Modules {
		ids = append(ids, entry.Descriptor.ID)
	}
	want := "official/bots,official/browser,official/scheduler,official/team"
	if strings.Join(ids, ",") != want {
		t.Fatalf("installed module ids = %v, want %s", ids, want)
	}
	if resumed.Receipt == nil || resumed.Receipt.Outcome != UpgradeResumed || resumed.Receipt.Stage != StageCompleted || len(resumed.Receipt.Modules) != 4 || resumed.Receipt.RecordedAt != "2023-11-14T22:13:20Z" {
		t.Fatalf("receipt = %+v", resumed.Receipt)
	}
	receiptPath := filepath.Join(work, "upgrade-receipt.json")
	info, err := os.Stat(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt mode = %o, want 600", info.Mode().Perm())
	}
	if data, err := os.ReadFile(filepath.Join(target, "config.toml")); err != nil || string(data) != "default_model = \"m\"\n" {
		t.Fatalf("target config = %q %v", data, err)
	}

	completed, err := Upgrade(context.Background(), opts)
	if err != nil {
		t.Fatalf("repeat upgrade: %v", err)
	}
	if completed.Outcome != UpgradeCompleted || len(completed.Modules) != 4 {
		t.Fatalf("repeat upgrade = %+v", completed)
	}
	if completed.Receipt.Outcome != UpgradeCompleted {
		t.Fatalf("repeat receipt = %+v", completed.Receipt)
	}
}
