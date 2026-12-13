// Adapted from DeepSeek Harness c291e7961a, ui-chat/TurnProcessNodeView.tsx (MIT).
import { memo } from "react";
import { CircleAlert, ChevronDown } from "lucide-react";
import type { ChatNode } from "../../lib/chatViewSource";
import { useT } from "../../lib/i18n";
import css from "./TurnProcessNodeView.styles";

export const TurnProcessNodeView = memo(function TurnProcessNodeView({ node, onToggle }: {
  node: Extract<ChatNode, { kind: "process" }>; onToggle: () => void;
}) {
  const t = useT();
  if (!node.foldable) return null;
  const labels: string[] = [];
  if (node.toolCallCount) labels.push(node.toolCallCount === 1
    ? t("chat.process.oneTool") : t("chat.process.tools", { count: node.toolCallCount }));
  if (node.messageCount) labels.push(node.messageCount === 1
    ? t("chat.process.oneMessage") : t("chat.process.messages", { count: node.messageCount }));
  if (node.subagentCount) labels.push(node.subagentCount === 1
    ? t("chat.process.oneSubagent") : t("chat.process.subagents", { count: node.subagentCount }));
  const label = t(node.collapsed ? "chat.process" : "chat.hideProcess");
  const failed = node.failureCount ? t("chat.process.failures", { count: node.failureCount }) : "";
  const description = [label, ...labels, failed].filter(Boolean).join(" · ");
  return <button type="button" className={`${css.root} chat-process`} data-open={!node.collapsed || undefined}
    title={description} aria-label={description}
    data-turn-process={node.turnKey} aria-expanded={!node.collapsed}
    onClick={event => { event.currentTarget.focus({ preventScroll: true }); onToggle(); }}>
    <ChevronDown className={css.chevron} aria-hidden="true" />
    <span className={css.label}>{labels.length ? labels.join(" · ") : label}</span>
    {failed && <span className="chat-process__failure"><CircleAlert size={13} aria-hidden="true" />{failed}</span>}
  </button>;
});
