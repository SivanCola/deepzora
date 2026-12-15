import { AnchoredPopover } from "./AnchoredPopover";
import { ComposerContentMenuActions } from "./ComposerContentMenuActions";
import { List, Check, Target } from "lucide-react";
import { formatTokens } from "../lib/format";
import { formatGoalWorkTime } from "../lib/goalRuntime";
import { GoalLifecycleActions } from "./GoalLifecycleActions";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerReferencesState } from "./useComposerReferences";
import type { ComposerControlsState } from "./composerControls";

export function ComposerIntentMenu({ session, surfaces, draft, picker, controls }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  picker: ComposerReferencesState;
  controls: ComposerControlsState;
}) {
  const {
    heroMode, disabled, readOnly, running, goalModeOn, activeGoal, t, planModeOn, goalView, goalRuntime,
    goalStatus, onEditGoal, onPauseGoal, onResumeGoal,
  } = session;
  const {
    contentMenuOpen, intentMenuOpen, contentMenuAnchorRef, intentMenuAnchorRef, setContentMenuOpen,
    closeIntentMenu, chooseAttachmentFiles, creationChrome, onIntentPopoverEnter, onIntentHoverLeave,
  } = surfaces;
  const { text } = draft;
  const { insertContentTrigger } = picker;
  const { chooseTaskMode, stopGoalMode } = controls;
  return (
    <>
      {!heroMode && <AnchoredPopover
        open={(contentMenuOpen || intentMenuOpen) && !disabled && !readOnly && (!running || (goalModeOn && Boolean(activeGoal)))}
        anchorRef={contentMenuOpen ? contentMenuAnchorRef : intentMenuAnchorRef}
        onClose={() => { setContentMenuOpen(false); closeIntentMenu(); }}
        className="composer-access-menu composer-content-menu composer-intent-menu composer-menu-surface"
        align="start"
      >
        <ComposerContentMenuActions
          textPresent={text.trim().length > 0}
          onChooseAttachment={chooseAttachmentFiles}
          onInsertTrigger={insertContentTrigger}
        />
        <div
          className="composer-access-menu__section"
          role="menu"
          aria-label={t("composer.intentMenuTitle")}
          onMouseEnter={creationChrome ? onIntentPopoverEnter : undefined}
          onMouseLeave={creationChrome ? onIntentHoverLeave : undefined}
        >
          <div className="composer-access-menu__label">{t("composer.intentMenuTitle")}</div>
          <button
            type="button"
            role="menuitemradio"
            aria-checked={planModeOn}
            className={`composer-access-menu__item composer-intent-menu__item${planModeOn ? " composer-access-menu__item--active" : ""}`}
            onClick={() => chooseTaskMode(planModeOn ? "normal" : "plan")}
            disabled={disabled || running}
          >
            <List size={16} />
            <span className="composer-access-menu__copy">
              <span className="composer-access-menu__title">{t("composer.taskModePlan")}</span>
            </span>
            {planModeOn && <Check className="composer-intent-menu__check" size={16} aria-hidden="true" />}
          </button>
          <button
            type="button"
            role="menuitemradio"
            aria-checked={goalModeOn}
            className={`composer-access-menu__item composer-intent-menu__item${goalModeOn ? " composer-access-menu__item--active" : ""}`}
            onClick={() => chooseTaskMode(goalModeOn && !activeGoal ? "normal" : "goal")}
            disabled={disabled || running}
            title={activeGoal || undefined}
          >
            <Target size={16} />
            <span className="composer-access-menu__copy">
              <span className="composer-access-menu__title">{t("composer.taskModeGoal")}</span>
            </span>
            {goalModeOn && <Check className="composer-intent-menu__check" size={16} aria-hidden="true" />}
          </button>
            {goalModeOn && activeGoal && (
            <div className="composer-intent-menu__goal-actions">
              <div className="composer-intent-menu__goal-runtime">
                {goalView && (
                  <span className="composer-intent-menu__goal-runtime-line">
                    {goalView.phase === "active" && goalView.activation === "armed"
                      ? running ? t("composer.goalRunning") : t("composer.goalWaitingNext")
                      : goalView.phase === "active"
                        ? t("composer.goalWaitingResume")
                        : goalView.phase === "paused"
                          ? t("composer.goalPaused")
                          : goalView.phase === "blocked"
                            ? t("composer.goalBlocked")
                            : t("composer.goalComplete")}
                    {goalView.blockedReason?.message ? ` — ${goalView.blockedReason.message}` : ""}
                  </span>
                )}
                {goalRuntime && (
                  <span className="composer-intent-menu__goal-runtime-line">
                    {t("composer.goalRuntimeLine", {
                      turnsUsed: goalRuntime.turnsUsed,
                      tokensUsed: formatTokens(goalRuntime.tokensUsed),
                      requestsUsed: goalRuntime.requestsUsed ?? 0,
                      workTime: formatGoalWorkTime(goalRuntime.workDurationMs),
                    })}
                  </span>
                )}
                {!goalView && goalStatus === "blocked" && !goalRuntime?.stopCause && (
                  <span className="composer-intent-menu__goal-runtime-line composer-intent-menu__goal-runtime-line--blocked">
                    {t("composer.goalBlocked")}
                  </span>
                )}
                {!goalView && goalStatus === "blocked" && goalRuntime?.stopCause && (
                  <span className="composer-intent-menu__goal-runtime-line composer-intent-menu__goal-runtime-line--paused">
                    {t("composer.goalPaused")}
                    {goalRuntime.lastReason ? ` — ${goalRuntime.lastReason}` : ""}
                  </span>
                )}
              </div>
              <GoalLifecycleActions
                goalView={goalView} goalStatus={goalStatus} disabled={disabled} running={running}
                onEditGoal={onEditGoal} onPauseGoal={onPauseGoal} onResumeGoal={onResumeGoal} onStopGoal={stopGoalMode}
              />
            </div>
          )}
        </div>
      </AnchoredPopover>}
    </>
  );
}
