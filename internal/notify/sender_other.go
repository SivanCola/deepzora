//go:build !darwin && !linux && !windows

package notify

// PlatformSender delivers notifications through the host OS.
type PlatformSender struct{}

// NewPlatformSender returns the best-effort sender for the current platform.
func NewPlatformSender() PlatformSender { return PlatformSender{} }

// NewPlatformSenderWithEnv returns the no-op sender for this platform.
func NewPlatformSenderWithEnv(func() []string) PlatformSender { return PlatformSender{} }

func (PlatformSender) Send(Message) error { return nil }
