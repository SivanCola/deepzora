import { useRef, useState } from "react";
import type {
  SaveTeamSecretRequest,
  TeamSecretMetadata,
  TeamSecretRequest,
  TeamView,
} from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useTeamT } from "../lib/teamSettings.i18n";
import { notifyTeamChanged } from "../lib/useTeam";
import { useTeamOperation } from "../lib/useTeamOperation";
import { SettingsFeedback, useSettingsDraft } from "./SettingsExperience";
import { SettingsField } from "./SettingsForm";
import { SettingsOptions } from "./SettingsOptions";

export function TeamSecretEditor({
  initial,
  request,
  revision,
  rosterRevision,
  team,
  names,
  protectedReady,
  retry,
  onSaved,
  onCancel,
}: {
  initial: TeamSecretMetadata;
  request?: TeamSecretRequest;
  revision: number;
  rosterRevision: number;
  team: TeamView;
  names: string[];
  protectedReady: boolean;
  retry: () => void;
  onSaved: (name?: string) => Promise<void>;
  onCancel: () => void;
}) {
  const t = useTeamT(),
    operation = useTeamOperation();
  const [draft, setDraft] = useState(initial),
    [value, setValue] = useState("");
  const [storage, setStorage] = useState<"system" | "session">("system");
  const [basis, setBasis] = useState({ revision, rosterRevision, secret: initial });
  const [review, setReview] = useState<"idle" | "loading" | "failed" | "ready">("idle");
  const edit = useRef(0);
  const existing = !!initial.name && (!request || names.includes(initial.name)) && !basis.secret.expired;
  const duplicate = !initial.name && names.includes(draft.name);
  const authorized = draft.agents.map(
    (id) => team.roster.agents.find((member) => member.id === id)?.name ?? t("team.activityOther"),
  );
  const validName = /^[A-Z][A-Z0-9_]{0,39}$/.test(draft.name);
  const ready = storage === "session" || protectedReady;
  const valid = validName && !duplicate && (value ? value.length >= 4 && ready : existing);
  const dirty = !!value || JSON.stringify(draft) !== JSON.stringify(basis.secret);
  const saving = operation.busy || review === "loading";
  const busy = saving || !team.writable;
  const missingGrantee = request && !draft.agents.includes(request.agent);
  const canSave = !busy && valid && !missingGrantee && (dirty || !!request) && operation.error !== "conflict";
  async function reviewGrants() {
    if (busy) return;
    setReview("loading");
    try {
      const current = await app.GetTeamSecrets();
      const latest = current.secrets.find((secret) => secret.name === draft.name);
      // A disappeared request or deleted secret must never become an implicit
      // create. Let the user revisit an updated roster before granting access.
      if (
        !current.available ||
        current.rosterRevision !== team.roster.revision ||
        (existing && !latest) ||
        (!initial.name && latest) ||
        (request && !current.requests.some((q) => q.id === request.id && q.agent === request.agent && q.name === draft.name))
      ) {
        setReview("failed");
        notifyTeamChanged();
        return;
      }
      const secret = latest ?? { ...initial, agents: [] };
      const purpose = draft.purpose === basis.secret.purpose ? secret.purpose : draft.purpose;
      setDraft({
        ...secret,
        name: draft.name,
        purpose,
        agents: secret.agents.filter((id) => team.roster.agents.some((m) => m.id === id)),
      });
      setBasis({ revision: current.revision, rosterRevision: current.rosterRevision, secret });
      setReview("ready");
      operation.clearError();
      notifyTeamChanged();
    } catch {
      setReview("failed");
    }
  }
  const submit = (decline = false) => {
    // Keep plaintext out of the retry receipt held by useTeamOperation.
    const input = {
      expectedRevision: basis.revision,
      expectedRosterRevision: basis.rosterRevision,
      operation: decline ? "decline" : value ? "save" : "authorize",
      storage: value && !decline ? storage : undefined,
      name: draft.name,
      purpose: draft.purpose,
      agents: draft.agents,
      secretRequestId: request?.id ?? "",
      confirmForget: false,
    } satisfies Omit<SaveTeamSecretRequest, "requestId" | "value">;
    return operation.run(
      { ...input, edit: edit.current },
      (requestId) => app.SaveTeamSecret({ ...input, requestId, value: decline ? "" : value }),
      async () => {
        setValue("");
        await onSaved(decline ? undefined : draft.name);
      },
    );
  };
  const guard = useSettingsDraft({
    label: t("team.secrets"),
    order: 5,
    dirty,
    busy: saving,
    canSave,
    save: () => submit(),
    discard: () => {
      setDraft(basis.secret);
      setValue("");
    },
  });
  return (
    <form
      aria-busy={saving}
      onSubmit={(e) => {
        e.preventDefault();
        if (canSave && !operation.busy) void submit();
      }}
      autoComplete="off"
    >
      {operation.error === "conflict" ? (
        <SettingsFeedback kind="error">
          <p>{t(review === "failed" ? "team.secretReviewFailed" : "team.secretReviewConflict")}</p>
          <button className="btn btn--small" type="button" disabled={busy} onClick={() => void reviewGrants()}>
            {t("team.secretReview")}
          </button>
        </SettingsFeedback>
      ) : (
        operation.error && (
          <SettingsFeedback
            kind="error"
            onRetry={
              operation.error === "locked" || operation.error === "damaged"
                ? () => {
                    operation.clearError();
                    retry();
                  }
                : undefined
            }
          >
            {operation.error === "damaged"
              ? t("team.secretStorageDamaged")
              : operation.error === "locked"
                ? t("team.secretStorageDenied")
                : t("team.secretFailed")}
          </SettingsFeedback>
        )
      )}
      {review === "ready" && !operation.error && (
        <SettingsFeedback kind="info">{t("team.secretReviewInfo")}</SettingsFeedback>
      )}
      <SettingsField label={t("team.secretName")} hint={!initial.name ? t("team.secretNameHint") : undefined}>
        <input
          className="mem-input"
          autoFocus={!initial.name}
          value={draft.name}
          disabled={busy}
          readOnly={!!initial.name}
          maxLength={40}
          aria-invalid={!!draft.name && (!validName || duplicate)}
          onChange={(e) => setDraft({ ...draft, name: e.target.value.toUpperCase() })}
        />
      </SettingsField>
      {duplicate && <SettingsFeedback kind="error">{t("team.secretExists")}</SettingsFeedback>}
      <SettingsField label={t("team.secretPurpose")}>
        <input
          className="mem-input set-grow"
          value={draft.purpose}
          disabled={busy}
          maxLength={200}
          onChange={(e) => setDraft({ ...draft, purpose: e.target.value })}
        />
      </SettingsField>
      <SettingsField label={t("team.secretValue")} hint={t(existing ? "team.secretValueHint" : "team.secretValueNew")}>
        <input
          className="mem-input set-grow"
          type="password"
          autoComplete="new-password"
          value={value}
          disabled={busy}
          minLength={4}
          maxLength={16384}
          onChange={(e) => {
            edit.current++;
            setValue(e.target.value);
          }}
        />
      </SettingsField>
      {(!existing || !!value) && (
        <SettingsField label={t("team.secretStorageMode")}>
          <SettingsOptions layout="field" aria-label={t("team.secretStorageMode")}>
            <button
              type="button"
              disabled={busy || !protectedReady}
              aria-pressed={protectedReady && storage === "system"}
              onClick={() => setStorage("system")}
            >
              {t("team.secretStorageProtected")}
            </button>
            <button type="button" disabled={busy} aria-pressed={storage === "session"} onClick={() => setStorage("session")}>
              {t("team.secretStorageTemporary")}
            </button>
          </SettingsOptions>
        </SettingsField>
      )}
      {(!existing || !!value) && (storage === "session" || !ready) && (
        <p className="team-settings__preview" role="status">
          {t(storage === "session" ? "team.secretSessionHint" : "team.secretStorageNotReady")}
        </p>
      )}
      <SettingsField label={t("team.secretMembers")} hint={t("team.secretMembersHint")}>
        <div>
          {team.roster.agents.map((member) => (
            <label className="agent-preset-modes__option" key={member.id}>
              <input
                type="checkbox"
                checked={draft.agents.includes(member.id)}
                disabled={busy}
                onChange={(e) =>
                  setDraft({
                    ...draft,
                    agents: e.target.checked ? [...draft.agents, member.id] : draft.agents.filter((id) => id !== member.id),
                  })
                }
              />
              {member.name}
            </label>
          ))}
        </div>
      </SettingsField>
      <p role="status" className="team-settings__preview">
        {authorized.length ? t("team.secretGrantPreview", { names: authorized.join(" · ") }) : t("team.secretNobody")}
      </p>
      <div className="settings-save-bar">
        {missingGrantee && <span>{t("team.secretRequestGrant")}</span>}
        <button className="btn" type="button" disabled={saving} onClick={() => guard.leave(onCancel)}>
          {t("common.cancel")}
        </button>
        {request && (
          <button
            className="btn"
            type="button"
            disabled={busy || operation.error === "conflict"}
            onClick={() => void submit(true)}
          >
            {t("team.secretDecline")}
          </button>
        )}
        <button className="btn btn--primary" disabled={!canSave || operation.busy}>
          {t("common.save")}
        </button>
      </div>
    </form>
  );
}
