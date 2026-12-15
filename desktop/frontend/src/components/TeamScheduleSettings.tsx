import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Schedule, TeamScheduleView, TeamView } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import { notifyTeamChanged } from "../lib/useTeam";
import { useTeamOperation } from "../lib/useTeamOperation";
import { InlineConfirmButton } from "./InlineConfirmButton";
import { SettingsFeedback, useSettingsDraft } from "./SettingsExperience";
import { SettingsField, SettingsSection } from "./SettingsForm";
import { useTeamCardFocus } from "./useTeamCardFocus";
import { SettingsSelect } from "./SettingsSelect";

import type { OpenTeamChat, TeamChatTarget } from "../lib/teamNavigation";
import { canOpenTeamChat, teamName } from "../lib/teamActivity";
import {
  deviceZone,
  resolveScheduleTime,
  scheduleDateTime,
  scheduleLocalValue,
  scheduleZones,
} from "../lib/teamScheduleTime";

function targetOf(sc: Schedule): TeamChatTarget {
  const target: TeamChatTarget = sc.group ? { kind: "group", id: sc.group } : { kind: "agent", id: sc.agent ?? "" };
  if (sc.lastOutcome === "delivered" && sc.lastOccurrence) {
    target.delivery = { kind: "schedule", id: sc.id, occurrence: sc.lastOccurrence };
  }
  return target;
}

const outcomeLabels = {
  delivered: "team.scheduleDelivered",
  dispatching: "team.scheduleDispatching",
  failed: "team.scheduleFailed",
  skipped_late: "team.scheduleSkipped",
  interrupted: "team.scheduleInterrupted",
} as const;

function ScheduleSummary({ sc, team, preview }: { sc: Schedule; team: TeamView; preview?: boolean }) {
  const t = useT();
  const target = targetOf(sc);
  const cadence =
    sc.repeat === "every"
      ? t("team.scheduleIntervalLabel", { count: sc.intervalMinutes ?? 0 })
      : t(
          sc.repeat === "daily"
            ? "team.scheduleDaily"
            : sc.repeat === "weekly"
              ? "team.scheduleWeekly"
              : "team.scheduleOnce",
        );
  const days =
    sc.repeat === "weekly"
      ? sc.days
          .map((day) => new Intl.DateTimeFormat(undefined, { weekday: "short" }).format(new Date(2023, 0, 1 + day)))
          .join(", ")
      : "";
  const when = sc.repeat === "once" || sc.repeat === "every" ? scheduleDateTime(sc.anchor, sc.timezone) : sc.clock;
  const next = sc.enabled ? scheduleDateTime(sc.next, sc.timezone) : "";
  const last = scheduleDateTime(sc.lastAt, sc.timezone);
  const outcome = sc.lastOutcome && outcomeLabels[sc.lastOutcome as keyof typeof outcomeLabels];
  return (
    <>
      <p>
        {t(sc.group ? "team.groupChat" : "team.privateChat")} · {teamName(team, target, t)} ·{" "}
        {t(sc.enabled ? "team.scheduleStatusEnabled" : "team.scheduleDisabled")}
      </p>
      <p>{[cadence, days, when, sc.timezone].filter(Boolean).join(" · ")}</p>
      {!preview && sc.enabled && (
        <p className="team-settings__hint">
          {next ? t("team.scheduleNext", { time: next }) : t("team.scheduleNoNext")}
        </p>
      )}
      {!preview && last && outcome && (
        <p role="status">
          {t(sc.lastOccurrence?.startsWith("manual-") ? "team.scheduleManual" : "team.scheduleLast", { time: last })}{" "}
          · {t(outcome)}
        </p>
      )}
    </>
  );
}

export function TeamScheduleSettings({
  team,
  onOpenChat,
  recordId,
}: {
  team: TeamView;
  onOpenChat?: OpenTeamChat;
  recordId?: string;
}) {
  const t = useT(),
    operation = useTeamOperation();
  const [view, setView] = useState<TeamScheduleView | null>(null),
    [error, setError] = useState("");
  const [editing, setEditing] = useState<{ schedule: Schedule; revision: number; rosterRevision: number } | null>(
    null,
  );
  const [accepted, setAccepted] = useState(""),
    [saved, setSaved] = useState("");
  const focus = useTeamCardFocus(recordId, !!view && !editing && !error);
  const sequence = useRef(0);
  const reload = useCallback(async () => {
    const request = ++sequence.current;
    try {
      const result = await app.GetTeamSchedules();
      if (sequence.current === request) {
        setView(result);
        setError("");
      }
    } catch (cause) {
      if (sequence.current === request) setError(String(cause));
    }
  }, []);
  useEffect(() => {
    void reload();
    return () => {
      sequence.current++;
    };
  }, [reload, team]);
  const begin = (schedule: Schedule) => {
    setAccepted("");
    setSaved("");
    operation.clearError();
    if (view) setEditing({ schedule, revision: view.revision, rosterRevision: team.roster.revision });
  };
  const blank = (): Schedule => ({
    id: "",
    name: "",
    agent: team.roster.agents[0]?.id ?? "",
    prompt: "",
    repeat: "once",
    timezone: deviceZone(),
    days: [],
    anchor: new Date(Math.floor(Date.now() / 60000) * 60000 + 3600000).toISOString(),
    enabled: true,
    next: "0001-01-01T00:00:00Z",
    lastAt: "0001-01-01T00:00:00Z",
    intervalMinutes: 60,
    clock: "09:00",
  });
  const run = async (id: string, revision: number) => {
    setAccepted("");
    setSaved("");
    await operation.run(
      { id, revision },
      (requestId) => app.RunTeamSchedule({ id, expectedRevision: revision, requestId }),
      () => setAccepted(id),
    );
    await reload();
    notifyTeamChanged();
  };
  return (
    <SettingsSection title={t("team.schedules")} description={t("team.scheduleHint")}>
      {!view && !error && <SettingsFeedback kind="loading" />}
      {focus.missing && <SettingsFeedback kind="info">{t("team.recordUnavailable")}</SettingsFeedback>}
      {(error || operation.error) && (
        <SettingsFeedback
          kind="error"
          onRetry={() => {
            operation.clearError();
            void reload();
          }}
        >
          {operation.error === "conflict"
            ? t("team.conflict")
            : operation.error === "busy"
              ? t("team.busy")
              : error || operation.error}
        </SettingsFeedback>
      )}
      {editing ? (
        <TeamScheduleEditor
          key={`${editing.schedule.id}:${editing.revision}`}
          initial={editing.schedule}
          revision={editing.revision}
          rosterRevision={editing.rosterRevision}
          team={team}
          onSaved={async (id) => {
            await reload();
            setSaved(id);
            focus.focus(id);
            setEditing(null);
            notifyTeamChanged();
          }}
          onCancel={() => setEditing(null)}
        />
      ) : (
        <>
          <button
            className="btn btn--small"
            type="button"
            disabled={!team.writable || !team.roster.agents.length || !view || operation.busy}
            onClick={() => begin(blank())}
          >
            {t("team.scheduleNew")}
          </button>
          {!team.roster.agents.length ? (
            <SettingsFeedback kind="info">{t("team.scheduleNoTarget")}</SettingsFeedback>
          ) : (
            view &&
            !view.schedules.length && <SettingsFeedback kind="empty">{t("team.scheduleEmpty")}</SettingsFeedback>
          )}
          {view?.schedules.map((sc) => {
            const target = targetOf(sc);
            const readable = canOpenTeamChat(team, target);
            const available = target.kind === "group"
              ? team.roster.groups.some(g => g.id === target.id && !g.archived)
              : readable;
            return (
              <article className="cap-skill-card" key={sc.id} {...focus.props(sc.id)}>
                <h3>{sc.name}</h3>
                <p className="cap-skill-card__desc">{sc.prompt}</p>
                <ScheduleSummary sc={sc} team={team} />
                {!available && <SettingsFeedback kind={readable ? "info" : "error"}>
                  {t(readable ? "team.scheduleReadOnly" : "team.scheduleTargetGone")}
                </SettingsFeedback>}
                {saved === sc.id && (
                  <SettingsFeedback kind="success">{t("team.scheduleNameSaved", { name: sc.name })}</SettingsFeedback>
                )}
                {accepted === sc.id && (
                  <SettingsFeedback kind="success">{t("team.scheduleAccepted")}</SettingsFeedback>
                )}
                <div className="agent-preset-row__actions">
                  {onOpenChat && (
                    <button
                      className="btn btn--small"
                      type="button"
                      disabled={!readable}
                      onClick={() => onOpenChat(target)}
                    >
                      {t(target.delivery ? "team.scheduleExecution" : "team.scheduleViewChat")}
                    </button>
                  )}
                  <button
                    className="btn btn--small"
                    type="button"
                    disabled={!team.writable || operation.busy}
                    onClick={() => begin(sc)}
                  >
                    {t("common.edit")}
                  </button>
                  <button
                    className="btn btn--small"
                    type="button"
                    disabled={!available || !team.writable || operation.busy}
                    onClick={() => void run(sc.id, view.revision)}
                  >
                    {t("team.scheduleRun")}
                  </button>
                  <InlineConfirmButton
                    label={t("common.delete")}
                    confirmLabel={t("common.delete")}
                    cancelLabel={t("common.cancel")}
                    danger
                    disabled={!team.writable || operation.busy}
                    onConfirm={async () => {
                      await operation.run(
                        { sc, revision: view.revision, rosterRevision: team.roster.revision, delete: true },
                        (requestId) =>
                          app.SaveTeamSchedule({
                            schedule: sc,
                            expectedRevision: view.revision,
                            expectedRosterRevision: team.roster.revision,
                            requestId,
                            delete: true,
                          }),
                        async () => {
                          await reload();
                          notifyTeamChanged();
                        },
                      );
                    }}
                  />
                </div>
              </article>
            );
          })}
        </>
      )}
    </SettingsSection>
  );
}

function TeamScheduleEditor({
  initial,
  revision,
  rosterRevision,
  team,
  onSaved,
  onCancel,
}: {
  initial: Schedule;
  revision: number;
  rosterRevision: number;
  team: TeamView;
  onSaved: (id: string) => Promise<void>;
  onCancel: () => void;
}) {
  const t = useT(),
    operation = useTeamOperation(),
    [draft, setDraft] = useState(initial);
  const originalLocal = scheduleLocalValue(initial.anchor, initial.timezone);
  const [local, setLocal] = useState(originalLocal);
  const zones = useMemo(() => scheduleZones(initial.timezone), [initial.timezone]);
  const [versions, setVersions] = useState({ revision, rosterRevision });
  const [reviewedTeam, setReviewedTeam] = useState<TeamView | null>(null);
  const currentTeam = reviewedTeam && reviewedTeam.roster.revision > team.roster.revision ? reviewedTeam : team;
  const [review, setReview] = useState<{ schedule: Schedule; team: TeamView; revision: number } | null>(null);
  const [reviewing, setReviewing] = useState(false),
    [reviewError, setReviewError] = useState("");
  const alive = useRef(true),
    reviewLock = useRef(false);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  const patch = (value: Partial<Schedule>) => setDraft((old) => ({ ...old, ...value }));
  const target = draft.group ? `group:${draft.group}` : `agent:${draft.agent ?? ""}`;
  const targets = [
    ...currentTeam.roster.agents.map((a) => ({
      value: `agent:${a.id}`,
      label: t("team.privateChat") + " · " + a.name,
    })),
    ...currentTeam.roster.groups
      .filter((g) => !g.archived)
      .map((g) => ({ value: `group:${g.id}`, label: t("team.groupChat") + " · " + (g.name || g.id) })),
  ];
  const anchored = draft.repeat === "once" || draft.repeat === "every";
  const resolved = useMemo(() => resolveScheduleTime(local, draft.timezone), [local, draft.timezone]);
  // Preserve exact legacy instants (including seconds or a DST fold) unless
  // the user actually edits the zone or wall clock.
  const unchanged = !!originalLocal && local === originalLocal && draft.timezone === initial.timezone;
  const anchor = unchanged || !anchored ? initial.anchor : resolved.instant;
  const timeError = !anchored
    ? ""
    : !anchor
      ? t(
          resolved.error === "overlap"
            ? "team.scheduleDoubleTime"
            : resolved.error === "gap"
              ? "team.scheduleInvalidTime"
              : "team.scheduleShowMissing",
        )
      : draft.enabled && draft.repeat === "once" && Date.parse(anchor) <= Date.now()
        ? t("team.schedulePastTime")
        : "";
  const hasTarget = targets.some((item) => item.value === target);
  const valid = Boolean(
    draft.name.trim() &&
    draft.prompt.trim() &&
    hasTarget &&
    draft.timezone.trim() &&
    anchor &&
    !timeError &&
    (anchored || (draft.clock && /^([01]\d|2[0-3]):[0-5]\d$/.test(draft.clock))) &&
    (draft.repeat !== "every" ||
      (Number.isInteger(draft.intervalMinutes) &&
        (draft.intervalMinutes ?? 0) >= 10 &&
        (draft.intervalMinutes ?? 0) <= 10080)) &&
    (draft.repeat !== "weekly" || draft.days.length > 0),
  );
  const save = async () => {
    if (operation.error === "conflict" || !valid || !currentTeam.writable || !anchor || review || reviewLock.current)
      return false;
    const schedule = { ...draft, anchor };
    return operation.run(
      { schedule, ...versions },
      (requestId) =>
        app.SaveTeamSchedule({
          schedule,
          expectedRevision: versions.revision,
          expectedRosterRevision: versions.rosterRevision,
          requestId,
          delete: false,
        }),
      (result) => onSaved(result.targetId ?? schedule.id),
    );
  };
  const reviewSaved = async () => {
    if (reviewLock.current || operation.busy) return;
    reviewLock.current = true;
    setReviewing(true);
    setReviewError("");
    try {
      const [latest, latestTeam] = await Promise.all([app.GetTeamSchedules(), app.GetTeam()]);
      if (!alive.current) return;
      const schedule = draft.id ? latest.schedules.find((sc) => sc.id === draft.id) : initial;
      if (!schedule) {
        setReviewError(t("team.scheduleGone"));
        return;
      }
      setReview({ schedule, team: latestTeam, revision: latest.revision });
    } catch (cause) {
      if (alive.current) setReviewError(String(cause));
    } finally {
      reviewLock.current = false;
      if (alive.current) setReviewing(false);
    }
  };
  const keepDraft = () => {
    if (!review) return;
    // Carry only editable configuration over the reviewed snapshot. Runtime
    // positions belong to the host, even when the user keeps their own draft.
    setDraft({
      ...review.schedule,
      name: draft.name,
      prompt: draft.prompt,
      agent: draft.agent,
      group: draft.group,
      repeat: draft.repeat,
      timezone: draft.timezone,
      clock: draft.clock,
      days: draft.days,
      anchor: draft.anchor,
      enabled: draft.enabled,
      intervalMinutes: draft.intervalMinutes,
    });
    setVersions({ revision: review.revision, rosterRevision: review.team.roster.revision });
    setReviewedTeam(review.team);
    setReview(null);
    operation.clearError();
  };
  const dirty = local !== originalLocal || JSON.stringify(draft) !== JSON.stringify(initial);
  const guard = useSettingsDraft({
    label: t("team.schedules"),
    order: 4,
    dirty,
    busy: operation.busy || reviewing,
    canSave: valid && currentTeam.writable && !review && operation.error !== "conflict",
    save,
    discard: () => {
      setDraft(initial);
      setLocal(originalLocal);
    },
  });
  return (
    <form
      aria-busy={operation.busy || reviewing}
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) void save();
      }}
    >
      {operation.error && (
        <SettingsFeedback kind="error">
          {operation.error === "conflict" ? t("team.conflict") : operation.error}
        </SettingsFeedback>
      )}
      {operation.error === "conflict" && !review && (
        <button className="btn" type="button" disabled={reviewing} onClick={() => void reviewSaved()}>
          {t("team.scheduleReview")}
        </button>
      )}
      {reviewError && <SettingsFeedback kind="error">{reviewError}</SettingsFeedback>}
      {review && (
        <SettingsSection title={t("team.scheduleSavedVersion")} description={t("team.scheduleReviewHint")}>
          <p>{review.schedule.name}</p>
          <p>{review.schedule.prompt}</p>
          <ScheduleSummary sc={review.schedule} team={review.team} />
          <button
            className="btn"
            type="button"
            disabled={!team.writable || !review.team.writable}
            onClick={keepDraft}
          >
            {t("team.scheduleKeepDraft")}
          </button>
        </SettingsSection>
      )}
      <SettingsField label={t("team.name")}>
        <input
          className="mem-input set-grow"
          value={draft.name}
          maxLength={60}
          disabled={operation.busy}
          onChange={(e) => patch({ name: e.target.value })}
        />
      </SettingsField>
      <SettingsField label={t("team.scheduleTarget")}>
        <SettingsSelect
          value={target}
          options={targets}
          disabled={operation.busy}
          onValueChange={(value) => {
            const [kind, id] = value.split(":");
            patch({ agent: kind === "agent" ? id : "", group: kind === "group" ? id : "" });
          }}
        />
      </SettingsField>
      <SettingsField label={t("team.schedulePrompt")} stacked>
        <textarea
          className="mem-textarea"
          rows={4}
          value={draft.prompt}
          maxLength={2000}
          disabled={operation.busy}
          onChange={(e) => patch({ prompt: e.target.value })}
        />
      </SettingsField>
      <SettingsField label={t("team.scheduleRepeat")}>
        <SettingsSelect
          value={draft.repeat}
          options={[
            { value: "once", label: t("team.scheduleOnce") },
            { value: "daily", label: t("team.scheduleDaily") },
            { value: "weekly", label: t("team.scheduleWeekly") },
            { value: "every", label: t("team.scheduleEvery") },
          ]}
          disabled={operation.busy}
          onValueChange={(repeat) =>
            patch({ repeat, clock: draft.clock || "09:00", intervalMinutes: draft.intervalMinutes ?? 60 })
          }
        />
      </SettingsField>
      <SettingsField label={t("team.scheduleTimezone")} hint={t("team.scheduleZoneHint")}>
        <SettingsSelect
          value={draft.timezone}
          disabled={operation.busy}
          options={zones}
          searchPlaceholder={t("team.scheduleZoneSearch")}
          onValueChange={(timezone) => patch({ timezone })}
        />
      </SettingsField>
      {anchored && (
        <SettingsField label={t("team.scheduleAnchor")} hint={draft.timezone}>
          <input
            className="mem-input set-grow"
            type="datetime-local"
            required
            value={local}
            disabled={operation.busy}
            onChange={(e) => setLocal(e.target.value)}
          />
        </SettingsField>
      )}
      {!!timeError && <SettingsFeedback kind="error">{timeError}</SettingsFeedback>}
      {!hasTarget && <SettingsFeedback kind="error">{t("team.scheduleTargetGone")}</SettingsFeedback>}
      {(draft.repeat === "daily" || draft.repeat === "weekly") && (
        <SettingsField label={t("team.scheduleClock")}>
          <input
            className="mem-input"
            type="time"
            value={draft.clock ?? "09:00"}
            disabled={operation.busy}
            onChange={(e) => patch({ clock: e.target.value })}
          />
        </SettingsField>
      )}
      {draft.repeat === "every" && (
        <SettingsField label={t("team.scheduleInterval")}>
          <input
            className="mem-input"
            type="number"
            min={10}
            max={10080}
            value={draft.intervalMinutes ?? 60}
            disabled={operation.busy}
            onChange={(e) => patch({ intervalMinutes: Number(e.target.value) })}
          />
        </SettingsField>
      )}
      {draft.repeat === "weekly" && (
        <SettingsField label={t("team.scheduleDays")}>
          <div className="agent-preset-row__actions">
            {[0, 1, 2, 3, 4, 5, 6].map((day) => (
              <label key={day}>
                <input
                  type="checkbox"
                  checked={draft.days.includes(day)}
                  disabled={operation.busy}
                  onChange={(e) =>
                    patch({ days: e.target.checked ? [...draft.days, day] : draft.days.filter((d) => d !== day) })
                  }
                />
                {new Intl.DateTimeFormat(undefined, { weekday: "short" }).format(new Date(2023, 0, 1 + day))}
              </label>
            ))}
          </div>
        </SettingsField>
      )}
      {draft.repeat === "weekly" && !draft.days.length && (
        <SettingsFeedback kind="info">{t("team.scheduleChooseDays")}</SettingsFeedback>
      )}
      <SettingsField label={t("team.scheduleEnabled")}>
        <input
          type="checkbox"
          checked={draft.enabled}
          disabled={operation.busy}
          onChange={(e) => patch({ enabled: e.target.checked })}
        />
      </SettingsField>
      {valid && anchor && !review && (
        <div className="team-settings__preview" role="status">
          <ScheduleSummary sc={{ ...draft, anchor }} team={currentTeam} preview />
        </div>
      )}
      <div className="settings-save-bar">
        <button
          className="btn"
          type="button"
          disabled={operation.busy || reviewing}
          onClick={() => guard.leave(onCancel)}
        >
          {t("common.cancel")}
        </button>
        <button
          className="btn btn--primary"
          disabled={
            !valid ||
            !dirty ||
            !currentTeam.writable ||
            operation.busy ||
            reviewing ||
            !!review ||
            operation.error === "conflict"
          }
        >
          {t("common.save")}
        </button>
      </div>
    </form>
  );
}
