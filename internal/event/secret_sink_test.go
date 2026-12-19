package event

import (
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretSinkMasksCrossEventValuesAndPreservesTypedUsage(t *testing.T) {
	secrets.WatchValues(t.Name(), func() []secrets.Labeled {
		return []secrets.Labeled{{Label: "STREAM_EVENT", Value: "event-private-value-7319"}, {Label: "PIN_EVENT", Value: "7319"}}
	})
	events := []Event{}
	sink := NewSecretSink(FuncSink(func(e Event) { events = append(events, e) }))
	sink.Emit(Event{Kind: Text, MessageID: "secret-message", Text: "before event-pri"})
	sink.Emit(Event{Kind: Usage, Usage: &provider.Usage{TotalTokens: 7319, RequestCount: 1}})
	sink.Emit(Event{Kind: Text, MessageID: "secret-message", Text: "vate-value-7319 after"})
	sink.Emit(Event{Kind: Usage, Usage: &provider.Usage{TotalTokens: 7319, RequestCount: 1}})
	sink.Emit(Event{Kind: TurnDone})
	var text strings.Builder
	for _, e := range events {
		if e.Kind == Text {
			text.WriteString(e.Text)
		}
		if e.Kind == Usage && e.Usage.TotalTokens != 7319 {
			t.Fatal("masking corrupted a typed usage counter")
		}
	}
	if got := text.String(); got != "before [secret:STREAM_EVENT] after" {
		t.Fatalf("cross-event value leaked: %q", got)
	}
}

var _ OptionalSinkCapabilities = (*SecretSink)(nil)
var _ CheckedSink = (*SecretSink)(nil)
var _ OptionalSinkCapabilities = (*TeamUsageSink)(nil)

func TestSecretSinkCommittedProofKeepsInvalidationMarker(t *testing.T) {
	value := "committed-proof-private-8190"
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return []secrets.Labeled{{Label: "COMMITTED", Value: value}} })
	t.Cleanup(func() { secrets.UnwatchValues(t.Name()) })
	var received Event
	sink := NewSecretSink(FuncSink(func(e Event) { received = e }))
	sink.Emit(Event{Kind: ToolResult, CommittedMessage: &provider.Message{Role: provider.RoleAssistant, ReasoningContent: value, ReasoningSignature: "proof"}})
	if received.CommittedMessage == nil || !received.CommittedMessage.SecretReplayInvalidated || strings.Contains(received.CommittedMessage.ReasoningContent, value) {
		t.Fatal("committed message lost its proof invalidation marker")
	}
}

func TestSecretSinkFlushPreservesShortValueWordBoundary(t *testing.T) {
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return []secrets.Labeled{{Label: "SHORT_FLUSH", Value: "4496"}} })
	t.Cleanup(func() { secrets.UnwatchValues(t.Name()) })
	var text strings.Builder
	sink := NewSecretSink(FuncSink(func(e Event) {
		if e.Kind == Text {
			text.WriteString(e.Text)
		}
	}))
	sink.Emit(Event{Kind: Text, Text: "order-x"})
	sink.Emit(Event{Kind: Text, Text: "4496"})
	sink.Emit(Event{Kind: TurnDone})
	if text.String() != "order-x4496" {
		t.Fatalf("standalone projection changed ordinary order text: %q", text.String())
	}
}

func TestSecretSinkPolicyScopesEventMasking(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "instance-a", "bot-channels")
	dirB := filepath.Join(root, "instance-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "EVENT_A", Value: "event-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "EVENT_B", Value: "event-b-private-value-0002"}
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

	run := func(policy *secrets.Policy, text string) Event {
		var received Event
		var inner Sink = FuncSink(func(e Event) { received = e })
		sink := NewSecretSinkForPolicy(inner, policy)
		sink.Emit(Event{Kind: Notice, Text: text})
		return received
	}
	text := valueA.Value + " " + valueB.Value
	gotA := run(policyA, text)
	if strings.Contains(gotA.Text, valueA.Value) || !strings.Contains(gotA.Text, valueB.Value) {
		t.Fatalf("policy A event masking = %q", gotA.Text)
	}
	gotB := run(policyB, text)
	if strings.Contains(gotB.Text, valueB.Value) || !strings.Contains(gotB.Text, valueA.Value) {
		t.Fatalf("policy B event masking = %q", gotB.Text)
	}
	legacy := run(nil, text)
	if strings.Contains(legacy.Text, valueA.Value) || strings.Contains(legacy.Text, valueB.Value) {
		t.Fatalf("legacy event masking = %q", legacy.Text)
	}

	// Delta streams must use the same policy snapshot as whole events.
	streamRun := func(policy *secrets.Policy) string {
		var received strings.Builder
		sink := NewSecretSinkForPolicy(FuncSink(func(e Event) {
			if e.Kind == Text {
				received.WriteString(e.Text)
			}
		}), policy)
		sink.Emit(Event{Kind: Text, MessageID: "m1", Text: "before " + valueA.Value[:8]})
		sink.Emit(Event{Kind: Text, MessageID: "m1", Text: valueA.Value[8:] + " " + valueB.Value})
		sink.Emit(Event{Kind: TurnDone})
		return received.String()
	}
	streamA := streamRun(policyA)
	if strings.Contains(streamA, valueA.Value) || !strings.Contains(streamA, valueB.Value) || !strings.Contains(streamA, "[secret:EVENT_A]") {
		t.Fatalf("policy A stream masking = %q", streamA)
	}
	streamB := streamRun(policyB)
	if strings.Contains(streamB, valueB.Value) || !strings.Contains(streamB, valueA.Value) || !strings.Contains(streamB, "[secret:EVENT_B]") {
		t.Fatalf("policy B stream masking = %q", streamB)
	}
}

type mutationCaptureSink struct {
	FuncSink
	mutation WorkspaceMutation
}

func (s *mutationCaptureSink) RecordWorkspaceMutation(m WorkspaceMutation) { s.mutation = m }

func TestSecretSinkAuditProjectionUsesInstancePolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "audit-a", "bot-channels")
	dirB := filepath.Join(root, "audit-b", "team")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	keyB := "team:" + dirB
	valueA := secrets.Labeled{Label: "AUDIT_A", Value: "audit-a-private-value-0001"}
	valueB := secrets.Labeled{Label: "AUDIT_B", Value: "audit-b-private-value-0002"}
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

	paths := []string{valueA.Value + "/file", valueB.Value + "/file"}
	run := func(policy *secrets.Policy) WorkspaceMutation {
		inner := &mutationCaptureSink{}
		NewSecretSinkForPolicy(inner, policy).RecordWorkspaceMutation(WorkspaceMutation{ToolName: "write_file", Paths: paths})
		return inner.mutation
	}
	gotA := run(policyA)
	if len(gotA.Paths) != 2 || strings.Contains(gotA.Paths[0], valueA.Value) || !strings.Contains(gotA.Paths[1], valueB.Value) {
		t.Fatalf("policy A audit projection = %v", gotA.Paths)
	}
	gotB := run(policyB)
	if len(gotB.Paths) != 2 || !strings.Contains(gotB.Paths[0], valueA.Value) || strings.Contains(gotB.Paths[1], valueB.Value) {
		t.Fatalf("policy B audit projection = %v", gotB.Paths)
	}
	legacy := run(nil)
	if len(legacy.Paths) != 2 || strings.Contains(legacy.Paths[0], valueA.Value) || strings.Contains(legacy.Paths[1], valueB.Value) {
		t.Fatalf("legacy audit projection = %v", legacy.Paths)
	}
}

func TestMaskingPreservesHostEventKindAndDomainCounters(t *testing.T) {
	values := []secrets.Labeled{{Label: "EVENT_WORD", Value: "notice"}, {Label: "EVENT_COUNT", Value: "8614"}}
	secrets.WatchValues(t.Name(), func() []secrets.Labeled { return values })
	t.Cleanup(func() { secrets.UnwatchValues(t.Name()); secrets.ForgetValues(values) })
	var received Event
	sink := NewSecretSink(FuncSink(func(e Event) { received = e }))
	sink.Emit(Event{Kind: Notice, Text: "notice", DomainPayload: []byte(`{"sequence":8614,"text":"8614"}`)})
	if received.Kind != Notice || received.Text != "[secret:EVENT_WORD]" || string(received.DomainPayload) != `{"sequence":8614,"text":"[secret:EVENT_COUNT]"}` {
		t.Fatalf("host event contract was masked: %+v", received)
	}
}
