// Command deepzora-migrate runs the staged, resumable legacy-data migration.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/SivanCola/deepzora/internal/migration"
	"github.com/SivanCola/deepzora/internal/plugincenter"
)

// version is injected via -ldflags for release builds; host compatibility
// checks use it unless -official-engine-version overrides it.
var version = "dev"

func main() {
	var source, target, work, action, faultStep string
	var officialRepo, officialKeys, officialResult, officialEngineVersion string
	flag.StringVar(&source, "source", "", "legacy Deepzora data root (read-only)")
	flag.StringVar(&target, "target", "", "new layout data root")
	flag.StringVar(&work, "work", "", "migration state/work directory (default sibling of target)")
	flag.StringVar(&action, "action", "plan", "plan|run|resume|rollback")
	flag.StringVar(&faultStep, "fault-step", "", "test-only: fail once at this migration step")
	flag.StringVar(&officialRepo, "official-repo", "", "optional signed official module repository URL or directory installed after a completed migration")
	flag.StringVar(&officialKeys, "official-public-keys", "", "minisign public key text or file for -official-repo (defaults to DEEPZORA_PLUGIN_PUBLIC_KEYS)")
	flag.StringVar(&officialResult, "official-result", "", "optional file path to write installed official module lock entries JSON")
	flag.StringVar(&officialEngineVersion, "official-engine-version", "", "engine version for official module compatibility (defaults to binary version)")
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
	if officialRepo != "" && (action == "run" || action == "resume") && manifest.Stage == migration.StageCompleted {
		keyText := strings.TrimSpace(officialKeys)
		if keyText == "" {
			keyText = strings.TrimSpace(os.Getenv("DEEPZORA_PLUGIN_PUBLIC_KEYS"))
		}
		if keyText != "" {
			if info, statErr := os.Stat(keyText); statErr == nil && info.Mode().IsRegular() {
				if data, readErr := os.ReadFile(keyText); readErr == nil {
					keyText = string(data)
				}
			}
		}
		keys, keyErr := plugincenter.ParsePublicKeys(keyText)
		if keyErr != nil {
			fmt.Fprintln(os.Stderr, keyErr)
			os.Exit(1)
		}
		repo, repoErr := plugincenter.OpenRepository(officialRepo)
		if repoErr != nil {
			fmt.Fprintln(os.Stderr, repoErr)
			os.Exit(1)
		}
		engineVersion := strings.TrimPrefix(strings.TrimSpace(officialEngineVersion), "v")
		if engineVersion == "" {
			engineVersion = strings.TrimPrefix(strings.TrimSpace(version), "v")
		}
		entries, installErr := migration.InstallUsedOfficialModules(ctx, migration.OfficialModuleInstallOptions{
			Home:       target,
			Repository: repo,
			PublicKeys: keys,
			Host: plugincenter.HostEnvironment{
				Platform:      runtime.GOOS,
				Arch:          runtime.GOARCH,
				EngineVersion: engineVersion,
				HostProtocol:  plugincenter.DefaultHostProtocol,
			},
			Usage: manifest.Usage,
		})
		if installErr != nil {
			fmt.Fprintln(os.Stderr, installErr)
			os.Exit(1)
		}
		if strings.TrimSpace(officialResult) != "" {
			raw, marshalErr := json.MarshalIndent(entries, "", "  ")
			if marshalErr != nil {
				fmt.Fprintln(os.Stderr, marshalErr)
				os.Exit(1)
			}
			if writeErr := os.WriteFile(officialResult, append(raw, '\n'), 0o600); writeErr != nil {
				fmt.Fprintln(os.Stderr, writeErr)
				os.Exit(1)
			}
		}
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(encoded))
}
