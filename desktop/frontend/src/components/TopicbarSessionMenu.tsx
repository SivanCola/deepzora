import { useEffect, useRef } from "react";
import { Activity, FileDown, FileImage, FileJson, FileSearch, FileText } from "lucide-react";
import { t } from "../lib/i18n";
import { useToast } from "../lib/toast";
import { CopyButton } from "./CopyButton";
import type { TopicbarSessionActionsProps } from "./TopicbarSessionActions";

type Props = Pick<TopicbarSessionActionsProps,
  "exportSession" | "getSessionMarkdown" | "openSessionSummary" | "tasksOpen" | "sessionHasContent"> & {
  initialFocus: "first" | "last";
  summaryLabel: string;
  onClose: (restoreFocus: boolean) => void;
};

export function TopicbarSessionMenu({
  initialFocus, exportSession, getSessionMarkdown, onClose, summaryLabel, openSessionSummary, tasksOpen, sessionHasContent,
}: Props) {
  const menuRef = useRef<HTMLDivElement>(null);
  const { showToast } = useToast();
  useEffect(() => {
    const items = menuRef.current?.querySelectorAll<HTMLButtonElement>("button");
    if (items) (initialFocus === "last" ? items[items.length - 1] : items[0])?.focus();
  }, [initialFocus]);

  return (
    <div ref={menuRef} className="topicbar__export-menu" role="menu" aria-label={t("topicBar.moreActions")}
      onKeyDown={(event) => {
        if (event.nativeEvent.isComposing || event.defaultPrevented) return;
        if (event.key === "Tab") {
          onClose(true);
          return;
        }
        if (event.key === "Escape") {
          event.preventDefault();
          event.stopPropagation();
          onClose(true);
          return;
        }
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        event.preventDefault();
        event.stopPropagation();
        const items = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>("button"));
        const current = items.indexOf(document.activeElement as HTMLButtonElement);
        const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
          : (current + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
        items[next]?.focus();
      }}
    >
      <button type="button" role="menuitem" tabIndex={-1} aria-haspopup="dialog" aria-expanded={tasksOpen}
        onClick={() => { onClose(true); openSessionSummary(); }}>
        <Activity size={14} aria-hidden="true" /><span>{summaryLabel}</span>
      </button>
      {sessionHasContent ? <>
        <CopyButton getText={getSessionMarkdown} label={t("topicBar.copyAll")} menuAction={{
          onCopied: () => { onClose(true); showToast(t("msg.copied"), "info"); },
        }} />
        <div role="separator" />
        {([
          ["markdown", FileText, t("topicBar.exportMarkdown")],
          ["json", FileJson, t("topicBar.exportJson")],
          ["pdf", FileDown, t("topicBar.exportPdf")],
          ["image", FileImage, t("topicBar.exportImage")],
          ["diagnostic", FileSearch, t("topicBar.exportDiagnostic")],
        ] as const).map(([format, Icon, label]) => (
          <button key={format} tabIndex={-1} type="button" role="menuitem" onClick={() => {
            onClose(true);
            exportSession(format);
          }}>
            <Icon size={13} /><span>{label}</span>
          </button>
        ))}
      </> : <p>{t("topicBar.emptyActions")}</p>}
    </div>
  );
}
