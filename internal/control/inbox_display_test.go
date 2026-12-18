package control

import (
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
)

func TestInboxDisplayDoesNotOpenOrWaitForRetiringStore(t *testing.T) {
	c := newCurrentOwnedTestController(t, Options{SessionDir: t.TempDir(), Sink: event.Discard})
	rec, err := c.EnqueueInbox(InboxRequest{Submit: "bound to first session"})
	if err != nil {
		t.Fatal(err)
	}
	c.inbox.mu.Lock()
	result := make(chan sessioninbox.DisplaySnapshot, 1)
	go func() { result <- c.InboxDisplay() }()
	select {
	case view := <-result:
		c.inbox.mu.Unlock()
		if view.Count != 1 || view.Head[0].ID != rec.ItemID {
			t.Fatalf("lost committed display: %+v", view)
		}
	case <-time.After(2 * time.Second):
		c.inbox.mu.Unlock()
		t.Fatal("display waited for the inbox lifecycle lock")
	}
	if err := c.ReleaseSessionRuntimeBinding(); err != nil {
		t.Fatal(err)
	}
	c.RefreshInboxDisplay()
	if view := c.InboxDisplay(); view.Count != 0 {
		t.Fatalf("retired session leaked: %+v", view)
	}
}
