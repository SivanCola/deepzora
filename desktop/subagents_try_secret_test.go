package service

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/secrets"
)

// The settings-page try run is a direct host entry point. Its provider calls
// and hook subprocesses must use the desktop instance's secret policy, matching
// normal tabs; the process-wide legacy Masker would also mask a sibling
// instance's registered bot-channel values.
func TestTrySubagentProfileBindsInstanceSecretPolicy(t *testing.T) {
	isolateDesktopUserDirs(t)
	const ownValue = "own-try-secret-value-7391"
	const siblingValue = "sibling-try-secret-value-8642"
	ownDir := filepath.Join(config.DeepzoraHomeDir(), "bot-channels")
	siblingDir := filepath.Join(t.TempDir(), "bot-channels")
	secrets.RememberBotChannelValues(ownDir, []secrets.Labeled{{Label: "OWNTRY", Value: ownValue}})
	secrets.RememberBotChannelValues(siblingDir, []secrets.Labeled{{Label: "SIBTRY", Value: siblingValue}})

	requests := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}

data: [DONE]

`)
	}))
	defer server.Close()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "deepzora.toml"), []byte(`
default_model = "tryer/try-model"

[[providers]]
name = "tryer"
kind = "openai"
base_url = "`+server.URL+`"
api_key_env = "TRY_SECRET_POLICY_TEST_KEY"
models = ["try-model"]
default = "try-model"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TRY_SECRET_POLICY_TEST_KEY", "disposable-provider-key")
	approveWorkspace(t, root)

	a := NewApp()
	a.tabs = map[string]*WorkspaceTab{"test": {ID: "test", Scope: "project", WorkspaceRoot: root, Ready: true}}
	a.activeTabID = "test"
	if _, err := a.TrySubagentProfile(SubagentProfileInput{SystemPrompt: "be helpful"}, "keep "+siblingValue+" and hide "+ownValue); err != nil {
		t.Fatalf("TrySubagentProfile: %v", err)
	}
	var requestBody string
	select {
	case requestBody = <-requests:
	case <-time.After(5 * time.Second):
		t.Fatal("local provider received no request from try run")
	}
	if strings.Contains(requestBody, ownValue) || !strings.Contains(requestBody, "[secret:OWNTRY]") {
		t.Fatalf("request did not mask this desktop instance's bot-channel value: %s", requestBody)
	}
	if !strings.Contains(requestBody, siblingValue) {
		t.Fatalf("request masked a sibling instance's bot-channel value: %s", requestBody)
	}
}
