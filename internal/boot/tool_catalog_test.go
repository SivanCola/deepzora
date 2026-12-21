package boot

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/tool"
)

func TestBuildToolCatalogIsInstanceScoped(t *testing.T) {
	isolateConfigHome(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	rec := &effectRecordingProvider{}
	const kind = "boot-tool-catalog-test"
	provider.Register(kind, func(provider.Config) (provider.Provider, error) { return rec, nil })
	writeFile(t, dir, "deepzora.toml", `
default_model = "test-model"

[agent]
system_prompt = "BASE"

[environment]
enabled = false

[[providers]]
name = "test-model"
kind = "`+kind+`"
models = ["x"]
`)
	approveWorkspace(t, dir)
	custom := tool.DefaultCatalog().Clone()
	if !custom.Remove("read_file") {
		t.Fatal("read_file missing from default catalog")
	}
	ctrl, err := Build(context.Background(), withTestSession(t, Options{Sink: event.Discard, ToolCatalog: custom}))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	defer ctrl.Close()
	if err := ctrl.Run(context.Background(), "reply ok"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	reqs := rec.requests()
	if len(reqs) == 0 {
		t.Fatal("no request reached provider")
	}
	names := toolNames(reqs[0])
	if names["read_file"] {
		t.Fatalf("instance catalog removal leaked back: %v", names)
	}
	if !names["write_file"] || !names[shellToolNameForTest()] {
		t.Fatalf("instance catalog dropped expected tools: %v", names)
	}
	if _, ok := tool.DefaultCatalog().Lookup("read_file"); !ok {
		t.Fatal("instance catalog mutation changed default catalog")
	}
}
