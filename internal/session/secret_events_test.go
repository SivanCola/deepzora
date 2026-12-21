package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestPersistedSignedMessageMarksInvalidatedProofRatherThanReplayingChangedBytes(t *testing.T) {
	value := "proof-private-value-29184756"
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return []secrets.Labeled{{Label: "PROOF", Value: value}} })
	raw, _ := json.Marshal(map[string]any{"message": provider.Message{Role: provider.RoleAssistant, ThinkingBlocks: []provider.ThinkingBlock{{Type: "thinking", Thinking: value, Signature: "opaque-proof"}}, ReasoningState: provider.ReasoningComplete}})
	projected := maskSessionEvent(Event{Kind: "message/complete", Payload: raw})
	if strings.Contains(string(projected), value) {
		t.Fatal("signed content leaked into persistence")
	}
	var payload struct {
		Message provider.Message `json:"message"`
	}
	if err := json.Unmarshal(projected, &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Message.SecretReplayInvalidated {
		t.Fatal("changed proof remained replayable")
	}
	if err := provider.CheckSecretSignedReplay(provider.Request{Messages: []provider.Message{payload.Message}}); !errors.Is(err, provider.ErrSecretSignedReplay) {
		t.Fatalf("invalid proof was not refused: %v", err)
	}
}

func TestPersistedUnsignedNumericArgumentsRemainValidJSONAfterMasking(t *testing.T) {
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return []secrets.Labeled{{Label: "ARGUMENT_PIN", Value: "9546"}} })
	t.Cleanup(func() { secrets.UnwatchValues(t.Name()) })
	for _, kind := range []string{"message/complete", "message/upsert"} {
		message := provider.Message{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "call", Name: "fixture", Arguments: `{"pin":9546,"pin":"safe"}`}}}
		raw, _ := json.Marshal(map[string]any{"message": message})
		projected := maskSessionEvent(Event{Kind: kind, Payload: raw})
		var payload struct {
			Message provider.Message `json:"message"`
		}
		if err := json.Unmarshal(projected, &payload); err != nil {
			t.Fatal(err)
		}
		args := payload.Message.ToolCalls[0].Arguments
		if !json.Valid([]byte(args)) || args != `{"pin":"[secret:ARGUMENT_PIN]","pin":"safe"}` {
			t.Fatalf("%s corrupted nested arguments: %s", kind, args)
		}
	}
}

func TestSessionEventMaskingUsesInstanceSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "session-a", "bot-channels")
	dirB := filepath.Join(root, "session-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "SESS_A", Value: "session-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "SESS_B", Value: "session-b-private-value-0002"}
	t.Cleanup(func() {
		secrets.UnwatchValues(keyA)
		secrets.UnwatchValues(keyB)
		secrets.ForgetValues([]secrets.Labeled{valueA, valueB})
	})
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueA}, nil })
	secrets.WatchValuesChecked(keyB, func() ([]secrets.Labeled, error) { return []secrets.Labeled{valueB}, nil })
	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	policyB := secrets.NewPolicy(false, false, nil)
	policyB.AddHostSecretPaths(dirB)

	raw, _ := json.Marshal(map[string]any{"message": provider.Message{Role: provider.RoleAssistant, Content: valueA.Value + " " + valueB.Value}})
	event := Event{Kind: "message/complete", Payload: raw}
	gotA := string(maskSessionEventForContext(secrets.WithPolicy(context.Background(), policyA), event))
	if strings.Contains(gotA, valueA.Value) || !strings.Contains(gotA, valueB.Value) {
		t.Fatalf("policy A session event = %s", gotA)
	}
	gotB := string(maskSessionEventForContext(secrets.WithPolicy(context.Background(), policyB), event))
	if strings.Contains(gotB, valueB.Value) || !strings.Contains(gotB, valueA.Value) {
		t.Fatalf("policy B session event = %s", gotB)
	}
	legacy := string(maskSessionEvent(event))
	if strings.Contains(legacy, valueA.Value) || strings.Contains(legacy, valueB.Value) {
		t.Fatalf("legacy session event = %s", legacy)
	}
}

func TestProofMarkerPreservesEnvelopeBytesUnknownMembersAndDuplicateKeys(t *testing.T) {
	raw := json.RawMessage(`{ "message": {"future":1,"future":2,"content":"clean"}, "opaque":1, "opaque":2 }`)
	want := `{ "message": {"future":1,"future":2,"content":"clean","secret_replay_invalidated":true}, "opaque":1, "opaque":2 }`
	if got := string(markSecretReplayPayload(raw)); got != want {
		t.Fatalf("proof marker rewrote envelope: %s", got)
	}
}
