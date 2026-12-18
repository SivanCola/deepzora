package plugincenter

import (
	"fmt"
	"strings"

	"aead.dev/minisign"
)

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

func splitPublicKeyBlocks(raw string) []string {
	var blocks []string
	var current []string
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, strings.Join(current, "\n"))
			current = nil
		}
	}
	for _, line := range strings.Split(raw, "\n") {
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
