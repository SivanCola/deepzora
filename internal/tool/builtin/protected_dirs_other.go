//go:build !darwin

package builtin

import "github.com/SivanCola/deepzora/internal/secrets"

func isProtectedDirFor(string, *secrets.Policy) bool { return false }
