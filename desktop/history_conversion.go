package service

import (
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/i18n"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/transcript"
)

// HistoryMessage is one prior turn, for the frontend to repopulate its transcript
// after a reload.
type HistoryMessage = transcript.Message

func interruptedTurnHistoryNotice(recovery *provider.InterruptedTurnRecovery) HistoryMessage {
	if recovery != nil && recovery.TerminalStatus == "failed" {
		diagnostic := recovery.FailureDiagnostic
		message := "The provider request failed. Check the connection settings and try again."
		detail := provider.FailureDiagnosticDetail(diagnostic)
		if diagnostic != nil {
			if statusMessage := i18n.M.ProviderStatusMessage(diagnostic.Status); statusMessage != "" {
				message = statusMessage
			} else if diagnostic.Status > 0 {
				message = fmt.Sprintf("Provider request failed (HTTP %d).", diagnostic.Status)
			}
			label := provider.ProviderDisplayLabel(diagnostic.ProviderID, diagnostic.ProviderDisplayName, diagnostic.Protocol)
			if label != "" {
				message = label + ": " + message
			}
		}
		return HistoryMessage{Role: "notice", Level: "warn", Code: event.NoticeCodeProviderRequestFailed, Content: message, Detail: detail, Diagnostic: diagnostic}
	}
	return HistoryMessage{
		Role: "notice", Level: "info", Code: event.NoticeCodeCancelledTurn,
		Content: "This turn was interrupted. Partial output is kept for reference; only completed tool pairs and a bounded recovery summary enter the next model turn. Inspect the workspace before continuing or reverting changes.",
	}
}

type HistoryToolCall = transcript.ToolCall

const (
	defaultHistoryPageTurns = 60
	maxHistoryPageTurns     = 200
)

type HistoryPage struct {
	Messages   []HistoryMessage     `json:"messages"`
	StartTurn  int                  `json:"startTurn"`
	EndTurn    int                  `json:"endTurn"`
	TotalTurns int                  `json:"totalTurns"`
	HasOlder   bool                 `json:"hasOlder"`
	Revision   int64                `json:"revision,omitempty"`
	Digest     string               `json:"digest,omitempty"`
	Switch     *HistorySwitchPhases `json:"switch,omitempty"`
}

// HistorySwitchPhases records a session adoption and optional initial page.
// It carries durations, counts and sizes, never paths or message content.
// Snapshot adoption leaves HistoryMs and HistoryCount zero; the frontend
// measures its authoritative snapshot separately. A changed controller may
// require another durable read instead of reusing an obsolete preload.
type HistorySwitchPhases struct {
	ResolveMs    int64 `json:"resolveMs"`
	LoadMs       int64 `json:"loadMs"`
	RebindMs     int64 `json:"rebindMs"`
	HistoryMs    int64 `json:"historyMs"`
	TotalMs      int64 `json:"totalMs"`
	LoadedCount  int   `json:"loadedMessages"`
	LoadedBytes  int64 `json:"loadedBytes"`
	HistoryCount int   `json:"historyEntries"`
	// DurableReads counts target log reads, including refreshes after preload invalidation.
	DurableReads int    `json:"durableReads"`
	Outcome      string `json:"outcome"`
}

func historyPageFromMessagesForTab(tab *WorkspaceTab, ctrl control.SessionAPI, msgs []provider.Message, beforeTurn, limit int) HistoryPage {
	if tab == nil || ctrl == nil {
		return HistoryPage{Messages: []HistoryMessage{}}
	}
	page := historyPageFromProviderMessages(
		msgs,
		historyReplayUserContent,
		ctrl.CheckpointTurnsByMessageIndex(),
		beforeTurn,
		limit,
	)
	// Fingerprint the exact transcript used for this page, without sidecar reads.
	page.Digest, _ = agent.ContentDigestForMessages(msgs)
	return page
}

func normalizeHistoryPageLimit(limit int) int {
	if limit <= 0 {
		return defaultHistoryPageTurns
	}
	if limit > maxHistoryPageTurns {
		return maxHistoryPageTurns
	}
	return limit
}

// historyReplayUserContent keeps only user-authored replay data. Provider-facing
// capability, goal, hook, and resolved-reference context must not be resubmitted.
func historyReplayUserContent(content string) string {
	return control.StripReferencedContextPrefix(control.StripComposePrefixes(content))
}

func historyMessagesFromProvider(msgs []provider.Message, resolveUserContent func(string) string, checkpointTurns map[int]int) []HistoryMessage {
	toolResults := historyToolResultsByID(msgs)
	return historyMessagesFromProviderWithLookups(msgs, resolveUserContent, checkpointTurns, toolResults)
}

func historyMessagesFromProviderWithLookups(
	msgs []provider.Message,
	resolveUserContent func(string) string,
	checkpointTurns map[int]int,
	toolResults map[string]provider.Message,
) []HistoryMessage {
	out := make([]HistoryMessage, 0, len(msgs))
	for index, m := range msgs {
		out = append(out, convertHistoryMessage(index, m, resolveUserContent, checkpointTurns, toolResults)...)
	}
	return out
}

// convertHistoryMessage converts one provider message into its 0..n history
// rows. index is the message's position in the coordinate system of
// checkpointTurns (window-relative for the legacy full-pass callers, absolute
// for the windowed slice API).
func convertHistoryMessage(
	index int,
	m provider.Message,
	resolveUserContent func(string) string,
	checkpointTurns map[int]int,
	toolResults map[string]provider.Message,
) []HistoryMessage {
	var out []HistoryMessage
	if m.Role == provider.Role("compaction") {
		return maintenanceHistoryMessage(m)
	}
	if m.DecisionReceipt != nil {
		return append(out, HistoryMessage{
			Role:            "notice",
			Code:            event.NoticeCodeDecisionReceipt,
			Level:           "info",
			DecisionReceipt: cloneDecisionReceipt(m.DecisionReceipt),
		})
	}
	if rows, handled := historyLocalOnlyRows(m); handled {
		return append(out, rows...)
	}
	content := m.Content
	var checkpointTurn *int
	if m.Role == provider.RoleUser {
		// Match the live steer notice before resolving user text. The resolver
		// strips trailing whitespace required for persisted steer detection (#4044).
		if rows, handled := historySteerRows(m.Content, false); handled {
			return append(out, rows...)
		}
		content = transcript.CollapseExpandedPaste(resolveUserContent(agent.UserMessageText(m)))
		if agent.IsHostGeneratedUserMessage(m) {
			if input, ok := transcript.TeamInput(m); ok {
				return append(out, input)
			}
			return out
		}
		if turn, ok := checkpointTurns[index]; ok {
			turnCopy := turn
			checkpointTurn = &turnCopy
		}
	}
	reasoning := ""
	if m.Role == provider.RoleAssistant || m.LocalOnly {
		reasoning = m.ReasoningContent
	}
	displayRole := string(m.Role)
	if m.LocalOnly {
		displayRole = "assistant"
	}
	hm := HistoryMessage{MessageID: m.ID, Role: displayRole, Content: content, CheckpointTurn: checkpointTurn, CreatedAt: m.CreatedAt, Reasoning: reasoning, WorkDurationMs: m.WorkDurationMs}
	if m.Role == provider.RoleAssistant && len(m.MemoryCitations) > 0 {
		hm.MemoryCitations = append([]provider.MemoryCitation(nil), m.MemoryCitations...)
	}
	if m.Role == provider.RoleUser && content != m.Content {
		replay := historyReplayUserContent(m.Content)
		if replay != content {
			hm.SubmitText = replay
		}
	}
	populateHistoryContext(&hm, m, toolResults)
	hasVisibleLocalContent := strings.TrimSpace(hm.Content) != "" || strings.TrimSpace(hm.Reasoning) != "" || len(hm.ToolCalls) > 0 || (!m.LocalOnly && m.Role == provider.RoleTool)
	if !m.LocalOnly || hasVisibleLocalContent {
		out = append(out, hm)
	}
	for _, receipt := range m.DecisionReceipts {
		if receipt == nil {
			continue
		}
		out = append(out, HistoryMessage{
			Role:            "notice",
			Code:            event.NoticeCodeDecisionReceipt,
			Level:           "info",
			DecisionReceipt: cloneDecisionReceipt(receipt),
		})
	}
	if m.LocalOnly && m.InterruptedTurn != nil {
		out = append(out, interruptedTurnHistoryNotice(m.InterruptedTurn))
	}
	return out
}

// Tool results are looked up within the caller's history window.
func populateHistoryContext(hm *HistoryMessage, m provider.Message, toolResults map[string]provider.Message) {
	hm.ServerSearch = historyServerSearch(m.ServerSearch)
	inputs := m.ImageInputs
	if len(inputs) == 0 && len(m.Images) > 0 {
		// Live providers still carry transient image encodings; display them
		// through the same current input representation used after persistence.
		if stored, err := m.StorageView(); err == nil {
			inputs = stored.ImageInputs
		}
	}
	hm.Attachments = historyDisplayAttachments(inputs)
	if (m.Role == provider.RoleAssistant || m.LocalOnly) && len(m.ToolCalls) > 0 {
		hm.ToolCalls = make([]HistoryToolCall, len(m.ToolCalls))
		for i, tc := range m.ToolCalls {
			// Historical tool calls are immutable facts. Never rewrite todo_write
			// arguments by interpreting later results as current todo state.
			hm.ToolCalls[i] = historyToolCall(tc, tc.Arguments, toolResults[tc.ID])
		}
	}
	if m.Role == provider.RoleTool && !m.LocalOnly {
		hm.ToolCallID = m.ToolCallID
		hm.ToolName = m.Name
		hm.Content, hm.ToolResultArchived, hm.ToolResultError = historyToolResultContent(m.Content, m.ToolCallID != "")
		hm.Execution = m.ToolExecution
	}
}

func cloneDecisionReceipt(in *provider.DecisionReceipt) *provider.DecisionReceipt {
	if in == nil {
		return nil
	}
	copy := *in
	return &copy
}

func historyPageFromProviderMessages(
	msgs []provider.Message,
	resolveUserContent func(string) string,
	checkpointTurns map[int]int,
	beforeTurn, limit int,
) HistoryPage {
	limit = normalizeHistoryPageLimit(limit)
	totalTurns := visibleHistoryUserTurns(msgs, resolveUserContent)
	if beforeTurn <= 0 || beforeTurn > totalTurns {
		beforeTurn = totalTurns
	}
	startTurn := max(beforeTurn-limit, 0)
	page := HistoryPage{
		StartTurn:  startTurn,
		EndTurn:    beforeTurn,
		TotalTurns: totalTurns,
		HasOlder:   startTurn > 0,
	}
	if len(msgs) == 0 || startTurn >= beforeTurn {
		page.Messages = []HistoryMessage{}
		return page
	}
	pageMessages, originalIndexes := providerMessagesForVisibleTurnRange(msgs, resolveUserContent, startTurn, beforeTurn)
	page.Messages = historyMessagesFromProviderWithLookups(
		pageMessages,
		resolveUserContent,
		checkpointTurnsForProviderWindow(checkpointTurns, originalIndexes),
		historyToolResultsByID(msgs),
	)
	return page
}

func visibleHistoryUserTurns(msgs []provider.Message, resolveUserContent func(string) string) int {
	total := 0
	for _, msg := range msgs {
		if isVisibleHistoryUser(msg, resolveUserContent) {
			total++
		}
	}
	return total
}

func isVisibleHistoryUser(msg provider.Message, resolveUserContent func(string) string) bool {
	return agent.IsUserAuthoredTurnMessage(msg)
}

func providerMessagesForVisibleTurnRange(msgs []provider.Message, resolveUserContent func(string) string, startTurn, endTurn int) ([]provider.Message, []int) {
	out := make([]provider.Message, 0, len(msgs))
	indexes := make([]int, 0, len(msgs))
	turn := -1
	for index, msg := range msgs {
		if isVisibleHistoryUser(msg, resolveUserContent) {
			turn++
		}
		if turn < 0 {
			if startTurn == 0 {
				out = append(out, msg)
				indexes = append(indexes, index)
			}
			continue
		}
		if turn >= startTurn && turn < endTurn {
			out = append(out, msg)
			indexes = append(indexes, index)
		}
	}
	return out, indexes
}

func checkpointTurnsForProviderWindow(checkpointTurns map[int]int, originalIndexes []int) map[int]int {
	if len(checkpointTurns) == 0 || len(originalIndexes) == 0 {
		return nil
	}
	out := map[int]int{}
	for pageIndex, originalIndex := range originalIndexes {
		if turn, ok := checkpointTurns[originalIndex]; ok {
			out[pageIndex] = turn
		}
	}
	return out
}
