package engine

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/eventwire"
)

// EventKind names the public event contract. Values match the shared wire
// names used by other Deepzora frontends.
type EventKind string

const (
	EventTurnStarted     EventKind = "turn_started"
	EventReasoning       EventKind = "reasoning"
	EventText            EventKind = "text"
	EventMessage         EventKind = "message"
	EventToolDispatch    EventKind = "tool_dispatch"
	EventToolStarted     EventKind = "tool_started"
	EventToolResult      EventKind = "tool_result"
	EventToolProgress    EventKind = "tool_progress"
	EventNotice          EventKind = "notice"
	EventApprovalRequest EventKind = "approval_request"
	EventAskRequest      EventKind = "ask_request"
	EventTurnDone        EventKind = "turn_done"
	EventUsage           EventKind = "usage"
	EventPhase           EventKind = "phase"
)

// ToolEvent carries the stable projection of a tool lifecycle event.
type ToolEvent struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	Args       string `json:"args,omitempty"`
	Output     string `json:"output,omitempty"`
	Err        string `json:"err,omitempty"`
	ReadOnly   bool   `json:"readOnly,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Partial    bool   `json:"partial,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// Approval is a pending decision the host must answer through Session.Approve.
type Approval struct {
	ID       string          `json:"id"`
	Tool     string          `json:"tool,omitempty"`
	Subject  string          `json:"subject,omitempty"`
	Reason   string          `json:"reason,omitempty"`
	RawInput json.RawMessage `json:"rawInput,omitempty"`
	Fresh    bool            `json:"fresh,omitempty"`
	Kind     string          `json:"kind,omitempty"`
	TurnID   string          `json:"turnId,omitempty"`
}

// ApprovalScope selects how long an allowed decision lasts.
type ApprovalScope string

const (
	ApprovalScopeOnce    ApprovalScope = "once"
	ApprovalScopeSession ApprovalScope = "session"
)

// ApprovalDecision answers one pending approval.
type ApprovalDecision struct {
	Allow bool          `json:"allow"`
	Scope ApprovalScope `json:"scope,omitempty"`
}

// AskOption is one selectable answer option.
type AskOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AskQuestion is one structured question in an AskRequest.
type AskQuestion struct {
	ID      string      `json:"id"`
	Header  string      `json:"header,omitempty"`
	Prompt  string      `json:"prompt"`
	Options []AskOption `json:"options,omitempty"`
	Multi   bool        `json:"multi,omitempty"`
}

// Ask is a pending structured question answered through Session.Answer.
type Ask struct {
	ID        string        `json:"id"`
	TurnID    string        `json:"turnId,omitempty"`
	Questions []AskQuestion `json:"questions"`
}

// AskAnswer answers one AskQuestion.
type AskAnswer struct {
	QuestionID string   `json:"questionId"`
	Selected   []string `json:"selected"`
}

// Usage is one model-usage accounting event.
type Usage struct {
	PromptTokens     int    `json:"promptTokens,omitempty"`
	CompletionTokens int    `json:"completionTokens,omitempty"`
	TotalTokens      int    `json:"totalTokens,omitempty"`
	CacheHitTokens   int    `json:"cacheHitTokens,omitempty"`
	CacheMissTokens  int    `json:"cacheMissTokens,omitempty"`
	ReasoningTokens  int    `json:"reasoningTokens,omitempty"`
	Source           string `json:"source,omitempty"`
}

// Event is one ordered increment of a session's event stream. Every event
// carries the engine instance, session, and (when a task is active) task
// identities plus a monotonically increasing sequence number.
type Event struct {
	InstanceID string            `json:"instanceId"`
	SessionID  string            `json:"sessionId"`
	TaskID     string            `json:"taskId,omitempty"`
	TurnID     string            `json:"turnId,omitempty"`
	Sequence   uint64            `json:"sequence"`
	Kind       EventKind         `json:"kind"`
	Text       string            `json:"text,omitempty"`
	Reasoning  string            `json:"reasoning,omitempty"`
	Detail     string            `json:"detail,omitempty"`
	Code       string            `json:"code,omitempty"`
	Tool       *ToolEvent        `json:"tool,omitempty"`
	Approval   *Approval         `json:"approval,omitempty"`
	Ask        *Ask              `json:"ask,omitempty"`
	Usage      *Usage            `json:"usage,omitempty"`
	Extension  *ExtensionSurface `json:"extension,omitempty"`
	Err        error             `json:"-"`
	Cancelled  bool              `json:"cancelled,omitempty"`
	Final      bool              `json:"final,omitempty"`
}

type sessionSink struct{ s *Session }

func (s *sessionSink) Emit(ev event.Event) { s.s.handleEvent(ev) }

func (s *Session) handleEvent(ev event.Event) {
	s.mu.Lock()
	switch ev.Kind {
	case event.TurnStarted:
		s.currentText = ""
		s.lastDone = event.Event{}
		s.hasDone = false
	case event.Text:
		s.currentText += ev.Text
	case event.Message:
		if ev.Text != "" {
			s.currentText = ev.Text
		}
	case event.TurnDone:
		s.lastDone = ev
		s.hasDone = true
	}
	taskID := ""
	if s.active != nil {
		taskID = s.active.id
	}
	s.mu.Unlock()
	s.engine.emit(s.engine.publicEvent(s, taskID, ev))
}

func (e *Engine) publicEvent(s *Session, taskID string, ev event.Event) Event {
	name, ok := eventwire.KindName(ev.Kind)
	if !ok {
		name = fmt.Sprintf("kind_%d", int(ev.Kind))
	}
	pub := Event{
		InstanceID: e.instanceID,
		SessionID:  s.id,
		TaskID:     taskID,
		TurnID:     ev.TurnID,
		Sequence:   e.sequence.Add(1),
		Kind:       EventKind(name),
		Text:       ev.Text,
		Reasoning:  ev.Reasoning,
		Detail:     ev.Detail,
		Code:       ev.Code,
		Err:        ev.Err,
		Cancelled:  ev.Cancelled,
		Final:      ev.Kind == event.TurnDone,
	}
	if ev.Tool.ID != "" || ev.Tool.Name != "" {
		pub.Tool = &ToolEvent{
			ID: ev.Tool.ID, Name: ev.Tool.Name, Args: ev.Tool.Args,
			Output: ev.Tool.Output, Err: ev.Tool.Err, ReadOnly: ev.Tool.ReadOnly,
			Truncated: ev.Tool.Truncated, Partial: ev.Tool.Partial, DurationMs: ev.Tool.DurationMs,
		}
	}
	if ev.Kind == event.ApprovalRequest {
		pub.Approval = &Approval{
			ID: ev.Approval.ID, Tool: ev.Approval.Tool, Subject: ev.Approval.Subject,
			Reason: ev.Approval.Reason, RawInput: append(json.RawMessage(nil), ev.Approval.RawInput...),
			Fresh: ev.Approval.Fresh, Kind: ev.Approval.Kind, TurnID: ev.Approval.TurnID,
		}
	}
	if ev.Kind == event.AskRequest {
		ask := &Ask{ID: ev.Ask.ID, TurnID: ev.Ask.TurnID}
		for _, q := range ev.Ask.Questions {
			pq := AskQuestion{ID: q.ID, Header: q.Header, Prompt: q.Prompt, Multi: q.Multi}
			for _, o := range q.Options {
				pq.Options = append(pq.Options, AskOption{Label: o.Label, Description: o.Description})
			}
			ask.Questions = append(ask.Questions, pq)
		}
		pub.Ask = ask
	}
	if (ev.Kind == event.ExtensionSurface || ev.Kind == event.ExtensionStatus) && ev.Extension != nil {
		pub.Extension = publicExtensionSurface(eventwire.ToWireExtensionSurface(ev.Extension))
	}
	if ev.Usage != nil {
		pub.Usage = &Usage{
			PromptTokens: ev.Usage.PromptTokens, CompletionTokens: ev.Usage.CompletionTokens,
			TotalTokens: ev.Usage.TotalTokens, CacheHitTokens: ev.Usage.CacheHitTokens,
			CacheMissTokens: ev.Usage.CacheMissTokens, ReasoningTokens: ev.Usage.ReasoningTokens,
			Source: ev.UsageSource,
		}
	}
	return pub
}

type subscriber struct {
	id        uint64
	sessionID string
	out       chan Event

	mu        sync.Mutex
	queue     []Event
	closed    bool
	wake      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func newSubscriber(id uint64, sessionID string, buffer int) *subscriber {
	return &subscriber{
		id: id, sessionID: sessionID,
		out:  make(chan Event, buffer),
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
	}
}

func (s *subscriber) enqueue(ev Event) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.queue = append(s.queue, ev)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *subscriber) close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.done)
	})
}

func (s *subscriber) run() {
	defer close(s.out)
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			select {
			case <-s.wake:
				continue
			case <-s.done:
				return
			}
		}
		ev := s.queue[0]
		s.queue[0] = Event{}
		s.queue = s.queue[1:]
		s.mu.Unlock()
		select {
		case s.out <- ev:
		case <-s.done:
			return
		}
	}
}

func (e *Engine) subscribe(buffer int, sessionID string) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 64
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		closed := make(chan Event)
		close(closed)
		return closed, func() {}
	}
	e.nextSubID++
	id := e.nextSubID
	sub := newSubscriber(id, sessionID, buffer)
	e.subs[id] = sub
	e.mu.Unlock()
	go sub.run()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			e.mu.Lock()
			delete(e.subs, id)
			e.mu.Unlock()
			sub.close()
		})
	}
	return sub.out, cancel
}

func (e *Engine) emit(ev Event) {
	e.mu.Lock()
	subs := make([]*subscriber, 0, len(e.subs))
	for _, sub := range e.subs {
		if sub.sessionID == "" || sub.sessionID == ev.SessionID {
			subs = append(subs, sub)
		}
	}
	e.mu.Unlock()
	for _, sub := range subs {
		sub.enqueue(ev)
	}
}

// ExtensionSurface is the public structured-UI projection of an extension
// sidecar publication. The same eventwire JSON shape is available to
// independent Go SDK hosts and non-Go hosts; custom panels carry only
// host-drawn standard components and declared action references.
type ExtensionSurface struct {
	PluginID       string                 `json:"pluginId"`
	SurfaceID      string                 `json:"surfaceId"`
	SessionID      string                 `json:"sessionId,omitempty"`
	Generation     uint64                 `json:"generation,omitempty"`
	FormInstanceID string                 `json:"formInstanceId,omitempty"`
	Kind           string                 `json:"kind"`
	Status         *ExtensionStatus       `json:"status,omitempty"`
	Card           *ExtensionCard         `json:"card,omitempty"`
	Form           *ExtensionForm         `json:"form,omitempty"`
	Notification   *ExtensionNotification `json:"notification,omitempty"`
	Panel          *ExtensionPanel        `json:"panel,omitempty"`
}

type ExtensionStatus struct {
	Label    string   `json:"label"`
	Detail   string   `json:"detail,omitempty"`
	Severity string   `json:"severity,omitempty"`
	Progress *float64 `json:"progress,omitempty"`
}

type ExtensionActionRef struct {
	ActionID string `json:"actionId"`
	Label    string `json:"label"`
}

type ExtensionKeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type ExtensionCard struct {
	Title    string               `json:"title,omitempty"`
	Markdown string               `json:"markdown,omitempty"`
	Text     string               `json:"text,omitempty"`
	Fields   []ExtensionKeyValue  `json:"fields,omitempty"`
	Progress *float64             `json:"progress,omitempty"`
	Actions  []ExtensionActionRef `json:"actions,omitempty"`
}

type ExtensionFormField struct {
	Key      string          `json:"key"`
	Label    string          `json:"label,omitempty"`
	Kind     string          `json:"kind,omitempty"`
	Options  []string        `json:"options,omitempty"`
	Default  json.RawMessage `json:"default,omitempty"`
	Required bool            `json:"required,omitempty"`
}

type ExtensionForm struct {
	Title   string               `json:"title,omitempty"`
	Message string               `json:"message,omitempty"`
	Fields  []ExtensionFormField `json:"fields"`
}

type ExtensionNotification struct {
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Severity string `json:"severity,omitempty"`
}

type ExtensionPanel struct {
	Title       string                 `json:"title,omitempty"`
	Description string                 `json:"description,omitempty"`
	Items       []ExtensionPanelItem   `json:"items"`
	Buckets     []ExtensionPanelBucket `json:"buckets,omitempty"`
	Draggable   bool                   `json:"draggable,omitempty"`
	Actions     []ExtensionActionRef   `json:"actions,omitempty"`
}

type ExtensionPanelItem struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Bucket string `json:"bucket,omitempty"`
}

type ExtensionPanelBucket struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

func publicExtensionSurface(in *eventwire.ExtensionSurface) *ExtensionSurface {
	if in == nil {
		return nil
	}
	out := &ExtensionSurface{
		PluginID: in.PluginID, SurfaceID: in.SurfaceID, SessionID: in.SessionID,
		Generation: in.Generation, FormInstanceID: in.FormInstanceID, Kind: in.Kind,
	}
	if in.Status != nil {
		out.Status = &ExtensionStatus{Label: in.Status.Label, Detail: in.Status.Detail, Severity: in.Status.Severity, Progress: in.Status.Progress}
	}
	if in.Card != nil {
		out.Card = &ExtensionCard{Title: in.Card.Title, Markdown: in.Card.Markdown, Text: in.Card.Text, Progress: in.Card.Progress}
		for _, f := range in.Card.Fields {
			out.Card.Fields = append(out.Card.Fields, ExtensionKeyValue{Key: f.Key, Value: f.Value})
		}
		for _, a := range in.Card.Actions {
			out.Card.Actions = append(out.Card.Actions, ExtensionActionRef{ActionID: a.ActionID, Label: a.Label})
		}
	}
	if in.Form != nil {
		out.Form = &ExtensionForm{Title: in.Form.Title, Message: in.Form.Message, Fields: []ExtensionFormField{}}
		for _, f := range in.Form.Fields {
			out.Form.Fields = append(out.Form.Fields, ExtensionFormField{Key: f.Key, Label: f.Label, Kind: f.Kind, Options: append([]string(nil), f.Options...), Default: append(json.RawMessage(nil), f.Default...), Required: f.Required})
		}
	}
	if in.Notification != nil {
		out.Notification = &ExtensionNotification{Title: in.Notification.Title, Body: in.Notification.Body, Severity: in.Notification.Severity}
	}
	if in.Panel != nil {
		out.Panel = &ExtensionPanel{Title: in.Panel.Title, Description: in.Panel.Description, Draggable: in.Panel.Draggable, Items: []ExtensionPanelItem{}, Buckets: []ExtensionPanelBucket{}}
		for _, item := range in.Panel.Items {
			out.Panel.Items = append(out.Panel.Items, ExtensionPanelItem{ID: item.ID, Label: item.Label, Detail: item.Detail, Bucket: item.Bucket})
		}
		for _, bucket := range in.Panel.Buckets {
			out.Panel.Buckets = append(out.Panel.Buckets, ExtensionPanelBucket{ID: bucket.ID, Label: bucket.Label})
		}
		for _, action := range in.Panel.Actions {
			out.Panel.Actions = append(out.Panel.Actions, ExtensionActionRef{ActionID: action.ActionID, Label: action.Label})
		}
	}
	return out
}
