package sessionui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPurgeComposerRemovesOnlyMatchingInputAndReceiptsWhileOpen(t *testing.T) {
	for _, key := range []string{"local:plain", "local:会话％_😀"} {
		t.Run(key, func(t *testing.T) {
			s := New(filepath.Join(t.TempDir(), "inputs.sqlite"))
			defer s.Close()
			ctx := t.Context()
			marker := strings.Repeat("private-draft-value-", 64)
			save := func(key, rev, value string) {
				t.Helper()
				payload, _ := json.Marshal(value)
				_, err := s.Save(ctx, "composer", key, rev, payload, Record{Key: key + "/sent", Payload: payload})
				if err != nil {
					t.Fatal(err)
				}
			}
			save(key, "0", marker+"old")
			save(key+"2", "0", "sibling-value")
			if _, err := s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
				t.Fatal(err)
			}
			save(key, "1", marker+"new")
			for _, kind := range []string{"composer", "submission"} {
				k := key
				if kind == "submission" {
					k += "/pending"
				}
				if _, err := s.db.Exec("INSERT INTO conflicts(kind,key,expected,actual,payload) VALUES(?,?,0,1,?)", kind, k, []byte(marker)); err != nil {
					t.Fatal(err)
				}
			}
			check := func(path string, want bool) {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil && !(os.IsNotExist(err) && !want) {
					t.Fatal(err)
				}
				if bytes.Contains(data, []byte(marker)) != want {
					t.Errorf("marker present in %s, want %v", filepath.Base(path), want)
				}
			}
			check(s.Path(), true)
			check(s.Path()+"-wal", true)
			if err := s.PurgeComposer(ctx, key); err != nil {
				t.Fatal(err)
			}
			check(s.Path(), false)
			check(s.Path()+"-wal", false)
			for _, kind := range []string{"composer", "submission"} {
				suffix := ""
				if kind == "submission" {
					suffix = "/sent"
				}
				r, err := s.Get(ctx, kind, key+suffix)
				if err != nil || r.Revision != "0" {
					t.Errorf("retained %s rev %s: %v", kind, r.Revision, err)
				}
				r, err = s.Get(ctx, kind, key+"2"+suffix)
				if err != nil || string(r.Payload) != "\"sibling-value\"" {
					t.Fatalf("unexpected sibling %s revision %s: %v", kind, r.Revision, err)
				}
			}
			var conflicts int
			if err := s.db.QueryRow("SELECT COUNT(*) FROM conflicts").Scan(&conflicts); err != nil || conflicts != 0 {
				t.Errorf("conflicts=%d err=%v", conflicts, err)
			}
			if err := s.PurgeComposer(ctx, key); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPurgeComposerReportsPinnedLogAndRetries(t *testing.T) {
	ctx := context.Background()
	s := New(filepath.Join(t.TempDir(), "inputs.sqlite"))
	defer s.Close()
	const key = "local:protected"
	if _, err := s.Save(ctx, "composer", key, "0", json.RawMessage(`"private-pinned-text"`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA busy_timeout=20"); err != nil {
		t.Fatal(err)
	}
	peer := New(s.Path())
	defer peer.Close()
	if err := peer.open(); err != nil {
		t.Fatal(err)
	}
	reader, err := peer.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	var revision int
	if err := reader.QueryRow("SELECT revision FROM records LIMIT 1").Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeComposer(ctx, key); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("pinned checkpoint must report pending cleanup: %v", err)
	}
	if err := reader.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeComposer(ctx, key); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{s.Path(), s.Path() + "-wal"} {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("private-pinned-text")) {
			t.Fatalf("retry left marker in %s", filepath.Base(path))
		}
	}
}

func TestPurgeRemovesLegacyFreePagesWithoutChangingOtherRecords(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "legacy.sqlite")
	old := New(file)
	if err := old.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec("PRAGMA secure_delete=OFF"); err != nil {
		t.Fatal(err)
	}
	// Model v0.0.13, including pages with no matching logical row left.
	if _, err := old.db.Exec("DROP TABLE IF EXISTS storage_maintenance"); err != nil {
		t.Fatal(err)
	}
	const marker = "preupgradeeraseddraft"
	data, _ := json.Marshal(strings.Repeat(marker, 11000))
	if _, err := old.Save(ctx, "composer", "local:deleted", "0", data); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Save(ctx, "composer", "local:keep", "0", []byte(`"keep this draft"`)); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec("DELETE FROM records WHERE key='local:deleted'"); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(path string) bool {
		b, e := os.ReadFile(path)
		if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		return bytes.Contains(b, []byte(marker))
	}
	if !read(file) {
		t.Fatal("fixture has no obsolete pages")
	}
	s := New(file)
	defer s.Close()
	if err := s.PurgeComposer(ctx, "local:deleted"); err != nil {
		t.Fatal(err)
	}
	if read(file) || read(file+"-wal") {
		t.Fatal("deleted editor body remained on old SQLite pages")
	}
	keep, err := s.Get(ctx, "composer", "local:keep")
	if err != nil || keep.Revision != "1" || string(keep.Payload) != `"keep this draft"` {
		t.Fatalf("lost sibling: %v", err)
	}
	var one, two int
	if err = s.db.QueryRow("PRAGMA schema_version").Scan(&one); err != nil {
		t.Fatal(err)
	}
	if err = s.PurgeComposer(ctx, "local:deleted"); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow("PRAGMA schema_version").Scan(&two); err != nil || one != two {
		t.Fatal("repeat purge unexpectedly rebuilt SQLite", err)
	}
}
