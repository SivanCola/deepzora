// Command deepzora-migrate runs the staged, resumable legacy-data migration.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/SivanCola/deepzora/internal/migration"
)

func main() {
	var source, target, work, action, faultStep string
	flag.StringVar(&source, "source", "", "legacy Deepzora data root (read-only)")
	flag.StringVar(&target, "target", "", "new layout data root")
	flag.StringVar(&work, "work", "", "migration state/work directory (default sibling of target)")
	flag.StringVar(&action, "action", "plan", "plan|run|resume|rollback")
	flag.StringVar(&faultStep, "fault-step", "", "test-only: fail once at this migration step")
	flag.Parse()
	if source == "" || target == "" {
		fmt.Fprintln(os.Stderr, "usage: deepzora-migrate -source <legacy> -target <new> [-work <dir>] [-action plan|run|resume|rollback]")
		os.Exit(2)
	}
	faulted := false
	m, err := migration.New(migration.Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work,
		Fault: func(step string) error {
			if faultStep != "" && step == faultStep && !faulted {
				faulted = true
				return errors.New("injected fault at " + step)
			}
			return nil
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx := context.Background()
	var manifest *migration.Manifest
	switch action {
	case "plan":
		manifest, err = m.Plan()
	case "run":
		manifest, err = m.Run(ctx)
	case "resume":
		manifest, err = m.Resume(ctx)
	case "rollback":
		manifest, err = m.Rollback(ctx)
	default:
		fmt.Fprintf(os.Stderr, "unknown action %q\n", action)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(encoded))
}
