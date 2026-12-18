package control

import (
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/permission"
)

func TestRunShellDeniedByPermissionPolicy(t *testing.T) {
	sink, done, events := collectSink()
	ctrl := &Controller{sink: sink, policy: permission.New("allow", nil, nil, []string{"bash(*)"})}
	ctrl.RunShell("echo should-not-run")
	waitForShellDone(t, done)
	notice := false
	for _, e := range *events {
		if e.Kind == event.ToolDispatch {
			t.Fatalf("denied RunShell dispatched a command: %+v", e)
		}
		if e.Kind == event.Notice && strings.Contains(e.Text, "denied by permission policy") {
			notice = true
		}
	}
	if !notice {
		t.Fatalf("denied RunShell emitted no notice: %+v", *events)
	}
}

func TestRunShellDeniedByToolAdmission(t *testing.T) {
	sink, done, events := collectSink()
	ctrl := &Controller{sink: sink, shellAdmission: func(string) bool { return false }}
	ctrl.RunShell("echo should-not-run")
	waitForShellDone(t, done)
	for _, e := range *events {
		if e.Kind == event.ToolDispatch {
			t.Fatalf("unadmitted RunShell dispatched a command: %+v", e)
		}
	}
}
