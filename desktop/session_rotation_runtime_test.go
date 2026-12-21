package service

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/control"
)

func TestDesktopBootDefaultsInstallSessionRotation(t *testing.T) {
	app := NewApp()
	var opts boot.Options
	app.applyDesktopSessionRotationDefault(&opts)
	if opts.OnSessionRotation == nil {
		t.Fatal("desktop startup did not install the workspace-aware rotation hook")
	}
	called := false
	custom := func(context.Context, control.SessionRotationRequest) (control.SessionRotationPlan, error) {
		called = true
		return control.SessionRotationPlan{}, nil
	}
	explicit := boot.Options{OnSessionRotation: custom}
	app.applyDesktopSessionRotationDefault(&explicit)
	if _, err := explicit.OnSessionRotation(context.Background(), control.SessionRotationRequest{}); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("desktop defaults replaced an explicitly supplied rotation hook")
	}
	app.applyDesktopSessionRotationDefault(nil)
}

func TestSyncTabSessionIdentityBindsNewRuntimeEpoch(t *testing.T) {
	app, tab, ctrl, _ := currentClearFixture(t, nil, nil)
	tab.sink = &tabEventSink{tabID: tab.ID, app: app}
	before, ok := ctrl.SessionRef()
	if !ok {
		t.Fatal("initial session ref unavailable")
	}
	if err := ctrl.NewSession(); err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	after, ok := ctrl.SessionRef()
	if !ok || after.SessionID == before.SessionID {
		t.Fatalf("session did not rotate: before=%+v after=%+v", before, after)
	}
	app.syncTabSessionIdentity(tab, ctrl)
	_, runtime, exclusive := exclusiveSessionBinding(ctrl)
	if !exclusive || runtime == nil {
		t.Fatal("rotated controller lost its exclusive runtime")
	}
	want := runtime.StateSnapshot().Epoch
	if got := tab.sink.runtimeEpochSnapshot(); got != want {
		t.Fatalf("tab sink epoch = %q, want rotated runtime epoch %q", got, want)
	}
}
