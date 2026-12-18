package control

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"github.com/SivanCola/deepzora/internal/tool"
)

func TestAttachmentStoreFollowsLatePublishedSessionOwner(t *testing.T) {
	root := t.TempDir()
	service, err := session.NewService("desktop", session.NewFilesystemPersistence(filepath.Join(root, "by-id")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.CloseAll(context.Background()) })
	newAgent := func() *agent.Agent {
		return agent.New(nil, tool.NewRegistry(), agent.NewSession("sys"), agent.Options{}, event.Discard)
	}
	exec := newAgent()
	opts := Options{WorkspaceRoot: root, SessionDir: filepath.Join(root, "legacy-sessions"), SessionService: service, Executor: exec, Runner: exec}
	c := newOwnedTestController(t, opts)
	ref, err := c.BindFreshSession(t.Context(), "late-owner")
	if err != nil {
		t.Fatal(err)
	}
	runtime, ok := service.Runtime(ref)
	if !ok {
		t.Fatal("session was not published")
	}
	if got, want := c.attachmentService().Store().Root(), runtime.Session().ContentStore().Root(); got != want {
		t.Fatalf("attachment store=%s, session store=%s", got, want)
	}
	if c.attachmentService().Store() != runtime.Session().ContentStore() {
		t.Fatal("staged original would not be retained by the published session")
	}
	draft, err := c.StageImage(t.Context(), "rebuild.png", "image/png", "data:image/png;base64,"+tinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Session().ContentStore().Verify(t.Context(), draft.Ref.Content); err != nil {
		t.Fatalf("original is not in the session content graph: %v", err)
	}
	opts.SessionRuntime, opts.ExclusiveSession = runtime, true
	opts.Executor = newAgent()
	opts.Runner = opts.Executor
	next := newOwnedTestController(t, opts)
	if err := ActivateSessionAPIReplacement(c, next); err != nil {
		t.Fatal(err)
	}
	rebound, err := next.RebindDraftImage(t.Context(), draft.ID)
	if err != nil || rebound.ID == draft.ID {
		t.Fatalf("rebind=%+v err=%v", rebound, err)
	}
	if _, _, err := next.ReadDraftImage(t.Context(), rebound.ID); err != nil {
		t.Fatal(err)
	}
	replacement, err := next.BindFreshSession(t.Context(), "replacement-owner")
	if err != nil {
		t.Fatal(err)
	}
	replaced, ok := service.Runtime(replacement)
	if !ok || next.attachmentService().Store() != replaced.Session().ContentStore() {
		t.Fatal("switching between sessions sharing a content root retained the previous owner")
	}
}

func TestPurgeKeepsStagedOriginalBeforeFirstSession(t *testing.T) {
	root := t.TempDir()
	p := session.NewFilesystemPersistence(filepath.Join(root, "by-id"))
	service, err := session.NewService("desktop", p)
	if err != nil {
		t.Fatal(err)
	}
	exec := agent.New(nil, tool.NewRegistry(), agent.NewSession("sys"), agent.Options{}, event.Discard)
	c := newOwnedTestController(t, Options{WorkspaceRoot: root, SessionService: service, ExclusiveSession: true, Executor: exec, Runner: exec})
	staged, err := c.StageImage(t.Context(), "unbound.png", "image/png", "data:image/png;base64,"+tinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	_, data, err := c.ReadDraftImage(t.Context(), staged.ID)
	if err != nil {
		t.Fatal(err)
	}
	old, err := p.Create(session.CreateOptions{SessionID: "old"})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := old.ContentStore().Put(t.Context(), bytes.NewReader(data), sessioncontent.Metadata{})
	if err != nil || stored.Digest != staged.Ref.Digest() {
		t.Fatalf("invalid fixture: %v", err)
	}
	if err = old.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = p.PurgeWithTombstone(t.Context(), "old", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, err = c.ReadDraftImage(t.Context(), staged.ID); err != nil {
		t.Fatal("deleted another controller's unsent image", err)
	}
	c.Close()
	<-c.Closed()
	if err = p.RetirePurgedCaches(t.Context(), []string{"old"}, nil, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err = old.ContentStore().Verify(t.Context(), stored); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("completed receipt did not retire the original after the staging owner closed", err)
	}
}
