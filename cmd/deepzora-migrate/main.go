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

	"aead.dev/minisign"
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
	flag.StringVar(&action, "action", "plan", "plan|run|resume|upgrade|rollback")
	flag.StringVar(&faultStep, "fault-step", "", "test-only: fail once at this migration step")
	flag.StringVar(&officialRepo, "official-repo", "", "optional signed official module repository URL or directory installed after a completed migration")
	flag.StringVar(&officialKeys, "official-public-keys", "", "minisign public key text or file for -official-repo (defaults to DEEPZORA_PLUGIN_PUBLIC_KEYS)")
	flag.StringVar(&officialResult, "official-result", "", "optional file path to write installed official module lock entries JSON")
	flag.StringVar(&officialEngineVersion, "official-engine-version", "", "engine version for official module compatibility (defaults to binary version)")
	flag.Parse()
	if source == "" || target == "" {
		fmt.Fprintln(os.Stderr, "usage: deepzora-migrate -source <legacy> -target <new> [-work <dir>] [-action plan|run|resume|upgrade|rollback]")
		os.Exit(2)
	}
	faulted := false
	fault := func(step string) error {
		if faultStep != "" && step == faultStep && !faulted {
			faulted = true
			return errors.New("injected fault at " + step)
		}
		return nil
	}
	ctx := context.Background()
	if action == "upgrade" {
		repo, keys, host, officialErr := resolveOfficialCLI(officialRepo, officialKeys, officialEngineVersion)
		if officialErr != nil {
			fmt.Fprintln(os.Stderr, officialErr)
			os.Exit(1)
		}
		result, upgradeErr := migration.Upgrade(ctx, migration.UpgradeOptions{
			SourceRoot: source, TargetRoot: target, WorkDir: work,
			Repository: repo, PublicKeys: keys, Host: host, Fault: fault,
		})
		if upgradeErr != nil {
			fmt.Fprintln(os.Stderr, upgradeErr)
			os.Exit(1)
		}
		if err := writeOfficialResult(officialResult, result.Modules); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		encoded, marshalErr := json.MarshalIndent(result, "", "  ")
		if marshalErr != nil {
			fmt.Fprintln(os.Stderr, marshalErr)
			os.Exit(1)
		}
		fmt.Println(string(encoded))
		return
	}
	m, err := migration.New(migration.Options{
		SourceRoot: source, TargetRoot: target, WorkDir: work, Fault: fault,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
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
		repo, keys, host, officialErr := resolveOfficialCLI(officialRepo, officialKeys, officialEngineVersion)
		if officialErr != nil {
			fmt.Fprintln(os.Stderr, officialErr)
			os.Exit(1)
		}
		entries, installErr := migration.InstallUsedOfficialModules(ctx, migration.OfficialModuleInstallOptions{
			Home: target, Repository: repo, PublicKeys: keys, Host: host, Usage: manifest.Usage,
		})
		if installErr != nil {
			fmt.Fprintln(os.Stderr, installErr)
			os.Exit(1)
		}
		if err := writeOfficialResult(officialResult, entries); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(encoded))
}

func resolveOfficialCLI(repoSource, keysFlag, engineFlag string) (plugincenter.Repository, []minisign.PublicKey, plugincenter.HostEnvironment, error) {
	if strings.TrimSpace(repoSource) == "" {
		return nil, nil, plugincenter.HostEnvironment{}, nil
	}
	keys, err := plugincenter.TrustedPublicKeys(keysFlag)
	if err != nil {
		return nil, nil, plugincenter.HostEnvironment{}, err
	}
	repo, err := plugincenter.OpenRepository(repoSource)
	if err != nil {
		return nil, nil, plugincenter.HostEnvironment{}, err
	}
	engineVersion := strings.TrimPrefix(strings.TrimSpace(engineFlag), "v")
	if engineVersion == "" {
		engineVersion = strings.TrimPrefix(strings.TrimSpace(version), "v")
	}
	return repo, keys, plugincenter.HostEnvironment{
		Platform: runtime.GOOS, Arch: runtime.GOARCH,
		EngineVersion: engineVersion, HostProtocol: plugincenter.DefaultHostProtocol,
	}, nil
}

func writeOfficialResult(path string, entries []plugincenter.LockEntry) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}
