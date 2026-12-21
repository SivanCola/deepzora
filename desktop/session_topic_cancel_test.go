package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/session"
)

func TestProjectTopicReadCancellationStopsMetadataWorkAndAllowsRetry(t *testing.T) {
	app, root, _ := canonicalOrganizationFixture(t, "a", "b", "c")
	req := ProjectTopicPageRequest{Scope: "project", WorkspaceRoot: root, RequestID: "first", Limit: 1}
	entered, stopped := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	reader := workspaceInfoReaderFunc(func(ctx context.Context, ref session.SessionRef) (session.SessionInfo, error) {
		close(entered)
		select {
		case <-ctx.Done():
			close(stopped)
		case <-release:
		}
		return session.SessionInfo{}, ctx.Err()
	})
	result := make(chan error, 1)
	go func() {
		_, err := app.readProjectTopicPage(req, reader)
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("project search did not start")
	}
	if _, err := app.ListProjectTopics(req); err == nil {
		t.Fatal("duplicate request replaced the in-flight cancellation handle")
	}
	app.CancelSessionListRead(req.RequestID)
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled request: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("dismissed project kept waiting for results")
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not reach the in-progress metadata reader")
	}
	first, err := app.ListProjectTopics(req)
	if err != nil || len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("fresh request after cancellation: %+v, %v", first, err)
	}
	defer app.ReleaseReadSnapshot(first.SnapshotID)
	req.RequestID, req.Cursor = "next", first.NextCursor
	second, err := app.ListProjectTopics(req)
	if err != nil || len(second.Items) != 1 || first.SnapshotID != second.SnapshotID || first.Items[0].Key == second.Items[0].Key {
		t.Fatalf("continuation tied to transport ID: %+v, %v", second, err)
	}
}

func TestProjectTopicReadCancellationPreservesOtherWaiters(t *testing.T) {
	var store readSnapshotStore
	defer store.close()
	entered := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fill := func(ctx context.Context, snap *readSnapshot) error {
		close(entered)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return store.append(ctx, snap, 42)
		}
	}
	first, second := make(chan error, 1), make(chan error, 1)
	run := func(ctx context.Context, done chan error) {
		_, err := store.buildObserved(ctx, "same", fill)
		done <- err
	}
	go run(ctx, first)
	<-entered
	go run(t.Context(), second)
	for deadline := time.Now().Add(5 * time.Second); ; {
		store.mu.Lock()
		joined := store.building["same"].waiters == 2
		store.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("identical requests did not coalesce")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first reader: %v", err)
	}
	close(release)
	if err := <-second; err != nil {
		t.Fatalf("other reader lost the shared result: %v", err)
	}
}

func TestProjectTopicReadCancellationAtPublicationReleasesSnapshot(t *testing.T) {
	var app App
	store := &app.desktopSessions.readSnapshots
	defer store.close()
	for range 30 {
		ctx, cancel := context.WithCancel(t.Context())
		handle, err := store.buildObserved(ctx, "last-reader", func(builder context.Context, snap *readSnapshot) error {
			if err := store.append(builder, snap, "one search result"); err != nil {
				return err
			}
			// Dismiss the last reader just as the builder finishes.
			cancel()
			return nil
		})
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if handle != nil {
			app.ReleaseReadSnapshot(handle.id)
		}
		store.buildWG.Wait()
		if got := store.diagnostics(); got.Handles != 0 || got.ResidentBytes != 0 || got.ReservedDiskBytes != 0 {
			t.Fatalf("dismissed result remains resident: %+v", got)
		}
	}
}
