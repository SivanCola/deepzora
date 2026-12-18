package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/fileutil"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

type testKeyHost struct {
	noopNativeHost
	denied bool
	key    []byte
}

func (h *testKeyHost) teamKeyBackend(context.Context) string { return "keychain" }
func (h *testKeyHost) SealTeamKey(_ context.Context, b []byte) ([]byte, error) {
	if h.denied {
		return nil, errors.New("sensitive native message")
	}
	h.key = bytes.Clone(b)
	sum := sha256.Sum256(b)
	return sum[:], nil
}
func (h *testKeyHost) OpenTeamKey(_ context.Context, b []byte) ([]byte, error) {
	sum := sha256.Sum256(h.key)
	if h.denied || !bytes.Equal(b, sum[:]) {
		return nil, errors.New("sensitive native message")
	}
	return bytes.Clone(h.key), nil
}
func protectedSlots(t *testing.T, dir string) config.TeamSecretSlots {
	t.Helper()
	s := config.TeamSecretSlots{Dir: dir, Vault: new(config.TeamSecretVault)}
	if err := s.Vault.Unlock(t.Context(), s.Dir, &testKeyHost{}, true); err != nil {
		t.Fatal(err)
	}
	return s
}

func legacyTeamSlot(t *testing.T, slots config.TeamSecretSlots, char, value string) string {
	t.Helper()
	id := "ts-" + strings.Repeat(char, 32)
	if err := os.MkdirAll(slots.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slots.Dir, id), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTeamSecretMigrationUserConfirmationRetryAndRevocation(t *testing.T) {
	a, id := newMemoryTeamApp(t)
	host := &testKeyHost{denied: true}
	a.setNativeHost(host)
	slots := a.teamSecretSlots()
	active := legacyTeamSlot(t, slots, "a", "legacy-value-active")
	retired := legacyTeamSlot(t, slots, "b", "legacy-value-retired")
	store := desktopTeamStore()
	_, err := store.MutateTeamSecrets(t.Context(), 0, "legacy-fixture", "previous", func(b *teamroster.TeamSecretBook) error {
		b.Secrets = []teamroster.TeamSecret{{Name: "SERVICE", Agents: []string{id}, Slot: active}}
		b.Retired = []teamroster.RetiredTeamSecret{{Name: "SERVICE", Slot: retired}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := a.GetTeamSecrets()
	if err != nil || view.LegacyCount != 2 {
		t.Fatal("lost legacy notices")
	}
	req := SaveTeamSecretRequest{ExpectedRevision: view.Revision, ExpectedRosterRevision: view.RosterRevision, RequestID: "migrate-one-team", Operation: "migrate"}
	result, _ := a.SaveTeamSecret(req)
	if result.Outcome != "rejected" {
		t.Fatal("migrated without consent")
	}
	req.ConfirmMigration = true
	result, _ = a.SaveTeamSecret(req)
	if result.Reason != "locked" || result.View.LegacyCount != 2 || result.View.Revision != view.Revision {
		t.Fatal("denial changed book", result.Reason)
	}
	host.denied = false
	result, err = a.SaveTeamSecret(req)
	if err != nil || result.Outcome != "applied" || result.View.LegacyCount != 0 || result.View.PendingMigration != 0 || result.View.RetiredCount != 1 {
		t.Fatal("migration failed", err, result.Outcome)
	}
	if !slices.Equal(result.View.Secrets[0].Agents, []string{id}) || result.View.Secrets[0].Storage != "system" {
		t.Fatal("migration changed grants")
	}
	raw, _ := json.Marshal(result)
	if bytes.Contains(raw, []byte("legacy-value")) || bytes.Contains(raw, []byte("tp-")) || bytes.Contains(raw, []byte("native message")) {
		t.Fatal("metadata leaked")
	}
	for _, slot := range []string{active, retired} {
		if _, err := os.Stat(filepath.Join(slots.Dir, slot)); !os.IsNotExist(err) {
			t.Fatal("legacy file left behind")
		}
	}
	book, _ := store.TeamSecrets()
	if got, err := slots.Read(book.Secrets[0].Slot); err != nil || got != "legacy-value-active" {
		t.Fatal("cannot read migrated value")
	}
	if strings.Contains(secrets.Masker().String("legacy-value-retired"), "legacy-value") {
		t.Fatal("retired value not masked")
	}
	host.denied = true
	if _, err := a.readTeamCommandSlot(t.Context(), book.Secrets[0].Slot); err == nil {
		t.Fatal("command access survived locking")
	}
	if a.CheckTeamSecretStorage().Status != "locked" {
		t.Fatal("no locked state")
	}
	host.denied = false
	if a.CheckTeamSecretStorage().Status != "ready" || secrets.BoundaryError() != nil {
		t.Fatal("unlock retry failed")
	}
	again, _ := a.SaveTeamSecret(req)
	if again.Outcome != "applied" || again.View.Revision != result.View.Revision {
		t.Fatal("migration retry duplicated mutation")
	}
}

func TestTeamSecretInterruptedMigrationRequiresDurableReadableReplacement(t *testing.T) {
	store := teamroster.Store{Dir: t.TempDir()}
	slots := protectedSlots(t, t.TempDir())
	old := legacyTeamSlot(t, slots, "a", "old-protected-value")
	_, err := store.MutateTeamSecrets(t.Context(), 0, "migration-fixture", "fixture", func(b *teamroster.TeamSecretBook) error {
		b.Secrets = []teamroster.TeamSecret{{Name: "SERVICE", Agents: []string{}, Slot: old}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	book, err := store.MutateTeamSecrets(t.Context(), 1, "migrate-fixture", "upgrade", func(b *teamroster.TeamSecretBook) error {
		return migrateTeamSecrets(t.Context(), b, slots, teamSecretIntentDir(store))
	})
	if err != nil || len(book.PendingMigration) != 1 {
		t.Fatal(err)
	}
	if err := recoverTeamSecretCreations(t.Context(), store, slots); err != nil {
		t.Fatal(err)
	}
	fail := func(string) error { return errors.New("disk temporarily unavailable") }
	if _, err := cleanupRetiredTeamSecretSlots(t.Context(), store, slots, fail); err == nil {
		t.Fatal("metadata not synced")
	}
	path := filepath.Join(slots.Dir, book.Secrets[0].Slot)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cleanupRetiredTeamSecretSlots(t.Context(), store, slots, fileutil.SyncParentDir); err == nil {
		t.Fatal("removed old value when replacement invalid")
	}
	if got, err := slots.Read(old); err != nil || got != "old-protected-value" {
		t.Fatal("lost old copy")
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = cleanupRetiredTeamSecretSlots(t.Context(), store, slots, fileutil.SyncParentDir); err != nil {
		t.Fatal(err)
	}
	if _, err = slots.Read(old); err == nil {
		t.Fatal("left legacy plaintext after recovery")
	}
}

func TestTemporarySecretsRequireExplicitModeExpireAndNeverPersistValues(t *testing.T) {
	a, id := newMemoryTeamApp(t)
	view, _ := a.GetTeamSecrets()
	value := "ephemeral-service-value-only"
	req := SaveTeamSecretRequest{Operation: "save", RequestID: "temporary-slot-one", Name: "DEPLOY", Value: value, Agents: []string{id}, ExpectedRevision: view.Revision, ExpectedRosterRevision: view.RosterRevision}
	for _, bad := range []string{"", "system", "legacy", "random"} {
		req.Storage = bad
		rejected, err := a.SaveTeamSecret(req)
		if err != nil || rejected.Outcome != "rejected" || len(rejected.View.Secrets) > 0 {
			t.Fatal("insecure fallback", bad)
		}
	}
	req.Storage = "session"
	saved, err := a.SaveTeamSecret(req)
	if err != nil || saved.Outcome != "applied" || saved.View.Secrets[0].Storage != "session" {
		t.Fatal("temporary save", err, saved.Reason)
	}
	replayed, _ := a.SaveTeamSecret(req)
	if replayed.Outcome != "applied" || replayed.View.Revision != saved.View.Revision {
		t.Fatal("retry changed temporary value")
	}
	b, err := desktopTeamStore().TeamSecrets()
	if err != nil {
		t.Fatal(err)
	}
	s := a.teamSecretSlots()
	if got, err := s.Read(b.Secrets[0].Slot); err != nil || got != value {
		t.Fatal("no live value")
	}
	if strings.Contains(secrets.Masker().String(value), value) {
		t.Fatal("temporary value not masked")
	}
	raw, err := os.ReadFile(filepath.Join(desktopTeamStore().Dir, teamroster.SecretFile))
	if err != nil || bytes.Contains(raw, []byte(value)) {
		t.Fatal("value present in metadata")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, b.Secrets[0].Slot)); !os.IsNotExist(err) {
		t.Fatal("temporary value persisted")
	}
	s.Vault.Close()
	_ = secrets.Masker()
	if secrets.BoundaryError() != nil {
		t.Fatal("expiration disabled unrelated requests")
	}
	if _, err := s.Read(b.Secrets[0].Slot); !errors.Is(err, config.ErrTeamSessionExpired) {
		t.Fatal("restored temporary value")
	}
	if changed, err := a.cleanupTeamSecretSlots(t.Context()); err != nil || !changed {
		t.Fatal("cleanup must refresh visible metadata on success", err)
	}
	if changed, err := a.cleanupTeamSecretSlots(t.Context()); err != nil || changed {
		t.Fatal("idle cleanup must not trigger a refresh", err)
	}
	if view, _ := a.GetTeamSecrets(); len(view.Secrets) != 0 {
		t.Fatal("restored stale grants")
	}
}

func TestTeamSecretMigrationBatchDoesNotSwitchOnSecondFailure(t *testing.T) {
	slots := protectedSlots(t, t.TempDir())
	old := legacyTeamSlot(t, slots, "a", "preserve-me")
	missing := "ts-" + strings.Repeat("e", 32)
	book := teamroster.TeamSecretBook{Secrets: []teamroster.TeamSecret{{Name: "ONE", Slot: old, Agents: []string{}}, {Name: "TWO", Slot: missing, Agents: []string{}}}}
	intents := t.TempDir()
	if err := migrateTeamSecrets(t.Context(), &book, slots, intents); err == nil {
		t.Fatal("migrated broken batch")
	}
	if book.Secrets[0].Slot != old || len(book.PendingMigration) > 0 {
		t.Fatal("partial publication")
	}
	if err := slots.RecoverPending(t.Context(), intents, map[string]bool{old: true, missing: true}); err != nil {
		t.Fatal(err)
	}
	if files, _ := filepath.Glob(filepath.Join(slots.Dir, "tp-*")); len(files) > 0 {
		t.Fatal("abandoned protected copy")
	}
	if got, _ := slots.Read(old); got != "preserve-me" {
		t.Fatal("lost readable legacy value")
	}
}

func TestTeamSecretMissingDirectoryCannotReplaceExistingKey(t *testing.T) {
	a, id := newMemoryTeamApp(t)
	host := &testKeyHost{}
	a.setNativeHost(host)
	view, err := a.GetTeamSecrets()
	if err != nil {
		t.Fatal(err)
	}
	req := SaveTeamSecretRequest{
		ExpectedRevision: view.Revision, ExpectedRosterRevision: view.RosterRevision,
		RequestID: "save-initial-key", Operation: "save", Name: "ORIGINAL", Storage: "system",
		Agents: []string{id}, Value: "initial-recoverable-secret",
	}
	first, err := a.SaveTeamSecret(req)
	if err != nil || first.Outcome != "applied" {
		t.Fatal("setup", first.Reason, err)
	}
	initialKey := bytes.Clone(host.key)
	dir := a.teamSecretSlots().Dir
	backup := dir + "-offline"
	if err = os.Rename(dir, backup); err != nil {
		t.Fatal(err)
	}
	if status := a.CheckTeamSecretStorage().Status; status != "damaged" {
		t.Fatalf("missing data reported as %s", status)
	}
	req.ExpectedRevision = first.View.Revision
	req.RequestID, req.Name, req.Value = "save-during-outage", "NEW_KEY", "second-disposable-secret"
	blocked, err := a.SaveTeamSecret(req)
	if err != nil || blocked.Reason != "damaged" || blocked.View.Revision != first.View.Revision || !bytes.Equal(initialKey, host.key) {
		t.Fatalf("new save replaced the original storage during an outage: %s %s %v", blocked.Outcome, blocked.Reason, err)
	}
	if err = os.Rename(backup, dir); err != nil {
		t.Fatal(err)
	}
	if status := a.CheckTeamSecretStorage().Status; status != "ready" {
		t.Fatalf("storage did not recover: %s", status)
	}
	retry, err := a.SaveTeamSecret(req)
	if err != nil || retry.Outcome != "applied" || len(retry.View.Secrets) != 2 {
		t.Fatalf("recovery: %s %v", retry.Reason, err)
	}
}
