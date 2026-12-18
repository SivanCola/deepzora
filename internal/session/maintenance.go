package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SivanCola/deepzora/internal/fileutil"
	filelock "github.com/SivanCola/deepzora/internal/identitylock"
)

// PurgeWithTombstone keeps directory ownership across writer-lock release and
// rename (required on Windows). The callback durably withdraws the identity.
// The deterministic staging directory makes interrupted removal replayable.
func (p *FilesystemPersistence) PurgeWithTombstone(ctx context.Context, id string, prepare func() error) error {
	return p.purgeWithTombstone(ctx, id, prepare, nil, nil)
}

// PurgeWithTombstone fences delayed catalog jobs and retires the host's
// projections after each source disappears. A failed host cleanup must
// remain replayable while the parent receipt and child metadata still exist.
func (s *Service) PurgeWithTombstone(ctx context.Context, ref SessionRef, prepare func() error, retire func(string) error) error {
	if prepare == nil {
		return errors.New("session: purge requires a tombstone")
	}
	if err := ref.validate(s.hostID); err != nil {
		return err
	}
	filesystem, ok := s.persistence.(*FilesystemPersistence)
	if !ok {
		return errors.New("session: persistence does not support purge")
	}
	return filesystem.purgeWithTombstone(ctx, ref.SessionID, func() error {
		if err := prepare(); err != nil {
			return err
		}
		return s.deleteSubagents(ctx, ref.SessionID, retire)
	}, func(path string) error {
		s.query.retireProjections(ref.SessionID)
		if retire != nil {
			return retire(path)
		}
		return nil
	}, nil)
}

// Direct removal and Desktop have distinct authorities and receipts. Both
// use the same physical cleanup and hold directory ownership until it ends.
type sessionRemoval struct {
	direct     bool
	prepare    func() error
	retire     func(string) error
	checkpoint func(string)
}

func (r sessionRemoval) at(phase string) {
	if r.checkpoint != nil {
		r.checkpoint(phase)
	}
}

func (r sessionRemoval) lock(ctx context.Context, path string) (func(), error) {
	if r.direct {
		return filelock.Acquire(ctx, path)
	}
	return filelock.TryAcquire(path)
}

func (p *FilesystemPersistence) purgeWithTombstone(ctx context.Context, id string, prepare func() error, retire func(string) error, checkpoint func(string)) error {
	if prepare == nil {
		return errors.New("session: purge requires a tombstone")
	}
	return p.removeSession(ctx, id, sessionRemoval{prepare: prepare, retire: retire, checkpoint: checkpoint})
}

func (p *FilesystemPersistence) removeSession(ctx context.Context, id string, op sessionRemoval) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.validateMaintenanceRoots(); err != nil {
		return err
	}
	if err := validateSessionID(id); err != nil {
		return err
	}
	stageName := filepath.Join(".purging", id)
	proof := "deepzora-session-purge-v1\n" + id + "\n"
	if op.direct {
		stageName = filepath.Join(".trash", fmt.Sprintf("delete-%x", sha256.Sum256([]byte(id))))
		proof = "deepzora-session-delete-v1\n" + id + "\n"
	}
	staged := filepath.Join(p.Root, stageName)
	receipt := staged + ".receipt"
	source, err := p.sessionDir(id, false)
	if err != nil {
		return err
	}
	release, err := op.lock(ctx, directoryOwnershipPath(source))
	if err != nil {
		return err
	}
	defer release()
	if err := validatePurgeDirectories(p.Root, source, staged, receipt, proof, op.direct); err != nil {
		return err
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err = root.Lstat(id); err == nil {
		if _, err = root.Lstat(stageName); err == nil {
			return errors.New("session purge staging collision")
		} else if !os.IsNotExist(err) {
			return err
		}
		if err = p.stageRemoval(ctx, op, id, source, receipt, proof); err != nil {
			return err
		}
		op.at("before-rename")
		if err = root.Rename(id, stageName); err != nil {
			return err
		}
		op.at("after-rename")
	} else if !os.IsNotExist(err) {
		return err
	} else if err = p.resumeRemoval(ctx, op, id, staged, receipt); err != nil {
		return err
	}
	if err = root.RemoveAll(stageName); err != nil {
		return err
	}
	op.at("after-content-removal")
	p.metadataReads.forget(id)
	if err = removeSessionCache(root, recoveryCacheName, id); err != nil {
		return err
	}
	op.at("after-recovery-removal")
	var hostErr error
	if op.retire != nil {
		hostErr = op.retire(source)
	}
	queryErr := removeSessionCache(root, ".query-cache", id)
	if op.direct && errors.Is(queryErr, errInvalidSessionCache) {
		// A redirected query cache is advisory and is never followed.
		queryErr = nil
	}
	if err := errors.Join(hostErr, queryErr, p.retireSessionObjects(ctx, id)); err != nil {
		return err
	}
	op.at("after-object-cleanup")
	if err = root.Remove(stageName + ".receipt"); err != nil && !os.IsNotExist(err) {
		return err
	}
	op.at("after-cleanup")
	return nil
}

// Release the inner writer lock before rename, as required on Windows.
func (p *FilesystemPersistence) stageRemoval(ctx context.Context, op sessionRemoval, id, source, receipt, proof string) error {
	release, err := op.lock(ctx, filepath.Join(source, "writer.lock"))
	if err != nil {
		return err
	}
	defer release()
	if err := validateRemovalManifest(source, id, op.direct); err != nil {
		return err
	}
	op.at("before-tombstone")
	if op.prepare != nil {
		if err := op.prepare(); err != nil {
			return err
		}
	}
	op.at("after-tombstone")
	if err := p.rememberSessionObjects(ctx, source, id); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(receipt), 0700); err != nil {
		return err
	}
	if err := fileutil.AtomicCreateFile(receipt, []byte(proof), 0600); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

func validateRemovalManifest(dir, id string, direct bool) error {
	path := filepath.Join(dir, "manifest.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		// Desktop can finish removal of an incomplete directory using its
		// registry tombstone. Direct callers have no such second authority.
		if !direct {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrSessionNotFound, id)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrDamagedStore
	}
	manifest, err := readManifest(path)
	if err != nil {
		return err
	}
	if manifest.SessionID != id {
		return ErrStaleGeneration
	}
	return nil
}

func (p *FilesystemPersistence) resumeRemoval(ctx context.Context, op sessionRemoval, id, staged, receipt string) error {
	_, err := os.Lstat(receipt)
	if os.IsNotExist(err) {
		if op.direct {
			return fmt.Errorf("%w: %s", ErrSessionNotFound, id)
		}
		if _, err := os.Lstat(staged); err == nil {
			return errors.New("unowned session purge staging directory")
		} else if !os.IsNotExist(err) {
			return err
		}
	} else if err != nil {
		return err
	}
	if !op.direct {
		if err := op.prepare(); err != nil {
			return err
		}
	}
	return p.rememberSessionObjects(ctx, staged, id)
}

// AcquireMaintenance excludes an external writer without opening, recovering,
// or changing a cold session. The caller must not already own its runtime.
func (p *FilesystemPersistence) AcquireMaintenance(sessionID string) (func(), error) {
	dir, err := p.sessionDir(sessionID, true)
	if err != nil {
		return nil, err
	}
	release, err := acquireSessionWriter(dir)
	if errors.Is(err, filelock.ErrHeld) {
		return nil, fmt.Errorf("%w", ErrWriterOwned)
	}
	return release, err
}

func validatePurgeDirectories(root, source, staged, receipt, proof string, direct bool) error {
	paths := []string{root, filepath.Dir(staged), staged, source, filepath.Join(root, recoveryCacheName)}
	if !direct {
		paths = append(paths, filepath.Join(root, ".query-cache"))
	}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			return errors.New("unsafe session maintenance directory")
		}
	}
	if info, err := os.Lstat(receipt); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("unsafe session purge receipt")
		}
		body, err := os.ReadFile(receipt)
		if err != nil || string(body) != proof {
			return errors.New("session purge receipt mismatch")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Reject a redirected catalog before opening its ownership lock or
// authorizing a deletion. Child services have an independent storage root.
func (p *FilesystemPersistence) validateMaintenanceRoots() error {
	if p.Root == "" || p.Root == "." {
		return errors.New("session: maintenance requires a storage root")
	}
	for _, name := range []string{"", ".content-v1", subagentCatalogDir} {
		info, err := os.Lstat(filepath.Join(p.Root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("session: unsafe maintenance root")
		}
	}
	return nil
}

var errInvalidSessionCache = errors.New("session: invalid session cache directory")

// The caller holds directory ownership and has validated the session ID.
// Keep a handle on the actual cache directory throughout removal.
func removeSessionCache(root *os.Root, directory, id string) error {
	before, err := root.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return errInvalidSessionCache
	}
	cache, err := root.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer cache.Close()
	current, err := cache.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(before, current) {
		return errors.New("session: cache directory changed")
	}
	return cache.RemoveAll(id)
}
