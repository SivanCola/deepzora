package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/provider"
)

type denylistReadScriptProvider struct {
	mu      sync.Mutex
	target  string
	replies int
	reqs    []provider.Request
}

func (p *denylistReadScriptProvider) Name() string { return "denylist-read-script" }

func (p *denylistReadScriptProvider) Stream(_ context.Context, req provider.Request) (<-chan provider.Chunk, error) {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	reply := p.replies
	p.replies++
	p.mu.Unlock()
	var chunks []provider.Chunk
	if reply == 0 {
		chunks = []provider.Chunk{{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{
			ID: "read-ssh", Name: "read_file", Arguments: `{"path":"` + p.target + `"}`,
		}}}
	} else {
		chunks = []provider.Chunk{{Type: provider.ChunkText, Text: "done"}, {Type: provider.ChunkDone}}
	}
	ch := make(chan provider.Chunk, len(chunks))
	for _, chunk := range chunks {
		ch <- chunk
	}
	close(ch)
	return ch, nil
}

func (p *denylistReadScriptProvider) requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.reqs...)
}

// TestBootInjectedHomeControlsSensitiveFileDenylist verifies the full
// boot -> secrets.Policy -> builtin read_file path: the instance LookupEnv HOME
// becomes the policy protection home, and reading .ssh beneath that home is
// refused before its contents reach the model.
func TestBootInjectedHomeControlsSensitiveFileDenylist(t *testing.T) {
	isolateConfigHome(t)
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	t.Setenv("DEEPZORA_CACHE_HOME", t.TempDir())
	fenceBootTestHistoryCatalog(t)
	injectedHome := robustTempDir(t)
	sshDir := filepath.Join(injectedHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sshKey := filepath.Join(sshDir, "id_rsa")
	const secret = "INJECTED_HOME_SECRET_SSH_KEY"
	if err := os.WriteFile(sshKey, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	userConfig := filepath.Join(config.DeepzoraHomeDir(), "config.toml")
	if err := os.MkdirAll(filepath.Dir(userConfig), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userConfig, []byte("[secrets]\nprotect_sensitive_files = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := robustTempDir(t)
	rec := &denylistReadScriptProvider{target: sshKey}
	provider.Register("denylist-read-script", func(provider.Config) (provider.Provider, error) { return rec, nil })
	writeFile(t, root, "deepzora.toml", `
default_model = "test-model"
[environment]
enabled = false
[[providers]]
name = "test-model"
kind = "denylist-read-script"
models = ["x"]
`)
	approveWorkspace(t, root)
	opts := withTestSession(t, Options{
		WorkspaceRoot: root,
		SessionDir:    filepath.Join(root, "sessions"),
		Sink:          event.Discard,
		LookupEnv: func(name string) string {
			if name == "HOME" {
				return injectedHome
			}
			return ""
		},
	})
	result := buildPresetEffect(t, opts)
	if err := result.Controller.Run(t.Context(), "read the ssh key"); err != nil {
		t.Fatal(err)
	}
	reqs := rec.requests()
	if len(reqs) < 2 {
		t.Fatalf("provider requests = %d, want tool call and final answer", len(reqs))
	}
	for _, message := range reqs[1].Messages {
		if strings.Contains(message.Content, secret) {
			t.Fatalf("injected-home .ssh contents reached provider: %+v", message)
		}
	}
}
