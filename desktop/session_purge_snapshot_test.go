package service

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestPurgeDisposesOnlySnapshotsContainingDeletedSession(t *testing.T) {
	a, ref := lifecycleFixture(t)
	s := &a.desktopSessions.readSnapshots
	ctx := t.Context()
	fill := func(id string) func(context.Context, *readSnapshot) error {
		return func(ctx context.Context, snap *readSnapshot) error {
			return s.append(ctx, snap, SessionMeta{SessionID: id, Preview: strings.Repeat("private snapshot data", 40000)})
		}
	}
	first, err := s.build(ctx, "affected", fill(ref.SessionID))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.acquireBuildHandle("affected", first.data)
	if err != nil {
		t.Fatal(err)
	}
	retained, err := s.build(ctx, "unrelated", fill("other"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.ReleaseReadSnapshot(retained.id)
	if first.data.dir == "" || retained.data.dir == "" {
		t.Fatal("fixture must spill to disk")
	}
	if err = a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	if err = a.PurgeCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(first.data.dir); !os.IsNotExist(err) {
		t.Error("temporary history database still present", err)
	}
	if _, err = os.Stat(retained.data.dir); err != nil {
		t.Error("unrelated read snapshot invalidated", err)
	}
	for _, item := range []*readSnapshot{first, second} {
		if _, _, _, _, err = s.page(ctx, "affected", "", item, 1, func([]byte) error { return nil }); err == nil {
			t.Error("deleted session still readable through an outstanding cursor")
		}
	}
	if _, err = s.acquireBuildHandle("affected", first.data); err == nil {
		t.Fatal("late coalesced reader reacquired deleted preview")
	}
}

func TestPurgeFencesSearchSnapshotInFlight(t *testing.T) {
	a, ref := lifecycleFixture(t)
	ctx := t.Context()
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	s := &a.desktopSessions.readSnapshots
	ready, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := s.build(ctx, "inflight", func(ctx context.Context, snap *readSnapshot) error {
			err := s.append(ctx, snap, SessionMeta{SessionID: ref.SessionID, Preview: "before tombstone"})
			close(ready)
			select {
			case <-release:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		result <- err
	}()
	<-ready
	err := a.PurgeCanonicalSession(ref)
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil {
		t.Fatal("builder published a snapshot after its source was purged")
	}
}
