import { useRef, useState } from "react";
import { Users } from "lucide-react";
import { composerEnterAction, isImeKeyEvent } from "../lib/composerKeyboard";
import { detectShortcutPlatform, useShortcutComboLabel } from "../lib/keyboardShortcuts";
import type { TeamGroupDraft } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import { type useTeam, notifyTeamChanged } from "../lib/useTeam";
import { useTeamGroupHistory } from "../lib/useTeamGroupHistory";
import { TeamGroupProjection } from "../lib/teamGroupProjection";
import { clearSubmittedTeamDraft, flushTeamDraft, trackTeamSubmission, useTeamDraft } from "../store/teamComposer";
import { Transcript } from "./Transcript";
import { SettingsFeedback } from "./SettingsExperience";
import { ErrorMessage } from "./ErrorMessage";
import { InlineConfirmButton } from "./InlineConfirmButton";
import "./Team.css";

type Props = { groupID: string; team: ReturnType<typeof useTeam>; onRevealSeat: (tabID: string) => void };

export function TeamGroupChat({ groupID, team, onRevealSeat }: Props) {
  const t = useT();
  const round = team.view?.groupStatus.find((status) => status.groupId === groupID);
  const history = useTeamGroupHistory(groupID, round?.lastSequence);
  const composing = useRef(false);
  const compositionEnd = useRef(0);
  const sendKey = useShortcutComboLabel("composer.send");
  const newlineKey = useShortcutComboLabel("composer.newline");
  const roster = team.view?.roster;
  const active = roster?.groups.find((g) => g.id === groupID);
  const group = active ?? roster?.retiredGroups.find((g) => g.id === groupID);
  const members = [...(roster?.agents ?? []), ...(roster?.retiredAgents ?? [])];
  const name = (id: string) => members.find((member) => member.id === id)?.name ?? t("team.activityOther");
  const names = (ids: string[]) => ids.map(name).join(" · ");
  const composer = useTeamDraft(groupID);
  const { draft, set: setDraft } = composer;
  const [projection] = useState(() => new TeamGroupProjection());
  const [sending, setSending] = useState(false);
  const [acting, setActing] = useState(false);
  const [error, setError] = useState("");
  const sendingRef = useRef(false);
  const invalidMention = !!group && draft.mentions.some((id) => !group.members.includes(id));
  const ambiguous = draft.everyone && !!draft.mentions.length;
  const tooLong = Array.from(draft.text).length > 8000;
  const items = projection.update(groupID, history.lines, members, t);
  const seats = team.view?.seats.filter((seat) => seat.groupId === groupID) ?? [];
  const parked = round?.parked ?? [];
  const pending = seats.filter(seat => seat.work.pendingPrompt).map(seat => seat.agentId);
  const working = round?.working?.filter(id => !pending.includes(id)) ?? [];
  const busy =
    round?.speaking ||
    round?.working?.length ||
    round?.queued?.length ||
    parked.length ||
    seats.some((seat) => seat.work.running || seat.work.pendingPrompt || seat.work.jobs.length);
  const writable = !!team.view?.writable && !!active && !active.archived;
  const editable = writable && composer.ready && !composer.error && !sending;
  const canSend = editable && draft.text.trim() && !invalidMention && !ambiguous && !tooLong;
  // Matches team.openingSpeakers. A named list speaks in selection order.
  const first = name(group?.admin || group?.members[0] || "");
  const defaultMode =
    group?.mode === "admin" && group.admin
      ? t("team.groupModeAdmin", { name: first })
      : t("team.groupModeEveryone", { name: first });
  const audience = draft.everyone
    ? t("team.groupEveryone", { name: first })
    : draft.mentions.length
      ? t("team.groupAudience", { names: names(draft.mentions) })
      : defaultMode;
  const conflict = composer.error?.includes("conflict");

  async function send() {
    if (sendingRef.current || !canSend) return;
    sendingRef.current = true;
    setSending(true);
    setError("");
    try {
      await trackTeamSubmission(groupID, async () => {
        await flushTeamDraft(groupID);
        const result = await app.SendTeamGroupMessage({
          groupId: groupID,
          requestId: draft.requestId,
          text: draft.text,
          mentions: draft.mentions,
          everyone: draft.everyone,
        });
        if (result.outcome !== "accepted") {
          setError(result.message ?? result.reason ?? t("chat.loadFailed"));
          return;
        }
        // Only clear this exact submission. Edits in a reopened chat own a new draft.
        clearSubmittedTeamDraft(groupID, draft);
        if (result.message) setError(result.message);
        notifyTeamChanged();
        await Promise.all([history.refresh(), flushTeamDraft(groupID)]);
      });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      sendingRef.current = false;
      setSending(false);
    }
  }
  async function action(operation: () => Promise<void>) {
    if (acting) return;
    try {
      setActing(true);
      setError("");
      await operation();
    } catch (cause) {
      setError(String(cause));
    } finally {
      setActing(false);
      notifyTeamChanged();
    }
  }
  const empty =
    group && !history.error ? (
      <div className="team-chat__empty">
        <Users size={26} aria-hidden="true" />
        <h2>{t("team.groupWelcome", { name: group.name || t("team.groups") })}</h2>
        <p>{names(group.members)}</p>
        {writable && <p>{t("team.groupIntro")}</p>}
      </div>
    ) : (
      <></>
    );
  return (
    <section className="team-chat" aria-label={group?.name || t("team.groups")}>
      {group?.notice && (
        <details className="team-chat__notice">
          <summary>{t("team.notice")}</summary>
          <p>{group.notice}</p>
        </details>
      )}
      {team.error && (
        <SettingsFeedback kind="error" onRetry={() => void team.reload()}>
          {team.error}
        </SettingsFeedback>
      )}
      {team.view && !group && <SettingsFeedback kind="error">{t("team.groupUnavailable")}</SettingsFeedback>}
      {!!error && (
        <div role="alert">
          <ErrorMessage error={error} />
        </div>
      )}
      {history.error && (
        <SettingsFeedback kind="error" onRetry={() => void history.refresh()}>
          {history.error === "stale_cursor" ? t("team.historyChanged") : history.error}
        </SettingsFeedback>
      )}
      {composer.error && (
        <SettingsFeedback kind="error" onRetry={conflict ? undefined : () => void composer.retry().catch(() => {})}>
          {conflict ? t("team.conflict") : composer.error}
          {conflict && (
            <InlineConfirmButton
              label={t("team.reloadSaved")}
              confirmLabel={t("team.confirmDiscardDraft")}
              cancelLabel={t("common.cancel")}
              onConfirm={() => composer.reload().catch(() => {})}
            />
          )}
        </SettingsFeedback>
      )}
      <Transcript
        geometrySessionKey={`team-group:${groupID}`}
        items={items}
        emptyState={empty}
        historyRangeLabel={t("team.groupHistoryRange", {
          start: history.lines[0]?.seq ?? 0,
          end: history.lines[history.lines.length - 1]?.seq ?? 0,
        })}
        onPrompt={(text) => {
          if (editable) setDraft({ ...draft, text });
        }}
        running={false}
        hydrating={history.loading && !items.length}
        onFollowChange={history.onFollowChange}
        hasOlderHistory={history.hasOlder}
        hasNewerHistory={history.hasNewer}
        loadingOlderHistory={history.loading}
        loadingNewerHistory={history.loading}
        onLoadOlderHistory={history.loadOlder}
        onLoadNewerHistory={history.loadNewer}
        onNavigateToTurn={history.navigate}
      />
      {busy && (
        <div className="team-chat__round">
          <div className="team-chat__state" role="status">
            {!!pending.length && <strong>{t("team.groupAwaiting", { names:names(pending) })}</strong>}
            {round?.speaking && !pending.includes(round.speaking) && <strong>{t("team.groupSpeaking", { name: name(round.speaking) })}</strong>}
            {!!round?.queued?.length && <span>{t("team.groupQueued", { names: names(round.queued) })}</span>}
            {!!working.length && <span>{t("team.groupWorking", { names: names(working) })}</span>}
            {!!parked.length && <span>{t("team.groupPaused", { names: names(parked) })}</span>}
          </div>
          <div className="team-chat__actions">
            {seats
              .filter((seat) => seat.work.pendingPrompt)
              .map((seat) => (
                <button
                  className="btn btn--small btn--primary"
                  type="button"
                  key={seat.agentId}
                  onClick={() => onRevealSeat(seat.tabId)}
                >
                  {name(seat.agentId)} · {t("team.approval")}
                </button>
              ))}
            {!!parked.length && (
              <button
                className="btn btn--small"
                type="button"
                onClick={() => void action(() => app.ContinueTeamGroup(groupID))}
                disabled={!writable || acting}
              >
                {t("team.continue")}
              </button>
            )}
            <button
              className="btn btn--small"
              type="button"
              onClick={() => void action(() => app.StopTeamGroup(groupID))}
              disabled={!team.view?.writable || acting}
            >
              {t("team.stop")}
            </button>
          </div>
        </div>
      )}
      {group && !writable && (
        <SettingsFeedback kind="info">
          {t(!active || group.archived ? "team.groupReadOnly" : "team.readOnly")}
        </SettingsFeedback>
      )}
      {group && (writable || draft.text) && (
        <form
          className="team-chat__composer"
          onSubmit={(event) => {
            event.preventDefault();
            void send();
          }}
        >
          <TeamMentions draft={draft} setDraft={setDraft} members={group.members} name={name} editable={editable} />
          {ambiguous && <SettingsFeedback kind="error">{t("team.ambiguousAudience")}</SettingsFeedback>}
          {invalidMention && (
            <SettingsFeedback kind="error">
              {t("team.invalidMention")}{" "}
              <button
                className="btn btn--small"
                type="button"
                disabled={!editable}
                onClick={() =>
                  setDraft({ ...draft, mentions: draft.mentions.filter((id) => group.members.includes(id)) })
                }
              >
                {t("team.groupDiscardMentions")}
              </button>
            </SettingsFeedback>
          )}
          {tooLong && <SettingsFeedback kind="error">{t("team.messageLimit")}</SettingsFeedback>}
          <div className="team-chat__input">
            <textarea
              id="composer-input"
              rows={2}
              maxLength={32000}
              aria-label={t("team.message")}
              aria-describedby="team-composer-hint"
              placeholder={t("team.message")}
              value={draft.text}
              readOnly={!editable}
              onChange={(event) => setDraft({ ...draft, text: event.target.value })}
              onCompositionStart={() => { composing.current = true; }}
              onCompositionEnd={() => { composing.current = false; compositionEnd.current = Date.now(); }}
              onKeyDown={(event) => {
                if (!editable || event.key !== "Enter" || isImeKeyEvent(event.nativeEvent, composing.current, compositionEnd.current)) return;
                const action = composerEnterAction(event.nativeEvent, detectShortcutPlatform());
                if (action === "newline-native") return;
                event.preventDefault();
                if (action === "send" && !event.repeat) void send();
                if (action === "newline-insert") {
                  const input = event.currentTarget;
                  input.setRangeText("\n", input.selectionStart, input.selectionEnd, "end");
                  setDraft({ ...draft, text: input.value });
                }
              }}
            />
            <div className="team-chat__bottom">
              <div id="team-composer-hint">
                <span role="status">{!ambiguous && !invalidMention && audience}</span>
                <span>{t("team.groupShortcut", {send:sendKey, newline:newlineKey})}</span>
              </div>
              <button className="btn btn--primary" type="submit" disabled={!canSend}>
                {t(sending ? "team.groupSendBusy" : "team.send")}
              </button>
            </div>
          </div>
        </form>
      )}
    </section>
  );
}

function TeamMentions({ draft, setDraft, members, name, editable }: {
  draft: TeamGroupDraft; setDraft: (value:TeamGroupDraft) => void;
  members: string[]; name: (id:string) => string; editable: boolean;
}) {
  const t = useT();
  const options = (
    <div role="group" className="team-chat__mentions" aria-label={t("team.mention")}>
      <button className="chip" type="button" disabled={!editable} aria-pressed={!draft.everyone && !draft.mentions.length}
        title={t("team.groupDefault")} onClick={() => setDraft({ ...draft, everyone: false, mentions: [] })}>
        {t("team.groupReset")}
      </button>
      <label>
        <input
          type="checkbox"
          disabled={!editable}
          checked={draft.everyone}
          onChange={(event) => setDraft({ ...draft, everyone: event.target.checked, mentions: [] })}
        />
        <span>{t("team.everyone")}</span>
      </label>
      {members.map((id) => (
        <label key={id}>
          <input
            type="checkbox"
            disabled={!editable}
            checked={draft.mentions.includes(id)}
            onChange={(event) =>
              setDraft({
                ...draft,
                everyone: false,
                mentions: event.target.checked
                  ? [...draft.mentions, id]
                  : draft.mentions.filter((value) => value !== id),
              })
            }
          />
          <span>{name(id)}</span>
        </label>
      ))}
    </div>
  );
  if (members.length <= 5) return options;
  return <details className="team-chat__recipients">
    <summary>{draft.everyone ? t("team.everyone") : draft.mentions.length
      ? t("team.groupCount", { count: draft.mentions.length }) : t("team.groupPick")}</summary>
    {options}
  </details>;
}
