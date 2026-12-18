package service

import (
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/control"
)

// SetModeForTab returns the pending approval prompt ids the switch
// auto-allowed, so the frontend dismisses exactly those cards and keeps the
// ones the backend still holds (plan/memory/sandbox-escape never drain, and
// auto keeps approvals an allow policy would not cover — #6432).
func (a *App) SetModeForTab(tabID, mode string) []string {
	tab := a.tabByID(tabID)
	if tab == nil {
		return nil
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	normalized := normalizeTabMode(mode)
	a.mu.Lock()
	if a.tabs[tab.ID] != tab {
		a.mu.Unlock()
		return nil
	}
	tab.mode = normalized
	tab.toolApprovalMode = normalizeToolApprovalMode(tab.toolApprovalMode)

	ctrl := tab.Ctrl
	approvalMode := tab.toolApprovalMode
	tabIDForSave := tab.ID
	a.mu.Unlock()
	drained := applyTabModeToController(ctrl, normalized)
	drained = append(drained, applyTabToolApprovalModeToController(ctrl, approvalMode)...)
	a.mu.Lock()
	if a.tabs[tabIDForSave] == tab {
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	return drained
}

// modeApplier / toolApprovalApplier are the drained-id-reporting variants of
// SessionAPI's SetMode / SetToolApprovalMode. Asserted optionally so test
// fakes implementing the plain SessionAPI keep compiling (they report nil).

type toolApprovalApplier interface {
	ApplyToolApprovalMode(mode string) []string
}

func applyTabToolApprovalModeToController(ctrl control.SessionAPI, mode string) []string {
	if ctrl == nil {
		return nil
	}
	mode = normalizeToolApprovalMode(mode)
	if teamMode, err := teamPermissionForController(ctrl, mode); err != nil {
		mode = control.ToolApprovalReadOnly
	} else {
		mode = teamMode
	}
	if applier, ok := ctrl.(toolApprovalApplier); ok {
		return applier.ApplyToolApprovalMode(mode)
	}
	ctrl.SetToolApprovalMode(mode)
	return nil
}

func normalizeCollaborationMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "plan":
		return "plan"
	case "goal":
		return "goal"
	default:
		return "normal"
	}
}

// SetComposerProfileForTab applies the controller-facing profile axes under one
// turn gate. Frontends use this before submit and after controller rebuilds so a
// turn cannot observe collaboration, approval, and goal from different UI
// generations.
func (a *App) SetComposerProfileForTab(tabID, collaborationMode, toolApprovalMode, goal string) ([]string, error) {
	collaborationMode = normalizeCollaborationMode(collaborationMode)
	toolApprovalMode = normalizeToolApprovalMode(toolApprovalMode)
	goal = strings.TrimSpace(goal)

	tab := a.tabByID(tabID)
	if tab == nil {
		return []string{}, fmt.Errorf("tab is no longer available")
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()

	a.mu.Lock()
	if a.tabs[tab.ID] != tab {
		a.mu.Unlock()
		return []string{}, fmt.Errorf("tab is no longer available")
	}
	ctrl := tab.Ctrl
	tabIDForSave := tab.ID
	a.mu.Unlock()

	plan := collaborationMode == "plan" && goal == ""
	var drained []string
	if concrete, ok := ctrl.(*control.Controller); ok && concrete != nil {
		var err error
		drained, err = concrete.ApplyComposerProfileAt(plan, toolApprovalMode, goal, concrete.PermissionSnapshot().Revision)
		if err != nil {
			return []string{}, err
		}
	} else {
		if ctrl != nil {
			ctrl.SetPlanMode(plan)
		}
		drained = applyTabToolApprovalModeToController(ctrl, toolApprovalMode)
		if err := syncTabGoalToController(ctrl, goal); err != nil {
			return []string{}, err
		}
	}

	a.mu.Lock()
	if a.tabs[tabIDForSave] == tab {
		tab.toolApprovalMode = toolApprovalMode
		tab.goal = goal
		tab.mode = tabModeForPlan(plan)
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	if drained == nil {
		return []string{}, nil
	}
	return drained, nil
}

func (a *App) SetCollaborationModeForTab(tabID, mode string) error {
	tab := a.tabByID(tabID)
	if tab == nil {
		return a.workspaceNotReadyErr(nil)
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	mode = normalizeCollaborationMode(mode)
	a.mu.Lock()
	if a.tabs[tab.ID] != tab {
		a.mu.Unlock()
		return a.workspaceNotReadyErr(nil)
	}
	nextGoal := tab.goal
	nextMode := tabModeForPlan(false)
	if mode == "plan" {
		nextMode = tabModeForPlan(true)
		nextGoal = ""
	} else if mode != "goal" {
		nextGoal = ""
	}
	ctrl := tab.Ctrl
	plan := tabModeHasPlan(nextMode)
	tabIDForSave := tab.ID
	a.mu.Unlock()
	if ctrl != nil {
		if err := syncTabGoalToController(ctrl, nextGoal); err != nil {
			return err
		}
		ctrl.SetPlanMode(plan)
	}
	a.mu.Lock()
	if a.tabs[tabIDForSave] == tab {
		tab.mode = nextMode
		tab.goal = nextGoal
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	return nil
}

// SetToolApprovalModeForTab returns the pending approval prompt ids the
// switch auto-allowed (see SetModeForTab).
func (a *App) SetToolApprovalModeForTab(tabID, mode string) []string {
	tab := a.tabByID(tabID)
	if tab == nil {
		return nil
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	mode = normalizeToolApprovalMode(mode)
	plan := tabModeHasPlan(a.tabRuntimeSnapshot(tab).currentMode())
	a.mu.Lock()
	if a.tabs[tab.ID] != tab {
		a.mu.Unlock()
		return nil
	}
	tab.toolApprovalMode = mode
	tab.mode = tabModeForPlan(plan)
	ctrl := tab.Ctrl
	tabIDForSave := tab.ID
	a.mu.Unlock()
	drained := applyTabToolApprovalModeToController(ctrl, mode)
	a.mu.Lock()
	if a.tabs[tabIDForSave] == tab {
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	return drained
}

// PermissionSnapshotForTab returns the authoritative preset, capability and
// same-session grant state for one desktop session.
func (a *App) PermissionSnapshotForTab(tabID string) (control.PermissionSnapshot, error) {
	tab := a.tabByID(tabID)
	if tab == nil {
		return control.PermissionSnapshot{}, fmt.Errorf("tab not found")
	}
	ctrl, ok := a.controllerForTab(tab).(*control.Controller)
	if !ok || ctrl == nil {
		return control.PermissionSnapshot{}, fmt.Errorf("permission snapshot is unavailable")
	}
	return ctrl.PermissionSnapshot(), nil
}

// SetPermissionPresetForTab applies a permission update fenced by the session
// and revision of the snapshot the caller read. The revision alone is per
// controller, so a snapshot of another session can carry the same number.
func (a *App) SetPermissionPresetForTab(tabID, expectedSessionID, preset string, expectedRevision uint64) (control.PermissionSnapshot, error) {
	tab := a.tabByID(tabID)
	if tab == nil {
		return control.PermissionSnapshot{}, fmt.Errorf("tab not found")
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	ctrl, ok := a.controllerForTab(tab).(*control.Controller)
	if !ok || ctrl == nil {
		return control.PermissionSnapshot{}, fmt.Errorf("permission presets are unavailable")
	}
	// turnStartMu also serializes session navigation, so the session checked
	// here is the one the preset lands on.
	live := ctrl.PermissionSnapshot()
	if err := requirePermissionSession(live, expectedSessionID); err != nil {
		return live, err
	}
	if ctrl.BoundTeamSeat() != nil && preset != live.Preset {
		return live, fmt.Errorf("change persistent Team permissions in Team settings")
	}
	snapshot, _, err := ctrl.SetPermissionPreset(preset, expectedRevision)
	if err != nil {
		return snapshot, err
	}
	a.mu.Lock()
	chosenFor := ""
	if a.tabs[tab.ID] == tab {
		tab.toolApprovalMode = snapshot.Preset
		tab.mode = tabModeForPlan(tabModeHasPlan(tab.mode))
		if tab.SessionID == snapshot.SessionID {
			chosenFor = tab.SessionID
		}
		a.saveTabsLocked()
	}
	a.mu.Unlock()
	a.sessionPresets.record(chosenFor, snapshot.Preset)
	return snapshot, nil
}

// RevokePermissionGrantForTab removes one exact same-session authorization.
func (a *App) RevokePermissionGrantForTab(tabID, scope, target string, expectedRevision uint64) (control.PermissionSnapshot, error) {
	tab := a.tabByID(tabID)
	if tab == nil {
		return control.PermissionSnapshot{}, fmt.Errorf("tab not found")
	}
	tab.turnStartMu.Lock()
	defer tab.turnStartMu.Unlock()
	ctrl, ok := a.controllerForTab(tab).(*control.Controller)
	if !ok || ctrl == nil {
		return control.PermissionSnapshot{}, fmt.Errorf("permission grants are unavailable")
	}
	return ctrl.RevokeSessionGrant(scope, target, expectedRevision)
}
