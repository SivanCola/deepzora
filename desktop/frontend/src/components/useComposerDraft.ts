import type {
  PersistentComposerDraft, PersistentComposerTarget, PastedBlock,
} from "../lib/composerDraftTypes";
import { useState, useRef, useLayoutEffect, useEffect, type MouseEvent as ReactMouseEvent } from "react";
import type { ComposerDraft, AttachmentDedupKey } from "./composerTypes";
import { DedupIndex } from "../lib/attachDedup";
import {
  type RichComposerSelection, type RichSlashQuery, type RichComposerInputHandle, slashQueryAt,
} from "./RichComposerInput";
import type { PendingGuidance } from "../lib/pendingGuidance";
import type { PromptHistoryEntry } from "../lib/types";
import { cacheGeneration, loadOlder } from "../lib/composerHistory";
import { cloneComposerDraft, composerDraftFingerprint, persistentComposerDraft, emptyComposerDraft, persistentSnapshot } from "./composerDraftState";
import type { ModelApplicationDetails } from "../lib/modelApplication";
import { useComposerImeGuard } from "../lib/useComposerImeGuard";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";

export const PROMPT_HISTORY_PREFETCH_REMAINING = 3;

// Resolve functional updates synchronously, outside React's deferred updater.
// The store receives only the field changed by the event, never an old snapshot.
function useComposerField<K extends keyof PersistentComposerDraft>(key: K, initial: PersistentComposerDraft[K], owner: { current: PersistentComposerTarget | undefined }, restoring: { current: boolean }) {
  const [value, setValue] = useState(initial);
  const latest = useRef(initial);
  const set = (update: PersistentComposerDraft[K] | ((previous: PersistentComposerDraft[K]) => PersistentComposerDraft[K])) => {
    const target = owner.current;
    if (!restoring.current && target?.canEdit && !target.canEdit(target.draftId, target.generation)) return;
    const next = typeof update === "function" ? update(latest.current) : update;
    latest.current = next;
    setValue(next);
    if (!restoring.current && target) {
      if (target.onPatch) target.onPatch(target.draftId, target.generation, { [key]: next });
      else {
        const content = { ...target.initial, [key]: next };
        owner.current = { ...target, initial: content };
        target.onChange(target.draftId, target.generation, content);
      }
    }
  };
  return [value, set] as const;
}

function attachmentDedupFromKeys(keys: Record<string, AttachmentDedupKey>): DedupIndex {
  const index = new DedupIndex();
  for (const key of Object.values(keys)) {
    index.add(key.hash, key.source);
  }
  return index;
}

export function useComposerDraft({ session, surfaces }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
}) {
  const { persistentDraft, draftKey, running, bridgeTarget, disabled, readOnly } = session;
  const {
    setComposerPrompt, setReferencePicker, setContentMenuOpen, setPastChatQuery, setActive,
    setInputMenuPoint, setDragOver, setImageViewer, setIntentMenuOpen, setIntentMenuClosing,
  } = surfaces;

  const persistentOwner = useRef(persistentDraft);
  persistentOwner.current = persistentDraft;
  const restoringContent = useRef(false);
  const [text, setText] = useComposerField("text", "", persistentOwner, restoringContent);
  const [attachments, setAttachments] = useComposerField("attachments", [], persistentOwner, restoringContent);

  const [workspaceRefs, setWorkspaceRefs] = useComposerField("workspaceRefs", [], persistentOwner, restoringContent);
  const [invocations, setInvocations] = useComposerField("invocations", [], persistentOwner, restoringContent);
  const [plainSelection, setPlainSelection] = useState<RichComposerSelection>({ start: 0, end: 0 });
  const [richSelection, setRichSelection] = useState<RichComposerSelection>({ start: 0, end: 0 });
  const [richSlashQuery, setRichSlashQuery] = useState<RichSlashQuery | null>(null);
  const [pastedBlocks, setPastedBlocks] = useComposerField("pastedBlocks", [], persistentOwner, restoringContent);
  const [openPastedLabels, setOpenPastedLabels] = useComposerField("openPastedLabels", [], persistentOwner, restoringContent);
  const [pendingPaste, setPendingPaste] = useState(0);
  const pendingPasteRef = useRef(0);
  const pastedBlocksRef = useRef<PastedBlock[]>([]);
  const nextPasteId = useRef(1);
  const nextInvocationId = useRef(1);

  const [sessionRefs, setSessionRefs] = useComposerField("sessionRefs", [], persistentOwner, restoringContent);
  const [selectedTextRefs, setSelectedTextRefs] = useComposerField("selectedTextRefs", [], persistentOwner, restoringContent);
  const [pendingGuidance, setPendingGuidance] = useState<PendingGuidance[]>([]);
  const [guidanceRetryNonce, setGuidanceRetryNonce] = useState(0);
  const [guidanceDraftKey, setGuidanceDraftKey] = useState(draftKey);
  const pendingGuidanceRef = useRef<PendingGuidance[]>([]);
  const [submission, setSubmission] = useState<false | "message" | "compact">(false);
  const cancelSettlingDraftsRef = useRef(new Set<string>());
  const [, setCancelSettlingRevision] = useState(0);

  // Prompt history navigation (plain ↑/↓)
  // Use refs for values read inside async closures to avoid stale captures
  // on rapid key presses (the React closure trap).
  const historyIndexRef = useRef(-1);
  const historyEntriesRef = useRef<PromptHistoryEntry[]>([]);
  const historyLoadRef = useRef<Promise<void> | null>(null);
  const historyGenerationRef = useRef(cacheGeneration());

  // historyIndex state is written (via setHistoryIndex) for potential future
  // UI feedback (e.g. "3/200" indicator); currently unused in render.
  const [, setHistoryIndex] = useState(-1);
  const savedTextRef = useRef("");
  const taRef = useRef<HTMLTextAreaElement>(null);
  const measureTaRef = useRef<HTMLTextAreaElement>(null);
  const richInputRef = useRef<RichComposerInputHandle>(null);

  const pendingNativeInputTypeRef = useRef<string | undefined>(undefined);

  const wasRunningByDraftRef = useRef<Record<string, boolean>>({ [draftKey]: running });
  const lastSelectionRef = useRef({ start: 0, end: 0 });

  const submittingRef = useRef<false | "message" | "compact">(false);

  const attachmentDedupRef = useRef(new DedupIndex());
  const attachmentDedupKeysRef = useRef<Record<string, AttachmentDedupKey>>({});
  const draftsBySessionRef = useRef<Record<string, ComposerDraft>>(
    persistentDraft ? { [draftKey]: persistentComposerDraft(persistentDraft.initial) } : {},
  );
  const persistentTargetsByDraftRef = useRef<Record<string, PersistentComposerTarget | undefined>>({});
  const bridgeTargetsByDraftRef = useRef<Record<string, typeof bridgeTarget>>({});
  persistentTargetsByDraftRef.current[draftKey] = persistentDraft;
  bridgeTargetsByDraftRef.current[draftKey] = bridgeTarget;
  const activeDraftKeyRef = useRef(draftKey);
  const [remoteApplication, setRemoteApplication] = useState<{key:string; text:string; details:ModelApplicationDetails}|undefined>();
  const draftActivationEpochRef = useRef(0);
  const textRef = useRef(text);
  const invocationsRef = useRef(invocations);
  const attachmentsRef = useRef(attachments);
  const workspaceRefsRef = useRef(workspaceRefs);
  const openPastedLabelsRef = useRef(openPastedLabels);
  const sessionRefsRef = useRef(sessionRefs);
  const selectedTextRefsRef = useRef(selectedTextRefs);

  // Plain-textarea IME freeze: while a composition is active the textarea
  // renders uncontrolled so no re-render can cancel it (#8593/#8409); the
  // hook owns the composition lifecycle, resync, and force-sync semantics.
  const { composingRef, lastCompositionEndAt, trackImeInputChange } = useComposerImeGuard({
    taRef,
    text,
    invocationCount: invocations.length,
    textRef,
    lastSelectionRef,
    setText,
    setPlainSelection,
  });
  textRef.current = text;
  invocationsRef.current = invocations;
  attachmentsRef.current = attachments;
  workspaceRefsRef.current = workspaceRefs;
  pastedBlocksRef.current = pastedBlocks;
  openPastedLabelsRef.current = openPastedLabels;
  sessionRefsRef.current = sessionRefs;
  selectedTextRefsRef.current = selectedTextRefs;
  pendingGuidanceRef.current = pendingGuidance;
  pendingPasteRef.current = pendingPaste;
  submittingRef.current = submission;

  const snapshotComposerDraft = (): ComposerDraft => ({
    text: textRef.current,
    invocations: invocationsRef.current.map((invocation) => ({ ...invocation, command: { ...invocation.command } })),
    attachments: [...attachmentsRef.current],
    workspaceRefs: [...workspaceRefsRef.current],
    pastedBlocks: [...pastedBlocksRef.current],
    openPastedLabels: [...openPastedLabelsRef.current],
    sessionRefs: [...sessionRefsRef.current],
    selectedTextRefs: selectedTextRefsRef.current.map((reference) => ({ ...reference })),
    attachmentDedupKeys: { ...attachmentDedupKeysRef.current },
    nextPasteId: nextPasteId.current,
    historyIndex: historyIndexRef.current,
    savedText: savedTextRef.current,
    pendingGuidance: pendingGuidanceRef.current.map((item) => ({ ...item })),
    pendingPaste: pendingPasteRef.current,
    submitting: submittingRef.current,
  });

  const restoreComposerDraft = (draft: ComposerDraft) => {
    restoringContent.current = true;
    const next = cloneComposerDraft(draft);
    textRef.current = next.text;
    invocationsRef.current = next.invocations;
    attachmentsRef.current = next.attachments;
    workspaceRefsRef.current = next.workspaceRefs;
    openPastedLabelsRef.current = next.openPastedLabels;
    sessionRefsRef.current = next.sessionRefs;
    selectedTextRefsRef.current = next.selectedTextRefs;
    setText(next.text);
    setInvocations(next.invocations);
    setAttachments(next.attachments);
    setWorkspaceRefs(next.workspaceRefs);
    pastedBlocksRef.current = next.pastedBlocks;
    setPastedBlocks(next.pastedBlocks);
    setOpenPastedLabels(next.openPastedLabels);
    setSessionRefs(next.sessionRefs);
    setSelectedTextRefs(next.selectedTextRefs);
    restoringContent.current = false;
    attachmentDedupKeysRef.current = next.attachmentDedupKeys;
    attachmentDedupRef.current = attachmentDedupFromKeys(next.attachmentDedupKeys);
    nextPasteId.current = next.nextPasteId;
    historyIndexRef.current = next.historyIndex;
    savedTextRef.current = next.savedText;
    pendingGuidanceRef.current = next.pendingGuidance;
    pendingPasteRef.current = next.pendingPaste;
    submittingRef.current = next.submitting;
    setPendingGuidance(next.pendingGuidance);
    setPendingPaste(next.pendingPaste);
    setSubmission(next.submitting);
    setHistoryIndex(next.historyIndex);
    const restoredSelection = { start: next.text.length, end: next.text.length };
    lastSelectionRef.current = restoredSelection;
    setPlainSelection(restoredSelection);
    setRichSelection(restoredSelection);
    setRichSlashQuery(
      next.invocations.length > 0
        ? slashQueryAt(next.text, restoredSelection)
        : null,
    );
    setComposerPrompt(null);
    setReferencePicker(null);
    setContentMenuOpen(false);
    setPastChatQuery("");
    setActive(0);
    setInputMenuPoint(null);
    setDragOver(false);
    setImageViewer((current) => current.open ? { ...current, open: false } : current);
    setIntentMenuOpen(false);
    setIntentMenuClosing(false);
  };

  const updatePendingGuidanceForDraft = (
    targetDraftKey: string,
    update: (items: PendingGuidance[]) => PendingGuidance[],
  ) => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      const next = update(pendingGuidanceRef.current);
      pendingGuidanceRef.current = next;
      setPendingGuidance(next);
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    draft.pendingGuidance = update(draft.pendingGuidance);
    draftsBySessionRef.current[targetDraftKey] = draft;
  };

  const updatePendingPasteForDraft = (targetDraftKey: string, delta: number) => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      const next = Math.max(0, pendingPasteRef.current + delta);
      pendingPasteRef.current = next;
      setPendingPaste(next);
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    draft.pendingPaste = Math.max(0, draft.pendingPaste + delta);
    draftsBySessionRef.current[targetDraftKey] = draft;
  };

  const updateSubmittingForDraft = (targetDraftKey: string, next: boolean, kind: "message" | "compact" = "message") => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      submittingRef.current = next ? kind : false;
      setSubmission(next ? kind : false);
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    draft.submitting = next ? kind : false;
    draftsBySessionRef.current[targetDraftKey] = draft;
  };

  const draftIsSubmitting = (targetDraftKey: string): boolean =>
    targetDraftKey === activeDraftKeyRef.current
      ? Boolean(submittingRef.current)
      : Boolean(draftsBySessionRef.current[targetDraftKey]?.submitting);

  const draftHasPendingPaste = (targetDraftKey: string): boolean =>
    targetDraftKey === activeDraftKeyRef.current
      ? pendingPasteRef.current > 0
      : (draftsBySessionRef.current[targetDraftKey]?.pendingPaste ?? 0) > 0;

  useLayoutEffect(() => {
    const previousKey = activeDraftKeyRef.current;
    if (previousKey === draftKey) return;
    draftsBySessionRef.current[previousKey] = snapshotComposerDraft();
    draftActivationEpochRef.current += 1;
    activeDraftKeyRef.current = draftKey;
    setGuidanceDraftKey(draftKey);
    restoreComposerDraft(draftsBySessionRef.current[draftKey] ?? emptyComposerDraft());
  }, [draftKey]);

  const loadedPersistentDraftIdentityRef = useRef<string | null>(null);
  const persistedSnapshotByDraftRef = useRef<Record<string, string>>({});
  useLayoutEffect(() => {
    if (!persistentDraft) return;
    const identity = `${draftKey}:${persistentDraft.draftId}:${persistentDraft.generation}`;
    if (loadedPersistentDraftIdentityRef.current === identity) {
      // The external store may add a background attachment or regenerated
      // preview. Project fields without resetting cursor/menu/IME state.
      if (!persistentDraft.onPatch || JSON.stringify(persistentSnapshot(snapshotComposerDraft())) === JSON.stringify(persistentDraft.initial)) return;
      const content = persistentDraft.initial;
      restoringContent.current = true;
      textRef.current = content.text; setText(content.text);
      invocationsRef.current = content.invocations; setInvocations(content.invocations);
      attachmentsRef.current = content.attachments; setAttachments(content.attachments);
      workspaceRefsRef.current = content.workspaceRefs; setWorkspaceRefs(content.workspaceRefs);
      pastedBlocksRef.current = content.pastedBlocks; setPastedBlocks(content.pastedBlocks);
      openPastedLabelsRef.current = content.openPastedLabels; setOpenPastedLabels(content.openPastedLabels);
      sessionRefsRef.current = content.sessionRefs; setSessionRefs(content.sessionRefs);
      selectedTextRefsRef.current = content.selectedTextRefs; setSelectedTextRefs(content.selectedTextRefs);
      restoringContent.current = false;
      return;
    }
    loadedPersistentDraftIdentityRef.current = identity;
    const next = persistentComposerDraft(persistentDraft.initial);
    draftsBySessionRef.current[draftKey] = next;
    persistedSnapshotByDraftRef.current[draftKey] = JSON.stringify(persistentSnapshot(next));
    restoreComposerDraft(next);
  }, [draftKey, persistentDraft?.draftId, persistentDraft?.generation, persistentDraft?.initial]);

  const persistentSnapshotForDraft = (targetDraftKey: string): PersistentComposerDraft => (
    targetDraftKey === activeDraftKeyRef.current
      ? persistentSnapshot(snapshotComposerDraft())
      : persistentSnapshot(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft())
  );

  const publishPersistentDraft = (targetDraftKey: string) => {
    const target = persistentTargetsByDraftRef.current[targetDraftKey];
    if (!target || target.onPatch) return;
    const snapshot = persistentSnapshotForDraft(targetDraftKey);
    const serialized = JSON.stringify(snapshot);
    if (persistedSnapshotByDraftRef.current[targetDraftKey] === serialized) return;
    persistedSnapshotByDraftRef.current[targetDraftKey] = serialized;
    target.onChange(target.draftId, target.generation, snapshot);
  };

  const trackPersistentTask = <T,>(targetDraftKey: string, promise: Promise<T>): Promise<T> => {
    const target = persistentTargetsByDraftRef.current[targetDraftKey];
    return target?.trackTask ? target.trackTask(target.draftId, target.generation, promise) : promise;
  };

  useEffect(() => {
    return () => {
      draftsBySessionRef.current[activeDraftKeyRef.current] = snapshotComposerDraft();
    };
  }, []);

  useEffect(() => {
    const wasRunning = wasRunningByDraftRef.current[draftKey] ?? running;
    if (wasRunning && !running) {
      if (text.trim() === "") {
        pastedBlocksRef.current = [];
        setPastedBlocks([]);
        setOpenPastedLabels([]);
      }
    }
    wasRunningByDraftRef.current[draftKey] = running;
  }, [draftKey, running, text]);

  const resetPromptHistoryNavigation = () => {
    if (historyIndexRef.current === -1) return;
    historyIndexRef.current = -1;
    setHistoryIndex(-1);
  };

  const syncPromptHistoryGeneration = () => {
    const nextGeneration = cacheGeneration();
    if (historyGenerationRef.current === nextGeneration) return;
    historyGenerationRef.current = nextGeneration;
    historyEntriesRef.current = [];
    historyLoadRef.current = null;
    historyIndexRef.current = -1;
    setHistoryIndex(-1);
  };

  const ensurePromptHistoryIndex = async (index: number): Promise<boolean> => {
    if (index < historyEntriesRef.current.length) return true;
    if (historyLoadRef.current) await historyLoadRef.current;
    while (index >= historyEntriesRef.current.length) {
      let loaded = 0;
      const task = loadOlder().then((entries) => {
        loaded = entries.length;
        if (loaded > 0) {
          historyEntriesRef.current = historyEntriesRef.current.concat(entries);
        }
      });
      historyLoadRef.current = task;
      await task;
      historyLoadRef.current = null;
      if (loaded === 0) return index < historyEntriesRef.current.length;
    }
    return true;
  };

  const prefetchPromptHistoryTail = () => {
    if (historyLoadRef.current) return;
    void ensurePromptHistoryIndex(historyEntriesRef.current.length);
  };

  const focusComposerInput = () => {
    if (invocationsRef.current.length > 0) richInputRef.current?.focus();
    else taRef.current?.focus();
  };

  const requestActiveDraftFrame = (callback: () => void) => {
    const activationEpoch = draftActivationEpochRef.current;
    requestAnimationFrame(() => {
      if (draftActivationEpochRef.current !== activationEpoch) return;
      callback();
    });
  };

  const getComposerSelection = () => {
    if (invocationsRef.current.length > 0) return richInputRef.current?.getSelection() ?? richSelection;
    const ta = taRef.current;
    const start = ta?.selectionStart ?? textRef.current.length;
    const end = ta?.selectionEnd ?? start;
    return { start: Math.min(start, end), end: Math.max(start, end) };
  };

  const setComposerSelection = (start: number, end = start, afterInvocationId?: string) => {
    const nextSelection = { start, end, afterInvocationId };
    lastSelectionRef.current = { start, end };
    if (invocationsRef.current.length === 0) setPlainSelection(nextSelection);
    requestActiveDraftFrame(() => {
      if (invocationsRef.current.length > 0) {
        richInputRef.current?.setSelectionRange(start, end, afterInvocationId);
        return;
      }
      const ta = taRef.current;
      if (!ta) return;
      ta.focus();
      ta.setSelectionRange(start, end);
    });
  };

  const focusComposerFromContentBlank = (event: ReactMouseEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget || disabled || readOnly) return;
    event.preventDefault();
    setComposerSelection(textRef.current.length);
  };

  const rememberCaret = () => {
    if (invocationsRef.current.length > 0) {
      const selection = richInputRef.current?.getSelection();
      if (selection) lastSelectionRef.current = { start: selection.start, end: selection.end };
      return;
    }
    const ta = taRef.current;
    if (!ta) return;
    const nextSelection = { start: ta.selectionStart ?? text.length, end: ta.selectionEnd ?? text.length };
    lastSelectionRef.current = nextSelection;
    setPlainSelection(nextSelection);
  };

  const clearAttachments = () => {
    attachmentsRef.current = [];
    setAttachments([]);
    attachmentDedupRef.current.clear();
    attachmentDedupKeysRef.current = {};
  };

  const resetSubmittedContent = (targetDraftKey: string) => {
    if (targetDraftKey === activeDraftKeyRef.current) {
      textRef.current = "";
      setText("");
      invocationsRef.current = [];
      setInvocations([]);
      setRichSlashQuery(null);
      historyIndexRef.current = -1;
      setHistoryIndex(-1);
      clearAttachments();
      workspaceRefsRef.current = [];
      setWorkspaceRefs([]);
      sessionRefsRef.current = [];
      setSessionRefs([]);
      selectedTextRefsRef.current = [];
      setSelectedTextRefs([]);
      pastedBlocksRef.current = [];
      setPastedBlocks([]);
      openPastedLabelsRef.current = [];
      setOpenPastedLabels([]);
      savedTextRef.current = "";
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    draft.text = "";
    draft.invocations = [];
    draft.attachments = [];
    draft.workspaceRefs = [];
    draft.pastedBlocks = [];
    draft.openPastedLabels = [];
    draft.sessionRefs = [];
    draft.selectedTextRefs = [];
    draft.attachmentDedupKeys = {};
    draft.historyIndex = -1;
    draft.savedText = "";
    draftsBySessionRef.current[targetDraftKey] = draft;
  };

  const followupDraftFingerprint = (key: string): string => composerDraftFingerprint(
    key === activeDraftKeyRef.current ? snapshotComposerDraft() : draftsBySessionRef.current[key] ?? emptyComposerDraft(),
  );

  return {
    clearAttachments, resetSubmittedContent, followupDraftFingerprint,
    activeDraftKeyRef, textRef, invocationsRef, pastedBlocksRef, openPastedLabelsRef, nextPasteId,
    getComposerSelection, draftsBySessionRef, setText, setInvocations, setPastedBlocks,
    setOpenPastedLabels, resetPromptHistoryNavigation, setComposerSelection, updatePendingGuidanceForDraft,
    setGuidanceRetryNonce, guidanceDraftKey, guidanceRetryNonce, text, plainSelection, invocations,
    richSlashQuery, setWorkspaceRefs, setSessionRefs, selectedTextRefsRef, setSelectedTextRefs,
    workspaceRefsRef, requestActiveDraftFrame, focusComposerInput, attachmentDedupRef,
    attachmentDedupKeysRef, attachmentsRef, setAttachments, publishPersistentDraft, setRichSlashQuery,
    historyIndexRef, setHistoryIndex, sessionRefsRef, savedTextRef, snapshotComposerDraft,
    trackPersistentTask, draftIsSubmitting, updateSubmittingForDraft, draftHasPendingPaste,
    setRemoteApplication, persistentTargetsByDraftRef, bridgeTargetsByDraftRef, updatePendingPasteForDraft,
    rememberCaret, cancelSettlingDraftsRef, setCancelSettlingRevision, richInputRef, nextInvocationId,
    pastedBlocks, measureTaRef, composingRef, lastCompositionEndAt, syncPromptHistoryGeneration,
    historyEntriesRef, ensurePromptHistoryIndex, prefetchPromptHistoryTail, submission, attachments,
    workspaceRefs, pendingPaste, remoteApplication, taRef, pendingGuidance, sessionRefs, selectedTextRefs,
    openPastedLabels, focusComposerFromContentBlank, lastSelectionRef, setRichSelection,
    pendingNativeInputTypeRef, trackImeInputChange, setPlainSelection,
  };
}

export type ComposerDraftState = ReturnType<typeof useComposerDraft>;
