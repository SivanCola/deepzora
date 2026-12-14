import { useId, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent } from "react";
import { History, Inbox } from "lucide-react";
import { useT } from "../lib/i18n";
import { projectSessionExcluded, projectSessionIdentity } from "../lib/projectSessionIdentity";
import { pendingProjectSessions, shortcutWorkspace } from "../lib/projectShortcuts";
import { runtimeStateStore } from "../lib/runtimeStateStore";
import { topicActivityAt, topicActivityLabel, topicIsActive, topicStatusLabel } from "../lib/projectTreeTopic";
import { defaultWorkspaceTitle } from "../lib/sessionTitles";
import type { ProjectNode } from "../lib/types";
import { RecentProjectSessions } from "./RecentProjectSessions";
import "./ProjectShortcuts.css";

type Mode = "recent" | "attention";
type Props = {
  tree: ProjectNode[];
  activeScope?: string;
  activeWorkspaceRoot?: string;
  activeTopicId?: string;
  activeSessionPath?: string;
  refreshKey?: string;
  excluded: () => ReadonlySet<string>;
  onChoose: (node: ProjectNode) => void;
};

function folderLabel(folder: ProjectNode) {
  return folder.kind === "global_folder" ? defaultWorkspaceTitle(folder.label) : folder.label || folder.root;
}

function runtimeTopics() {
  return runtimeStateStore.getFailed() ? null : runtimeStateStore.getSnapshot()?.topics;
}

export function ProjectShortcuts({
  tree, activeScope, activeWorkspaceRoot, activeTopicId, activeSessionPath, refreshKey, excluded, onChoose,
}: Props) {
  const t = useT();
  const [selection, setMode] = useState<Mode>();
  const [chosen, setChosen] = useState<string>();
  const opener = useRef<HTMLButtonElement | null>(null);
  const id = useId();
  const folders = useMemo(() => tree.filter(node => node.kind === "project" || node.kind === "global_folder"), [tree]);
  const folder = folders.find(n => n.key === chosen) ?? shortcutWorkspace(folders, activeScope, activeWorkspaceRoot);
  const mode = selection === "recent" && !folder ? undefined : selection;
  const topics = useSyncExternalStore(runtimeStateStore.subscribe, runtimeTopics, runtimeTopics);
  const candidates = useMemo(() => topics === null ? [] : pendingProjectSessions(tree, topics), [tree, topics]);
  const hidden = candidates.length || mode === "recent" ? excluded() : undefined;
  const visible = (node: ProjectNode) => !hidden?.size || !projectSessionExcluded(node, hidden);
  const pending = candidates.filter(visible);
  const recentLabel = t("projectTree.recentIn", { name: (folder && folderLabel(folder)) || t("projectTree.workspaceTitle") });
  const toggle = (next: Mode, button: HTMLButtonElement) => {
    opener.current = button;
    setChosen(undefined);
    setMode(previous => previous === next ? undefined : next);
  };
  const close = () => {
    setMode(undefined);
    opener.current?.focus({ preventScroll: true });
  };
  const navigate = (event: KeyboardEvent<HTMLElement>) => {
    if (!mode || event.nativeEvent.isComposing || event.defaultPrevented) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close();
      return;
    }
    if ((event.target as HTMLElement).tagName === "SELECT" || !["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    const rows = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>(".project-shortcuts__panel button"));
    if (!rows.length) return;
    const index = rows.indexOf(event.target as HTMLButtonElement);
    const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1
      : event.key === "ArrowDown" ? (index + 1) % rows.length : index <= 0 ? rows.length - 1 : index - 1;
    event.preventDefault();
    event.stopPropagation();
    rows[next].focus();
  };
  const renderRows = (items: ProjectNode[]) => {
    return items.map(node => {
      const global = node.kind.startsWith("global_");
      const project = mode === "attention" && folders.find(f => global
        ? f.kind === "global_folder" : f.kind === "project" && f.root === node.root);
      const workspace = mode === "attention" && (project ? folderLabel(project) : global ? defaultWorkspaceTitle() : node.root);
      const time = topicActivityAt(node);
      const detail = mode === "attention" ? topicStatusLabel(node, t) : time ? topicActivityLabel(time, t, true) : "";
      const title = node.label?.replace(/^●\s*/, "") || node.topicId || t("history.emptySession");
      return <button key={projectSessionIdentity(node)} className="project-shortcuts__item" type="button"
        aria-current={topicIsActive(node, activeScope, activeWorkspaceRoot, activeTopicId, activeSessionPath) ? "page" : undefined}
        title={[title, workspace, detail].filter(Boolean).join(" · ")}
        onClick={() => { close(); onChoose(node); }}>
        <span>{title}{workspace && <small>{workspace}</small>}</span>
        {detail && <small>{detail}</small>}
      </button>;
    });
  };
  if (!folders.length && !pending.length) return null;
  return <div className="project-shortcuts" onKeyDown={navigate}>
    <div className="project-shortcuts__buttons">
      {folder && <button type="button" aria-label={recentLabel} aria-expanded={mode === "recent"}
        aria-controls={mode === "recent" ? id : undefined} onClick={e => toggle("recent", e.currentTarget)}>
        <History size={15} aria-hidden="true" />{t("projectTree.recent")}
      </button>}
      <button type="button" aria-expanded={mode === "attention"} title={t("projectTree.allAttention")}
        aria-controls={mode === "attention" ? id : undefined} onClick={e => toggle("attention", e.currentTarget)}>
        <Inbox size={15} aria-hidden="true" />{t("projectTree.attention")}
        {pending.length > 0 && <strong>{pending.length}</strong>}
      </button>
    </div>
    {mode && <section id={id} className="project-shortcuts__panel"
      aria-label={mode === "recent" ? recentLabel : t("projectTree.allAttention")}>
      {mode === "recent" && folder ? <>
        {folders.length > 1
          ? <select value={folder.key} aria-label={t("projectTree.workspaceTitle")} onChange={e => setChosen(e.target.value)}>
            {folders.map(n => <option key={n.key} value={n.key}>{folderLabel(n)}</option>)}
          </select>
          : <div className="project-shortcuts__heading">{folderLabel(folder)}</div>}
        <RecentProjectSessions key={folder.key} folder={folder} refreshKey={refreshKey}
          renderRows={rows => renderRows(rows.filter(visible))} />
      </> : pending.length ? renderRows(pending) :
        <p role="status">{t(topics === null ? "runtime.unknown" : "projectTree.noAttention")}</p>}
    </section>}
  </div>;
}
