import type { ToolApprovalMode, CollaborationMode } from "../lib/types";
import { Lightbulb, Target, ArrowRight } from "lucide-react";
import { asArray } from "../lib/array";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerInboxState } from "./useComposerInbox";

export function createComposerControls({ session, surfaces, draft, inbox }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  inbox: ComposerInboxState;
}) {
  const {
    onSetMode, onSetToolApprovalMode, collaborationMode, onSetCollaborationMode, savedInput, onClearGoal,
    t, effort, onSetEffort, pendingFollowup, goalModeOn, activeGoal, disabled, running, submitDisabled,
    readOnly, submitDisabledReason, sendComboLabel, planModeOn, teamMember,
  } = session;
  const { setContentMenuOpen, closeIntentMenu } = surfaces;
  const {
    requestActiveDraftFrame, focusComposerInput, text, attachments, workspaceRefs, invocations, submission,
    pendingPaste,
  } = draft;
  const { queueEditing } = inbox;

  void onSetMode;
  const chooseApprovalMode = (nextMode: ToolApprovalMode) => {
    onSetToolApprovalMode(nextMode);
    requestActiveDraftFrame(focusComposerInput);
  };
  const chooseTaskMode = (nextMode: CollaborationMode) => {
    setContentMenuOpen(false);
    closeIntentMenu(() => {
      if (nextMode !== collaborationMode) onSetCollaborationMode(nextMode);
      requestActiveDraftFrame(focusComposerInput);
    });
  };
  const stopGoalMode = () => {
    setContentMenuOpen(false);
    closeIntentMenu(() => {
      savedInput.setGoalDraft(false);
      onClearGoal();
      requestActiveDraftFrame(focusComposerInput);
    });
  };
  const taskModeShortKey = collaborationMode === "plan"
    ? "composer.taskModePlanShort"
    : collaborationMode === "goal"
      ? "composer.taskModeGoalShort"
      : "composer.taskModeDirectShort";
  const TaskModeIcon = collaborationMode === "plan" ? Lightbulb : collaborationMode === "goal" ? Target : ArrowRight;
  const taskModeLabel = t(taskModeShortKey);
  const taskModeTriggerLabel = `${t("common.close")} ${taskModeLabel}`;
  const taskModeTooltipLabel = taskModeTriggerLabel;
  const effortOptions = asArray(effort?.options);
  const effortLabel = (id: string) => id === "auto" ? t("common.auto") : effortOptions.find((option) => option.id === id)?.name || id;
  const effortLevels = effort?.options ? ["auto", ...effortOptions.map((option) => option.id)] : asArray(effort?.levels);
  const currentEffort = effort?.current || "auto";
  const hasEffort = Boolean(effort?.supported && effortLevels.length > 0);
  const chooseEffortLevel = (level: string) => {
    if (level !== currentEffort) onSetEffort(level);
  };

  const submitEmpty = !text.trim() && attachments.length === 0 && workspaceRefs.length === 0 &&
    !invocations.some((invocation) => invocation.command.kind === "skill");
  const submitBlocked = queueEditing || Boolean(submission) || (!pendingFollowup && (pendingPaste > 0 || (submitEmpty && !(goalModeOn && !activeGoal)) || disabled || (!running && submitDisabled) || readOnly));
  const submitUnavailableHint = !running && submitDisabled ? submitDisabledReason : undefined;
  const submitTooltip = pendingFollowup ? t("runtime.checkReceipt") : running
    ? t("composer.queueGuidance", { combo: sendComboLabel })
    : t("composer.send", { combo: sendComboLabel });
  const composerPlaceholder = readOnly
    ? t("composer.readOnlyChannel")
    : disabled
      ? t("common.loading")
      : running
        ? t("composer.steerPlaceholder", { combo: sendComboLabel })
        : goalModeOn && !activeGoal
          ? t("composer.goalInputPlaceholder")
          : planModeOn
            ? t("composer.planInputPlaceholder")
            : teamMember ? t(teamMember.groupLabel?"team.seatMessage":"team.messageMember", { name: teamMember.name }) : t("composer.placeholder");
  const composerMetaClass = [
    "composer-meta composer-meta--unified",
    hasEffort ? "composer-meta--has-effort" : "composer-meta--no-effort",
  ].join(" ");

  return {
    chooseTaskMode, stopGoalMode, composerPlaceholder, composerMetaClass, chooseApprovalMode,
    taskModeTooltipLabel, taskModeTriggerLabel, TaskModeIcon, taskModeLabel, hasEffort, effortLabel,
    currentEffort, chooseEffortLevel, effortLevels, submitUnavailableHint, submitTooltip, submitBlocked,
  };
}

export type ComposerControlsState = ReturnType<typeof createComposerControls>;
