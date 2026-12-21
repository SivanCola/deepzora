// Command docs-organizer is a portable Deepzora Extension Protocol v2 sidecar
// example. It uses only the Go standard library and newline-delimited JSON-RPC:
// hosts draw its panel with native widgets and route every operation through
// declared UI actions. Organize publishes a panel, apply writes one summary,
// cancel never writes.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type panelItem struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Bucket string `json:"bucket,omitempty"`
}

type panelBucket struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

type panelPayload struct {
	Title       string        `json:"title,omitempty"`
	Description string        `json:"description,omitempty"`
	Items       []panelItem   `json:"items"`
	Buckets     []panelBucket `json:"buckets,omitempty"`
	Draggable   bool          `json:"draggable,omitempty"`
	Actions     []actionRef   `json:"actions,omitempty"`
}

type actionRef struct {
	ActionID string `json:"actionId"`
	Label    string `json:"label"`
}

type organizer struct {
	sessionID     string
	generation    uint64
	workspaceRoot string
	nextID        int
}

func main() {
	o := &organizer{}
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for {
		line, err := in.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			if o.handleLine(in, out, bytes.TrimSpace(line)) {
				_ = out.Flush()
			}
			_ = out.Flush()
		}
		if err != nil {
			if err == io.EOF {
				return
			}
			return
		}
	}
}

func (o *organizer) handleLine(in *bufio.Reader, out *bufio.Writer, line []byte) bool {
	var env rpcEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return false
	}
	if env.Method == "" {
		return false
	}
	if len(env.ID) == 0 {
		return false
	}
	result, rerr := o.dispatch(in, out, env.Method, env.Params)
	response := map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(env.ID)}
	if rerr != nil {
		response["error"] = rerr
	} else {
		response["result"] = result
	}
	encoded, _ := json.Marshal(response)
	_, _ = out.Write(append(encoded, '\n'))
	return true
}

func (o *organizer) dispatch(in *bufio.Reader, out *bufio.Writer, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "extension/initialize":
		var p struct {
			Session struct {
				SessionID     string `json:"sessionId"`
				WorkspaceRoot string `json:"workspaceRoot"`
				Generation    uint64 `json:"generation"`
			} `json:"session"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpcError{Code: -32602, Message: "invalid initialize params"}
		}
		o.sessionID = p.Session.SessionID
		o.workspaceRoot = p.Session.WorkspaceRoot
		o.generation = p.Session.Generation
		return map[string]any{
			"protocolVersion": "2",
			"name":            "docs-organizer",
			"version":         "0.1.0",
			"uiActions": []map[string]any{
				{"actionId": "organize", "label": "Organize documents"},
				{"actionId": "apply", "label": "Apply"},
				{"actionId": "cancel", "label": "Cancel"},
			},
			"stateSchemaVersion": 0,
		}, nil
	case "extension/shutdown":
		return map[string]any{"accepted": true}, nil
	case "extension/ui/action":
		return o.action(in, out, params)
	case "extension/ui/submit":
		var p struct {
			SurfaceID string         `json:"surfaceId"`
			Values    map[string]any `json:"values"`
		}
		_ = json.Unmarshal(params, &p)
		if cancelled, _ := p.Values["cancelled"].(bool); cancelled {
			return map[string]any{"accepted": true, "message": "Cancelled; no files written."}, nil
		}
		return map[string]any{"accepted": true}, nil
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found: " + method}
	}
}

func (o *organizer) action(in *bufio.Reader, out *bufio.Writer, raw json.RawMessage) (any, *rpcError) {
	var p struct {
		ActionID   string            `json:"actionId"`
		SessionID  string            `json:"sessionId"`
		Generation uint64            `json:"generation"`
		Args       map[string]string `json:"args"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid action params"}
	}
	switch p.ActionID {
	case "organize":
		items := o.scanDocuments(p.Args["files"])
		if len(items) == 0 {
			return map[string]any{"accepted": false, "message": "No Markdown documents found under the workspace."}, nil
		}
		payload := panelPayload{
			Title:       "Organize documents",
			Description: "Drag documents into buckets in the host panel, then apply or cancel.",
			Items:       items,
			Buckets: []panelBucket{
				{ID: "guides", Label: "Guides"},
				{ID: "reference", Label: "Reference"},
				{ID: "archive", Label: "Archive"},
			},
			Draggable: true,
			Actions: []actionRef{
				{ActionID: "apply", Label: "Apply"},
				{ActionID: "cancel", Label: "Cancel"},
			},
		}
		if err := o.publish(in, out, "organizer-panel", "panel", payload); err != nil {
			return map[string]any{"accepted": false, "message": "panel publish failed: " + err.Error()}, nil
		}
		return map[string]any{"accepted": true, "message": fmt.Sprintf("Organizer panel ready with %d documents.", len(items))}, nil
	case "apply":
		assignments := parseAssignments(p.Args["items"])
		items := o.scanDocuments(p.Args["files"])
		if assignments == nil {
			assignments = map[string]string{}
			for _, item := range items {
				assignments[item.ID] = item.Bucket
			}
		}
		path, wrote, err := o.writeSummary(assignments)
		if err != nil {
			return map[string]any{"accepted": false, "message": "could not write summary: " + err.Error()}, nil
		}
		message := "Summary written once to " + filepath.Base(path) + "."
		if !wrote {
			message = "Summary already exists; no duplicate write."
		}
		_ = o.publish(in, out, "organizer-result", "notification", map[string]any{
			"title": "Documents organized", "body": message, "severity": "info",
		})
		return map[string]any{"accepted": true, "message": message}, nil
	case "cancel":
		_ = o.publish(in, out, "organizer-result", "notification", map[string]any{
			"title": "Organisation canceled", "body": "No files were written.", "severity": "info",
		})
		return map[string]any{"accepted": true, "message": "Cancelled; no files written."}, nil
	default:
		return map[string]any{"accepted": false, "message": "unknown action " + p.ActionID}, nil
	}
}

func (o *organizer) publish(in *bufio.Reader, out *bufio.Writer, surfaceID, kind string, payload any) error {
	o.nextID++
	id := fmt.Sprintf("ext-%d", o.nextID)
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	params := map[string]any{
		"surfaceId": surfaceID, "sessionId": o.sessionID, "generation": o.generation,
		"kind": kind, "payload": json.RawMessage(rawPayload),
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "host/ui/publish", "params": params})
	if _, err := out.Write(append(body, '\n')); err != nil {
		return err
	}
	if err := out.Flush(); err != nil {
		return err
	}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var response rpcEnvelope
		if json.Unmarshal(trimmed, &response) != nil {
			continue
		}
		var responseID string
		if json.Unmarshal(response.ID, &responseID) != nil || responseID != id {
			continue
		}
		if response.Error != nil {
			return fmt.Errorf("%s", response.Error.Message)
		}
		return nil
	}
}

func (o *organizer) scanDocuments(explicit string) []panelItem {
	root := strings.TrimSpace(o.workspaceRoot)
	if root == "" {
		return nil
	}
	var paths []string
	if strings.TrimSpace(explicit) != "" {
		for value := range strings.SplitSeq(explicit, ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			if !filepath.IsAbs(value) {
				value = filepath.Join(root, value)
			}
			if rel, err := filepath.Rel(root, value); err == nil && !strings.HasPrefix(rel, "..") {
				paths = append(paths, filepath.ToSlash(rel))
			}
		}
	} else {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || strings.HasPrefix(name, ".") && path != root {
					return filepath.SkipDir
				}
				return nil
			}
			if len(paths) >= 50 {
				return io.EOF
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".md") && d.Name() != "organize-summary.md" {
				if rel, err := filepath.Rel(root, path); err == nil {
					paths = append(paths, filepath.ToSlash(rel))
				}
			}
			return nil
		})
	}
	sort.Strings(paths)
	items := make([]panelItem, 0, len(paths))
	for _, rel := range paths {
		items = append(items, panelItem{
			ID: rel, Label: filepath.Base(rel), Detail: rel, Bucket: proposeBucket(rel),
		})
	}
	return items
}

func proposeBucket(rel string) string {
	lower := strings.ToLower(rel)
	switch {
	case strings.Contains(lower, "guide") || strings.Contains(lower, "intro") || strings.Contains(lower, "readme") || strings.HasPrefix(lower, "docs/"):
		return "guides"
	case strings.Contains(lower, "api") || strings.Contains(lower, "reference") || strings.Contains(lower, "spec"):
		return "reference"
	default:
		return "archive"
	}
}

func parseAssignments(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var rows []struct {
		ID     string `json:"id"`
		Bucket string `json:"bucket"`
	}
	if json.Unmarshal([]byte(raw), &rows) != nil || len(rows) == 0 {
		return nil
	}
	valid := map[string]bool{"guides": true, "reference": true, "archive": true}
	out := map[string]string{}
	for _, row := range rows {
		if strings.TrimSpace(row.ID) == "" {
			continue
		}
		bucket := strings.TrimSpace(row.Bucket)
		if !valid[bucket] {
			bucket = proposeBucket(row.ID)
		}
		out[row.ID] = bucket
	}
	return out
}

func (o *organizer) writeSummary(assignments map[string]string) (string, bool, error) {
	root := strings.TrimSpace(o.workspaceRoot)
	if root == "" {
		return "", false, fmt.Errorf("workspace root is unavailable")
	}
	path := filepath.Join(root, "organize-summary.md")
	labels := map[string]string{"guides": "Guides", "reference": "Reference", "archive": "Archive"}
	ids := make([]string, 0, len(assignments))
	for id := range assignments {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	b.WriteString("# Document organization summary\n\n")
	for _, bucket := range []string{"guides", "reference", "archive"} {
		b.WriteString("## " + labels[bucket] + "\n")
		for _, id := range ids {
			if assignments[id] == bucket {
				b.WriteString("- " + id + "\n")
			}
		}
		b.WriteString("\n")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return path, false, nil
		}
		return "", false, err
	}
	removePartial := func() {
		_ = f.Close()
		_ = os.Remove(path)
	}
	if _, err := f.WriteString(b.String()); err != nil {
		removePartial()
		return "", false, err
	}
	if err := f.Sync(); err != nil {
		removePartial()
		return "", false, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", false, err
	}
	return path, true, nil
}
