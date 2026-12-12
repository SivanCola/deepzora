import { useId, useRef, useState } from "react";
import type { Group, TeamAgentView, TeamRosterView } from "../generated/desktopContract.generated";
import { useT } from "../lib/i18n";
import type { OpenTeamChat } from "../lib/teamNavigation";
import { SettingsFeedback } from "./SettingsExperience";

type Change = "archive" | "delete";

export function TeamMemberRemoval({ member, groups, disabled, onlyManager, onConfirm }: {
  member: TeamAgentView;
  groups: Group[];
  disabled: boolean;
  onlyManager: boolean;
  onConfirm: (action: Change) => void;
}) {
  const t = useT();
  const [change, setChange] = useState<Change>();
  const id = useId();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const cancel = () => {
    setChange(undefined);
    trigger.current?.focus();
  };
  const affected = groups.filter(group => group.members.includes(member.id));
  const archive = change === "archive";
  const button = (action: Change) => (
    <button type="button" className="btn btn--small" disabled={disabled || onlyManager}
      title={onlyManager ? t("team.onlyMain") : undefined} aria-expanded={change === action}
      aria-controls={change === action ? id : undefined}
      onClick={event => {
        trigger.current = event.currentTarget;
        setChange(action === change ? undefined : action);
      }}>
      {t(action === "archive" ? "team.archiveMember" : "common.delete")}
    </button>
  );
  return <>
    {button("archive")}
    {button("delete")}
    {onlyManager && <span className="team-settings__hint">{t("team.onlyMain")}</span>}
    {change && <div id={id} className="team-membership" role="group" aria-labelledby={id + "-title"}
      onKeyDown={event => {
        if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); cancel(); }
      }}>
      <SettingsFeedback kind="info">
        <span id={id + "-title"}>{t(archive ? "team.archiveWarning" : "team.deleteWarning", {name:member.name})}</span>
        {!!affected.length && <ul>{affected.map(group =>
          <li key={group.id}>{t(group.members.length <= 2 ? "team.impactReadOnly"
            : group.admin === member.id ? "team.impactAdmin" : "team.impactLeave",
            {name:group.name || group.id, count:group.members.length - 1})}</li>
        )}</ul>}
      </SettingsFeedback>
      <div className="agent-preset-row__actions">
        <button type="button" autoFocus className="btn btn--small" onClick={cancel}>{t("common.cancel")}</button>
        <button type="button" className="btn btn--small btn--danger" disabled={disabled || onlyManager}
          onClick={() => { setChange(undefined); onConfirm(change); }}>
          {archive ? t("team.confirmArchive") : t("team.confirmDelete", {name:member.name})}
        </button>
      </div>
    </div>}
  </>;
}

export function TeamRejoin({ memberId, roster, onReview, onOpenChat }: {
  memberId: string;
  roster: TeamRosterView;
  onReview: (group: Group) => void;
  onOpenChat?: OpenTeamChat;
}) {
  const t = useT();
  const available = roster.groups.filter(g => !g.archived && !g.members.includes(memberId) && g.members.length < 12);
  const history = roster.retiredGroups.filter(g => g.members.includes(memberId));
  if (!available.length && !(history.length && onOpenChat)) return null;
  return <details className="team-settings__options">
    <summary>{t("team.reviewGroups")}</summary>
    <p className="team-settings__hint">{t("team.rejoinHint")}</p>
    <div className="agent-preset-row__actions">
      {available.map(g => <button type="button" className="btn btn--small" key={g.id} onClick={() => onReview(g)}>
        {t("team.reviewJoin", {name:g.name || g.id})}
      </button>)}
      {onOpenChat && history.map(g => <button type="button" className="btn btn--small" key={g.id}
        onClick={() => onOpenChat({kind:"group", id:g.id})}>
        {t("team.viewGroupHistory", {name:g.name || g.id})}
      </button>)}
    </div>
  </details>;
}

// Compare the committed roster with the one the user reviewed. A retired
// conversation keeps its original membership for reading old messages.
export function removedFromGroups(before: TeamRosterView | undefined, saved: TeamRosterView, memberId: string) {
  const affected: { group: Group; retired: boolean; lostAdmin: boolean }[] = [];
  for (const previous of before?.groups ?? []) {
    if (!previous.members.includes(memberId)) continue;
    const current = saved.groups.find(g => g.id === previous.id);
    const group = current ?? saved.retiredGroups.find(g => g.id === previous.id);
    if (group && !current?.members.includes(memberId)) {
      affected.push({ group, retired: !current, lostAdmin: previous.admin === memberId && !group.admin });
    }
  }
  return affected;
}

export function TeamGroupChanges({ changes, onOpenChat }: {
  changes: ReturnType<typeof removedFromGroups>;
  onOpenChat?: OpenTeamChat;
}) {
  const t = useT();
  if (!changes.length) return null;
  return <div className="team-membership">
    <ul>{changes.map(({ group, retired, lostAdmin }) => {
      const name = group.name || group.id;
      return <li key={group.id}>
        {t(retired ? "team.changedReadOnly" : lostAdmin ? "team.changedAdmin" : "team.changedMembers",
          {name, count:group.members.length})}
        {onOpenChat && <button type="button" className="btn btn--small"
          onClick={() => onOpenChat({kind:"group", id:group.id})}>
          {t("team.viewGroupHistory", {name})}
        </button>}
      </li>;
    })}</ul>
  </div>;
}
