package engine

import (
	"fmt"
	"strings"
)

// normalizeMCPServers validates application-supplied MCP server declarations
// and fills the transport default (http when URL is set, otherwise stdio).
func normalizeMCPServers(input []MCPServer) ([]MCPServer, error) {
	if len(input) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(input))
	out := make([]MCPServer, 0, len(input))
	for i, server := range input {
		name := strings.TrimSpace(server.Name)
		if name == "" {
			return nil, fmt.Errorf("engine: mcpServers[%d].Name is required", i)
		}
		if seen[name] {
			return nil, fmt.Errorf("engine: duplicate MCP server %q", name)
		}
		seen[name] = true
		transport := strings.ToLower(strings.TrimSpace(server.Type))
		if transport == "" {
			if strings.TrimSpace(server.URL) != "" {
				transport = "http"
			} else {
				transport = "stdio"
			}
		}
		switch transport {
		case "stdio":
			if strings.TrimSpace(server.Command) == "" {
				return nil, fmt.Errorf("engine: MCP server %q requires Command for stdio transport", name)
			}
		case "http", "streamable-http", "sse":
			if strings.TrimSpace(server.URL) == "" {
				return nil, fmt.Errorf("engine: MCP server %q requires URL for %s transport", name, transport)
			}
		default:
			return nil, fmt.Errorf("engine: MCP server %q has unsupported Type %q", name, server.Type)
		}
		server.Name = name
		server.Type = transport
		server.URL = strings.TrimSpace(server.URL)
		server.Command = strings.TrimSpace(server.Command)
		server.Dir = strings.TrimSpace(server.Dir)
		server.Args = append([]string(nil), server.Args...)
		server.Env = cloneServerMap(server.Env)
		server.Headers = cloneServerMap(server.Headers)
		out = append(out, server)
	}
	return out, nil
}

func cloneServerMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}
	out := make(map[string]string, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}
