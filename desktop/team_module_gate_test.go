package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

type disabledTeamSeat struct{}

func (disabledTeamSeat) TeamIdentity() (string, string) { return "agent-1", "group-1" }

func TestTeamPresetPendingRejectsDisabledModuleForBoundSeat(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	ctrl := control.New(control.Options{Host: plugin.NewHost()})
	t.Cleanup(ctrl.Close)
	tab := &WorkspaceTab{ID: "team-seat", teamSeat: disabledTeamSeat{}}
	pending, err := app.teamPresetPending(tab, ctrl)
	if !errors.Is(err, ErrDesktopModuleDisabled) || pending {
		t.Fatalf("teamPresetPending without team module = (%v, %v), want ErrDesktopModuleDisabled", pending, err)
	}
}

func TestTeamMemoryReviewSchedulerRejectsDisabledModule(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	app.scheduleTeamMemoryReview(team.SeatRef{Agent: "agent-1"})
	app.teamState.mu.Lock()
	reviews := app.teamState.reviews
	app.teamState.mu.Unlock()
	if reviews != nil {
		t.Fatal("disabled team module spawned a memory review worker")
	}
}

func TestDesktopTeamModuleGatesDirectHostActions(t *testing.T) {
	isolateDesktopUserDirs(t)
	a := NewApp()
	a.ctx = t.Context()
	installNoopRuntimeEvents(a)
	t.Cleanup(func() {
		if err := a.stopTeamHost(); err != nil {
			t.Error(err)
		}
	})

	mustDeny := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrDesktopModuleDisabled) {
			t.Fatalf("%s error = %v, want ErrDesktopModuleDisabled", name, err)
		}
	}
	_, err := a.SaveTeamAgent(SaveTeamAgentRequest{RequestID: "create-disabled-agent", Settings: TeamAgentSettings{Name: "Ada", Permission: "read-only"}})
	mustDeny("SaveTeamAgent", err)
	_, err = a.SaveTeamGroup(SaveTeamGroupRequest{RequestID: "create-disabled-group", Settings: TeamGroupSettings{Name: "Review", Members: []string{"a"}}})
	mustDeny("SaveTeamGroup", err)
	_, err = a.ApplyTeamTemplate(ApplyTeamTemplateRequest{RequestID: "apply-disabled-template"})
	mustDeny("ApplyTeamTemplate", err)
	_, err = a.SendTeamGroupMessage(TeamGroupPostRequest{GroupID: "g", RequestID: "send-disabled-group", Text: "hello"})
	mustDeny("SendTeamGroupMessage", err)
	mustDeny("ContinueTeamGroup", a.ContinueTeamGroup("g"))
	mustDeny("StopTeamGroup", a.StopTeamGroup("g"))
	mustDeny("StopTeamSeat", a.StopTeamSeat("a", "g"))
	_, err = a.SaveTeamSchedule(SaveTeamScheduleRequest{RequestID: "save-disabled-schedule", Schedule: teamroster.Schedule{Name: "Check", Agent: "a", Prompt: "Review", Repeat: "once", Timezone: "UTC"}})
	mustDeny("SaveTeamSchedule", err)
	_, err = a.RunTeamSchedule(RunTeamScheduleRequest{ID: "schedule-1", RequestID: "run-disabled-schedule"})
	mustDeny("RunTeamSchedule", err)
	_, err = a.SaveTeamSecret(SaveTeamSecretRequest{RequestID: "save-disabled-secret", Operation: "save", Name: "TOKEN", Value: "v", Agents: []string{"a"}})
	mustDeny("SaveTeamSecret", err)
	_, err = a.SaveTeamGroupDraft(SaveTeamGroupDraftRequest{GroupID: "g", Draft: TeamGroupDraft{Text: "draft"}})
	mustDeny("SaveTeamGroupDraft", err)
	mustDeny("MarkTeamGroupRead", a.MarkTeamGroupRead("g", "missing", 1))
	_, err = a.SaveTeamMemory(SaveTeamMemoryRequest{Target: TeamMemoryTarget{Tier: "team"}, RequestID: "save-disabled-memory", Fact: MemoryFact{Name: "a", Description: "b", Body: "c"}})
	mustDeny("SaveTeamMemory", err)
	_, err = a.GetTeamMemory(TeamMemoryTarget{Tier: "team"})
	mustDeny("GetTeamMemory", err)
	_, err = a.OpenTeamAgent("a", "")
	mustDeny("OpenTeamAgent", err)
	_, err = a.PrepareTeamAgentSession("a")
	mustDeny("PrepareTeamAgentSession", err)
	_, err = a.GetTeam()
	mustDeny("GetTeam", err)
	_, err = a.GetTeamSecrets()
	mustDeny("GetTeamSecrets", err)
	_, err = a.GetTeamSchedules()
	mustDeny("GetTeamSchedules", err)
	_, err = a.GetTeamMemoryReviewStatus()
	mustDeny("GetTeamMemoryReviewStatus", err)
	_, err = a.ReadTeamGroupDraft("g")
	mustDeny("ReadTeamGroupDraft", err)
	_, err = a.ReadTeamGroupHistory("g", "")
	mustDeny("ReadTeamGroupHistory", err)
	_, err = a.ReadTeamGroupDelivery("g", "occurrence")
	mustDeny("ReadTeamGroupDelivery", err)
	_, err = a.LocateTeamDeliveryForTab("tab", "request", "id", "")
	mustDeny("LocateTeamDeliveryForTab", err)
	_, err = a.PickTeamDirectory("")
	mustDeny("PickTeamDirectory", err)
	_, err = a.GetTeamUsage(TeamUsageRequest{From: "2026-01-01", To: "2026-01-02"})
	mustDeny("GetTeamUsage", err)
	if seat := a.TeamSecretSeatForTab("tab"); seat != (TeamSecretSeatView{}) {
		t.Fatalf("disabled TeamSecretSeatForTab = %+v, want zero", seat)
	}
	if storage := a.CheckTeamSecretStorage(); storage != (TeamSecretStorageView{Status: "unavailable"}) {
		t.Fatalf("disabled CheckTeamSecretStorage = %+v, want unavailable", storage)
	}
	_, err = a.SaveTeamMemoryPreferences(SaveTeamMemoryPreferencesRequest{RequestID: "memory-prefs-disabled", Enabled: true, Model: "test"})
	mustDeny("SaveTeamMemoryPreferences", err)
	seat, err := a.teamBindingForCanonicalSession("desktop-team-disabled-session")
	if err != nil || seat != nil {
		t.Fatalf("disabled team session binding = %v, %v; want nil, nil", seat, err)
	}

	a.teamState.mu.Lock()
	host, done := a.teamState.host, a.teamState.done
	a.teamState.mu.Unlock()
	if host != nil || done != nil {
		t.Fatalf("disabled team module started host=%v done=%v", host != nil, done != nil)
	}
	if _, statErr := os.Stat(filepath.Join(desktopTeamStore().Dir, "roster.json")); !os.IsNotExist(statErr) {
		t.Fatalf("disabled team module wrote roster: %v", statErr)
	}
	if book, readErr := desktopTeamStore().ScheduleBook(); readErr != nil || len(book.Schedules) != 0 {
		t.Fatalf("disabled team module schedules = %+v, %v", book.Schedules, readErr)
	}

	// Installing the module but narrowing it off in configuration stays closed.
	enableDesktopTeamModuleForTest(t)
	home := config.DeepzoraHomeDir()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[modules]\nteam = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	narrowed := NewApp()
	narrowed.ctx = t.Context()
	installNoopRuntimeEvents(narrowed)
	t.Cleanup(func() {
		if err := narrowed.stopTeamHost(); err != nil {
			t.Error(err)
		}
	})
	_, err = narrowed.SaveTeamAgent(SaveTeamAgentRequest{RequestID: "create-narrowed-agent", Settings: TeamAgentSettings{Name: "Ada", Permission: "read-only"}})
	mustDeny("narrowed SaveTeamAgent", err)
	_, err = narrowed.GetTeam()
	mustDeny("narrowed GetTeam", err)
	for _, view := range narrowed.Modules() {
		if view.ID == "team" && (!view.Installed || view.Enabled) {
			t.Fatalf("narrowed team module view = %+v, want installed but disabled", view)
		}
	}
}
