import { createContext, useContext, useState, type ReactNode } from "react";
import type { TeamView } from "../generated/desktopContract.generated";
import { useT } from "../lib/i18n";
import { canOpenTeamChat, exchangeRecipient, exchangeReference, exchangeSource, exchangeStatus, teamName } from "../lib/teamActivity";
import type { TeamInput } from "../lib/teamInput";
import type { OpenTeamChat, TeamChatTarget, TeamDeliveryIntent, TeamSection } from "../lib/teamNavigation";
import "./Team.css";

type Navigation = {
  team: TeamView | null;
  intent?: TeamDeliveryIntent;
  openChat: OpenTeamChat;
  openSection: (section: TeamSection, recordId: string) => void;
};
export const TeamDeliveryContext = createContext<(Navigation & { statusHost: HTMLDivElement | null }) | null>(null);

// Empty conversations hide the transcript and make it inert. Keep retry and
// dismissal in the visible chat pane even before the first delivery arrives.
export function TeamDeliveryProvider({ value, children }: { value: Navigation; children: ReactNode }) {
  const [statusHost, setStatusHost] = useState<HTMLDivElement | null>(null);
  return <TeamDeliveryContext.Provider value={{...value, statusHost}}>
    {value.intent && <div ref={setStatusHost} className="team-delivery-host" />}
    {children}
  </TeamDeliveryContext.Provider>;
}

export function TeamDelivery({ input, text, createdAt }: { input: TeamInput; text: string; createdAt?: number }) {
  const t = useT();
  const navigation = useContext(TeamDeliveryContext);
  const team = navigation?.team;
  const schedule = input.kind === "schedule";
  const request = input.kind === "request";
  const timestamp = createdAt ? new Date(createdAt) : null;
  const exchange = !schedule ? team?.exchanges?.find((x) => x.id === input.exchange) : undefined;
  const sender: TeamChatTarget | undefined = schedule ? undefined : { kind: "agent", id: input.agent };
  const name =
    team && sender && canOpenTeamChat(team, sender) ? teamName(team, sender, t) : input.name || t("team.member");
  const target = input.kind === "reply" ? exchangeRecipient(input.agent, input.exchange)
    : request && exchange ? exchangeSource(exchange) : sender;
  const title = t(schedule ? "team.activityScheduled" : request ? "team.activityRequest" : "team.activityAnswer", {
    name,
  });
  const routing = schedule
    ? ""
    : request
      ? input.replyTo === "user"
        ? t("team.activityToUser")
        : t("team.activityToMember", { name })
      : exchangeStatus(input.status, t);
  return (
    <article className="team-delivery" data-team-input={input.kind} tabIndex={-1} aria-label={title}>
      <header>
        <strong>{title}</strong>
        {!schedule && <span className="team-exchange-ref">{exchangeReference(input.exchange)}</span>}
        {request && exchange?.group && team && target && (
          <span>{t("team.activityFromGroup", { name: teamName(team, target, t) })}</span>
        )}
        {routing && <span>{routing}</span>}
        {timestamp && Number.isFinite(timestamp.getTime()) && (
          <time dateTime={timestamp.toISOString()}>{timestamp.toLocaleString()}</time>
        )}
      </header>
      <p>{text || t("team.activityNoAnswer")}</p>
      {navigation && (
        <footer>
          {target && team && canOpenTeamChat(team, target) && (
            <button className="btn btn--small" type="button" onClick={() => navigation.openChat(target)}>
              {t(request ? (exchange ? "team.activitySource" : "team.senderChat") : "team.activityRecipient")} ·{" "}
              {teamName(team, target, t)}
            </button>
          )}
          <button
            className="btn btn--small"
            type="button"
            onClick={() =>
              navigation.openSection(schedule ? "schedules" : "activity", schedule ? input.id : input.exchange)
            }
          >
            {t(schedule ? "team.viewSchedules" : "team.tabActivity")}
          </button>
        </footer>
      )}
    </article>
  );
}
