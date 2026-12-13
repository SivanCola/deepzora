import type { DirEntry, SessionMeta } from "../lib/types";
import type { WorkspaceReference } from "../lib/composerDraftTypes";
import { dirEntrySubmitPath, activeFileReferenceToken } from "./FileReferenceMenu";
import { escapeRefPath, unescapeRefPath, activeRefTokenRe } from "../lib/refToken";
import {
  useMemo, useState, useRef, useCallback, useEffect, useLayoutEffect, type KeyboardEvent,
} from "react";
import { app } from "../lib/bridge";
import { asArray } from "../lib/array";
import { filterAtMatches } from "../lib/atMatches";
import { observeComposerMenuViewport } from "../lib/composerMenuViewport";
import { replaceInvocationTextRange } from "../lib/invocationDisplay";
import { useSessionReferences, REFERENCE_PAGE_SIZE } from "../lib/useSessionReferences";
import { composerMenuKeyAction } from "../lib/composerKeyboard";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";
import type { ComposerCommandsState } from "./useComposerCommands";
import type { ComposerAttachmentsState } from "./useComposerAttachments";
import type { ComposerTextState } from "./useComposerText";

const FILE_REF_SEARCH_CACHE_TTL_MS = 5000;

type FileRefSearchCacheEntry = {
  entries: DirEntry[];
  cachedAt: number;
};

type PastChatToken = {
  from: number;
  query: string;
};

function activePastChatToken(text: string): PastChatToken | null {
  const queryText = text.replace(/[\r\n]+$/u, "");
  const match = /(?:^|\s)#([^\s#]*)$/u.exec(queryText);
  if (!match) return null;
  return { from: match.index, query: match[1] };
}

export function composerPickFileEntry(
  text: string,
  atRaw: string | null,
  atDir: string,
  entry: DirEntry,
): { text: string; workspaceRef?: WorkspaceReference } {
  const queryText = text.replace(/[\r\n]+$/u, "");
  const atPos = queryText.length - (atRaw?.length ?? 0) - 1; // index of '@'
  const prefix = queryText.slice(0, Math.max(0, atPos));
  const refPath = dirEntrySubmitPath(entry, atDir);
  if (entry.path || entry.displayPath) {
    return { text: prefix, workspaceRef: { path: refPath, isDir: entry.isDir, displayPath: entry.displayPath } };
  }
  // Inline fallback: escape whitespace so the ref survives @-token parsing.
  return { text: prefix + "@" + escapeRefPath(refPath) + (entry.isDir ? "/" : " ") };
}

export const PAST_CHATS_MENU_ITEM = "past:chats";

export function useComposerReferences({ session, surfaces, draft, edits, slashMenu, fileHandlers, textEdits }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
  slashMenu: ComposerCommandsState;
  fileHandlers: ComposerAttachmentsState;
  textEdits: ComposerTextState;
}) {
  const {
    tabId, workspaceScopeKey, cwd, fileRefRefreshKey, bridgeTarget, bridgeTargetKey,
    transientDismissSignal, running, disabled, readOnly,
  } = session;
  const {
    setReferencePicker, setPastChatQuery, setActive, setDismissed, directPastChats, dismissed,
    composerWrapRef, lastTransientDismissSignal, showPastChats, setContentMenuOpen, referenceScope,
    pastChatQuery, referenceListId, active,
  } = surfaces;
  const {
    text, textRef, invocationsRef, setText, setInvocations, requestActiveDraftFrame, focusComposerInput,
    activeDraftKeyRef, setSessionRefs, setComposerSelection,
  } = draft;
  const { setTextCaretEnd, composerEditSnapshot, recordComposerEdit } = edits;
  const {
    slashMatches, argRes, slashQueryKey, slashSelectableIndices, slashCommandDisabled, pickCommand,
    pickArg,
  } = slashMenu;
  const { addWorkspaceReference } = fileHandlers;
  const { getInputSelection, replaceInputRange } = textEdits;

  // --- @ file references (token at the end of the text) ---
  // atRaw is everything after a trailing "@token"; atDir is its path up to the
  // last "/", atFrag the part after. The menu lists one directory level (atDir)
  // and filters by atFrag — descending one level per pick.
  const activeAtToken = useMemo(() => activeFileReferenceToken(text), [text]);
  const atRaw = activeAtToken?.raw ?? null;
  const atDir = activeAtToken?.dir ?? "";
  const atFrag = activeAtToken?.frag ?? "";
  const pastChatToken = useMemo(() => activePastChatToken(text), [text]);
  const pastChatTokenQuery = pastChatToken?.query ?? null;

  const [entries, setEntries] = useState<DirEntry[]>([]);
  const [searchEntries, setSearchEntries] = useState<DirEntry[]>([]);
  const dirCache = useRef<Record<string, DirEntry[]>>({});
  const searchCache = useRef<Record<string, FileRefSearchCacheEntry>>({});
  const fileRefTabId = tabId ?? "";
  const fileRefScopeKey = workspaceScopeKey ?? `${fileRefTabId}\u0000${cwd ?? ""}`;

  const clearFileRefState = useCallback(() => {
    dirCache.current = {};
    searchCache.current = {};
    setEntries([]);
    setSearchEntries([]);
    setReferencePicker(null);
    setPastChatQuery("");
    setActive(0);
    setDismissed(false);
  }, []);

  // Controller/session changes invalidate @ mention state even when tab and
  // workspace identities stay the same (saved-session rebinds and rebuilds).
  const prevFileRefScopeRef = useRef(fileRefScopeKey);
  useEffect(() => {
    if (prevFileRefScopeRef.current === fileRefScopeKey) return;
    prevFileRefScopeRef.current = fileRefScopeKey;
    clearFileRefState();
  }, [clearFileRefState, fileRefScopeKey]);

  const prevFileRefRefreshKeyRef = useRef(fileRefRefreshKey);
  useEffect(() => {
    if (prevFileRefRefreshKeyRef.current === fileRefRefreshKey) return;
    prevFileRefRefreshKeyRef.current = fileRefRefreshKey;
    clearFileRefState();
  }, [clearFileRefState, fileRefRefreshKey]);

  useEffect(() => {
    if (atRaw === null) return;
    const cached = dirCache.current[atDir];
    if (cached) {
      setEntries(cached);
    } else {
      setEntries([]);
    }
    let live = true;
    app
      .ListDirForTarget(bridgeTarget, unescapeRefPath(atDir))
      .then((es) => {
        const list = asArray(es);
        if (!live) return;
        dirCache.current[atDir] = list;
        setEntries(list);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
    // Re-fetch when the menu opens, the directory level changes, or the
    // workspace tree refreshes; cached data is only a fast first paint.
  }, [atRaw === null, atDir, fileRefRefreshKey, fileRefScopeKey, bridgeTargetKey]);
  useEffect(() => {
    if (atRaw === null || atDir !== "" || atFrag === "") {
      setSearchEntries([]);
      return;
    }
    const cached = searchCache.current[atFrag];
    if (cached) {
      setSearchEntries(cached.entries);
      if (Date.now() - cached.cachedAt < FILE_REF_SEARCH_CACHE_TTL_MS) return;
    } else {
      setSearchEntries([]);
    }
    let live = true;
    app
      .SearchFileRefsForTarget(bridgeTarget, atFrag)
      .then((es) => {
        const list = asArray(es);
        if (!live) return;
        searchCache.current[atFrag] = { entries: list, cachedAt: Date.now() };
        setSearchEntries(list);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [atRaw === null, atDir, atFrag, fileRefRefreshKey, fileRefScopeKey, bridgeTargetKey]);
  const atMatches = useMemo(
    () => {
      if (atRaw === null) return [];
      return filterAtMatches(entries, searchEntries, atFrag);
    },
    [atRaw, atFrag, entries, searchEntries],
  );

  // Unified menu item model for the @ menu. "past:chats" is a real selectable
  // item (kind "pastChats"), not an active===0 special case.
  type AtMenuItem =
    | { kind: "pastChats" }
    | { kind: "file"; entry: DirEntry };

  const includePastChatsItem = atRaw !== null && atDir === "" && (atFrag === "" || PAST_CHATS_MENU_ITEM.startsWith(atFrag));

  const atMenuItems = useMemo<AtMenuItem[]>(
    () => [
      ...(includePastChatsItem ? [{ kind: "pastChats" as const }] : []),
      ...atMatches.map((entry) => ({ kind: "file" as const, entry })),
    ],
    [includePastChatsItem, atMatches],
  );
  const atMenuItemKey = useCallback(
    (item: AtMenuItem) => item.kind === "pastChats" ? "past:chats" : (item.entry.isDir ? "d:" : "f:") + (item.entry.path || item.entry.name),
    [],
  );

  // --- which menu (if any) is open --- (slash command names win; then slash
  // arguments; then @-refs — they're rarely valid at once)
  const menuMode: "slash" | "slasharg" | "at" | "pastChats" | null =
    directPastChats
      ? "pastChats"
      : slashMatches.length > 0 && !dismissed
        ? "slash"
        : argRes && argRes.items.length > 0 && !dismissed
          ? "slasharg"
          : atRaw !== null && !dismissed
            ? "at"
            : null;
  const menuOpen = menuMode !== null;
  useLayoutEffect(() => {
    if (!menuOpen) return;
    const anchor = composerWrapRef.current;
    if (!anchor) return;
    return observeComposerMenuViewport(anchor);
  }, [menuOpen]);
  const countBase =
    menuMode === "slash"
      ? slashMatches.length
      : menuMode === "slasharg"
        ? argRes!.items.length
        : menuMode === "at"
          ? atMenuItems.length
          : 0;

  // Reset highlight + un-dismiss whenever the active query changes.
  useEffect(() => {
    setActive(0);
    setDismissed(false);
  }, [slashQueryKey, atRaw, pastChatTokenQuery]);

  useEffect(() => {
    if (transientDismissSignal === undefined || transientDismissSignal === lastTransientDismissSignal.current) return;
    lastTransientDismissSignal.current = transientDismissSignal;
    setDismissed(true);
    setReferencePicker(null);
  }, [transientDismissSignal]);

  // When the @ trigger disappears (user deleted the @), close the past:chats
  // sub-menu and reset related state. Without this, showPastChats can outlive
  // the @ token and leave the session list visible with no way to dismiss it.
  useEffect(() => {
    if (menuMode !== "at" && menuMode !== "pastChats" && showPastChats) {
      setReferencePicker(null);
      setPastChatQuery("");
      setActive(0);
    }
  }, [menuMode]);

  useEffect(() => {
    if (menuMode && menuMode !== "pastChats") setContentMenuOpen(false);
  }, [menuMode]);

  // A starting run closes the transient content surfaces. Without this the
  // popover state survives the run (its open prop gates on !running) and the
  // menu would pop back unprompted the moment the turn finishes.
  useEffect(() => {
    if (!running) return;
    setContentMenuOpen(false);
    setReferencePicker(null);
    setPastChatQuery("");
    if (pastChatToken) setDismissed(true);
  }, [pastChatToken, running]);

  const pickEntry = (e: DirEntry) => {
    const picked = composerPickFileEntry(text, atRaw, atDir, e);
    if (picked.workspaceRef) {
      setTextCaretEnd(picked.text);
      addWorkspaceReference(picked.workspaceRef);
      return;
    }
    // A directory keeps the menu open (trailing "/"); a file completes it (space).
    setTextCaretEnd(picked.text);
  };

  // --- past:chats session reference ---
  const openPastChats = useCallback((direct = false) => {
    setReferencePicker({ scope: referenceScope, direct });
    setActive(0);
    setPastChatQuery("");
  }, [referenceScope]);

  useEffect(() => {
    if (!pastChatToken || textRef.current !== text || directPastChats || dismissed || running || disabled || readOnly) return;
    openPastChats(true);
  }, [directPastChats, disabled, dismissed, openPastChats, pastChatToken, readOnly, running, text]);

  const clearDirectPastChatToken = () => {
    const current = textRef.current;
    const token = activePastChatToken(current);
    if (!token) return current.length;
    const next = replaceInvocationTextRange(current, invocationsRef.current, token.from, current.length, "");
    textRef.current = next.text;
    invocationsRef.current = next.invocations;
    setText(next.text);
    setInvocations(next.invocations);
    return token.from;
  };

  const dismissDirectPastChats = () => {
    // Keep the literal token text — "#6310" may be an issue number or a
    // heading, not a session query. Dismissing only closes the panel;
    // `dismissed` suppresses reopening until the query changes, the same
    // contract as the slash and @ menus. Selecting a session (pickSession)
    // is the only path that consumes the token.
    setDismissed(true);
    setReferencePicker(null);
    setPastChatQuery("");
    setActive(0);
    requestActiveDraftFrame(focusComposerInput);
  };

  // The typed panel follows the live token: typing in the composer extends
  // the query, and deleting the token (or ending it with whitespace) closes
  // the panel instead of leaving it open on a stale query.
  useEffect(() => {
    if (!directPastChats) return;
    if (pastChatTokenQuery === null) {
      setReferencePicker(null);
      setPastChatQuery("");
      setActive(0);
      return;
    }
  }, [directPastChats, pastChatTokenQuery]);

  const insertContentTrigger = (trigger: "@" | "#" | "/") => {
    const selection = getInputSelection();
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(targetDraftKey, {
      start: selection.from,
      end: selection.to,
      afterInvocationId: selection.afterInvocationId,
    });
    const current = textRef.current;
    const needsSpace = selection.from > 0 && !/\s/.test(current.charAt(selection.from - 1));
    const value = `${needsSpace ? " " : ""}${trigger}`;
    setContentMenuOpen(false);
    setReferencePicker(null);
    setDismissed(false);
    replaceInputRange(
      value,
      selection.from,
      selection.to,
      targetDraftKey,
      selection.afterInvocationId,
    );
    const caret = selection.from + value.length;
    recordComposerEdit(
      targetDraftKey,
      beforeEdit,
      composerEditSnapshot(targetDraftKey, { start: caret, end: caret }),
    );
    if (trigger === "#") {
      openPastChats(true);
    }
  };

  const referenceOpen = showPastChats && (menuMode === "at" || menuMode === "pastChats");
  const referenceQuery = directPastChats ? pastChatTokenQuery ?? "" : pastChatQuery;
  const references = useSessionReferences(referenceOpen, bridgeTarget, referenceQuery);
  const count = referenceOpen ? references.matches.length : countBase;
  const suggestions = referenceOpen && directPastChats ? {
    "aria-controls": referenceListId,
    "aria-autocomplete": "list" as const,
    "aria-activedescendant": references.matches[active] ? `${referenceListId}-${active}` : undefined,
  } : undefined;
  const closeReferences = () => {
    if (directPastChats) return dismissDirectPastChats();
    setPastChatQuery("");
    setReferencePicker(null);
    setActive(0);
    requestActiveDraftFrame(focusComposerInput);
  };
  const retryReferences = () => {
    setActive(0);
    references.retry();
  };

  // Clamp active index when the menu item count changes (e.g. switching
  // between file list and past:chats list, or filtering sessions).
  useEffect(() => {
    if (menuMode === "slash") {
      if (!slashSelectableIndices.includes(active)) {
        setActive(slashSelectableIndices[0] ?? 0);
      }
      return;
    }
    const maxIdx = Math.max(0, count - 1);
    setActive((prev) => (prev > maxIdx ? 0 : prev));
  }, [active, count, menuMode, slashSelectableIndices]);

  const removeAtToken = (value: string) => {
    return value.replace(/[\r\n]+$/u, "").replace(activeRefTokenRe, "").trimEnd();
  };

  const pickSession = (session: SessionMeta) => {
    setSessionRefs((prev) => {
      if (prev.some((x) => x.path === session.path)) {
        return prev;
      }
      return [
        ...prev,
        {
          path: session.path,
          title: session.title || session.topicTitle || session.preview || "Untitled",
          preview: session.preview,
          turns: session.turns,
          turnsState: session.turnsState,
          createdAt: session.createdAt,
          lastActivityAt: session.lastActivityAt,
        },
      ];
    });
    const caret = directPastChats ? clearDirectPastChatToken() : null;
    if (!directPastChats) setText((prev) => removeAtToken(prev));
    setPastChatQuery("");
    setReferencePicker(null);
    setActive(0);
    setComposerSelection(caret ?? textRef.current.length);
  };

  const removeSessionRef = (path: string) => {
    setSessionRefs((prev) => prev.filter((ref) => ref.path !== path));
  };

  const pickActive = () => {
    if (menuMode === "slash") {
      const item = slashMatches[active];
      if (item && !slashCommandDisabled(item)) pickCommand(item);
      return;
    }
    if (menuMode === "slasharg" && argRes) {
      const item = argRes.items[active];
      if (item) pickArg(item);
      return;
    }
    if (menuMode === "at" || menuMode === "pastChats") {
      if (showPastChats) {
        const session = references.matches[active];
        if (session) pickSession(session);
        return;
      }
      if (menuMode === "pastChats") return;
      const item = atMenuItems[active];
      if (!item) return;
      if (item.kind === "pastChats") {
        openPastChats();
        return;
      }
      pickEntry(item.entry);
    }
  };

  const handleReferenceNavigation = (e: KeyboardEvent) => {
    const paging = e.key === "PageDown" || e.key === "PageUp";
    if (!paging && composerMenuKeyAction(e.nativeEvent, false) !== "handle") return false;
    if (e.key === "Tab" && (e.shiftKey || !count)) return false;
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "Escape") closeReferences();
    else if (e.key === "Enter" || e.key === "Tab") {
      if (references.failed) retryReferences();
      else pickActive();
    } else if (count && paging) {
      const page = Math.floor(active / REFERENCE_PAGE_SIZE) + (e.key === "PageDown" ? 1 : -1);
      if (page >= 0 && page * REFERENCE_PAGE_SIZE < count) setActive(page * REFERENCE_PAGE_SIZE);
    } else if (count) {
      setActive(i => (i + (e.key === "ArrowDown" ? 1 : -1) + count) % count);
    }
    return true;
  };

  return {
    menuMode, referenceOpen, handleReferenceNavigation, count, pickActive, insertContentTrigger,
    references, referenceQuery, pickSession, closeReferences, retryReferences, atMenuItems, atMenuItemKey,
    openPastChats, pickEntry, removeSessionRef, suggestions,
  };
}

export type ComposerReferencesState = ReturnType<typeof useComposerReferences>;
