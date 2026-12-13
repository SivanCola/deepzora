import { useRef, useEffect, type ClipboardEvent, type MouseEvent as ReactMouseEvent } from "react";
import { clipboardFiles, clipboardHasImageHint } from "../lib/composerClipboard";
import { shouldFoldPaste, lineCount, type ComposerTextState } from "./useComposerText";
import type { PastedBlock } from "../lib/composerDraftTypes";
import { replaceInvocationTextRange } from "../lib/invocationDisplay";
import { desktopHost } from "../lib/desktopHost";
import { fallbackCopyText } from "../lib/clipboard";
import { contextMenuPointFromEvent, type ContextMenuItem } from "./ContextMenu";
import { formatShortcutCombo } from "../lib/keyboardShortcuts";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";
import type { ComposerAttachmentsState } from "./useComposerAttachments";

export function useComposerClipboard({ session, surfaces, draft, edits, fileHandlers, textEdits }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
  fileHandlers: ComposerAttachmentsState;
  textEdits: ComposerTextState;
}) {
  const { t, shortcutPlatform, undoComboLabel, disabled, redoComboLabel } = session;
  const { setInputMenuPoint } = surfaces;
  const {
    persistentTargetsByDraftRef, activeDraftKeyRef, getComposerSelection, nextPasteId, textRef,
    invocationsRef, pastedBlocksRef, setPastedBlocks, setText, setInvocations, setComposerSelection,
    resetPromptHistoryNavigation, trackPersistentTask, text, rememberCaret,
  } = draft;
  const {
    composerEditSnapshot, recordComposerEdit, canUndoComposerEdit, undoComposerEdit, canRedoComposerEdit,
    redoComposerEdit,
  } = edits;
  const { attachFiles, attachNativeClipboardImage } = fileHandlers;
  const { getInputSelection, focusInputRange, replaceInputRange, insertPastedText } = textEdits;

  const nativeClipboardPasteTimerRef = useRef<number | null>(null);
  const nativeClipboardPasteCompletionRef = useRef<(() => void) | null>(null);

  const clearNativeClipboardPasteTimer = () => {
    if (nativeClipboardPasteTimerRef.current === null) return;
    window.clearTimeout(nativeClipboardPasteTimerRef.current);
    nativeClipboardPasteTimerRef.current = null;
    nativeClipboardPasteCompletionRef.current?.();
    nativeClipboardPasteCompletionRef.current = null;
  };

  useEffect(() => () => clearNativeClipboardPasteTimer(), []);

  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement | HTMLDivElement>) => {
    clearNativeClipboardPasteTimer();
    const owner = persistentTargetsByDraftRef.current[activeDraftKeyRef.current];
    if (owner?.canEdit && !owner.canEdit(owner.draftId, owner.generation)) { e.preventDefault(); return; }
    const files = clipboardFiles(e.clipboardData);
    if (files.length > 0) {
      e.preventDefault();
      attachFiles(files);
      return;
    }

    const pasted = e.clipboardData.getData("text");
    const hasImageHint = clipboardHasImageHint(e.clipboardData);
    if (hasImageHint || pasted === "") {
      e.preventDefault();
      void attachNativeClipboardImage(hasImageHint, activeDraftKeyRef.current);
      return;
    }

    // Always prevent the browser default paste so React's controlled-input
    // reconciliation cannot race with the native DOM update and lose the
    // pasted content (WebView2 / Windows). We insert the text manually below.
    e.preventDefault();
    const selection = getComposerSelection();
    const start = selection.start;
    const end = selection.end;
    const sourceDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(sourceDraftKey, selection);

    // Normalize CRLF from Windows clipboard so caret offsets match the
    // textarea's normalized value. The raw text (with CRLF) is preserved
    // in the PastedBlock for long pastes so block content is lossless.
    const normalizedPasted = pasted.replace(/\r\n/g, "\n");
    let caret: number;

    if (shouldFoldPaste(pasted)) {
      // Long paste: fold into a collapsible block so the composer stays compact.
      const id = nextPasteId.current++;
      const lines = lineCount(pasted);
      const label = t("composer.pastedLabel", { id, lines });
      const block: PastedBlock = { label, text: pasted }; // keep raw text (CRLF preserved)
      const next = replaceInvocationTextRange(
        textRef.current,
        invocationsRef.current,
        start,
        end,
        label,
        selection.afterInvocationId,
      );
      pastedBlocksRef.current = [...pastedBlocksRef.current, block];
      setPastedBlocks((prev) => [...prev, block]);
      textRef.current = next.text;
      invocationsRef.current = next.invocations;
      setText(next.text);
      setInvocations(next.invocations);
      caret = start + label.length;
      setComposerSelection(caret);
    } else {
      // The paste event is intentionally prevented above, so the browser
      // cannot add this edit to its native undo history. Record the complete
      // programmatic edit below while leaving ordinary typing in the native
      // history.
      resetPromptHistoryNavigation();
      const next = replaceInvocationTextRange(
        textRef.current,
        invocationsRef.current,
        start,
        end,
        normalizedPasted,
        selection.afterInvocationId,
      );
      textRef.current = next.text;
      invocationsRef.current = next.invocations;
      setText(next.text);
      setInvocations(next.invocations);
      caret = start + normalizedPasted.length;
      setComposerSelection(caret);
    }
    recordComposerEdit(
      sourceDraftKey,
      beforeEdit,
      composerEditSnapshot(sourceDraftKey, { start: caret, end: caret }),
    );
  };

  const copyComposerSelection = async (cut = false) => {
    const selection = getInputSelection();
    const sourceDraftKey = activeDraftKeyRef.current;
    setInputMenuPoint(null);
    if (!selection.selected) {
      focusInputRange(selection.from, selection.to, selection.afterInvocationId);
      return;
    }
    try {
      await navigator.clipboard.writeText(selection.selected);
    } catch {
      // Fall back to the desktop host clipboard, then execCommand
      try {
        if (await desktopHost().native.clipboardWriteText(selection.selected)) {
          /* ok */
        } else if (!fallbackCopyText(selection.selected)) {
          // Every clipboard path failed. Cutting now would delete text that
          // never reached the clipboard, so keep the draft intact.
          if (sourceDraftKey === activeDraftKeyRef.current) {
            focusInputRange(selection.from, selection.to, selection.afterInvocationId);
          }
          return;
        }
      } catch {
        if (sourceDraftKey === activeDraftKeyRef.current) {
          focusInputRange(selection.from, selection.to, selection.afterInvocationId);
        }
        return;
      }
    }
    if (cut) {
      const beforeEdit = composerEditSnapshot(sourceDraftKey, { start: selection.from, end: selection.to });
      if (sourceDraftKey === activeDraftKeyRef.current) resetPromptHistoryNavigation();
      replaceInputRange("", selection.from, selection.to, sourceDraftKey);
      recordComposerEdit(
        sourceDraftKey,
        beforeEdit,
        composerEditSnapshot(sourceDraftKey, { start: selection.from, end: selection.from }),
      );
    } else if (sourceDraftKey === activeDraftKeyRef.current) {
      focusInputRange(selection.from, selection.to, selection.afterInvocationId);
    }
  };

  const pasteIntoComposer = () => {
    const selection = getInputSelection();
    const sourceDraftKey = activeDraftKeyRef.current;
    const owner = persistentTargetsByDraftRef.current[sourceDraftKey];
    if (owner?.canEdit && !owner.canEdit(owner.draftId, owner.generation)) return Promise.resolve();
    setInputMenuPoint(null);
    return trackPersistentTask(sourceDraftKey, (async () => {

    // Try reading clipboard items for image detection (no event in menu path)
    try {
      const items = await navigator.clipboard.read();
      if (owner?.isCurrent && !owner.isCurrent(owner.draftId, owner.generation)) return;
      if (items.some((item) => item.types.some((t) => t.startsWith("image/")))) {
        void attachNativeClipboardImage(true, sourceDraftKey);
        return;
      }
    } catch {
      /* clipboard.read() not supported or permission denied; fall through */
    }

    if (!navigator.clipboard?.readText) {
      if (sourceDraftKey === activeDraftKeyRef.current) {
        focusInputRange(selection.from, selection.to, selection.afterInvocationId);
      }
      return;
    }
    try {
      const pasted = await navigator.clipboard.readText();
      if (owner?.isCurrent && !owner.isCurrent(owner.draftId, owner.generation)) return;
      if (pasted === "") {
        // Match the keyboard paste handler: an empty text read means "nothing
        // to insert" (empty clipboard, files, or unsupported types) — never
        // replace the current selection with nothing. An image may still be
        // attachable through the native clipboard path.
        if (sourceDraftKey === activeDraftKeyRef.current) {
          focusInputRange(selection.from, selection.to, selection.afterInvocationId);
        }
        void attachNativeClipboardImage(false, sourceDraftKey);
        return;
      }
      insertPastedText(
        pasted,
        selection.from,
        selection.to,
        sourceDraftKey,
        selection.afterInvocationId,
        owner,
      );
    } catch {
      if (sourceDraftKey === activeDraftKeyRef.current) {
        focusInputRange(selection.from, selection.to, selection.afterInvocationId);
      }
    }
    })());
  };

  const selectAllComposerText = () => {
    setInputMenuPoint(null);
    focusInputRange(0, text.length);
  };

  const openInputMenu = (event: ReactMouseEvent<HTMLElement>) => {
    event.preventDefault();
    event.stopPropagation();
    rememberCaret();
    setInputMenuPoint(contextMenuPointFromEvent(event));
  };

  const inputSelection = getInputSelection();
  const hasInputSelection = inputSelection.from !== inputSelection.to;

  // Platform-correct hint: ⌘ on macOS, Ctrl elsewhere — same formatter the
  // shortcut settings UI uses.
  const editMenuShortcut = (key: string) =>
    formatShortcutCombo(
      shortcutPlatform === "darwin" ? { key, meta: true } : { key, ctrl: true },
      shortcutPlatform,
    );
  const inputMenuItems: ContextMenuItem[] = [
    {
      key: "undo",
      label: t("shortcuts.action.composerUndo"),
      shortcut: undoComboLabel,
      disabled: disabled || !canUndoComposerEdit(activeDraftKeyRef.current),
      onSelect: () => {
        setInputMenuPoint(null);
        undoComposerEdit(activeDraftKeyRef.current);
      },
    },
    {
      key: "redo",
      label: t("shortcuts.action.composerRedo"),
      shortcut: redoComboLabel,
      disabled: disabled || !canRedoComposerEdit(activeDraftKeyRef.current),
      onSelect: () => {
        setInputMenuPoint(null);
        redoComposerEdit(activeDraftKeyRef.current);
      },
    },
    {
      type: "separator",
      key: "edit-history-separator",
    },
    {
      key: "cut",
      label: t("common.cut"),
      shortcut: editMenuShortcut("x"),
      disabled: disabled || !hasInputSelection,
      onSelect: () => void copyComposerSelection(true),
    },
    {
      key: "copy",
      label: t("common.copy"),
      shortcut: editMenuShortcut("c"),
      disabled: !hasInputSelection,
      onSelect: () => void copyComposerSelection(),
    },
    {
      key: "paste",
      label: t("common.paste"),
      shortcut: editMenuShortcut("v"),
      disabled,
      onSelect: () => void pasteIntoComposer(),
    },
    {
      key: "select-all",
      label: t("common.selectAll"),
      shortcut: editMenuShortcut("a"),
      disabled: text.length === 0,
      onSelect: selectAllComposerText,
    },
  ];

  return {
    clearNativeClipboardPasteTimer, nativeClipboardPasteCompletionRef, nativeClipboardPasteTimerRef,
    openInputMenu, onPaste, inputMenuItems,
  };
}

export type ComposerClipboardState = ReturnType<typeof useComposerClipboard>;
