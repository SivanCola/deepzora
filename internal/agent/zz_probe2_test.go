package agent

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/evidence"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/testutil"
	"github.com/SivanCola/deepzora/internal/tool"
)

type auditProbe2 struct {
	event.Sink
	got []evidence.DelegationAudit
}

func (p *auditProbe2) RecordDelegationAudit(a evidence.DelegationAudit) { p.got = append(p.got, a) }

func TestZZProbeThroughSubagentRunner(t *testing.T) {
	root := t.TempDir()
	probe := &auditProbe2{Sink: event.Discard}
	reg := tool.NewRegistry()
	reg.Add(fakeReadFileTool{})
	prov := &scriptedProvider{name: "p", turns: [][]provider.Chunk{
		{testutil.ToolCallChunk("1", "read_file", `{"path":"a.go"}`), {Type: provider.ChunkDone}},
		{{Type: provider.ChunkText, Text: "done"}, {Type: provider.ChunkDone}},
	}}
	task := NewSubagentRunner(SubagentRunnerOptions{Provider: prov, Pricing: nil, ParentRegistry: reg, MaxSteps: 20, ContextWindow: 0, CompactRatio: 0, Temperature: 0.0, ArchiveDir: "", SysPrompt: "sys", Gate: nil, SubagentModel: "", SubagentEffort: "", ResolveProvider: nil}).
		WithTranscripts(mustSubagentStore(t), root, "base", "high").
		WithScheduler(NewSubagentScheduler(4, 4))
	ctx := withCallContext(context.Background(), "call-1", probe, nil, false)
	if _, err := task.Execute(ctx, []byte(`{"prompt":"inspect a.go"}`)); err != nil {
		t.Fatalf("task: %v", err)
	}
	t.Logf("audits через SubagentRunner: %d", len(probe.got))
	if len(probe.got) == 0 {
		t.Fatal("no audit through the SubagentRunner path")
	}
}
