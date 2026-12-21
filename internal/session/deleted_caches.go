package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	filelock "github.com/SivanCola/deepzora/internal/identitylock"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
)

// RetirePurgedCaches catches private copies left by prior versions. Missing
// directories alone are never evidence of a deletion. Caller-supplied IDs
// come from completed purge receipts, rechecked under directory ownership.
func (p *FilesystemPersistence) RetirePurgedCaches(ctx context.Context, ids []string, hostCopies map[string]bool, confirm func(string) error) error {
	if len(ids) == 0 {
		return nil
	}
	if confirm == nil || p.Root == "" || p.Root == "." {
		return ErrStaleGeneration
	}
	info, err := os.Lstat(p.Root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("session: unsafe cache root")
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	var joined error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(joined, err)
		}
		if err := p.retirePurgedCache(ctx, root, id, hostCopies[id], confirm); err != nil {
			joined = errors.Join(joined, err)
		}
	}
	return joined
}

func (p *FilesystemPersistence) retirePurgedCache(ctx context.Context, root *os.Root, id string, hostCopy bool, confirm func(string) error) error {
	if err := validateSessionID(id); err != nil {
		return err
	}
	paths := []string{recoveryCacheName, ".query-cache"}
	found := hostCopy
	for _, name := range paths {
		if _, err := root.Lstat(filepath.Join(name, id)); err == nil {
			found = true
			break
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if !found {
		hasClaims, err := sessioncontent.New(filepath.Join(p.Root, ".content-v1")).HasClaims(id)
		if err != nil || !hasClaims {
			return err
		}
	}
	release, err := filelock.TryAcquire(directoryOwnershipPath(filepath.Join(p.Root, id)))
	if err != nil {
		return err
	}
	defer release()
	for _, path := range []string{id, filepath.Join(".purging", id), filepath.Join(".purging", id+".receipt")} {
		if _, err := root.Lstat(path); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if err := confirm(id); err != nil {
		return err
	}
	if err := p.rememberRecentObjects(ctx, root, id); err != nil {
		return err
	}
	if err := p.retireSessionObjects(ctx, id); err != nil {
		return err
	}
	for _, name := range paths {
		if err := removeSessionCache(root, name, id); err != nil {
			return err
		}
	}
	return nil
}
