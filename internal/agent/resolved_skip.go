package agent

import (
	"context"
	"encoding/json"

	"github.com/SivanCola/deepzora/internal/evidence"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/tool"
)

// resolvedSkipOutcome completes proxy actions that resolve locally, without a
// second concrete tool dispatch. Keeping this receipt path separate also keeps
// proxy policy resolution small enough to audit as one deterministic gate.
func (a *Agent) resolvedSkipOutcome(plan *toolCallPlan, resolved tool.ResolvedCall) toolOutcome {
	return a.resolvedSkipOutcomeWithMask(plan, resolved, secrets.Masker())
}

func (a *Agent) resolvedSkipOutcomeForContext(ctx context.Context, plan *toolCallPlan, resolved tool.ResolvedCall) toolOutcome {
	return a.resolvedSkipOutcomeWithMask(plan, resolved, secrets.MaskerFor(secrets.PolicyFromContext(ctx)))
}

func (a *Agent) resolvedSkipOutcomeWithMask(plan *toolCallPlan, resolved tool.ResolvedCall, mask *secrets.Mask) toolOutcome {
	call := plan.call
	// A connected mcp-server call completes during resolution by listing its
	// live tools, so account for that successful call here too.
	if resolved.ProxyAction == "call" && !resolved.Unavailable {
		a.noteCapabilityInvocation(call.Name, json.RawMessage(call.Arguments), nil)
	}
	result := resolved.Result
	if a.task.ledger != nil {
		// inspect/decline are not mutations; unavailable call targets are not success.
		receipt := evidence.ReceiptFromToolCall(
			call.Name,
			json.RawMessage(call.Arguments),
			!resolved.Unavailable,
			true,
		)
		a.task.ledger.Record(receipt)
	}
	if resolved.Unavailable {
		return toolOutcome{output: result, errMsg: firstLine(resolved.UnavailableReason)}
	}
	body, truncMsg, original := a.boundProviderVisibleResultWithMask(result, call.Name, call.ID, mask)
	out := toolOutcome{output: body, truncated: truncMsg != "" || original != "", truncMsg: truncMsg}
	if original != "" {
		out.rawOutput = original
	}
	return out
}
