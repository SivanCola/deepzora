import type { TeamExchangeView, TeamView } from "../generated/desktopContract.generated";
import type { Translator } from "./i18n";
import type { TeamChatTarget } from "./teamNavigation";
import type { WireDecisionReceipt } from "./types";

// The transcript and the approval card should name the same operation alike.
const teamToolLabels = {
  list_agents: "team.toolRoster",
  message_agent: "team.toolMessage",
  post_to_group: "team.toolGroupPost",
  pass_turn: "team.toolPass",
  hand_turn: "team.toolHand",
  read_group: "team.toolReadGroup",
  read_shared_memory: "team.toolReadMemory",
  remember_shared: "team.toolMemory",
  request_secret: "team.toolRequestSecret",
  create_agent: "team.newAgent",
  update_agent: "team.toolSettings",
  stop_agent: "team.toolStopAgent",
  create_group: "team.newGroup",
  update_group: "team.toolUpdateGroup",
  delete_group: "team.toolDeleteGroup",
  team_shared_memory: "team.toolMemory",
  team_change: "team.toolSettings",
} as const;

export function teamToolLabel(name: string, t: Translator) {
  return Object.prototype.hasOwnProperty.call(teamToolLabels, name)
    ? t(teamToolLabels[name as keyof typeof teamToolLabels])
    : "";
}

export function isTeamDecision(receipt?: WireDecisionReceipt): receipt is WireDecisionReceipt & {tool:"team_shared_memory" | "team_change"} {
  return receipt?.tool === "team_shared_memory" || receipt?.tool === "team_change";
}

export function teamDecisionMessage(tool: string, allowed: boolean, t: Translator) {
  const memory = tool === "team_shared_memory";
  return allowed
    ? `${t("notice.decisionAllowOnce")} · ${t(memory ? "team.toolMemory" : "team.toolSettings")}`
    : t(memory ? "team.memoryDeclined" : "team.changeDeclined");
}

// A refusal is a deliberate outcome. Never interpret a model's prose or
// unrelated tool output as a user decision.
export function declinedTeamTool(item: { name: string; status: string; error?: string; output?: string }) {
  if (item.status !== "error" || !["remember_shared", "create_agent", "update_agent"].includes(item.name)) return false;
  return [item.error, item.output].some((text) => /^(?:error:\s*)?team\.declined:/.test(text?.trim() ?? ""));
}

export function teamMemoryNote(text: string, t: Translator) {
  if (text === "Shared memory updated. Review the entry in Team settings.") return t("team.memoryUpdated");
  const review = /^Memory review: (\d+) added, (\d+) updated, (\d+) archived\. Review the entries in Team settings\.$/.exec(text);
  return review ? t("team.memoryReviewed", { added: review[1], updated: review[2], archived: review[3] }) : text;
}

export function isPendingExchange(x: TeamExchangeView) {
  return (
    x.state === "queued" ||
    x.state === "delivered" ||
    x.state === "waiting_children" ||
    (x.state === "replied" && x.replyTo === "me" && !x.returned)
  );
}

export function exchangeStatus(state: string, t: Translator, exchange?: TeamExchangeView): string {
  switch (state) {
    case "queued":
      return t("team.activityQueued");
    case "delivered":
      return t("team.activityDelivered");
    case "waiting_children":
      return t("team.activityWaiting");
    case "replied":
      if (exchange?.replyTo === "me")
        return t(exchange.returned ? "team.activityReturned" : "team.activityReturning");
      return t("team.activityReplied");
    case "failed":
      return t("team.activityFailed");
    case "stopped":
      return t("team.activityStopped");
    case "interrupted":
      return t("team.activityInterrupted");
    default:
      return t("team.activityError");
  }
}

export function teamName(team: TeamView, target: TeamChatTarget, t: Translator) {
  const { agents, retiredAgents, groups, retiredGroups } = team.roster;
  if (target.kind === "group")
    return [...groups, ...retiredGroups].find((g) => g.id === target.id)?.name || t("team.activityRemovedGroup");
  return target.id === "user"
    ? t("team.you")
    : [...agents, ...retiredAgents].find((a) => a.id === target.id)?.name || t("team.activityOther");
}

export function canOpenTeamChat(team: TeamView, target: TeamChatTarget) {
  return target.kind === "group"
    ? team.roster.groups.some((g) => g.id === target.id) || team.roster.retiredGroups.some(g => g.id === target.id)
    : team.roster.agents.some((a) => a.id === target.id);
}

export function exchangeSource(x: TeamExchangeView): TeamChatTarget {
  if (x.group) return { kind: "group", id: x.group };
  return x.returned && x.replyTo === "me"
    ? { kind: "agent", id: x.from, delivery: { kind: "reply", id: x.id } }
    : { kind: "agent", id: x.from };
}

export function exchangeRecipient(agent: string, exchange: string): TeamChatTarget {
  return { kind: "agent", id: agent, delivery: { kind: "request", id: exchange } };
}

// The same short reference is visible in both conversations and in activity.
// Never copy a private prompt or reply into a shared activity summary.
export function exchangeReference(id: string) {
  return "#" + id.replace(/^x-/, "").slice(0, 8).toUpperCase();
}
