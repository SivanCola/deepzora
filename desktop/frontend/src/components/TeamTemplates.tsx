import { useState } from "react";
import { BookOpenCheck, ChevronRight, Code2, PanelsTopLeft, Search } from "lucide-react";
import type { TeamMutationResult, TeamRosterView, TeamTemplateMember } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useTeamSave } from "../lib/useTeamSave";
import { useTeamT } from "../lib/teamSettings.i18n";
import {
  makeTemplateDraft,
  teamTemplateIDs,
  teamTemplates,
  templateProblems,
  type TeamTemplateDraft,
  type TeamTemplateID,
} from "../lib/teamTemplates";
import { SettingsFeedback, SettingsSubpageHeader, useSettingsDraft } from "./SettingsExperience";
import { SettingsField, SettingsSection } from "./SettingsForm";
import { SettingsSelect } from "./SettingsSelect";
import { TeamDirectoryField } from "./TeamDirectoryField";
import { TeamTemplateMembers } from "./TeamTemplateMembers";
import "./TeamTemplates.css";

const icons = { software: Code2, review: BookOpenCheck, design: PanelsTopLeft, research: Search };

type Props = {
  roster: TeamRosterView;
  writable: boolean;
  onCancel: () => void;
  onSaved: (result: TeamMutationResult, example: string) => Promise<boolean>;
};

export function TeamTemplates(props: Props) {
  const t = useTeamT();
  const [choice, setChoice] = useState<TeamTemplateID | null>(null);
  if (choice) return <TemplateReview {...props} kind={choice} onBack={() => setChoice(null)} />;
  return (
    <>
      <SettingsSubpageHeader
        title={t("team.templates")}
        description={t("team.templateIntro")}
        backLabel={t("team.tabRoster")}
        onBack={props.onCancel}
        mode="action"
      />
      <div className="team-template__gallery">
        {teamTemplateIDs.map((key) => {
          const template = teamTemplates[key];
          const Icon = icons[key];
          const full = props.roster.agents.length + template.roles.length > 32 || props.roster.groups.length >= 16;
          return (
            <button
              key={key}
              type="button"
              className="team-template__choice"
              data-template={key}
              aria-label={t(template.name)}
              disabled={!props.writable || full}
              onClick={() => setChoice(key)}
            >
              <span className="team-template__heading">
                <Icon size={18} aria-hidden="true" />
                <strong>{t(template.name)}</strong>
                <ChevronRight size={16} aria-hidden="true" />
              </span>
              <span>{t(template.task)}</span>
              <small>
                {full ? t("team.templateCapacity") : template.roles.map((role) => t(`team.role${role}`)).join(" · ")}
              </small>
            </button>
          );
        })}
      </div>
    </>
  );
}

function TemplateReview({
  kind,
  roster,
  writable,
  onSaved,
  onCancel,
  onBack,
}: Props & { kind: TeamTemplateID; onBack: () => void }) {
  const t = useTeamT();
  const [initial] = useState(() => makeTemplateDraft(kind, roster, t));
  const [draft, setDraft] = useState<TeamTemplateDraft>(initial);
  const example = t(teamTemplates[kind].example);
  const operation = useTeamSave((result) => onSaved(result, example));
  const issues = templateProblems(draft, roster);
  const conflict = draft.expectedRevision !== roster.revision || operation.error === "conflict";
  const needsManager = !roster.agents.length;
  const valid = writable && !issues.invalid && !conflict && needsManager === draft.confirmManager;
  const busy = operation.busy || !writable;
  const names = draft.members.map((m) => m.name.trim() || m.role);
  const admin = names[draft.adminIndex];
  const opening = [admin, ...names.filter((_, i) => i !== draft.adminIndex)];
  const writers = draft.members.filter((m) => m.permission === "workspace-write").map((m) => m.name.trim());
  const patch = (change: Partial<TeamTemplateDraft>) => {
    if (operation.error !== "conflict") operation.clearError();
    setDraft((previous) => ({ ...previous, ...change }));
  };
  const memberPatch = (index: number, next: Partial<TeamTemplateMember>) => {
    patch({
      members: draft.members.map((m, i) => (i === index ? { ...m, ...next } : m)),
      ...(index === draft.adminIndex && next.name !== undefined ? { confirmManager: false } : {}),
    });
  };
  const save = () => operation.save(draft, (requestId) => app.ApplyTeamTemplate({ ...draft, requestId }));
  const guard = useSettingsDraft({
    label: t("team.templates"),
    dirty: JSON.stringify(draft) !== JSON.stringify(initial),
    order: 1,
    busy: operation.busy,
    canSave: valid,
    save,
    discard: () => setDraft(initial),
  });

  return (
    <form
      className="team-template"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid && !operation.busy) void save();
      }}
    >
      <SettingsSubpageHeader
        title={t("team.templateDraft")}
        description={t("team.templateEditHint")}
        mode="action"
        backLabel={t("team.templateReturn")}
        onBack={onBack}
      />
      {conflict && (
        <SettingsFeedback kind="error">
          <p>{t("team.templateConflict")}</p>
          <button
            type="button"
            className="btn btn--small"
            disabled={busy}
            onClick={() => {
              operation.clearError();
              patch({ expectedRevision: roster.revision, confirmManager: false });
            }}
          >
            {t("team.templateRefresh")}
          </button>
        </SettingsFeedback>
      )}
      {issues.capacity && <SettingsFeedback kind="error">{t("team.templateCapacity")}</SettingsFeedback>}
      <SettingsSection>
        <div className="team-template__identity">
          <SettingsField label={t("team.templateGroup")}>
            <input
              className="mem-input set-grow"
              autoFocus
              required
              maxLength={60}
              disabled={busy}
              value={draft.name}
              aria-invalid={issues.duplicateGroup || !draft.name.trim()}
              onChange={(e) => patch({ name: e.target.value })}
            />
          </SettingsField>
          <SettingsField label={t("team.templateLead")}>
            <SettingsSelect
              disabled={busy}
              value={draft.adminIndex}
              options={names.map((label, i) => ({ value: String(i), label }))}
              onValueChange={(value) => patch({ adminIndex: Number(value), confirmManager: false })}
            />
          </SettingsField>
          <SettingsField label={t("team.mode")}>
            <SettingsSelect
              disabled={busy}
              value={draft.mode}
              onValueChange={(mode) => patch({ mode })}
              options={[
                { value: "admin", label: t("team.modeAdmin") },
                { value: "everyone", label: t("team.modeEveryone") },
              ]}
            />
          </SettingsField>
        </div>
        {issues.duplicateGroup && <SettingsFeedback kind="error">{t("team.duplicateGroup")}</SettingsFeedback>}
        <details className="team-settings__options team-template__options">
          <summary>{t("team.templateOptions")}</summary>
          <TeamDirectoryField group value={draft.folder} disabled={busy} onChange={(folder) => patch({ folder })} />
          <SettingsField label={t("team.notice")} stacked>
            <textarea
              className="mem-textarea"
              rows={2}
              maxLength={2000}
              value={draft.notice}
              disabled={busy}
              onChange={(e) => patch({ notice: e.target.value })}
            />
          </SettingsField>
        </details>
      </SettingsSection>
      <TeamTemplateMembers members={draft.members} patch={memberPatch} disabled={busy} errors={issues.members} />
      <div className="team-settings__preview team-template__preview" role="status">
        <p>
          {draft.mode === "admin"
            ? t("team.templateAdminFirst", { name: admin })
            : t("team.templateEveryoneFirst", { names: opening.join(" → "), count: names.length })}
        </p>
        <p>{t("team.templateCost")}</p>
        <p>{writers.length ? t("team.templateWriters", { names: writers.join(" · ") }) : t("team.templateNoWrite")}</p>
        {draft.folder && <p>{t("team.templateShared", { folder: draft.folder })}</p>}
      </div>
      {needsManager && (
        <label className="team-template__consent">
          <input
            type="checkbox"
            disabled={busy}
            checked={draft.confirmManager}
            onChange={(e) => patch({ confirmManager: e.target.checked })}
          />
          <span>{t("team.templateConfirmManager", { name: admin })}</span>
        </label>
      )}
      {operation.error && !conflict && (
        <SettingsFeedback kind="error">
          {operation.error === "busy"
            ? t("team.busy")
            : operation.error === "name_taken"
              ? t("team.templateNeeded")
              : operation.reason === "invalid"
                ? t("team.templateInvalid")
                : t("team.templateFailed")}
        </SettingsFeedback>
      )}
      <div className="settings-save-bar">
        <span role="status">{issues.invalid ? t("team.templateNeeded") : t("team.templateReady")}</span>
        <button type="button" className="btn" disabled={operation.busy} onClick={() => guard.leave(onCancel)}>
          {t("common.cancel")}
        </button>
        <button className="btn btn--primary" type="submit" disabled={operation.busy || !valid}>
          {t("team.templateApply", { count: names.length })}
        </button>
      </div>
    </form>
  );
}
