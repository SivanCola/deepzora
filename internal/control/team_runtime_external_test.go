package control_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/permission"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/team"
	_ "github.com/SivanCola/deepzora/internal/teamctl"
	"github.com/SivanCola/deepzora/internal/teamroster"
	"github.com/SivanCola/deepzora/internal/tool"
)

func newTeamTestController(t *testing.T, options control.Options) *control.Controller {
	t.Helper()
	service, err := session.NewService("control-test", session.NewFilesystemPersistence(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := service.Create(context.Background(), session.CreateOptions{SessionID: "controller-session", CWD: options.WorkspaceRoot, Origin: session.SessionOriginNew})
	if err != nil {
		t.Fatal(err)
	}
	options.SessionService, options.SessionCreateService = service, service
	options.SessionRuntime, options.ExclusiveSession = runtime, true
	controller := control.New(options)
	t.Cleanup(func() {
		controller.Close()
		<-controller.Closed()
		if err := service.Shutdown(context.Background()); err != nil {
			t.Errorf("shutdown fixture: %v", err)
		}
	})
	return controller
}

type fakeTurnRunner struct{ inputs []string }

func (f *fakeTurnRunner) Run(ctx context.Context, input string) error {
	f.inputs = append(f.inputs, input)
	return nil
}

type panicTurnRunner struct{}

func (panicTurnRunner) Run(context.Context, string) error { panic("runner failure") }

type scriptedTurns struct {
	turns [][]provider.Chunk
	call  int
}

func (s *scriptedTurns) Name() string { return "scripted" }

func (s *scriptedTurns) Stream(_ context.Context, _ provider.Request) (<-chan provider.Chunk, error) {
	i := s.call
	if i >= len(s.turns) {
		i = len(s.turns) - 1
	}
	s.call++
	ch := make(chan provider.Chunk, len(s.turns[i]))
	for _, c := range s.turns[i] {
		ch <- c
	}
	close(ch)
	return ch, nil
}

func teamTextTurn(text string) []provider.Chunk {
	return []provider.Chunk{{Type: provider.ChunkText, Text: text}, {Type: provider.ChunkDone}}
}

func teamControllerFixture(t *testing.T, runner agent.Runner, executor *agent.Agent) (*control.Controller, *tool.TeamLink, *team.Service, teamroster.Store, string, string) {
	t.Helper()
	store := teamroster.Store{Dir: t.TempDir()}
	svc := team.New(team.Options{Store: store})
	r, err := svc.Bootstrap(t.Context(), "Chief", "Lead")
	if err != nil {
		t.Fatal(err)
	}
	name := "Ada"
	ada, err := svc.UserCreateAgent(t.Context(), team.UserAgentChange{AgentChange: team.AgentChange{Name: &name}})
	if err != nil {
		t.Fatal(err)
	}
	link := &tool.TeamLink{}
	c := newTeamTestController(t, control.Options{Runner: runner, Executor: executor,
		Team: control.TeamOptions{Seat: team.Seat{Service: svc, Ref: team.SeatRef{Agent: ada.ID}}, Link: link}})
	c.EnableInteractiveApproval()
	c.SetToolApprovalMode(control.ToolApprovalDangerFullAccess)
	return c, link, svc, store, r.Agents[0].ID, ada.ID
}

func waitTeamIdle(t *testing.T, c *control.Controller) {
	t.Helper()
	done, running := c.TurnIdleDone()
	if !running {
		return
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for idle: %+v", c.RuntimeStateSnapshot())
	}
}

func TestTeamInboxRunsWithHostOriginIdentityAndSettles(t *testing.T) {
	sessionState := agent.NewSession("unchanged system")
	p := &scriptedTurns{turns: [][]provider.Chunk{teamTextTurn("Ada answer")}}
	executor := agent.New(p, tool.NewRegistry(), sessionState, agent.Options{}, event.Discard)
	c, _, _, store, chief, ada := teamControllerFixture(t, executor, executor)
	x, _, err := store.OpenExchange(t.Context(), teamroster.Exchange{From: chief, To: ada, ReplyTo: teamroster.ReplyToUser, Ceiling: "read-only"}, "Investigate")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := c.EnqueueInbox(control.InboxRequest{Submit: "Investigate", Raw: "Investigate", Source: "team:" + chief,
		Extra: map[string]string{team.ExtraKind: string(team.DeliverMessage), team.ExtraFrom: chief,
			team.ExtraExchange: x.ID, team.ExtraCeiling: "read-only"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RunInboxTurn(t.Context(), receipt.ItemID); err != nil {
		t.Fatal(err)
	}
	book, err := store.Exchanges()
	if err != nil || len(book) != 1 || book[0].State != teamroster.ExchangeReplied || !book[0].Returned {
		t.Fatalf("unsettled exchange: %+v, %v", book, err)
	}
	if c.ToolApprovalMode() != control.ToolApprovalDangerFullAccess || c.EffectiveApprovalMode() != control.ToolApprovalDangerFullAccess {
		t.Fatal("delegated ceiling changed persistent permission or leaked into next turn")
	}
	found := false
	for _, m := range sessionState.Snapshot() {
		if m.Role == provider.RoleSystem && m.Content != "unchanged system" {
			t.Fatal("team changed system prefix")
		}
		if m.RawContent == "Investigate" {
			found = true
			if m.Origin != provider.MessageOriginHost || !strings.Contains(m.Content, "<agent-identity>") || !strings.Contains(m.Content, "Ada") {
				t.Fatalf("delivery lost host identity: %+v", m)
			}
		}
	}
	if !found {
		t.Fatal("missing durable team input")
	}
}

func TestTeamCeilingPreservesUserChangesAndRestrictsChildren(t *testing.T) {
	gate := control.NewSharedHeadlessGate(permission.Policy{}, control.ToolApprovalDangerFullAccess)
	c := newTeamTestController(t, control.Options{SubagentGate: gate})
	c.SetToolApprovalMode(control.ToolApprovalDangerFullAccess)
	release := c.HoldTeamCeiling(control.ToolApprovalReadOnly)
	if c.ToolApprovalMode() != control.ToolApprovalDangerFullAccess || c.EffectiveApprovalMode() != control.ToolApprovalReadOnly {
		t.Fatal("wrong effective/persistent mode")
	}
	allow, _, err := gate.Check(t.Context(), "write_file", nil, false)
	if err != nil || allow {
		t.Fatalf("child widened ceiling: %v, %v", allow, err)
	}
	c.SetToolApprovalMode(control.ToolApprovalWorkspaceWrite)
	if c.EffectiveApprovalMode() != control.ToolApprovalReadOnly {
		t.Fatal("persistent update widened running turn")
	}
	release()
	if c.ToolApprovalMode() != control.ToolApprovalWorkspaceWrite || c.EffectiveApprovalMode() != control.ToolApprovalWorkspaceWrite {
		t.Fatal("scope release lost user's new selection")
	}
}

func TestTeamWorkSettledBeforeRestartNeverReplays(t *testing.T) {
	runner := &fakeTurnRunner{}
	c, _, _, store, chief, ada := teamControllerFixture(t, runner, nil)
	x, _, err := store.OpenExchange(t.Context(), teamroster.Exchange{From: chief, To: ada, ReplyTo: teamroster.ReplyToUser}, "do not run")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetExchangeState(t.Context(), x.ID, teamroster.ExchangeInterrupted, time.Now()); err != nil {
		t.Fatal(err)
	}
	receipt, err := c.EnqueueInbox(control.InboxRequest{Submit: "do not run", Source: "team:" + chief, Extra: map[string]string{team.ExtraKind: string(team.DeliverMessage), team.ExtraExchange: x.ID}})
	if err != nil {
		t.Fatal(err)
	}
	err = c.RunInboxTurn(t.Context(), receipt.ItemID)
	var refusal tool.Refusal
	if !errors.As(err, &refusal) || refusal.Code != "team.interrupted" || len(runner.inputs) != 0 {
		t.Fatalf("settled work ran: %v, %v", runner.inputs, err)
	}
}

func TestTeamDirectoryRejectsTaskChildIdentity(t *testing.T) {
	_, link, _, _, _, _ := teamControllerFixture(t, &fakeTurnRunner{}, nil)
	dir, ok := link.Directory()
	if !ok {
		t.Fatal("team link was not bound")
	}
	_, err := dir.ListAgents(agent.WithSubagentDepth(t.Context(), 1))
	var refusal tool.Refusal
	if !errors.As(err, &refusal) || refusal.Code != "team.child" {
		t.Fatalf("child borrowed parent identity: %v", err)
	}
}

func TestTeamPersistentChangesAlwaysNeedANewHumanAnswer(t *testing.T) {
	requests := make(chan event.Approval, 2)
	c := newTeamTestController(t, control.Options{Sink: event.FuncSink(func(e event.Event) {
		if e.Kind == event.ApprovalRequest {
			requests <- e.Approval
		}
	})})
	c.SetToolApprovalMode(control.ToolApprovalDangerFullAccess)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for range 2 {
		done := make(chan error, 1)
		go func() {
			ok, err := c.RequestTeamApproval(ctx, control.TeamChangeApprovalTool, "Ada", nil, "Change Ada's instructions")
			if err == nil && !ok {
				err = errors.New("approval was declined")
			}
			done <- err
		}()
		select {
		case approval := <-requests:
			if !approval.Fresh || approval.Tool != control.TeamChangeApprovalTool {
				t.Fatal("not a fresh human card")
			}
			c.Approve(approval.ID, true, true, false)
		case err := <-done:
			t.Fatalf("change skipped human decision: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestSharedMemoryAlwaysAsksFreshAndFencesRosterChanges(t *testing.T) {
	store := teamroster.Store{Dir: t.TempDir()}
	svc := team.New(team.Options{Store: store})
	roster, err := svc.Bootstrap(t.Context(), "Chief", "")
	if err != nil {
		t.Fatal(err)
	}
	chief := roster.Agents[0].ID
	requests := make(chan event.Approval, 4)
	link := &tool.TeamLink{}
	c := newTeamTestController(t, control.Options{Team: control.TeamOptions{Seat: team.Seat{Service: svc, Ref: team.SeatRef{Agent: chief}}, Link: link}, Sink: event.FuncSink(func(e event.Event) {
		if e.Kind == event.ApprovalRequest {
			requests <- e.Approval
		}
	})})
	c.EnableInteractiveApproval()
	c.SetToolApprovalMode(control.ToolApprovalDangerFullAccess)
	dir, _ := link.Directory()
	memDir, ok := dir.(tool.TeamMemoryDirectory)
	if !ok {
		t.Fatal("team directory lacks shared memory surface")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for i := range 3 {
		done := make(chan error, 1)
		go func() {
			_, err := memDir.RememberShared(ctx, tool.TeamSharedMemoryRequest{Tier: "team", Operation: "save", Name: []string{"style", "stale", "plan-changed"}[i], Description: "writing preference", Body: "Use plain language"})
			done <- err
		}()
		select {
		case approval := <-requests:
			if !approval.Fresh || approval.Tool != control.TeamMemoryApprovalTool || !strings.Contains(string(approval.RawInput), "rosterRevision") {
				t.Fatalf("memory did not bind a fresh decision: %+v", approval)
			}
			if i == 1 {
				if _, err := store.Update(ctx, func(r *teamroster.Roster) error { r.Agents[0].Role = "Changed after review"; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			if i == 2 {
				c.SetPlanMode(true)
			}
			c.Approve(approval.ID, true, true, false)
		case err := <-done:
			t.Fatalf("shared write bypassed a human: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		err := <-done
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i > 0 && err == nil {
			t.Fatal("stale memory approval survived a roster or Plan change")
		}
	}
	mem, err := svc.SharedMemory(team.Caller{Agent: chief}, team.TierTeam, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(mem.ListAll()) != 1 {
		t.Fatal("a stale decision partially wrote memory")
	}
}

func TestSharedMemoryRefusesCredentialsAndReadOnlyDelegationBeforeAsking(t *testing.T) {
	_, link, _, _, _, _ := teamControllerFixture(t, &fakeTurnRunner{}, nil)
	dir, _ := link.Directory()
	memDir, ok := dir.(tool.TeamMemoryDirectory)
	if !ok {
		t.Fatal("team directory lacks shared memory surface")
	}
	for _, test := range []struct {
		ctx  context.Context
		body string
		code string
	}{
		{t.Context(), "api_key=sk-Abc1234567890abcdefghijklmnop", "team.credential"},
		{tool.WithExecutionCeiling(t.Context(), control.ToolApprovalReadOnly), "a preference", "team.memory_read_only"},
	} {
		_, err := memDir.RememberShared(test.ctx, tool.TeamSharedMemoryRequest{Tier: "team", Operation: "save", Description: "preference", Body: test.body})
		var refusal tool.Refusal
		if !errors.As(err, &refusal) || refusal.Code != test.code {
			t.Fatalf("unexpected shared memory boundary: %v", err)
		}
	}
}

func TestTeamPanicSettlesMessageReplyAndGroupTurn(t *testing.T) {
	for _, kind := range []team.DeliveryKind{team.DeliverMessage, team.DeliverReply, team.DeliverGroupTurn} {
		t.Run(string(kind), func(t *testing.T) {
			store := teamroster.Store{Dir: t.TempDir()}
			svc := team.New(team.Options{Store: store})
			roster, err := svc.Bootstrap(t.Context(), "Chief", "Lead")
			if err != nil {
				t.Fatal(err)
			}
			name := "Ada"
			ada, err := svc.UserCreateAgent(t.Context(), team.UserAgentChange{AgentChange: team.AgentChange{Name: &name}})
			if err != nil {
				t.Fatal(err)
			}
			chief := roster.Agents[0].ID
			x, _, err := store.OpenExchange(t.Context(), teamroster.Exchange{From: chief, To: ada.ID, ReplyTo: teamroster.ReplyToUser}, "read")
			if err != nil {
				t.Fatal(err)
			}
			delivery := control.TeamDelivery{Key: "panic-" + string(kind), Kind: string(kind), From: chief, Exchange: x.ID, Display: "read", Text: "read", Ceiling: "read-only"}
			seatRef := team.SeatRef{Agent: ada.ID}
			childID, groupID := "", ""
			if kind == team.DeliverReply {
				child, _, err := store.OpenExchange(t.Context(), teamroster.Exchange{From: ada.ID, To: chief, Parent: x.ID, ReplyTo: teamroster.ReplyToSender}, "child")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := store.SetExchangeState(t.Context(), child.ID, teamroster.ExchangeReplied, time.Now()); err != nil {
					t.Fatal(err)
				}
				childID = child.ID
				delivery.Exchange, delivery.Serving = child.ID, []string{x.ID}
			}
			if kind == team.DeliverGroupTurn {
				_, err := store.Update(t.Context(), func(r *teamroster.Roster) error {
					groupID = r.AddGroup(teamroster.Group{Name: "discussion", Mode: teamroster.ModeEveryone, Members: []string{chief, ada.ID}, CreatedBy: teamroster.ByUser}).ID
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				seatRef.Group = groupID
				if err := store.SaveRound(t.Context(), groupID, teamroster.RoundState{Round: 1, Step: 1, Speaking: &teamroster.Speaking{Slot: teamroster.Slot{Member: ada.ID, Cause: teamroster.CauseUser}, Key: "step-1"}}); err != nil {
					t.Fatal(err)
				}
				delivery.Step = "step-1"
			}
			turnDone := make(chan event.Event, 4)
			c := newTeamTestController(t, control.Options{
				Runner: panicTurnRunner{},
				Team:   control.TeamOptions{Seat: team.Seat{Service: svc, Ref: seatRef}},
				Sink: event.FuncSink(func(e event.Event) {
					if e.Kind == event.TurnDone {
						turnDone <- e
					}
				}),
			})
			c.EnableInteractiveApproval()
			c.SetToolApprovalMode(control.ToolApprovalDangerFullAccess)
			if err := c.DeliverTeam(delivery); err != nil {
				t.Fatal(err)
			}
			select {
			case <-turnDone:
			case <-time.After(10 * time.Second):
				t.Fatal("panic turn never finished")
			}
			waitTeamIdle(t, c)
			if c.RuntimeStateSnapshot().TurnStatus != event.TurnFailed {
				t.Fatal("panic lost failed terminal outcome")
			}
			if c.EffectiveApprovalMode() != control.ToolApprovalDangerFullAccess {
				t.Fatal("panic leaked turn permission")
			}
			if kind == team.DeliverGroupTurn {
				round, err := store.Round(groupID)
				if err != nil || round.Speaking != nil {
					t.Fatalf("group stuck: %+v %v", round, err)
				}
				lines, err := store.Lines(groupID, 0, 0)
				if err != nil || len(lines) != 1 || lines[0].Event != teamroster.EventFailed {
					t.Fatalf("group failure missing: %+v %v", lines, err)
				}
			} else {
				book, err := store.Exchanges()
				if err != nil {
					t.Fatal(err)
				}
				for _, item := range book {
					if item.ID == x.ID && item.State != teamroster.ExchangeFailed {
						t.Fatalf("panic left parent pending: %+v", item)
					}
					if item.ID == childID && item.Returned {
						t.Fatal("panic pretended to consume reply")
					}
				}
			}
		})
	}
}
