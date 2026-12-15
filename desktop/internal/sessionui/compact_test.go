package sessionui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactAcceptedReceiptsRemovesPrivatePayloadsAndPreservesRevisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-ui.sqlite")
	store := New(path)
	defer store.Close()
	ctx := t.Context()
	acceptedMarker := "accepted-private-draft-" + strings.Repeat("A", 28<<10)
	pendingMarker := "pending-private-draft-" + strings.Repeat("P", 4096)
	unknownMarker := "unknown-private-draft-" + strings.Repeat("U", 4096)
	receipt := func(phase, marker string) json.RawMessage {
		body, err := json.Marshal(map[string]any{
			"ref":      map[string]string{"hostId": "local", "sessionId": "session"},
			"revision": "5", "contentJson": `{"text":"` + marker + `"}`, "contentVersion": 1,
			"baseline": "baseline-hash", "submissionId": "submission-" + phase,
			"submissionPhase": phase, "submissionRequest": `{"submit":"` + marker + `"}`,
			"submissionFingerprint": "fingerprint-" + phase, "submissionRevision": "5",
		})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	for _, item := range []struct {
		key     string
		payload json.RawMessage
	}{
		{"local:session/accepted", receipt("accepted", acceptedMarker)},
		{"local:session/pending", receipt("pending", pendingMarker)},
		{"local:session/unknown", receipt("unknown", unknownMarker)},
		{"local:session/legacy-scalar", json.RawMessage(`"old receipt body"`)},
	} {
		if _, err := store.Save(ctx, "submission", item.key, "0", item.payload); err != nil {
			t.Fatal(err)
		}
	}
	if !storeContains(path, "accepted-private-draft-") {
		t.Fatal("fixture did not contain the accepted receipt")
	}

	changed, err := store.CompactAcceptedReceipts(ctx)
	if err != nil || changed != 1 {
		t.Fatalf("compaction = %d, %v", changed, err)
	}
	accepted, err := store.Get(ctx, "submission", "local:session/accepted")
	if err != nil || accepted.Revision != "1" {
		t.Fatalf("compacted record = %+v %v", accepted, err)
	}
	if bytes.Contains(accepted.Payload, []byte("accepted-private-draft-")) || bytes.Contains(accepted.Payload, []byte(`"submissionRequest"`)) {
		t.Fatalf("accepted receipt retained draft payload: %s", accepted.Payload)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(accepted.Payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if string(decoded["contentJson"]) != `"{}"` || string(decoded["submissionPhase"]) != `"accepted"` ||
		string(decoded["submissionId"]) != `"submission-accepted"` || string(decoded["submissionFingerprint"]) != `"fingerprint-accepted"` {
		t.Fatalf("compacted identity fields = %s", accepted.Payload)
	}
	for key, marker := range map[string]string{
		"local:session/pending": pendingMarker,
		"local:session/unknown": unknownMarker,
	} {
		record, err := store.Get(ctx, "submission", key)
		if err != nil || !bytes.Contains(record.Payload, []byte(marker)) || !bytes.Contains(record.Payload, []byte(`"submissionRequest"`)) {
			t.Fatalf("unsettled receipt %s changed: %+v %v", key, record, err)
		}
	}
	scalar, err := store.Get(ctx, "submission", "local:session/legacy-scalar")
	if err != nil || string(scalar.Payload) != `"old receipt body"` {
		t.Fatalf("unrelated receipt changed: %+v %v", scalar, err)
	}
	if storeContains(path, "accepted-private-draft-") {
		t.Fatal("accepted payload remained in SQLite storage")
	}
	var markerSet bool
	if err := store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM storage_maintenance WHERE name=?)`, acceptedReceiptCompactionMarker).Scan(&markerSet); err != nil || !markerSet {
		t.Fatalf("maintenance marker = %v, %v", markerSet, err)
	}
	again, err := store.CompactAcceptedReceipts(ctx)
	if err != nil || again != 0 {
		t.Fatalf("repeat compaction = %d, %v", again, err)
	}
}

func storeContains(path, marker string) bool {
	for _, candidate := range []string{path, path + "-wal"} {
		data, err := os.ReadFile(candidate)
		if err == nil && bytes.Contains(data, []byte(marker)) {
			return true
		}
	}
	return false
}

func TestCompactAcceptedReceiptsDoesNotCreateMissingStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.sqlite")
	store := New(path)
	changed, err := store.CompactAcceptedReceipts(t.Context())
	if err != nil || changed != 0 {
		t.Fatalf("missing store compaction = %d, %v", changed, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("compaction created a missing store: %v", err)
	}
}

func TestCompactionRetriesOnlyUncommittedBatches(t *testing.T) {
	ctx := t.Context()
	store := New(filepath.Join(t.TempDir(), "receipts.sqlite"))
	defer store.Close()
	for i := range receiptCompactionBatchSize + 2 {
		if _, err := store.Save(ctx, "submission", fmt.Sprintf("local/s%03d", i), "0", []byte(`{"submissionPhase":"accepted","contentJson":"body","submissionRequest":"input"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER interrupt BEFORE UPDATE ON records WHEN OLD.key='local/s%03d' BEGIN SELECT RAISE(ABORT,'interrupted'); END`, receiptCompactionBatchSize+1)); err != nil {
		t.Fatal(err)
	}
	if changed, err := store.CompactAcceptedReceipts(ctx); err == nil || changed != receiptCompactionBatchSize {
		t.Errorf("committed %d, want %d and interruption, got %v", changed, receiptCompactionBatchSize, err)
	}
	if _, err := store.db.ExecContext(ctx, "DROP TRIGGER interrupt"); err != nil {
		t.Fatal(err)
	}
	if changed, err := store.CompactAcceptedReceipts(ctx); err != nil || changed != 2 {
		t.Fatalf("retry: changed %d, %v", changed, err)
	}
}
