package control

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
	"github.com/SivanCola/deepzora/internal/tool"
)

// TeamChangeApprovalTool and TeamMemoryApprovalTool are the fresh-human
// decision names used by the optional team runtime. They remain in control so
// approval views and tests can recognize them without importing the module.
const (
	TeamChangeApprovalTool = "team_change"
	TeamMemoryApprovalTool = "team_shared_memory"
)

// TeamSeat is a host-owned binding, never selected by model arguments. The
// optional team module owns the service behind it; control only needs the
// stable identity for attribution and runtime plumbing.
type TeamSeat interface {
	TeamIdentity() (agent, group string)
}

// TeamDelivery is the module-neutral form of one queued team delivery.
type TeamDelivery struct {
	Key      string
	Kind     string
	From     string
	Exchange string
	Group    string
	Step     string
	Display  string
	Text     string
	Serving  []string
	Steer    bool
	Ceiling  string
}

// TeamRuntime is implemented by the optional team module and registered at
// process assembly time. Control only calls this narrow surface, so the engine
// and public SDK never link the team implementation unless the host opts in.
type TeamRuntime interface {
	BoundSeat() TeamSeat
	PresetFingerprint() string
	WithTail(input string) (string, error)
	Deliver(d TeamDelivery) error
	RunInbox(ctx context.Context, env sessioninbox.PromptEnvelope, run func(context.Context) error) error
	ObserveEvent(e event.Event)
}

type TeamOptions struct {
	Seat              TeamSeat
	Link              *tool.TeamLink
	PresetFingerprint string
}

// TeamRuntimeFactory constructs the module runtime for one controller.
type TeamRuntimeFactory func(c *Controller, opts TeamOptions) TeamRuntime

var teamRuntimeRegistry struct {
	sync.RWMutex
	factory TeamRuntimeFactory
}

// RegisterTeamRuntimeFactory installs the optional team module integration.
// It is typically called from the module package's init.
func RegisterTeamRuntimeFactory(f TeamRuntimeFactory) {
	teamRuntimeRegistry.Lock()
	teamRuntimeRegistry.factory = f
	teamRuntimeRegistry.Unlock()
}

func teamRuntimeFor(c *Controller, opts TeamOptions) TeamRuntime {
	teamRuntimeRegistry.RLock()
	factory := teamRuntimeRegistry.factory
	teamRuntimeRegistry.RUnlock()
	if factory == nil {
		return nil
	}
	return factory(c, opts)
}

type teamBinding struct {
	mu      sync.Mutex
	runtime TeamRuntime
}

type teamInputKey struct{}

// WithTeamHostInput marks a turn context as a host-delivered team turn so its
// input message keeps host origin.
func WithTeamHostInput(ctx context.Context) context.Context {
	return context.WithValue(ctx, teamInputKey{}, true)
}

// ErrTeamUnbound is the refusal returned when a team action targets a session
// with no bound seat or no team module installed.
var ErrTeamUnbound = tool.Refusal{Code: "team.disabled", Message: "this session is not an agent on the user's team"}

func (c *Controller) teamRuntime() TeamRuntime {
	if c == nil {
		return nil
	}
	c.team.mu.Lock()
	defer c.team.mu.Unlock()
	return c.team.runtime
}

func (c *Controller) startTeam(options TeamOptions) {
	if options.Seat == nil {
		return
	}
	rt := teamRuntimeFor(c, options)
	if rt == nil {
		return
	}
	c.team.mu.Lock()
	c.team.runtime = rt
	c.team.mu.Unlock()
}

// BoundTeamSeat preserves the exact owner across controller rebuilds.
func (c *Controller) BoundTeamSeat() TeamSeat {
	if rt := c.teamRuntime(); rt != nil {
		return rt.BoundSeat()
	}
	return nil
}

// TeamPresetFingerprint describes the definition this runtime actually built.
func (c *Controller) TeamPresetFingerprint() string {
	if rt := c.teamRuntime(); rt != nil {
		return rt.PresetFingerprint()
	}
	return ""
}

func (c *Controller) withTeamTail(input string) (string, error) {
	rt := c.teamRuntime()
	if rt == nil {
		return input, nil
	}
	return rt.WithTail(input)
}

func (c *Controller) observeTeamEvent(e event.Event) {
	if rt := c.teamRuntime(); rt != nil {
		rt.ObserveEvent(e)
	}
}

func (c *Controller) runTeamInbox(ctx context.Context, env sessioninbox.PromptEnvelope, run func(context.Context) error) error {
	if rt := c.teamRuntime(); rt != nil {
		return rt.RunInbox(ctx, env, run)
	}
	return run(ctx)
}

// DeliverTeam acknowledges only the durable inbox commit. Dispatch runs off
// the delivery stack.
func (c *Controller) DeliverTeam(d TeamDelivery) error {
	rt := c.teamRuntime()
	if rt == nil {
		return ErrTeamUnbound
	}
	return rt.Deliver(d)
}

// RequestTeamApproval asks for a fresh human decision that auto/YOLO approval
// cannot answer. The optional team module uses it for persistent roster and
// shared-memory changes.
func (c *Controller) RequestTeamApproval(ctx context.Context, toolName, subject string, args json.RawMessage, reason string) (bool, error) {
	decision, err := c.requestApprovalDecisionWithOptions(ctx, toolName, subject, args, reason, approvalDecisionOptions{fresh: true, oneShotHuman: true})
	if err != nil {
		return false, err
	}
	return decision.allow, nil
}

// EffectiveApprovalMode returns the normalized permission preset currently in
// force, including any team-turn ceiling.
func (c *Controller) EffectiveApprovalMode() string { return c.effectiveApprovalMode() }

// HoldTeamCeiling temporarily narrows the effective permission preset for the
// admitted team turn without changing the user's persisted selection.
func (c *Controller) HoldTeamCeiling(ceiling string) func() { return c.holdTeamCeiling(ceiling) }

// IsClosed reports whether controller teardown has sealed turn admission.
func (c *Controller) IsClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// ScheduleInboxRuntimeReady queues the inbox dispatch notification without
// racing controller teardown.
func (c *Controller) ScheduleInboxRuntimeReady() {
	c.mu.Lock()
	if !c.closed {
		c.autosaveWG.Go(c.NotifyInboxRuntimeReady)
	}
	c.mu.Unlock()
}

// StricterApproval returns the narrower of two permission presets without
// widening either. The optional team runtime uses it to combine the user's
// selection with a delivery ceiling.
func StricterApproval(a, b string) string { return stricterApproval(a, b) }

// NotifyTeamMemory reports a host-observed result without starting a turn,
// approving a plan or arming a stopped Goal.
func (c *Controller) NotifyTeamMemory(note string) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink != nil {
		sink.Emit(event.Event{Kind: event.Notice, Text: note, Code: "team.memory_updated"})
	}
}
