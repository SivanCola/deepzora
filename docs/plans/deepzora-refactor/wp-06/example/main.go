// Command docs-assistant is a standalone example host for the Deepzora Go SDK.
// It imports only the public engine package and never launches another
// Deepzora engine process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/SivanCola/deepzora/engine"
)

func main() {
	var (
		workspace     = flag.String("workspace", "", "project directory to organize")
		dataDir       = flag.String("data-dir", "", "engine-owned persistence directory")
		baseURL       = flag.String("base-url", "", "OpenAI-compatible provider base URL")
		apiKey        = flag.String("api-key", os.Getenv("DEEPZORA_SDK_EXAMPLE_KEY"), "provider API key")
		model         = flag.String("model", "", "model id")
		providerName  = flag.String("provider-name", "example", "provider routing name")
		kind          = flag.String("kind", "openai", "provider kind")
		prompt        = flag.String("prompt", "", "task for the documentation assistant")
		approveWrites = flag.Bool("approve-writes", false, "approve write_file requests once")
		selfTest      = flag.Bool("self-test", false, "run an offline end-to-end self test against a mock provider")
	)
	flag.Parse()
	if *selfTest {
		if err := runSelfTest(); err != nil {
			fmt.Fprintln(os.Stderr, "self-test failed:", err)
			os.Exit(1)
		}
		fmt.Println("SELF-TEST PASS")
		return
	}
	if *workspace == "" || *dataDir == "" || *baseURL == "" || *model == "" {
		fmt.Fprintln(os.Stderr, "workspace, data-dir, base-url and model are required (or pass --self-test)")
		os.Exit(2)
	}
	if strings.TrimSpace(*prompt) == "" {
		*prompt = "Read the project documentation and write a concise summary to summary.md."
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := engine.Options{
		Workspace:      *workspace,
		DataDir:        *dataDir,
		Model:          *providerName + "/" + *model,
		SystemPrompt:   "You are a documentation assistant. Read project docs and produce concise, accurate summaries.",
		PermissionMode: "workspace-write",
		PermissionAsk:  []string{"write_file"},
		BuiltinTools:   []string{"read_file", "write_file"},
		Providers: []engine.Provider{{
			Name: *providerName, Kind: *kind, BaseURL: *baseURL, Model: *model, APIKey: *apiKey,
		}},
	}
	eng, err := engine.New(ctx, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = eng.Close(context.Background()) }()
	session, err := eng.NewSession(ctx, engine.SessionOptions{})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	result, err := runTurn(ctx, sess{eng: eng, session: session}, *prompt, os.Stdout, *approveWrites)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(result.Text)
}

type sess struct {
	eng     *engine.Engine
	session *engine.Session
}

func runTurn(ctx context.Context, s sess, prompt string, eventsOut io.Writer, approveWrites bool) (engine.TaskResult, error) {
	events, cancel := s.session.Subscribe(128)
	defer cancel()
	task, err := s.session.Submit(ctx, prompt)
	if err != nil {
		return engine.TaskResult{}, err
	}
	for {
		select {
		case ev := <-events:
			switch ev.Kind {
			case engine.EventApprovalRequest:
				if ev.Approval == nil {
					continue
				}
				allow := approveWrites && ev.Approval.Tool == "write_file"
				fmt.Fprintf(eventsOut, "approval %s tool=%s allow=%v\n", ev.Approval.ID, ev.Approval.Tool, allow)
				if err := s.session.Approve(ctx, ev.Approval.ID, engine.ApprovalDecision{Allow: allow}); err != nil {
					return engine.TaskResult{}, err
				}
			case engine.EventText:
				fmt.Fprint(eventsOut, ev.Text)
			case engine.EventNotice:
				fmt.Fprintf(eventsOut, "notice: %s\n", ev.Text)
			}
		case <-task.Done():
			result, _ := task.Result()
			// Drain events already queued so a write approval emitted just before
			// settlement cannot be missed by the example host.
			for {
				select {
				case ev := <-events:
					if ev.Kind == engine.EventApprovalRequest && ev.Approval != nil {
						allow := approveWrites && ev.Approval.Tool == "write_file"
						_ = s.session.Approve(ctx, ev.Approval.ID, engine.ApprovalDecision{Allow: allow})
					}
				default:
					return result, result.Err
				}
			}
		case <-ctx.Done():
			_ = task.Cancel()
			result, _ := task.Wait(context.Background())
			return result, ctx.Err()
		}
	}
}

func runSelfTest() error {
	workspace, err := os.MkdirTemp("", "docs-assistant-workspace-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workspace)
	dataDir, err := os.MkdirTemp("", "docs-assistant-data-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dataDir)
	if err := os.MkdirAll(filepath.Join(workspace, "docs"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(workspace, "docs", "a.md"), []byte("# Alpha\n"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(workspace, "docs", "b.md"), []byte("# Beta\n"), 0o644); err != nil {
		return err
	}
	server := httptest.NewServer(http.HandlerFunc(docsMockProvider))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	eng, err := engine.New(ctx, engine.Options{
		Workspace:      workspace,
		DataDir:        dataDir,
		Model:          "example/mock-model",
		SystemPrompt:   "You are a documentation assistant.",
		PermissionMode: "workspace-write",
		PermissionAsk:  []string{"write_file"},
		BuiltinTools:   []string{"read_file", "write_file"},
		Providers: []engine.Provider{{
			Name: "example", Kind: "openai", BaseURL: server.URL, Model: "mock-model", APIKey: "self-test-key",
		}},
	})
	if err != nil {
		return err
	}
	defer func() { _ = eng.Close(context.Background()) }()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "docs-self-test"})
	if err != nil {
		return err
	}
	events, unsubscribe := session.Subscribe(128)
	defer unsubscribe()
	task, err := session.Submit(ctx, "Organize the docs and write summary.md")
	if err != nil {
		return err
	}
	var lastSeq uint64
	seenIdentity := false
	approved := false
	for {
		select {
		case ev := <-events:
			if ev.InstanceID == "" || ev.SessionID != "docs-self-test" || ev.TaskID != task.ID() || ev.Sequence <= lastSeq {
				return fmt.Errorf("event missing identity/sequence: %+v", ev)
			}
			lastSeq = ev.Sequence
			seenIdentity = true
			if ev.Kind == engine.EventApprovalRequest && ev.Approval != nil && ev.Approval.Tool == "write_file" {
				approved = true
				if err := session.Approve(ctx, ev.Approval.ID, engine.ApprovalDecision{Allow: true}); err != nil {
					return err
				}
			}
		case <-task.Done():
			result, _ := task.Result()
			if result.Status != engine.TaskCompleted {
				return fmt.Errorf("task status %s: %v", result.Status, result.Err)
			}
			if !seenIdentity || !approved {
				return errors.New("missing event identity or write approval")
			}
			data, err := os.ReadFile(filepath.Join(workspace, "summary.md"))
			if err != nil {
				return err
			}
			if !strings.Contains(string(data), "Alpha") || !strings.Contains(string(data), "Beta") {
				return fmt.Errorf("summary.md was not organized: %q", data)
			}
			if err := session.Close(ctx); err != nil {
				return err
			}
			fmt.Println("docs assistant wrote summary.md after approval")
			return nil
		}
	}
}

func docsMockProvider(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(bodyBytes, &body)
	messages, _ := body["messages"].([]any)
	lastUser := ""
	lastUserIndex := -1
	for i, item := range messages {
		msg, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if role, _ := msg["role"].(string); role == "user" {
			lastUser, _ = msg["content"].(string)
			lastUserIndex = i
		}
	}
	toolResults := 0
	for i := lastUserIndex + 1; i >= 0 && i < len(messages); i++ {
		if msg, ok := messages[i].(map[string]any); ok {
			if role, _ := msg["role"].(string); role == "tool" {
				toolResults++
			}
		}
	}
	model, _ := body["model"].(string)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	send := func(payload string) {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
		if flusher != nil {
			flusher.Flush()
		}
	}
	sendText := func(text string) {
		chunk, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-example", "object": "chat.completion.chunk", "model": model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}},
		})
		send(string(chunk))
		send("[DONE]")
	}
	sendTool := func(name, args string) {
		chunk, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-example", "object": "chat.completion.chunk", "model": model,
			"choices": []map[string]any{{
				"index": 0,
				"delta": map[string]any{"role": "assistant", "tool_calls": []map[string]any{{
					"index": 0, "id": "call_example", "type": "function",
					"function": map[string]any{"name": name, "arguments": args},
				}}},
				"finish_reason": "tool_calls",
			}},
		})
		send(string(chunk))
		send("[DONE]")
	}
	_ = lastUser
	switch toolResults {
	case 0:
		sendTool("read_file", `{"path":"docs/a.md"}`)
	case 1:
		args, _ := json.Marshal(map[string]any{
			"path": "summary.md", "content": "# Summary\n\n- Alpha\n- Beta\n",
		})
		sendTool("write_file", string(args))
	default:
		sendText("Created summary.md from the project docs.")
	}
}
