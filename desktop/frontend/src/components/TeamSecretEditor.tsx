import { useRef, useState } from "react";
import type {
  SaveTeamSecretRequest,
  TeamSecretMetadata,
  TeamSecretRequest,
  TeamView,
} from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useTeamT } from "../lib/teamSettings.i18n";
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
  const edit = useRef(0);
  const existing = !!initial.name && (!request || names.includes(initial.name)) && !initial.expired;
  const duplicate = !initial.name && names.includes(draft.name);
  const authorized = draft.agents.map(
    (id) => team.roster.agents.find((member) => member.id === id)?.name ?? t("team.activityOther"),
  );
  const validName = /^[A-Z][A-Z0-9_]{0,39}$/.test(draft.name);
  const ready = storage === "session" || protectedReady;
  const valid = validName && !duplicate && (value ? value.length >= 4 && ready : existing);
  const dirty = !!value || JSON.stringify(draft) !== JSON.stringify(initial);
  const busy = operation.busy || !team.writable;
  const canSave = team.writable && valid && (dirty || !!request) && operation.error !== "conflict";
  const submit = (decline = false) => {
    // Keep plaintext out of the retry receipt held by useTeamOperation.
    const input = {
      expectedRevision: revision,
      expectedRosterRevision: rosterRevision,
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
    busy: operation.busy,
    canSave,
    save: () => submit(),
    discard: () => {
      setDraft(initial);
      setValue("");
    },
  });
  return (
    <form
      aria-busy={operation.busy}
      onSubmit={(e) => {
        e.preventDefault();
        if (canSave && !operation.busy) void submit();
      }}
      autoComplete="off"
    >
      {operation.error && (
        <SettingsFeedback
          kind="error"
          onRetry={
            operation.error === "locked"
              ? () => {
                  operation.clearError();
                  retry();
                }
              : undefined
          }
        >
          {operation.error === "conflict"
            ? t("team.conflict")
            : operation.error === "locked"
              ? t("team.secretStorageDenied")
              : t("team.secretFailed")}
        </SettingsFeedback>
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
        <button className="btn" type="button" disabled={operation.busy} onClick={() => guard.leave(onCancel)}>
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
