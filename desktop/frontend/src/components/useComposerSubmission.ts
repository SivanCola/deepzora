import type { ComposerDraftState } from "./useComposerDraft";
import { composerDraftFingerprint, persistentSnapshot } from "./composerDraftState";
import { useCallback } from "react";
import { type ModelApplicationChoice, definitelyNotAccepted, modelApplicationError } from "../lib/modelApplication";
import {
  pendingFollowups,
  confirmFollowup,
  type PendingFollowup,
  followupNotSubmitted,
  queuedFollowupOutcome,
} from "../lib/pendingFollowup";
import { app } from "../lib/bridge";
import { trimInvocationDraft, typedStructuredInvocationDraft, type StructuredInvocationSubmit } from "../lib/invocationDisplay";
import { hasImageAttachments } from "../lib/composerAttachments";
import { isCompactCommand } from "../lib/sessionMaintenanceOperation";
import { loadAttachmentSubmit } from "./useComposerAttachments";
import { createTransientGuidance, captureStableInboxTarget } from "../lib/transientComposerGuidance";
import { expandPastedBlocks, formatComposerMessage } from "./composerMessage";
import { buildSessionContext } from "./composerSessionContext";
import { sendPersistedComposer } from "../lib/sessionComposerPersistence";
import { formatInboxError } from "../lib/inboxError";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";
import type { ComposerInboxState } from "./useComposerInbox";
import type { ComposerCommandsState } from "./useComposerCommands";

export function useComposerSubmission({
  session,
  surfaces,
  draft,
  edits,
  inbox,
  slashMenu,
}: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
  inbox: ComposerInboxState;
  slashMenu: ComposerCommandsState;
}) {
  const {
    t,
    showToast,
    running,
    finishing,
    maintenanceActive,
    pendingKey,
    tabId,
    pendingKeyRef,
    savedInput,
    disabled,
    submitDisabled,
    readOnly,
    goalModeOn,
    activeGoal,
    imageInputEnabled,
    imageUnderstandingEnabled,
    inboxSessionPath,
    locale,
    onCaptureSubmit,
    onPrepareSubmit,
    bridgeTarget,
    turnId,
    onSend,
    persistentDraft,
    onReleaseSubmit,
  } = session;
  const { setComposerPrompt } = surfaces;
  const {
    activeDraftKeyRef,
    resetSubmittedContent,
    snapshotComposerDraft,
    followupDraftFingerprint,
    trackPersistentTask,
    draftIsSubmitting,
    updateSubmittingForDraft,
    setGuidanceRetryNonce,
    draftHasPendingPaste,
    requestActiveDraftFrame,
    focusComposerInput,
    updatePendingGuidanceForDraft,
    setRemoteApplication,
  } = draft;
  const { clearComposerEditHistory } = edits;
  const { queueEditing, transientRetriesRef, guidanceReceiptTrackerRef } = inbox;
  const { commands } = slashMenu;

  const clearSubmittedDraft = (key: string) => {
    clearComposerEditHistory(key);
    resetSubmittedContent(key);
  };

  const warnImageInputFallback = useCallback(
    (message?: string) => {
      const text = message ?? t("composer.imageInputUnsupported");
      showToast(text, "warn");
    },
    [showToast, t],
  );

  const submit = (guideCurrent = false) => trackPersistentTask(activeDraftKeyRef.current, performSubmit(guideCurrent));
  const performSubmit = async (guideCurrent = false, modelChoice?: ModelApplicationChoice) => {
    if (queueEditing) return;
    const queueOnly = running && (!guideCurrent || finishing || maintenanceActive);
    const submitDraftKey = activeDraftKeyRef.current;
    const submitPendingKey = pendingKey;
    const submitTabId = tabId;
    const ownsDraft = () => activeDraftKeyRef.current !== submitDraftKey || pendingKeyRef.current === submitPendingKey;
    if (draftIsSubmitting(submitDraftKey)) return;
    const unresolved = pendingFollowups.get(submitPendingKey);
    if (unresolved) {
      updateSubmittingForDraft(submitDraftKey, true);
      try {
        await confirmFollowup(app, unresolved);
        if (savedInput.target) await savedInput.settleSubmission(unresolved.key);
        if (
          ownsDraft() &&
          pendingFollowups.get(submitPendingKey) === unresolved &&
          followupDraftFingerprint(submitDraftKey) === unresolved.draft
        )
          clearSubmittedDraft(submitDraftKey);
        pendingFollowups.clear(submitPendingKey, unresolved);
        setGuidanceRetryNonce((value) => value + 1);
      } catch {
        showToast(t("runtime.unconfirmed"), "warn");
      } finally {
        updateSubmittingForDraft(submitDraftKey, false);
      }
      return;
    }
    if (disabled || (!running && submitDisabled) || readOnly) return;
    if (draftHasPendingPaste(submitDraftKey)) return;
    const source = snapshotComposerDraft();
    const rawDraft = trimInvocationDraft(source.text, source.invocations);
    const typedGoalDraft =
      goalModeOn && !activeGoal && rawDraft.invocations.length === 0 ? typedStructuredInvocationDraft(rawDraft.text, commands) : null;
    const trimmedDraft = typedGoalDraft ?? rawDraft;
    const trimmedText = trimmedDraft.text;
    if (!imageInputEnabled && !imageUnderstandingEnabled && hasImageAttachments(source.attachments)) {
      warnImageInputFallback();
    }
    const inlineInvocationCount = trimmedDraft.invocations.filter((invocation) => invocation.command.kind === "skill").length;
    const subagentInvocationCount = trimmedDraft.invocations.filter((invocation) => invocation.command.kind === "subagent").length;
    if (goalModeOn && !activeGoal && trimmedDraft.invocations.length > 0 && !trimmedText) {
      // Goal setup still needs task text when a structured invocation is
      // present. Attachments and workspace refs remain valid task-only input.
      setComposerPrompt(t("composer.goalInputRequired"));
      requestActiveDraftFrame(focusComposerInput);
      return;
    }
    if (!trimmedText && source.attachments.length === 0 && source.workspaceRefs.length === 0 && inlineInvocationCount === 0) {
      if (goalModeOn && !activeGoal) {
        setComposerPrompt(t("composer.goalInputRequired"));
        requestActiveDraftFrame(focusComposerInput);
      } else if (subagentInvocationCount > 0) {
        setComposerPrompt(t("composer.subagentTaskRequired"));
        requestActiveDraftFrame(focusComposerInput);
      }
      return;
    }
    setComposerPrompt(null);
    const submittedDraft = composerDraftFingerprint(source);
    updateSubmittingForDraft(
      submitDraftKey,
      true,
      !goalModeOn &&
        trimmedDraft.invocations.length === 0 &&
        source.sessionRefs.length === 0 &&
        isCompactCommand(expandPastedBlocks(trimmedText, source.pastedBlocks))
        ? "compact"
        : "message",
    );
    let submissionCapture: unknown;
    let submissionAttachmentTarget: string | undefined;
    let attachmentSubmissionId: string | undefined;
    let attachmentSubmit: Awaited<ReturnType<typeof loadAttachmentSubmit>> | undefined;
    // Captured for the outer catch: a transient submit failure still holds the
    // exact message (display and submit text) the user typed.
    let submittedDisplayText = "";
    let submittedSubmitText = "";
    let submittedStructured: StructuredInvocationSubmit | undefined;
    const holdTransientGuidance = createTransientGuidance({
      app,
      transientRetriesRef,
      pendingKeyRef,
      submitPendingKey,
      submitDraftKey,
      submitTabId,
      inboxSessionPath,
      submittedDraft,
      queueOnly,
      followupDraftFingerprint,
      clearSubmittedDraft,
      setGuidanceRetryNonce,
      showToast,
      t,
      locale,
    });
    try {
      submissionCapture = onCaptureSubmit?.(persistentSnapshot(source));
      if (onCaptureSubmit && !submissionCapture) return;
      await onPrepareSubmit?.(submissionCapture);
      if (bridgeTarget.kind === "session" && source.workspaceRefs.length > 0) {
        const { restoreExternalFolderReferences } = await loadAttachmentSubmit();
        await restoreExternalFolderReferences(app, bridgeTarget, source.workspaceRefs);
      }
      if (queueOnly && !submitPendingKey) throw new Error("deepzora_error:inbox_not_submitted");
      const target = running ? await captureStableInboxTarget(app, submitTabId || "", inboxSessionPath || "") : undefined;
      const context = source.sessionRefs.length ? await buildSessionContext(source.sessionRefs, t) : "";
      const message = formatComposerMessage(source, trimmedDraft, context);
      const { orderedAttachments, displayText, submitText } = message;
      let { structured } = message;
      submittedDisplayText = displayText;
      submittedSubmitText = submitText;
      const stagedImages = orderedAttachments.filter((item) => item.draftId || item.recoveryPath);
      if (stagedImages.length > 0 && bridgeTarget.kind === "session") {
        attachmentSubmit = await loadAttachmentSubmit();
        const prepared = await attachmentSubmit.prepareImageSubmission(
          app,
          bridgeTarget,
          submitDraftKey,
          submittedDraft,
          stagedImages,
          structured,
          displayText,
          submitText,
        );
        submissionAttachmentTarget = prepared.token;
        attachmentSubmissionId = prepared.submissionId;
        structured = prepared.structured;
      }
      submittedStructured = structured;
      // Repeated compaction asks the owner for its current operation receipt;
      // queueing it would unexpectedly start another compaction after this one.
      if (running && !(maintenanceActive && !structured && isCompactCommand(submitText))) {
        // An entity-only submit has an empty displayText (entities live
        // outside the text model); fall back to the serialized slash form so
        // the queue shows the invocation instead of silently dropping it
        // while clearSubmittedDraft wipes the composer.
        const guidanceText = displayText.trim() || (structured?.display.trim() ?? "");
        const guidanceSubmitText = submitText.trim();
        if (guidanceText) {
          // Durable follow-up: only clear the composer after a durable receipt.
          const receiptTracker = guidanceReceiptTrackerRef.current;
          receiptTracker?.start(submitDraftKey);
          let unresolvedRequest: PendingFollowup | undefined;
          let enqueueAttempted = false;
          try {
            const { enqueueComposerGuidance } = await import("../lib/inboxGuidanceSubmit");
            const request: PendingFollowup = {
              key: structured?.attachmentSubmissionId || `followup-${crypto.randomUUID()}`,
              target,
              tabId: submitTabId || "",
              display: guidanceText,
              submit: guidanceSubmitText,
              structured,
              draft: submittedDraft,
            };
            if (queueOnly || target) {
              unresolvedRequest = request;
              pendingFollowups.set(submitPendingKey, request);
            }
            const enqueue = async () => {
              enqueueAttempted = true;
              const receipt = await enqueueComposerGuidance(app, request, queueOnly, turnId);
              if (receipt?.error) throw new Error(receipt.error);
              if (!receipt?.itemId) throw new Error("Follow-up receipt unconfirmed");
              return receipt;
            };
            const receipt =
              savedInput.target && submitTabId
                ? await sendPersistedComposer(
                    submitTabId,
                    guidanceText,
                    guidanceSubmitText,
                    request.key,
                    enqueue,
                    savedInput.target.revision,
                    savedInput.target.draftId,
                    "guidance",
                  )
                : await enqueue();
            const consumedBeforeReceipt = receiptTracker?.takeConsumed(submitDraftKey, receipt.itemId) ?? false;
            if (!consumedBeforeReceipt && (receipt.disposition === "steer_accepted" || receipt.disposition === "queued_followup")) {
              updatePendingGuidanceForDraft(submitDraftKey, (items) => {
                const next = items.map((item) => (receipt.paused ? { ...item, paused: true } : item));
                if (next.some((item) => item.id === receipt.itemId)) return next;
                return [
                  ...next,
                  {
                    id: receipt.itemId,
                    text: guidanceText.slice(0, 120),
                    submitText: "",
                    intent: receipt.disposition === "steer_accepted" ? "steer" : "followup",
                    state: receipt.disposition === "steer_accepted" ? "steer_accepted" : "queued",
                    source: "desktop",
                    paused: Boolean(receipt.paused),
                    structured,
                  },
                ];
              });
            }
            if (
              ownsDraft() &&
              (!queueOnly || pendingFollowups.get(submitPendingKey) === request) &&
              followupDraftFingerprint(submitDraftKey) === submittedDraft
            )
              clearSubmittedDraft(submitDraftKey);
            if (queueOnly || target) {
              pendingFollowups.clear(submitPendingKey, request);
              setGuidanceRetryNonce((value) => value + 1);
            }
            if (queueOnly || receipt.disposition === "queued_followup") showToast(t("runtime.queued"), "info");
          } catch (error) {
            // A transient fence keeps the pending request and retries it
            // briefly: the message stays visibly pending instead of surfacing
            // an error the user cannot act on.
            if (holdTransientGuidance(error, { display: guidanceText, submit: guidanceSubmitText, structured, turnId })) return;
            if (followupNotSubmitted(error)) attachmentSubmit?.settleImageSubmission(submitDraftKey, attachmentSubmissionId);
            // Registration still needs reconciliation, but no inbox receipt exists before enqueue starts.
            if (unresolvedRequest && (!enqueueAttempted || followupNotSubmitted(error)))
              pendingFollowups.clear(submitPendingKey, unresolvedRequest);
            showToast(formatInboxError(error, locale), "warn");
            // Keep draft on durable failure.
          } finally {
            receiptTracker?.finish(submitDraftKey);
          }
        }
        return;
      }
      if (modelChoice)
        structured = {
          ...(structured ?? { display: displayText, input: submitText, invocations: [] }),
          modelApplicationChoice: modelChoice,
        };
      if (savedInput.target && submitTabId) {
        const submissionId = attachmentSubmissionId || `composer-${crypto.randomUUID()}`;
        await sendPersistedComposer(
          submitTabId,
          displayText,
          submitText,
          submissionId,
          () => onSend(displayText, submitText, submitTabId, structured, submissionCapture, submissionId),
          savedInput.target.revision,
          savedInput.target.draftId,
        );
      } else await onSend(displayText, submitText, submitTabId, structured, submissionCapture);
      attachmentSubmit?.settleImageSubmission(submitDraftKey, attachmentSubmissionId);
      if (!persistentDraft && followupDraftFingerprint(submitDraftKey) === submittedDraft) clearSubmittedDraft(submitDraftKey);
    } catch (error) {
      // A submit that raced a session switch is refused by the serve's
      // expected-session fence. Hold it visibly and retry once the route
      // settles instead of reporting a failure the user cannot act on.
      if (
        holdTransientGuidance(error, {
          display: submittedDisplayText || trimmedText,
          submit: submittedSubmitText || trimmedText,
          structured: submittedStructured,
        })
      )
        return;
      // A busy-window submit was durably queued instead of starting a turn:
      // show the queue entry immediately and confirm the message left the
      // composer, rather than reporting a conflict.
      const queued = queuedFollowupOutcome(error);
      if (queued) {
        updatePendingGuidanceForDraft(submitDraftKey, (items) =>
          items.some((item) => item.id === queued.itemId)
            ? items
            : [
                ...items,
                {
                  id: queued.itemId,
                  text: trimmedText.slice(0, 120),
                  submitText: "",
                  intent: "followup",
                  state: "queued",
                  source: "desktop",
                  paused: queued.paused,
                },
              ],
        );
        if (ownsDraft() && followupDraftFingerprint(submitDraftKey) === submittedDraft) clearSubmittedDraft(submitDraftKey);
        setGuidanceRetryNonce((value) => value + 1);
        showToast(t("runtime.queued"), "info");
        return;
      }
      if (definitelyNotAccepted(error) || followupNotSubmitted(error))
        attachmentSubmit?.settleImageSubmission(submitDraftKey, attachmentSubmissionId);
      if (savedInput.target && modelApplicationError(error)) savedInput.reportSubmissionError(error);
      else if (savedInput.target) showToast(formatInboxError(error, locale), "warn");
      else if (modelApplicationError(error))
        setRemoteApplication({ key: submitDraftKey, text: submittedDraft, details: modelApplicationError(error)! });
      else if (persistentDraft?.onTaskError)
        persistentDraft.onTaskError(persistentDraft.draftId, persistentDraft.generation, formatInboxError(error, locale));
      else showToast(formatInboxError(error, locale), "warn");
    } finally {
      if (submissionAttachmentTarget) await attachmentSubmit?.releaseAttachmentTarget(app, submissionAttachmentTarget);
      try {
        onReleaseSubmit?.(submissionCapture);
      } finally {
        updateSubmittingForDraft(submitDraftKey, false);
      }
    }
  };

  return { submit, performSubmit };
}

export type ComposerSubmissionState = ReturnType<typeof useComposerSubmission>;
