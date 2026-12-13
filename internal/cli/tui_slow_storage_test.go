package cli

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWatchdogProgressWhileWritingDumpRevokesEscalation(t *testing.T) {
	for _, stage := range []string{"watchdog_stall", "watchdog_hard_kill", "watchdog_boot_stall"} {
		t.Run(stage, func(t *testing.T) {
			clock := &fakeWatchClock{now: time.Unix(1_700_000_000, 0)}
			d := newWatchdogForTest(t, clock)
			if stage != "watchdog_boot_stall" {
				d.NoteBooted()
				d.NoteRunning(func() {})
			}
			d.dumpFn = func(reason string) {
				if reason == stage {
					clock.now = clock.now.Add(3 * time.Second)
					if reason == "watchdog_boot_stall" {
						d.NoteBooted()
					} else {
						d.NoteActiveHeartbeat("agent:resumed")
					}
				}
			}
			clock.now = clock.now.Add(tuiWatchdogStall)
			d.onTick(clock.now)
			clock.now = clock.now.Add(tuiWatchdogCancelGrace)
			d.onTick(clock.now)
			wantCancel := int32(0)
			if stage == "watchdog_hard_kill" {
				wantCancel = 1
			}
			if d.killCalls.Load() != 0 || d.cancelCalls.Load() != wantCancel {
				t.Fatalf("recovered during %s, cancelled %d, killed %d", stage, d.cancelCalls.Load(), d.killCalls.Load())
			}
			if stage == "watchdog_stall" {
				// A suppressed cancellation cannot exhaust the turn's one
				// cancellation if it later genuinely stops progressing.
				d.dumpFn = func(string) {}
				for range int(tuiWatchdogStall / time.Second) {
					clock.now = clock.now.Add(time.Second)
					d.onTick(clock.now)
				}
				if d.cancelCalls.Load() != 1 {
					t.Fatal("failed to cancel the later stall")
				}
			}
		})
	}
}

func TestWatchdogRecoveredTurnIgnoresAlreadyQueuedShutdown(t *testing.T) {
	clock := &fakeWatchClock{now: time.Unix(1_700_000_000, 0)}
	d := newWatchdogForTest(t, clock)
	var pending *tuiShutdownCompletion
	var fallback func()
	d.afterFunc = func(_ time.Duration, f func()) { fallback = f }
	d.shutdownFn = func(c *tuiShutdownCompletion) { pending = c }
	d.killFn = func() { t.Fatal("fallback killed recovered session") }
	d.NoteBooted()
	d.NoteRunning(func() {})
	clock.now = clock.now.Add(tuiWatchdogStall)
	d.onTick(clock.now)
	clock.now = clock.now.Add(tuiWatchdogCancelGrace)
	d.onTick(clock.now)
	if pending == nil || fallback == nil {
		t.Fatal("watchdog did not request graceful shutdown")
	}
	d.NoteActiveHeartbeat("elapsed_tick")
	fallback()
	if _, cmd := (chatTUI{}).shutdownAndQuit(tuiShutdownMsg{completion: pending}); cmd != nil {
		t.Fatal("delayed shutdown message ended a recovered turn")
	}
}

func TestWatchdogLateBootRequestExpiresOnFirstProgress(t *testing.T) {
	clock := &fakeWatchClock{now: time.Unix(1_700_000_000, 0)}
	d := newWatchdogForTest(t, clock)
	var pending *tuiShutdownCompletion
	var fallback func()
	d.afterFunc = func(_ time.Duration, f func()) { fallback = f }
	d.shutdownFn = func(c *tuiShutdownCompletion) { pending = c }
	d.killFn = func() { t.Fatal("fallback killed a completed boot") }
	clock.now = clock.now.Add(tuiWatchdogStall)
	d.onTick(clock.now)
	if pending == nil || fallback == nil {
		t.Fatal("a stalled boot must still request shutdown")
	}
	d.NoteBooted()
	fallback()
	if _, cmd := (chatTUI{}).shutdownAndQuit(tuiShutdownMsg{completion: pending}); cmd != nil {
		t.Fatal("a queued shutdown outlived a recovered boot")
	}
}

func TestWatchdogConfigAndSampledHeartbeats(t *testing.T) {
	for _, value := range []string{"", "9s", "invalid", "0", "-2s"} {
		if watchdogTimeout(value) != tuiWatchdogStall {
			t.Fatalf("unexpected threshold for %q", value)
		}
	}
	clock := &fakeWatchClock{now: time.Unix(1_700_000_000, 0)}
	d := newWatchdogForTest(t, clock)
	var lines []string
	d.logFn = func(format string, args ...any) {
		if strings.HasPrefix(format, "heartbeat ") {
			lines = append(lines, fmt.Sprintf(format, args...))
		}
	}
	d.NoteBooted()
	for range 120 {
		clock.now = clock.now.Add(time.Second)
		d.onTick(clock.now)
	}
	if len(lines) != 2 {
		t.Fatalf("idle heartbeat lines over 120s = %d", len(lines))
	}
	d.stallTimeout = watchdogTimeout(" 45s ")
	d.NoteRunning(func() {})
	clock.now = clock.now.Add(time.Minute)
	d.NoteActiveHeartbeat("agent")
	d.onTick(clock.now.Add(-2 * time.Second))
	if strings.Contains(strings.Join(lines, "\n"), "age=-") {
		t.Fatal("negative progress age for delayed tick")
	}
	for range 44 {
		clock.now = clock.now.Add(time.Second)
		d.onTick(clock.now)
	}
	if d.cancelCalls.Load() != 0 {
		t.Fatal("cancelled before configured threshold")
	}
	clock.now = clock.now.Add(time.Second)
	d.onTick(clock.now)
	if d.cancelCalls.Load() != 1 {
		t.Fatal("configured threshold disabled stall detection")
	}
}

type stalledHeartbeatWriter struct {
	once             sync.Once
	started, release chan struct{}
}

func (w *stalledHeartbeatWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	return len(p), nil
}

func TestSlowWatchdogLogDoesNotBlockProgress(t *testing.T) {
	clock := &fakeWatchClock{now: time.Unix(1_700_000_000, 0)}
	d := newWatchdogForTest(t, clock)
	w := &stalledHeartbeatWriter{started: make(chan struct{}), release: make(chan struct{})}
	defer close(w.release)
	d.writer, d.logFn = w, nil
	d.startWatchLog()
	d.NoteBooted()
	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("log writer never started")
	}
	done := make(chan struct{})
	go func() {
		for range 80 {
			d.NoteRunning(nil)
			d.NoteActiveHeartbeat("elapsed_tick")
			d.onTick(clock.now)
			d.NoteIdle()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("full diagnostic queue blocked lifecycle progress")
	}
}
