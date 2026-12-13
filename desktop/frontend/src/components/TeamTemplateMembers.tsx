import { useEffect, useId, useState } from "react";
import { ChevronDown } from "lucide-react";
import type { TeamTemplateMember } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import type { ModelInfo } from "../lib/types";
import { useTeamT } from "../lib/teamSettings.i18n";
import type { templateProblems } from "../lib/teamTemplates";
import { TeamAvatar } from "./TeamAvatar";
import { TeamDirectoryField } from "./TeamDirectoryField";
import { SettingsField, SettingsSection } from "./SettingsForm";
import { SettingsSelect } from "./SettingsSelect";
import { SettingsFeedback } from "./SettingsExperience";

export function TeamTemplateMembers({
  members,
  errors,
  disabled,
  patch,
}: {
  members: TeamTemplateMember[];
  errors: ReturnType<typeof templateProblems>["members"];
  disabled: boolean;
  patch: (index: number, next: Partial<TeamTemplateMember>) => void;
}) {
  const t = useTeamT();
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [failure, setFailure] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [active, setActive] = useState<number | null>(null);
  const id = useId();
  useEffect(() => {
    let current = true;
    setFailure(false);
    void app.Models().then(
      (result) => {
        if (current) setModels(result);
      },
      () => {
        if (current) setFailure(true);
      },
    );
    return () => {
      current = false;
    };
  }, [attempt]);
  const options = [
    { value: "", label: t("agentPresets.default") },
    ...models.map((m) => ({ value: m.ref, label: m.displayName || m.ref })),
  ];
  return (
    <SettingsSection title={t("team.templateReviewMembers")}>
      {failure && (
        <SettingsFeedback kind="error" onRetry={() => setAttempt((n) => n + 1)}>
          {t("team.templateModelFailed")}
        </SettingsFeedback>
      )}
      <div className="team-template__members">
        {members.map((member, i) => {
          const error = errors[i];
          const expanded = active === i;
          const label = member.name.trim() || member.role || String(i + 1);
          const model = options.find((o) => o.value === member.initialModel)?.label || member.initialModel;
          const permission = t(
            member.permission === "read-only" ? "composer.permissionReadOnly" : "composer.permissionWorkspaceWrite",
          );
          const body = id + "-member-" + i;
          return (
            <article className="team-template__member" key={i}>
              <h3>
                <button
                  type="button"
                  className="team-template__summary"
                  aria-expanded={expanded}
                  aria-controls={body}
                  disabled={disabled}
                  onClick={() => setActive(expanded ? null : i)}
                >
                  <TeamAvatar name={label} />
                  <span className="team-template__details">
                    <strong>
                      {label}
                      {member.role && member.role !== label ? " · " + member.role : ""}
                    </strong>
                    <small>
                      {model} · {permission} · {member.folder || t("team.templateOwnFolder")}
                    </small>
                    {error && (
                      <span className="team-settings__invalid" role="alert">
                        {t(error)}
                      </span>
                    )}
                  </span>
                  <ChevronDown size={16} aria-hidden="true" />
                </button>
              </h3>
              <div id={body} hidden={!expanded} className="team-template__body">
                <SettingsField label={t("team.name")}>
                  <input
                    className="mem-input set-grow"
                    maxLength={40}
                    value={member.name}
                    disabled={disabled}
                    aria-invalid={!!error && error !== "team.templateRoleRequired"}
                    onChange={(e) => patch(i, { name: e.target.value })}
                  />
                </SettingsField>
                <SettingsField label={t("team.role")}>
                  <input
                    className="mem-input set-grow"
                    maxLength={24}
                    value={member.role}
                    disabled={disabled}
                    aria-invalid={error === "team.templateRoleRequired"}
                    onChange={(e) => patch(i, { role: e.target.value })}
                  />
                </SettingsField>
                <SettingsField label={t("team.instructions")} stacked>
                  <textarea
                    className="mem-textarea"
                    rows={3}
                    maxLength={8000}
                    value={member.instructions}
                    disabled={disabled}
                    onChange={(e) => patch(i, { instructions: e.target.value })}
                  />
                </SettingsField>
                <SettingsField label={t("team.model")}>
                  <SettingsSelect
                    value={member.initialModel}
                    options={options}
                    disabled={disabled}
                    onValueChange={(initialModel) => patch(i, { initialModel })}
                  />
                </SettingsField>
                <SettingsField label={t("settings.tab.permissions")}>
                  <SettingsSelect
                    value={member.permission}
                    disabled={disabled}
                    onValueChange={(permission) => patch(i, { permission })}
                    options={[
                      { value: "read-only", label: t("composer.permissionReadOnly") },
                      { value: "workspace-write", label: t("composer.permissionWorkspaceWrite") },
                    ]}
                  />
                </SettingsField>
                <TeamDirectoryField value={member.folder} disabled={disabled} onChange={(folder) => patch(i, { folder })} />
              </div>
            </article>
          );
        })}
      </div>
    </SettingsSection>
  );
}
