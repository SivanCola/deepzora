import { useState, useCallback, useMemo, useId, useRef, useEffect } from "react";
import type { ContextMenuPoint } from "./ContextMenu";
import { ANCHORED_POPOVER_CLOSE_MS } from "./AnchoredPopover";
import type { ComposerSessionState } from "./useComposerSession";

export function useComposerSurfaces({ session }: { session: ComposerSessionState }) {
  const {
    draftKey, bridgeTarget, workspaceScopeKey, cwd, showContextWindowRing, transientDismissSignal,
  } = session;

  const [imageViewer, setImageViewer] = useState<{ open: boolean; url: string; name: string }>({ open: false, url: "", name: "" });
  const openComposerImageViewer = useCallback((url: string, name: string) => {
    setImageViewer({ open: true, url, name });
  }, []);

  const closeComposerImageViewer = useCallback(() => {
    setImageViewer((prev) => (prev.open ? { ...prev, open: false } : prev));
  }, []);

  const [active, setActive] = useState(0);
  const [dismissed, setDismissed] = useState(false);
  const [dragOver, setDragOver] = useState(false);

  const [intentMenuOpen, setIntentMenuOpen] = useState(false);
  const [intentMenuClosing, setIntentMenuClosing] = useState(false);
  const [contentMenuOpen, setContentMenuOpen] = useState(false);
  const referenceScope = useMemo(() => ({}), [draftKey, bridgeTarget, workspaceScopeKey, cwd]);
  const [referencePicker, setReferencePicker] = useState<{ scope: object; direct: boolean } | null>(null);
  const showPastChats = referencePicker?.scope === referenceScope;
  const directPastChats = showPastChats && referencePicker.direct;
  const referenceListId = useId();
  const [pastChatQuery, setPastChatQuery] = useState("");

  const [inputMenuPoint, setInputMenuPoint] = useState<ContextMenuPoint | null>(null);
  const [composerPrompt, setComposerPrompt] = useState<string | null>(null);

  const fileInputRef = useRef<HTMLInputElement>(null);

  const composerCardRef = useRef<HTMLDivElement>(null);
  const composerWrapRef = useRef<HTMLDivElement>(null);
  const contentMenuAnchorRef = useRef<HTMLButtonElement>(null);
  const intentMenuAnchorRef = useRef<HTMLButtonElement>(null);
  const intentCloseTimerRef = useRef<number | null>(null);

  // Creation chrome: hover-open task menus (same pattern as ContextWindowRing).
  const intentHoverTimerRef = useRef<number | null>(null);
  const creationChrome = showContextWindowRing;

  const lastTransientDismissSignal = useRef(transientDismissSignal);

  const clearIntentCloseTimer = useCallback(() => {
    if (intentCloseTimerRef.current === null) return;
    window.clearTimeout(intentCloseTimerRef.current);
    intentCloseTimerRef.current = null;
  }, []);

  // Hover timers only touch refs — no useCallback cross-deps (avoids TDZ on HMR).
  const clearHoverTimer = (timerRef: { current: number | null }) => {
    if (timerRef.current == null) return;
    window.clearTimeout(timerRef.current);
    timerRef.current = null;
  };

  const closeIntentMenu = useCallback((afterClose?: () => void) => {
    clearIntentCloseTimer();
    clearHoverTimer(intentHoverTimerRef);
    setIntentMenuClosing(true);
    window.requestAnimationFrame(() => setIntentMenuOpen(false));
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    intentCloseTimerRef.current = window.setTimeout(() => {
      intentCloseTimerRef.current = null;
      setIntentMenuClosing(false);
      afterClose?.();
    }, reduceMotion ? 0 : ANCHORED_POPOVER_CLOSE_MS);
  }, [clearIntentCloseTimer]);

  useEffect(() => () => {
    clearIntentCloseTimer();
    clearHoverTimer(intentHoverTimerRef);
  }, [clearIntentCloseTimer]);

  const onIntentHoverLeave = useCallback(() => {
    if (!creationChrome) return;
    clearHoverTimer(intentHoverTimerRef);
    if (!intentMenuOpen && !intentMenuClosing) return;
    intentHoverTimerRef.current = window.setTimeout(() => {
      intentHoverTimerRef.current = null;
      closeIntentMenu();
    }, 140);
  }, [closeIntentMenu, creationChrome, intentMenuClosing, intentMenuOpen]);

  const onIntentPopoverEnter = useCallback(() => {
    if (!creationChrome) return;
    clearHoverTimer(intentHoverTimerRef);
  }, [creationChrome]);

  const openContentMenu = () => {
    if (intentMenuOpen || intentMenuClosing) closeIntentMenu();
    setReferencePicker(null);
    setDismissed(true);
    setContentMenuOpen(true);
  };

  const chooseAttachmentFiles = () => {
    setContentMenuOpen(false);
    fileInputRef.current?.click();
  };

  return {
    setComposerPrompt, setReferencePicker, setContentMenuOpen, setPastChatQuery, setActive,
    setInputMenuPoint, setDragOver, setImageViewer, setIntentMenuOpen, setIntentMenuClosing, setDismissed,
    directPastChats, dismissed, composerWrapRef, lastTransientDismissSignal, showPastChats,
    composerCardRef, referenceScope, pastChatQuery, referenceListId, active, closeIntentMenu, fileInputRef,
    contentMenuOpen, intentMenuOpen, contentMenuAnchorRef, intentMenuAnchorRef, chooseAttachmentFiles,
    creationChrome, onIntentPopoverEnter, onIntentHoverLeave, openComposerImageViewer, imageViewer,
    closeComposerImageViewer, dragOver, composerPrompt, inputMenuPoint, openContentMenu, intentMenuClosing,
  };
}

export type ComposerSurfacesState = ReturnType<typeof useComposerSurfaces>;
