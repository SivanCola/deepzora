package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/session"
	internaltool "github.com/SivanCola/deepzora/internal/tool"
)

// SessionOptions configures NewSession.
type SessionOptions struct {
	// ID optionally pins the durable session identity. Empty allocates one.
	ID string
	// Preset optionally selects a named agent preset for a new session.
	Preset string
}

// SessionInfo is one durable session catalog entry.
type SessionInfo struct {
	ID        string    `json:"id"`
	Title     string    `json:"title,omitempty"`
	CWD       string    `json:"cwd,omitempty"`
	Turns     int       `json:"turns"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Message is one transcript message exposed by Session.Messages.
type Message struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Reasoning string `json:"reasoning,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
}

// SessionStatus is a point-in-time view used to inspect a session after a
// submitted task's original response was lost.
type SessionStatus struct {
	ID           string `json:"id"`
	Closed       bool   `json:"closed"`
	ActiveTaskID string `json:"activeTaskId,omitempty"`
	Running      bool   `json:"running"`
	Turn         int    `json:"turn"`
}

// Session is one open durable conversation owned by an Engine.
type Session struct {
	engine    *Engine
	ctrl      *control.Controller
	id        string
	ref       session.SessionRef
	workspace string

	mu          sync.Mutex
	closed      bool
	active      *Task
	tasks       map[string]*Task
	currentText string
	lastDone    event.Event
	hasDone     bool

	closeOnce sync.Once
	closeErr  error
}

func (e *Engine) buildSessionController(ctx context.Context, sink event.Sink, presetSource *session.SessionRef, preset string) (*control.Controller, error) {
	cfg, _, err := buildEngineConfig(e.opts)
	if err != nil {
		return nil, err
	}
	opts := boot.Options{
		Paths:                   e.paths,
		WorkspaceRoot:           e.opts.Workspace,
		ConfigSnapshot:          cfg,
		Model:                   cfg.DefaultModel,
		RequireKey:              true,
		Sink:                    sink,
		SessionDir:              e.paths.SessionDir,
		SessionService:          e.service,
		SessionCreateService:    e.service,
		Stderr:                  e.opts.Stderr,
		LookupEnv:               e.opts.LookupEnv,
		ApprovalTimeout:         e.opts.ApprovalTimeout,
		MaxSteps:                e.opts.MaxSteps,
		DisableSkillWatch:       !e.opts.EnableSkillWatch,
		DisableFullTrustPlugins: e.opts.DisableFullTrustPlugins,
		HeadlessApprovalMode:    e.opts.PermissionMode,
		AgentPresetSource:       presetSource,
		ModuleResolver: func(cfg *config.Config) *modules.Selection {
			s := modules.ResolveAt(e.paths.HomeDir, e.paths.MemoryDir, cfg)
			return &s
		},
	}
	if len(e.opts.MCPServers) > 0 {
		extra := make([]plugin.Spec, 0, len(e.opts.MCPServers))
		for _, server := range e.opts.MCPServers {
			extra = append(extra, plugin.Spec{
				Name:       server.Name,
				Type:       server.Type,
				URL:        server.URL,
				Command:    server.Command,
				Args:       append([]string(nil), server.Args...),
				Env:        cloneServerMap(server.Env),
				Headers:    cloneServerMap(server.Headers),
				Dir:        server.Dir,
				Authorized: true,
			})
		}
		opts.ExtraPlugins = extra
	}
	if len(e.opts.ExtraTools) > 0 {
		extras := make([]internaltool.Tool, 0, len(e.opts.ExtraTools))
		for _, spec := range e.opts.ExtraTools {
			extras = append(extras, localToolAdapter{spec: spec})
		}
		opts.ExtraTools = extras
	}
	if preset != "" {
		opts.AgentPreset = preset
	}
	if e.opts.ToolCeiling != nil {
		opts.ToolCeiling = append([]string{}, e.opts.ToolCeiling...)
		if opts.ToolCeiling == nil {
			opts.ToolCeiling = []string{}
		}
	}
	if e.opts.BuiltinTools != nil {
		enabled := append([]string{}, e.opts.BuiltinTools...)
		if enabled == nil {
			enabled = []string{}
		}
		opts.BuiltinTools = &boot.BuiltinToolSelection{Enabled: enabled}
	}
	ctrl, err := boot.Build(ctx, opts)
	if err != nil {
		return nil, err
	}
	ctrl.EnableInteractiveApproval()
	ctrl.SetToolApprovalMode(e.opts.PermissionMode)
	return ctrl, nil
}

// NewSession creates and opens a fresh durable session.
func (e *Engine) NewSession(ctx context.Context, sopts SessionOptions) (*Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, ErrClosed
	}
	e.mu.Unlock()
	s := &Session{
		engine:    e,
		workspace: e.opts.Workspace,
		tasks:     map[string]*Task{},
	}
	ctrl, err := e.buildSessionController(ctx, &sessionSink{s: s}, nil, sopts.Preset)
	if err != nil {
		return nil, err
	}
	ref, err := ctrl.EnsureSession(ctx, session.CreateOptions{
		SessionID: strings.TrimSpace(sopts.ID), CWD: e.opts.Workspace, Origin: session.SessionOriginNew,
	})
	if err != nil {
		ctrl.Close()
		<-ctrl.Closed()
		return nil, err
	}
	s.ctrl = ctrl
	s.id = ref.SessionID
	s.ref = ref
	if err := e.registerSession(s); err != nil {
		ctrl.Close()
		<-ctrl.Closed()
		_ = e.service.Close(context.Background(), ref)
		return nil, err
	}
	return s, nil
}

// OpenSession resumes an existing durable session by ID.
func (e *Engine) OpenSession(ctx context.Context, id string) (*Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("engine: session id is required")
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, ErrClosed
	}
	if _, exists := e.sessions[id]; exists {
		e.mu.Unlock()
		return nil, ErrSessionOpen
	}
	e.mu.Unlock()
	ref := session.SessionRef{HostID: e.hostID, SessionID: id}
	if _, err := e.service.Query().Snapshot(ctx, ref); err != nil {
		return nil, err
	}
	s := &Session{
		engine:    e,
		id:        id,
		ref:       ref,
		workspace: e.opts.Workspace,
		tasks:     map[string]*Task{},
	}
	ctrl, err := e.buildSessionController(ctx, &sessionSink{s: s}, &ref, "")
	if err != nil {
		return nil, err
	}
	if _, err := ctrl.OpenSessionFromService(ctx, e.service, ref); err != nil {
		ctrl.Close()
		<-ctrl.Closed()
		return nil, err
	}
	s.ctrl = ctrl
	if err := e.registerSession(s); err != nil {
		ctrl.Close()
		<-ctrl.Closed()
		return nil, err
	}
	return s, nil
}

func (e *Engine) registerSession(s *Session) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrClosed
	}
	if _, exists := e.sessions[s.id]; exists {
		return ErrSessionOpen
	}
	e.sessions[s.id] = s
	return nil
}

func (e *Engine) removeSession(id string, s *Session) {
	e.mu.Lock()
	if e.sessions[id] == s {
		delete(e.sessions, id)
	}
	e.mu.Unlock()
}

// Session returns an open session by ID.
func (e *Engine) Session(id string) (*Session, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.sessions[id]
	return s, ok
}

// Sessions lists durable sessions in this engine's isolated store.
func (e *Engine) Sessions(ctx context.Context) ([]SessionInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var out []SessionInfo
	cursor := ""
	for {
		page, err := e.service.Query().List(ctx, cursor, 100)
		if err != nil {
			return nil, err
		}
		for _, info := range page.Sessions {
			out = append(out, SessionInfo{
				ID: info.SessionID, Title: info.Title, CWD: info.CWD,
				Turns: info.Turns, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt,
			})
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return out, nil
}

// ID returns the durable session identity.
func (s *Session) ID() string { return s.id }

// Workspace returns the project root this session operates in.
func (s *Session) Workspace() string { return s.workspace }

// Subscribe streams events for this session only.
func (s *Session) Subscribe(buffer int) (<-chan Event, func()) {
	return s.engine.subscribe(buffer, s.id)
}

// Submit starts one foreground task and returns immediately. The session admits
// one task at a time; use Task.Wait, Task.Status or Session.Task to observe it.
func (s *Session) Submit(ctx context.Context, input string) (*Task, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(input) == "" {
		return nil, errors.New("engine: input is required")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrSessionClosed
	}
	if s.active != nil {
		s.mu.Unlock()
		return nil, ErrSessionRunning
	}
	id := fmt.Sprintf("task-%d", s.engine.nextTaskID.Add(1))
	task := newTask(s, id)
	s.active = task
	s.tasks[id] = task
	s.currentText = ""
	s.lastDone = event.Event{}
	s.hasDone = false
	s.mu.Unlock()
	go s.runTask(task, input)
	return task, nil
}

// Run submits one task and waits for its settlement. Cancelling ctx cancels the
// task and waits for its single final settlement before returning ctx.Err().
func (s *Session) Run(ctx context.Context, input string) (TaskResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	task, err := s.Submit(ctx, input)
	if err != nil {
		return TaskResult{}, err
	}
	result, waitErr := task.Wait(ctx)
	if ctx.Err() != nil {
		_ = task.Cancel()
		result, _ = task.Wait(context.Background())
		return result, ctx.Err()
	}
	return result, waitErr
}

func (s *Session) runTask(task *Task, input string) {
	task.setRunning()
	runErr := s.ctrl.Run(context.Background(), input)
	s.mu.Lock()
	active := s.active == task
	if active {
		s.active = nil
	}
	done := s.lastDone
	hasDone := s.hasDone
	partial := s.currentText
	s.mu.Unlock()
	_ = active
	text := lastAssistantText(s.ctrl.History())
	if strings.TrimSpace(text) == "" {
		text = partial
	}
	result := TaskResult{TaskID: task.id, SessionID: s.id, Text: text}
	switch {
	case task.cancelRequested() || (hasDone && done.Cancelled) || errors.Is(runErr, context.Canceled):
		result.Status = TaskCancelled
		result.Cancelled = true
		result.Err = ErrTaskCancelled
	case runErr != nil:
		result.Status = TaskFailed
		result.Err = runErr
	case hasDone && done.Err != nil:
		result.Status = TaskFailed
		result.Err = done.Err
	default:
		result.Status = TaskCompleted
	}
	task.settle(result)
}

func lastAssistantText(messages []provider.Message) string {
	for _, v := range slices.Backward(messages) {
		m := v
		if m.Role == provider.RoleUser {
			return ""
		}
		if m.Role == provider.RoleAssistant && strings.TrimSpace(m.Content) != "" {
			return m.Content
		}
	}
	return ""
}

// Approve answers a pending ApprovalRequest. ApprovalScopeSession grants the
// permission for the rest of this session; the default scope is once.
func (s *Session) Approve(ctx context.Context, id string, decision ApprovalDecision) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(id) == "" {
		return errors.New("engine: approval id is required")
	}
	scope := decision.Scope
	if scope == "" {
		scope = ApprovalScopeOnce
	}
	if scope != ApprovalScopeOnce && scope != ApprovalScopeSession {
		return fmt.Errorf("engine: invalid approval scope %q", decision.Scope)
	}
	s.mu.Lock()
	closed := s.closed
	ctrl := s.ctrl
	s.mu.Unlock()
	if closed || ctrl == nil {
		return ErrSessionClosed
	}
	return ctrl.ApproveChecked(id, decision.Allow, scope == ApprovalScopeSession, false)
}

// Answer replies to an AskRequest.
func (s *Session) Answer(ctx context.Context, id string, answers []AskAnswer) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(id) == "" {
		return errors.New("engine: ask id is required")
	}
	s.mu.Lock()
	closed := s.closed
	ctrl := s.ctrl
	s.mu.Unlock()
	if closed || ctrl == nil {
		return ErrSessionClosed
	}
	converted := make([]event.AskAnswer, 0, len(answers))
	for _, a := range answers {
		converted = append(converted, event.AskAnswer{QuestionID: a.QuestionID, Selected: append([]string(nil), a.Selected...)})
	}
	return ctrl.AnswerQuestionChecked(id, converted)
}

// Cancel stops the active task, if any. An idle session accepts cancellation
// idempotently and a repeated cancel has no additional effect.
func (s *Session) Cancel() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrSessionClosed
	}
	active := s.active
	ctrl := s.ctrl
	s.mu.Unlock()
	if active != nil {
		return active.Cancel()
	}
	if ctrl != nil {
		ctrl.CancelSessionFrom("sdk")
	}
	return nil
}

// Task returns a task by ID, including a settled task whose original response
// was lost.
func (s *Session) Task(id string) (*Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	return t, ok
}

// CurrentTask returns the task currently running, if any.
func (s *Session) CurrentTask() (*Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active, s.active != nil
}

// Status reports the current session state for status queries after a lost response.
func (s *Session) Status() SessionStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := SessionStatus{ID: s.id, Closed: s.closed}
	if s.active != nil {
		status.ActiveTaskID = s.active.id
		status.Running = true
	}
	if s.ctrl != nil {
		status.Turn = s.ctrl.Turn()
	}
	return status
}

// Messages returns a copy of the transcript messages currently in memory.
func (s *Session) Messages() []Message {
	s.mu.Lock()
	ctrl := s.ctrl
	s.mu.Unlock()
	if ctrl == nil {
		return nil
	}
	history := ctrl.History()
	out := make([]Message, 0, len(history))
	for _, m := range history {
		out = append(out, Message{Role: string(m.Role), Content: m.Content, Reasoning: m.ReasoningContent, CreatedAt: m.CreatedAt})
	}
	return out
}

// Close cancels active work, releases controller resources, closes the durable
// session writer, and removes it from the engine. It is idempotent.
func (s *Session) Close(ctx context.Context) error {
	return s.closeWithContext(ctx)
}

func (s *Session) closeWithContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		active := s.active
		ctrl := s.ctrl
		s.mu.Unlock()
		if active != nil {
			_ = active.Cancel()
		}
		var errs []error
		if ctrl != nil {
			ctrl.Close()
			select {
			case <-ctrl.Closed():
			case <-ctx.Done():
				errs = append(errs, ctx.Err())
			}
		}
		if active != nil && !active.terminal() {
			active.settle(TaskResult{TaskID: active.id, SessionID: s.id, Status: TaskCancelled, Cancelled: true, Err: ErrTaskCancelled})
		}
		if s.ref.SessionID != "" {
			if err := s.engine.service.Close(ctx, s.ref); err != nil && !errors.Is(err, session.ErrSessionNotRunning) {
				errs = append(errs, err)
			}
		}
		s.engine.removeSession(s.id, s)
		s.closeErr = errors.Join(errs...)
	})
	return s.closeErr
}
