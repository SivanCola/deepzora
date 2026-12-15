import { useRef, useCallback, useEffect } from "react";
import { type GuidanceReceiptTracker, createGuidanceReceiptTracker } from "../lib/composerGuidanceReceipt";
import type { PendingGuidance } from "../lib/pendingGuidance";
import { useComposerInboxRefresh } from "../lib/useComposerInboxRefresh";
import { guidanceTextMatches } from "../lib/composerGuidance";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";

export function useComposerInbox({ session, draft, edits }: {
  session: ComposerSessionState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
}) {
  const {
    guidanceConsumedKey, draftKey, tabId, inboxSessionKey, running, runtimeState, pendingKey,
    queueEditingScope, setQueueEditingScope, guidanceConsumedText, guidanceConsumedItemId, finishing,
    maintenanceActive, goalModeOn, activeGoal, onClearGoal, onCancel,
  } = session;
  const {
    updatePendingGuidanceForDraft, setGuidanceRetryNonce, guidanceDraftKey, guidanceRetryNonce,
    activeDraftKeyRef, cancelSettlingDraftsRef, setCancelSettlingRevision, textRef, draftsBySessionRef,
  } = draft;
  const { setTextForDraft } = edits;

  const lastGuidanceConsumedKeyByDraftRef = useRef<Record<string, string | undefined>>(
    guidanceConsumedKey ? { [draftKey]: guidanceConsumedKey } : {},
  );
  const guidanceReceiptTrackerRef = useRef<GuidanceReceiptTracker | null>(null);
  guidanceReceiptTrackerRef.current ??= createGuidanceReceiptTracker();

  // Messages held behind a transient target fence, keyed by follow-up key so a
  // dismissal or a second send can cancel the pending retry loop.
  const transientRetriesRef = useRef(new Map<string, { cancelled: boolean }>());

  const applyInboxQueue = useCallback((items: PendingGuidance[]) => updatePendingGuidanceForDraft(draftKey, () => items), [draftKey]);
  const refreshInboxQueue = useCallback(() => setGuidanceRetryNonce((value) => value + 1), []);
  const { snapshot: inboxSnapshot, acceptSnapshot: acceptInboxSnapshot } = useComposerInboxRefresh(tabId, draftKey, guidanceDraftKey, inboxSessionKey, guidanceRetryNonce, running, applyInboxQueue, refreshInboxQueue, runtimeState.state?.revision);
  const queueScope = JSON.stringify([draftKey, pendingKey]);
  const queueEditing = queueEditingScope === queueScope;
  const onQueueEditingChange = useCallback((active: boolean) => setQueueEditingScope(active ? queueScope : null), [queueScope]);

  useEffect(() => {
    if (guidanceDraftKey !== draftKey || !guidanceConsumedKey) return;
    if (guidanceConsumedKey === lastGuidanceConsumedKeyByDraftRef.current[draftKey]) return;
    lastGuidanceConsumedKeyByDraftRef.current[draftKey] = guidanceConsumedKey;
    const consumed = (guidanceConsumedText ?? "").trim();
    if (guidanceConsumedItemId) {
      guidanceReceiptTrackerRef.current?.recordConsumed(draftKey, guidanceConsumedItemId);
    }
    updatePendingGuidanceForDraft(draftKey, (items) => {
      if (items.length === 0) return items;
      const byID = guidanceConsumedItemId
        ? items.findIndex((item) => item.id === guidanceConsumedItemId)
        : -1;
      const idx = guidanceConsumedItemId ? byID : consumed
        ? items.findIndex((item) => guidanceTextMatches(item.submitText, consumed) || guidanceTextMatches(item.text, consumed))
        : -1;
      // Only remove on a real match. Steer notices also fire for guidance this
      // client never queued (another window, bot bridge, turn-end flush) —
      // falling back to dropping items[0] silently deleted unrelated queued
      // guidance (#6238).
      if (idx < 0) return items;
      return items.filter((_, index) => index !== idx);
    });
  }, [draftKey, guidanceDraftKey, guidanceConsumedKey, guidanceConsumedItemId, guidanceConsumedText]);

  // handleCancel stops the in-flight turn; if it was cancelled before the server
  // replied, the just-sent text is handed back so we drop it back into the input.
  const handleCancel = async () => {
    if (finishing || runtimeState.unknown || runtimeState.cancellable === false) return;
    const targetDraftKey = activeDraftKeyRef.current;
    if (cancelSettlingDraftsRef.current.has(targetDraftKey)) return;
    cancelSettlingDraftsRef.current.add(targetDraftKey);
    setCancelSettlingRevision((value) => value + 1);
    if (!maintenanceActive && goalModeOn && activeGoal) onClearGoal();
    try {
      // The durable queue owns pending messages. Stopping the current task only
      // restores text from the interrupted turn.
      const outcome = (await onCancel([])) ?? { discardedItemIds: [] };
      const draftText = targetDraftKey === activeDraftKeyRef.current
        ? textRef.current
        : (draftsBySessionRef.current[targetDraftKey]?.text ?? "");
      const currentDraft = outcome.restoredText?.trim() === draftText.trim() ? "" : draftText;
      const nextText = [outcome.restoredText, currentDraft]
        .filter((part): part is string => Boolean(part?.trim()))
        .join("\n");
      if (nextText) setTextForDraft(targetDraftKey, nextText);
    } finally {
      cancelSettlingDraftsRef.current.delete(targetDraftKey);
      setCancelSettlingRevision((value) => value + 1);
    }
  };

  return {
    queueEditing, transientRetriesRef, guidanceReceiptTrackerRef, handleCancel, queueScope, inboxSnapshot,
    acceptInboxSnapshot, refreshInboxQueue, onQueueEditingChange,
  };
}

export type ComposerInboxState = ReturnType<typeof useComposerInbox>;
