package service

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/control"
)

func TestAttachmentAdmissionReturnsLocalizableFailureAndDefiniteRejection(t *testing.T) {
	a, ctrl, _ := currentInboxTestApp(t, control.Options{WorkspaceRoot: t.TempDir()})
	t.Cleanup(ctrl.Close)
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(target.Token) })
	images := []control.SubmissionAttachment{{ClientAttachmentID: "image-a", DraftID: "missing-image-draft"}}
	req := control.SubmissionRequest{Input: "review", Attachments: images}
	checkImage := func(t *testing.T, err error) {
		t.Helper()
		var failure control.ImageReferenceFailures
		if !errors.As(err, &failure) || err.Error() != "deepzora_error:image_attachment_unreadable" {
			t.Fatalf("expected a stable image failure without a local path or name, got %v", err)
		}
	}
	t.Run("immediate", func(t *testing.T) {
		_, err := a.StartTurnForAttachmentTarget(target.Token, "initial-image", req)
		checkImage(t, err)
		var data interface{ RPCErrorData() map[string]any }
		if !errors.Is(err, control.ErrSubmissionNotAccepted) || !errors.As(err, &data) ||
			data.RPCErrorData()["submissionOutcome"] != "not_accepted" {
			t.Fatalf("rejection lost its submission state: %v", err)
		}
	})
	t.Run("followup", func(t *testing.T) {
		_, err := a.EnqueueForAttachmentTarget(target.Token, "queued-image", req.Input, req.Input, nil, images)
		checkImage(t, err)
	})
	if ctrl.Running() {
		t.Fatal("a missing attachment started a turn")
	}
}

func TestAttachmentTargetRejectsReplacementBeforeFileUpload(t *testing.T) {
	root := t.TempDir()
	c := control.New(control.Options{WorkspaceRoot: root})
	t.Cleanup(c.Close)
	tab := &WorkspaceTab{ID: "a", WorkspaceRoot: root, Ctrl: c, SessionGeneration: 1}
	a := &App{tabs: map[string]*WorkspaceTab{"a": tab}, activeTabID: "a"}
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(target.Token) })
	a.mu.Lock()
	tab.SessionGeneration++
	a.mu.Unlock()
	if _, err := a.StageImageForTarget(target.Token, "paste", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG); err == nil {
		t.Fatal("stale target accepted")
	}
}

func TestAttachmentTargetKeepsSourceAcrossFocusSwitch(t *testing.T) {
	root := t.TempDir()
	c := control.New(control.Options{WorkspaceRoot: root})
	t.Cleanup(c.Close)
	tab := &WorkspaceTab{ID: "a", WorkspaceRoot: root, Ctrl: c, SessionGeneration: 1}
	a := &App{tabs: map[string]*WorkspaceTab{"a": tab, "b": {ID: "b", WorkspaceRoot: t.TempDir()}}, activeTabID: "a"}
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(target.Token) })
	a.attachmentIOHook = func() { a.mu.Lock(); a.activeTabID = "b"; a.mu.Unlock() }
	draft, err := a.StageImageForTarget(target.Token, "paste", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadDraftImageForTarget(target.Token, draft.DraftID); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Getwd(); err != nil || before != after {
		t.Fatalf("cwd changed: %q %q %v", before, after, err)
	}
}

func TestAttachmentDraftSurvivesSameSessionRuntimeReplacement(t *testing.T) {
	root := t.TempDir()
	opts := control.Options{WorkspaceRoot: root}
	a := NewApp()
	a.desktopSessions.root = t.TempDir()
	old := newCurrentRebuildController(t, a, opts)
	ref, _ := old.SessionRef()
	opts.SessionService, opts.SessionRuntime, opts.ExclusiveSession = old.SessionBinding()
	tab := &WorkspaceTab{ID: "a", WorkspaceRoot: root, SessionID: ref.SessionID, Ctrl: old, SessionGeneration: 1}
	a.tabs, a.activeTabID = map[string]*WorkspaceTab{"a": tab}, "a"
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := a.StageImageForTarget(target.Token, "paste", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	next := control.New(opts)
	t.Cleanup(next.Close)
	if err := activateReplacementController(old, next); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	tab.Ctrl = next
	a.mu.Unlock()
	a.ReleaseAttachmentTarget(target.Token)
	fresh, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(fresh.Token) })
	retried, err := a.StageImageForTarget(fresh.Token, "paste", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
	if err != nil || retried.DraftID != draft.DraftID {
		t.Fatalf("stage receipt did not survive replacement: %+v %v", retried, err)
	}
	rebound, err := a.RebindDraftImageForTarget(fresh.Token, draft.DraftID)
	if err != nil {
		t.Fatal(err)
	}
	if rebound.DraftID == draft.DraftID {
		t.Fatal("runtime replacement did not renew draft credential")
	}
	again, err := a.RebindDraftImageForTarget(fresh.Token, draft.DraftID)
	if err != nil || again.DraftID != rebound.DraftID {
		t.Fatalf("rebind retry changed credential: %+v %v", again, err)
	}
	if next.RuntimeStateSnapshot().Running {
		t.Fatal("rebind automatically started a turn")
	}
}

func TestStageImageForTargetIsIdempotentAndRejectsConflicts(t *testing.T) {
	root := t.TempDir()
	c := control.New(control.Options{WorkspaceRoot: root})
	t.Cleanup(c.Close)
	tab := &WorkspaceTab{ID: "a", WorkspaceRoot: root, Ctrl: c, SessionGeneration: 1}
	a := &App{tabs: map[string]*WorkspaceTab{"a": tab}, activeTabID: "a"}
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(target.Token) })
	first, err := a.StageImageForTarget(target.Token, "same-operation", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := a.StageImageForTarget(target.Token, "same-operation", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
	if err != nil || retry != first {
		t.Fatalf("retry = %+v, %v; want %+v", retry, err, first)
	}
	if _, err := a.StageImageForTarget(target.Token, "same-operation", "different.png", "image/png", "data:image/png;base64,"+desktopTinyPNG); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("different input conflict = %v", err)
	}
	if err := a.ReleaseDraftImageForTarget(target.Token, first.DraftID); err != nil {
		t.Fatal(err)
	}
	afterRelease, err := a.StageImageForTarget(target.Token, "same-operation", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	if afterRelease.DraftID == first.DraftID {
		t.Fatal("released credential retained its staging receipt")
	}
}

func TestStageImageForTargetConcurrentRetrySharesOneOperation(t *testing.T) {
	root := t.TempDir()
	c := control.New(control.Options{WorkspaceRoot: root})
	t.Cleanup(c.Close)
	tab := &WorkspaceTab{ID: "a", WorkspaceRoot: root, Ctrl: c, SessionGeneration: 1}
	a := &App{tabs: map[string]*WorkspaceTab{"a": tab}, activeTabID: "a"}
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(target.Token) })

	ioEntered := make(chan struct{})
	joinEntered := make(chan struct{})
	releaseIO := make(chan struct{})
	var ioOnce, joinOnce sync.Once
	a.attachmentIOHook = func() {
		ioOnce.Do(func() { close(ioEntered) })
		<-releaseIO
	}
	a.attachmentJoinHook = func() { joinOnce.Do(func() { close(joinEntered) }) }
	type result struct {
		view DraftImageView
		err  error
	}
	firstDone := make(chan result, 1)
	secondDone := make(chan result, 1)
	go func() {
		view, err := a.StageImageForTarget(target.Token, "concurrent", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
		firstDone <- result{view: view, err: err}
	}()
	select {
	case <-ioEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("first stage did not reach the I/O barrier")
	}
	go func() {
		view, err := a.StageImageForTarget(target.Token, "concurrent", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG)
		secondDone <- result{view: view, err: err}
	}()
	select {
	case <-joinEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("retry did not join the in-flight operation")
	}
	close(releaseIO)
	first, second := <-firstDone, <-secondDone
	if first.err != nil || second.err != nil || first.view != second.view {
		t.Fatalf("concurrent results = %+v / %+v", first, second)
	}
}

func TestStageImageForTargetBoundsOwnerOperations(t *testing.T) {
	root := t.TempDir()
	c := control.New(control.Options{WorkspaceRoot: root})
	t.Cleanup(c.Close)
	tab := &WorkspaceTab{ID: "a", WorkspaceRoot: root, Ctrl: c, SessionGeneration: 1}
	a := &App{tabs: map[string]*WorkspaceTab{"a": tab}, activeTabID: "a"}
	target, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(target.Token) })
	for i := range 256 {
		if _, err := a.StageImageForTarget(target.Token, fmt.Sprintf("operation-%d", i), "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG); err != nil {
			t.Fatalf("operation %d: %v", i, err)
		}
	}
	if _, err := a.StageImageForTarget(target.Token, "operation-overflow", "shot.png", "image/png", "data:image/png;base64,"+desktopTinyPNG); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("overflow = %v", err)
	}
}

func TestAttachmentTargetCancellationIsIndependent(t *testing.T) {
	c := control.New(control.Options{WorkspaceRoot: t.TempDir()})
	t.Cleanup(c.Close)
	a := &App{tabs: map[string]*WorkspaceTab{"a": {ID: "a", WorkspaceRoot: t.TempDir(), Ctrl: c}}, activeTabID: "a"}
	one, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	two, err := a.CaptureAttachmentTarget(ComposerTarget{Kind: "session", TabID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.ReleaseAttachmentTarget(two.Token) })
	a.ReleaseAttachmentTarget(one.Token)
	if _, err := a.StageImageForTarget(one.Token, "one", "a.png", "image/png", "data:image/png;base64,"+desktopTinyPNG); err == nil {
		t.Fatal("canceled target accepted")
	}
	if _, err := a.StageImageForTarget(two.Token, "two", "a.png", "image/png", "data:image/png;base64,"+desktopTinyPNG); err != nil {
		t.Fatal(err)
	}
}
