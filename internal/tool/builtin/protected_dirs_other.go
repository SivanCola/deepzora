//go:build !darwin

package builtin

import "github.com/SivanCola/deepzora/internal/secrets"

func isProtectedDir(string) bool { return false }

func isProtectedDirFor(string, *secrets.Policy) bool { return false }
