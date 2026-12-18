// Package botcredentials protects the shared local Bot credential namespace
// for every runtime, without depending on Desktop's channel implementation.
package botcredentials

import "github.com/SivanCola/deepzora/internal/secrets"

// Install protects the entire namespace, including migration
// backups and partially written temporary files. Read committed snapshots on
// every masking boundary so another app process's edits are observed too.
func Install(dir string) func() {
	return secrets.InstallBotChannelCredentials(dir, nil)
}

// InstallWithPolicy attaches the credential namespace to an instance secrets
// policy instead of mutating the process-wide host secret path registry.
// A nil policy keeps the legacy global registration.
func InstallWithPolicy(dir string, policy *secrets.Policy) func() {
	return secrets.InstallBotChannelCredentials(dir, policy)
}
