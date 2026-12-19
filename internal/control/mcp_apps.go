package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/mcpinteraction"
	"github.com/SivanCola/deepzora/internal/provider"
)

// MCPAppCallTool executes one App-initiated tools/call. Security model:
// plugin.AppInstanceTool enforces same-server, app visibility, and catalog
// generation; the controller then enforces the same narrowing layers as a
// model-selected call — instance tool admission (application ToolCeiling,
// session preset, module/plugin gates and server suspension), capability
// server admission, live server authorization and explicit permission deny
// rules — applies hooks around the dispatch, records nested
// ToolDispatch/ToolResult events under the instance's parent id, and stores a
// LocalOnly transcript message — visible in the UI, never added to model
// context.
func (c *Controller) MCPAppCallTool(instanceToken, toolName string, args json.RawMessage) (string, error) {
	if c == nil {
		return "", fmt.Errorf("no controller")
	}
	host := c.mcp.hostRef()
	if host == nil {
		return "", fmt.Errorf("no MCP runtime")
	}
	ref, ok := host.AppInstanceTool(instanceToken, toolName)
	if !ok {
		return "", fmt.Errorf("app tool call refused: unknown instance, cross-server target, non-app tool, or stale catalog")
	}
	inst, ok := host.LookupAppInstance(instanceToken)
	if !ok || inst == nil {
		return "", fmt.Errorf("app tool call refused: unknown instance")
	}
	callCtx, ok := host.AppInstanceContext(instanceToken)
	if !ok || callCtx.Err() != nil {
		return "", fmt.Errorf("app tool call refused: instance is closed")
	}
	target := ref.UITool()
	if target == nil {
		return "", fmt.Errorf("app tool call refused: unknown app tool")
	}

	argsJSON := args
	if len(argsJSON) == 0 {
		argsJSON = json.RawMessage(`{}`)
	}
	// Direct host entry points must never widen the model-call boundary: refuse
	// before emitting ToolDispatch or running hooks/writes when any layer narrowed
	// the tool, server, authorization or explicit deny rules out.
	admitted := c.shellAdmission == nil || c.shellAdmission(target.Name())
	if admitted {
		if reg := c.mcp.reg; reg != nil {
			admitted = reg.Admitted(target.Name())
		}
	}
	if !admitted {
		return "", fmt.Errorf("app tool call refused: tool %q is not admitted by this instance", target.Name())
	}
	if c.capabilityRuntime != nil {
		if !c.capabilityRuntime.AdmitsServer(inst.Server) {
			return "", fmt.Errorf("app tool call refused: MCP server %q is not admitted by this instance", inst.Server)
		}
		if !c.capabilityRuntime.ServerEnabled(inst.Server) {
			return "", fmt.Errorf("app tool call refused: MCP server %q is not enabled in this session", inst.Server)
		}
	}
	if !target.MCPServerAuthorized() {
		return "", fmt.Errorf("app tool call refused: MCP server %q is not authorized", inst.Server)
	}
	if c.policy.ExplicitlyDenies(target.Name(), argsJSON) {
		return "", fmt.Errorf("app tool call refused: tool %q is denied by permission policy", target.Name())
	}

	callID := fmt.Sprintf("mcp-app-%d", time.Now().UnixNano())
	parentID := inst.CallID
	toolEvent := event.Tool{
		ID: callID, ParentID: parentID,
		Name:     target.Name(),
		Args:     string(argsJSON),
		ReadOnly: target.ReadOnly(),
	}
	if err := event.EmitChecked(c.sink, event.Event{Kind: event.ToolDispatch, Tool: toolEvent}); err != nil {
		return "", fmt.Errorf("persist app dispatch: %w", err)
	}

	ctx := agent.WithToolCallContext(callCtx, callID, c.sink, c, false)
	ctx = mcpinteraction.WithBroker(ctx, c)

	if c.hooks != nil {
		c.hooks.PreToolUse(ctx, target.Name(), argsJSON)
	}
	rawResult, output, reportedError, err := target.ExecuteForApp(ctx, argsJSON)
	hookErr := err
	if hookErr == nil && reportedError {
		hookErr = errors.New("MCP tool returned isError")
	}
	if c.hooks != nil {
		if hookErr != nil {
			c.hooks.PostToolUseFailure(ctx, target.Name(), argsJSON, output, hookErr)
		} else {
			c.hooks.PostToolUse(ctx, target.Name(), argsJSON, output)
		}
	}

	toolEvent.Output = output
	if hookErr != nil {
		toolEvent.Err = hookErr.Error()
	}
	committedMessage := provider.Message{
		ID:   agent.NewMessageID(),
		Role: provider.RoleTool, LocalOnly: true,
		ToolCallID: callID, Name: target.Name(),
		Content: output,
	}
	if emitErr := event.EmitChecked(c.sink, event.Event{Kind: event.ToolResult, Tool: toolEvent, CommittedMessage: &committedMessage}); emitErr != nil {
		return string(rawResult), fmt.Errorf("persist app result: %w", emitErr)
	}
	if c.executor != nil && c.executor.Session() != nil {
		c.executor.Session().Add(committedMessage)
	}
	return string(rawResult), err
}
