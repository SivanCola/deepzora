package config

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testTeamKeyStore struct {
	denied, mismatch bool
	key              []byte
}

func (h *testTeamKeyStore) SealTeamKey(_ context.Context, key []byte) ([]byte, error) {
	if h.denied {
		return nil, errors.New("sensitive native detail")
	}
	h.key = bytes.Clone(key)
	return []byte("sealed"), nil
}
func (h *testTeamKeyStore) OpenTeamKey(_ context.Context, sealed []byte) ([]byte, error) {
	if h.denied || string(sealed) != "sealed" {
		return nil, errors.New("sensitive native detail")
	}
	if h.mismatch {
		return make([]byte, 32), nil
	}
	return bytes.Clone(h.key), nil
}

func TestTeamVaultUnlockAndRenewal(t *testing.T) {
	v, host := new(TeamSecretVault), new(testTeamKeyStore)
	dir := t.TempDir()
	body := []byte("temporary test value")
	if err := v.Unlock(t.Context(), dir, host, false); !errors.Is(err, ErrTeamKeyInvalid) {
		t.Fatal(err)
	}
	host.mismatch = true
	if err := v.Unlock(t.Context(), dir, host, true); !errors.Is(err, ErrTeamKeyInvalid) || v.Ready() {
		t.Fatal("accepted failed readback")
	}
	if _, err := os.Stat(filepath.Join(dir, teamKeyFile)); !os.IsNotExist(err) {
		t.Fatal("published unverified key")
	}
	host.mismatch = false
	if err := v.Unlock(t.Context(), dir, host, true); err != nil {
		t.Fatal(err)
	}
	fp, _ := v.ValueFingerprint(body, false)
	session, _ := v.ValueFingerprint(body, true)
	if fp == "" || fp == session {
		t.Fatal("missing separate session fingerprint key")
	}
	host.denied = true
	if err := v.Unlock(t.Context(), dir, host, true); !errors.Is(err, ErrTeamKeyLocked) || strings.Contains(err.Error(), "sensitive") || v.Ready() {
		t.Fatal("denied key not locked")
	}
	if _, err := v.ValueFingerprint(body, false); err == nil {
		t.Fatal("retained credential key after denial")
	}
	v.Close()
	host.denied = false
	if err := v.Unlock(t.Context(), dir, host, false); err != nil {
		t.Fatal(err)
	}
	next, _ := v.ValueFingerprint(body, false)
	fresh, _ := v.ValueFingerprint(body, true)
	if next != fp || fresh == session {
		t.Fatal("wrong key lifetime")
	}
}

func TestTeamVaultNeverRegeneratesOrFollowsKeyLinks(t *testing.T) {
	v, host := new(TeamSecretVault), new(testTeamKeyStore)
	dir := t.TempDir()
	path := filepath.Join(dir, teamKeyFile)
	if err := os.WriteFile(filepath.Join(dir, "tp-"+strings.Repeat("a", 32)), []byte("protected"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.Unlock(t.Context(), dir, host, true); !errors.Is(err, ErrTeamKeyInvalid) || len(host.key) != 0 {
		t.Fatal("overwrote a lost key")
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), path); err == nil {
		if err := v.Unlock(t.Context(), dir, host, true); !errors.Is(err, ErrTeamKeyInvalid) || len(host.key) != 0 {
			t.Fatal("accepted key symlink")
		}
	}
}

func protectedTestSlots(t *testing.T) TeamSecretSlots {
	t.Helper()
	s := TeamSecretSlots{Dir: t.TempDir(), Vault: new(TeamSecretVault)}
	if err := s.Vault.Unlock(t.Context(), s.Dir, new(testTeamKeyStore), true); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTeamSlotProtectionRestartTamperingAndNoPlaintextFallback(t *testing.T) {
	s := TeamSecretSlots{Dir: t.TempDir(), Vault: new(TeamSecretVault)}
	host := new(testTeamKeyStore)
	value := strings.Repeat("a-secret", 2048)
	if _, err := s.Save(t.Context(), value); !errors.Is(err, ErrTeamKeyLocked) {
		t.Fatal("no automatic plaintext fallback allowed")
	}
	if err := s.Vault.Unlock(t.Context(), s.Dir, host, true); err != nil {
		t.Fatal(err)
	}
	id, err := s.Save(t.Context(), value)
	if err != nil || TeamSecretStorage(id) != TeamSecretProtected {
		t.Fatal("protected write failed", err)
	}
	path := filepath.Join(s.Dir, id)
	body, err := os.ReadFile(path)
	if err != nil || bytes.Contains(body, []byte("a-secret")) {
		t.Fatal("plaintext in file")
	}
	s.Vault.Close()
	if _, err = s.Read(id); !errors.Is(err, ErrTeamKeyLocked) {
		t.Fatal("closed session still reads")
	}
	if err = s.Vault.Unlock(t.Context(), s.Dir, host, false); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Read(id); err != nil || got != value {
		t.Fatal("restart failed")
	}
	other := "tp-" + strings.Repeat("f", 32)
	if err = os.WriteFile(filepath.Join(s.Dir, other), body, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(other); !errors.Is(err, ErrTeamKeyInvalid) {
		t.Fatal("protected file was transferable between slots")
	}
	body[0] ^= 1
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(id); !errors.Is(err, ErrTeamKeyInvalid) {
		t.Fatal("accepted corrupt ciphertext")
	}
}

func TestTeamSessionSecretNoValueFileAndNoReuseAfterClose(t *testing.T) {
	s := TeamSecretSlots{Dir: t.TempDir(), Vault: new(TeamSecretVault)}
	dir := t.TempDir()
	id, err := s.SaveTemporaryWithIntent(t.Context(), "memory-only-secret", dir)
	if err != nil || TeamSecretStorage(id) != TeamSecretTemporary {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(s.Dir); len(entries) != 0 {
		t.Fatal("temporary secret wrote a credential file")
	}
	if err = s.RecoverPending(t.Context(), dir, map[string]bool{id: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Read(id); err != nil || got != "memory-only-secret" {
		t.Fatal("missing temporary value")
	}
	s.Vault.Close()
	if _, err = s.Read(id); !errors.Is(err, ErrTeamSessionExpired) {
		t.Fatal("retained after close")
	}
	abandoned, err := s.SaveTemporaryWithIntent(t.Context(), "abandoned-secret", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecoverPending(t.Context(), dir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Read(abandoned); !errors.Is(err, ErrTeamSessionExpired) {
		t.Fatal("kept abandoned secret")
	}
}
