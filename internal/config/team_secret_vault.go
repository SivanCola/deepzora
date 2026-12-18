package config

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SivanCola/deepzora/internal/fileutil"
	"github.com/SivanCola/deepzora/internal/identitylock"
)

const teamKeyFile = "protected-key-v1"

var (
	ErrTeamKeyLocked      = errors.New("Team system storage is unavailable or locked")
	ErrTeamKeyInvalid     = errors.New("Team encrypted storage could not be verified")
	ErrTeamSessionExpired = errors.New("temporary Team secret has expired")
)

// TeamKeyStore protects one random key for the current profile. Only the
// desktop main process implements these calls. User secret values stay in Go.
type TeamKeyStore interface {
	SealTeamKey(context.Context, []byte) ([]byte, error)
	OpenTeamKey(context.Context, []byte) ([]byte, error)
}

// TeamSecretVault lives for one service instance. Masking reads re-open files
// on every snapshot, but never invoke native dialogs from logging or tool I/O.
type TeamSecretVault struct {
	gate        sync.Mutex
	mu          sync.RWMutex
	aead        cipher.AEAD
	fingerprint []byte
	sessionKey  []byte
	session     map[string][]byte
}

func (v *TeamSecretVault) Close() {
	v.gate.Lock()
	defer v.gate.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.resetKey()
	for _, value := range v.session {
		clear(value)
	}
	clear(v.sessionKey)
	v.session, v.sessionKey = nil, nil
}

func (v *TeamSecretVault) resetKey() {
	clear(v.fingerprint)
	v.aead, v.fingerprint = nil, nil
}

func (v *TeamSecretVault) Ready() bool {
	if v == nil {
		return false
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.aead != nil
}

// Unlock verifies the sealed key even if the current process has a cached
// copy. A failed refresh denies new reads. Creation requires the writer lease.
func (v *TeamSecretVault) Unlock(ctx context.Context, dir string, host TeamKeyStore, create bool) (err error) {
	v.gate.Lock()
	defer v.gate.Unlock()
	defer func() {
		if err != nil {
			v.mu.Lock()
			v.resetKey()
			v.mu.Unlock()
		}
	}()
	if dir == "" || host == nil {
		return ErrTeamKeyLocked
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	key, err := loadTeamKey(ctx, dir, host, create)
	if err != nil {
		return err
	}
	defer clear(key)
	if err = ctx.Err(); err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ErrTeamKeyInvalid
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return ErrTeamKeyInvalid
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.resetKey()
	v.aead = gcm
	v.fingerprint = teamMAC(key, []byte("deepzora/team/receipt-key/v1"))
	return nil
}

func loadTeamKey(ctx context.Context, dir string, host TeamKeyStore, create bool) ([]byte, error) {
	if create {
		if os.MkdirAll(dir, 0700) != nil || fileutil.SyncParentDir(dir) != nil {
			return nil, ErrTeamKeyInvalid
		}
		release, err := identitylock.Acquire(ctx, filepath.Join(dir, "protected-key.lock"))
		if err != nil {
			return nil, ErrTeamKeyLocked
		}
		defer release()
	}
	path := filepath.Join(dir, teamKeyFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && create {
		entries, listErr := os.ReadDir(dir)
		if listErr != nil {
			return nil, ErrTeamKeyInvalid
		}
		// Never regenerate over an existing encrypted store, even after key loss.
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "tp-") {
				return nil, ErrTeamKeyInvalid
			}
		}
		return createTeamKey(ctx, path, host)
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 4096 {
		return nil, ErrTeamKeyInvalid
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, ErrTeamKeyInvalid
	}
	return openTeamKey(ctx, host, sealed)
}

func openTeamKey(ctx context.Context, host TeamKeyStore, sealed []byte) ([]byte, error) {
	key, err := host.OpenTeamKey(ctx, sealed)
	if err != nil || len(key) != 32 {
		clear(key)
		return nil, ErrTeamKeyLocked
	}
	return key, nil
}

func createTeamKey(ctx context.Context, path string, host TeamKeyStore) ([]byte, error) {
	key := make([]byte, 32)
	defer clear(key)
	if _, err := rand.Read(key); err != nil {
		return nil, ErrTeamKeyInvalid
	}
	sealed, err := host.SealTeamKey(ctx, key)
	if err != nil || len(sealed) == 0 || len(sealed) > 4096 || bytes.Contains(sealed, key) {
		return nil, ErrTeamKeyLocked
	}
	check, err := openTeamKey(ctx, host, sealed)
	if err != nil {
		return nil, err
	}
	defer clear(check)
	if !hmac.Equal(key, check) {
		return nil, ErrTeamKeyInvalid
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if fileutil.AtomicWriteFileStrict(path, sealed, 0600) != nil || fileutil.SyncParentDir(path) != nil {
		return nil, ErrTeamKeyInvalid
	}
	written, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(sealed, written) {
		return nil, ErrTeamKeyInvalid
	}
	return bytes.Clone(check), nil
}

func teamMAC(key, body []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(body)
	return mac.Sum(nil)
}

// Value-bearing requests never use the on-disk legacy fingerprint key.
func (v *TeamSecretVault) ValueFingerprint(body []byte, temporary bool) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := v.fingerprint
	if temporary {
		if v.sessionKey == nil {
			b := make([]byte, 32)
			if _, err := rand.Read(b); err != nil {
				return "", ErrTeamKeyInvalid
			}
			v.sessionKey = b
		}
		key = v.sessionKey
	}
	if len(key) == 0 {
		return "", ErrTeamKeyLocked
	}
	return hex.EncodeToString(teamMAC(key, body)), nil
}

func (v *TeamSecretVault) encrypt(slot, value string) ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.aead == nil {
		return nil, ErrTeamKeyLocked
	}
	return v.aead.Seal(nil, nil, []byte(value), []byte(slot)), nil
}

func (v *TeamSecretVault) decrypt(slot string, body []byte) (string, error) {
	if v == nil {
		return "", ErrTeamKeyLocked
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.aead == nil {
		return "", ErrTeamKeyLocked
	}
	plain, err := v.aead.Open(nil, nil, body, []byte(slot))
	if err != nil || len(plain) < 4 || len(plain) > teamSecretLimit {
		return "", ErrTeamKeyInvalid
	}
	defer clear(plain)
	return string(plain), nil
}

func (v *TeamSecretVault) saveTemporary(id, value string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.session == nil {
		v.session = make(map[string][]byte)
	}
	v.session[id] = []byte(value)
}

func (v *TeamSecretVault) readTemporary(id string) (string, error) {
	if v != nil {
		v.mu.RLock()
		defer v.mu.RUnlock()
		if value, ok := v.session[id]; ok {
			return string(value), nil
		}
	}
	return "", ErrTeamSessionExpired
}

func (v *TeamSecretVault) removeTemporary(id string) {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	clear(v.session[id])
	delete(v.session, id)
}
