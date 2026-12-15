import type { ComposerInvocation } from "../lib/invocationDisplay";
import type { PastedBlock } from "../lib/composerDraftTypes";
import type { RichComposerSelection } from "./RichComposerInput";
import { useRef } from "react";
import { cloneComposerDraft, emptyComposerDraft } from "./composerDraftState";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerSurfacesState } from "./useComposerSurfaces";

type ComposerEditSnapshot = {
  text: string;
  invocations: ComposerInvocation[];
  pastedBlocks: PastedBlock[];
  openPastedLabels: string[];
  nextPasteId: number;
  selection: RichComposerSelection;
};

type ComposerEditTransaction = {
  before: ComposerEditSnapshot;
  after: ComposerEditSnapshot;
  nativeBarrierBefore: boolean;
  nativeBarrierAfter: boolean;
};

type ComposerEditHistory = {
  undo: ComposerEditTransaction[];
  redo: ComposerEditTransaction[];
  undoNativeBarrier: boolean;
  redoNativeBarrier: boolean;
};

const MAX_COMPOSER_EDIT_HISTORY = 50;

export function useComposerEditHistory({ surfaces, draft }: {
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
}) {
  const { setComposerPrompt } = surfaces;
  const {
    activeDraftKeyRef, textRef, invocationsRef, pastedBlocksRef, openPastedLabelsRef, nextPasteId,
    getComposerSelection, draftsBySessionRef, setText, setInvocations, setPastedBlocks,
    setOpenPastedLabels, resetPromptHistoryNavigation, setComposerSelection,
  } = draft;

  const editHistoryByDraftRef = useRef<Record<string, ComposerEditHistory>>({});

  const composerEditSnapshot = (
    targetDraftKey: string,
    selection?: RichComposerSelection,
  ): ComposerEditSnapshot => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      return {
        text: textRef.current,
        invocations: invocationsRef.current.map((invocation) => ({ ...invocation, command: { ...invocation.command } })),
        pastedBlocks: [...pastedBlocksRef.current],
        openPastedLabels: [...openPastedLabelsRef.current],
        nextPasteId: nextPasteId.current,
        selection: selection ?? getComposerSelection(),
      };
    }
    const draft = draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft();
    const start = Math.min(selection?.start ?? draft.text.length, draft.text.length);
    return {
      text: draft.text,
      invocations: draft.invocations.map((invocation) => ({ ...invocation, command: { ...invocation.command } })),
      pastedBlocks: [...draft.pastedBlocks],
      openPastedLabels: [...draft.openPastedLabels],
      nextPasteId: draft.nextPasteId,
      selection: {
        start,
        end: Math.min(selection?.end ?? start, draft.text.length),
        afterInvocationId: selection?.afterInvocationId,
      },
    };
  };

  const composerEditStateMatches = (left: ComposerEditSnapshot, right: ComposerEditSnapshot): boolean =>
    left.text === right.text
    && left.nextPasteId === right.nextPasteId
    && JSON.stringify(left.invocations) === JSON.stringify(right.invocations)
    && JSON.stringify(left.pastedBlocks) === JSON.stringify(right.pastedBlocks);

  const editHistoryForDraft = (targetDraftKey: string): ComposerEditHistory => {
    const existing = editHistoryByDraftRef.current[targetDraftKey];
    if (existing) return existing;
    const created: ComposerEditHistory = {
      undo: [],
      redo: [],
      undoNativeBarrier: false,
      redoNativeBarrier: false,
    };
    editHistoryByDraftRef.current[targetDraftKey] = created;
    return created;
  };

  const clearComposerEditHistory = (targetDraftKey: string) => {
    delete editHistoryByDraftRef.current[targetDraftKey];
  };

  const syncComposerNativeHistory = (targetDraftKey: string, inputType?: string) => {
    const history = editHistoryByDraftRef.current[targetDraftKey];
    if (!history) return;
    const current = composerEditSnapshot(targetDraftKey);
    const undoTransaction = history.undo[history.undo.length - 1];
    const redoTransaction = history.redo[history.redo.length - 1];

    if (inputType === "historyUndo") {
      history.undoNativeBarrier = Boolean(
        undoTransaction && !composerEditStateMatches(current, undoTransaction.after),
      );
      // The browser has just created at least one native redo unit. Keep it
      // ahead of any older custom redo transaction until historyRedo reaches
      // that transaction's boundary again.
      history.redoNativeBarrier = history.undo.length > 0 || history.redo.length > 0;
      return;
    }

    if (inputType === "historyRedo") {
      history.undoNativeBarrier = Boolean(
        undoTransaction && !composerEditStateMatches(current, undoTransaction.after),
      );
      if (redoTransaction) {
        history.redoNativeBarrier = !composerEditStateMatches(current, redoTransaction.before);
      } else if (undoTransaction) {
        history.redoNativeBarrier = !composerEditStateMatches(current, undoTransaction.after);
      } else {
        history.redoNativeBarrier = false;
      }
      return;
    }

    // A new browser edit sits above the latest custom transaction even when
    // its net text later returns to the same value (type then Backspace).
    history.undoNativeBarrier = history.undo.length > 0;
    history.redo = [];
    history.redoNativeBarrier = false;
  };

  const recordComposerEdit = (
    targetDraftKey: string,
    before: ComposerEditSnapshot,
    after: ComposerEditSnapshot,
  ) => {
    if (composerEditStateMatches(before, after)) return;
    const history = editHistoryForDraft(targetDraftKey);
    const previous = history.undo[history.undo.length - 1];
    const nativeBarrierBefore = Boolean(
      previous
      && (
        history.undoNativeBarrier
        || !composerEditStateMatches(before, previous.after)
      ),
    );
    history.undo.push({
      before,
      after,
      nativeBarrierBefore,
      nativeBarrierAfter: false,
    });
    if (history.undo.length > MAX_COMPOSER_EDIT_HISTORY) history.undo.shift();
    history.redo = [];
    history.undoNativeBarrier = false;
    history.redoNativeBarrier = false;
  };

  const restoreComposerEdit = (targetDraftKey: string, snapshot: ComposerEditSnapshot) => {
    const invocations = snapshot.invocations.map((invocation) => ({ ...invocation, command: { ...invocation.command } }));
    const pastedBlocks = [...snapshot.pastedBlocks];
    const openPastedLabels = [...snapshot.openPastedLabels];
    if (targetDraftKey !== activeDraftKeyRef.current) {
      const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
      draft.text = snapshot.text;
      draft.invocations = invocations;
      draft.pastedBlocks = pastedBlocks;
      draft.openPastedLabels = openPastedLabels;
      draft.nextPasteId = snapshot.nextPasteId;
      draftsBySessionRef.current[targetDraftKey] = draft;
      return;
    }
    textRef.current = snapshot.text;
    invocationsRef.current = invocations;
    pastedBlocksRef.current = pastedBlocks;
    openPastedLabelsRef.current = openPastedLabels;
    nextPasteId.current = snapshot.nextPasteId;
    setText(snapshot.text);
    setInvocations(invocations);
    setPastedBlocks(pastedBlocks);
    setOpenPastedLabels(openPastedLabels);
    setComposerPrompt(null);
    resetPromptHistoryNavigation();
    setComposerSelection(
      snapshot.selection.start,
      snapshot.selection.end,
      snapshot.selection.afterInvocationId,
    );
  };

  const canUndoComposerEdit = (targetDraftKey: string): boolean => {
    const history = editHistoryByDraftRef.current[targetDraftKey];
    if (!history || history.undoNativeBarrier) return false;
    const transaction = history.undo[history.undo.length - 1];
    return Boolean(
      transaction
      && composerEditStateMatches(composerEditSnapshot(targetDraftKey), transaction.after),
    );
  };

  const undoComposerEdit = (targetDraftKey: string): boolean => {
    const history = editHistoryByDraftRef.current[targetDraftKey];
    if (!history || !canUndoComposerEdit(targetDraftKey)) return false;
    const transaction = history.undo.pop();
    if (!transaction) return false;
    transaction.nativeBarrierAfter = history.redoNativeBarrier;
    history.redo.push(transaction);
    restoreComposerEdit(targetDraftKey, transaction.before);
    const previous = history.undo[history.undo.length - 1];
    history.undoNativeBarrier = Boolean(previous && transaction.nativeBarrierBefore);
    history.redoNativeBarrier = false;
    return true;
  };

  const canRedoComposerEdit = (targetDraftKey: string): boolean => {
    const history = editHistoryByDraftRef.current[targetDraftKey];
    if (!history || history.redoNativeBarrier) return false;
    const transaction = history.redo[history.redo.length - 1];
    return Boolean(
      transaction
      && composerEditStateMatches(composerEditSnapshot(targetDraftKey), transaction.before),
    );
  };

  const redoComposerEdit = (targetDraftKey: string): boolean => {
    const history = editHistoryByDraftRef.current[targetDraftKey];
    if (!history || !canRedoComposerEdit(targetDraftKey)) return false;
    const transaction = history.redo.pop();
    if (!transaction) return false;
    history.undo.push(transaction);
    restoreComposerEdit(targetDraftKey, transaction.after);
    history.undoNativeBarrier = false;
    const next = history.redo[history.redo.length - 1];
    history.redoNativeBarrier = transaction.nativeBarrierAfter
      || Boolean(next && next.nativeBarrierBefore);
    return true;
  };

  const setTextCaretEnd = (next: string, trackEdit = true) => {
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = trackEdit ? composerEditSnapshot(targetDraftKey) : null;
    textRef.current = next;
    setText(next);
    setComposerSelection(next.length);
    if (beforeEdit) {
      recordComposerEdit(
        targetDraftKey,
        beforeEdit,
        composerEditSnapshot(targetDraftKey, { start: next.length, end: next.length }),
      );
    }
  };

  const setTextForDraft = (targetDraftKey: string, next: string) => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      setTextCaretEnd(next);
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    draft.text = next;
    draftsBySessionRef.current[targetDraftKey] = draft;
  };

  return {
    composerEditSnapshot, recordComposerEdit, clearComposerEditHistory, setTextCaretEnd, setTextForDraft,
    editHistoryForDraft, composerEditStateMatches, undoComposerEdit, redoComposerEdit, canUndoComposerEdit,
    canRedoComposerEdit, syncComposerNativeHistory,
  };
}

export type ComposerEditHistoryState = ReturnType<typeof useComposerEditHistory>;
