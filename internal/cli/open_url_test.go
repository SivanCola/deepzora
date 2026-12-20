package cli

import "testing"

func TestValidatedExternalHTTPURLAcceptsOnlyCredentialFreeHTTP(t *testing.T) {
	for _, raw := range []string{
		"https://auth.example.test/authorize",
		"http://127.0.0.1:8787/callback?state=x",
	} {
		if _, err := validatedExternalHTTPURL(raw, "test URL"); err != nil {
			t.Errorf("valid URL %q rejected: %v", raw, err)
		}
	}
	for _, raw := range []string{
		"",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"https://user:pass@example.test/authorize",
		"http:///missing-host",
	} {
		if _, err := validatedExternalHTTPURL(raw, "test URL"); err == nil {
			t.Errorf("unsafe URL %q accepted", raw)
		}
	}
}
