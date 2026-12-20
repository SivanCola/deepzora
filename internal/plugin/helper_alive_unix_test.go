//go:build !windows

package plugin

import (
	"errors"
	"syscall"
)

// helperProcessAlive reports whether pid still exists. Zombies count as alive
// until the host reaps them.
func helperProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
