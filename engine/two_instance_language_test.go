package engine_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/engine"
)

func lastUserContent(t *testing.T, body map[string]any) string {
	t.Helper()
	messages, _ := body["messages"].([]any)
	for index := len(messages) - 1; index >= 0; index-- {
		message, ok := messages[index].(map[string]any)
		if !ok {
			continue
		}
		if role, _ := message["role"].(string); role != "user" {
			continue
		}
		content, _ := message["content"].(string)
		return content
	}
	t.Fatal("provider request has no user message")
	return ""
}

func writeEngineLanguageConfig(t *testing.T, language string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("language = \""+language+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestEngineTwoInstancesUseDistinctLanguageCredentialsAndData pins the WP-04
// isolation acceptance at the public SDK boundary: one process runs two engines
// with different reply languages, provider credentials and data directories,
// creates and runs sessions concurrently, and closes both without mutating the
// process environment or leaking request/session state.
func TestEngineTwoInstancesUseDistinctLanguageCredentialsAndData(t *testing.T) {
	// A real global home may hold config.toml plus .env connection credentials.
	// Embedded engines must never load them into the process environment.
	globalHome := filepath.Join(t.TempDir(), "global-home")
	if err := os.MkdirAll(globalHome, 0o700); err != nil {
		t.Fatal(err)
	}
	globalConfig := "default_model = \"global-sentinel\"\n[[providers]]\nname = \"global-sentinel\"\nkind = \"openai\"\nbase_url = \"http://127.0.0.1:9/v1\"\nmodels = [\"x\"]\napi_key_env = \"DEEPZORA_CONNECTION_WP04SENTINEL_KEY\"\n"
	if err := os.WriteFile(filepath.Join(globalHome, "config.toml"), []byte(globalConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte("DEEPZORA_CONNECTION_WP04SENTINEL_KEY=sentinel-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEEPZORA_HOME", globalHome)
	envBefore := append([]string(nil), os.Environ()...)
	workspace := t.TempDir()
	mockEN := newMockProvider(t)
	mockZH := newMockProvider(t)
	dataEN := filepath.Join(t.TempDir(), "data-en")
	dataZH := filepath.Join(t.TempDir(), "data-zh")
	engEN := newTestEngine(t, workspace, mockEN.url(), func(opts *engine.Options) {
		opts.ConfigPath = writeEngineLanguageConfig(t, "en")
		opts.DataDir = dataEN
		opts.Model = "mock/mock-model"
		opts.Providers[0].APIKey = "key-EN"
	})
	engZH := newTestEngine(t, workspace, mockZH.url(), func(opts *engine.Options) {
		opts.ConfigPath = writeEngineLanguageConfig(t, "zh")
		opts.DataDir = dataZH
		opts.Model = "mock/mock-model"
		opts.Providers[0].APIKey = "key-ZH"
	})
	ctx := context.Background()
	sessionEN, err := engEN.NewSession(ctx, engine.SessionOptions{ID: "en-session"})
	if err != nil {
		t.Fatalf("NewSession EN: %v", err)
	}
	sessionZH, err := engZH.NewSession(ctx, engine.SessionOptions{ID: "zh-session"})
	if err != nil {
		t.Fatalf("NewSession ZH: %v", err)
	}
	var runWG sync.WaitGroup
	runErrs := make(chan error, 2)
	for _, pair := range []struct {
		session *engine.Session
		input   string
	}{
		{sessionEN, "hello english"},
		{sessionZH, "hello chinese"},
	} {
		runWG.Add(1)
		go func(session *engine.Session, input string) {
			defer runWG.Done()
			if result, err := session.Run(ctx, input); err != nil || result.Status != engine.TaskCompleted {
				runErrs <- err
			}
		}(pair.session, pair.input)
	}
	runWG.Wait()
	close(runErrs)
	for err := range runErrs {
		t.Fatalf("session run failed: %v", err)
	}

	enRequests := mockEN.recorded()
	zhRequests := mockZH.recorded()
	if len(enRequests) == 0 || len(zhRequests) == 0 {
		t.Fatalf("provider requests: en=%d zh=%d", len(enRequests), len(zhRequests))
	}
	if enRequests[0].Auth != "Bearer key-EN" || zhRequests[0].Auth != "Bearer key-ZH" {
		t.Fatalf("credentials crossed instances: en=%q zh=%q", enRequests[0].Auth, zhRequests[0].Auth)
	}
	enUser := lastUserContent(t, enRequests[0].Body)
	zhUser := lastUserContent(t, zhRequests[0].Body)
	if !strings.Contains(enUser, "use English") || strings.Contains(enUser, "Simplified Chinese") {
		t.Fatalf("English instance user turn = %q, want English response preference only", enUser)
	}
	if !strings.Contains(zhUser, "Simplified Chinese") || strings.Contains(zhUser, "use English") {
		t.Fatalf("Chinese instance user turn = %q, want Simplified Chinese response preference only", zhUser)
	}
	if infos, err := engEN.Sessions(ctx); err != nil || len(infos) != 1 || infos[0].ID != "en-session" {
		t.Fatalf("EN sessions = %+v, %v", infos, err)
	}
	if infos, err := engZH.Sessions(ctx); err != nil || len(infos) != 1 || infos[0].ID != "zh-session" {
		t.Fatalf("ZH sessions = %+v, %v", infos, err)
	}
	for _, dataDir := range []string{dataEN, dataZH} {
		if _, err := os.Stat(dataDir); err != nil {
			t.Fatalf("instance data dir %s missing: %v", dataDir, err)
		}
	}
	if !reflect.DeepEqual(os.Environ(), envBefore) {
		before := map[string]string{}
		for _, entry := range envBefore {
			key, value, _ := strings.Cut(entry, "=")
			before[key] = value
		}
		var changes []string
		seen := map[string]bool{}
		for _, entry := range os.Environ() {
			key, value, _ := strings.Cut(entry, "=")
			seen[key] = true
			if before[key] != value {
				changes = append(changes, key)
			}
		}
		for key := range before {
			if !seen[key] {
				changes = append(changes, "-"+key)
			}
		}
		t.Fatalf("engine instances mutated the process environment: %v", changes)
	}
	if value, ok := os.LookupEnv("DEEPZORA_CONNECTION_WP04SENTINEL_KEY"); ok {
		t.Fatalf("engine loaded global .env credential into process environment: %q", value)
	}

	closeErrs := make(chan error, 2)
	var closeWG sync.WaitGroup
	for _, eng := range []*engine.Engine{engEN, engZH} {
		closeWG.Add(1)
		go func(eng *engine.Engine) {
			defer closeWG.Done()
			if err := eng.Close(ctx); err != nil {
				closeErrs <- err
			}
		}(eng)
	}
	closeWG.Wait()
	close(closeErrs)
	for err := range closeErrs {
		t.Fatalf("concurrent close failed: %v", err)
	}
}
