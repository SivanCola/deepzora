package teamroster

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func legacyGroupDigest(t *testing.T, lines []GroupLine, through int64) string {
	t.Helper()
	h := sha256.New()
	for _, line := range lines {
		if line.Seq > through {
			continue
		}
		encoded, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = h.Write(encoded)
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func legacyGroupReadStats(t *testing.T, lines []GroupLine, readSequence int64, readDigest string) GroupReadStats {
	t.Helper()
	h := sha256.New()
	stats := GroupReadStats{}
	valid := readSequence == 0
	var unread int64
	for _, line := range lines {
		stats.LastSequence = line.Seq
		if line.Seq <= readSequence {
			encoded, err := json.Marshal(line)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = h.Write(encoded)
			_, _ = h.Write([]byte{'\n'})
		}
		if line.Seq == readSequence {
			valid = hex.EncodeToString(h.Sum(nil)) == readDigest
		}
		if line.From != ByUser {
			stats.TotalAgentCount++
			if line.Seq > readSequence {
				unread++
			}
		}
	}
	stats.Unread = stats.TotalAgentCount
	if valid {
		stats.Valid, stats.ReadSequence, stats.Unread = true, readSequence, unread
	}
	return stats
}

func rawGroupLines(t *testing.T, store Store, group string) []GroupLine {
	t.Helper()
	path, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	out := []GroupLine{}
	if err := readLines(path, func(line GroupLine) { out = append(out, line) }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGroupLogIndexMatchesLegacyPagingCountsAndDigests(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	const count = 600
	agent := newAgentID()
	for i := 1; i <= count; i++ {
		line := GroupLine{
			From: agent, Kind: LinePost, Text: fmt.Sprintf("row-%04d", i),
		}
		if i%5 == 0 {
			line.From = ByUser
		}
		if i%11 == 0 {
			line.Kind, line.Text, line.Event = LineEvent, "", EventWorking
		}
		if line.Kind == LinePost && i%97 == 0 {
			line.Source, line.RequestID, line.RequestDigest = "scheduler", fmt.Sprintf("sched-%06d", i), "scheduled-digest"
		}
		if line.Kind == LinePost && i%89 == 0 {
			line.RequestID, line.RequestDigest = fmt.Sprintf("human-%06d", i), "human-digest"
		}
		if _, err := store.AppendLine(context.Background(), group, line); err != nil {
			t.Fatal(err)
		}
	}
	logPath, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	indexBytes, err := os.ReadFile(filepath.Join(filepath.Dir(logPath), groupLogIndexFile))
	if err != nil {
		t.Fatal(err)
	}
	index, err := decodeGroupLogIndex(indexBytes, group)
	if err != nil || len(index.Segments) < 2 || index.LineCount != count {
		t.Fatalf("index = %d segments, %d lines, %v", len(index.Segments), index.LineCount, err)
	}
	lines := rawGroupLines(t, store, group)
	if len(lines) != count {
		t.Fatalf("raw lines = %d", len(lines))
	}
	for _, through := range []int64{0, 1, 17, 255, 256, 257, 512, 599, 600} {
		got, err := store.PrefixDigest(group, through)
		if err != nil || got != legacyGroupDigest(t, lines, through) {
			t.Fatalf("digest through %d = %s, %v; want %s", through, got, err, legacyGroupDigest(t, lines, through))
		}
	}
	for _, readSequence := range []int64{0, 1, 17, 255, 256, 257, 512, 600, 601} {
		digest := legacyGroupDigest(t, lines, readSequence)
		got, err := store.GroupReadStats(group, readSequence, digest)
		want := legacyGroupReadStats(t, lines, readSequence, digest)
		if err != nil || got != want {
			t.Fatalf("read stats at %d = %+v, %v; want %+v", readSequence, got, err, want)
		}
	}
	for _, readSequence := range []int64{1, 17, 256, 600} {
		got, err := store.GroupReadStats(group, readSequence, "different-digest")
		want := legacyGroupReadStats(t, lines, readSequence, "different-digest")
		if err != nil || got != want || got.Valid {
			t.Fatalf("stale watermark at %d = %+v, %v; want %+v", readSequence, got, err, want)
		}
	}
	for _, window := range []struct {
		after, through int64
		limit          int
	}{
		{0, 600, 32}, {17, 600, 32}, {256, 400, 32}, {599, 600, 32}, {0, 0, 32},
	} {
		got, err := store.LinesAfterThrough(group, window.after, window.through, window.limit)
		want := []GroupLine{}
		for _, line := range lines {
			if line.Seq > window.after && line.Seq <= window.through && (window.limit <= 0 || len(want) < window.limit) {
				want = append(want, line)
			}
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("after-through %+v = %d lines, %v; want %d", window, len(got), err, len(want))
		}
	}
	for _, window := range []struct {
		before, through int64
		limit           int
	}{
		{0, 600, 32}, {601, 600, 32}, {257, 600, 32}, {257, 200, 32}, {17, 600, 32},
	} {
		got, err := store.LinesBeforeThrough(group, window.before, window.through, window.limit)
		want := []GroupLine{}
		for _, line := range lines {
			if line.Seq > window.through || (window.before > 0 && line.Seq >= window.before) {
				continue
			}
			want = append(want, line)
			if window.limit > 0 && len(want) > window.limit {
				want = append([]GroupLine(nil), want[len(want)-window.limit:]...)
			}
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("before-through %+v = %d lines, %v; want %d", window, len(got), err, len(want))
		}
	}
	request, found, err := store.RequestLine(group, "sched-000097")
	if err != nil || !found || request.Seq != 97 {
		t.Fatalf("request lookup = %+v %v %v", request, found, err)
	}
	delivery, found, err := store.ScheduledPost(group, "sched-000097")
	if err != nil || !found || delivery.Seq != 97 || delivery.Kind != LinePost || delivery.Source != "scheduler" {
		t.Fatalf("scheduled lookup = %+v %v %v", delivery, found, err)
	}
	if _, found, err := store.ScheduledPost(group, "human-000089"); err != nil || found {
		t.Fatalf("human request resolved as a scheduled delivery: %v %v", found, err)
	}
}

func TestGroupLogIndexRebuildsOnCorruptionReplacementAndTornTail(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	ctx := context.Background()
	for i := 1; i <= 300; i++ {
		if _, err := store.AppendLine(ctx, group, post(ByUser, fmt.Sprintf("row-%04d", i))); err != nil {
			t.Fatal(err)
		}
	}
	logPath, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(filepath.Dir(logPath), groupLogIndexFile)
	rawIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeCorruption, err := store.PrefixDigest(group, 300)
	if err != nil {
		t.Fatal(err)
	}
	rawIndex[len(rawIndex)/2] ^= 0xff
	if err := os.WriteFile(indexPath, rawIndex, 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := store.Lines(group, 0, 0)
	if err != nil || len(lines) != 300 {
		t.Fatalf("lines after index corruption = %d, %v", len(lines), err)
	}
	rebuilt, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeGroupLogIndex(rebuilt, group); err != nil {
		t.Fatalf("index did not rebuild: %v", err)
	}
	if afterRebuild, err := store.PrefixDigest(group, 300); err != nil || afterRebuild != beforeCorruption {
		t.Fatalf("rebuild changed digest: %s, %v; want %s", afterRebuild, err, beforeCorruption)
	}

	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"seq":301,"from":"user","kind":"po`); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	lines, err = store.Lines(group, 0, 0)
	if err != nil || len(lines) != 300 {
		t.Fatalf("torn tail became visible: %d lines, %v", len(lines), err)
	}
	next, err := store.AppendLine(ctx, group, post(ByUser, "recovered"))
	if err != nil || next.Seq != 301 || next.Text != "recovered" {
		t.Fatalf("append after torn tail = %+v, %v", next, err)
	}
	all, err := store.Lines(group, 0, 0)
	if err != nil || len(all) != 301 || all[300].Seq != 301 || all[300].Text != "recovered" {
		t.Fatalf("lines after recovery = %d, %v", len(all), err)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	oldDigest, err := store.PrefixDigest(group, 100)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(data, []byte("row-0100"), []byte("row-XXXX"), 1)
	if len(changed) != len(data) || bytes.Equal(changed, data) {
		t.Fatal("fixture replacement failed")
	}
	if err := os.WriteFile(logPath, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	newDigest, err := store.PrefixDigest(group, 100)
	if err != nil || newDigest == oldDigest {
		t.Fatalf("in-place edit kept digest %s: %v", newDigest, err)
	}
	lines = rawGroupLines(t, store, group)
	if newDigest != legacyGroupDigest(t, lines, 100) {
		t.Fatalf("rebuilt digest after edit = %s, want %s", newDigest, legacyGroupDigest(t, lines, 100))
	}
	stats, err := store.GroupReadStats(group, 100, oldDigest)
	if err != nil || stats.Valid || stats.ReadSequence != 0 || stats.Unread != stats.TotalAgentCount {
		t.Fatalf("old watermark survived rewrite: %+v %v", stats, err)
	}

	replacement := filepath.Join(filepath.Dir(logPath), "replacement.jsonl")
	if err := os.WriteFile(replacement, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, logPath); err != nil {
		t.Fatal(err)
	}
	if got, err := store.LastSequence(group); err != nil || got != 301 {
		t.Fatalf("replacement last sequence = %d, %v", got, err)
	}
	if got, err := store.PrefixDigest(group, 100); err != nil || got != newDigest {
		t.Fatalf("replacement digest = %s, %v", got, err)
	}

	file, err = os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("{bad}\n"); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if _, err := store.Lines(group, 0, 0); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt complete line = %v, want ErrCorrupt", err)
	}
}

func TestGroupLogIndexAppendDeduplicatesRequestsAtomically(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	ctx := context.Background()
	first, created, err := store.AppendLineOnce(ctx, group, GroupLine{
		From: ByUser, Kind: LinePost, Text: "first", RequestID: "request-12345678", RequestDigest: "digest-a",
	})
	if err != nil || !created || first.Seq != 1 {
		t.Fatalf("first append = %+v, created=%v, %v", first, created, err)
	}
	retry, created, err := store.AppendLineOnce(ctx, group, GroupLine{
		From: ByUser, Kind: LinePost, Text: "different local text", RequestID: "request-12345678", RequestDigest: "digest-a",
	})
	if err != nil || created || retry.Seq != first.Seq || retry.Text != first.Text {
		t.Fatalf("same request retry = %+v, created=%v, %v", retry, created, err)
	}
	if _, err := store.AppendLine(ctx, group, GroupLine{
		From: ByUser, Kind: LinePost, Text: "changed", RequestID: "request-12345678", RequestDigest: "digest-b",
	}); !errors.Is(err, ErrRequestReused) {
		t.Fatalf("reused request with different digest = %v", err)
	}
	if lines, err := store.Lines(group, 0, 0); err != nil || len(lines) != 1 {
		t.Fatalf("lines after dedupe = %d, %v", len(lines), err)
	}

	scheduled, err := store.AppendLine(ctx, group, GroupLine{
		From: ByUser, Kind: LinePost, Text: "scheduled", Source: "scheduler",
		RequestID: "scheduled-12345678", RequestDigest: "scheduled-digest",
	})
	if err != nil || scheduled.Seq != 2 {
		t.Fatalf("scheduled append = %+v, %v", scheduled, err)
	}
	if got, found, err := store.ScheduledPost(group, "scheduled-12345678"); err != nil || !found || got.Seq != scheduled.Seq {
		t.Fatalf("scheduled post = %+v %v %v", got, found, err)
	}

	concurrentGroup := newGroupID()
	const writers = 12
	type appendResult struct {
		line    GroupLine
		created bool
	}
	results := make(chan appendResult, writers)
	errs := make(chan error, writers)
	var wait sync.WaitGroup
	for range writers {
		wait.Go(func() {
			line, created, err := store.AppendLineOnce(ctx, concurrentGroup, GroupLine{
				From: ByUser, Kind: LinePost, Text: "shared", RequestID: "concurrent-12345678", RequestDigest: "concurrent-digest",
			})
			if err != nil {
				errs <- err
				return
			}
			results <- appendResult{line: line, created: created}
		})
	}
	wait.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	sequence := int64(0)
	createdCount := 0
	for result := range results {
		if result.created {
			createdCount++
		}
		if sequence == 0 {
			sequence = result.line.Seq
		} else if result.line.Seq != sequence {
			t.Fatalf("concurrent retries returned sequences %d and %d", sequence, result.line.Seq)
		}
	}
	if createdCount != 1 {
		t.Fatalf("concurrent request created %d lines, want 1", createdCount)
	}
	shared, err := store.Lines(concurrentGroup, 0, 0)
	if err != nil || len(shared) != 1 || shared[0].Seq != 1 {
		t.Fatalf("concurrent request wrote %d lines: %v", len(shared), err)
	}
}

func TestGroupLogIndexFallsBackForNonContiguousLegacyLogs(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	dir, err := store.groupDir(group)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lines := []GroupLine{
		{Seq: 1, From: ByUser, Kind: LinePost, Text: "one"},
		{Seq: 3, From: newAgentID(), Kind: LinePost, Text: "three"},
	}
	var content bytes.Buffer
	for _, line := range lines {
		encoded, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		content.Write(encoded)
		content.WriteByte('\n')
	}
	path := filepath.Join(dir, GroupLogFile)
	if err := os.WriteFile(path, content.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := store.Lines(group, 0, 0)
	if err != nil || !reflect.DeepEqual(got, lines) {
		t.Fatalf("fallback lines = %+v, %v", got, err)
	}
	wantDigest := legacyGroupDigest(t, lines, 2)
	if digest, err := store.PrefixDigest(group, 2); err != nil || digest != wantDigest {
		t.Fatalf("fallback digest = %s, %v; want %s", digest, err, wantDigest)
	}
	stats, err := store.GroupReadStats(group, 1, legacyGroupDigest(t, lines, 1))
	if err != nil || stats != legacyGroupReadStats(t, lines, 1, legacyGroupDigest(t, lines, 1)) {
		t.Fatalf("fallback stats = %+v, %v", stats, err)
	}
	last, err := store.AppendLine(context.Background(), group, post(ByUser, "four"))
	if err != nil || last.Seq != 4 {
		t.Fatalf("fallback append = %+v, %v", last, err)
	}
	if _, err := os.Stat(filepath.Join(dir, groupLogIndexFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("non-contiguous log unexpectedly created an index: %v", err)
	}
	for _, through := range []int64{-1, 5} {
		if _, err := store.PrefixDigest(group, through); err == nil {
			t.Fatalf("non-contiguous prefix digest accepted out-of-range sequence %d", through)
		}
	}
}

func TestGroupLogIndexMissingAndEmptyLogs(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	lines, err := store.Lines(group, 0, 0)
	if err != nil || lines == nil || len(lines) != 0 {
		t.Fatalf("missing lines = %#v, %v", lines, err)
	}
	if last, err := store.LastSequence(group); err != nil || last != 0 {
		t.Fatalf("missing last sequence = %d, %v", last, err)
	}
	emptyDigest := legacyGroupDigest(t, nil, 0)
	if digest, err := store.PrefixDigest(group, 0); err != nil || digest != emptyDigest {
		t.Fatalf("empty digest = %s, %v; want %s", digest, err, emptyDigest)
	}
	stats, err := store.GroupReadStats(group, 0, "")
	if err != nil || !stats.Valid || stats.LastSequence != 0 || stats.Unread != 0 {
		t.Fatalf("empty stats = %+v, %v", stats, err)
	}
	if _, found, err := store.RequestLine(group, "missing-request"); err != nil || found {
		t.Fatalf("missing request = %v, %v", found, err)
	}
	if _, found, err := store.ScheduledPost(group, "missing-request"); err != nil || found {
		t.Fatalf("missing scheduled post = %v, %v", found, err)
	}
	dir, err := store.groupDir(group)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, groupLogIndexFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only empty lookup created an index: %v", err)
	}
	first, err := store.AppendLine(t.Context(), group, post(ByUser, "first"))
	if err != nil || first.Seq != 1 {
		t.Fatalf("first append = %+v, %v", first, err)
	}
}

func TestGroupLogIndexBuildsFromExistingJSONLAndValidatesLegacyWatermarks(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	dir, err := store.groupDir(group)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var fixture bytes.Buffer
	var expected []GroupLine
	for i := 1; i <= 300; i++ {
		line := GroupLine{
			Seq: int64(i), From: ByUser, Kind: LinePost, Text: fmt.Sprintf("legacy-%04d", i),
		}
		if i%3 == 0 {
			line.From = newAgentID()
		}
		if i == 123 {
			line.Source, line.RequestID = "scheduler", "legacy-scheduled-123"
		}
		encoded, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		fixture.Write(encoded)
		fixture.WriteByte('\n')
		expected = append(expected, line)
	}
	path := filepath.Join(dir, GroupLogFile)
	if err := os.WriteFile(path, fixture.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, groupLogIndexFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture unexpectedly had an index: %v", err)
	}
	digest := legacyGroupDigest(t, expected, 123)
	stats, err := store.GroupReadStats(group, 123, digest)
	want := legacyGroupReadStats(t, expected, 123, digest)
	if err != nil || stats != want || !stats.Valid {
		t.Fatalf("legacy watermark stats = %+v, %v; want %+v", stats, err, want)
	}
	if _, err := os.Stat(filepath.Join(dir, groupLogIndexFile)); err != nil {
		t.Fatalf("existing JSONL did not gain a rebuilt index: %v", err)
	}
	if line, found, err := store.ScheduledPost(group, "legacy-scheduled-123"); err != nil || !found || line.Seq != 123 {
		t.Fatalf("scheduled lookup in rebuilt index = %+v %v %v", line, found, err)
	}
	page, err := store.LinesBeforeThrough(group, 0, 300, 32)
	if err != nil || len(page) != 32 || page[0].Seq != 269 || page[31].Seq != 300 {
		t.Fatalf("rebuilt page = %d lines, %v", len(page), err)
	}
}

func TestGroupLogIndexReadsWithoutLockAndRejectsCursorOverflow(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	for i := 1; i <= 40; i++ {
		if _, err := store.AppendLine(t.Context(), group, post(ByUser, fmt.Sprintf("row-%02d", i))); err != nil {
			t.Fatal(err)
		}
	}
	path, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(filepath.Dir(path), groupLogIndexFile)
	if err := os.Remove(indexPath); err != nil {
		t.Fatal(err)
	}
	lockPath := path + ".lock"
	if err := os.Remove(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(lockPath, 0o700); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(lockPath) }()

	page, err := store.LinesBeforeThrough(group, 0, 40, 32)
	if err != nil || len(page) != 32 || page[0].Seq != 9 || page[31].Seq != 40 {
		t.Fatalf("unlocked history page = %d lines, %v", len(page), err)
	}
	digest, err := store.PrefixDigest(group, 40)
	if err != nil || digest != legacyGroupDigest(t, rawGroupLines(t, store, group), 40) {
		t.Fatalf("unlocked prefix digest = %q, %v", digest, err)
	}
	stats, err := store.GroupReadStats(group, 0, "")
	if err != nil || !stats.Valid || stats.TotalAgentCount != 0 {
		t.Fatalf("unlocked read stats = %+v, %v", stats, err)
	}
	if _, err := os.Stat(indexPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read without lock persisted an index: %v", err)
	}
	if after, err := store.LinesAfterThrough(group, math.MaxInt64, 40, 32); err != nil || len(after) != 0 {
		t.Fatalf("maximum cursor returned %d lines, %v", len(after), err)
	}
}

func TestGroupLogIndexFallsBackForOversizedRequestIDs(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	requestID := strings.Repeat("r", groupIndexMaxRequestBytes+1)
	first, created, err := store.AppendLineOnce(t.Context(), group, GroupLine{
		From: ByUser, Kind: LinePost, Text: "first", RequestID: requestID, RequestDigest: "long-digest",
	})
	if err != nil || !created || first.Seq != 1 {
		t.Fatalf("oversized request append = %+v, created=%v, %v", first, created, err)
	}
	retry, created, err := store.AppendLineOnce(t.Context(), group, GroupLine{
		From: ByUser, Kind: LinePost, Text: "retry", RequestID: requestID, RequestDigest: "long-digest",
	})
	if err != nil || created || retry.Seq != 1 || retry.Text != "first" {
		t.Fatalf("oversized request retry = %+v, created=%v, %v", retry, created, err)
	}
	if found, ok, err := store.RequestLine(group, requestID); err != nil || !ok || found.Seq != 1 {
		t.Fatalf("oversized request lookup = %+v, %v, %v", found, ok, err)
	}
	path, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), groupLogIndexFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversized request created an undecodable index: %v", err)
	}
}

func TestGroupLogIndexContainsNoMessageFragments(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	path, _ := store.GroupLogPath(group)
	for i := range 16 {
		if _, err := store.AppendLine(t.Context(), group, post(ByUser, strings.Repeat("x", i)+"private-suffix")); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(filepath.Dir(path), groupLogIndexFile))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("private-suffix")) {
			t.Fatal("index contains plaintext from the message")
		}
	}
}

func TestGroupLogStaleIndexCannotTruncateNewLines(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	path, _ := store.GroupLogPath(group)
	if _, err := store.AppendLine(t.Context(), group, post(ByUser, "first")); err != nil {
		t.Fatal(err)
	}
	idx, _, err := store.loadGroupLogIndex(group)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendLine(t.Context(), group, post(ByUser, "second")); err != nil {
		t.Fatal(err)
	}
	if _, err := writeIndexedGroupLine(path, idx, []byte(`{"seq":2}`)); err == nil {
		t.Error("stale index allowed append")
	}
	if got := rawGroupLines(t, store, group); len(got) != 2 || got[1].Text != "second" {
		t.Fatal("stale index truncated a complete line")
	}
}

func TestGroupLogIndexReplaysCanonicalJSONAfterInvalidUTF8(t *testing.T) {
	store, group := Store{Dir: t.TempDir()}, newGroupID()
	if _, err := store.AppendLine(t.Context(), group, post(ByUser, "partial byte \xff")); err != nil {
		t.Fatal(err)
	}
	lines := rawGroupLines(t, store, group)
	if digest, err := store.PrefixDigest(group, 1); err != nil || digest != legacyGroupDigest(t, lines, 1) {
		t.Errorf("index digest diverged from persisted JSON: %v", err)
	}
	if _, err := store.AppendLine(t.Context(), group, post(ByUser, "after")); err != nil {
		t.Fatal(err)
	}
}
