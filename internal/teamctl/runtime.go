// Package teamctl binds the optional team module to control.Controller.
//
// It owns the team tools, inbox delivery turns, shared memory approvals and
// secret requests. Boot and the public engine package never import it; hosts
// that ship the team module import it for its runtime registration side effect.
package teamctl

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/hostframe"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sandbox"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/tool"
)

func init() {
	control.RegisterTeamRuntimeFactory(newRuntime)
}

// Runtime is one controller's bound team seat and current delivery turn.
type Runtime struct {
	c                 *control.Controller
	mu                sync.Mutex
	seat              control.TeamSeat
	turn              teamTurn
	presetFingerprint string
}

func newRuntime(c *control.Controller, opts control.TeamOptions) control.TeamRuntime {
	r := &Runtime{c: c, seat: opts.Seat, presetFingerprint: opts.PresetFingerprint}
	if opts.Link != nil {
		opts.Link.Bind(teamDirectory{c: c, rt: r})
	}
	return r
}

func (r *Runtime) BoundSeat() control.TeamSeat {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seat
}

func (r *Runtime) PresetFingerprint() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.presetFingerprint
}

func (r *Runtime) setTurn(t teamTurn) {
	r.mu.Lock()
	r.turn = t
	r.mu.Unlock()
}

func (r *Runtime) currentTurn() teamTurn {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turn
}

// seatService resolves the optional team service behind a control.TeamSeat.
func seatService(seat control.TeamSeat) (*team.Service, team.SeatRef, bool) {
	if seat == nil {
		return nil, team.SeatRef{}, false
	}
	provider, ok := seat.(interface {
		Team() (*team.Service, team.SeatRef)
	})
	if !ok {
		return nil, team.SeatRef{}, false
	}
	svc, ref := provider.Team()
	if svc == nil {
		return nil, ref, false
	}
	return svc, ref, true
}

func (r *Runtime) WithTail(input string) (string, error) {
	svc, ref, ok := seatService(r.BoundSeat())
	if !ok {
		return input, nil
	}
	p, err := svc.Projection(ref)
	if err != nil {
		return "", err
	}
	if p.Identity == "" {
		return "", errors.New("team seat has no current identity")
	}
	var tail strings.Builder
	for _, part := range []struct{ tag, text string }{
		{"agent-identity", p.Identity}, {"team-roster", p.Roster},
		{"group-roster", p.Group}, {"shared-memory", p.Memory},
	} {
		text := part.text
		if part.tag == "group-roster" && text == "" {
			text = "This seat is not in a current group."
		}
		if text != "" {
			tail.WriteString(hostframe.Block(part.tag, nil, text))
		}
	}
	return input + "\n\n" + tail.String(), nil
}

func (r *Runtime) Deliver(d control.TeamDelivery) error {
	if r.BoundSeat() == nil {
		return control.ErrTeamUnbound
	}
	extra := map[string]string{
		team.ExtraKind: d.Kind, team.ExtraFrom: d.From,
		team.ExtraExchange: d.Exchange, team.ExtraServing: strings.Join(d.Serving, ","),
		team.ExtraStep: d.Step, team.ExtraGroup: d.Group, team.ExtraCeiling: d.Ceiling,
	}
	_, err := r.c.EnqueueInbox(control.InboxRequest{Source: "team:" + d.From,
		Idempotency: d.Key, Display: d.Display, Raw: d.Text, Submit: d.Text, Extra: extra})
	if err == nil {
		r.c.ScheduleInboxRuntimeReady()
	}
	return err
}

func (r *Runtime) RunInbox(ctx context.Context, env sessioninbox.PromptEnvelope, run func(context.Context) error) (err error) {
	kind := team.DeliveryKind(env.Extra[team.ExtraKind])
	if kind == "" {
		return run(ctx)
	}
	svc, ref, ok := seatService(r.BoundSeat())
	if !ok {
		return control.ErrTeamUnbound
	}
	pending := true
	switch kind {
	case team.DeliverMessage:
		pending, err = svc.MessagePending(ref, env.Extra[team.ExtraExchange])
	case team.DeliverGroupTurn:
		pending, err = svc.GroupTurnPending(ref, env.Extra[team.ExtraStep])
	case team.DeliverReply, team.DeliverSchedule:
	default:
		return tool.Refusal{Code: "team.invalid", Message: "Unknown team delivery kind."}
	}
	if err != nil {
		return err
	}
	if !pending {
		return tool.Refusal{Code: "team.interrupted", Message: "This queued team work has already settled."}
	}
	t := teamTurn{ceiling: env.Extra[team.ExtraCeiling]}
	switch kind {
	case team.DeliverMessage:
		t.serving = []string{env.Extra[team.ExtraExchange]}
	case team.DeliverGroupTurn:
		t.steps = []string{env.Extra[team.ExtraStep]}
	case team.DeliverReply:
		t.consumed = []string{env.Extra[team.ExtraExchange]}
		if parent := env.Extra[team.ExtraServing]; parent != "" {
			t.serving = strings.Split(parent, ",")
		}
	}
	r.setTurn(t)
	defer r.setTurn(teamTurn{})
	release := r.c.HoldTeamCeiling(t.ceiling)
	defer release()
	ctx = control.WithTeamHostInput(ctx)
	if t.ceiling != "" {
		mode := r.c.EffectiveApprovalMode()
		ctx = tool.WithExecutionCeiling(ctx, mode)
		ctx = sandbox.WithPermissionPreset(ctx, mode)
	}
	previousID, _ := teamFinalAnswer(r.c.History())
	// The outer Controller guard recovers runner panics. Settle the team work
	// before that unwind clears its identity, while preserving the original
	// panic for the guard's terminal event and diagnostics.
	defer func() {
		panicValue := recover()
		if panicValue != nil {
			err = fmt.Errorf("team turn panicked: %v", panicValue)
			// A runner that panicked may not have consumed the reply at all.
			t.consumed = nil
		}
		outcome := team.OutcomeCompleted
		code := ""
		if ctx.Err() != nil {
			outcome, code = team.OutcomeCancelled, "turn.cancelled"
		} else if err != nil {
			outcome, code = team.OutcomeFailed, "turn.failed"
		}
		answer := ""
		if err == nil {
			if id, text := teamFinalAnswer(r.c.History()); id != previousID {
				answer = text
			}
		}
		settled := svc.Settled(context.Background(), ref, team.Settlement{
			Serving: t.serving, Consumed: t.consumed, Steps: t.steps,
			Outcome: outcome, Code: code, FinalText: answer,
		})
		err = errors.Join(err, settled)
		if panicValue != nil {
			panic(panicValue)
		}
	}()
	return run(ctx)
}

func teamFinalAnswer(messages []provider.Message) (string, string) {
	for _, m := range slices.Backward(messages) {
		if m.Role == provider.RoleUser {
			return "", ""
		}
		if m.Role == provider.RoleAssistant && strings.TrimSpace(m.Content) != "" {
			return m.ID, m.Content
		}
	}
	return "", ""
}

func (r *Runtime) ObserveEvent(e event.Event) {
	svc, ref, ok := seatService(r.BoundSeat())
	if !ok || ref.Group == "" {
		return
	}
	kind := team.ObserveEvent
	switch e.Kind {
	case event.ToolStarted:
		kind = team.ObserveToolStarted
	case event.ToolResult:
		kind = team.ObserveToolFinished
	}
	svc.Observed(ref, team.Observation{Kind: kind, At: time.Now()})
}

var _ = agent.SubagentDepth
