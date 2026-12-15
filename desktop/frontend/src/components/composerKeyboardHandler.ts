import type { KeyboardEvent } from "react";
import {
  isImeKeyEvent, isFnKeyEvent, promptHistoryDirectionFromEvent, canUsePromptHistory, composerEnterAction,
  composerEscapeAction,
} from "../lib/composerKeyboard";
import { isPasteShortcut } from "../lib/composerClipboard";
import {
  PROMPT_HISTORY_PREFETCH_REMAINING, type ComposerDraftState,
} from "./useComposerDraft";
import { cloneComposerDraft, emptyComposerDraft } from "./composerDraftState";
import { matchesShortcut } from "../lib/keyboardShortcuts";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";
import type { ComposerInboxState } from "./useComposerInbox";
import type { ComposerCommandsState } from "./useComposerCommands";
import type { ComposerAttachmentsState } from "./useComposerAttachments";
import type { ComposerTextState } from "./useComposerText";
import type { ComposerSubmissionState } from "./useComposerSubmission";
import type { ComposerClipboardState } from "./useComposerClipboard";
import type { ComposerReferencesState } from "./useComposerReferences";

export function createComposerKeyboardHandler({
  session, surfaces, draft, edits, inbox, slashMenu, fileHandlers, textEdits, sendActions, clipboard,
  picker,
}: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
  inbox: ComposerInboxState;
  slashMenu: ComposerCommandsState;
  fileHandlers: ComposerAttachmentsState;
  textEdits: ComposerTextState;
  sendActions: ComposerSubmissionState;
  clipboard: ComposerClipboardState;
  picker: ComposerReferencesState;
}) {
  const { onCycleMode, shortcutPlatform, running } = session;
  const { setActive, setDismissed } = surfaces;
  const {
    composingRef, lastCompositionEndAt, activeDraftKeyRef, persistentTargetsByDraftRef,
    trackPersistentTask, syncPromptHistoryGeneration, getComposerSelection, textRef, historyIndexRef,
    invocationsRef, setHistoryIndex, savedTextRef, text, historyEntriesRef, ensurePromptHistoryIndex,
    draftsBySessionRef, prefetchPromptHistoryTail,
  } = draft;
  const {
    setTextCaretEnd, composerEditSnapshot, recordComposerEdit, editHistoryForDraft,
    composerEditStateMatches, undoComposerEdit, redoComposerEdit,
  } = edits;
  const { handleCancel } = inbox;
  const { slashSelectableIndices } = slashMenu;
  const { attachNativeClipboardImage } = fileHandlers;
  const { insertNewlineAtCaret } = textEdits;
  const { submit } = sendActions;
  const {
    clearNativeClipboardPasteTimer, nativeClipboardPasteCompletionRef, nativeClipboardPasteTimerRef,
  } = clipboard;
  const { menuMode, referenceOpen, handleReferenceNavigation, count, pickActive } = picker;

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement | HTMLDivElement>) => {
    const composing = isImeKeyEvent(e.nativeEvent, composingRef.current, lastCompositionEndAt.current);
    const native = e.nativeEvent as globalThis.KeyboardEvent & {
      keyCode?: number;
      which?: number;
      code?: string;
    };
    const fnKey = isFnKeyEvent(native);
    const historyDirection = promptHistoryDirectionFromEvent({
      key: e.key,
      code: native.code,
      keyCode: native.keyCode,
      which: native.which,
    });

    if (e.key === "Enter" && composing) return;
    if (fnKey) return;

    if (isPasteShortcut(e) && !composing) {
      clearNativeClipboardPasteTimer();
      const sourceDraftKey = activeDraftKeyRef.current;
      const owner = persistentTargetsByDraftRef.current[sourceDraftKey];
      if (owner?.canEdit && !owner.canEdit(owner.draftId, owner.generation)) { e.preventDefault(); return; }
      let settle!: () => void;
      const task = new Promise<void>(resolve => { settle = resolve; });
      nativeClipboardPasteCompletionRef.current = settle;
      void trackPersistentTask(sourceDraftKey, task);
      nativeClipboardPasteTimerRef.current = window.setTimeout(() => {
        nativeClipboardPasteTimerRef.current = null;
        nativeClipboardPasteCompletionRef.current = null;
        void attachNativeClipboardImage(false, sourceDraftKey, owner).finally(settle);
      }, 160);
    }

    // Shift+Tab toggles plan mode only. Tool access is deliberately changed via
    // the access menu so keyboard cycling never crosses a permission boundary.
    if (e.key === "Tab" && e.shiftKey && !composing) {
      e.preventDefault();
      onCycleMode();
      return;
    }

    syncPromptHistoryGeneration();

    const inputSelection = getComposerSelection();
    const inputValue = textRef.current;

    const canUseCurrentPromptHistory = () => canUsePromptHistory({
      direction: historyDirection,
      menuOpen: Boolean(menuMode),
      composing,
      altKey: e.altKey,
      ctrlKey: e.ctrlKey,
      metaKey: e.metaKey,
      shiftKey: e.shiftKey,
      fnKey,
      value: inputValue,
      selectionStart: inputSelection.start,
      selectionEnd: inputSelection.end,
      historyIndex: historyIndexRef.current,
    }) && invocationsRef.current.length === 0;

    // Prompt history navigation: plain ↑/↓ only. Fn/Page/Home/End are left to
    // the native textarea/OS so macOS dictation and text navigation keep working.

    // When navigating history, any other key (letter, Backspace, etc.) resets
    // back to the saved draft when another key is used.
    if (historyIndexRef.current !== -1 && !canUseCurrentPromptHistory()) {
      historyIndexRef.current = -1;
      setHistoryIndex(-1);
    }

    if (canUseCurrentPromptHistory()) {
      e.preventDefault();
      const sourceDraftKey = activeDraftKeyRef.current;
      void (async () => {
        // Keep the navigation result with the draft where the key was pressed;
        // loading older history may outlive a tab switch.
        if (historyIndexRef.current === -1) {
          savedTextRef.current = text; // save current draft
        }
        const sourceIndex = historyIndexRef.current;
        const target =
          historyDirection === "up"
            ? sourceIndex + 1
            : historyDirection === "down"
              ? sourceIndex - 1
              : sourceIndex;
        if (target >= historyEntriesRef.current.length && !(await ensurePromptHistoryIndex(target))) {
          return;
        }
        const next =
          historyDirection === "up"
            ? Math.min(target, historyEntriesRef.current.length - 1)
            : historyDirection === "down"
              ? Math.max(target, -1)
              : sourceIndex;
        const historyText = next === -1 ? null : historyEntriesRef.current[next]?.text ?? "";
        if (sourceDraftKey === activeDraftKeyRef.current) {
          historyIndexRef.current = next;
          setHistoryIndex(next);
          setTextCaretEnd(historyText ?? savedTextRef.current);
        } else {
          const beforeEdit = composerEditSnapshot(sourceDraftKey);
          const draft = cloneComposerDraft(draftsBySessionRef.current[sourceDraftKey] ?? emptyComposerDraft());
          draft.historyIndex = next;
          draft.text = historyText ?? draft.savedText;
          draftsBySessionRef.current[sourceDraftKey] = draft;
          recordComposerEdit(
            sourceDraftKey,
            beforeEdit,
            composerEditSnapshot(sourceDraftKey, { start: draft.text.length, end: draft.text.length }),
          );
        }
        if (historyDirection === "up" && historyEntriesRef.current.length - 1 - next <= PROMPT_HISTORY_PREFETCH_REMAINING) {
          prefetchPromptHistoryTail();
        }
      })();
      return;
    }

    if (referenceOpen && !composing && handleReferenceNavigation(e)) return;
    if (menuMode && !referenceOpen && !composing) {
      if (e.key === "ArrowDown" && count > 0) {
        e.preventDefault();
        if (menuMode === "slash") {
          if (slashSelectableIndices.length > 0) {
            setActive((current) => {
              const currentPosition = slashSelectableIndices.indexOf(current);
              return slashSelectableIndices[(currentPosition + 1) % slashSelectableIndices.length];
            });
          }
        } else {
          setActive((i) => (i + 1) % count);
        }
        return;
      }
      if (e.key === "ArrowUp" && count > 0) {
        e.preventDefault();
        if (menuMode === "slash") {
          if (slashSelectableIndices.length > 0) {
            setActive((current) => {
              const currentPosition = slashSelectableIndices.indexOf(current);
              const previousPosition = currentPosition < 0 ? 0 : currentPosition - 1;
              return slashSelectableIndices[
                (previousPosition + slashSelectableIndices.length) % slashSelectableIndices.length
              ];
            });
          }
        } else {
          setActive((i) => (i - 1 + count) % count);
        }
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        pickActive();
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        setDismissed(true);
        return;
      }
    }

    // The send chord (default Enter) sends and the newline chord (default
    // Shift+Enter) breaks the line — both configurable in Settings →
    // Shortcuts. The default send layout retains legacy modified-Enter send
    // aliases; explicit custom bindings are exact. `composing` guards IME confirms.
    if (e.key === "Enter" && !composing) {
      const enterAction = composerEnterAction(e.nativeEvent, shortcutPlatform);
      if (enterAction === "newline-insert") {
        e.preventDefault();
        insertNewlineAtCaret();
        return;
      }
      if (enterAction === "send") {
        e.preventDefault();
        submit();
        return;
      }
      if (enterAction !== "newline-native") {
        e.preventDefault();
        return;
      }
      // "newline-native" falls through so the input inserts the break itself.
    }
    // Esc interrupts the in-flight turn (matches the Stop button's hint), and
    // restores the text if the server hadn't replied yet.
    if (composerEscapeAction(e.nativeEvent, running, composing) === "cancel") {
      e.preventDefault();
      void handleCancel();
    }

    // Browser undo owns ordinary DOM edits, while programmatic composer edits
    // live in the per-draft transaction stacks. Native barriers preserve the
    // real ordering even when later browser edits happen to return to the same
    // text (for example type then Backspace).
    const undoShortcut = matchesShortcut(e.nativeEvent, "composer.undo", shortcutPlatform);
    const redoShortcut = matchesShortcut(e.nativeEvent, "composer.redo", shortcutPlatform)
      || (
        shortcutPlatform !== "darwin"
        && e.ctrlKey
        && !e.metaKey
        && !e.altKey
        && !e.shiftKey
        && e.key.toLowerCase() === "y"
      );
    if (!composing && (undoShortcut || redoShortcut)) {
      const targetDraftKey = activeDraftKeyRef.current;
      const history = editHistoryForDraft(targetDraftKey);
      const current = composerEditSnapshot(targetDraftKey);

      if (undoShortcut) {
        const transaction = history.undo[history.undo.length - 1];
        if (history.undoNativeBarrier) return;
        if (!transaction) return;
        if (!composerEditStateMatches(current, transaction.after)) {
          // A programmatic owner changed state without joining either history.
          // Do not let a stale browser entry mutate that unknown boundary.
          e.preventDefault();
          return;
        }
        e.preventDefault();
        undoComposerEdit(targetDraftKey);
        return;
      }

      const transaction = history.redo[history.redo.length - 1];
      if (history.redoNativeBarrier) return;
      if (!transaction) {
        // A custom edit is a new branch and invalidates native redo entries
        // that the browser cannot see. With no custom history, native redo
        // remains fully browser-owned.
        if (history.undo.length > 0) e.preventDefault();
        return;
      }
      if (!composerEditStateMatches(current, transaction.before)) {
        e.preventDefault();
        return;
      }
      e.preventDefault();
      redoComposerEdit(targetDraftKey);
    }
  };

  return onKeyDown;
}
