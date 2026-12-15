import { lazy, Suspense, useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { sessionIdentityBaseKey } from "../lib/sessionIdentity";
import { TopicbarActionsRegion } from "./TopicbarActionsRegion";
import { shouldMountExternalOpener } from "../components/ExternalOpener";
import { tabWorkspaceTitle, topicDisplayTitle, topicTitle } from "../lib/sessionTitles";
import type { TopicbarView } from "./TopicbarRegion";
import type { TabMeta } from "../lib/types";
import type { Translator } from "../lib/i18n";
import type { SessionExportFormat } from "../app-runtime/useSessionExportCommands";

const TaskMonitorPanel = lazy(() => import("../components/TaskMonitorPanel").then((module) => ({ default: module.TaskMonitorPanel })));

function SessionSummaryPopover({ label, children, onClose }: { label: string; children: ReactNode; onClose: () => void }) {
  const root = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const previous = document.activeElement;
    const element = root.current;
    element?.focus({ preventScroll: true });
    return () => {
      if (previous instanceof HTMLElement && previous.isConnected && element?.contains(document.activeElement)) {
        previous.focus({ preventScroll: true });
      }
    };
  }, []);
  useEffect(() => {
    const dismiss = (event: Event) => {
      if (event.target instanceof Node && !root.current?.contains(event.target)) onClose();
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("focusin", dismiss);
    return () => {
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("focusin", dismiss);
    };
  }, [onClose]);
  return <div className="taskmonitor-popover" role="dialog" ref={root} tabIndex={-1} aria-label={label}
    onKeyDown={event => {
      if (event.key !== "Escape" || event.defaultPrevented || event.nativeEvent.isComposing) return;
      event.stopPropagation();
      event.preventDefault();
      onClose();
    }}>{children}</div>;
}

/** Topicbar view projection: IM/bot detail identity, workspace label/subtitle,
 *  worktree merge entry and rename gating. Pure function of the committed tab
 *  and preferences; ownership stays in the caller. */
export function buildTopicbarView(input: {
  t: Translator;
  locale: string;
  activeTab: TabMeta | undefined;
  cwd: string | undefined;
  chromeHidden: boolean;
  windowsBrand: boolean;
  automationReturn: boolean;
  sidebar: { title: string; blocked: boolean; pressed: boolean; collapsed: boolean };
  rename: { editing: boolean; draft: string };
  draft?: { title: string; workspaceLabel: string };
  teamMemberName?: string;
  teamSeatLabel?: string;
}): TopicbarView {
  const { t, locale, activeTab } = input;
  const topicbarTitle = input.teamMemberName ?? input.draft?.title ?? topicDisplayTitle(activeTab);
  const topicbarWorkspaceLabel = input.teamMemberName ? input.teamSeatLabel ?? t("team.privateChat") : input.draft?.workspaceLabel ?? (activeTab ? tabWorkspaceTitle(activeTab) : "");
  const topicbarWorkspacePath = activeTab?.scope === "project" ? activeTab.workspaceRoot || input.cwd : "";
  const topicbarSubtitleVisible = Boolean(activeTab?.isolatedWorktree);
  const topicbarSubtitleTitle = topicbarWorkspacePath || topicbarWorkspaceLabel;
  const topicbarCanRename = !input.teamMemberName && !input.draft && Boolean(activeTab?.topicId);
  return {
    automationReturn: input.automationReturn,
    automationReturnLabel: locale === "en" ? "Back to automation" : "返回自动化",
    chromeHidden: input.chromeHidden,
    brand: input.windowsBrand,
    sidebar: input.sidebar,
    title: { text: topicbarTitle, hover: input.teamMemberName ?? input.draft?.title ?? topicTitle(activeTab),
      renameLabel: t("topicBar.renameSession"), editing: !input.teamMemberName && input.rename.editing, draft: input.rename.draft,
      canRename: topicbarCanRename, workspaceLabel: topicbarWorkspaceLabel },
    subtitle: { visible: topicbarSubtitleVisible, title: topicbarSubtitleTitle, worktreeTabId: activeTab?.isolatedWorktree ? activeTab.id : undefined,
      mergeLabel: t("worktree.mergeAction"), mergeTooltip: t("worktree.mergeButtonTooltip"),
      sourcePlatform: undefined, sourceLabel: "" },
  };
}

/** The topicbar actions stack: per-session actions, the dock toggle and the
 *  task-monitor popover. Pure prop-driven. */
export function TopicbarActionsStack(props: {
  t: Translator;
  activeTab: TabMeta | undefined;
  activeTabId: string | undefined;
  dismissSignal: number;
  sessionHasContent: boolean;
  exportCommands: {
    getSessionMarkdown: () => Promise<string>;
    exportSession: (format: SessionExportFormat) => Promise<void>;
  };
  terminal: { toggle: () => void; open: boolean; prefetch: () => void };
  tasksOpen: false | "session" | "all";
  setTasksOpen: (update: (open: false | "session" | "all") => false | "session" | "all") => void;
  onCloseTasks: () => void;
  onOpenTaskSession: (tabID: string, taskID: string) => Promise<boolean>;
  dockToggle: ReactNode;
}) {
  const { t, activeTab } = props;
  return (
    <div className="topicbar__actions">
      <TopicbarActionsRegion sessionIdentity={JSON.stringify([activeTab?.id ?? props.activeTabId, sessionIdentityBaseKey(activeTab), activeTab?.sessionGeneration])}
        external={shouldMountExternalOpener(activeTab) && activeTab
          ? { tabId: activeTab.id, dismissSignal: props.dismissSignal } : undefined}
        session={{
          dismissSignal: props.dismissSignal,
          sessionHasContent: props.sessionHasContent,
          getSessionMarkdown: props.exportCommands.getSessionMarkdown,
          exportSession: (format) => void props.exportCommands.exportSession(format),
          toggleTerminal: props.terminal.toggle,
          terminalOpen: props.terminal.open, prefetchTerminal: props.terminal.prefetch,
          openSessionSummary: () => props.setTasksOpen((open) => open ? false : "session"), tasksOpen: Boolean(props.tasksOpen),
        }}
      />
      {props.dockToggle}
      {props.tasksOpen && (
        <SessionSummaryPopover label={t("summary.session")} onClose={props.onCloseTasks}>
          <Suspense fallback={null}>
            <TaskMonitorPanel
              key={`${activeTab?.id || props.activeTabId || "none"}:${activeTab?.workspaceRoot || "global"}:${activeTab?.sessionPath || ""}:${props.tasksOpen}`}
              tabID={activeTab?.id || props.activeTabId || ""}
              initialOpen initialScope={props.tasksOpen || "session"}
              popover
              summaryMode
              onClose={props.onCloseTasks}
              onOpenSession={props.onOpenTaskSession}
            />
          </Suspense>
        </SessionSummaryPopover>
      )}
    </div>
  );
}
