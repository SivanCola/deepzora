package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/team"
)

func TestStopTeamEntriesDoNotCancelReviewWorkerWhenModuleDisabled(t *testing.T) {
	isolateDesktopUserDirs(t)
	a := NewApp()
	a.ctx = t.Context()
	installNoopRuntimeEvents(a)
	ctx, cancel := context.WithCancel(t.Context())
	r := &teamMemoryReviews{
		app:     a,
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
		pending: map[string]teamReviewJob{},
	}
	seat := team.SeatRef{Agent: "a", Group: "g"}
	r.pending[teamReviewKey(seat)] = teamReviewJob{ref: seat, due: time.Now().Add(time.Hour)}
	a.teamState.reviews = r
	t.Cleanup(func() {
		a.teamState.mu.Lock()
		a.teamState.reviews = nil
		a.teamState.mu.Unlock()
		cancel()
	})

	if err := a.StopTeamSeat("a", "g"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("StopTeamSeat error = %v, want ErrDesktopModuleDisabled", err)
	}
	if err := a.StopTeamGroup("g"); !errors.Is(err, ErrDesktopModuleDisabled) {
		t.Fatalf("StopTeamGroup error = %v, want ErrDesktopModuleDisabled", err)
	}
	r.mu.Lock()
	pending := len(r.pending)
	r.mu.Unlock()
	if pending != 1 {
		t.Fatalf("disabled StopTeam entries mutated review worker pending jobs: got %d, want 1", pending)
	}
}
