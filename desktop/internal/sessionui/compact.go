package sessionui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/SivanCola/deepzora/internal/sqlitepurge"
)

const (
	acceptedReceiptCompactionMarker = "accepted-receipts-v1"
	receiptCompactionBatchSize      = 32
)

// CompactAcceptedReceipts replaces accepted submission payloads with their
// dedupe identity while leaving pending, unknown and unrelated records intact.
// The pass is idempotent, does not change application revisions, and records a
// maintenance marker only after every updated page has crossed a checkpoint.
func (s *Store) CompactAcceptedReceipts(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	if err := s.open(); err != nil {
		return 0, err
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS storage_maintenance (name TEXT PRIMARY KEY)`); err != nil {
		return 0, err
	}
	var done bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM storage_maintenance WHERE name=?)`, acceptedReceiptCompactionMarker).Scan(&done); err != nil {
		return 0, err
	}
	if done {
		return 0, nil
	}

	compacted := 0
	incomplete := false
	lastKey := ""
	for {
		if err := ctx.Err(); err != nil {
			return compacted, err
		}
		result, err := s.compactReceiptBatch(ctx, lastKey)
		if err != nil {
			return compacted, err
		}
		compacted += result.changed
		incomplete = incomplete || result.skipped
		if result.count < receiptCompactionBatchSize {
			break
		}
		lastKey = result.lastKey
		// Give foreground draft operations a chance between maintenance batches.
		s.mu.Unlock()
		s.mu.Lock()
		if s.closed {
			return compacted, errors.New("session UI store is closed")
		}
	}
	if err := sqlitepurge.Checkpoint(ctx, s.db); err != nil {
		return compacted, err
	}
	if incomplete {
		return compacted, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return compacted, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO storage_maintenance(name) VALUES (?)`, acceptedReceiptCompactionMarker); err != nil {
		return compacted, err
	}
	if err := tx.Commit(); err != nil {
		return compacted, err
	}
	return compacted, nil
}

type receiptBatchResult struct {
	lastKey        string
	count, changed int
	skipped        bool
}

// The caller holds Store.mu. Count only committed changes. Revision and payload
// must both match in case another process removed and recreated the same key.
func (s *Store) compactReceiptBatch(ctx context.Context, after string) (receiptBatchResult, error) {
	var result receiptBatchResult
	rows, err := s.db.QueryContext(ctx, `SELECT key,revision,payload FROM records WHERE kind='submission' AND key>? ORDER BY key LIMIT ?`, after, receiptCompactionBatchSize)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	type update struct {
		key                   string
		revision              int64
		original, replacement []byte
	}
	var batch []update
	for rows.Next() {
		var item update
		if err := rows.Scan(&item.key, &item.revision, &item.original); err != nil {
			return result, err
		}
		result.count++
		result.lastKey = item.key
		if replacement, changed := compactAcceptedReceiptPayload(item.original); changed {
			item.replacement = replacement
			batch = append(batch, item)
		}
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if err := rows.Close(); err != nil {
		return result, err
	}
	if len(batch) == 0 {
		return result, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := sqlitepurge.Enable(ctx, tx); err != nil {
		return result, err
	}
	for _, item := range batch {
		row, err := tx.ExecContext(ctx, `UPDATE records SET payload=? WHERE kind='submission' AND key=? AND revision=? AND CAST(payload AS BLOB)=?`, item.replacement, item.key, item.revision, item.original)
		if err != nil {
			return result, err
		}
		affected, err := row.RowsAffected()
		if err != nil {
			return result, err
		}
		result.changed += int(affected)
		result.skipped = result.skipped || affected == 0
	}
	return result, tx.Commit()
}

func compactAcceptedReceiptPayload(payload []byte) ([]byte, bool) {
	var record map[string]json.RawMessage
	if err := json.Unmarshal(payload, &record); err != nil || record == nil {
		return nil, false
	}
	var phase string
	if raw, ok := record["submissionPhase"]; !ok || json.Unmarshal(raw, &phase) != nil || phase != "accepted" {
		return nil, false
	}
	changed := false
	if _, ok := record["submissionRequest"]; ok {
		delete(record, "submissionRequest")
		changed = true
	}
	if !bytes.Equal(bytes.TrimSpace(record["contentJson"]), []byte(`"{}"`)) {
		record["contentJson"] = json.RawMessage(`"{}"`)
		changed = true
	}
	if !changed {
		return nil, false
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return nil, false
	}
	return encoded, true
}
