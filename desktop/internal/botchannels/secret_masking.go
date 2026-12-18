package botchannels

import (
	"github.com/SivanCola/deepzora/internal/botcredentials"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func credentialValues(entries []Saved) []secrets.Labeled {
	values := make([]secrets.Labeled, 0, len(entries))
	for _, entry := range entries {
		values = append(values, secrets.Labeled{Label: "BOT_" + entry.ID, Value: entry.Secret})
	}
	return values
}

// InstallSecretValues shares the same source with CLI/ACP runtime startup.
// Desktop passes the Bot namespace through each engine's instance policy, so
// this watches credential values without mutating the process-wide registry.
func (s Store) InstallSecretValues() func() {
	return botcredentials.InstallWithPolicy(s.Dir, &secrets.Policy{})
}
