import type { PastedBlock, PersistentComposerTarget, WorkspaceReference } from "../lib/composerDraftTypes";
import { useRef, useEffect } from "react";
import { insertComposerNewline } from "../lib/composerKeyboard";
import { replaceInvocationTextRange } from "../lib/invocationDisplay";
import { parseWorkspaceReference } from "../lib/workspaceDrag";
import { normalizeSelectedText } from "../lib/selectedTextContext";
import type { ComposerDraftState } from "./useComposerDraft";
import { cloneComposerDraft, emptyComposerDraft } from "./composerDraftState";
import { workspaceReferenceKey, type ComposerAttachmentsState } from "./useComposerAttachments";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";

const LONG_PASTE_MIN_CHARS = 2000;

const LONG_PASTE_MIN_LINES = 20;

export function lineCount(s: string): number {
  if (s === "") return 0;
  return s.split(/\r\n|\r|\n/).length;
}

export function shouldFoldPaste(s: string): boolean {
  return s.length >= LONG_PASTE_MIN_CHARS || lineCount(s) >= LONG_PASTE_MIN_LINES;
}

export function useComposerText({ session, draft, edits, fileHandlers }: {
  session: ComposerSessionState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
  fileHandlers: ComposerAttachmentsState;
}) {
  const { insertRequest, draftKey, selectedTextRequest, showToast, t } = session;
  const {
    clearAttachments, getComposerSelection, activeDraftKeyRef, textRef, invocationsRef, setText, setInvocations,
    setComposerSelection, setWorkspaceRefs, setSessionRefs, selectedTextRefsRef, setSelectedTextRefs,
    pastedBlocksRef, setPastedBlocks, setOpenPastedLabels, requestActiveDraftFrame, focusComposerInput,
    draftsBySessionRef, nextPasteId, publishPersistentDraft, resetPromptHistoryNavigation, pastedBlocks,
    text, openPastedLabelsRef,
  } = draft;
  const { composerEditSnapshot, recordComposerEdit, clearComposerEditHistory, setTextCaretEnd } = edits;
  const { addWorkspaceReference } = fileHandlers;

  const consumedInsertIdByDraftRef = useRef<Record<string, number>>({});
  const consumedSelectedTextIdByDraftRef = useRef<Record<string, number>>({});

  const insertNewlineAtCaret = () => {
    const selection = getComposerSelection();
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(targetDraftKey, selection);
    const updated = insertComposerNewline(textRef.current, invocationsRef.current, selection);
    textRef.current = updated.text;
    invocationsRef.current = updated.invocations;
    setText(updated.text);
    setInvocations(updated.invocations);
    const caret = selection.start + 1;
    setComposerSelection(caret);
    recordComposerEdit(
      targetDraftKey,
      beforeEdit,
      composerEditSnapshot(targetDraftKey, { start: caret, end: caret }),
    );
  };

  const insertTextAtCaret = (snippet: string) => {
    const selection = getComposerSelection();
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(targetDraftKey, selection);
    const start = selection.start;
    const end = selection.end;
    const current = textRef.current;
    const before = current.slice(0, start);
    const after = current.slice(end);
    const leading = before.length === 0 || before.endsWith("\n\n") ? "" : before.endsWith("\n") ? "\n" : "\n\n";
    const body = snippet.trimEnd();
    const trailing = after.length === 0 ? "\n" : after.startsWith("\n") ? "" : "\n\n";
    const inserted = leading + body + trailing;
    const pos = before.length + inserted.length;
    const updated = replaceInvocationTextRange(current, invocationsRef.current, start, end, inserted);
    textRef.current = updated.text;
    invocationsRef.current = updated.invocations;
    setText(updated.text);
    setInvocations(updated.invocations);
    setComposerSelection(pos);
    recordComposerEdit(
      targetDraftKey,
      beforeEdit,
      composerEditSnapshot(targetDraftKey, { start: pos, end: pos }),
    );
  };

  const replaceComposerText = (next: string) => {
    clearComposerEditHistory(activeDraftKeyRef.current);
    clearAttachments();
    setWorkspaceRefs([]);
    setSessionRefs([]);
    selectedTextRefsRef.current = [];
    setSelectedTextRefs([]);
    pastedBlocksRef.current = [];
    setPastedBlocks([]);
    setOpenPastedLabels([]);
    setTextCaretEnd(next, false);
  };

  useEffect(() => {
    if (!insertRequest || insertRequest.id === consumedInsertIdByDraftRef.current[draftKey]) return;
    consumedInsertIdByDraftRef.current[draftKey] = insertRequest.id;
    if (insertRequest.mode === "replace") {
      replaceComposerText(insertRequest.text);
      return;
    }
    if (insertRequest.mode === "prefix") {
      const prefix = `${insertRequest.text.trimEnd()} `;
      const current = textRef.current;
      setTextCaretEnd(current ? prefix + current : prefix);
      return;
    }
    const ref = parseWorkspaceReference(insertRequest.text);
    if (ref) {
      addWorkspaceReference(ref);
      return;
    }
    insertTextAtCaret(insertRequest.text);
  }, [draftKey, insertRequest]);

  useEffect(() => {
    if (!selectedTextRequest || selectedTextRequest.id === consumedSelectedTextIdByDraftRef.current[draftKey]) return;
    consumedSelectedTextIdByDraftRef.current[draftKey] = selectedTextRequest.id;
    const normalized = normalizeSelectedText(selectedTextRequest.text);
    if (!normalized.text) return;
    if (normalized.truncated) showToast(t("composer.selectedTextTruncated"), "warn");
    const path = selectedTextRequest.path;
    const source = selectedTextRequest.source;
    const duplicate = selectedTextRefsRef.current.some(
      (reference) => reference.text === normalized.text
        && (reference.path ?? "") === (path ?? "")
        && (reference.source ?? "") === (source ?? ""),
    );
    if (!duplicate) {
      const next = [
        ...selectedTextRefsRef.current,
        {
          id: `${path ? "code" : source === "terminal" ? "terminal" : "chat"}-selection-${selectedTextRequest.id}`,
          text: normalized.text,
          ...(path ? { path } : {}),
          ...(source ? { source } : {}),
        },
      ];
      selectedTextRefsRef.current = next;
      setSelectedTextRefs(next);
    }
    requestActiveDraftFrame(focusComposerInput);
  }, [draftKey, selectedTextRequest, showToast, t]);

  const getInputSelection = () => {
    const selection = getComposerSelection();
    const start = selection.start;
    const end = selection.end;
    const from = Math.min(start, end);
    const to = Math.max(start, end);
    return {
      from,
      to,
      selected: textRef.current.slice(from, to),
      afterInvocationId: start === end ? selection.afterInvocationId : undefined,
    };
  };

  const focusInputRange = (start: number, end = start, afterInvocationId?: string) => {
    setComposerSelection(start, end, afterInvocationId);
  };

  const replaceInputRange = (
    value: string,
    start: number,
    end: number,
    targetDraftKey = activeDraftKeyRef.current,
    afterInvocationId?: string,
  ) => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      const current = textRef.current;
      const next = replaceInvocationTextRange(
        current,
        invocationsRef.current,
        start,
        end,
        value,
        afterInvocationId,
      );
      textRef.current = next.text;
      invocationsRef.current = next.invocations;
      setText(next.text);
      setInvocations(next.invocations);
      focusInputRange(start + value.length);
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    const next = replaceInvocationTextRange(
      draft.text,
      draft.invocations,
      start,
      end,
      value,
      afterInvocationId,
    );
    draft.text = next.text;
    draft.invocations = next.invocations;
    draftsBySessionRef.current[targetDraftKey] = draft;
  };

  const insertPastedText = (
    pasted: string,
    start: number,
    end: number,
    targetDraftKey = activeDraftKeyRef.current,
    afterInvocationId?: string,
    owner?: PersistentComposerTarget,
  ) => {
    if (owner?.isCurrent && !owner.isCurrent(owner.draftId, owner.generation)) return;
    const normalizedPasted = pasted.replace(/\r\n/g, "\n");
    if (owner?.onPatch) {
      let caret = start;
      owner.onPatch(owner.draftId, owner.generation, (current) => {
        // Clipboard reads may finish after further typing or navigation. Merge
        // into the owner's latest fields; never restore a cached Composer copy.
        const unchanged = current.text === owner.initial.text;
        const from = unchanged ? Math.min(start, current.text.length) : current.text.length;
        const to = unchanged ? Math.min(end, current.text.length) : from;
        let inserted = normalizedPasted;
        let blocks = current.pastedBlocks;
        if (shouldFoldPaste(pasted)) {
          do { inserted = t("composer.pastedLabel", { id: nextPasteId.current++, lines: lineCount(pasted) }); }
          while (blocks.some((block) => block.label === inserted));
          blocks = [...blocks, { label: inserted, text: pasted }];
        }
        const next = replaceInvocationTextRange(current.text, current.invocations, from, to, inserted, unchanged ? afterInvocationId : undefined);
        caret = from + inserted.length;
        return { ...current, text: next.text, invocations: next.invocations, pastedBlocks: blocks };
      });
      if (targetDraftKey === activeDraftKeyRef.current) focusInputRange(caret);
      return;
    }
    const beforeEdit = composerEditSnapshot(targetDraftKey, { start, end, afterInvocationId });
    let caret: number;
    if (targetDraftKey !== activeDraftKeyRef.current) {
      const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
      let inserted: string;
      if (shouldFoldPaste(pasted)) {
        const id = draft.nextPasteId++;
        const lines = lineCount(pasted);
        const label = t("composer.pastedLabel", { id, lines });
        draft.pastedBlocks = [...draft.pastedBlocks, { label, text: pasted }];
        inserted = label;
        caret = start + label.length;
      } else {
        draft.historyIndex = -1;
        inserted = normalizedPasted;
        caret = start + normalizedPasted.length;
      }
      const next = replaceInvocationTextRange(
        draft.text,
        draft.invocations,
        start,
        end,
        inserted,
        afterInvocationId,
      );
      draft.text = next.text;
      draft.invocations = next.invocations;
      draftsBySessionRef.current[targetDraftKey] = draft;
      owner?.onPatch?.(owner.draftId, owner.generation, { text: draft.text, invocations: draft.invocations, pastedBlocks: draft.pastedBlocks });
      recordComposerEdit(targetDraftKey, beforeEdit, composerEditSnapshot(targetDraftKey, { start: caret, end: caret }));
      publishPersistentDraft(targetDraftKey);
      return;
    }

    if (shouldFoldPaste(pasted)) {
      const id = nextPasteId.current++;
      const lines = lineCount(pasted);
      const label = t("composer.pastedLabel", { id, lines });
      const block: PastedBlock = { label, text: pasted };
      const next = replaceInvocationTextRange(
        textRef.current,
        invocationsRef.current,
        start,
        end,
        label,
        afterInvocationId,
      );
      pastedBlocksRef.current = [...pastedBlocksRef.current, block];
      setPastedBlocks((prev) => [...prev, block]);
      textRef.current = next.text;
      invocationsRef.current = next.invocations;
      setText(next.text);
      setInvocations(next.invocations);
      caret = start + label.length;
      focusInputRange(caret);
    } else {
      resetPromptHistoryNavigation();
      const next = replaceInvocationTextRange(
        textRef.current,
        invocationsRef.current,
        start,
        end,
        normalizedPasted,
        afterInvocationId,
      );
      textRef.current = next.text;
      invocationsRef.current = next.invocations;
      setText(next.text);
      setInvocations(next.invocations);
      caret = start + normalizedPasted.length;
      focusInputRange(caret);
    }
    recordComposerEdit(targetDraftKey, beforeEdit, composerEditSnapshot(targetDraftKey, { start: caret, end: caret }));
    queueMicrotask(() => publishPersistentDraft(targetDraftKey));
  };

  const activePastedBlocks = pastedBlocks.filter((block) => text.includes(block.label));
  const shellModeActive = text.trimStart().startsWith("!");

  const removeWorkspaceReference = (target: WorkspaceReference) => {
    const key = workspaceReferenceKey(target);
    setWorkspaceRefs((prev) => prev.filter((ref) => workspaceReferenceKey(ref) !== key));
    requestActiveDraftFrame(focusComposerInput);
  };

  const togglePastedPreview = (label: string) => {
    setOpenPastedLabels((prev) => {
      const next = prev.includes(label) ? prev.filter((x) => x !== label) : [...prev, label];
      openPastedLabelsRef.current = next;
      return next;
    });
  };

  const replacePastedBlockLabel = (block: PastedBlock, replacement: string): number | null => {
    const current = textRef.current;
    const start = current.indexOf(block.label);
    if (start < 0) return null;
    const next = replaceInvocationTextRange(
      current,
      invocationsRef.current,
      start,
      start + block.label.length,
      replacement,
    );
    textRef.current = next.text;
    invocationsRef.current = next.invocations;
    setText(next.text);
    setInvocations(next.invocations);
    setComposerSelection(next.text.length);
    return next.text.length;
  };

  const removePastedBlock = (block: PastedBlock) => {
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(targetDraftKey);
    const nextBlocks = pastedBlocksRef.current.filter((x) => x.label !== block.label);
    const nextOpenLabels = openPastedLabelsRef.current.filter((x) => x !== block.label);
    pastedBlocksRef.current = nextBlocks;
    openPastedLabelsRef.current = nextOpenLabels;
    setPastedBlocks(nextBlocks);
    setOpenPastedLabels(nextOpenLabels);
    const caret = replacePastedBlockLabel(block, "");
    if (caret !== null) {
      recordComposerEdit(
        targetDraftKey,
        beforeEdit,
        composerEditSnapshot(targetDraftKey, { start: caret, end: caret }),
      );
    }
  };

  const expandPastedBlock = (block: PastedBlock) => {
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(targetDraftKey);
    const nextBlocks = pastedBlocksRef.current.filter((x) => x.label !== block.label);
    const nextOpenLabels = openPastedLabelsRef.current.filter((x) => x !== block.label);
    pastedBlocksRef.current = nextBlocks;
    openPastedLabelsRef.current = nextOpenLabels;
    setPastedBlocks(nextBlocks);
    setOpenPastedLabels(nextOpenLabels);
    const caret = replacePastedBlockLabel(block, block.text);
    if (caret !== null) {
      recordComposerEdit(
        targetDraftKey,
        beforeEdit,
        composerEditSnapshot(targetDraftKey, { start: caret, end: caret }),
      );
    }
  };

  return {
    getInputSelection, focusInputRange, replaceInputRange, insertPastedText,
    insertNewlineAtCaret, removeWorkspaceReference, activePastedBlocks, togglePastedPreview,
    expandPastedBlock, removePastedBlock, shellModeActive,
  };
}

export type ComposerTextState = ReturnType<typeof useComposerText>;
