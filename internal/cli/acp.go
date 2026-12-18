package cli

import "github.com/SivanCola/deepzora/internal/acpcommand"

// acpCommand delegates to the shared ACP entry so the full CLI and the slim
// engine distribution execute the exact same protocol/factory code.
func acpCommand(args []string, version string) int {
	return acpcommand.Run(args, version)
}
