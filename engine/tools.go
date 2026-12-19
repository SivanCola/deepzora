package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var extraToolNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// normalizeExtraTools validates and copies application-supplied local tool
// declarations before an Engine stores them.
func normalizeExtraTools(input []Tool) ([]Tool, error) {
	if len(input) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(input))
	out := make([]Tool, 0, len(input))
	for i, entry := range input {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			return nil, fmt.Errorf("engine: extraTools[%d].Name is required", i)
		}
		if strings.HasPrefix(name, "mcp__") || strings.Contains(name, ":") {
			return nil, fmt.Errorf("engine: extra tool %q must not use the MCP namespace or capability separators", name)
		}
		if !extraToolNamePattern.MatchString(name) {
			return nil, fmt.Errorf("engine: extra tool %q must start with a letter and contain only letters, digits, '_' or '-'", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("engine: duplicate extra tool %q", name)
		}
		if entry.Execute == nil {
			return nil, fmt.Errorf("engine: extra tool %q requires Execute", name)
		}
		schema := bytes.TrimSpace(entry.Schema)
		if len(schema) == 0 {
			schema = []byte(`{"type":"object"}`)
		} else if !json.Valid(schema) || schema[0] != '{' {
			return nil, fmt.Errorf("engine: extra tool %q Schema must be a JSON object", name)
		}
		entry.Name = name
		entry.Schema = append(json.RawMessage(nil), schema...)
		seen[name] = true
		out = append(out, entry)
	}
	return out, nil
}

// localToolAdapter bridges a public Tool to the internal tool contract.
type localToolAdapter struct {
	spec Tool
}

func (a localToolAdapter) Name() string        { return a.spec.Name }
func (a localToolAdapter) Description() string { return a.spec.Description }
func (a localToolAdapter) ReadOnly() bool      { return a.spec.ReadOnly }

func (a localToolAdapter) Schema() json.RawMessage {
	return append(json.RawMessage(nil), a.spec.Schema...)
}

func (a localToolAdapter) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return a.spec.Execute(ctx, args)
}
