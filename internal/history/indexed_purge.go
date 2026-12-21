package history

import (
	"context"
	"errors"
	"os"

	"github.com/SivanCola/deepzora/internal/historycatalog"
)

// PurgeSharedSource serializes removal with explicit rebuilds. The host
// has already retired the source, so a later scan cannot re-index it.
func PurgeSharedSource(ctx context.Context, path string) error {
	return processHistoryCatalog.withExistingCatalog(ctx, func(c *historycatalog.Catalog) error {
		return c.Purge(ctx, path)
	})
}

// Startup recovery may run before the asynchronous catalog has opened.
// Never create a search database solely to purge an unindexed session.
func (m *indexedCatalogManager) withExistingCatalog(ctx context.Context, run func(*historycatalog.Catalog) error) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	if m.catalog == nil && len(m.opening) == 0 {
		path := historycatalog.DefaultPath()
		if path == "" {
			m.mu.Unlock()
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			m.mu.Unlock()
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.Mode().IsRegular() {
			m.mu.Unlock()
			return errors.New("history: unsafe index path")
		}
		m.startOpenLocked()
	}
	var opening chan struct{}
	for _, done := range m.opening {
		opening = done
		break
	}
	m.mu.Unlock()
	if opening != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-opening:
		}
	}
	c := m.get()
	if c == nil {
		return errors.New("history: index unavailable for purge")
	}
	return run(c)
}

// IndexedSharedSources filters a set of confirmed deletion receipts without
// starting an indexer for a profile that has never used search.
func IndexedSharedSources(ctx context.Context, paths []string) ([]string, error) {
	var found []string
	err := processHistoryCatalog.withExistingCatalog(ctx, func(c *historycatalog.Catalog) error {
		var err error
		found, err = c.PreparePurgeRecovery(ctx, paths)
		return err
	})
	return found, err
}
