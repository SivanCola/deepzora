package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

func TestDesktopTeamUsesCanonicalBackgroundRuntimeAndSettlesRealInbox(t *testing.T) {
	a := newManualSessionTestApp(t)
	enableDesktopBrowserModuleForTest(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	requests := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	if _, err := a.SaveProviderWithKey(ProviderView{Name: "team-fixture", Kind: "openai", BaseURL: server.URL, Models: []string{"test"}, NoProxy: true}, "disposable-fixture"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetDefaultModel("team-fixture/test"); err != nil {
		t.Fatal(err)
	}
	foreground, _ := manualAgentPresetTab(t, a, "default")
	a.mu.Lock()
	a.activeTabID = foreground.ID
	a.mu.Unlock()
	changed := make(chan struct{}, 32)
	a.teamState.changed = func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	h, err := a.localTeamHost()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.stopTeamHost(); err != nil {
			t.Error(err)
		}
	})
	if err := h.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	var chief, ada teamroster.Agent
	store := desktopTeamStore()
	_, err = store.Update(ctx, func(r *teamroster.Roster) error {
		chief = r.AddAgent(teamroster.Agent{Name: "Chief", Main: true, Permission: "read-only"})
		p, err := agentpreset.Parse("copied", "---\ncomplete: true\ninclude-runtime-context: false\ntools: []\n---\nCOPIED_TEAM_PERSONA")
		if err != nil {
			return err
		}
		ada = r.AddAgent(teamroster.Agent{Name: "Ada", Preset: &p, Permission: "read-only"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := h.Ensure(ctx, team.SeatRef{Agent: ada.ID}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	bound, _ := r.Agent(ada.ID)
	id, ok := parseSessionRoute(bound.SessionPath)
	if !ok {
		t.Fatal("member has no canonical binding")
	}
	a.mu.RLock()
	if a.activeTabID != foreground.ID {
		t.Error("background seat stole foreground selection")
	}
	var runtimeCount int
	var owner *WorkspaceTab
	for _, tab := range a.runtimeTabsLocked() {
		if tab.SessionID == id {
			runtimeCount++
			owner = tab
		}
	}
	a.mu.RUnlock()
	if runtimeCount != 1 || owner == nil {
		t.Fatalf("duplicate or missing runtime: %d", runtimeCount)
	}
	if a.BrowserTeamAgentForTab(owner.ID) != ada.ID {
		t.Fatal("browser owner lost Team identity")
	}
	workspace, err := a.canonicalSessionWorkspace(ctx, session.SessionRef{HostID: localDesktopHostID, SessionID: id})
	if err != nil || workspace.Root == "" {
		t.Fatalf("canonical workspace: %+v %v", workspace, err)
	}
	var exchange string
	err = h.WithWriter(ctx, func(ctx context.Context, s *team.Service) error {
		receipt, err := s.MessageAgent(ctx, team.Caller{Agent: chief.ID, Turn: "fixture", Ceiling: "read-only"}, team.MessageRequest{To: ada.ID, Message: "answer briefly", RequestID: "background-fixture"})
		exchange = receipt.Exchange
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case body := <-requests:
		if !strings.Contains(body, "COPIED_TEAM_PERSONA") || !strings.Contains(body, "Ada") {
			t.Fatal("member snapshot or identity missing from real request")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for {
		book, err := store.Exchanges()
		if err != nil {
			t.Fatal(err)
		}
		complete := false
		for _, x := range book {
			if x.ID == exchange && x.State == teamroster.ExchangeReplied && x.Returned {
				complete = true
			}
		}
		if complete {
			break
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatal("exchange did not settle after the durable reply was consumed")
		}
	}
	view, err := a.GetTeam()
	if err != nil || len(view.Exchanges) != 1 || view.Exchanges[0].ID != exchange || !view.Exchanges[0].Returned || view.Exchanges[0].From != chief.ID || view.Exchanges[0].To != ada.ID {
		t.Fatalf("settled delivery is not visible to the desktop: %+v %v", view.Exchanges, err)
	}
	inputs := 0
	// Controller.History is a model workset and strips provenance. Read the
	// same display projection used by the foreground and restored chat.
	ctrl, ok := owner.Ctrl.(*control.Controller)
	if !ok {
		t.Fatalf("unexpected team controller %T", owner.Ctrl)
	}
	for _, row := range currentTranscriptMessages(t, ctrl) {
		if row.Code == "team.input" {
			inputs++
			if row.Content != "answer briefly" || row.Role != "notice" || !strings.Contains(row.Detail, exchange) {
				t.Fatalf("unexpected team input: %+v", row)
			}
		}
	}
	if inputs != 1 {
		t.Fatalf("got %d rendered handoff requests, expected one", inputs)
	}
	// Revealing and closing a chat release the display only, even while idle.
	meta, err := a.openTopicTabWithActivation("project", workspace.Root, "", bound.SessionPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.CloseTab(meta.ID); err != nil {
		t.Fatal(err)
	}
	if rt, ok := h.Live(team.SeatRef{Agent: ada.ID}); !ok || rt == nil {
		t.Fatal("close discarded Team seat")
	}
	if pane, err := h.Ensure(ctx, team.SeatRef{Agent: ada.ID}); err != nil || pane == nil {
		t.Fatal(err)
	}
	// A manual run has its own receipt and leaves the automatic occurrence
	// intact. Retrying the same request must not enqueue a second delivery.
	book, err := a.GetTeamSchedules()
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	saved, err := a.SaveTeamSchedule(SaveTeamScheduleRequest{
		RequestID: "desktop-schedule", ExpectedRevision: book.Revision, ExpectedRosterRevision: current.Revision,
		Schedule: teamroster.Schedule{Name: "Review", Agent: ada.ID, Prompt: "Check this", Timezone: "UTC", Repeat: "once", Anchor: later, Enabled: true, Days: []int{}},
	})
	if err != nil || saved.Outcome != "applied" {
		t.Fatalf("save team schedule: %+v %v", saved, err)
	}
	run := RunTeamScheduleRequest{ID: saved.TargetID, ExpectedRevision: saved.View.Revision, RequestID: "desktop-manual"}
	var revision uint64
	for i := range 2 {
		result, err := a.RunTeamSchedule(run)
		if err != nil || result.Outcome != "accepted" || len(result.View.Schedules) != 1 {
			t.Fatalf("run: %+v %v", result, err)
		}
		sc := result.View.Schedules[0]
		if sc.LastOccurrence != "manual-"+run.RequestID || sc.LastOutcome != "delivered" || sc.LastAt.IsZero() || !sc.Next.Equal(later) || !sc.Enabled {
			t.Fatalf("wrong occurrence status: %+v", sc)
		}
		if i > 0 && result.View.Revision != revision {
			t.Fatal("retry advanced the schedule twice")
		}
		revision = result.View.Revision
	}
	// The private seat's runtime may finish before the inbox removes its
	// in-flight item. A team change notification is not an inbox-drained
	// barrier, so observe both the provider request and the idle predicate.
	scheduled := false
	for !scheduled {
		select {
		case body := <-requests:
			scheduled = strings.Contains(body, saved.TargetID) && strings.Contains(body, "Check this")
		case <-ctx.Done():
			t.Fatalf("no scheduled call: work=%+v inbox=%d", controllerActiveRuntimeWork(ctrl), len(ctrl.InboxSnapshot().Items))
		}
	}
	waitFor(t, "manual task to leave the inbox", func() bool { return a.requireTeamTargetIdle(ada.ID, "") == nil })
	select {
	case body := <-requests:
		if strings.Contains(body, saved.TargetID) {
			t.Fatal("manual retry reached the model a second time")
		}
	default:
	}
	if err := a.stopTeamHost(); err != nil {
		t.Fatal(err)
	}
	if release, err := store.AcquireLease(); err != nil {
		t.Fatalf("shutdown retained team lease: %v", err)
	} else {
		release()
	}
}
