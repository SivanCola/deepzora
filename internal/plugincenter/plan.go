package plugincenter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

// HostEnvironment is the runtime contract an artifact must satisfy.
type HostEnvironment struct {
	Platform      string `json:"platform"`
	Arch          string `json:"arch"`
	EngineVersion string `json:"engineVersion,omitempty"`
	HostProtocol  string `json:"hostProtocol"`
}

func DefaultHostEnvironment() HostEnvironment {
	return HostEnvironment{Platform: runtime.GOOS, Arch: runtime.GOARCH, HostProtocol: DefaultHostProtocol}
}

func normalizeHost(h HostEnvironment) HostEnvironment {
	if strings.TrimSpace(h.Platform) == "" {
		h.Platform = runtime.GOOS
	}
	if strings.TrimSpace(h.Arch) == "" {
		h.Arch = runtime.GOARCH
	}
	if strings.TrimSpace(h.HostProtocol) == "" {
		h.HostProtocol = DefaultHostProtocol
	}
	h.Platform = strings.ToLower(strings.TrimSpace(h.Platform))
	h.Arch = strings.ToLower(strings.TrimSpace(h.Arch))
	h.EngineVersion = strings.TrimPrefix(strings.TrimSpace(h.EngineVersion), "v")
	h.HostProtocol = strings.TrimSpace(h.HostProtocol)
	return h
}

// Options configures one plugin center for an isolated Deepzora home.
type Options struct {
	Home       string
	Keys       []minisign.PublicKey
	Host       HostEnvironment
	HTTPClient *http.Client
}

// Center is the official artifact installation/ownership authority for a home.
type Center struct {
	home   string
	keys   []minisign.PublicKey
	host   HostEnvironment
	client *http.Client

	// crashAt is a test-only fault injection hook. Returning true simulates a
	// process interruption at the named step without rolling back; Recover
	// must then reconcile the pending journal.
	crashAt func(step string) bool
}

func New(opts Options) (*Center, error) {
	home := strings.TrimSpace(opts.Home)
	if home == "" {
		return nil, errors.New("plugincenter: Home is required")
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	return &Center{
		home:   abs,
		keys:   append([]minisign.PublicKey(nil), opts.Keys...),
		host:   normalizeHost(opts.Host),
		client: opts.HTTPClient,
	}, nil
}

// InstallRequest asks for one root artifact and its dependency closure.
type InstallRequest struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	PlanID  string `json:"planId,omitempty"`
	Replace bool   `json:"replace,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

func normalizeInstallRequest(req InstallRequest) (InstallRequest, error) {
	req.ID = strings.TrimSpace(req.ID)
	req.Version = strings.TrimSpace(req.Version)
	req.PlanID = strings.TrimSpace(req.PlanID)
	if !descriptorIDPattern.MatchString(req.ID) {
		return req, fmt.Errorf("%w: invalid artifact id %q", ErrInvalidDescriptor, req.ID)
	}
	if req.Version != "" {
		if _, err := parseConstraint(req.Version); err != nil {
			return req, fmt.Errorf("%w: version constraint: %v", ErrInvalidDescriptor, err)
		}
	}
	return req, nil
}

// PlanAction describes one resolved artifact operation in the install plan.
type PlanAction struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Version        string     `json:"version"`
	Operation      string     `json:"operation"` // install | update | reinstall | repair | keep
	Enabled        bool       `json:"enabled"`
	ManifestKind   string     `json:"manifestKind,omitempty"`
	PermissionTier string     `json:"permissionTier,omitempty"`
	Execution      []string   `json:"execution,omitempty"`
	Descriptor     Descriptor `json:"descriptor"`
}

// Plan is the preview returned before any write. PlanID binds the request,
// host contract, exact locked descriptors, digests, signatures, and enabled state.
type Plan struct {
	PlanID   string       `json:"planId"`
	RootID   string       `json:"rootId"`
	Actions  []PlanAction `json:"actions"`
	Locks    []LockEntry  `json:"locks"`
	Warnings []string     `json:"warnings,omitempty"`
}

type availableCache map[string][]Descriptor

func (c *Center) repoVersions(ctx context.Context, repo Repository, cache availableCache, id string) ([]Descriptor, error) {
	if list, ok := cache[id]; ok {
		return list, nil
	}
	raw, err := repo.Versions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]Descriptor, 0, len(raw))
	for _, d := range raw {
		if err := normalizeDescriptor(&d); err != nil {
			return nil, fmt.Errorf("plugincenter: %s: %w", id, err)
		}
		if d.ID != id {
			continue
		}
		out = append(out, cloneDescriptor(d))
	}
	out = sortedDescriptors(out)
	cache[id] = out
	return out, nil
}

func satisfiesAll(version string, ranges []string) bool {
	for _, rangeExpr := range ranges {
		if strings.TrimSpace(rangeExpr) == "" {
			continue
		}
		constraint, err := parseConstraint(rangeExpr)
		if err != nil || !constraint.matches(version) {
			return false
		}
	}
	return true
}

func descriptorCompatible(d Descriptor, host HostEnvironment) error {
	if d.Platform != "any" && d.Platform != host.Platform {
		return fmt.Errorf("%w: %s@%s requires platform %s, host is %s", ErrIncompatible, d.ID, d.Version, d.Platform, host.Platform)
	}
	if d.Arch != "any" && d.Arch != host.Arch {
		return fmt.Errorf("%w: %s@%s requires arch %s, host is %s", ErrIncompatible, d.ID, d.Version, d.Arch, host.Arch)
	}
	if d.HostProtocol != host.HostProtocol {
		return fmt.Errorf("%w: %s@%s requires host protocol %s, host has %s", ErrIncompatible, d.ID, d.Version, d.HostProtocol, host.HostProtocol)
	}
	if d.EngineVersion != "" {
		if strings.TrimSpace(host.EngineVersion) == "" {
			return fmt.Errorf("%w: %s@%s requires engine %s, host engine version is unknown", ErrIncompatible, d.ID, d.Version, d.EngineVersion)
		}
		constraint, err := parseConstraint(d.EngineVersion)
		if err != nil || !constraint.matches(host.EngineVersion) {
			return fmt.Errorf("%w: %s@%s requires engine %s, host has %s", ErrIncompatible, d.ID, d.Version, d.EngineVersion, host.EngineVersion)
		}
	}
	return nil
}

func (c *Center) candidates(ctx context.Context, repo Repository, cache availableCache, id string, ranges []string, installed map[string]LockEntry, rootID string) ([]Descriptor, error) {
	repoList, err := c.repoVersions(ctx, repo, cache, id)
	if err != nil {
		return nil, err
	}
	all := append([]Descriptor(nil), repoList...)
	if entry, ok := installed[id]; ok && id != rootID {
		// Version lock: prefer the exact installed descriptor when it satisfies
		// the dependency constraints and host contract.
		found := false
		for _, d := range all {
			if d.Version == entry.Descriptor.Version && d.Digest == entry.Descriptor.Digest {
				found = true
				break
			}
		}
		if !found {
			all = append(all, cloneDescriptor(entry.Descriptor))
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrMissingDependency, id)
	}
	var installedMatch *Descriptor
	var compatibleCount int
	var out []Descriptor
	for _, d := range all {
		if !satisfiesAll(d.Version, ranges) {
			continue
		}
		if err := descriptorCompatible(d, c.host); err != nil {
			continue
		}
		compatibleCount++
		if id != rootID {
			if entry, ok := installed[id]; ok && entry.Descriptor.Version == d.Version && entry.Descriptor.Digest == d.Digest && installedMatch == nil {
				cp := cloneDescriptor(d)
				installedMatch = &cp
				continue
			}
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool {
		cmp := compareVersions(out[i].Version, out[j].Version)
		if cmp != 0 {
			return cmp > 0
		}
		return out[i].Digest < out[j].Digest
	})
	if installedMatch != nil {
		out = append([]Descriptor{*installedMatch}, out...)
	}
	if len(out) == 0 {
		// Distinguish "all versions incompatible" from "no version satisfies".
		anyCompatibleRange := false
		for _, d := range all {
			if satisfiesAll(d.Version, ranges) {
				anyCompatibleRange = true
				break
			}
		}
		if !anyCompatibleRange {
			return nil, fmt.Errorf("%w: %s has no version satisfying %s", ErrVersionConflict, id, strings.Join(ranges, " & "))
		}
		return nil, fmt.Errorf("%w: %s has no compatible version for %s/%s", ErrIncompatible, id, c.host.Platform, c.host.Arch)
	}
	_ = compatibleCount
	return out, nil
}

func cloneSelection(in map[string]Descriptor) map[string]Descriptor {
	out := make(map[string]Descriptor, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneConstraints(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func (c *Center) resolve(ctx context.Context, repo Repository, req InstallRequest, installed map[string]LockEntry) (map[string]Descriptor, []string, error) {
	rootRange := req.Version
	if rootRange == "" {
		rootRange = "*"
	}
	if _, err := parseConstraint(rootRange); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrInvalidDescriptor, err)
	}
	initialConstraints := map[string][]string{req.ID: {rootRange}}
	cache := availableCache{}
	var solve func(selected map[string]Descriptor, constraints map[string][]string) (map[string]Descriptor, error)
	solve = func(selected map[string]Descriptor, constraints map[string][]string) (map[string]Descriptor, error) {
		ids := make([]string, 0, len(constraints))
		for id := range constraints {
			if _, done := selected[id]; !done {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return selected, nil
		}
		sort.Strings(ids)
		nextID := ids[0]
		cands, err := c.candidates(ctx, repo, cache, nextID, constraints[nextID], installed, req.ID)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, cand := range cands {
			nextSelected := cloneSelection(selected)
			nextSelected[nextID] = cand
			nextConstraints := cloneConstraints(constraints)
			conflict := false
			for _, dep := range cand.Dependencies {
				rng := dep.Version
				if strings.TrimSpace(rng) == "" {
					rng = "*"
				}
				nextConstraints[dep.ID] = append(nextConstraints[dep.ID], rng)
				if existing, ok := nextSelected[dep.ID]; ok && !satisfiesAll(existing.Version, nextConstraints[dep.ID]) {
					lastErr = fmt.Errorf("%w: %s@%s requires %s %s but %s is locked", ErrVersionConflict, nextID, cand.Version, dep.ID, rng, existing.Version)
					conflict = true
					break
				}
			}
			if conflict {
				continue
			}
			result, err := solve(nextSelected, nextConstraints)
			if err == nil {
				return result, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("%w: no combination satisfies %s", ErrVersionConflict, nextID)
		}
		return nil, lastErr
	}
	selected, err := solve(map[string]Descriptor{}, initialConstraints)
	if err != nil {
		return nil, nil, err
	}
	order, err := topoOrder(req.ID, selected)
	if err != nil {
		return nil, nil, err
	}
	return selected, order, nil
}

func topoOrder(rootID string, selected map[string]Descriptor) ([]string, error) {
	// Verify all dependency constraints and detect cycles before ordering.
	for id, d := range selected {
		for _, dep := range d.Dependencies {
			target, ok := selected[dep.ID]
			if !ok {
				return nil, fmt.Errorf("%w: %s depends on %s", ErrMissingDependency, id, dep.ID)
			}
			rng := dep.Version
			if strings.TrimSpace(rng) == "" {
				rng = "*"
			}
			if !satisfiesAll(target.Version, []string{rng}) {
				return nil, fmt.Errorf("%w: %s@%s requires %s %s, got %s", ErrVersionConflict, id, d.Version, dep.ID, rng, target.Version)
			}
		}
	}
	color := map[string]int{}
	var order []string
	var visit func(id string, stack []string) error
	visit = func(id string, stack []string) error {
		switch color[id] {
		case 1:
			cycle := append(append([]string{}, stack...), id)
			return fmt.Errorf("%w: %s", ErrDependencyCycle, strings.Join(cycle, " -> "))
		case 2:
			return nil
		}
		d, ok := selected[id]
		if !ok {
			return nil
		}
		color[id] = 1
		deps := make([]string, 0, len(d.Dependencies))
		for _, dep := range d.Dependencies {
			deps = append(deps, dep.ID)
		}
		sort.Strings(deps)
		for _, dep := range deps {
			if err := visit(dep, append(stack, id)); err != nil {
				return err
			}
		}
		color[id] = 2
		order = append(order, id)
		return nil
	}
	if err := visit(rootID, nil); err != nil {
		return nil, err
	}
	var rest []string
	for id := range selected {
		if color[id] == 0 {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	for _, id := range rest {
		if err := visit(id, nil); err != nil {
			return nil, err
		}
	}
	return order, nil
}

func officialSource(id string) string { return "plugincenter:" + id }

func targetInstalledDir(home, name string) string {
	return pluginpkg.InstallRoot(home, name)
}

func dirManifestValid(dir string, desc Descriptor) (pluginpkg.Package, bool) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return pluginpkg.Package{}, false
	}
	pkg, _, err := pluginpkg.ParseDir(dir)
	if err != nil || pkg.ManifestKind != "deepzora" || pkg.Manifest.APIVersion != pluginpkg.ManifestAPIVersionV2 {
		return pluginpkg.Package{}, false
	}
	if pkg.Manifest.Name != desc.Name || pkg.Manifest.Version != desc.Version {
		return pluginpkg.Package{}, false
	}
	return pkg, true
}

type planBuild struct {
	plan    Plan
	bundles map[string][]byte // by action ID for actions needing staging
}

func (c *Center) buildPlan(ctx context.Context, repo Repository, req InstallRequest, fetchBundles bool) (planBuild, error) {
	req, err := normalizeInstallRequest(req)
	if err != nil {
		return planBuild{}, err
	}
	centerState, err := loadCenterState(c.home)
	if err != nil {
		return planBuild{}, err
	}
	pkgState, err := pluginpkg.LoadState(c.home)
	if err != nil {
		return planBuild{}, err
	}
	installed := map[string]LockEntry{}
	for _, entry := range centerState.Entries {
		installed[entry.Descriptor.ID] = entry
	}
	selected, order, err := c.resolve(ctx, repo, req, installed)
	if err != nil {
		return planBuild{}, err
	}
	// Name collision and replacement authorization checks.
	pkgByName := map[string]pluginpkg.InstalledPlugin{}
	for _, p := range pkgState.Plugins {
		pkgByName[p.Name] = p
	}
	for _, id := range order {
		desc := selected[id]
		if idx, byName := centerState.entryByName(desc.Name); byName != nil && centerState.Entries[idx].Descriptor.ID != desc.ID {
			return planBuild{}, fmt.Errorf("%w: name %q is already installed by %s", ErrNameConflict, desc.Name, centerState.Entries[idx].Descriptor.ID)
		}
		if idx, byID := centerState.entryByID(desc.ID); byID != nil && centerState.Entries[idx].Descriptor.Name != desc.Name {
			return planBuild{}, fmt.Errorf("%w: artifact %s is installed under name %q", ErrNameConflict, desc.ID, centerState.Entries[idx].Descriptor.Name)
		}
		if existing, ok := pkgByName[desc.Name]; ok {
			if existing.Source != officialSource(desc.ID) {
				return planBuild{}, fmt.Errorf("%w: plugin name %q belongs to installed source %q", ErrNameConflict, desc.Name, existing.Source)
			}
		}
	}
	actions := make([]PlanAction, 0, len(order))
	locks := make([]LockEntry, 0, len(order))
	bundles := map[string][]byte{}
	seenWarnings := map[string]bool{}
	var warnings []string
	for _, id := range order {
		desc := selected[id]
		if err := VerifyDescriptor(desc, c.keys); err != nil {
			return planBuild{}, fmt.Errorf("plugincenter: %s@%s: %w", desc.ID, desc.Version, err)
		}
		if err := descriptorCompatible(desc, c.host); err != nil {
			return planBuild{}, err
		}
		existing, hasExisting := installed[id]
		target := targetInstalledDir(c.home, desc.Name)
		operation := "install"
		var installedPkg pluginpkg.Package
		dirValid := false
		if hasExisting {
			installedPkg, dirValid = dirManifestValid(target, existing.Descriptor)
			sameRelease := existing.Descriptor.Version == desc.Version && existing.Descriptor.Digest == desc.Digest
			switch {
			case id == req.ID:
				if !req.Replace {
					return planBuild{}, fmt.Errorf("%w: %s@%s; preview with Replace to update", ErrAlreadyInstalled, desc.ID, existing.Descriptor.Version)
				}
				if sameRelease {
					operation = "reinstall"
				} else {
					operation = "update"
				}
			case sameRelease && dirValid:
				operation = "keep"
			case sameRelease:
				operation = "repair"
			default:
				operation = "update"
			}
		}
		enabled := true
		if req.Enabled != nil && id == req.ID {
			enabled = *req.Enabled
		} else if hasExisting {
			enabled = existing.Enabled
		}
		var pkg pluginpkg.Package
		if operation == "keep" {
			pkg = installedPkg
		} else {
			bundle, err := repo.Fetch(ctx, desc)
			if err != nil {
				return planBuild{}, err
			}
			if err := verifyBundleDigest(desc, bundle); err != nil {
				return planBuild{}, fmt.Errorf("plugincenter: %s@%s: %w", desc.ID, desc.Version, err)
			}
			tmp, err := os.MkdirTemp("", "deepzora-plugincenter-preview-")
			if err != nil {
				return planBuild{}, err
			}
			previewPkg, w, err := extractAndValidate(bundle, desc, tmp)
			_ = os.RemoveAll(tmp)
			if err != nil {
				return planBuild{}, err
			}
			pkg = previewPkg
			for _, warning := range w {
				line := desc.ID + ": " + warning
				if !seenWarnings[line] {
					seenWarnings[line] = true
					warnings = append(warnings, line)
				}
			}
			if fetchBundles {
				bundles[id] = append([]byte(nil), bundle...)
			}
		}
		if pkg.Manifest.Name == "" {
			// keep path already validated dirManifestValid
			return planBuild{}, fmt.Errorf("%w: %s has no valid manifest", ErrInvalidDescriptor, desc.ID)
		}
		if previous, ok := pkgByName[desc.Name]; ok {
			if authorized := previous.AuthorizedPermissionTier(); authorized != "" && !previous.AuthorizationCovers(pkg.PermissionTier()) {
				line := fmt.Sprintf("%s: installed authorization %q does not cover permission tier %q; approving this plan re-authorizes the plugin", desc.ID, authorized, pkg.PermissionTier())
				if !seenWarnings[line] {
					seenWarnings[line] = true
					warnings = append(warnings, line)
				}
			}
		}
		action := PlanAction{
			ID: desc.ID, Name: desc.Name, Version: desc.Version, Operation: operation,
			Enabled: enabled, ManifestKind: pkg.ManifestKind, PermissionTier: pkg.PermissionTier().String(),
			Execution: executionSummary(pkg), Descriptor: desc,
		}
		actions = append(actions, action)
		locks = append(locks, LockEntry{Descriptor: desc, Enabled: enabled})
	}
	plan := Plan{RootID: req.ID, Actions: actions, Locks: locks, Warnings: warnings}
	plan.PlanID = computePlanID(req, c.host, plan)
	return planBuild{plan: plan, bundles: bundles}, nil
}

func computePlanID(req InstallRequest, host HostEnvironment, plan Plan) string {
	type idAction struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Version   string `json:"version"`
		Operation string `json:"operation"`
		Enabled   bool   `json:"enabled"`
		Digest    string `json:"digest"`
		Signature string `json:"signature"`
	}
	type identity struct {
		ID      string          `json:"id"`
		Version string          `json:"version"`
		Replace bool            `json:"replace"`
		Enabled *bool           `json:"enabled,omitempty"`
		Host    HostEnvironment `json:"host"`
		Actions []idAction      `json:"actions"`
	}
	ident := identity{ID: req.ID, Version: req.Version, Replace: req.Replace, Enabled: req.Enabled, Host: host}
	for _, a := range plan.Actions {
		ident.Actions = append(ident.Actions, idAction{
			ID: a.ID, Name: a.Name, Version: a.Version, Operation: a.Operation,
			Enabled: a.Enabled, Digest: a.Descriptor.Digest, Signature: a.Descriptor.Signature,
		})
	}
	b, _ := json.Marshal(ident)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Plan computes a preview and plan ID without writing to the home directory.
func (c *Center) Plan(ctx context.Context, repo Repository, req InstallRequest) (Plan, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	built, err := c.buildPlan(ctx, repo, req, false)
	if err != nil {
		return Plan{}, err
	}
	return built.plan, nil
}
