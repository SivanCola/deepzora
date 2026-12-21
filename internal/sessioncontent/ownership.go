package sessioncontent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SivanCola/deepzora/internal/identitylock"
)

const ownersDir = ".owners-v1"

type objectOwner struct {
	dir  string
	info os.FileInfo
}

// NewShared ties publications to a physical session. A staged attachment
// or an accepted event can exist before any durable message references it.
func NewShared(root, sessionDir string) *Store {
	info, _ := os.Lstat(sessionDir)
	return &Store{root: root, owner: &objectOwner{dir: sessionDir, info: info}}
}

func ownerKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (s *Store) access(ctx context.Context, mode identitylock.Mode) (func(), error) {
	info, err := os.Lstat(s.root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("session content: invalid object root")
	}
	path := filepath.Join(s.root, ".ownership.lock")
	if lock, err := os.Lstat(path); err == nil && !lock.Mode().IsRegular() {
		return nil, errors.New("session content: unsafe publication lock")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return identitylock.AcquireMode(ctx, path, mode)
}

// BeginFork holds one publication lock until the new manifest is visible.
// Use the returned store only until release. A nested read lock in Put
// could deadlock if a retiring owner is waiting for an exclusive lock.
func BeginFork(ctx context.Context, root string) (*Store, func(), error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, nil, err
	}
	s := &Store{root: root, inFork: true}
	release, err := s.access(ctx, identitylock.ModeShared)
	if err != nil {
		return nil, nil, err
	}
	return s, release, nil
}

func (s *Store) beginPublication(ctx context.Context, digest string) (func(), error) {
	release, err := s.access(ctx, identitylock.ModeShared)
	if err != nil {
		return nil, err
	}
	if s.owner == nil && s.staging == nil {
		return release, nil
	}
	if err = s.retain(ctx, digest); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// Retain verifies an existing attachment and claims it for an incoming
// message before the message is committed. Retirement may not interleave
// the check and the claim.
func (s *Store) Retain(ctx context.Context, ref Ref) error {
	if s == nil || s.owner == nil && s.staging == nil {
		return s.Verify(ctx, ref)
	}
	release, err := s.access(ctx, identitylock.ModeShared)
	if err != nil {
		return err
	}
	defer release()
	digest, err := s.verifiedDigest(ctx, ref)
	if err != nil {
		return err
	}
	return s.retain(ctx, digest)
}

func (s *Store) retain(ctx context.Context, digest string) error {
	if s.staging != nil {
		return s.staging.acquire(ctx, s.root, digest)
	}
	owner := s.owner
	now, err := os.Lstat(owner.dir)
	if err != nil {
		return err
	}
	if owner.info == nil || !now.IsDir() || !os.SameFile(owner.info, now) {
		return errors.New("session content: stale owner")
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := openClaimDirectory(root, ownerKey(filepath.Base(owner.dir)))
	if err != nil {
		return err
	}
	defer dir.Close()
	return mark(dir, digest)
}

// RememberExisting backfills the candidate set before a pre-marker session
// is removed. Rebuilt message bodies need not have been materialized.
func (s *Store) RememberExisting(ctx context.Context, id string, digests map[string]struct{}) error {
	if len(digests) == 0 {
		return nil
	}
	release, err := s.access(ctx, identitylock.ModeShared)
	if err != nil {
		return err
	}
	defer release()
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	var markers *os.Root
	for digest := range digests {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := validateRef(Ref{Digest: digest}); err != nil {
			continue
		}
		if _, err := root.Lstat(s.objectRelativePath(digest)); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if markers == nil {
			markers, err = openClaimDirectory(root, ownerKey(id))
			if err != nil {
				return err
			}
			defer markers.Close()
		}
		if err := mark(markers, digest); err != nil {
			return err
		}
	}
	return nil
}

func openClaimDirectory(root *os.Root, owner string) (*os.Root, error) {
	if err := root.Mkdir(ownersDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	owners, err := openContentDirectory(root, ownersDir)
	if err != nil {
		return nil, err
	}
	defer owners.Close()
	if err := owners.Mkdir(owner, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return openContentDirectory(owners, owner)
}

// Repeated publications of identical bytes acquire the same empty marker.
func mark(dir *os.Root, digest string) error {
	if err := validateRef(Ref{Digest: digest}); err != nil {
		return err
	}
	f, err := dir.OpenFile(digest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		info, e := dir.Lstat(digest)
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() != 0 {
			return fmt.Errorf("session content: invalid marker for %s", digest)
		}
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}
