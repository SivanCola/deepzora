package cli

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"syscall"

	service "github.com/SivanCola/deepzora/desktop"
	webassets "github.com/SivanCola/deepzora/desktop/frontend"
	"github.com/SivanCola/deepzora/internal/weboptions"
)

func webCommand(args []string, version string) int {
	// Parse here as well so --help works in a plain Go/source-only CLI build.
	options, err := weboptions.ParseOptions(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deepzora web:", err)
		return 2
	}
	if options.Help {
		fmt.Fprint(os.Stdout, weboptions.Usage)
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var assets fs.FS
	if options.UIDir != "" {
		assets = os.DirFS(options.UIDir)
	} else {
		var err error
		assets, err = webassets.Dist()
		if err != nil {
			fmt.Fprintln(os.Stderr, "deepzora web:", err)
			return 1
		}
	}
	service.ConfigureBuildIdentity(version, "stable", "false")
	err = service.RunWeb(ctx, options, assets)
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, "deepzora web:", err)
	return 1
}
