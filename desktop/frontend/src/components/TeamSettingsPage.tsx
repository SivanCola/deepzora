import { lazy, useState, useRef, useEffect, Suspense } from "react";
import type {
  TeamAgentView as Agent,
  Group,
  TeamGroupSettings,
  TeamMutationResult,
} from "../generated/desktopContract.generated";
import type { TeamFocus, OpenTeamChat, TeamSection, TeamChatTarget } from "../lib/teamNavigation";
import { useTeamT } from "../lib/teamSettings.i18n";
import { useTeam, notifyTeamChanged } from "../lib/useTeam";
import { useSettingsExperience, SettingsFeedback } from "./SettingsExperience";
import { useTeamCardFocus } from "./useTeamCardFocus";
import { removedFromGroups, TeamRejoin, TeamMemberRemoval, TeamGroupChanges } from "./TeamMembership";
import { useTeamSave } from "../lib/useTeamSave";
import { app } from "../lib/bridge";
import { SettingsOptions } from "./SettingsOptions";
import { InlineConfirmButton } from "./InlineConfirmButton";
import { TeamTemplates } from "./TeamTemplates";
import { TeamAgentEditor, TeamGroupEditor } from "./TeamRosterEditors";
import { memberSettings } from "../lib/teamAgentSettings";
import { SettingsSection } from "./SettingsForm";
import { RefreshCw, BookOpen, Plus, ArrowUp, ArrowDown } from "lucide-react";
import { TeamAvatar } from "./TeamAvatar";
import { CopyButton } from "./CopyButton";
import { TeamActivitySettings } from "./TeamActivitySettings";
import { TeamMemorySettings } from "./TeamMemorySettings";
import { TeamScheduleSettings } from "./TeamScheduleSettings";
import { TeamSecretSettings } from "./TeamSecretSettings";
import { TeamUsageSettings } from "./TeamUsageSettings";

import "./AgentPresets.css";

import "./Team.css";

const TeamGuide = lazy(() => import("./TeamGuide"));

type Editor =
  | { kind: "guide" }
  | { kind: "template" }
  | { kind: "agent"; member?: Agent; revision: number; requiredMain: boolean }
  | { kind: "group"; group?: Group; revision: number; joining?: string };

const groupSettings = (g?: Group): TeamGroupSettings => ({
  name: g?.name ?? "",
  notice: g?.notice ?? "",
  members: g?.members ?? [],
  admin: g?.admin ?? "",
  mode: g?.mode ?? "everyone",
  relayLimit: g ? (g.relayLimit ?? 0) : 20,
  folder: g?.folder ?? "",
  pinned: g?.pinned ?? false,
  hidden: g?.hidden ?? false,
  archived: g?.archived ?? false,
});

const sections = {
  roster: "team.tabRoster",
  activity: "team.tabActivity",
  memory: "team.tabMemory",
  schedules: "team.tabSchedules",
  secrets: "team.tabSecrets",
  usage: "team.tabUsage",
} as const;

export function TeamSettingsPage({
  tabId,
  workspaceKey,
  focus,
  onOpenChat,
}: {
  tabId: string;
  workspaceKey: string;
  focus?: TeamFocus;
  onOpenChat?: OpenTeamChat;
}) {
  const t = useTeamT();
  const team = useTeam();
  const { requestLeave } = useSettingsExperience();
  const [editor, setEditor] = useState<Editor | null>(null);
  const [section, setSection] = useState<TeamSection>("roster");
  const [recordId, setRecordId] = useState<string>();
  const cards = useTeamCardFocus(undefined, !!team.view && !team.loading && !editor && section === "roster");
  const handledFocus = useRef<number | undefined>(undefined);
  const roster = team.view?.roster;
  const managers = roster?.agents.filter((a) => a.main).length ?? 0;
  const openChat: OpenTeamChat | undefined = onOpenChat ? (target) => requestLeave(() => onOpenChat(target)) : undefined;
  const showEditor = (target: TeamChatTarget) => {
    if (!roster) return;
    setNotice("");
    setActionError("");
    operation.clearError();
    setSection("roster");
    cards.focus(undefined);
    setRecordId(undefined);
    const revision = roster.revision;
    if (target.kind === "agent") {
      const member = roster.agents.find((a) => a.id === target.id);
      if (!target.id || member) {
        const requiredMain = !roster.agents.length || Boolean(member?.main && managers === 1);
        setEditor({ kind: "agent", member, revision, requiredMain });
        return;
      }
    } else {
      const group = roster.groups.find((g) => g.id === target.id);
      if (!target.id || group) {
        setEditor({ kind: "group", group, revision });
        return;
      }
    }
    setEditor(null);
    setActionError(t("team.targetGone"));
  };
  const edit = (kind: TeamChatTarget["kind"], id = "") => requestLeave(() => showEditor({ kind, id }));
  useEffect(() => {
    if (!focus || !roster || focus.requestId === handledFocus.current) return;
    handledFocus.current = focus.requestId;
    // SettingsPanel has already resolved any leave prompt for this request.
    if (focus.destination.kind === "section") {
      setEditor(null);
      setSection(focus.destination.section);
      setRecordId(focus.destination.recordId);
    } else if (team.view?.writable) showEditor(focus.destination);
    else {
      setSection("roster");
      cards.focus(focus.destination.id);
    }
  }, [focus, roster, team.view?.writable]);
  const [notice, setNotice] = useState("");
  const [savedId, setSavedId] = useState("");
  const [starter, setStarter] = useState<{ id: string; example: string }>();
  const single = roster?.agents.length === 1;
  const guide = () =>
    requestLeave(() => {
      setNotice("");
      setActionError("");
      operation.clearError();
      cards.focus(undefined);
      setSection("roster");
      setEditor({ kind: "guide" });
    });
  const templates = () =>
    requestLeave(() => {
      setNotice("");
      setActionError("");
      operation.clearError();
      cards.focus(undefined);
      setSection("roster");
      setEditor({ kind: "template" });
    });
  const [restoredId, setRestoredId] = useState("");
  const [changes, setChanges] = useState<ReturnType<typeof removedFromGroups>>([]);
  const confirmation = (id: string) =>
    notice && savedId === id ? <SettingsFeedback kind="success">{notice}</SettingsFeedback> : null;
  const [actionError, setActionError] = useState("");
  const [stopping, setStopping] = useState(false);
  const [failedTarget, setFailedTarget] = useState({ agentId: "", groupId: "" });
  const revision = team.view?.roster.revision ?? 0;
  const finish = async (result: TeamMutationResult) => {
    await team.reload();
    notifyTeamChanged();
    if (result.outcome !== "applied") return false;
    const saved = result.view.roster;
    const archived = saved.retiredAgents.find((member) => member.id === result.targetId && member.archived);
    const restored = roster?.retiredAgents.some((member) => member.id === result.targetId && member.archived);
    const target = archived ?? [...saved.agents, ...saved.groups].find((row) => row.id === result.targetId);
    if (restored || !saved.agents.some((row) => row.id === restoredId))
      setRestoredId(restored ? (result.targetId ?? "") : "");
    setChanges(archived ? removedFromGroups(roster, saved, archived.id) : []);
    setEditor(null);
    setSavedId(target?.id ?? "");
    setNotice(
      target?.name
        ? t(archived ? "team.archivedSuccess" : restored ? "team.restoredSuccess" : "team.memberSaved", {
            name: target.name,
          })
        : t("team.saved"),
    );
    if (target) cards.focus(target.id);
    return true;
  };
  const close = () => {
    setEditor(null);
    const id = editor?.kind === "agent" ? editor.member?.id : editor?.kind === "group" ? editor.group?.id : undefined;
    if (id) cards.focus(id);
  };
  const operation = useTeamSave(finish);
  const select = (next: TeamSection) => {
    if (next === section) return;
    requestLeave(() => {
      setSection(next);
      setRecordId(undefined);
      setNotice("");
      setActionError("");
      operation.clearError();
      cards.focus(undefined);
    });
  };
  const reorder = (kind: "agents" | "groups", id: string, delta: number) => {
    const roster = team.view?.roster;
    if (!roster) return;
    const agents = roster.agents.map((member) => member.id),
      groups = roster.groups.map((group) => group.id);
    const order = kind === "agents" ? agents : groups,
      index = order.indexOf(id),
      next = index + delta;
    if (index < 0 || next < 0 || next >= order.length) return;
    [order[index], order[next]] = [order[next], order[index]];
    const value = { agentIds: agents, groupIds: groups, expectedRevision: revision };
    void operation.save(value, (requestId) => app.ReorderTeam({ ...value, requestId }));
  };
  const remove = (agentId: string, groupId: string) => {
    setFailedTarget({ agentId, groupId });
    return operation.save({ agentId, groupId, revision }, (requestId) =>
      app.DeleteTeamTarget({ agentId, groupId, expectedRevision: revision, requestId }),
    );
  };
  const archive = (agentId: string) => {
    setFailedTarget({ agentId, groupId: "" });
    void operation.save({ agentId, revision, action: "archive" }, (requestId) =>
      app.ArchiveTeamAgent({ agentId, groupId: "", expectedRevision: revision, requestId }),
    );
  };
  const stopTarget = async () => {
    if (stopping || !team.view?.writable) return;
    setStopping(true);
    try {
      setActionError("");
      for (const group of team.view?.roster.groups ?? [])
        if (group.id === failedTarget.groupId || group.members.includes(failedTarget.agentId))
          await app.StopTeamGroup(group.id);
      if (failedTarget.agentId) await app.StopTeamSeat(failedTarget.agentId, "");
      operation.clearError();
      setSavedId("");
      setNotice(t("team.stopRequested"));
      await team.reload();
    } catch (cause) {
      setActionError(String(cause));
    } finally {
      setStopping(false);
    }
  };
  return (
    <section className="team-settings" aria-label={t("settings.tab.team")} aria-busy={team.loading}>
      {!editor && team.view && (
        <SettingsOptions className="team-settings__sections" layout="fill" aria-label={t("team.manage")}>
          {(Object.keys(sections) as TeamSection[]).map((key) => (
            <button key={key} aria-pressed={key === section} onClick={() => select(key)}>
              {t(sections[key])}
            </button>
          ))}
        </SettingsOptions>
      )}
      {team.error && (
        <SettingsFeedback kind="error" onRetry={() => void team.reload()}>
          {team.error}
        </SettingsFeedback>
      )}
      {!team.view && team.loading && <SettingsFeedback kind="loading" />}
      {notice && !savedId && <SettingsFeedback kind="success">{notice}</SettingsFeedback>}
      {actionError && <SettingsFeedback kind="error">{actionError}</SettingsFeedback>}
      {operation.error && (
        <SettingsFeedback kind="error">
          {operation.error === "name_taken" ? (
            <span>{t("team.restoreDuplicate")}</span>
          ) : operation.error === "busy" ? (
            t("team.busy")
          ) : operation.error === "conflict" ? (
            t("team.conflict")
          ) : (
            operation.error
          )}
        </SettingsFeedback>
      )}
      {operation.error === "busy" && (failedTarget.agentId || failedTarget.groupId) && (
        <InlineConfirmButton
          label={t("team.stopTarget")}
          confirmLabel={t("team.confirmStop")}
          cancelLabel={t("common.cancel")}
          danger
          disabled={stopping || !team.view?.writable}
          onConfirm={stopTarget}
        />
      )}
      {team.view && !team.view.writable && <SettingsFeedback kind="info">{t("team.readOnly")}</SettingsFeedback>}
      {editor?.kind === "guide" ? (
        <Suspense fallback={<SettingsFeedback kind="loading" />}>
          <TeamGuide
            writable={!!team.view?.writable}
            onBack={close}
            onTemplates={templates}
            onCreate={() => edit("agent")}
          />
        </Suspense>
      ) : editor?.kind === "template" && roster ? (
        <TeamTemplates
          roster={roster}
          writable={!!team.view?.writable}
          onCancel={close}
          onSaved={async (result, example) => {
            const applied = await finish(result);
            if (applied && result.targetId) {
              setStarter({ id: result.targetId, example });
              const name = result.view.roster.groups.find((group) => group.id === result.targetId)?.name;
              setNotice(t("team.templateCreated", { name: name ?? "" }));
            }
            return applied;
          }}
        />
      ) : editor?.kind === "agent" ? (
        <TeamAgentEditor
          onGuide={guide}
          onTemplates={templates}
          records={roster?.agents ?? []}
          writable={!!team.view?.writable}
          key={`${editor.member?.id ?? "new"}:${editor.revision}`}
          initial={{ ...memberSettings(editor.member), ...(editor.requiredMain ? { main: true } : {}) }}
          requiredMain={editor.requiredMain}
          memberID={editor.member?.id ?? ""}
          revision={editor.revision}
          tabId={tabId}
          workspaceKey={workspaceKey}
          onSaved={finish}
          onCancel={close}
          onReload={() => edit("agent", editor.member?.id)}
        />
      ) : editor?.kind === "group" ? (
        <TeamGroupEditor
          joining={editor.joining}
          records={roster?.groups ?? []}
          writable={!!team.view?.writable}
          key={`${editor.group?.id ?? "new"}:${editor.revision}`}
          initial={groupSettings(editor.group)}
          groupID={editor.group?.id ?? ""}
          revision={editor.revision}
          members={team.view?.roster.agents ?? []}
          onSaved={finish}
          onCancel={close}
          onReload={() => edit("group", editor.group?.id)}
        />
      ) : (
        team.view && (
          <>
            {section === "roster" && (
              <>
                <SettingsSection
                  title={t("team.members")}
                  description={t("team.navHint")}
                  actions={
                    <>
                      <button
                        className="btn btn--small"
                        type="button"
                        aria-label={t("summary.refresh")}
                        disabled={team.loading}
                        onClick={() => void team.reload()}
                      >
                        <RefreshCw size={14} />
                      </button>
                      <button className="btn btn--small" type="button" onClick={guide}>
                        <BookOpen size={14} aria-hidden="true" />
                        {t("team.guide")}
                      </button>
                      <button
                        className="btn btn--small"
                        type="button"
                        disabled={!team.view.writable || operation.busy}
                        onClick={templates}
                      >
                        {t("team.fromTemplate")}
                      </button>
                      {!single && (
                        <button
                          className="btn btn--small"
                          type="button"
                          disabled={!team.view.writable}
                          onClick={() => edit("agent")}
                        >
                          <Plus size={14} />
                          {t("team.newAgent")}
                        </button>
                      )}
                    </>
                  }
                >
                  {!team.view.roster.agents.length && <SettingsFeedback kind="empty">{t("team.empty")}</SettingsFeedback>}
                  <div className="cap-skills">
                    {team.view.roster.agents.map((member, index) => (
                      <article className="cap-skill-card agent-preset-row" key={member.id} {...cards.props(member.id)}>
                        <div className="agent-preset-row__head">
                          <TeamAvatar
                            name={member.name}
                            icon={member.avatar.glyph}
                            color={member.avatar.color}
                            image={member.avatar.image}
                          />
                          <h3>{member.name}</h3>
                          {member.main && <span className="cap-skill-badge">{t("team.main")}</span>}
                        </div>
                        {member.role && member.role !== member.name && (
                          <p className="cap-skill-card__desc">{member.role}</p>
                        )}
                        {confirmation(member.id)}
                        {restoredId === member.id && team.view?.writable && !operation.busy && (
                          <TeamRejoin
                            memberId={member.id}
                            roster={team.view.roster}
                            onOpenChat={openChat}
                            onReview={(group) =>
                              requestLeave(() => {
                                setNotice("");
                                operation.clearError();
                                setEditor({ kind: "group", group, revision, joining: member.id });
                              })
                            }
                          />
                        )}

                        {team.view?.seats.some((seat) => seat.agentId === member.id && seat.settingsPending) && (
                          <p role="status">{t("team.pendingConfig")}</p>
                        )}
                        <div className="agent-preset-row__actions">
                          {openChat && (
                            <button
                              type="button"
                              className={single ? "btn btn--small btn--primary" : "btn btn--small"}
                              onClick={() => openChat({ kind: "agent", id: member.id })}
                            >
                              {t(single ? "team.templateStarter" : "team.openChat")}
                            </button>
                          )}
                          {single && (
                            <button
                              className="btn btn--small"
                              type="button"
                              disabled={!team.view?.writable || operation.busy}
                              onClick={() => edit("agent")}
                            >
                              <Plus size={14} />
                              {t("team.templateSecond")}
                            </button>
                          )}
                          <button
                            className="btn btn--small"
                            type="button"
                            disabled={!team.view?.writable || operation.busy}
                            onClick={() => edit("agent", member.id)}
                          >
                            {t("common.edit")}
                          </button>
                          {!single && (
                            <>
                              <button
                                className="btn btn--small"
                                type="button"
                                aria-label={t("team.moveUp", { name: member.name })}
                                disabled={!team.view?.writable || operation.busy || index === 0}
                                onClick={() => reorder("agents", member.id, -1)}
                              >
                                <ArrowUp size={14} />
                              </button>
                              <button
                                className="btn btn--small"
                                type="button"
                                aria-label={t("team.moveDown", { name: member.name })}
                                disabled={
                                  !team.view?.writable ||
                                  operation.busy ||
                                  index === (team.view?.roster.agents.length ?? 0) - 1
                                }
                                onClick={() => reorder("agents", member.id, 1)}
                              >
                                <ArrowDown size={14} />
                              </button>
                              <TeamMemberRemoval
                                key={revision}
                                member={member}
                                groups={roster?.groups ?? []}
                                disabled={!team.view?.writable || operation.busy}
                                onlyManager={!!member.main && managers === 1}
                                onConfirm={(action) =>
                                  action === "archive" ? archive(member.id) : void remove(member.id, "")
                                }
                              />
                            </>
                          )}
                        </div>
                      </article>
                    ))}
                  </div>
                </SettingsSection>
                {team.view.roster.retiredAgents.some((member) => member.archived) && (
                  <SettingsSection title={t("team.archivedMembers")} description={t("team.restoreMemberHint")}>
                    {team.view.roster.retiredAgents
                      .filter((member) => member.archived)
                      .map((member) => (
                        <article className="cap-skill-card" key={member.id} {...cards.props(member.id)}>
                          <h3>{member.name}</h3>
                          {confirmation(member.id)}
                          {savedId === member.id && notice && <TeamGroupChanges changes={changes} onOpenChat={openChat} />}
                          <button
                            className="btn btn--small"
                            type="button"
                            disabled={!team.view?.writable || operation.busy}
                            onClick={() =>
                              void operation.save({ agentId: member.id, revision, action: "restore" }, (requestId) =>
                                app.RestoreTeamAgent({
                                  agentId: member.id,
                                  groupId: "",
                                  expectedRevision: revision,
                                  requestId,
                                }),
                              )
                            }
                          >
                            {t("team.restoreMember")}
                          </button>
                        </article>
                      ))}
                  </SettingsSection>
                )}
                <SettingsSection
                  title={t("team.groups")}
                  description={
                    team.view.roster.agents.length < 2 ? (
                      <span id="team-min-members">{t("team.minMembers")}</span>
                    ) : undefined
                  }
                  actions={
                    <button
                      className="btn btn--small"
                      type="button"
                      aria-describedby={team.view.roster.agents.length < 2 ? "team-min-members" : undefined}
                      disabled={!team.view.writable || team.view.roster.agents.length < 2}
                      onClick={() => edit("group")}
                    >
                      <Plus size={14} />
                      {t("team.newGroup")}
                    </button>
                  }
                >
                  <div className="cap-skills">
                    {team.view.roster.groups.map((group, index) => (
                      <article className="cap-skill-card" key={group.id} {...cards.props(group.id)}>
                        <h3>{group.name}</h3>
                        {confirmation(group.id)}
                        {starter?.id === group.id && savedId === group.id && (
                          <div className="team-settings__preview team-template__example">
                            <p>
                              <strong>{t("team.templateTask")}</strong>
                              <br />
                              {starter.example}
                            </p>
                            <CopyButton text={starter.example} className="btn btn--small" label={t("common.copy")} />
                          </div>
                        )}
                        <p>
                          {t("team.rosterStatus", {
                            count: group.members.length,
                            mode: t(group.mode === "admin" ? "team.modeAdmin" : "team.modeEveryone"),
                          })}
                          {group.relayLimit !== 20 &&
                            " · " +
                              t(group.relayLimit ? "team.relayFixed" : "team.relayAutomatic", {
                                count: group.relayLimit || 3 * group.members.length,
                              })}
                        </p>
                        {group.notice && <p>{group.notice}</p>}
                        <p>
                          {group.members
                            .map((id) => team.view?.roster.agents.find((a) => a.id === id)?.name ?? id)
                            .join(" · ")}
                        </p>
                        {group.archived && <span>{t("team.archived")}</span>}
                        <div className="agent-preset-row__actions">
                          {openChat && (
                            <button
                              className={starter?.id === group.id ? "btn btn--small btn--primary" : "btn btn--small"}
                              type="button"
                              onClick={() => openChat({ kind: "group", id: group.id })}
                            >
                              {t(starter?.id === group.id ? "team.templateGroupOpen" : "team.openChat")}
                            </button>
                          )}
                          <button
                            className="btn btn--small"
                            type="button"
                            disabled={!team.view?.writable || operation.busy}
                            onClick={() => edit("group", group.id)}
                          >
                            {t("common.edit")}
                          </button>
                          <button
                            className="btn btn--small"
                            type="button"
                            aria-label={t("team.moveUp", { name: group.name ?? group.id })}
                            disabled={!team.view?.writable || operation.busy || index === 0}
                            onClick={() => reorder("groups", group.id, -1)}
                          >
                            <ArrowUp size={14} />
                          </button>
                          <button
                            className="btn btn--small"
                            type="button"
                            aria-label={t("team.moveDown", { name: group.name ?? group.id })}
                            disabled={
                              !team.view?.writable || operation.busy || index === (team.view?.roster.groups.length ?? 0) - 1
                            }
                            onClick={() => reorder("groups", group.id, 1)}
                          >
                            <ArrowDown size={14} />
                          </button>
                          <InlineConfirmButton
                            label={t("common.delete")}
                            confirmLabel={t("team.confirmDelete", { name: group.name ?? group.id })}
                            cancelLabel={t("common.cancel")}
                            disabled={!team.view?.writable || operation.busy}
                            danger
                            onConfirm={async () => {
                              await remove("", group.id);
                            }}
                          />
                        </div>
                      </article>
                    ))}
                  </div>
                </SettingsSection>
              </>
            )}
            {section === "activity" && (
              <TeamActivitySettings team={team.view} onOpenChat={openChat} reload={team.reload} recordId={recordId} />
            )}
            {section === "memory" && <TeamMemorySettings team={team.view} reload={team.reload} />}
            {section === "schedules" && <TeamScheduleSettings team={team.view} onOpenChat={openChat} recordId={recordId} />}
            {section === "secrets" && <TeamSecretSettings team={team.view} recordId={recordId} />}
            {section === "usage" && <TeamUsageSettings team={team.view} />}
          </>
        )
      )}
    </section>
  );
}
