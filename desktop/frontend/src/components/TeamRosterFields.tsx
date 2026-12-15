import { useEffect, useRef } from "react";
import { useT } from "../lib/i18n";
import { ErrorMessage } from "./ErrorMessage";
import { SettingsField } from "./SettingsForm";
import { SettingsFeedback } from "./SettingsExperience";

export type NamedTarget = { id: string; name?: string };

export function useRosterName(
  kind: "agent" | "group",
  id: string,
  records: NamedTarget[],
  name: string,
  setName: (value: string) => void,
  operation: { busy: boolean; error: string | null; clearError: () => void },
) {
  const t = useT();
  const input = useRef<HTMLInputElement>(null);
  const rejected = operation.error === "name_taken";
  const duplicate = rejected || records.some(row =>
    row.id !== id && row.name?.toLowerCase() === name.trim().toLowerCase(),
  );
  const error = !name.trim() ? (name ? t("team.nameRequired") : "")
    : duplicate ? t(kind === "agent" ? "team.duplicateAgent" : "team.duplicateGroup") : "";
  const focus = () => input.current?.focus();
  useEffect(() => {
    if (rejected && !operation.busy) input.current?.focus();
  }, [rejected, operation.busy]);

  return {
    error, focus,
    field: (
      <SettingsField label={t("team.name")} stacked={kind === "agent"}
        hint={error ? <span className="team-settings__invalid" role="alert"><ErrorMessage error={null} summary={error}/></span> : undefined}>
        <input ref={input} className="mem-input set-grow" autoFocus required
          maxLength={kind === "agent" ? 40 : 60} value={name} disabled={operation.busy}
          aria-invalid={!!error} onChange={event => {
            if (rejected) operation.clearError();
            setName(event.target.value);
          }} />
      </SettingsField>
    ),
  };
}

export function TeamEditorActions({ name, busy, error, invalid, dirty, cancel, reload }: {
  name: ReturnType<typeof useRosterName>;
  busy: boolean;
  error: string | null;
  invalid: boolean;
  dirty: boolean;
  cancel: () => void;
  reload: () => void;
}) {
  const t = useT();
  const failed = error && error !== "name_taken";
  return <>
    {failed && <SettingsFeedback kind="error">
      {error === "conflict" ? <span>{t("team.conflict")}</span>
        : error === "busy" ? <span>{t("team.busy")}</span> : error}
    </SettingsFeedback>}
    {error === "conflict" && <button className="btn" type="button" onClick={reload}>{t("team.reloadSaved")}</button>}
    <div className="settings-save-bar">
      <span role="status">{name.error || t(busy ? "settings.savingChanges" : failed
        ? "settings.saveFailedKeepDraft" : dirty ? "settings.models.unsaved" : "settings.saveExplicitly")}</span>
      {name.error && <button type="button" className="btn" onClick={name.focus}>{t("team.correctName")}</button>}
      <button className="btn" type="button" disabled={busy} onClick={cancel}>{t("common.cancel")}</button>
      <button className="btn btn--primary" type="submit" disabled={invalid || busy || !dirty}>{t("common.save")}</button>
    </div>
  </>;
}
