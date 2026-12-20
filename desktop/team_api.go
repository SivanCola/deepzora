package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

type TeamView struct {
	Roster               TeamRosterView      `json:"roster"`
	Writable             bool                `json:"writable"`
	Seats                []TeamSeatView      `json:"seats"`
	GroupStatus          []TeamGroupStatus   `json:"groupStatus"`
	AgentActivity        []TeamAgentActivity `json:"agentActivity"`
	Exchanges            []TeamExchangeView  `json:"exchanges,omitempty"`
	ExchangesUnavailable bool                `json:"exchangesUnavailable,omitempty"`
}

// The book holds routing and delivery state. Message bodies stay in the
// destination session and request digests never cross the desktop bridge.
type TeamExchangeView struct {
	ID       string    `json:"id"`
	From     string    `json:"from"`
	To       string    `json:"to"`
	Group    string    `json:"group,omitempty"`
	Parent   string    `json:"parent,omitempty"`
	State    string    `json:"state"`
	ReplyTo  string    `json:"replyTo"`
	Returned bool      `json:"returned"`
	At       time.Time `json:"at"`
}

func teamExchangeViews(book []teamroster.Exchange) []TeamExchangeView {
	slices.SortStableFunc(book, func(a, b teamroster.Exchange) int { return b.At.Compare(a.At) })
	var views []TeamExchangeView
	closed := 0
	for _, x := range book {
		if !teamExchangePending(x) {
			closed++
			if closed > 50 {
				continue
			}
		}
		views = append(views, TeamExchangeView{ID: x.ID, From: x.From, To: x.To, Group: x.Group, Parent: x.Parent, State: string(x.State), ReplyTo: string(x.ReplyTo), Returned: x.Returned, At: x.At})
	}
	return views
}

type TeamAgentActivity struct {
	AgentID        string `json:"agentId"`
	SessionID      string `json:"sessionId"`
	ResultSequence uint64 `json:"resultSequence"`
	Ready          bool   `json:"ready"`
}

type TeamSeatView struct {
	AgentID         string         `json:"agentId"`
	GroupID         string         `json:"groupId,omitempty"`
	TabID           string         `json:"tabId"`
	SessionID       string         `json:"sessionId"`
	Generation      uint64         `json:"generation"`
	Work            ActiveWorkView `json:"work"`
	SettingsPending bool           `json:"settingsPending"`
}

type TeamAgentSettings struct {
	Name         string                `json:"name"`
	Role         string                `json:"role"`
	Instructions string                `json:"instructions"`
	Avatar       teamroster.Avatar     `json:"avatar"`
	InitialModel string                `json:"initialModel"`
	Folder       string                `json:"folder"`
	Permission   string                `json:"permission"`
	Main         bool                  `json:"main"`
	Pinned       bool                  `json:"pinned"`
	Hidden       bool                  `json:"hidden"`
	Preset       *TeamPresetDefinition `json:"preset,omitempty"`
}

type SaveTeamAgentRequest struct {
	ID               string            `json:"id"`
	ExpectedRevision uint64            `json:"expectedRevision"`
	RequestID        string            `json:"requestId"`
	PresetID         *string           `json:"presetId,omitempty"`
	Settings         TeamAgentSettings `json:"settings"`
}

type TeamGroupSettings struct {
	Name       string          `json:"name"`
	Notice     string          `json:"notice"`
	Members    []string        `json:"members"`
	Admin      string          `json:"admin"`
	Mode       teamroster.Mode `json:"mode"`
	RelayLimit int             `json:"relayLimit"`
	Folder     string          `json:"folder"`
	Pinned     bool            `json:"pinned"`
	Hidden     bool            `json:"hidden"`
	Archived   bool            `json:"archived"`
}

type SaveTeamGroupRequest struct {
	ID               string            `json:"id"`
	ExpectedRevision uint64            `json:"expectedRevision"`
	RequestID        string            `json:"requestId"`
	Settings         TeamGroupSettings `json:"settings"`
}

type TeamMutationResult struct {
	Outcome  string   `json:"outcome"`
	Reason   string   `json:"reason,omitempty"`
	Message  string   `json:"message,omitempty"`
	TargetID string   `json:"targetId,omitempty"`
	View     TeamView `json:"view"`
}

func (a *App) GetTeam() (TeamView, error) {
	if err := a.requireTeamModule(); err != nil {
		return TeamView{}, err
	}
	r, err := desktopTeamStore().Load()
	if err != nil {
		return TeamView{}, err
	}
	h, err := a.localTeamHost()
	if err != nil {
		return TeamView{}, err
	}
	view := TeamView{Roster: teamRosterView(r), Writable: h.Ready(), Seats: []TeamSeatView{}, GroupStatus: []TeamGroupStatus{}, AgentActivity: []TeamAgentActivity{}}
	if book, err := desktopTeamStore().Exchanges(); err == nil {
		view.Exchanges = teamExchangeViews(book)
	} else {
		view.ExchangesUnavailable = true
	}
	for _, member := range r.Agents {
		id, ok := parseSessionRoute(member.SessionPath)
		if !ok {
			continue
		}
		info, err := a.desktopSessionService("").Query().Stat(a.bootContext(), session.SessionRef{HostID: localDesktopHostID, SessionID: id})
		view.AgentActivity = append(view.AgentActivity, TeamAgentActivity{AgentID: member.ID, SessionID: id, ResultSequence: info.ResultSequence, Ready: err == nil && info.MetadataStatus == session.MetadataReady && info.Error == ""})
	}
	for _, group := range r.Groups {
		status, err := teamGroupStatus(desktopTeamStore(), group.ID)
		if err != nil {
			return TeamView{}, err
		}
		view.GroupStatus = append(view.GroupStatus, status)
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, tab := range a.runtimeTabsLocked() {
		if tab.teamSeat == nil || tab.Ctrl == nil {
			continue
		}
		ref := teamSeatRef(tab.teamSeat)
		pending := false
		if member, ok := r.Agent(ref.Agent); ok {
			if applied, ok := tab.Ctrl.(interface{ TeamPresetFingerprint() string }); ok {
				pending = applied.TeamPresetFingerprint() != savedTeamPresetFingerprint(*member)
			}
		}
		view.Seats = append(view.Seats, TeamSeatView{AgentID: ref.Agent, GroupID: ref.Group, TabID: tab.ID, SessionID: tab.SessionID, Generation: tab.SessionGeneration, Work: activeWorkForController(tab.Ctrl), SettingsPending: pending})
	}
	return view, nil
}

func teamMutationDigest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func teamMutationReason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, teamroster.ErrConflict):
		return "conflict"
	case errors.Is(err, teamroster.ErrReadOnly):
		return "permission_denied"
	case errors.Is(err, teamroster.ErrUnknownAgent), errors.Is(err, teamroster.ErrUnknownGroup), errors.Is(err, teamroster.ErrNotMember):
		return "target_invalid"
	case errors.Is(err, errTeamBusy), errors.Is(err, team.ErrBusy):
		return "busy"
	case errors.Is(err, teamroster.ErrRequestReused):
		return "request_reused"
	case errors.Is(err, teamroster.ErrNameTaken):
		return "name_taken"
	default:
		var field *teamroster.FieldError
		if errors.As(err, &field) || errors.Is(err, teamroster.ErrLastMain) || errors.Is(err, teamroster.ErrAgentCapacity) || errors.Is(err, teamroster.ErrGroupCapacity) || errors.Is(err, teamroster.ErrGroupSize) || errors.Is(err, teamroster.ErrInvalid) || errors.Is(err, agentpreset.ErrNotFound) {
			return "invalid"
		}
		return "storage_failed"
	}
}

var errTeamBusy = errors.New("team target has active work or unconsumed exchanges")

func (a *App) mutateTeam(revision uint64, key string, request any, mutate func(context.Context, *teamroster.Roster) (string, error)) (TeamMutationResult, error) {
	if err := a.requireTeamModule(); err != nil {
		return TeamMutationResult{}, err
	}
	var resultTarget string
	h, err := a.localTeamHost()
	if err != nil {
		return TeamMutationResult{}, err
	}
	if err = h.Claim(a.bootContext()); err == nil {
		err = h.WithWriter(a.bootContext(), func(ctx context.Context, service *team.Service) error {
			return service.Configure(ctx, func() error {
				defer a.lockRuntimeMutation("commit team configuration")()
				_, target, err := desktopTeamStore().Mutate(ctx, revision, key, teamMutationDigest(request), func(r *teamroster.Roster) (string, error) { return mutate(ctx, r) })
				resultTarget = target
				return err
			})
		})
	}
	view, readErr := a.GetTeam()
	if readErr != nil {
		return TeamMutationResult{}, readErr
	}
	result := TeamMutationResult{Outcome: "applied", TargetID: resultTarget, View: view}
	if err != nil {
		result.Outcome = "rejected"
		result.Reason = teamMutationReason(err)
		result.Message = err.Error()
	}
	if err == nil {
		if err := a.reconcileTeamPermissions(); err != nil {
			return result, err
		}
		a.emitTeamChanged()
	}
	return result, nil
}

// SaveTeamAgent accepts user-owned settings only; session bindings, creation
// attribution and source-preset paths are always retained by the host.
func (a *App) SaveTeamAgent(req SaveTeamAgentRequest) (TeamMutationResult, error) {
	return a.mutateTeam(req.ExpectedRevision, req.RequestID, req, func(ctx context.Context, r *teamroster.Roster) (string, error) {
		var member *teamroster.Agent
		if req.ID != "" {
			var ok bool
			member, ok = r.Agent(req.ID)
			if !ok {
				return "", teamroster.ErrUnknownAgent
			}
		} else {
			created := r.AddAgent(teamroster.Agent{CreatedBy: teamroster.ByUser, CreatedAt: time.Now().UTC()})
			member, _ = r.Agent(created.ID)
		}
		settings := req.Settings
		directoryChanged := member.Folder != settings.Folder
		var preset *agentpreset.Preset
		if settings.Preset != nil {
			definition := settings.Preset.definition()
			preset = &definition
		}
		// An explicit copy is the user's selected definition, including project
		// scope. The member's execution directory is not its preset source.
		if preset == nil && req.PresetID != nil {
			resolved, err := agentpreset.Resolve(boot.AgentPresetDirs(settings.Folder), *req.PresetID)
			if err != nil {
				return "", err
			}
			preset = &resolved
		}
		if preset != nil {
			// Round-trip through the existing authoring validator. Source paths
			// and scopes are not executable authority and are not copied.
			parsed, err := agentpreset.Parse(preset.ID, agentpreset.Render(*preset))
			if preset.IsDefault() {
				parsed, err = agentpreset.Default(), nil
			}
			if err != nil {
				return "", err
			}
			member.Preset = &parsed
		}
		member.Name, member.Role, member.Instructions = settings.Name, settings.Role, settings.Instructions
		member.Avatar, member.InitialModel = settings.Avatar, settings.InitialModel
		member.Folder, member.Permission = settings.Folder, settings.Permission
		member.Main, member.Pinned, member.Hidden = settings.Main, settings.Pinned, settings.Hidden
		if req.ID == "" && len(r.Agents) == 1 {
			member.Main = true
		}
		if err := r.Validate(); err != nil {
			return "", err
		}
		if directoryChanged {
			if err := a.migrateTeamAgentDirectories(ctx, r, member.ID, req.RequestID); err != nil {
				return "", err
			}
		}
		return member.ID, nil
	})
}

func (a *App) SaveTeamGroup(req SaveTeamGroupRequest) (TeamMutationResult, error) {
	return a.mutateTeam(req.ExpectedRevision, req.RequestID, req, func(ctx context.Context, r *teamroster.Roster) (string, error) {
		var group *teamroster.Group
		if req.ID != "" {
			var ok bool
			group, ok = r.Group(req.ID)
			if !ok {
				return "", teamroster.ErrUnknownGroup
			}
			if group.Folder != req.Settings.Folder || group.Archived != req.Settings.Archived || !slices.Equal(group.Members, req.Settings.Members) {
				if err := a.requireTeamTargetIdle("", group.ID); err != nil {
					return "", err
				}
			}
		} else {
			created := r.AddGroup(teamroster.Group{CreatedBy: teamroster.ByUser, CreatedAt: time.Now().UTC()})
			group, _ = r.Group(created.ID)
		}
		s := req.Settings
		if !validTeamDirectory(s.Folder) {
			return "", teamroster.ErrInvalid
		}
		directoryChanged := group.Folder != s.Folder
		unarchiving := group.Archived && !s.Archived
		group.Name, group.Notice, group.Members = s.Name, s.Notice, slices.Clone(s.Members)
		group.Admin, group.Mode, group.RelayLimit = s.Admin, s.Mode, s.RelayLimit
		group.Folder, group.Pinned, group.Hidden, group.Archived = s.Folder, s.Pinned, s.Hidden, s.Archived
		for id := range group.MemberSessions {
			if !group.IsMember(id) {
				delete(group.MemberSessions, id)
			}
		}
		if err := r.Validate(); err != nil {
			return "", err
		}
		if (directoryChanged || unarchiving) && !group.Archived {
			for _, id := range group.Members {
				if err := a.migrateTeamDirectory(ctx, r, team.SeatRef{Agent: id, Group: group.ID}, req.RequestID); err != nil {
					return "", err
				}
			}
		}
		return group.ID, nil
	})
}

func (a *App) OpenTeamAgent(agentID, groupID string) (TabMeta, error) {
	if err := a.requireTeamModule(); err != nil {
		return TabMeta{}, err
	}
	h, err := a.localTeamHost()
	if err != nil {
		return TabMeta{}, err
	}
	if err := h.Claim(a.bootContext()); err != nil {
		return TabMeta{}, err
	}
	ref := team.SeatRef{Agent: agentID, Group: groupID}
	if _, err := h.Ensure(a.bootContext(), ref); err != nil {
		return TabMeta{}, err
	}
	r, err := desktopTeamStore().Load()
	if err != nil {
		return TabMeta{}, err
	}
	path, err := teamSessionPath(&r, ref)
	if err != nil {
		return TabMeta{}, err
	}
	meta, err := a.activateTopic("", "", "", path)
	if err == nil {
		h.SetVisible(ref, true)
	}
	return meta, err
}

// PrepareTeamAgentSession creates or recovers a background seat. The existing
// Desktop navigation transaction decides whether its result may gain focus.
func (a *App) PrepareTeamAgentSession(agentID string) (session.SessionRef, error) {
	if err := a.requireTeamModule(); err != nil {
		return session.SessionRef{}, err
	}
	h, err := a.localTeamHost()
	if err != nil {
		return session.SessionRef{}, err
	}
	if err := h.Claim(a.bootContext()); err != nil {
		return session.SessionRef{}, err
	}
	ref := team.SeatRef{Agent: agentID}
	if _, err := h.Ensure(a.bootContext(), ref); err != nil {
		return session.SessionRef{}, err
	}
	r, err := desktopTeamStore().Load()
	if err != nil {
		return session.SessionRef{}, err
	}
	path, err := teamSessionPath(&r, ref)
	if err != nil {
		return session.SessionRef{}, err
	}
	id, ok := parseSessionRoute(path)
	if !ok {
		return session.SessionRef{}, teamroster.ErrInvalid
	}
	return session.SessionRef{HostID: localDesktopHostID, SessionID: id}, nil
}
