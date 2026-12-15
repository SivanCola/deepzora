import { useState, useEffect, useMemo, useRef, useSyncExternalStore } from "react";
import { useI18n } from "../lib/i18n";
import { useToast } from "../lib/toast";
import { detectShortcutPlatform, useShortcutComboLabel } from "../lib/keyboardShortcuts";
import { normalizeToolApprovalMode, type CollaborationMode } from "../lib/types";
import { fullAccessProjectConfirmationKey } from "../lib/fullAccessConfirmation";
import { useSessionComposerPersistence } from "../lib/sessionComposerPersistence";
import { useRuntimeSession } from "../lib/useRuntimeState";
import { followupSessionKey, pendingFollowups } from "../lib/pendingFollowup";
import { inboxScopeKey } from "../lib/composerInboxQueue";
import type { ComposerProps } from "./composerTypes";

const DEFAULT_COMPOSER_DRAFT_KEY = "__default_composer_draft__";

function useTick(on: boolean): number {
  const [, setN] = useState(0);
  useEffect(() => {
    if (!on) return;
    const id = window.setInterval(() => setN((n) => n + 1), 1000);
    return () => window.clearInterval(id);
  }, [on]);
  return Date.now();
}

export function useComposerSession(props: ComposerProps) {
  let { running, disabled, submitDisabled = false } = props;
  const {
    collaborationMode,
    toolApprovalMode,
    goal,
    cwd,
    workspaceRoot,
    imageInputEnabled = true,
    imageUnderstandingEnabled = false,
    tabId,
    onSetCollaborationMode: setCollaborationMode,
    readOnly = false,
    decisionPending = false,
    turnWaitAccumMs = 0,
    turnModelActiveMs = 0,
    turnArgChars = 0,
    suspendedByDecision = false,
    pendingAsk = false,
    sessionKey,
    inboxSessionPath,
    workspaceScopeKey,
    showContextWindowRing = false,
    heroMode = false,
    persistentDraft: legacyPersistentDraft,
    formalSessionRef,
    sessionIdentity,
    composerTarget,
  } = props;

  const { t, locale } = useI18n();
  const { showToast } = useToast();
  const shortcutPlatform = useMemo(() => detectShortcutPlatform(), []);
  const sendComboLabel = useShortcutComboLabel("composer.send");
  const undoComboLabel = useShortcutComboLabel("composer.undo");
  const redoComboLabel = useShortcutComboLabel("composer.redo");
  const permissionPreset = normalizeToolApprovalMode(toolApprovalMode);
  const [agentPresetPending, setAgentPresetPending] = useState(false);
  submitDisabled = submitDisabled || agentPresetPending;
  const fullAccessConfirmationKey = fullAccessProjectConfirmationKey({
    workspacePath: workspaceRoot || cwd,
  });
  const savedInput = useSessionComposerPersistence(legacyPersistentDraft ? undefined : formalSessionRef, tabId);
  const persistentDraft = legacyPersistentDraft ?? savedInput.target;
  if (savedInput.blocked) disabled = true;
  const onSetCollaborationMode = (mode: CollaborationMode) => {
    savedInput.setGoalDraft(mode === "goal");
    setCollaborationMode(mode);
  };
  useEffect(() => {
    if (savedInput.goalDraft === true && !savedInput.blocked && !goal?.trim() && collaborationMode !== "goal")
      setCollaborationMode("goal");
  }, [formalSessionRef?.sessionId, savedInput.goalDraft, savedInput.blocked]);
  const draftKey = sessionKey || tabId || DEFAULT_COMPOSER_DRAFT_KEY;
  const bridgeTarget = useMemo(
    () => ({ kind: "session", tabId: composerTarget?.tabId ?? tabId ?? "", session: formalSessionRef }),
    [composerTarget?.tabId, tabId, formalSessionRef?.hostId, formalSessionRef?.sessionId],
  );
  const bridgeTargetKey = `session:${bridgeTarget.tabId}:${formalSessionRef?.sessionId ?? ""}`;
  const runtimeState = useRuntimeSession(tabId, sessionIdentity ?? inboxSessionPath);
  const finishing = runtimeState.finishing;
  const maintenanceActive = Boolean(runtimeState.state?.maintenance);
  const [queueEditingScope, setQueueEditingScope] = useState<string | null>(null);
  if (runtimeState.known) running = runtimeState.running ?? running;
  if (runtimeState.unknown) disabled = true;
  const pendingKey = followupSessionKey(inboxSessionPath);
  const pendingKeyRef = useRef(pendingKey);
  pendingKeyRef.current = pendingKey;
  const pendingFollowup = useSyncExternalStore(pendingFollowups.subscribe, () => pendingFollowups.get(pendingKey));
  useEffect(() => {
    if (pendingFollowup && savedInput.settledId === pendingFollowup.key) pendingFollowups.clear(pendingKey, pendingFollowup);
  }, [pendingFollowup, pendingKey, savedInput.settledId]);
  const inboxSessionKey = [pendingKey, inboxScopeKey(inboxSessionPath, workspaceScopeKey)].filter(Boolean).join("\u0000");
  const now = useTick(running);

  const planModeOn = collaborationMode === "plan";
  const activeGoal = (goal ?? "").trim();
  const goalModeOn = collaborationMode === "goal";

  return {
    ...props,
    persistentDraft,
    draftKey,
    bridgeTarget,
    showContextWindowRing,
    running,
    inboxSessionKey,
    runtimeState,
    pendingKey,
    queueEditingScope,
    setQueueEditingScope,
    bridgeTargetKey,
    disabled,
    readOnly,
    showToast,
    t,
    finishing,
    maintenanceActive,
    pendingKeyRef,
    savedInput,
    submitDisabled,
    goalModeOn,
    activeGoal,
    imageInputEnabled,
    imageUnderstandingEnabled,
    locale,
    heroMode,
    shortcutPlatform,
    suspendedByDecision,
    pendingAsk,
    onSetCollaborationMode,
    turnWaitAccumMs,
    now,
    turnArgChars,
    turnModelActiveMs,
    pendingFollowup,
    sendComboLabel,
    planModeOn,
    undoComboLabel,
    redoComboLabel,
    decisionPending,
    setAgentPresetPending,
    permissionPreset,
    fullAccessConfirmationKey,
  };
}

export type ComposerSessionState = ReturnType<typeof useComposerSession>;
