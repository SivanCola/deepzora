// Command deepzora-engine is the slim ACP engine distribution. It shares the
// exact ACP execution entry with the full CLI and intentionally does not embed
// the Web workspace assets or the desktop host.
package main

import (
	"os"

	"github.com/SivanCola/deepzora/internal/acpcommand"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/plugincatalog"
	"github.com/SivanCola/deepzora/internal/skill/skillwatch"

	// Blank imports wire compile-time built-ins into their registries.
	_ "github.com/SivanCola/deepzora/internal/tool/builtin"
)

var version = "dev"

func main() {
	plugincatalog.HostVersion = version
	if skillwatch.MaybeRunHelper() {
		return
	}
	plugin.SetMCPClientVersion(version)
	os.Exit(acpcommand.Run(os.Args[1:], version))
}
