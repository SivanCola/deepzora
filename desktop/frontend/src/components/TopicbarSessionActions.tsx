import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { MoreHorizontal, TerminalSquare } from "lucide-react";
import { Tooltip } from "./Tooltip";
import { t } from "../lib/i18n";

const loadSessionMenu = () => import("./TopicbarSessionMenu");
const TopicbarSessionMenu = lazy(async () => ({ default: (await loadSessionMenu()).TopicbarSessionMenu }));
const SessionExportProgress = lazy(async () => ({ default: (await import("./SessionExportProgress")).SessionExportProgress }));

export interface TopicbarSessionActionsProps {
  dismissSignal?: number;
  sessionHasContent: boolean;
  getSessionMarkdown: () => string | Promise<string>;
  exportSession: (format: "markdown" | "json" | "pdf" | "image" | "diagnostic") => void;
  toggleTerminal: () => void;
  terminalOpen: boolean;
  prefetchTerminal?: () => void;
  openSessionSummary: () => void;
  tasksOpen: boolean;
}

const actionClass = "topicbar__action-btn topicbar__action-btn--icon topicbar__action-btn--utility";

/** Keep the terminal and workspace toggles directly accessible. */
export function TopicbarSessionActions({
  dismissSignal, sessionHasContent, getSessionMarkdown, exportSession,
  toggleTerminal, terminalOpen, prefetchTerminal,
  openSessionSummary, tasksOpen,
}: TopicbarSessionActionsProps) {
  const menuRootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const [menuFocus, setMenuFocus] = useState<"first" | "last" | null>(null);
  const menuVisible = menuFocus !== null;
  useEffect(() => setMenuFocus(null), [dismissSignal]);

  const closeMenu = (restoreFocus: boolean) => {
    setMenuFocus(null);
    if (restoreFocus) triggerRef.current?.focus({ preventScroll: true });
  };

  useEffect(() => {
    if (!menuVisible) return;
    const dismissOutside = (event: Event) => {
      if (!menuRootRef.current?.contains(event.target as Node)) setMenuFocus(null);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented || event.isComposing) return;
      event.preventDefault();
      closeMenu(true);
    };
    document.addEventListener("pointerdown", dismissOutside);
    document.addEventListener("focusin", dismissOutside);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", dismissOutside);
      document.removeEventListener("focusin", dismissOutside);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [menuVisible]);

  return (
    <>
      <Suspense fallback={null}><SessionExportProgress /></Suspense>
      <Tooltip label={t("rightDock.terminal")}>
        <button
          className={actionClass} type="button" aria-label={t("rightDock.terminal")}
          aria-pressed={terminalOpen}
          onPointerEnter={prefetchTerminal}
          onFocus={prefetchTerminal}
          onClick={toggleTerminal}
        >
          <TerminalSquare size={14} />
        </button>
      </Tooltip>
      <div ref={menuRootRef} className={`topicbar__export${menuVisible ? " topicbar__export--open" : ""}`}>
        <Tooltip label={t("topicBar.moreActions")}>
          <button ref={triggerRef} className={actionClass} type="button"
            aria-label={t("topicBar.moreActions")} aria-haspopup="menu" aria-expanded={menuVisible}
            onPointerEnter={() => { void loadSessionMenu(); }}
            onFocus={() => { void loadSessionMenu(); }}
            onKeyDown={(event) => {
              if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
              event.preventDefault();
              setMenuFocus(event.key === "ArrowUp" ? "last" : "first");
            }}
            onClick={() => setMenuFocus((focus) => focus ? null : "first")}>
            <MoreHorizontal size={16} aria-hidden="true" />
          </button>
        </Tooltip>
        {menuFocus && <Suspense fallback={null}>
          <TopicbarSessionMenu initialFocus={menuFocus} onClose={closeMenu}
            sessionHasContent={sessionHasContent} getSessionMarkdown={getSessionMarkdown}
            summaryLabel={t("summary.session")} tasksOpen={tasksOpen} openSessionSummary={openSessionSummary}
            exportSession={exportSession} />
        </Suspense>}
      </div>
    </>
  );
}
