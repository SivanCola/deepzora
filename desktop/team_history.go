package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

// LocateTeamDeliveryForTab never searches message text or another member's
// session. For a reused schedule ID, only the occurrence shown to the user
// may resolve. A pending inbox item has no history message yet.
func (a *App) LocateTeamDeliveryForTab(tabID, kind, id, occurrence string) (session.MessageLocation, error) {
	missing := session.MessageLocation{Status: "not_found"}
	if err := a.requireTeamModule(); err != nil {
		return missing, err
	}
	seat := a.TeamSecretSeatForTab(tabID)
	if seat.AgentID == "" || seat.GroupID != "" || id == "" {
		return missing, nil
	}
	var since int64
	switch kind {
	case "request", "reply":
	case "schedule":
		book, err := desktopTeamStore().ScheduleBook()
		if err != nil {
			return missing, err
		}
		for _, sc := range book.Schedules {
			if sc.ID == id && sc.Agent == seat.AgentID && sc.LastOutcome == "delivered" &&
				occurrence != "" && sc.LastOccurrence == occurrence && !sc.LastAt.IsZero() {
				since = sc.LastAt.UnixMilli()
				break
			}
		}
		if since == 0 {
			return missing, nil
		}
	default:
		return missing, nil
	}
	query, ref, err := a.canonicalSessionQuery(tabID)
	if err != nil {
		return missing, err
	}
	return query.LocateTeamInput(context.Background(), ref, kind+":"+id, since)
}

const teamHistoryPageSize = 32

type TeamGroupHistoryPage struct {
	Status      string                 `json:"status"`
	Lines       []teamroster.GroupLine `json:"lines"`
	OlderCursor string                 `json:"olderCursor"`
	NewerCursor string                 `json:"newerCursor"`
	Snapshot    string                 `json:"snapshot"`
	MaxSequence int64                  `json:"maxSequence"`
}

type teamGroupSnapshot struct {
	group  string
	max    int64
	digest string
	file   os.FileInfo
	at     time.Time
}

type teamGroupCursor struct {
	Snapshot string `json:"snapshot"`
	Position int64  `json:"position"`
	Newer    bool   `json:"newer"`
}

func groupLogInfo(store teamroster.Store, group string) (os.FileInfo, error) {
	path, err := store.GroupLogPath(group)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

func sameGroupLog(first, second os.FileInfo) bool {
	return first == nil && second == nil || first != nil && second != nil && os.SameFile(first, second)
}

func encodeGroupCursor(id string, position int64, newer bool) string {
	encoded, _ := json.Marshal(teamGroupCursor{Snapshot: id, Position: position, Newer: newer})
	return base64.RawURLEncoding.EncodeToString(encoded)
}

// Group history uses fixed snapshots and a bounded body page. Appends preserve
// cursors; a replacement, unreadable cursor or expired snapshot returns the same
// typed stale_cursor result. The frontend retains at most three adjacent pages.
func (a *App) ReadTeamGroupHistory(groupID, cursor string) (TeamGroupHistoryPage, error) {
	return a.readTeamGroupHistory(groupID, cursor, "")
}

func (a *App) ReadTeamGroupDelivery(groupID, occurrence string) (TeamGroupHistoryPage, error) {
	if occurrence == "" {
		return TeamGroupHistoryPage{Status: "not_found", Lines: []teamroster.GroupLine{}}, nil
	}
	return a.readTeamGroupHistory(groupID, "", occurrence)
}

func (a *App) readTeamGroupHistory(groupID, cursor, occurrence string) (TeamGroupHistoryPage, error) {
	stale := TeamGroupHistoryPage{Status: "stale_cursor", Lines: []teamroster.GroupLine{}}
	if err := a.requireTeamModule(); err != nil {
		return stale, err
	}
	store := desktopTeamStore()
	r, err := store.Load()
	if err != nil {
		return stale, err
	}
	_, exists := r.Group(groupID)
	for _, retired := range r.RetiredGroups {
		exists = exists || retired.ID == groupID
	}
	if !exists {
		return stale, teamroster.ErrUnknownGroup
	}
	var token teamGroupCursor
	var snapshot teamGroupSnapshot
	initial := cursor == ""
	if !initial {
		encoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(encoded) > 1024 || json.Unmarshal(encoded, &token) != nil || token.Position <= 0 {
			return stale, nil
		}
		a.teamState.historyMu.Lock()
		var ok bool
		snapshot, ok = a.teamState.history[token.Snapshot]
		a.teamState.historyMu.Unlock()
		if !ok || token.Position > snapshot.max || snapshot.group != groupID || time.Since(snapshot.at) > 10*time.Minute {
			return stale, nil
		}
	}
	var page TeamGroupHistoryPage
	if initial {
		file, err := groupLogInfo(store, groupID)
		if err != nil {
			return stale, err
		}
		maxSeq, digest, err := store.GroupLogTip(groupID)
		if err != nil {
			return stale, err
		}
		snapshot = teamGroupSnapshot{group: groupID, max: maxSeq, digest: digest, file: file, at: time.Now()}
		page, err = initialTeamGroupPage(store, groupID, occurrence, maxSeq)
		if err != nil {
			return stale, err
		}
	} else {
		if token.Newer {
			page.Lines, err = store.LinesAfterThrough(groupID, token.Position, snapshot.max, teamHistoryPageSize)
		} else {
			page.Lines, err = store.LinesBeforeThrough(groupID, token.Position, snapshot.max, teamHistoryPageSize)
		}
		if err != nil {
			return stale, nil
		}
	}
	if !snapshot.matches(store) {
		return stale, nil
	}
	if page.Status == "not_found" {
		return page, nil
	}
	if initial {
		token.Snapshot = newTabID()
		a.rememberGroupSnapshot(token.Snapshot, snapshot)
	}
	page.Status, page.Snapshot, page.MaxSequence = "ready", token.Snapshot, snapshot.max
	if len(page.Lines) > 0 {
		first, last := page.Lines[0].Seq, page.Lines[len(page.Lines)-1].Seq
		if first > 1 {
			page.OlderCursor = encodeGroupCursor(token.Snapshot, first, false)
		}
		if last < snapshot.max {
			page.NewerCursor = encodeGroupCursor(token.Snapshot, last, true)
		}
	}
	return page, nil
}

func (snapshot teamGroupSnapshot) matches(store teamroster.Store) bool {
	digest, err := store.PrefixDigest(snapshot.group, snapshot.max)
	if err != nil || digest != snapshot.digest {
		return false
	}
	after, err := groupLogInfo(store, snapshot.group)
	return err == nil && sameGroupLog(snapshot.file, after)
}

func initialTeamGroupPage(store teamroster.Store, groupID, occurrence string, maxSeq int64) (TeamGroupHistoryPage, error) {
	if occurrence == "" {
		lines, err := store.LinesBeforeThrough(groupID, 0, maxSeq, teamHistoryPageSize)
		return TeamGroupHistoryPage{Lines: lines}, err
	}
	matched, found, err := store.ScheduledPost(groupID, occurrence)
	if err != nil {
		return TeamGroupHistoryPage{}, err
	}
	if !found || matched.Seq > maxSeq {
		return TeamGroupHistoryPage{Status: "not_found", Lines: []teamroster.GroupLine{}}, nil
	}
	lines, err := store.LinesAfterThrough(groupID, matched.Seq-1, maxSeq, teamHistoryPageSize)
	return TeamGroupHistoryPage{Lines: lines}, err
}

func (a *App) rememberGroupSnapshot(id string, snapshot teamGroupSnapshot) {
	a.teamState.historyMu.Lock()
	defer a.teamState.historyMu.Unlock()
	if a.teamState.history == nil {
		a.teamState.history = map[string]teamGroupSnapshot{}
	}
	if len(a.teamState.history) >= 64 {
		oldest := ""
		for key, value := range a.teamState.history {
			if oldest == "" || value.at.Before(a.teamState.history[oldest].at) {
				oldest = key
			}
		}
		delete(a.teamState.history, oldest)
	}
	a.teamState.history[id] = snapshot
}
