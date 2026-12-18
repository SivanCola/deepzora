package historycatalog

import (
	"context"
	"encoding/json"

	"github.com/SivanCola/deepzora/internal/sqlitepurge"
)

// Purge removes the source immediately instead of waiting out the missing-file
// grace period. Serialize with indexers to fence an already running read.
func (c *Catalog) Purge(ctx context.Context, path string) error {
	c.indexMu.Lock()
	defer c.indexMu.Unlock()
	if err := c.compactLegacy(ctx); err != nil {
		return err
	}
	return c.purge(ctx, path)
}

func (c *Catalog) compactLegacy(ctx context.Context) error {
	return sqlitepurge.CompactLegacy(ctx, c.db, func() error {
		_, err := c.db.ExecContext(ctx, `INSERT INTO history_fts(history_fts) VALUES('optimize')`)
		return err
	})
}

func (c *Catalog) purge(ctx context.Context, path string) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = sqlitepurge.Enable(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM history_fts WHERE rowid IN (SELECT id FROM history_documents WHERE source_path=?)`, path); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM history_sources WHERE path=?`, path)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	var revision uint64
	if changed != 0 {
		// contentless_delete marks postings dead. Merge the FTS segments before
		// completing a permanent purge so deleted words do not remain on disk.
		if _, err = tx.ExecContext(ctx, `INSERT INTO history_fts(history_fts) VALUES('optimize')`); err != nil {
			return err
		}
		if revision, err = bump(ctx, tx); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if changed != 0 {
		c.publish(revision, nil, "purge")
	}
	return sqlitepurge.Checkpoint(ctx, c.db)
}

// PreparePurgeRecovery compacts previously retired terms and checks exact
// paths, including sources hidden during the missing-file grace period.
func (c *Catalog) PreparePurgeRecovery(ctx context.Context, paths []string) ([]string, error) {
	c.indexMu.Lock()
	defer c.indexMu.Unlock()
	if err := c.compactLegacy(ctx); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, err
	}
	rows, err := c.db.QueryContext(ctx, `SELECT path FROM history_sources WHERE path IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		found = append(found, path)
	}
	return found, rows.Err()
}
