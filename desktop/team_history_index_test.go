package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/teamroster"
)

func TestTeamGroupHistoryIndexPagesWithoutGapsOrDuplicates(t *testing.T) {
	a, roster, group := teamOrganizationFixture(t)
	store := desktopTeamStore()
	const total = 100
	for i := 1; i <= total; i++ {
		line := teamroster.GroupLine{
			From: roster.Agents[1].ID, Kind: teamroster.LinePost, Text: fmt.Sprintf("row-%04d", i),
		}
		if i%4 == 0 {
			line.From = teamroster.ByUser
		}
		if i%11 == 0 {
			line.Kind, line.Text, line.Event = teamroster.LineEvent, "", teamroster.EventWorking
		}
		if i == 40 {
			line.Source, line.RequestID = "scheduler", "scheduled-occurrence"
		}
		if i == 42 {
			line.RequestID = "human-occurrence"
		}
		if _, err := store.AppendLine(t.Context(), group, line); err != nil {
			t.Fatal(err)
		}
	}

	latest, err := a.ReadTeamGroupHistory(group, "")
	if err != nil || latest.Status != "ready" || latest.MaxSequence != total || len(latest.Lines) != teamHistoryPageSize {
		t.Fatalf("latest page = %+v %v", latest, err)
	}
	snapshot := latest.Snapshot
	seen := map[int64]int{}
	page := latest
	for {
		if page.Status != "ready" || page.Snapshot != snapshot || page.MaxSequence != total {
			t.Fatalf("older page metadata = %+v", page)
		}
		for _, line := range page.Lines {
			seen[line.Seq]++
		}
		if page.OlderCursor == "" {
			break
		}
		page, err = a.ReadTeamGroupHistory(group, page.OlderCursor)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != total {
		t.Fatalf("older paging saw %d sequences, want %d", len(seen), total)
	}
	for seq := int64(1); seq <= total; seq++ {
		if seen[seq] != 1 {
			t.Fatalf("older paging saw sequence %d %d times", seq, seen[seq])
		}
	}
	seen = map[int64]int{}
	for {
		if page.Status != "ready" || page.Snapshot != snapshot || page.MaxSequence != total {
			t.Fatalf("newer page metadata = %+v", page)
		}
		for _, line := range page.Lines {
			seen[line.Seq]++
		}
		if page.NewerCursor == "" {
			break
		}
		page, err = a.ReadTeamGroupHistory(group, page.NewerCursor)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != total {
		t.Fatalf("newer paging saw %d sequences, want %d", len(seen), total)
	}
	for seq := int64(1); seq <= total; seq++ {
		if seen[seq] != 1 {
			t.Fatalf("newer paging saw sequence %d %d times", seq, seen[seq])
		}
	}

	delivery, err := a.ReadTeamGroupDelivery(group, "scheduled-occurrence")
	if err != nil || delivery.Status != "ready" || len(delivery.Lines) != teamHistoryPageSize ||
		delivery.Lines[0].Seq != 40 || delivery.MaxSequence != total {
		t.Fatalf("delivery page = %+v %v", delivery, err)
	}
	deliveryNext, err := a.ReadTeamGroupHistory(group, delivery.NewerCursor)
	if err != nil || deliveryNext.Status != "ready" || len(deliveryNext.Lines) != total-71 ||
		deliveryNext.Lines[0].Seq != 72 || deliveryNext.Lines[len(deliveryNext.Lines)-1].Seq != total {
		t.Fatalf("delivery next page = %+v %v", deliveryNext, err)
	}
	if missing, err := a.ReadTeamGroupDelivery(group, "human-occurrence"); err != nil || missing.Status != "not_found" || len(missing.Lines) != 0 {
		t.Fatalf("human input resolved as delivery: %+v %v", missing, err)
	}

	agentAfter := func(lines []teamroster.GroupLine, after int64) int {
		count := 0
		for _, line := range lines {
			if line.Seq > after && line.From != teamroster.ByUser {
				count++
			}
		}
		return count
	}
	all, err := store.Lines(group, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	status, err := teamGroupStatus(store, group)
	if err != nil || status.ReadSequence != 0 || status.Unread != agentAfter(all, 0) {
		t.Fatalf("initial status = %+v %v", status, err)
	}
	if err := a.MarkTeamGroupRead(group, latest.Snapshot, 50); err != nil {
		t.Fatal(err)
	}
	status, err = teamGroupStatus(store, group)
	if err != nil || status.ReadSequence != 50 || status.Unread != agentAfter(all, 50) {
		t.Fatalf("marked status = %+v %v", status, err)
	}

	path, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(path), "log.index")); err != nil {
		t.Fatal(err)
	}
	status, err = teamGroupStatus(store, group)
	if err != nil || status.ReadSequence != 50 || status.Unread != agentAfter(all, 50) {
		t.Fatalf("status after index rebuild = %+v %v", status, err)
	}
	if err := a.MarkTeamGroupRead(group, latest.Snapshot, 20); err != nil {
		t.Fatal(err)
	}
	if status, err := teamGroupStatus(store, group); err != nil || status.ReadSequence != 50 {
		t.Fatalf("watermark regressed = %+v %v", status, err)
	}

	appended, err := store.AppendLine(t.Context(), group, teamroster.GroupLine{
		From: roster.Agents[1].ID, Kind: teamroster.LinePost, Text: "after snapshot",
	})
	if err != nil || appended.Seq != total+1 {
		t.Fatalf("append after snapshot = %+v %v", appended, err)
	}
	olderStillValid, err := a.ReadTeamGroupHistory(group, latest.OlderCursor)
	if err != nil || olderStillValid.Status != "ready" || olderStillValid.MaxSequence != total ||
		olderStillValid.Lines[len(olderStillValid.Lines)-1].Seq != 68 {
		t.Fatalf("append invalidated fixed snapshot: %+v %v", olderStillValid, err)
	}
	all, err = store.Lines(group, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	status, err = teamGroupStatus(store, group)
	if err != nil || status.LastSequence != total+1 || status.ReadSequence != 50 ||
		status.Unread != agentAfter(all, 50) {
		t.Fatalf("status after append = %+v %v", status, err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replaced := strings.Replace(string(raw), "row-0050", "row-XXXX", 1)
	if err := os.WriteFile(path, []byte(replaced), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.MarkTeamGroupRead(group, latest.Snapshot, 60); !errors.Is(err, errTeamHistoryStale) {
		t.Fatalf("stale snapshot marked replacement as read: %v", err)
	}
	status, err = teamGroupStatus(store, group)
	if err != nil || status.ReadSequence != 0 || status.Unread != agentAfter(all, 0) {
		t.Fatalf("replacement inherited watermark: %+v %v", status, err)
	}
}

func TestTeamGroupHistoryRejectsOutOfRangeCursorsAndReplacedReadAck(t *testing.T) {
	a, roster, group := teamOrganizationFixture(t)
	store := desktopTeamStore()
	if _, err := store.AppendLine(t.Context(), group, teamroster.GroupLine{From: roster.Agents[1].ID, Kind: teamroster.LinePost, Text: "unread"}); err != nil {
		t.Fatal(err)
	}
	page, err := a.ReadTeamGroupHistory(group, "")
	if err != nil || page.Status != "ready" {
		t.Fatalf("page: %+v %v", page, err)
	}
	for _, position := range []int64{0, 2} {
		bad := encodeGroupCursor(page.Snapshot, position, false)
		if got, err := a.ReadTeamGroupHistory(group, bad); err != nil || got.Status != "stale_cursor" {
			t.Fatalf("cursor at %d: %+v %v", position, got, err)
		}
	}
	path, err := store.GroupLogPath(group)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.MarkTeamGroupRead(group, page.Snapshot, 1); !errors.Is(err, errTeamHistoryStale) {
		t.Fatalf("replacement accepted old snapshot: %v", err)
	}
	if got, err := teamGroupStatus(store, group); err != nil || got.Unread != 1 || got.ReadSequence != 0 {
		t.Fatalf("unread after replacement: %+v %v", got, err)
	}
}
