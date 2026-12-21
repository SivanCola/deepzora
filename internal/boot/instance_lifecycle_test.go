package boot

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/testutil"
)

func instanceLifecycleConfig(kind string) *config.Config {
	cfg := config.Default()
	cfg.DefaultModel = "test-model"
	enabled := false
	cfg.Environment.Enabled = &enabled
	cfg.Providers = []config.ProviderEntry{{
		Name: "test-model", Kind: kind, Model: "x", Models: []string{"x"},
		BaseURL: "http://127.0.0.1:1/v1",
	}}
	return cfg
}

func TestTwoInstancesCloseConcurrentlyWithoutLeakingSidecars(t *testing.T) {
	const kind = "instance-lifecycle-provider"
	provider.Register(kind, func(provider.Config) (provider.Provider, error) {
		return &effectRecordingProvider{}, nil
	})
	isolateConfigHome(t)
	homeA, homeB := robustTempDir(t), robustTempDir(t)
	wsA, wsB := robustTempDir(t), robustTempDir(t)
	t.Cleanup(func() { closeBootTestHistoryCatalog(t) })
	pidA := filepath.Join(homeA, "sidecar-a.pid")
	pidB := filepath.Join(homeB, "sidecar-b.pid")
	installBootFakePlugin(t, homeA, "sidecar-a", map[string]any{
		"env": map[string]string{bootFakeEnvPIDFile: pidA},
	})
	installBootFakePlugin(t, homeB, "sidecar-b", map[string]any{
		"env": map[string]string{bootFakeEnvPIDFile: pidB},
	})
	pathsA, pathsB := config.NewInstancePaths(homeA), config.NewInstancePaths(homeB)
	homeEnvBefore := os.Getenv("DEEPZORA_HOME")
	buildOne := func(paths *config.InstancePaths, workspace string, cfg *config.Config) *BuildResult {
		res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
			Paths:          paths,
			SessionDir:     paths.SessionDir,
			WorkspaceRoot:  workspace,
			ConfigSnapshot: cfg,
			Sink:           event.Discard,
		}))
		if err != nil {
			t.Fatalf("BuildRuntime: %v", err)
		}
		return res
	}
	resA := buildOne(pathsA, wsA, instanceLifecycleConfig(kind))
	resB := buildOne(pathsB, wsB, instanceLifecycleConfig(kind))
	t.Cleanup(func() {
		resA.Controller.Close()
		resB.Controller.Close()
		<-resA.Controller.Closed()
		<-resB.Controller.Closed()
	})
	if resA.Extensions == nil || resB.Extensions == nil {
		t.Fatal("sidecar extension manager missing")
	}
	clientA, clientB := resA.Extensions.Client("sidecar-a"), resB.Extensions.Client("sidecar-b")
	if clientA == nil || clientB == nil {
		t.Fatal("sidecar client missing")
	}
	if resA.Extensions.Client("sidecar-b") != nil || resB.Extensions.Client("sidecar-a") != nil {
		t.Fatal("one engine instance saw the other instance's sidecar")
	}
	aPID, bPID := readFakePID(t, pidA), readFakePID(t, pidB)
	if aPID == bPID {
		t.Fatalf("two instances shared sidecar pid %d", aPID)
	}
	if clientA.Exited() || clientB.Exited() {
		t.Fatal("sidecar exited before close")
	}
	if got := os.Getenv("DEEPZORA_HOME"); got != homeEnvBefore {
		t.Fatalf("boot changed process DEEPZORA_HOME: %q -> %q", homeEnvBefore, got)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, res := range []*BuildResult{resA, resB} {
		wg.Add(1)
		go func(res *BuildResult) {
			defer wg.Done()
			<-start
			res.Controller.Close()
		}(res)
	}
	close(start)
	wg.Wait()
	testutil.WaitFor(t, "instance A sidecar exit", 10*time.Second, clientA.Exited)
	testutil.WaitFor(t, "instance B sidecar exit", 10*time.Second, clientB.Exited)
	if got := os.Getenv("DEEPZORA_HOME"); got != homeEnvBefore {
		t.Fatalf("concurrent close changed process DEEPZORA_HOME: %q -> %q", homeEnvBefore, got)
	}
}
