import { loadOptionalLayoutSize, saveLayoutSize, clearLayoutSize } from "../lib/layoutPreferences";
import {
  useState, useEffect, useCallback, useLayoutEffect, type PointerEvent as ReactPointerEvent,
  type KeyboardEvent, type CSSProperties,
} from "react";
import { resolveComposerContentSizing } from "../lib/composerSizing";
import { createRafResizeUpdater } from "../lib/resizeDrag";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerStatusState } from "./useComposerStatus";

export const COMPOSER_MIN_HEIGHT = 104;

const COMPOSER_DEFAULT_HEIGHT = 140;

const COMPOSER_MAX_HEIGHT = 360;

// Height reserved for the in-card run strip while a turn runs; applied via a
// CSS calc so --composer-height always stays in "logical height" space.
const COMPOSER_RUN_STRIP_RESERVED = 30;

const COMPOSER_MAX_VIEWPORT_RATIO = 0.4;

const COMPOSER_AUTO_RESERVED_HEIGHT = 58;

export function composerMaxHeight(): number {
  if (typeof window === "undefined") return COMPOSER_MAX_HEIGHT;
  return Math.max(COMPOSER_MIN_HEIGHT, Math.min(COMPOSER_MAX_HEIGHT, Math.floor(window.innerHeight * COMPOSER_MAX_VIEWPORT_RATIO)));
}

// Hero (creation) input cap: the old 96px hard cap clipped longer drafts
// before the card autosize took over; give the hero min(30vh, 160px) so a
// visible scrollbar takes over instead (#8494/#8742/#9019).
function composerHeroInputMaxHeight(): number {
  if (typeof window === "undefined") return 160;
  return Math.min(Math.floor(window.innerHeight * 0.3), 160);
}

// The rendered card includes the run strip while a turn runs; subtract it to
// recover the user's logical height when measuring from the DOM.
function composerLogicalHeight(card: HTMLElement): number {
  const strip = card.querySelector(".composer-run-strip");
  const stripHeight = strip ? strip.getBoundingClientRect().height : 0;
  return card.getBoundingClientRect().height - stripHeight;
}

function clampComposerHeight(height: number): number {
  return Math.min(Math.max(Math.round(height), COMPOSER_MIN_HEIGHT), composerMaxHeight());
}

function loadComposerHeight(): number | null {
  return loadOptionalLayoutSize("composerHeight", clampComposerHeight) ?? clampComposerHeight(COMPOSER_DEFAULT_HEIGHT);
}

export function useComposerLayout({ session, surfaces, draft, turnStatus }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  turnStatus: ComposerStatusState;
}) {
  const { heroMode } = session;
  const { composerCardRef } = surfaces;
  const { measureTaRef, invocationsRef, richInputRef, invocations, text } = draft;
  const { showRunStrip } = turnStatus;

  // A saved manual height is a floor, not a hard cap: longer drafts may grow
  // above it and return to it when their content shrinks.
  const [composerHeight, setComposerHeight] = useState<number | null>(loadComposerHeight);
  const [composerResizing, setComposerResizing] = useState(false);
  const [textareaAutoHeight, setTextareaAutoHeight] = useState<number | null>(null);
  const [textareaAutoOverflow, setTextareaAutoOverflow] = useState(false);

  useEffect(() => {
    const onResize = () => setComposerHeight((height) => (height === null ? null : clampComposerHeight(height)));
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  const measureTextareaAutoHeight = useCallback(() => {
    // Creation empty hero starts single-line but must grow so multi-line drafts
    // stay readable before send (review: fixed 20px + overflow:hidden clipped).
    if (heroMode) {
      const measureNode = measureTaRef.current;
      if (!measureNode) {
        setTextareaAutoHeight(20);
        setTextareaAutoOverflow(false);
        return;
      }
      const scrollHeight = measureNode.scrollHeight || 20;
      const maxHeight = composerHeroInputMaxHeight();
      const nextHeight = Math.min(Math.max(scrollHeight, 20), maxHeight);
      const nextOverflow = scrollHeight > maxHeight + 1;
      setTextareaAutoHeight((current) => (current === nextHeight ? current : nextHeight));
      setTextareaAutoOverflow((current) => (current === nextOverflow ? current : nextOverflow));
      return;
    }
    const richHeight = invocationsRef.current.length > 0 ? richInputRef.current?.scrollHeight() : 0;
    const scrollHeight = richHeight || measureTaRef.current?.scrollHeight || 0;
    if (!scrollHeight) return;
    const sizing = resolveComposerContentSizing({
      contentHeight: scrollHeight,
      manualLogicalHeight: composerHeight,
      maxLogicalHeight: composerMaxHeight(),
      reservedHeight: COMPOSER_AUTO_RESERVED_HEIGHT,
    });
    setTextareaAutoHeight((current) => (current === sizing.inputHeight ? current : sizing.inputHeight));
    setTextareaAutoOverflow((current) => (current === sizing.overflow ? current : sizing.overflow));
  }, [composerHeight, heroMode, invocations.length]);

  useLayoutEffect(() => {
    measureTextareaAutoHeight();
  }, [text, measureTextareaAutoHeight]);

  useEffect(() => {
    let frame = 0;
    const update = () => {
      if (frame) window.cancelAnimationFrame(frame);
      frame = window.requestAnimationFrame(() => {
        frame = 0;
        measureTextareaAutoHeight();
      });
    };
    window.addEventListener("resize", update);
    const observer = new MutationObserver(update);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-text-size", "data-font-family", "data-mono-font-family", "style"],
    });
    return () => {
      if (frame) window.cancelAnimationFrame(frame);
      window.removeEventListener("resize", update);
      observer.disconnect();
    };
  }, [composerHeight, measureTextareaAutoHeight]);

  const saveComposerHeight = (height: number) => {
    saveLayoutSize("composerHeight", height, clampComposerHeight);
  };

  const resetComposerHeight = () => {
    setComposerHeight(clampComposerHeight(COMPOSER_DEFAULT_HEIGHT));
    clearLayoutSize("composerHeight");
  };

  const onComposerResizeStart = (e: ReactPointerEvent<HTMLButtonElement>) => {
    if (e.button !== 0) return;
    const card = composerCardRef.current;
    if (!card) return;

    e.preventDefault();
    const startY = e.clientY;
    const startHeight = Math.max(composerHeight ?? COMPOSER_MIN_HEIGHT, composerLogicalHeight(card));
    let nextHeight = clampComposerHeight(startHeight);
    let moved = false;
    card.style.setProperty("--composer-height", `${nextHeight}px`);
    e.currentTarget.setAttribute("aria-valuenow", String(nextHeight));
    const liveResize = createRafResizeUpdater({
      target: card,
      separator: e.currentTarget,
      cssVar: "--composer-height",
    });
    setComposerResizing(true);
    document.body.classList.add("composer-resizing");

    const onMove = (event: PointerEvent) => {
      moved = true;
      nextHeight = clampComposerHeight(startHeight + startY - event.clientY);
      liveResize.schedule(nextHeight);
    };
    const onUp = () => {
      liveResize.flush();
      setComposerResizing(false);
      document.body.classList.remove("composer-resizing");
      if (moved) {
        setComposerHeight(nextHeight);
        saveComposerHeight(nextHeight);
      }
      document.removeEventListener("pointermove", onMove);
      document.removeEventListener("pointerup", onUp);
      document.removeEventListener("pointercancel", onUp);
    };

    document.addEventListener("pointermove", onMove);
    document.addEventListener("pointerup", onUp);
    document.addEventListener("pointercancel", onUp);
  };

  const onComposerResizeKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    const card = composerCardRef.current;
    const current = Math.max(
      composerHeight ?? COMPOSER_MIN_HEIGHT,
      card ? composerLogicalHeight(card) : COMPOSER_MIN_HEIGHT,
    );
    const step = e.shiftKey ? 32 : 16;
    let next: number | null = null;
    if (e.key === "ArrowUp" || e.key === "PageUp") next = current + step;
    else if (e.key === "ArrowDown" || e.key === "PageDown") next = current - step;
    else if (e.key === "Home") next = COMPOSER_MIN_HEIGHT;
    else if (e.key === "End") next = composerMaxHeight();
    if (next === null) return;
    e.preventDefault();
    const height = clampComposerHeight(next);
    setComposerHeight(height);
    saveComposerHeight(height);
  };

  const effectiveComposerHeight = composerHeight === null
    ? null
    : resolveComposerContentSizing({
        contentHeight: textareaAutoHeight ?? 0,
        manualLogicalHeight: composerHeight,
        maxLogicalHeight: composerMaxHeight(),
        reservedHeight: COMPOSER_AUTO_RESERVED_HEIGHT,
      }).logicalHeight;
  const composerCardStyle = effectiveComposerHeight === null
    ? undefined
    : ({
        "--composer-height": `${effectiveComposerHeight}px`,
        "--composer-run-strip-reserved": `${showRunStrip ? COMPOSER_RUN_STRIP_RESERVED : 0}px`,
      } as CSSProperties);
  const textareaStyle = !composerResizing && textareaAutoHeight !== null
    ? ({ height: `${textareaAutoHeight}px`, overflowY: textareaAutoOverflow ? "auto" : "hidden" } as CSSProperties)
    : undefined;
  const composerAutoExpanded = composerHeight === null && textareaAutoHeight !== null && textareaAutoHeight > 40;

  // Autosize mode flips overflow-y to auto once content exceeds the max
  // height; the card modifier restores a thin scrollbar for exactly that
  // state so long drafts expose their scrollability (#8494/#8742/#9019).
  const composerAutoOverflow = composerHeight === null && textareaAutoOverflow;
  const composerResizeValue = effectiveComposerHeight ?? clampComposerHeight((textareaAutoHeight ?? 0) + COMPOSER_AUTO_RESERVED_HEIGHT);

  return {
    composerHeight, composerResizing, composerAutoExpanded, composerAutoOverflow, composerCardStyle,
    composerResizeValue, onComposerResizeStart, onComposerResizeKeyDown, resetComposerHeight,
    textareaStyle,
  };
}

export type ComposerLayoutState = ReturnType<typeof useComposerLayout>;
