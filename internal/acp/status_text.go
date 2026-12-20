package acp

import (
	"strings"
	"unicode/utf8"

	"github.com/SivanCola/deepzora/internal/i18n"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func clipStatusText(value string, limit int) string {
	return clipStatusTextWithPolicy(value, limit, nil)
}

func redactStatusPattern(value string, credentials bool) string {
	redact := secrets.Redact
	if credentials {
		redact = secrets.RedactCredentials
	}
	if !strings.Contains(value, "[secret:") {
		return redact(value)
	}
	var out strings.Builder
	for rest := value; ; {
		start := strings.Index(rest, "[secret:")
		if start < 0 {
			out.WriteString(redact(rest))
			return out.String()
		}
		out.WriteString(redact(rest[:start]))
		end := strings.IndexByte(rest[start:], ']')
		if end < 0 {
			out.WriteString(redact(rest[start:]))
			return out.String()
		}
		out.WriteString(rest[start : start+end+1])
		rest = rest[start+end+1:]
	}
}

func clipStatusTextWithPolicy(value string, limit int, policy *secrets.Policy) string {
	value = strings.TrimSpace(redactStatusPattern(value, false))
	if policy != nil {
		if mask := secrets.MaskerFor(policy); mask != nil {
			value = mask.String(value)
		}
	}
	return clipStatusValue(value, limit)
}

func clipStatusCredentialText(value string, limit int) string {
	return clipStatusCredentialTextWithPolicy(value, limit, nil)
}

func clipStatusCredentialTextWithPolicy(value string, limit int, policy *secrets.Policy) string {
	value = strings.TrimSpace(redactStatusPattern(value, true))
	if policy != nil {
		if mask := secrets.MaskerFor(policy); mask != nil {
			value = mask.String(value)
		}
	}
	return clipStatusValue(value, limit)
}

func clipStatusValue(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	value = strings.ToValidUTF8(value, "\uFFFD")
	if len(value) <= limit {
		return value
	}
	end := limit
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end]
}

func clipStatusError(err error, limit int) string {
	return clipStatusErrorWithPolicy(err, limit, nil)
}

func clipStatusErrorWithPolicy(err error, limit int, policy *secrets.Policy) string {
	if err == nil {
		return ""
	}
	if provider.IsOpaqueBadRequest(err) {
		return clipStatusCredentialTextWithPolicy(i18n.M.ProviderErrReasonMissing, limit, policy)
	}
	return clipStatusCredentialTextWithPolicy(err.Error(), limit, policy)
}
