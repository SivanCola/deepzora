package migration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/migration"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

type migrationTeamKeyHost struct{ key []byte }

func (h *migrationTeamKeyHost) SealTeamKey(_ context.Context, key []byte) ([]byte, error) {
	h.key = bytes.Clone(key)
	return []byte("sealed-for-migration-test"), nil
}

func (h *migrationTeamKeyHost) OpenTeamKey(_ context.Context, sealed []byte) ([]byte, error) {
	if string(sealed) != "sealed-for-migration-test" || len(h.key) != 32 {
		return nil, errors.New("unavailable")
	}
	return bytes.Clone(h.key), nil
}

func TestMigratedTeamProtectedSecretSurvivesUpgradeAndStaysMasked(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	source := filepath.Join(root, "old-home")
	target := filepath.Join(root, "new-home")
	work := filepath.Join(root, "migration-work")
	sourceSlotsDir := filepath.Join(source, "team-secret-slots")
	if err := os.MkdirAll(filepath.Join(source, "team"), 0o700); err != nil {
		t.Fatal(err)
	}

	host := new(migrationTeamKeyHost)
	sourceSlots := config.TeamSecretSlots{Dir: sourceSlotsDir, Vault: new(config.TeamSecretVault)}
	if err := sourceSlots.Vault.Unlock(ctx, sourceSlotsDir, host, true); err != nil {
		t.Fatalf("unlock source vault: %v", err)
	}
	const secretValue = "wp01-team-secret-value-7f3a"
	slot, err := sourceSlots.Save(ctx, secretValue)
	if err != nil {
		t.Fatalf("save protected team secret: %v", err)
	}
	if config.TeamSecretStorage(slot) != config.TeamSecretProtected {
		t.Fatalf("unexpected secret slot class: %q", slot)
	}
	store := teamroster.Store{Dir: filepath.Join(source, "team")}
	if _, err := store.MutateTeamSecrets(ctx, 0, "wp01-s5", "wp01-s5-digest", func(book *teamroster.TeamSecretBook) error {
		book.Secrets = append(book.Secrets, teamroster.TeamSecret{Name: "WP01_TEAM_SECRET", Slot: slot, Agents: []string{"a-0123456789abcdef"}})
		return nil
	}); err != nil {
		t.Fatalf("save team secret metadata: %v", err)
	}
	for _, rel := range []string{filepath.Join("team-secret-slots", slot), filepath.Join("team-secret-slots", "protected-key-v1"), filepath.Join("team", "secrets.json")} {
		if err := os.Chmod(filepath.Join(source, rel), 0o600); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(source, rel))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(secretValue)) {
			t.Fatalf("plaintext team secret leaked into %s", rel)
		}
	}

	migrator, err := migration.New(migration.Options{SourceRoot: source, TargetRoot: target, WorkDir: work})
	if err != nil {
		t.Fatalf("new migrator: %v", err)
	}
	manifest, err := migrator.Run(ctx)
	if err != nil {
		t.Fatalf("run migration: %v", err)
	}
	if manifest.Stage != migration.StageCompleted {
		t.Fatalf("migration stage = %q", manifest.Stage)
	}

	targetSlotsDir := filepath.Join(target, "team-secret-slots")
	targetHost := &migrationTeamKeyHost{key: bytes.Clone(host.key)}
	targetSlots := config.TeamSecretSlots{Dir: targetSlotsDir, Vault: new(config.TeamSecretVault)}
	if err := targetSlots.Vault.Unlock(ctx, targetSlotsDir, targetHost, false); err != nil {
		t.Fatalf("unlock migrated vault: %v", err)
	}
	got, err := targetSlots.Read(slot)
	if err != nil || got != secretValue {
		t.Fatalf("migrated secret read = %q, %v", got, err)
	}
	targetStore := teamroster.Store{Dir: filepath.Join(target, "team")}
	book, err := targetStore.TeamSecrets()
	if err != nil || len(book.Secrets) != 1 || book.Secrets[0].Slot != slot {
		t.Fatalf("migrated team metadata = %+v, %v", book, err)
	}
	release := team.InstallSecretValues(targetStore, targetSlots)
	defer release()
	if masked := secrets.Masker().String("log " + secretValue + " end"); strings.Contains(masked, secretValue) || !strings.Contains(masked, "[secret:WP01_TEAM_SECRET]") {
		t.Fatalf("masked log leaked or did not label secret: %q", masked)
	}
	if redacted := secrets.RedactError(fmt.Errorf("export failed for %s", secretValue)); strings.Contains(redacted, secretValue) {
		t.Fatalf("redacted error leaked secret: %q", redacted)
	}
	for _, rel := range []string{filepath.Join("team-secret-slots", slot), filepath.Join("team-secret-slots", "protected-key-v1"), filepath.Join("team", "secrets.json")} {
		info, err := os.Stat(filepath.Join(target, rel))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("migrated protected file %s mode=%v err=%v", rel, info.Mode().Perm(), err)
		}
	}
}
