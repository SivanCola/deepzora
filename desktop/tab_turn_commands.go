package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/control"
)

// bound command surface (frontend → controller)
// Each method guards on a nil controller so a pre-startup or failed-build call is
// a no-op, never a panic.

var errEmptyTurnInput = errors.New("message cannot be empty")

func validateTurnInput(input string) error {
	if strings.TrimSpace(input) == "" {
		return errEmptyTurnInput
	}
	return nil
}

// submitToTab is the shared submit body.
func (a *App) submitToTab(tabID, input string, submissionID ...string) error {
	_, err := a.submitToTabResult(tabID, input, false, submissionID...)
	return err
}

func (a *App) submitUserTurnToTab(tabID, input string) bool {
	admission, ctrl, err := a.beginTabTurn(tabID, true)
	if err != nil {
		return false
	}
	defer admission.abort()
	tab := admission.tab
	if err := a.ensureTabTopicIndexedForUserTurn(tab); err != nil {
		return false
	}
	ctrl.SubmitUserTurn(input, input)
	return admission.finish(ctrl)
}

func (a *App) RunShellForTab(tabID, command string) error {
	admission, ctrl, err := a.beginTabTurn(tabID, true)
	if err != nil {
		return err
	}
	defer admission.abort()
	tab := admission.tab
	if err := a.ensureTabTopicIndexedForUserTurn(tab); err != nil {
		return err
	}
	ctrl.RunShell(command)
	admission.finish(ctrl)
	return nil
}

// InvocationRequest is the frontend-bound form of a composer invocation entity.
type InvocationRequest struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Offset int    `json:"offset"`
}

func controlInvocationRequests(invocations []InvocationRequest) []control.InvocationRequest {
	out := make([]control.InvocationRequest, 0, len(invocations))
	for _, invocation := range invocations {
		out = append(out, control.InvocationRequest{
			Name: invocation.Name, Kind: invocation.Kind, Offset: invocation.Offset,
		})
	}
	return out
}

func validateInvocationTurnInput(input string, invocations []InvocationRequest) error {
	// A skill-only turn legitimately has no explicit task: the resolved
	// invocation content becomes the provider input. Without an invocation,
	// keep the same empty-input protection as every other submit path.
	if len(invocations) > 0 {
		return nil
	}
	return validateTurnInput(input)
}

func (a *App) submitInitialGoalToLocalTab(
	tabID, toolApprovalMode, goal, display, input string,
	invocations []InvocationRequest,
	submissionID ...string,
) ([]string, error) {
	req := control.SubmissionRequest{ID: firstSubmissionID(submissionID), Input: input, Display: display,
		Goal: strings.TrimSpace(goal), ToolApprovalMode: normalizeToolApprovalMode(toolApprovalMode), Invocations: controlInvocationRequests(invocations)}
	if found, err := a.knownSubmission(tabID, req); found || err != nil {
		return []string{}, err
	}
	admission, ctrl, err := a.beginTabTurn(tabID, true, submissionID...)
	if err != nil {
		return []string{}, a.submissionAdmissionError(tabID, req, err)
	}
	defer admission.abort()

	tab := admission.tab
	toolApprovalMode = normalizeToolApprovalMode(toolApprovalMode)
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return []string{}, fmt.Errorf("goal is required")
	}
	var drained []string
	setup := func() error {
		if err := syncTabGoalToController(ctrl, goal); err != nil {
			return fmt.Errorf("activate goal: %w", err)
		}
		a.mu.Lock()
		if a.tabs[tab.ID] != tab {
			a.mu.Unlock()
			return a.workspaceNotReadyErr(nil)
		}
		tab.toolApprovalMode = toolApprovalMode
		tab.goal = goal
		tab.mode = tabModeForPlan(false)
		a.saveTabsLocked()
		a.mu.Unlock()

		ctrl.SetPlanMode(false)
		drained = applyTabToolApprovalModeToController(ctrl, toolApprovalMode)
		return a.ensureTabTopicIndexedForUserTurn(tab)
	}
	if err := submitIdentifiedWithSetup(ctrl, req, setup, func() {
		if len(invocations) > 0 {
			ctrl.SubmitInvocationDisplay(display, input, controlInvocationRequests(invocations))
		} else {
			ctrl.SubmitDisplay(display, input)
		}
	}); err != nil {
		return []string{}, err
	}
	admission.finish(ctrl)
	return drained, nil
}

// Cancel aborts the in-flight turn.
func (a *App) Cancel() {
	a.CancelTab("")
}

func (a *App) CancelTab(tabID string) {
	if ctrl := a.ctrlByTabID(tabID); ctrl != nil {
		ctrl.Cancel()
	}
}

// Steer sends mid-turn guidance to the agent without interrupting the in-flight request.
func (a *App) Steer(text string) error {
	return a.SteerForTab("", text)
}

// SteerForTab sends mid-turn guidance to a specific tab's active agent turn.
// A rejected steer is returned to the frontend so its guidance shelf retains
// the text and submits it as a regular follow-up after the turn completes.
func (a *App) SteerForTab(tabID, text string) error {
	tab, ctrl := a.tabAndCtrlByID(tabID)
	if a.tabIsReadOnly(tab) {
		return readOnlyChannelErr()
	}
	if ctrl == nil {
		return a.workspaceNotReadyErr(tab)
	}
	if err := a.validateTabControllerWorkspace(tab); err != nil {
		return err
	}
	ctrl = a.controllerForTab(tab)
	if ctrl == nil {
		return a.workspaceNotReadyErr(tab)
	}
	steerer, ok := ctrl.(interface{ TrySteer(string) bool })
	if !ok {
		return fmt.Errorf("this runtime cannot accept mid-turn guidance")
	}
	if !steerer.TrySteer(text) {
		return fmt.Errorf("the turn ended before guidance could be applied; it will remain queued for the next turn")
	}
	return nil
}

// ReplayPendingPromptsForTab re-emits only the prompt owned by tabID. Tab
// switches use this scoped form so a background session's ask/approval cannot
// depend on whichever tab happens to be backend-active when the replay RPC
// arrives.
func (a *App) ReplayPendingPromptsForTab(tabID string) {
	ctrl := a.ctrlByTabID(tabID)
	if ctrl != nil {
		ctrl.ReplayPendingPrompts()
	}
}

// QuestionAnswer is the frontend's reply to one question in an ask_request.
type QuestionAnswer struct {
	QuestionID string   `json:"questionId"`
	Selected   []string `json:"selected"`
}

// CompactForTab compacts the requested tab without depending on which tab is
// focused when the asynchronous frontend call reaches the backend.
func (a *App) CompactForTab(tabID string) error {
	tab, ctrl := a.tabAndCtrlByID(tabID)
	if a.tabIsReadOnly(tab) {
		return readOnlyChannelErr()
	}
	if ctrl == nil {
		return nil
	}
	if err := a.validateTabControllerWorkspace(tab); err != nil {
		return err
	}
	ctrl = a.controllerForTab(tab)
	if ctrl == nil {
		return nil
	}
	return ctrl.Compact(a.ctx, "")
}
