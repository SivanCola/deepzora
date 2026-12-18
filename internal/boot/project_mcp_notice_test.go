package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/extension"
)

func TestProjectMCPDecisionNoticeIsScopedToRuntimeOwner(t *testing.T) {
	isolateConfigHome(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deepzora.toml"), []byte("[[plugins]]\nname = \"h\"\ntype = \"http\"\nurl = \"http://127.0.0.1:1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadForRootReadOnly(dir)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	notices := 0
	sink := event.FuncSink(func(ev event.Event) {
		if ev.Kind == event.Notice && strings.Contains(ev.Text, "project declares MCP servers") {
			notices++
		}
	})
	first := extension.NewRuntimeOwner()
	emitProjectMCPDecisionNotice(sink, cfg, dir, "home", first)
	if notices != 1 {
		t.Fatalf("first owner notices = %d, want 1", notices)
	}
	emitProjectMCPDecisionNotice(sink, cfg, dir, "home", first)
	if notices != 1 {
		t.Fatalf("same owner repeated notice: %d, want 1", notices)
	}
	other := extension.NewRuntimeOwner()
	emitProjectMCPDecisionNotice(sink, cfg, dir, "home", other)
	if notices != 2 {
		t.Fatalf("independent owner suppressed notice: %d, want 2", notices)
	}
}
