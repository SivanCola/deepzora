package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/attachment"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"github.com/SivanCola/deepzora/internal/subagentpersist"
)

func TestPurgeProtectsImageBorrowedBySurvivingSubagent(t *testing.T) {
	ctx := t.Context()
	a, old := lifecycleFixture(t)
	other := addLifecycleFixtureSession(t, a, "vision-parent")
	first, closeFirst := reopenLifecycleFixture(t, a, old)
	store := first.Session().ContentStore()
	image, err := store.Put(ctx, strings.NewReader("subagent-borrowed-media"), sessioncontent.Metadata{MediaType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	closeFirst()
	children, err := a.desktopSessionService("").Subagents()
	if err != nil {
		t.Fatal(err)
	}
	meta := agent.SubagentMeta{Ref: "sa_vision", ParentSession: other.SessionID, Kind: "task", Name: "vision", Status: agent.SubagentCompleted}
	input := attachment.ImageInput{Kind: attachment.KindAttachment, Attachment: &attachment.AttachmentRef{Version: attachment.RefVersion, Content: image, Width: 1, Height: 1}}
	transcript, err := subagentpersist.New(children).Create(ctx, meta, []provider.Message{{ID: "child", Role: provider.RoleUser, Content: "review", ImageInputs: []attachment.ImageInput{input}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = transcript.Close(ctx); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(meta)
	if err = os.WriteFile(filepath.Join(children.Query().StorageRoot(), meta.Ref+".meta.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	// Simulate an existing child transcript with no marker in the parent store.
	for _, ref := range []struct {
		id   string
		last bool
	}{{old.SessionID, false}, {other.SessionID, true}} {
		target := old
		target.SessionID = ref.id
		if err = a.ArchiveCanonicalSession(target); err != nil {
			t.Fatal(err)
		}
		if err = a.PurgeCanonicalSession(target); err != nil {
			t.Fatal(err)
		}
		if err := store.Verify(ctx, image); ref.last && !errors.Is(err, os.ErrNotExist) || !ref.last && err != nil {
			t.Fatalf("last=%v, image lookup: %v", ref.last, err)
		}
	}
}
