package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

type TeamGroupDraft struct {
	RequestID string   `json:"requestId"`
	Text      string   `json:"text"`
	Mentions  []string `json:"mentions"`
	Everyone  bool     `json:"everyone"`
}

type TeamGroupDraftView struct {
	Revision uint64         `json:"revision"`
	Draft    TeamGroupDraft `json:"draft"`
}

type SaveTeamGroupDraftRequest struct {
	GroupID          string         `json:"groupId"`
	ExpectedRevision uint64         `json:"expectedRevision"`
	Draft            TeamGroupDraft `json:"draft"`
}

type TeamGroupDraftResult struct {
	Outcome string             `json:"outcome"`
	Reason  string             `json:"reason,omitempty"`
	View    TeamGroupDraftView `json:"view"`
}

func groupDraftView(saved teamroster.GroupPreferences) (TeamGroupDraftView, error) {
	view := TeamGroupDraftView{Revision: saved.DraftRevision, Draft: TeamGroupDraft{Mentions: []string{}}}
	if saved.DraftJSON != "" {
		if err := json.Unmarshal([]byte(saved.DraftJSON), &view.Draft); err != nil {
			return view, err
		}
	}
	return view, nil
}

func (a *App) ReadTeamGroupDraft(groupID string) (TeamGroupDraftView, error) {
	if err := a.requireTeamModule(); err != nil {
		return TeamGroupDraftView{}, err
	}
	saved, err := desktopTeamStore().GroupPreferences(groupID)
	if err != nil {
		return TeamGroupDraftView{}, err
	}
	return groupDraftView(saved)
}

func (a *App) SaveTeamGroupDraft(req SaveTeamGroupDraftRequest) (TeamGroupDraftResult, error) {
	if err := a.requireTeamModule(); err != nil {
		return TeamGroupDraftResult{Outcome: "rejected"}, err
	}
	if len(req.Draft.Text) > 128*1024 || len(req.Draft.Mentions) > teamroster.MaxMembers {
		return TeamGroupDraftResult{Outcome: "rejected", Reason: "invalid"}, nil
	}
	var saved teamroster.GroupPreferences
	err := a.withTeamWriter(func(ctx context.Context, _ *team.Service) error {
		r, err := desktopTeamStore().Load()
		if err != nil {
			return err
		}
		if _, ok := r.Group(req.GroupID); !ok {
			return teamroster.ErrUnknownGroup
		}
		draft := req.Draft
		draft.Mentions = append([]string{}, draft.Mentions...)
		if slices.Contains(draft.Mentions, "") {
			return teamroster.ErrInvalid
		}
		body, err := json.Marshal(draft)
		if err != nil {
			return err
		}
		saved, err = desktopTeamStore().UpdateGroupPreferences(ctx, req.GroupID, func(current *teamroster.GroupPreferences) error {
			if current.DraftRevision != req.ExpectedRevision {
				if current.DraftRevision == req.ExpectedRevision+1 && current.DraftJSON == string(body) {
					return nil
				}
				return teamroster.ErrConflict
			}
			current.DraftJSON, current.DraftRevision = string(body), current.DraftRevision+1
			return nil
		})
		return err
	})
	if err != nil {
		return TeamGroupDraftResult{Outcome: "rejected", Reason: teamMutationReason(err)}, nil
	}
	view, err := groupDraftView(saved)
	return TeamGroupDraftResult{Outcome: "applied", View: view}, err
}

type TeamGroupStatus struct {
	GroupID      string   `json:"groupId"`
	LastSequence int64    `json:"lastSequence"`
	ReadSequence int64    `json:"readSequence"`
	Unread       int      `json:"unread"`
	Speaking     string   `json:"speaking,omitempty"`
	Queued       []string `json:"queued,omitempty"`
	Working      []string `json:"working,omitempty"`
	Parked       []string `json:"parked,omitempty"`
}

func teamGroupStatus(store teamroster.Store, id string) (TeamGroupStatus, error) {
	status := TeamGroupStatus{GroupID: id}
	round, err := store.Round(id)
	if err != nil {
		return status, err
	}
	if round.Speaking != nil {
		status.Speaking = round.Speaking.Member
	}
	status.Working = round.Working
	for _, slot := range round.Queue {
		status.Queued = append(status.Queued, slot.Member)
	}
	for _, slot := range round.Parked {
		status.Parked = append(status.Parked, slot.Member)
	}
	prefs, err := store.GroupPreferences(id)
	if err != nil {
		return status, err
	}
	stats, err := store.GroupReadStats(id, prefs.ReadSequence, prefs.ReadDigest)
	if err != nil {
		return status, err
	}
	status.LastSequence, status.Unread = stats.LastSequence, int(stats.TotalAgentCount)
	if stats.Valid {
		status.ReadSequence, status.Unread = stats.ReadSequence, int(stats.Unread)
	}
	return status, nil
}

var errTeamReadUnchanged = errors.New("group read position already reached")
var errTeamHistoryStale = errors.New("stale_cursor")

// MarkTeamGroupRead binds the watermark to the history snapshot actually
// presented. A late acknowledgement cannot mark a replacement log as read.
func (a *App) MarkTeamGroupRead(groupID, snapshotID string, sequence int64) error {
	if err := a.requireTeamModule(); err != nil {
		return err
	}
	a.teamState.preferencesMu.Lock()
	defer a.teamState.preferencesMu.Unlock()
	a.teamState.historyMu.Lock()
	snapshot, ok := a.teamState.history[snapshotID]
	a.teamState.historyMu.Unlock()
	if !ok || snapshot.group != groupID || sequence < 0 || sequence > snapshot.max {
		return errTeamHistoryStale
	}
	return a.withTeamWriter(func(ctx context.Context, _ *team.Service) error {
		store := desktopTeamStore()
		throughDigest, err := store.PrefixDigest(groupID, sequence)
		if err != nil {
			return errTeamHistoryStale
		}
		_, err = store.UpdateGroupPreferences(ctx, groupID, func(current *teamroster.GroupPreferences) error {
			unchanged := false
			if current.ReadSequence >= sequence {
				stats, err := store.GroupReadStats(groupID, current.ReadSequence, current.ReadDigest)
				if err != nil {
					return err
				}
				unchanged = stats.Valid
			}
			// Revalidate after reading the target digest, inside the preference lock.
			if !snapshot.matches(store) {
				return errTeamHistoryStale
			}
			if unchanged {
				return errTeamReadUnchanged
			}
			current.ReadSequence, current.ReadDigest = sequence, throughDigest
			return nil
		})
		if errors.Is(err, errTeamReadUnchanged) {
			return nil
		}
		if err == nil {
			a.emitTeamChanged()
		}
		return err
	})
}
