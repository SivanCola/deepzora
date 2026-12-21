package service

import (
	"context"
	"errors"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func TestRecordMCPFailureSkipsServersExcludedByAdmission(t *testing.T) {
	host := plugin.NewHost()
	deniedRT := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, nil, nil)
	deniedRT.SetServerAdmission(func(string) bool { return false })
	deniedCtrl := control.New(control.Options{Host: host, CapabilityRuntime: deniedRT})
	recordMCPFailure(deniedCtrl, config.PluginEntry{Name: "denied", Type: "http", URL: "https://denied.invalid"}, errors.New("auth required"))
	if failures := host.Failures(); len(failures) != 0 {
		t.Fatalf("excluded server failure was recorded on shared host: %+v", failures)
	}

	allowedRT := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, nil, nil)
	allowedRT.SetServerAdmission(func(string) bool { return true })
	allowedCtrl := control.New(control.Options{Host: host, CapabilityRuntime: allowedRT})
	recordMCPFailure(allowedCtrl, config.PluginEntry{Name: "allowed", Type: "http", URL: "https://allowed.invalid"}, errors.New("auth required"))
	failures := host.Failures()
	if len(failures) != 1 || failures[0].Name != "allowed" {
		t.Fatalf("allowed server failure = %+v, want one allowed entry", failures)
	}
}
