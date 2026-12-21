package service

import (
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/taskcatalog"
	"github.com/SivanCola/deepzora/internal/taskmonitor"
)

// taskStore is the Store backing the task monitor panel.
func (a *App) taskStore() taskmonitor.WriteStore {
	return taskcatalog.ObservedStore()
}

// taskControl returns the process-wide ControlService backing the task
// monitor panel. A single instance keeps control operations serialized within
// this process (across processes the FileStore's per-task lock still
// arbitrates), and avoids re-creating the service on every host call.
func (a *App) taskControl() *taskmonitor.ControlService {
	a.taskCtrlOnce.Do(func() {
		a.taskCtrl = taskmonitor.NewControlService(a.taskStore())
	})
	return a.taskCtrl
}

func (a *App) projectDir() string {
	return a.activeWorkspaceRoot()
}

type taskMonitorTabTarget struct {
	workspaceID string
	projectDir  string
	sessionDir  string
	sessionPath string
	sessionID   string
}

// taskMonitorTargetForTab snapshots the workspace and session identity owned by
// tabID. The host dispatches bound calls concurrently, so resolving the active tab
// inside a task operation would allow a later tab switch to retarget it.
func (a *App) taskMonitorTargetForTab(tabID string) (taskMonitorTabTarget, error) {
	tabID = strings.TrimSpace(tabID)
	if tabID == "" {
		return taskMonitorTabTarget{}, fmt.Errorf("task monitor tab id is required")
	}

	a.mu.RLock()
	tab := a.tabByIDLocked(tabID)
	if tab == nil {
		a.mu.RUnlock()
		return taskMonitorTabTarget{}, fmt.Errorf("task monitor tab %q is unavailable", tabID)
	}
	workspaceRoot := strings.TrimSpace(tab.WorkspaceRoot)
	workspaceID := tab.SessionWorkspace.ID
	sessionID := strings.TrimSpace(tab.SessionID)
	ctrl := tab.Ctrl
	a.mu.RUnlock()
	projectDir := workspaceRoot
	if projectDir == "" {
		projectDir = "."
	}
	sessionDir := desktopSessionDir(workspaceRoot)
	if ctrl != nil {
		if dir := strings.TrimSpace(ctrl.SessionDir()); dir != "" {
			sessionDir = dir
		}
		if id := controllerTaskSessionID(ctrl); id != "" {
			sessionID = id
		}
	}
	target := taskMonitorTabTarget{workspaceID: workspaceID, projectDir: projectDir, sessionDir: sessionDir, sessionID: sessionID}
	if sessionID != "" {
		target.sessionPath = sessionRoute(sessionID)
	}
	return target, nil
}

func (a *App) OpenTaskSessionForTab(tabID, taskID string) (taskmonitor.ControlResult, error) {
	target, err := a.taskMonitorTargetForTab(tabID)
	if err != nil {
		return taskmonitor.ControlResult{}, err
	}
	ctx := a.bootContext()
	result, err := a.taskControl().OpenTaskSession(ctx, target.projectDir, taskID)
	if err != nil || result.Error != nil || !result.Accepted {
		return result, err
	}
	if err := a.checkTaskSession(ctx, target, result.SessionID); err != nil {
		return taskmonitor.ControlResult{}, err
	}
	if current, err := a.taskMonitorTargetForTab(tabID); err != nil || current != target {
		return taskmonitor.ControlResult{}, errSessionWorkspaceConflict
	}
	return result, nil
}

type desktopTaskJobKiller struct {
	app        *App
	projectDir string
}

func (k desktopTaskJobKiller) Kill(sessionID, taskID string) bool {
	return k.kill(sessionID, taskID, "", false)
}

func (k desktopTaskJobKiller) KillOwned(sessionID, taskID, ownerID string) bool {
	if ownerID == "" {
		return false
	}
	return k.kill(sessionID, taskID, ownerID, true)
}

func (k desktopTaskJobKiller) kill(sessionID, taskID, ownerID string, requireOwner bool) bool {
	// Legacy task records without a session ID cannot be routed safely because
	// jobs.Manager IDs restart at task-1 for each controller.
	if k.app == nil || sessionID == "" || strings.TrimSpace(k.projectDir) == "" {
		return false
	}
	unlockRuntime := k.app.lockRuntimeMutation("stop task")
	defer unlockRuntime()

	k.app.mu.RLock()
	tabs := k.app.runtimeTabsLocked()
	controllers := make([]control.SessionAPI, 0, len(tabs))
	for _, tab := range tabs {
		if tab != nil && tab.Ctrl != nil && sameProjectRoot(tab.WorkspaceRoot, k.projectDir) {
			controllers = append(controllers, tab.Ctrl)
		}
	}
	k.app.mu.RUnlock()

	for _, ctrl := range controllers {
		if controllerTaskSessionID(ctrl) != sessionID {
			continue
		}
		if requireOwner {
			owner, ok := ctrl.(interface{ TaskRuntimeOwnerID() string })
			if !ok || owner.TaskRuntimeOwnerID() != ownerID {
				continue
			}
		}
		if killer, ok := ctrl.(interface{ CancelJob(string) bool }); ok && killer.CancelJob(taskID) {
			return true
		}
	}
	return false
}
