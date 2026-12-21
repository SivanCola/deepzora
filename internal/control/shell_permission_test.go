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

func TestShellAllowRuleCannotOverrideToolAdmission(t *testing.T) {
	sink, done, events := collectSink()
	ctrl := &Controller{
		sink:           sink,
		shellAdmission: func(string) bool { return false },
		policy:         permission.New("allow", []string{"bash(*)"}, nil, nil),
	}
	ctrl.RunShell("echo should-not-run")
	waitForShellDone(t, done)
	for _, e := range *events {
		if e.Kind == event.ToolDispatch {
			t.Fatalf("unadmitted RunShell dispatched despite allow rule: %+v", e)
		}
	}
	if ctrl.ShellEntryAllowed("bash") {
		t.Fatal("explicit allow rule overrode tool admission rejection")
	}
	admitted := &Controller{
		shellAdmission: func(string) bool { return true },
		policy:         permission.New("allow", []string{"bash(*)"}, nil, nil),
	}
	if !admitted.ShellEntryAllowed("bash") {
		t.Fatal("admitted bash with explicit allow rule was rejected")
	}
}

func TestShellEntryAllowedFollowsAdmissionAndPermission(t *testing.T) {
	admitted := &Controller{shellAdmission: func(name string) bool { return name == "bash" }}
	if !admitted.ShellEntryAllowed("bash") {
		t.Fatal("admitted bash shell entry was rejected")
	}
	if admitted.ShellEntryAllowed("pwsh") {
		t.Fatal("unadmitted pwsh shell entry was allowed")
	}
	denied := &Controller{policy: permission.New("allow", nil, nil, []string{"bash(*)"})}
	if denied.ShellEntryAllowed("bash") {
		t.Fatal("denied bash shell entry was allowed")
	}
	var nilCtrl *Controller
	if !nilCtrl.ShellEntryAllowed("bash") {
		t.Fatal("nil controller must not panic or deny legacy callers")
	}
}
