package sessioncontent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/identitylock"
)

// HasClaims is only a discovery hint. Retire reopens every component and
// validates the complete marker set while holding the publication lock.
func (s *Store) HasClaims(id string) (bool, error) {
	_, err := os.Lstat(filepath.Join(s.root, ownersDir, ownerKey(id)))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Retire considers only digests claimed by the deleted owner. Never infer
// permission to delete unrelated objects from a gap in the session registry.
// A failed check keeps the markers for an idempotent retry.
func (s *Store) Retire(ctx context.Context, id string, protect func(map[string]struct{}) error) error {
	if _, err := os.Lstat(s.root); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	release, err := s.access(ctx, identitylock.ModeExclusive)
	if err != nil {
		return err
	}
	defer release()
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	owners, err := openContentDirectory(root, ownersDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer owners.Close()
	key := ownerKey(id)
	dir, err := openContentDirectory(owners, key)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	held, err := s.sweep(ctx, root, owners, key, dir, protect)
	if err != nil || held {
		return err
	}
	return owners.Remove(key)
}

func (s *Store) sweep(ctx context.Context, root, owners *os.Root, key string, dir *os.Root, protect func(map[string]struct{}) error) (bool, error) {
	defer dir.Close()
	claims, err := readClaims(ctx, dir)
	if err != nil {
		return false, err
	}
	candidates := maps.Clone(claims)
	if err := excludeOtherOwners(ctx, owners, key, candidates); err != nil {
		return false, err
	}
	if len(candidates) > 0 {
		if protect == nil {
			return false, errors.New("session content: missing reference check")
		}
		remaining := maps.Clone(candidates)
		if err := protect(remaining); err != nil {
			return false, err
		}
		// The callback can veto removal, but it cannot grant authority to
		// delete another file or reintroduce a digest shared by other owners.
		for digest := range candidates {
			if _, ok := remaining[digest]; !ok {
				delete(candidates, digest)
			}
		}
	}
	held, err := s.deferStaged(root, candidates)
	if err != nil {
		return false, err
	}
	for digest := range candidates {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if err := s.removePair(root, digest); err != nil {
			return false, err
		}
	}
	// Remove exactly the markers we inspected. An unexpected new file must
	// never be swept away by a recursive directory removal.
	for digest := range claims {
		if !held[digest] {
			if err := dir.Remove(digest); err != nil {
				return false, err
			}
		}
	}
	return len(held) > 0, nil
}

func readClaims(ctx context.Context, dir *os.Root) (map[string]struct{}, error) {
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, err
	}
	claims := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() != 0 || validateRef(Ref{Digest: entry.Name()}) != nil {
			return nil, errors.New("session content: invalid object marker")
		}
		claims[entry.Name()] = struct{}{}
	}
	return claims, nil
}

func excludeOtherOwners(ctx context.Context, owners *os.Root, target string, candidates map[string]struct{}) error {
	entries, err := fs.ReadDir(owners.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if len(candidates) == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Name() == target {
			continue
		}
		if !entry.IsDir() || validateRef(Ref{Digest: entry.Name()}) != nil {
			return errors.New("session content: unrecognized owner directory")
		}
		if err := excludeOwnerClaims(owners, entry.Name(), candidates); err != nil {
			return err
		}
	}
	return nil
}

func excludeOwnerClaims(owners *os.Root, key string, candidates map[string]struct{}) error {
	dir, err := openContentDirectory(owners, key)
	if err != nil {
		return err
	}
	defer dir.Close()
	// A small deletion should not enumerate large unrelated conversations.
	// Another owner's entry can only protect a file, never authorize deletion.
	if len(candidates) <= 8 {
		for digest := range candidates {
			if _, err := dir.Lstat(digest); err == nil {
				delete(candidates, digest)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		delete(candidates, entry.Name())
	}
	return nil
}

func openContentDirectory(parent *os.Root, name string) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("session content: unsafe directory")
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	current, err := dir.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		_ = dir.Close()
		return nil, errors.New("session content: directory changed")
	}
	return dir, nil
}

func (s *Store) removePair(root *os.Root, digest string) error {
	if err := validateRef(Ref{Digest: digest}); err != nil {
		return err
	}
	// These empty locks also disclose the digest. Check them first so a
	// legacy publisher or an unexpected file preserves the entire object.
	object, index := s.objectRelativePath(digest), s.indexRelativePath(digest)
	for _, file := range []string{object + ".publish.lock", index + ".publish.lock", object, index} {
		if err := removeContentFile(root, file); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func removeContentFile(root *os.Root, file string) error {
	parent := root
	for name := range strings.SplitSeq(filepath.Dir(file), string(filepath.Separator)) {
		dir, err := openContentDirectory(parent, name)
		if err != nil {
			return err
		}
		defer dir.Close()
		parent = dir
	}
	name := filepath.Base(file)
	info, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("session content: refusing non-file %q", name)
	}
	if strings.HasSuffix(name, ".publish.lock") {
		if info.Size() != 0 {
			return errors.New("session content: unexpected publication lock data")
		}
		// All current writers wait on the store-wide lock. Probe the old
		// per-file lock as well, and close it before unlinking on Windows.
		release, err := identitylock.TryAcquire(filepath.Join(parent.Name(), name))
		if err != nil {
			return err
		}
		release()
		now, err := parent.Lstat(name)
		if err != nil {
			return err
		}
		if !os.SameFile(info, now) || now.Size() != 0 {
			return errors.New("session content: publication lock changed")
		}
	}
	return parent.Remove(name)
}
