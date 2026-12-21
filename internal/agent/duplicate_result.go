package agent

import (
	"context"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func (a *Agent) boundProviderVisibleResult(raw, toolName, callID string) (body, notice, original string) {
	return a.boundProviderVisibleResultWithMask(raw, toolName, callID, secrets.Masker())
}

func (a *Agent) boundProviderVisibleResultForContext(ctx context.Context, raw, toolName, callID string) (body, notice, original string) {
	return a.boundProviderVisibleResultWithMask(raw, toolName, callID, secrets.MaskerFor(secrets.PolicyFromContext(ctx)))
}

func (a *Agent) boundProviderVisibleResultWithMask(raw, toolName, callID string, mask *secrets.Mask) (body, notice, original string) {
	raw = mask.String(raw)
	summarized := summarizeCIOutput(raw)
	body, notice = truncateToolOutputFor(summarized, toolName, callID)
	if summarized != raw || notice != "" {
		original = raw
	}
	return body, notice, original
}
