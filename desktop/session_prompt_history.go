package service

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/session"
)

// PromptHistoryEntry is one user prompt extracted from a session JSONL file.
// The frontend uses these for ↑/↓ prompt-history navigation.
type PromptHistoryEntry struct {
	Text        string `json:"text"`
	At          int64  `json:"at"` // unix ms
	SessionPath string `json:"sessionPath"`
	Turn        int    `json:"turn"`
}

// PromptHistoryResult is returned as one host value. It carries one loaded tape
// segment plus the cursor needed to keep walking toward older prompts.
type PromptHistoryResult struct {
	Entries     []PromptHistoryEntry `json:"entries"`
	Nonce       string               `json:"nonce"`
	OlderCursor string               `json:"olderCursor,omitempty"`
	HasOlder    bool                 `json:"hasOlder"`
}

// invalidatePromptHistoryCache resets the lazy prompt-history tape so the next
// ScanPromptHistory call rebuilds session order and reloads sessions on demand.
// Called from every session-mutating path: NewSession, ClearSession,
// DeleteSession, RestoreSession, PurgeTrashedSession, RenameSession.
func (a *App) invalidatePromptHistoryCache() {
	a.promptHistoryMu.Lock()
	a.promptHistoryTape = nil
	a.promptHistoryMu.Unlock()
}

const (
	promptHistoryPageLimit    = 50
	promptHistoryMaxPageLimit = 200
)

type promptHistoryRequest struct {
	Nonce  string `json:"nonce,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type promptHistoryCursor struct {
	Nonce   string `json:"n"`
	Session int    `json:"s"`
	Offset  int    `json:"o"`
}

type promptHistoryTape struct {
	nonce       string
	dir         string
	currentPath string
	read        func(session.SessionInfo) ([]provider.Message, error)
	sessions    []session.SessionInfo
	loaded      map[string][]PromptHistoryEntry
}

// ScanPromptHistory returns the next prompt-history tape segment. The request is
// a JSON string so the binding stays one-argument while the protocol can
// carry a cursor and page limit.
func (a *App) ScanPromptHistory(rawRequest string) (PromptHistoryResult, error) {
	var req promptHistoryRequest
	if strings.TrimSpace(rawRequest) != "" {
		if err := json.Unmarshal([]byte(rawRequest), &req); err != nil {
			return PromptHistoryResult{}, fmt.Errorf("invalid prompt history request: %w", err)
		}
	}
	a.mu.RLock()
	tab := a.activeTabLocked()
	scope, root, current := "global", "", ""
	if tab != nil {
		scope, root, current = tab.Scope, tab.WorkspaceRoot, tab.SessionID
	}
	a.mu.RUnlock()
	a.promptHistoryMu.Lock()
	tape, err := a.promptHistoryTapeForLocked(scope, root, current)
	if err != nil {
		a.promptHistoryMu.Unlock()
		return PromptHistoryResult{}, err
	}

	result := tape.readOlder(req.Cursor, promptHistoryLimit(req.Limit))
	a.promptHistoryMu.Unlock()
	return result, nil
}

func promptHistoryLimit(limit int) int {
	if limit <= 0 {
		return promptHistoryPageLimit
	}
	if limit > promptHistoryMaxPageLimit {
		return promptHistoryMaxPageLimit
	}
	return limit
}

func (a *App) promptHistoryTapeForLocked(scope, root, currentID string) (*promptHistoryTape, error) {
	key := scope + "\x00" + root
	if a.promptHistoryTape != nil && a.promptHistoryTape.dir == key && a.promptHistoryTape.currentPath == currentID {
		return a.promptHistoryTape, nil
	}
	tape, err := a.newPromptHistoryTape(scope, root, currentID)
	if err != nil {
		return nil, err
	}
	a.promptHistoryTape = tape
	return tape, nil
}

func (a *App) newPromptHistoryTape(scope, root, currentID string) (*promptHistoryTape, error) {
	sessions, err := a.workspaceHistorySessions(scope, root)
	if err != nil {
		return nil, err
	}
	for i, info := range sessions {
		if info.SessionID == currentID {
			copy(sessions[1:i+1], sessions[:i])
			sessions[0] = info
			break
		}
	}
	return &promptHistoryTape{
		nonce: rand.Text(), dir: scope + "\x00" + root, currentPath: currentID,
		sessions: sessions, loaded: map[string][]PromptHistoryEntry{},
		read: func(info session.SessionInfo) ([]provider.Message, error) {
			return a.desktopSessionService("").Query().History(a.bootContext(), info.Ref)
		},
	}, nil
}

func (t *promptHistoryTape) readOlder(cursor string, limit int) PromptHistoryResult {
	c := promptHistoryCursor{Nonce: t.nonce}
	if decoded, ok := decodePromptHistoryCursor(cursor); ok && decoded.Nonce == t.nonce {
		c = decoded
	}
	if c.Session < 0 {
		c.Session = 0
	}
	if c.Offset < 0 {
		c.Offset = 0
	}

	out := make([]PromptHistoryEntry, 0, limit)
	sessionIndex := c.Session
	offset := c.Offset
	for sessionIndex < len(t.sessions) && len(out) < limit {
		entries, err := t.entriesForSession(sessionIndex)
		if err != nil || offset >= len(entries) {
			sessionIndex++
			offset = 0
			continue
		}

		end := min(len(entries), offset+limit-len(out))
		out = append(out, entries[offset:end]...)
		offset = end
		if offset >= len(entries) && len(out) < limit {
			sessionIndex++
			offset = 0
		}
	}

	if sessionIndex < len(t.sessions) {
		if entries, ok := t.loaded[t.sessions[sessionIndex].SessionID]; ok && offset >= len(entries) {
			sessionIndex++
			offset = 0
		}
	}
	hasOlder := sessionIndex < len(t.sessions)
	olderCursor := ""
	if hasOlder {
		olderCursor = encodePromptHistoryCursor(promptHistoryCursor{Nonce: t.nonce, Session: sessionIndex, Offset: offset})
	}
	return PromptHistoryResult{Entries: out, Nonce: t.nonce, OlderCursor: olderCursor, HasOlder: hasOlder}
}

func (t *promptHistoryTape) readAll() []PromptHistoryEntry {
	out := []PromptHistoryEntry{}
	cursor := ""
	for {
		page := t.readOlder(cursor, promptHistoryMaxPageLimit)
		out = append(out, page.Entries...)
		if !page.HasOlder || page.OlderCursor == "" {
			return out
		}
		cursor = page.OlderCursor
	}
}

func (t *promptHistoryTape) entriesForSession(index int) ([]PromptHistoryEntry, error) {
	if index < 0 || index >= len(t.sessions) {
		return nil, nil
	}
	info := t.sessions[index]
	if entries, ok := t.loaded[info.SessionID]; ok {
		return entries, nil
	}
	messages, err := t.read(info)
	if err != nil {
		return nil, err
	}
	entries := promptHistoryEntries(info, messages)
	sortPromptHistoryNewestFirst(entries)
	t.loaded = map[string][]PromptHistoryEntry{info.SessionID: entries}
	return entries, nil
}

func promptHistoryEntries(info session.SessionInfo, messages []provider.Message) []PromptHistoryEntry {
	var entries []PromptHistoryEntry
	for _, message := range messages {
		if !agent.IsUserAuthoredTurnMessage(message) {
			continue
		}
		text := sessionUserPromptText(message, historyReplayUserContent)
		if text == "" {
			continue
		}
		at := message.CreatedAt
		if at == 0 {
			at = info.UpdatedAt.UnixMilli()
		}
		entries = append(entries, PromptHistoryEntry{Text: text, At: at, SessionPath: sessionRoute(info.SessionID), Turn: len(entries)})
	}
	return entries
}

func encodePromptHistoryCursor(cursor promptHistoryCursor) string {
	b, err := json.Marshal(cursor)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodePromptHistoryCursor(value string) (promptHistoryCursor, bool) {
	if strings.TrimSpace(value) == "" {
		return promptHistoryCursor{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return promptHistoryCursor{}, false
	}
	var cursor promptHistoryCursor
	if err := json.Unmarshal(b, &cursor); err != nil {
		return promptHistoryCursor{}, false
	}
	return cursor, true
}

func promptHistoryEntryNewer(a, b PromptHistoryEntry) bool {
	if a.At != b.At {
		return a.At > b.At
	}
	if a.SessionPath != b.SessionPath {
		return a.SessionPath > b.SessionPath
	}
	return a.Turn > b.Turn
}

func sortPromptHistoryNewestFirst(entries []PromptHistoryEntry) {
	sort.Slice(entries, func(i, j int) bool {
		return promptHistoryEntryNewer(entries[i], entries[j])
	})
}

func sessionUserPromptText(message provider.Message, resolveUserContent func(string) string) string {
	if strings.TrimSpace(message.RawContent) != "" {
		return strings.TrimSpace(agent.UserMessageText(message))
	}
	return strings.TrimSpace(resolveUserContent(strings.TrimSpace(message.Content)))
}
