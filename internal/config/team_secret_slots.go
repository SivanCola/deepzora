package config

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SivanCola/deepzora/internal/fileutil"
)

var teamSecretSlotName = regexp.MustCompile(`^t[spm]-[0-9a-f]{32}$`)

const (
	TeamSecretProtected = "system"
	TeamSecretTemporary = "session"
	TeamSecretLegacy    = "legacy"
	teamSecretLimit     = 16 << 10
)

// Different namespaces make legacy plaintext read-only. Older clients reject
// new IDs instead of interpreting ciphertext as a working credential.
func TeamSecretStorage(slot string) string {
	if !teamSecretSlotName.MatchString(slot) {
		return ""
	}
	switch slot[:3] {
	case "tp-":
		return TeamSecretProtected
	case "tm-":
		return TeamSecretTemporary
	default:
		return TeamSecretLegacy
	}
}

type TeamSecretSlots struct {
	Dir   string
	Vault *TeamSecretVault
}

func DefaultTeamSecretSlots() TeamSecretSlots {
	return TeamSecretSlots{Dir: filepath.Join(filepath.Dir(UserCredentialsPath()), "team-secret-slots")}
}

func (s TeamSecretSlots) Save(ctx context.Context, value string) (string, error) {
	return s.save(ctx, value, "", false)
}

func (s TeamSecretSlots) SaveWithIntent(ctx context.Context, value, intentDir string) (string, error) {
	if intentDir == "" {
		return "", errors.New("Team secret intent directory required")
	}
	return s.save(ctx, value, intentDir, false)
}

// SaveTemporaryWithIntent journals the ID before publication. Only an explicit temporary
// choice may bypass system protection, and then no value bytes go to disk.
func (s TeamSecretSlots) SaveTemporaryWithIntent(ctx context.Context, value, intentDir string) (string, error) {
	if intentDir == "" {
		return "", errors.New("Team secret intent directory required")
	}
	return s.save(ctx, value, intentDir, true)
}

func (s TeamSecretSlots) save(ctx context.Context, value, intentDir string, temporary bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.Dir == "" || len(value) < 4 || len(value) > teamSecretLimit || strings.ContainsRune(value, 0) {
		return "", errors.New("invalid Team secret slot value")
	}
	if s.Vault == nil || (!temporary && !s.Vault.Ready()) {
		return "", ErrTeamKeyLocked
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	prefix := "tp-"
	if temporary {
		prefix = "tm-"
	}
	slot := prefix + hex.EncodeToString(id[:])
	if intentDir != "" {
		if err := os.MkdirAll(intentDir, 0700); err != nil {
			return "", err
		}
		if err := fileutil.SyncParentDir(intentDir); err != nil {
			return "", err
		}
		path := filepath.Join(intentDir, slot)
		if err := fileutil.AtomicWriteFileStrict(path, []byte("1\n"), 0600); err != nil {
			return "", err
		}
		if err := fileutil.SyncParentDir(path); err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if temporary {
		s.Vault.saveTemporary(slot, value)
		return slot, nil
	}
	sealed, err := s.Vault.encrypt(slot, value)
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.Dir, slot)
	if fileutil.AtomicWriteFileStrict(path, sealed, 0600) != nil || fileutil.SyncParentDir(path) != nil {
		return "", ErrTeamKeyInvalid
	}
	stored, err := s.Read(slot)
	if err != nil || !hmac.Equal([]byte(value), []byte(stored)) {
		return "", ErrTeamKeyInvalid
	}
	return slot, nil
}

func (s TeamSecretSlots) Read(slot string) (string, error) {
	kind := TeamSecretStorage(slot)
	if s.Dir == "" || kind == "" {
		return "", errors.New("invalid Team secret slot reference")
	}
	if kind == TeamSecretTemporary {
		return s.Vault.readTemporary(slot)
	}
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return "", errors.New("Team secret storage unavailable")
	}
	defer root.Close()
	info, err := root.Lstat(slot)
	if err != nil || !info.Mode().IsRegular() || info.Size() > teamSecretLimit+28 {
		return "", errors.New("Team secret slot unavailable")
	}
	body, err := root.ReadFile(slot)
	if err != nil {
		return "", errors.New("Team secret slot unavailable")
	}
	if kind == TeamSecretProtected {
		return s.Vault.decrypt(slot, body)
	}
	if len(body) < 4 || len(body) > teamSecretLimit {
		return "", errors.New("Team secret slot invalid")
	}
	return string(body), nil
}

// Remove only accepts slot IDs. Missing files are idempotent for crash recovery.
func (s TeamSecretSlots) Remove(slot string) error {
	kind := TeamSecretStorage(slot)
	if s.Dir == "" || kind == "" {
		return errors.New("invalid Team secret slot reference")
	}
	if kind == TeamSecretTemporary {
		s.Vault.removeTemporary(slot)
		return nil
	}
	root, err := os.OpenRoot(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("Team secret cleanup unavailable")
	}
	defer root.Close()
	info, err := root.Lstat(slot)
	if errors.Is(err, os.ErrNotExist) {
		return fileutil.SyncParentDir(filepath.Join(s.Dir, slot))
	}
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("Team secret cleanup requires a regular slot")
	}
	if err := root.Remove(slot); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("Team secret cleanup failed; it will retry while Desktop is open")
	}
	return fileutil.SyncParentDir(filepath.Join(s.Dir, slot))
}
