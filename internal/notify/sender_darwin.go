//go:build darwin

package notify

import (
	"github.com/SivanCola/deepzora/internal/secrets"
	"os/exec"
	"strings"
)

// PlatformSender delivers notifications through the host OS.
type PlatformSender struct{ processEnv func() []string }

// NewPlatformSender returns the best-effort sender for the current platform.
func NewPlatformSender() PlatformSender { return PlatformSender{} }

// NewPlatformSenderWithEnv uses processEnv instead of the process-global
// secrets.ProcessEnv when non-nil.
func NewPlatformSenderWithEnv(processEnv func() []string) PlatformSender {
	return PlatformSender{processEnv: processEnv}
}

func (s PlatformSender) Send(m Message) error {
	script := `display notification "` + appleScriptString(m.Body) + `" with title "` + appleScriptString(m.Title) + `"`
	cmd := exec.Command("osascript", "-e", script)
	var env []string
	if s.processEnv != nil {
		env = s.processEnv()
	} else {
		env = secrets.ProcessEnv()
	}
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}
