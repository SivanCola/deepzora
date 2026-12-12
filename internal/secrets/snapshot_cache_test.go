package secrets

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestCheckedWatchLateReadCannotChangeCurrentBoundary(t *testing.T) {
	unavailable := errors.New("unavailable")
	for _, tc := range []struct {
		name               string
		oldErr, currentErr error
		replace            bool
	}{
		{"removed", unavailable, nil, false},
		{"healthy replacement", unavailable, nil, true},
		{"unreadable replacement", nil, unavailable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := t.Name()
			t.Cleanup(func() { UnwatchValues(key) })
			started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			WatchValuesChecked(key, func() ([]Labeled, error) {
				close(started)
				<-release
				return nil, tc.oldErr
			})
			go func() {
				defer close(done)
				Masker()
			}()
			<-started
			if tc.replace {
				WatchValuesChecked(key, func() ([]Labeled, error) { return nil, tc.currentErr })
				Masker()
			} else {
				UnwatchValues(key)
			}
			close(release)
			<-done
			if got := BoundaryError(); (got != nil) != (tc.currentErr != nil) {
				t.Fatalf("late read changed current boundary: got %v, want blocked=%v", got, tc.currentErr != nil)
			}
		})
	}
}

func TestCheckedWatchRequiresFreshReadAfterFailure(t *testing.T) {
	t.Run("old success", func(t *testing.T) { checkConcurrentReads(t, 2) })
	t.Run("late failure", func(t *testing.T) { checkConcurrentReads(t, 1) })
}

func checkConcurrentReads(t *testing.T, failingRead int32) {
	t.Helper()
	key := t.Name()
	t.Cleanup(func() { UnwatchValues(key) })
	var reads atomic.Int32
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	WatchValuesChecked(key, func() ([]Labeled, error) {
		n := reads.Add(1)
		if n == 1 {
			close(started)
			<-release
		}
		if n == failingRead {
			return nil, errors.New("unavailable")
		}
		return nil, nil
	})
	go func() {
		defer close(done)
		Masker()
	}()
	<-started
	Masker()
	close(release)
	<-done
	if BoundaryError() == nil {
		t.Fatal("an overlapping successful read cleared the failure")
	}
	Masker()
	if err := BoundaryError(); err != nil {
		t.Fatalf("a successful refresh did not recover the source: %v", err)
	}
}

func TestMaskSnapshotIsReusedUntilSourceValuesChange(t *testing.T) {
	values := []Labeled{{Label: "CACHE_PROBE", Value: "cache-probe-value-0001"}}
	WatchValues(t.Name(), func() []Labeled { return values })
	first := Masker()
	if second := Masker(); first != second {
		t.Fatal("unchanged sources rebuilt the mask")
	}
	values = []Labeled{{Label: "CACHE_PROBE", Value: "cache-probe-value-0002"}}
	changed := Masker()
	if changed == first {
		t.Fatal("changed source reused the old mask")
	}
	for _, value := range []string{"cache-probe-value-0001", "cache-probe-value-0002"} {
		if changed.String(value) == value {
			t.Fatal("new or retired value escaped masking")
		}
	}
	values = nil
	if Masker() != changed {
		t.Fatal("retiring a value rebuilt an unchanged retained mask")
	}
}

func TestConfirmedForgetFencesAlreadyReadingSourceSnapshot(t *testing.T) {
	value := Labeled{Label: "FORGET_RACE", Value: "forget-race-private-value"}
	started, release := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	WatchValues(t.Name(), func() []Labeled {
		if reads.Add(1) == 1 {
			close(started)
			<-release
			return []Labeled{value}
		}
		return nil
	})
	t.Cleanup(func() { UnwatchValues(t.Name()) })
	done := make(chan *Mask, 1)
	go func() { done <- Masker() }()
	<-started
	ForgetValues([]Labeled{value})
	close(release)
	if mask := <-done; mask.String(value.Value) != value.Value {
		t.Fatal("in-flight source reintroduced a confirmed forgotten value")
	}
}
