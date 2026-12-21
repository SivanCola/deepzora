package boot

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/extension"
	"github.com/SivanCola/deepzora/internal/extension/protocol"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/testutil"
)

func TestInstanceRebuildSubgraphUsesInstanceHomeForSidecars(t *testing.T) {
	const kind = "instance-rebuild-provider"
	provider.Register(kind, func(provider.Config) (provider.Provider, error) {
		return &effectRecordingProvider{}, nil
	})
	isolateConfigHome(t)
	home := robustTempDir(t)
	workspace := robustTempDir(t)
	t.Cleanup(func() { closeBootTestHistoryCatalog(t) })
	paths := config.NewInstancePaths(home)
	pidBefore := filepath.Join(home, "sidecar-before.pid")
	pidAfter := filepath.Join(home, "sidecar-after.pid")
	installBootFakePlugin(t, home, "instance-rebuild-sidecar", map[string]any{
		"intercepts": []string{"input.receive"},
		"env":        map[string]string{bootFakeEnvPIDFile: pidBefore},
	})
	base := withTestSession(t, Options{
		Paths:          paths,
		SessionDir:     paths.SessionDir,
		WorkspaceRoot:  workspace,
		ConfigSnapshot: instanceLifecycleConfig(kind),
		Sink:           event.Discard,
	})
	oldRes, err := BuildRuntime(context.Background(), base)
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	t.Cleanup(func() {
		if oldRes.Controller != nil {
			oldRes.Controller.Close()
			<-oldRes.Controller.Closed()
		}
	})
	oldClient := oldRes.Extensions.Client("instance-rebuild-sidecar")
	if oldClient == nil {
		t.Fatal("initial build did not start instance sidecar")
	}
	before := readFakePID(t, pidBefore)

	installBootFakePlugin(t, home, "instance-rebuild-sidecar", map[string]any{
		"intercepts": []string{"input.receive"},
		"replaces":   []string{"compaction"},
		"env":        map[string]string{bootFakeEnvPIDFile: pidAfter},
	})
	next, err := RebuildFrom(context.Background(), oldRes, base)
	if err != nil {
		t.Fatalf("RebuildFrom: %v", err)
	}
	t.Cleanup(func() {
		if next.Controller != nil {
			next.Controller.Close()
			<-next.Controller.Closed()
		}
	})
	if next.Plan == nil || next.Plan.Kind != extension.SubgraphInterceptorOnly {
		plan := next.Plan
		t.Fatalf("rebuild plan = %+v, want interceptor-only subgraph rebuild", plan)
	}
	newClient := next.Extensions.Client("instance-rebuild-sidecar")
	if newClient == nil {
		t.Fatal("rebuild did not start replacement sidecar from instance home")
	}
	if newClient == oldClient {
		t.Fatal("narrow rebuild adopted the outgoing sidecar")
	}
	result, err := newClient.Intercept(context.Background(), protocol.EventSessionStart, json.RawMessage(`{}`), 5*time.Second)
	if err != nil || result.Decision != protocol.DecisionContinue {
		t.Fatalf("replacement sidecar Intercept = %+v, %v", result, err)
	}
	if readFakePID(t, pidAfter) == before {
		t.Fatal("replacement sidecar reused the initial PID")
	}
	oldRes.Controller.Close()
	testutil.WaitFor(t, "old instance sidecar exit", 10*time.Second, oldClient.Exited)
	result, err = newClient.Intercept(context.Background(), protocol.EventSessionStart, json.RawMessage(`{}`), 5*time.Second)
	if err != nil || result.Decision != protocol.DecisionContinue {
		t.Fatalf("replacement sidecar after old close = %+v, %v", result, err)
	}
}
