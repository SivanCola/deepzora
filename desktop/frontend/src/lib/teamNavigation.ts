import type { ChatSource } from "./chatViewSource";

export type TeamDeliveryTarget =
  | { kind: "request" | "reply"; id: string }
  | { kind: "schedule"; id: string; occurrence: string };
export type TeamDeliveryIntent = { requestId: number; chatId: string; delivery: TeamDeliveryTarget };
export type TeamChatTarget = { kind: "agent" | "group"; id: string; delivery?: TeamDeliveryTarget };
export type TeamSection = "roster" | "activity" | "memory" | "schedules" | "secrets" | "usage";
export type TeamDestination = TeamChatTarget | { kind: "section"; section: TeamSection; recordId?: string };
export type TeamFocus = { target: "team"; requestId: number; destination: TeamDestination };
export type OpenTeamChat = (target: TeamChatTarget) => void;

export function mountedDeliveryKey(order: readonly string[], source: ChatSource, entry: {messageId: string; delivery?: TeamDeliveryTarget}) {
  const target = entry.delivery;
  if (!target) return;
  return order.find((key) => {
    const node = source.getNodeSnapshot(key);
    const input = node?.kind === "notice" ? node.item.teamInput : undefined;
    if (!input || input.kind !== target.kind) return false;
    if (target.kind === "schedule" && input.kind === "schedule") {
      return input.id === target.id && (input.occurrence
        ? input.occurrence === target.occurrence
        : key === `he:m:${entry.messageId}`);
    }
    return input.kind !== "schedule" && input.exchange === target.id && key === `he:m:${entry.messageId}`;
  });
}
