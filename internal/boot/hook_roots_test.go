package boot

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/hook"
)

type hookNoticeRecorder struct {
	mu      sync.Mutex
	notices []string
}

func (r *hookNoticeRecorder) Emit(e event.Event) {
	if e.Kind != event.Notice {
		return
	}
	r.mu.Lock()
	r.notices = append(r.notices, e.Text)
	r.mu.Unlock()
}

func (r *hookNoticeRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.notices...)
}

func (r *hookNoticeRecorder) reset() {
	r.mu.Lock()
	r.notices = nil
	r.mu.Unlock()
}

func TestBootHookProgramUsesInstanceWritableRoots(t *testing.T) {
	base, err := os.MkdirTemp("/private/var/tmp", "deepzora-boot-hook-roots-")
	if err != nil {
		t.Skip("needs a non-temp directory outside os.TempDir")
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	caches := filepath.Join(base, "caches")
	script := filepath.Join(caches, "hooks", "run.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("echo one\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	opts, _ := presetEffectSetup(t)
	root := opts.WorkspaceRoot
	userConfig := filepath.Join(config.DeepzoraHomeDir(), "config.toml")
	if err := os.MkdirAll(filepath.Dir(userConfig), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userConfig, []byte("[sandbox]\nallow_write = [\""+filepath.ToSlash(caches)+"\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join(".deepzora", "settings.json"), fmt.Sprintf(`{"hooks":{"Stop":[{"command":"sh %s"}]}}`, filepath.ToSlash(script)))
	cfg, err := config.LoadForRootReadOnly(root)
	if err != nil {
		t.Fatal(err)
	}
	roots := cfg.ProgramWritableRoots(root)
	hasScript := false
	approveOpts := hook.LoadOptions{ProjectRoot: root, DeepzoraHomeDir: config.DeepzoraHomeDir(), WritableRoots: roots}
	if program, ok := hook.PendingProjectHooks(approveOpts); ok {
		for _, file := range program.Files {
			if file == script || strings.TrimPrefix(file, "/private") == strings.TrimPrefix(script, "/private") {
				hasScript = true
			}
		}
	}
	if !hasScript {
		t.Fatalf("config writable roots did not cover the allow_write cache script: %+v", roots)
	}
	if err := hook.ApproveProjectHooks(approveOpts); err != nil {
		t.Fatal(err)
	}
	sink := &hookNoticeRecorder{}
	opts.Sink = sink
	buildPresetEffect(t, opts)
	for _, notice := range sink.snapshot() {
		if strings.Contains(notice, "hooks are off until you approve") {
			t.Fatalf("Boot did not use the approved instance writable roots: %v", sink.snapshot())
		}
	}
	sink.reset()
	if err := os.WriteFile(script, []byte("echo two\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	buildPresetEffect(t, opts)
	found := false
	for _, notice := range sink.snapshot() {
		if strings.Contains(notice, "hooks are off until you approve") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Boot did not hold the hook after its allow_write script changed: %v", sink.snapshot())
	}
}
