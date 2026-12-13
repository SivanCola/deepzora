package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type WorkspaceMeta struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Current bool   `json:"current"`
}

// PickWorkspace opens a folder chooser and, on a pick, opens a new project tab
// scoped to that folder. Returns the chosen path ("" if cancelled).
func (a *App) PickWorkspace() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	cur, _ := os.Getwd()
	a.mu.RLock()
	if tab := a.activeTabLocked(); tab != nil && tab.WorkspaceRoot != "" {
		cur = tab.WorkspaceRoot
	}
	a.mu.RUnlock()
	dir, err := a.nativeHost().OpenDirectoryDialog(a.ctx, nativeDialogOptions{
		Title:            "Choose working folder",
		DefaultDirectory: dialogDefaultDirectory(cur),
	})
	if err != nil || dir == "" {
		return "", err
	}
	return a.SwitchWorkspace(dir)
}

func dialogDefaultDirectory(preferred string) string {
	if dir := nearestExistingDirectory(preferred); dir != "" {
		return dir
	}
	if cwd, err := os.Getwd(); err == nil {
		if dir := nearestExistingDirectory(cwd); dir != "" {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if dir := nearestExistingDirectory(home); dir != "" {
			return dir
		}
	}
	return ""
}

func nearestExistingDirectory(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	for {
		info, err := os.Stat(path)
		if err == nil {
			if info.IsDir() {
				return path
			}
			path = filepath.Dir(path)
			continue
		}
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}
		path = parent
	}
}

func (a *App) ListWorkspaces() []WorkspaceMeta {
	activeRoot := ""
	cur, _ := os.Getwd()
	a.mu.RLock()
	if tab := a.activeTabLocked(); tab != nil && tab.WorkspaceRoot != "" {
		activeRoot = normalizeProjectRoot(tab.WorkspaceRoot)
	}
	a.mu.RUnlock()
	if activeRoot == "" {
		activeRoot = normalizeProjectRoot(cur)
	}
	projects := loadProjectsFile().Projects
	out := make([]WorkspaceMeta, 0, len(projects))
	for _, project := range projects {
		if teamManagedWorkspaceRoot(project.Root) {
			continue
		}
		out = append(out, WorkspaceMeta{
			Path:    project.Root,
			Name:    projectDisplayName(project),
			Current: activeRoot != "" && sameProjectRoot(project.Root, activeRoot),
		})
	}
	return out
}

func (a *App) RemoveWorkspace(dir string) error {
	if dir == "" {
		return fmt.Errorf("workspace path is required")
	}
	dir = normalizeProjectRoot(dir)
	a.singleSurfaceMu.Lock()
	defer a.singleSurfaceMu.Unlock()
	releaseRemoval, err := a.reserveWorkspaceRemoval(dir)
	if err != nil {
		return err
	}
	defer releaseRemoval()

	var fallback *WorkspaceTab
	// Hold sessionRemovalMu through snapshot, durable bookkeeping, unlink and
	// autosave shutdown. Other operations cannot see an unlinked writer. Build
	// the fallback controller and send notifications after releasing the lock.
	if err := func() error {
		defer a.lockRuntimeMutation("remove-workspace")()
		a.sessionRemovalMu.Lock()
		defer a.sessionRemovalMu.Unlock()

		candidates, err := a.snapshotWorkspaceTabsForRemoval(dir)
		if err != nil {
			return err
		}
		if err := a.hideWorkspaceForRemoval(dir); err != nil {
			return err
		}
		var closeTabs, closeDetached []*WorkspaceTab
		fallback, closeTabs, closeDetached = a.unlinkWorkspaceTabsForRemoval(dir, candidates)

		for _, tab := range closeTabs {
			a.closeTabRuntimeAdmissionHeld(tab)
		}
		for _, tab := range closeDetached {
			a.closeTabRuntimeAdmissionHeld(tab)
		}
		return nil
	}(); err != nil {
		return err
	}

	// The fallback tab is already linked into a.tabs; its controller build is
	// asynchronous and does not touch removed session files, so it does not
	// need the removal lock.
	if fallback != nil {
		a.startTabControllerBuild(fallback)
	}

	// If the removed workspace was the active one, clear the pointer
	// so we don't leave a stale reference to a deleted project.
	if loadWorkspace() == dir {
		if remaining := loadProjectsFile(); len(remaining.Projects) > 0 {
			// Fall back to the first remaining project
			saveWorkspace(remaining.Projects[0].Root)
		} else {
			// No projects left; clear the active pointer entirely
			clearWorkspace()
		}
	}
	a.emitProjectTreeMetadataChanged()
	return nil
}

func workspaceName(path string) string {
	name := filepath.Base(path)
	if name == "." || name == string(filepath.Separator) || name == "" {
		return path
	}
	return name
}

// tabWorkspaceNameForScope resolves the display name for a tab's workspace.
// Callers pass tab.Scope copied under a.mu instead of re-reading the tab.
func tabWorkspaceNameForScope(scope, cwd string) string {
	if scope == "global" {
		return globalProjectTitle()
	}
	return workspaceName(cwd)
}

func (a *App) SwitchWorkspace(dir string) (string, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = home
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	// Selecting a workspace is navigation, not a new-session command. Serialize
	// selection and initial-topic creation so duplicate/retried opens reuse it.
	navigation := a.desktopSessions.navigationSeq.Add(1)
	a.singleSurfaceMu.Lock()
	defer a.singleSurfaceMu.Unlock()
	if a.desktopSessions.navigationSeq.Load() != navigation {
		return "", errSessionNavigationSuperseded
	}
	releaseAdmission, err := a.beginProjectRuntimeAdmission("project", dir)
	if err != nil {
		return "", err
	}
	releaseAdmission()

	// EnsureWorkspaceResolved preserves hidden workspaces. Explicitly restore
	// visibility on re-add before opening the workspace.
	workspaceID, err := a.ensureDesktopWorkspace(a.bootContext(), "project", dir)
	if err != nil {
		return "", err
	}
	registry := a.workspaceRegistry()
	state, err := registry.Load(a.bootContext())
	if err != nil {
		return "", err
	}
	wasVisible := state.Workspaces[workspaceID].Visible
	if !wasVisible {
		if err := registry.SetWorkspaceVisible(a.bootContext(), workspaceID, true); err != nil {
			return "", err
		}
	}
	rollbackVisibility := func(cause error) error {
		if wasVisible {
			return cause
		}
		if restoreErr := registry.SetWorkspaceVisible(a.bootContext(), workspaceID, false); restoreErr != nil {
			return errors.Join(cause, fmt.Errorf("restore workspace visibility: %w", restoreErr))
		}
		return cause
	}

	// Ensure project metadata is present before querying its existing topics,
	// including placeholders left by an interrupted initial open.
	if err := addProject(dir, ""); err != nil {
		return "", rollbackVisibility(err)
	}
	topicID, sessionPath, err := a.workspaceEntryConversation(dir)
	if err != nil {
		return "", rollbackVisibility(err)
	}
	if topicID == "" && sessionPath == "" {
		topic, err := a.CreateTopic("project", dir, "")
		if err != nil {
			return "", rollbackVisibility(err)
		}
		topicID = topic.ID
	}
	meta, err := a.activateTopicLocked("project", dir, topicID, sessionPath, navigation)
	if err != nil {
		return "", rollbackVisibility(err)
	}
	if !wasVisible {
		// A restored workspace can reuse an existing topic, so no topic-created
		// event follows the visibility write. Publish the completed membership
		// change for already-mounted project trees as well as fresh readers.
		a.emitProjectTreeMetadataChanged()
	}
	return meta.WorkspaceRoot, nil
}
