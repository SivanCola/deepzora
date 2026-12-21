package sessioncontent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/SivanCola/deepzora/internal/identitylock"
)

const stagingDir = ".staged-v1"

// Before the first turn there may be no durable session to own an original.
// Advisory leases survive controller switches only for as long as that
// staging owner exists. A process exit releases them without a stale timeout.
type draftLeases struct {
	mu      sync.Mutex
	release map[string]func()
}

func NewStaging(root string) *Store {
	return &Store{root: root, staging: &draftLeases{release: make(map[string]func())}}
}

func (s *Store) IsStaging() bool { return s != nil && s.staging != nil }

// AdoptStaged binds the original bytes of a first prompt to the new
// session before the controller can drop its temporary leases. Failed
// publication leaves the previous controller's leases intact.
func (s *Store) AdoptStaged(ctx context.Context, source *Store) error {
	if !source.IsStaging() {
		return nil
	}
	source.staging.mu.Lock()
	digests := make([]string, 0, len(source.staging.release))
	for digest := range source.staging.release {
		digests = append(digests, digest)
	}
	source.staging.mu.Unlock()
	if len(digests) == 0 {
		return nil
	}
	if s == nil || s.owner == nil || s.root != source.root {
		return errors.New("session content: first prompt changed content root")
	}
	release, err := s.access(ctx, identitylock.ModeShared)
	if err != nil {
		return err
	}
	defer release()
	for _, digest := range digests {
		if err := s.retain(ctx, digest); err != nil {
			return err
		}
	}
	return nil
}

// A lease is always a single file named by the exact content digest.
// Reject malformed input before taking the basename or creating the directory.
func stagingLeaseName(digest string) (string, error) {
	if err := validateRef(Ref{Digest: digest}); err != nil {
		return "", err
	}
	return filepath.Base(digest), nil
}

func (d *draftLeases) acquire(ctx context.Context, root, digest string) error {
	name, err := stagingLeaseName(digest)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.release == nil {
		return errors.New("session content: staging closed")
	}
	if d.release[digest] != nil {
		return nil
	}
	dir := filepath.Join(root, stagingDir)
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("session content: invalid staging directory")
	}
	path := filepath.Join(dir, name)
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Size() != 0) {
		return errors.New("session content: invalid staging lease")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	release, err := identitylock.AcquireMode(ctx, path, identitylock.ModeShared)
	if err != nil {
		return err
	}
	d.release[digest] = release
	return nil
}

func (s *Store) CloseStaging() {
	if s == nil || s.staging == nil {
		return
	}
	d := s.staging
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, release := range d.release {
		release()
	}
	d.release = nil
}

// Called only under the exclusive publication lock. Keep a marker on the
// deleted owner for each temporary lease, so a future receipt replay can
// finish cleanup even if no session was ever created for this draft.
func (s *Store) deferStaged(root *os.Root, candidates map[string]struct{}) (map[string]bool, error) {
	dir, err := openContentDirectory(root, stagingDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	held := map[string]bool{}
	for digest := range candidates {
		name, err := stagingLeaseName(digest)
		if err != nil {
			return nil, err
		}
		info, err := dir.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() != 0 {
			return nil, errors.New("session content: invalid staging lease")
		}
		release, err := identitylock.TryAcquire(filepath.Join(s.root, stagingDir, name))
		if errors.Is(err, identitylock.ErrHeld) {
			held[digest] = true
			delete(candidates, digest)
			continue
		}
		if err != nil {
			return nil, err
		}
		release()
		if err := dir.Remove(name); err != nil {
			return nil, err
		}
	}
	return held, nil
}
