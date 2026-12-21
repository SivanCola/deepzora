package plugincenter

import (
	"fmt"
	"os"
	"strings"

	"aead.dev/minisign"
)

// BuiltinPublicKey is the optional production signing key compiled into a
// release binary, for example:
//
//	-ldflags "-X github.com/SivanCola/deepzora/internal/plugincenter.BuiltinPublicKey=<minisign public key text or file>"
//
// Empty means no built-in key; DEEPZORA_PLUGIN_PUBLIC_KEYS and explicit flags
// still apply.
var BuiltinPublicKey string

// ParsePublicKeys parses one or more minisign public key texts. Each key may
// include its untrusted comment line or be a bare base64 key line.
func ParsePublicKeys(texts ...string) ([]minisign.PublicKey, error) {
	var keys []minisign.PublicKey
	for _, raw := range texts {
		raw = strings.ReplaceAll(raw, "\r\n", "\n")
		for _, block := range splitPublicKeyBlocks(raw) {
			var key minisign.PublicKey
			if err := key.UnmarshalText([]byte(block)); err != nil {
				return nil, fmt.Errorf("plugincenter: invalid public key: %w", err)
			}
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil, ErrUntrustedKey
	}
	return keys, nil
}

// TrustedPublicKeys merges the optional build-time BuiltinPublicKey, the
// DEEPZORA_PLUGIN_PUBLIC_KEYS environment value and explicit caller values.
// Each value may be inline minisign public key text or a regular file path.
func TrustedPublicKeys(values ...string) ([]minisign.PublicKey, error) {
	raw := make([]string, 0, len(values)+2)
	if builtin := strings.TrimSpace(BuiltinPublicKey); builtin != "" {
		raw = append(raw, builtin)
	}
	if env := strings.TrimSpace(os.Getenv("DEEPZORA_PLUGIN_PUBLIC_KEYS")); env != "" {
		raw = append(raw, env)
	}
	raw = append(raw, values...)
	texts := make([]string, 0, len(raw))
	for _, value := range raw {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if info, err := os.Stat(value); err == nil && !info.IsDir() {
			data, readErr := os.ReadFile(value)
			if readErr != nil {
				return nil, readErr
			}
			value = string(data)
		}
		texts = append(texts, value)
	}
	return ParsePublicKeys(texts...)
}

func splitPublicKeyBlocks(raw string) []string {
	var blocks []string
	var current []string
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
	}
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "untrusted comment:") && len(current) > 0 {
			flush()
		}
		current = append(current, line)
	}
	flush()
	return blocks
}
