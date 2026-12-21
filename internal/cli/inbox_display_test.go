package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
)

// A durable snapshot can wait on the filesystem and recover pending work.
// Neither rendering nor its measurement pass is allowed to call it.
type renderInboxGuard struct{ control.SessionAPI }

func (renderInboxGuard) InboxSnapshot() sessioninbox.InboxSnapshot {
	panic("render opened the durable inbox")
}

func (renderInboxGuard) RefreshInboxDisplay() {
	panic("render synchronously refreshed the inbox")
}

func TestEmptyQueueCursorKeysAvoidDisk(t *testing.T) {
	m := newInboxTestChatTUI(t)
	m.state = tuiRunning
	m.ctrl = renderInboxGuard{m.ctrl}
	m.input.SetValue("first\nsecond")
	for _, code := range []rune{tea.KeyUp, tea.KeyDown} {
		next, _ := m.Update(tea.KeyPressMsg{Code: code})
		m = next.(chatTUI)
	}
	if m.input.Value() != "first\nsecond" || m.queueEditCursor >= 0 {
		t.Fatal("ordinary cursor movement changed the draft")
	}
}

func TestInboxDrawingAndMeasurementUsePublishedDisplay(t *testing.T) {
	m := newInboxTestChatTUI(t)
	m.state = tuiRunning
	m.seedInbox("first", "second", "third", "fourth")
	if err := m.ctrl.SetInboxPaused(true); err != nil {
		t.Fatal(err)
	}
	m.ctrl = renderInboxGuard{m.ctrl}
	for range 10 {
		if text := m.runningWorkingLine(false, false); !strings.Contains(text, "4 in inbox (paused)") {
			t.Fatalf("working line %q", text)
		}
		if text := m.renderQueueIndicator(); !strings.Contains(text, "third") ||
			!strings.Contains(text, "+1 more") || strings.Contains(text, "fourth") || !strings.Contains(text, "paused") {
			t.Fatalf("unexpected shelf %q", text)
		}
		if rows := m.computeStatusLineCount(80); rows < 1 {
			t.Fatal("status block disappeared")
		}
		_ = m.View()
	}
}

func TestInboxEditNeverTargetsReplacementRow(t *testing.T) {
	m := newInboxTestChatTUI(t)
	m.state = tuiRunning
	m.seedInbox("one", "two")
	if !m.navigateQueue(-1) {
		t.Fatal("could not select last item")
	}
	if err := m.ctrl.DeleteInboxItem(m.inboxSelectedID); err != nil {
		t.Fatal(err)
	}
	m.seedInbox("replacement")
	m.input.SetValue("keep this draft")
	model, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = model.(chatTUI)
	if rows := m.inboxBodies(); len(rows) != 2 || rows[1] != "replacement" || m.input.Value() != "keep this draft" {
		t.Fatalf("queue %v, composer %q", rows, m.input.Value())
	}
}

func BenchmarkInboxStatusFrame(b *testing.B) {
	m := newInboxTestChatTUI(b)
	m.state = tuiRunning
	m.seedInbox("first", "second", "third", "fourth")
	b.ReportAllocs()
	for b.Loop() {
		_ = m.computeStatusLineCount(80)
		_ = m.runningWorkingLine(false, false)
		_ = m.renderQueueIndicator()
	}
}
