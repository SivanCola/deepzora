import type { TeamExchangeView, TeamView } from "../generated/desktopContract.generated";
import type { Translator } from "./i18n";
import type { TeamChatTarget } from "./teamNavigation";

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
    ? team.roster.groups.some((g) => g.id === target.id)
    : team.roster.agents.some((a) => a.id === target.id);
}

export function exchangeSource(x: TeamExchangeView): TeamChatTarget {
  return x.group ? { kind: "group", id: x.group } : { kind: "agent", id: x.from };
}
