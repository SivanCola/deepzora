package plugincenter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/internal/fileutil"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

var errSimulatedCrash = errors.New("plugincenter: simulated crash")

// InstallResult is returned by Apply after the transaction commits.
type InstallResult struct {
	PlanID    string       `json:"planId"`
	Actions   []PlanAction `json:"actions"`
	Installed []LockEntry  `json:"installed"`
}

// UninstallRequest asks to remove one installed artifact, optionally cascading
// to installed dependents.
type UninstallRequest struct {
	ID      string `json:"id"`
	Cascade bool   `json:"cascade,omitempty"`
}

// UninstallPlan reports the affected artifacts before removal. ConfigPreserved
// documents that plugin center never deletes user configuration or data.
type UninstallPlan struct {
	ID              string   `json:"id"`
	Targets         []string `json:"targets"`
	Dependents      []string `json:"dependents,omitempty"`
	Files           []string `json:"files,omitempty"`
	ConfigPreserved bool     `json:"configPreserved"`
}

// UninstallResult reports what was removed.
type UninstallResult struct {
	Removed         []string `json:"removed"`
	Dependents      []string `json:"dependents,omitempty"`
	ConfigPreserved bool     `json:"configPreserved"`
}

type centerOp struct {
	Name        string `json:"name"`
	HadPrevious bool   `json:"hadPrevious"`
}

type centerJournal struct {
	PreviousPluginState pluginpkg.State `json:"previousPluginState"`
	PreviousCenterState CenterState     `json:"previousCenterState"`
	Ops                 []centerOp      `json:"ops,omitempty"`
}

func transactionDir(home string) string {
	return filepath.Join(pluginpkg.PluginsDir(home), ".center-transaction")
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func writeJournal(home string, j centerJournal) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return fileutil.AtomicWriteFile(filepath.Join(transactionDir(home), "journal.json"), b, 0o600)
}

func rollbackCenter(home string) error {
	return recoverCenter(home)
}

// recoverCenter reconciles an interrupted center transaction back to its
// previous consistent state. It is idempotent and safe to run repeatedly.
func recoverCenter(home string) error {
	d := transactionDir(home)
	if !pathExists(d) {
		return nil
	}
	journalPath := filepath.Join(d, "journal.json")
	b, err := os.ReadFile(journalPath)
	if errors.Is(err, os.ErrNotExist) {
		return os.RemoveAll(d)
	}
	if err != nil {
		return err
	}
	var j centerJournal
	if err := json.Unmarshal(b, &j); err != nil {
		return fmt.Errorf("plugincenter: invalid recovery journal: %w", err)
	}
	for _, op := range j.Ops {
		if !pluginpkg.IsValidName(op.Name) {
			return errors.New("plugincenter: invalid recovery journal plugin name")
		}
		target := pluginpkg.InstallRoot(home, op.Name)
		backup := filepath.Join(d, "backup", op.Name)
		if pathExists(backup) {
			if pathExists(target) {
				if err := os.RemoveAll(target); err != nil {
					return err
				}
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Rename(backup, target); err != nil {
				return err
			}
		} else if !op.HadPrevious {
			if pathExists(target) {
				if err := os.RemoveAll(target); err != nil {
					return err
				}
			}
		}
	}
	if err := saveCenterState(home, j.PreviousCenterState); err != nil {
		return err
	}
	if err := pluginpkg.SaveState(home, j.PreviousPluginState); err != nil {
		return err
	}
	return os.RemoveAll(d)
}

// Recover reconciles an interrupted transaction for this center's home.
func (c *Center) Recover(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := acquireCenterLock(ctx, c.home)
	if err != nil {
		return err
	}
	defer unlock()
	return recoverCenter(c.home)
}

// RecoverAt reconciles an interrupted transaction for an explicit home.
func RecoverAt(ctx context.Context, home string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := acquireCenterLock(ctx, home)
	if err != nil {
		return err
	}
	defer unlock()
	return recoverCenter(home)
}

func (c *Center) simulateCrash(step string) bool {
	return c.crashAt != nil && c.crashAt(step)
}

// Installed returns the current version-locked artifacts.
func (c *Center) Installed() ([]LockEntry, error) {
	st, err := loadCenterState(c.home)
	if err != nil {
		return nil, err
	}
	return st.Entries, nil
}

func pluginStateForPlan(prev pluginpkg.State, plan Plan, home string) pluginpkg.State {
	st := prev
	for _, action := range plan.Actions {
		authorizedTier := ""
		if pkg, _, err := pluginpkg.ParseDir(pluginpkg.InstallRoot(home, action.Name)); err == nil {
			authorizedTier = pkg.PermissionTier().String()
		}
		entry := pluginpkg.InstalledPlugin{
			Name:           action.Name,
			Source:         officialSource(action.ID),
			Root:           pluginpkg.RelativeRoot(home, pluginpkg.InstallRoot(home, action.Name)),
			Version:        action.Version,
			Description:    action.Descriptor.Description,
			ManifestKind:   action.ManifestKind,
			Enabled:        action.Enabled,
			AuthorizedTier: authorizedTier,
			Channel:        "official",
		}
		replaced := false
		for i := range st.Plugins {
			if st.Plugins[i].Name == action.Name {
				// Preserve the official identity fields but never carry over a
				// foreign source's authorization.
				if st.Plugins[i].Source != officialSource(action.ID) {
					continue
				}
				st.Plugins[i] = entry
				replaced = true
				break
			}
		}
		if !replaced {
			st.Plugins = append(st.Plugins, entry)
		}
	}
	return st
}

// Apply re-verifies the requested plan and atomically stages, validates,
// installs/updates all resolved artifacts, and commits both lock and plugin state.
func (c *Center) Apply(ctx context.Context, repo Repository, req InstallRequest) (InstallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := normalizeInstallRequest(req)
	if err != nil {
		return InstallResult{}, err
	}
	unlock, err := acquireCenterLock(ctx, c.home)
	if err != nil {
		return InstallResult{}, err
	}
	defer unlock()
	if err := recoverCenter(c.home); err != nil {
		return InstallResult{}, err
	}
	if req.PlanID == "" {
		return InstallResult{}, ErrPlanMismatch
	}
	built, err := c.buildPlan(ctx, repo, req, true)
	if err != nil {
		return InstallResult{}, err
	}
	if built.plan.PlanID != req.PlanID {
		return InstallResult{}, ErrPlanMismatch
	}
	plan := built.plan
	prevCenter, err := loadCenterState(c.home)
	if err != nil {
		return InstallResult{}, err
	}
	prevPlugin, err := pluginpkg.LoadState(c.home)
	if err != nil {
		return InstallResult{}, err
	}
	d := transactionDir(c.home)
	if pathExists(d) {
		return InstallResult{}, ErrTransactionPending
	}
	if err := os.MkdirAll(pluginpkg.PluginsDir(c.home), 0o700); err != nil {
		return InstallResult{}, err
	}
	if err := os.Mkdir(d, 0o700); err != nil {
		return InstallResult{}, ErrTransactionPending
	}
	var ops []centerOp
	for _, action := range plan.Actions {
		if action.Operation == "keep" {
			continue
		}
		target := pluginpkg.InstallRoot(c.home, action.Name)
		ops = append(ops, centerOp{Name: action.Name, HadPrevious: pathExists(target)})
	}
	journal := centerJournal{PreviousPluginState: prevPlugin, PreviousCenterState: prevCenter, Ops: ops}
	if err := writeJournal(c.home, journal); err != nil {
		_ = os.RemoveAll(d)
		return InstallResult{}, err
	}
	fail := func(cause error) (InstallResult, error) {
		if errors.Is(cause, errSimulatedCrash) {
			return InstallResult{}, cause
		}
		return InstallResult{}, errors.Join(cause, rollbackCenter(c.home))
	}
	// Stage every replacement tree under the journal before touching live dirs.
	for _, action := range plan.Actions {
		if action.Operation == "keep" {
			continue
		}
		bundle, ok := built.bundles[action.ID]
		if !ok {
			return fail(fmt.Errorf("plugincenter: missing verified bundle for %s", action.ID))
		}
		stage := filepath.Join(d, "staged", action.Name)
		if _, _, err := extractAndValidate(bundle, action.Descriptor, stage); err != nil {
			return fail(err)
		}
		if c.simulateCrash("staged:" + action.ID) {
			return fail(errSimulatedCrash)
		}
	}
	// Move old trees to backup, then staged trees into place.
	for _, op := range ops {
		target := pluginpkg.InstallRoot(c.home, op.Name)
		if op.HadPrevious {
			backup := filepath.Join(d, "backup", op.Name)
			if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
				return fail(err)
			}
			if err := os.Rename(target, backup); err != nil {
				return fail(err)
			}
		}
		stage := filepath.Join(d, "staged", op.Name)
		if err := os.Rename(stage, target); err != nil {
			return fail(err)
		}
		if c.simulateCrash("moved:" + op.Name) {
			return fail(errSimulatedCrash)
		}
	}
	nextCenter := prevCenter
	for _, lock := range plan.Locks {
		nextCenter.upsert(lock)
	}
	nextPlugin := pluginStateForPlan(prevPlugin, plan, c.home)
	if err := saveCenterState(c.home, nextCenter); err != nil {
		return fail(err)
	}
	if err := pluginpkg.SaveState(c.home, nextPlugin); err != nil {
		return fail(err)
	}
	if c.simulateCrash("committed") {
		return fail(errSimulatedCrash)
	}
	if err := os.RemoveAll(d); err != nil {
		return InstallResult{}, err
	}
	return InstallResult{PlanID: plan.PlanID, Actions: plan.Actions, Installed: plan.Locks}, nil
}

// SetEnabled atomically toggles one installed official artifact. Enabling
// re-verifies the locked signature and installed manifest before flipping state.
func (c *Center) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	id = strings.TrimSpace(id)
	unlock, err := acquireCenterLock(ctx, c.home)
	if err != nil {
		return err
	}
	defer unlock()
	if err := recoverCenter(c.home); err != nil {
		return err
	}
	st, err := loadCenterState(c.home)
	if err != nil {
		return err
	}
	idx, entry := st.entryByID(id)
	if entry == nil {
		return fmt.Errorf("%w: %s", ErrNotInstalled, id)
	}
	prevPlugin, err := pluginpkg.LoadState(c.home)
	if err != nil {
		return err
	}
	if enabled {
		if err := VerifyDescriptor(entry.Descriptor, c.keys); err != nil {
			return fmt.Errorf("plugincenter: enable %s: %w", id, err)
		}
		target := pluginpkg.InstallRoot(c.home, entry.Descriptor.Name)
		pkg, ok := dirManifestValid(target, entry.Descriptor)
		if !ok {
			return fmt.Errorf("plugincenter: installed files for %s no longer match the locked descriptor", id)
		}
		for i := range prevPlugin.Plugins {
			record := prevPlugin.Plugins[i]
			if record.Name != entry.Descriptor.Name || record.Source != officialSource(id) {
				continue
			}
			if authorized := record.AuthorizedPermissionTier(); authorized != "" && !record.AuthorizationCovers(pkg.PermissionTier()) {
				return fmt.Errorf("plugincenter: enable %s: installed authorization %q does not cover permission tier %q; reinstall to approve", id, authorized, pkg.PermissionTier())
			}
			break
		}
	}
	prevCenter := st
	d := transactionDir(c.home)
	if pathExists(d) {
		return ErrTransactionPending
	}
	if err := os.MkdirAll(pluginpkg.PluginsDir(c.home), 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(d, 0o700); err != nil {
		return ErrTransactionPending
	}
	if err := writeJournal(c.home, centerJournal{PreviousPluginState: prevPlugin, PreviousCenterState: prevCenter}); err != nil {
		_ = os.RemoveAll(d)
		return err
	}
	fail := func(cause error) error {
		if errors.Is(cause, errSimulatedCrash) {
			return cause
		}
		return errors.Join(cause, rollbackCenter(c.home))
	}
	st.Entries[idx].Enabled = enabled
	nextPlugin := prevPlugin
	found := false
	for i := range nextPlugin.Plugins {
		if nextPlugin.Plugins[i].Name == entry.Descriptor.Name && nextPlugin.Plugins[i].Source == officialSource(id) {
			nextPlugin.Plugins[i].Enabled = enabled
			found = true
			break
		}
	}
	if !found {
		return fail(fmt.Errorf("%w: plugin state record for %s is missing", ErrNotInstalled, id))
	}
	if err := saveCenterState(c.home, st); err != nil {
		return fail(err)
	}
	if err := pluginpkg.SaveState(c.home, nextPlugin); err != nil {
		return fail(err)
	}
	if c.simulateCrash("enabled") {
		return fail(errSimulatedCrash)
	}
	return os.RemoveAll(d)
}

// PlanUninstall reports dependency impact and affected paths without writing.
func (c *Center) PlanUninstall(ctx context.Context, req UninstallRequest) (UninstallPlan, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req.ID = strings.TrimSpace(req.ID)
	st, err := loadCenterState(c.home)
	if err != nil {
		return UninstallPlan{}, err
	}
	_, entry := st.entryByID(req.ID)
	if entry == nil {
		return UninstallPlan{}, fmt.Errorf("%w: %s", ErrNotInstalled, req.ID)
	}
	direct := dependentsOf(st, req.ID)
	targets := []string{req.ID}
	if req.Cascade {
		seen := map[string]bool{req.ID: true}
		queue := append([]string(nil), direct...)
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			if seen[id] {
				continue
			}
			seen[id] = true
			targets = append(targets, id)
			queue = append(queue, dependentsOf(st, id)...)
		}
	}
	sort.Strings(targets)
	var files []string
	for _, id := range targets {
		_, e := st.entryByID(id)
		if e != nil {
			files = append(files, targetInstalledDir(c.home, e.Descriptor.Name))
		}
	}
	return UninstallPlan{ID: req.ID, Targets: targets, Dependents: direct, Files: files, ConfigPreserved: true}, nil
}

func dependentsOf(st CenterState, id string) []string {
	var out []string
	for _, entry := range st.Entries {
		if entry.Descriptor.ID == id {
			continue
		}
		for _, dep := range entry.Descriptor.Dependencies {
			if dep.ID == id {
				out = append(out, entry.Descriptor.ID)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// Uninstall removes the artifact (or all dependents with Cascade) atomically.
// User configuration and data outside the package trees are preserved.
func (c *Center) Uninstall(ctx context.Context, req UninstallRequest) (UninstallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := acquireCenterLock(ctx, c.home)
	if err != nil {
		return UninstallResult{}, err
	}
	defer unlock()
	if err := recoverCenter(c.home); err != nil {
		return UninstallResult{}, err
	}
	plan, err := c.PlanUninstall(ctx, req)
	if err != nil {
		return UninstallResult{}, err
	}
	if len(plan.Dependents) > 0 && !req.Cascade {
		return UninstallResult{}, fmt.Errorf("%w: %s", ErrDependents, strings.Join(plan.Dependents, ", "))
	}
	st, err := loadCenterState(c.home)
	if err != nil {
		return UninstallResult{}, err
	}
	prevPlugin, err := pluginpkg.LoadState(c.home)
	if err != nil {
		return UninstallResult{}, err
	}
	d := transactionDir(c.home)
	if pathExists(d) {
		return UninstallResult{}, ErrTransactionPending
	}
	if err := os.MkdirAll(pluginpkg.PluginsDir(c.home), 0o700); err != nil {
		return UninstallResult{}, err
	}
	if err := os.Mkdir(d, 0o700); err != nil {
		return UninstallResult{}, ErrTransactionPending
	}
	var ops []centerOp
	var names []string
	for _, id := range plan.Targets {
		_, entry := st.entryByID(id)
		if entry == nil {
			continue
		}
		name := entry.Descriptor.Name
		names = append(names, name)
		ops = append(ops, centerOp{Name: name, HadPrevious: pathExists(pluginpkg.InstallRoot(c.home, name))})
	}
	if err := writeJournal(c.home, centerJournal{PreviousPluginState: prevPlugin, PreviousCenterState: st, Ops: ops}); err != nil {
		_ = os.RemoveAll(d)
		return UninstallResult{}, err
	}
	fail := func(cause error) (UninstallResult, error) {
		if errors.Is(cause, errSimulatedCrash) {
			return UninstallResult{}, cause
		}
		return UninstallResult{}, errors.Join(cause, rollbackCenter(c.home))
	}
	for _, op := range ops {
		if !op.HadPrevious {
			continue
		}
		target := pluginpkg.InstallRoot(c.home, op.Name)
		backup := filepath.Join(d, "backup", op.Name)
		if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
			return fail(err)
		}
		if err := os.Rename(target, backup); err != nil {
			return fail(err)
		}
		if c.simulateCrash("uninstalled:" + op.Name) {
			return fail(errSimulatedCrash)
		}
	}
	for _, id := range plan.Targets {
		st.removeID(id)
		st.markRemoved(id)
	}
	nextPlugin := prevPlugin
	removedNames := map[string]bool{}
	for _, name := range names {
		removedNames[name] = true
	}
	filtered := nextPlugin.Plugins[:0]
	for _, p := range nextPlugin.Plugins {
		if removedNames[p.Name] {
			continue
		}
		filtered = append(filtered, p)
	}
	nextPlugin.Plugins = filtered
	if err := saveCenterState(c.home, st); err != nil {
		return fail(err)
	}
	if err := pluginpkg.SaveState(c.home, nextPlugin); err != nil {
		return fail(err)
	}
	if c.simulateCrash("uninstalled-state") {
		return fail(errSimulatedCrash)
	}
	if err := os.RemoveAll(d); err != nil {
		return UninstallResult{}, err
	}
	return UninstallResult{Removed: plan.Targets, Dependents: plan.Dependents, ConfigPreserved: true}, nil
}
