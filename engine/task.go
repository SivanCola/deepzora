package engine

import (
	"context"
	"sync"
)

// TaskStatus is the single-settlement lifecycle of one submitted task.
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskRunning   TaskStatus = "running"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
	TaskCancelled TaskStatus = "cancelled"
)

// TaskResult is the stable, once-settled outcome of a Task.
type TaskResult struct {
	TaskID    string     `json:"taskId"`
	SessionID string     `json:"sessionId"`
	Status    TaskStatus `json:"status"`
	Text      string     `json:"text,omitempty"`
	Cancelled bool       `json:"cancelled,omitempty"`
	Err       error      `json:"-"`
}

// Task is the observable handle for one submitted turn. Its settlement happens
// exactly once even when completion, cancellation, and close race.
type Task struct {
	id      string
	session *Session

	mu                  sync.Mutex
	status              TaskStatus
	result              TaskResult
	cancelRequestedFlag bool

	done       chan struct{}
	settleOnce sync.Once
}

func newTask(s *Session, id string) *Task {
	return &Task{id: id, session: s, status: TaskPending, done: make(chan struct{})}
}

// ID returns the stable task identity.
func (t *Task) ID() string { return t.id }

// SessionID returns the owning session identity.
func (t *Task) SessionID() string { return t.session.id }

// Status reports the current lifecycle state.
func (t *Task) Status() TaskStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

// Done closes once the task has settled.
func (t *Task) Done() <-chan struct{} { return t.done }

// Result returns the settled outcome without blocking. The boolean is false
// while the task is still pending or running.
func (t *Task) Result() (TaskResult, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !taskTerminal(t.status) {
		return TaskResult{}, false
	}
	return t.result, true
}

// Wait blocks until the task settles or ctx ends. ctx ending does not cancel the
// task; use Cancel or Session.Run when cancellation is desired.
func (t *Task) Wait(ctx context.Context) (TaskResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-t.done:
		result, _ := t.Result()
		return result, result.Err
	case <-ctx.Done():
		return TaskResult{}, ctx.Err()
	}
}

// Cancel requests cancellation. Repeated or settled cancellation is a no-op.
func (t *Task) Cancel() error {
	t.mu.Lock()
	if taskTerminal(t.status) {
		t.mu.Unlock()
		return nil
	}
	t.cancelRequestedFlag = true
	t.mu.Unlock()
	t.session.cancelActive()
	return nil
}

func (s *Session) cancelActive() {
	s.mu.Lock()
	ctrl := s.ctrl
	s.mu.Unlock()
	if ctrl != nil {
		ctrl.CancelSessionFrom("sdk")
	}
}

func (t *Task) setRunning() {
	t.mu.Lock()
	if t.status == TaskPending {
		t.status = TaskRunning
	}
	t.mu.Unlock()
}

func (t *Task) cancelRequested() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cancelRequestedFlag
}

func (t *Task) terminal() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return taskTerminal(t.status)
}

func (t *Task) settle(result TaskResult) {
	t.settleOnce.Do(func() {
		status := result.Status
		if status == "" {
			status = TaskCompleted
		}
		result.Status = status
		t.mu.Lock()
		t.status = status
		t.result = result
		t.mu.Unlock()
		close(t.done)
	})
}

func taskTerminal(status TaskStatus) bool {
	return status == TaskCompleted || status == TaskFailed || status == TaskCancelled
}
