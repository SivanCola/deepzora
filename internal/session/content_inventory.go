package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
)

// A batch purge should not decompress every other conversation once per
// target. Keep only digests and file identities, never message text. The
// cache is optional and bounded even when sessions are added indefinitely.
type sessionObjectCache struct {
	mu    sync.Mutex
	files map[string]sessionObjects
	count int
}

type sessionObjects struct {
	revision [4]summaryFileVersion
	refs     map[string]struct{}
}

func objectRevision(dir string) ([4]summaryFileVersion, bool) {
	var revision [4]summaryFileVersion
	paths := []string{dir, filepath.Join(dir, "manifest.json"), filepath.Join(dir, currentLogName), sessioninbox.SnapshotManifestPath(InboxDirectory(dir))}
	// summaryCatalog is the optional-file witness. Absence must also be
	// rechecked: creating an inbox can introduce the only remaining reference.
	for n, kind := range []int{summaryDirectory, summaryManifest, summaryLog, summaryCatalog} {
		stamp, ok := readSummaryVersion(paths[n], kind)
		if !ok {
			return revision, false
		}
		revision[n] = stamp
	}
	return revision, true
}

func (cache *sessionObjectCache) current(dir string, rev [4]summaryFileVersion) (sessionObjects, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	page, ok := cache.files[dir]
	return page, ok && page.revision == rev
}

func (cache *sessionObjectCache) replace(dir string, page sessionObjects) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.count -= len(cache.files[dir].refs)
	delete(cache.files, dir)
	if page.refs == nil || len(page.refs) > 1<<17 {
		return
	}
	if cache.files == nil || cache.count+len(page.refs) > 1<<17 || len(cache.files) >= 8192 {
		cache.files = make(map[string]sessionObjects)
		cache.count = 0
	}
	cache.files[dir] = page
	cache.count += len(page.refs)
}

func (p *FilesystemPersistence) readObjectInventory(ctx context.Context, id string) (sessionObjects, error) {
	dir := filepath.Join(p.Root, id)
	before, ok := objectRevision(dir)
	if ok {
		if cached, found := p.objectRefs.current(dir, before); found {
			return cached, nil
		}
	}
	page := sessionObjects{revision: before, refs: make(map[string]struct{})}
	if err := p.visitSessionObjects(ctx, dir, filepath.Base(id), func(digest string) { page.refs[digest] = struct{}{} }); err != nil {
		return sessionObjects{}, err
	}
	if after, found := objectRevision(dir); ok && found && before == after {
		p.objectRefs.replace(dir, page)
	}
	return page, nil
}

var errRefreshObjects = errors.New("session: shared references changed during purge")

// The short locked phase identifies the sessions to read. Decode history
// and wait for queue transactions without holding the publication lock.
// Recheck all source identities and other owners' claims before unlinking.
// An unstable or unreadable source leaves the target claims for a retry.
func (p *FilesystemPersistence) retireSessionObjects(ctx context.Context, id string) error {
	p.objectRefs.replace(filepath.Join(p.Root, id), sessionObjects{})
	store := sessioncontent.New(filepath.Join(p.Root, ".content-v1"))
	pages := make(map[string]sessionObjects)
	for range 4 {
		var read []string
		err := store.Retire(ctx, id, func(candidates map[string]struct{}) error {
			return p.checkSurvivors(ctx, id, candidates, pages, &read)
		})
		if !errors.Is(err, errRefreshObjects) {
			return err
		}
		for _, other := range read {
			if err = ctx.Err(); err != nil {
				return err
			}
			page, scanErr := p.readObjectInventory(ctx, other)
			if scanErr != nil {
				return scanErr
			}
			pages[other] = page
		}
	}
	return errRefreshObjects
}

func (p *FilesystemPersistence) checkSurvivors(ctx context.Context, id string, candidates map[string]struct{}, pages map[string]sessionObjects, read *[]string) error {
	sources, err := p.contentSources()
	if err != nil {
		return err
	}
	for _, other := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if other == id {
			return ErrStaleGeneration
		}
		page, ok := pages[other]
		if !ok {
			*read = append(*read, other)
			continue
		}
		dir := filepath.Join(p.Root, other)
		stamp, valid := objectRevision(dir)
		if !valid {
			// Filesystems without a trustworthy change clock cannot use a cache.
			if err := p.visitSessionObjects(ctx, dir, filepath.Base(other), func(digest string) { delete(candidates, digest) }); err != nil {
				return err
			}
		} else if stamp != page.revision {
			*read = append(*read, other)
		} else {
			excludeSharedObjects(candidates, page.refs)
		}
	}
	if len(*read) != 0 {
		return errRefreshObjects
	}
	return nil
}

func excludeSharedObjects(candidates, refs map[string]struct{}) {
	if len(refs) < len(candidates) {
		for digest := range refs {
			delete(candidates, digest)
		}
		return
	}
	for digest := range candidates {
		if _, found := refs[digest]; found {
			delete(candidates, digest)
		}
	}
}

// A direct child catalog has its own event bodies. Its media references
// still participate in its host's reachability check, including children
// whose metadata has not yet been published.
func (p *FilesystemPersistence) contentSources() ([]string, error) {
	var sources []string
	for _, prefix := range []string{"", subagentCatalogDir} {
		scope := filepath.Join(p.Root, prefix)
		info, err := os.Lstat(scope)
		if prefix != "" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("session: redirected session catalog")
		}
		entries, err := os.ReadDir(scope)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return nil, errors.New("session: redirected session directory")
			}
			if !entry.IsDir() {
				continue
			}
			if err := validateSessionID(entry.Name()); err != nil {
				return nil, err
			}
			sources = append(sources, filepath.Join(prefix, entry.Name()))
		}
	}
	return sources, nil
}
