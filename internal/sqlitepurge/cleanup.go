// Package sqlitepurge implements the page and WAL cleanup shared by
// permanent deletion of desktop editor state and local search projections.
package sqlitepurge

import (
	"context"
	"database/sql"
	"errors"
)

// Enable is per connection. Run it inside the same transaction as DELETE.
func Enable(ctx context.Context, tx *sql.Tx) error {
	var enabled int
	if err := tx.QueryRowContext(ctx, "PRAGMA secure_delete=ON").Scan(&enabled); err != nil {
		return err
	}
	if enabled != 1 {
		return errors.New("sqlite: could not enable secure deletion")
	}
	return nil
}

// Checkpoint must run again on retries, even if the DELETE already committed.
// SQLite reports an incomplete checkpoint as a result row, not a SQL error.
func Checkpoint(ctx context.Context, db *sql.DB) error {
	var busy, frames, checkpointed int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed); err != nil {
		return err
	}
	if busy != 0 || frames != checkpointed {
		return errors.New("sqlite: checkpoint still in use, retry purge")
	}
	return nil
}

// MarkClean initializes new databases in the schema creation transaction.
// Keeping the marker separate preserves both databases' v1 reader contracts.
func MarkClean(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS storage_maintenance (name TEXT PRIMARY KEY)`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO storage_maintenance(name) VALUES ('retired-pages-v1')`)
	return err
}

// CompactLegacy reclaims pages freed before secure deletion was enabled.
// A failed or interrupted pass must remain eligible for the next retry.
// Live rows and their application revision numbers are unchanged.
func CompactLegacy(ctx context.Context, db *sql.DB, prepare func() error) error {
	var present bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='storage_maintenance')`).Scan(&present); err != nil {
		return err
	}
	if present {
		var clean bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM storage_maintenance WHERE name='retired-pages-v1')`).Scan(&clean); err != nil {
			return err
		}
		if clean {
			return nil
		}
	}
	if prepare != nil {
		if err := prepare(); err != nil {
			return err
		}
	}
	if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
		return err
	}
	if err := Checkpoint(ctx, db); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := MarkClean(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
