import type { TeamView, TeamExchangeView } from "../generated/desktopContract.generated";
import { useT } from "../lib/i18n";
import { canOpenTeamChat, exchangeRecipient, exchangeReference, exchangeSource, exchangeStatus, isPendingExchange, teamName } from "../lib/teamActivity";
import type { OpenTeamChat, TeamChatTarget } from "../lib/teamNavigation";
import { SettingsFeedback } from "./SettingsExperience";
import { useTeamCardFocus } from "./useTeamCardFocus";
import { SettingsSection } from "./SettingsForm";

type Props = { recordId?: string; team: TeamView; onOpenChat?: OpenTeamChat; reload: () => Promise<void> };

export function TeamActivitySettings({ team, onOpenChat, reload, recordId }: Props) {
  const t = useT();
  const focus = useTeamCardFocus(recordId, !team.exchangesUnavailable);
  const exchanges = team.exchanges ?? [];
  const pending = exchanges.filter(isPendingExchange);
  const settled = exchanges.filter((x) => !isPendingExchange(x));
  const live = team.seats.filter((s) => s.work.running || s.work.pendingPrompt || s.work.jobs.length);
  const paused = team.groupStatus.filter((g) => g.parked?.length);
  const name = (target: TeamChatTarget) => teamName(team, target, t);
  const open = (target: TeamChatTarget, label: string) =>
    onOpenChat &&
    canOpenTeamChat(team, target) && (
      <button type="button" className="btn btn--small" onClick={() => onOpenChat(target)}
        aria-label={target.delivery ? `${label} · ${name(target)} ${exchangeReference(target.delivery.id)}` : undefined}>
        {label}
      </button>
    );
  const row = (x: TeamExchangeView) => {
    const recipient = exchangeRecipient(x.to, x.id);
    const source = exchangeSource(x);
    return (
      <article className="cap-skill-card team-activity" key={x.id} {...focus.props(x.id)}>
        <h3>
          {name({ kind: "agent", id: x.from })} → {name(recipient)}
          {" "}<span className="team-exchange-ref">{exchangeReference(x.id)}</span>
        </h3>
        <p>
          {[
            x.parent ? t("team.activityParent") : "",
            x.group ? t("team.activityFromGroup", { name: name(source) }) : "",
            t(x.replyTo === "user" ? "team.activityToUser" : "team.activityToSender"),
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
        <p className="team-settings__hint">
          {exchangeStatus(x.state, t, x)} · <time dateTime={x.at}>{new Date(x.at).toLocaleString()}</time>
        </p>
        <div className="agent-preset-row__actions">
          {open(recipient, t("team.activityRecipient"))}
          {open(source, t("team.activitySource"))}
        </div>
      </article>
    );
  };
  return (
    <>
      <SettingsSection
        title={t("team.activityLive")}
        description={t("team.activityHint")}
        actions={
          <button type="button" className="btn btn--small" onClick={() => void reload()}>
            {t("summary.refresh")}
          </button>
        }
      >
        {focus.missing && <SettingsFeedback kind="info">{t("team.recordUnavailable")}</SettingsFeedback>}
        {team.exchangesUnavailable && (
          <SettingsFeedback kind="error" onRetry={() => void reload()}>
            {t("team.activityError")}
          </SettingsFeedback>
        )}
        {!live.length && !paused.length && !pending.length && !team.exchangesUnavailable && (
          <SettingsFeedback kind="empty">
            {exchanges.length ? t("team.idle") : t("team.activityEmpty")}
          </SettingsFeedback>
        )}
        {live.map((s) => {
          const member: TeamChatTarget = { kind: "agent", id: s.agentId };
          const seat: TeamChatTarget = s.groupId ? { kind: "group", id: s.groupId } : member;
          return (
            <div className="team-activity__seat" key={s.tabId}>
              <span>
                {name(member)} · {s.groupId ? name(seat) : t("team.privateChat")} ·{" "}
                {t(s.work.pendingPrompt ? "team.approval" : "team.running")}
              </span>
              {open(seat, t("team.openChat"))}
            </div>
          );
        })}
        {paused.map((g) => {
          const target: TeamChatTarget = { kind: "group", id: g.groupId };
          return (
            <div className="team-activity__seat" key={g.groupId}>
              <span>
                {name(target)} · {t("team.activityPendingGroup")}
              </span>
              {open(target, t("team.openChat"))}
            </div>
          );
        })}
        {pending.map(row)}
      </SettingsSection>
      {!!settled.length && <SettingsSection title={t("team.activityRecent")}>{settled.map(row)}</SettingsSection>}
    </>
  );
}
