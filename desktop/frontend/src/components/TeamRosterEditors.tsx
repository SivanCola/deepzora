import { type AgentPresetDraft, AgentPresetEditor } from "./AgentPresetEditor";
import type {
  TeamPresetDefinition,
  TeamAgentSettings,
  TeamMutationResult,
  TeamGroupSettings,
  TeamAgentView as Agent,
} from "../generated/desktopContract.generated";
import { type NamedTarget, useRosterName, TeamEditorActions } from "./TeamRosterFields";
import { useTeamT } from "../lib/teamSettings.i18n";
import { useBotText } from "../lib/botChannels";
import { useState, useEffect } from "react";
import { type ModelInfo, normalizeToolApprovalMode } from "../lib/types";
import { useAgentPresets } from "../lib/useAgentPresets";
import { useTeamSave } from "../lib/useTeamSave";
import { app } from "../lib/bridge";
import { useSettingsDraft, SettingsSubpageHeader, SettingsFeedback } from "./SettingsExperience";
import { BotChannelsSettingsPage } from "./BotChannelsSettingsPage";
import { SettingsSection, SettingsField } from "./SettingsForm";
import { AgentPresetIconPicker } from "./AgentPresetIconPicker";
import { SettingsSelect } from "./SettingsSelect";
import { TeamDirectoryField } from "./TeamDirectoryField";
import { PermissionPresetChoice } from "./PermissionPresetChoice";
import { fullAccessProjectConfirmationKey } from "../lib/fullAccessConfirmation";
import { useT } from "../lib/i18n";
import { notifyTeamChanged } from "../lib/useTeam";
import { InlineConfirmButton } from "./InlineConfirmButton";

const presetCopy = (p: Omit<AgentPresetDraft, "scope">): TeamPresetDefinition => ({
  id: p.id,
  name: p.name,
  description: p.description,
  body: p.body,
  icon: p.icon ?? "",
  iconImage: p.iconImage ?? "",
  iconColor: p.iconColor ?? "",
  keepCoding: p.keepCoding,
  complete: p.complete,
  includeRuntimeContext: p.includeRuntimeContext,
  restrictTools: p.tools !== null,
  tools: p.tools ?? [],
});

function TeamCheck({
  label,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  checked: boolean;
  disabled: boolean;
  onChange: (value: boolean) => void;
}) {
  return (
    <label className="agent-preset-modes__option">
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      <span>{label}</span>
    </label>
  );
}

export function TeamAgentEditor({
  onGuide,
  onTemplates,
  records,
  writable,
  initial,
  memberID,
  requiredMain,
  revision,
  tabId,
  workspaceKey,
  onSaved,
  onCancel,
  onReload,
}: {
  onGuide: () => void;
  onTemplates: () => void;
  records: NamedTarget[];
  writable: boolean;
  initial: TeamAgentSettings;
  memberID: string;
  requiredMain: boolean;
  revision: number;
  tabId: string;
  workspaceKey: string;
  onSaved: (result: TeamMutationResult) => Promise<boolean>;
  onCancel: () => void;
  onReload: () => void;
}) {
  const t = useTeamT();
  const bt = useBotText();
  const [draft, setDraft] = useState(initial);
  const [presetID, setPresetID] = useState<string | undefined>();
  const [editingPreset, setEditingPreset] = useState(false);
  const [editingIcon, setEditingIcon] = useState(false);
  const [channelsOpen, setChannelsOpen] = useState(false);
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [modelError, setModelError] = useState<string | null>(null);
  const presets = useAgentPresets(tabId, workspaceKey);
  const operation = useTeamSave(onSaved);
  const patch = (next: Partial<TeamAgentSettings>) => setDraft((previous) => ({ ...previous, ...next }));
  const dirty = editingIcon || JSON.stringify(draft) !== JSON.stringify(initial) || presetID !== undefined;
  const name = useRosterName("agent", memberID, records, draft.name, (value) => patch({ name: value }), operation);
  const invalid =
    !writable ||
    !!name.error ||
    !draft.name.trim() ||
    Array.from(draft.name).length > 40 ||
    editingIcon ||
    operation.error === "conflict";
  const submit = () =>
    operation.save(draft, (requestId) =>
      app.SaveTeamAgent({
        id: memberID,
        expectedRevision: revision,
        requestId,
        settings: { ...draft, name: draft.name.trim() },
      }),
    );
  const guard = useSettingsDraft({
    label: t("team.members"),
    order: 1,
    dirty,
    busy: operation.busy,
    canSave: !invalid,
    save: submit,
    discard: () => {
      setDraft(initial);
      setPresetID(undefined);
    },
  });
  useEffect(() => {
    let current = true;
    void app.Models().then(
      (list) => {
        if (current) setModels(list);
      },
      (cause) => {
        if (current) setModelError(String(cause));
      },
    );
    return () => {
      current = false;
    };
  }, []);
  if (channelsOpen)
    return (
      <>
        <SettingsSubpageHeader
          title={`${draft.name} · ${bt.channelsSection}`}
          description={bt.memberHint}
          onBack={() => setChannelsOpen(false)}
        />
        <BotChannelsSettingsPage memberId={memberID} />
      </>
    );
  if (editingPreset) {
    const p = draft.preset;
    const snapshot: AgentPresetDraft = {
      id: p?.id && p.id !== "default" ? p.id : "team-member",
      name: p?.name || draft.name,
      description: p?.description ?? "",
      icon: p?.icon ?? "",
      iconImage: p?.iconImage ?? "",
      iconColor: p?.iconColor ?? "",
      body: p?.body ?? "",
      keepCoding: p?.keepCoding ?? true,
      complete: p?.complete ?? false,
      includeRuntimeContext: p?.includeRuntimeContext ?? true,
      tools: p?.restrictTools ? p.tools : null,
      scope: "user",
    };
    return (
      <AgentPresetEditor
        initial={snapshot}
        editing
        presets={presets.view?.presets ?? []}
        busy={operation.busy}
        onCancel={() => setEditingPreset(false)}
        onSave={async (value) => {
          patch({ preset: presetCopy(value) });
          setPresetID(undefined);
          setEditingPreset(false);
          return true;
        }}
      />
    );
  }
  return (
    <>
      <form
        className="team-settings__member-editor"
        onSubmit={(event) => {
          event.preventDefault();
          if (name.error) name.focus();
          else if (dirty && !invalid && !operation.busy) void submit();
        }}
      >
        <SettingsSubpageHeader
          title={memberID ? draft.name : t("team.newAgent")}
          description={t("team.createHint")}
          onBack={onCancel}
          actions={
            !memberID && (
              <>
                <button type="button" className="btn btn--small" disabled={operation.busy} onClick={onGuide}>
                  {t("team.guide")}
                </button>
                <button
                  type="button"
                  className="btn btn--small"
                  disabled={operation.busy || !writable}
                  onClick={onTemplates}
                >
                  {t("team.fromTemplate")}
                </button>
              </>
            )
          }
        />
        {(presets.error || modelError) && <SettingsFeedback kind="error">{presets.error || modelError}</SettingsFeedback>}
        <SettingsSection>
          <div className="team-settings__member-fields">
            {name.field}
            <SettingsField label={t("team.role")} stacked>
              <input
                className="mem-input set-grow"
                placeholder={t("team.roleExample")}
                maxLength={24}
                value={draft.role}
                disabled={operation.busy}
                onChange={(e) => patch({ role: e.target.value })}
              />
            </SettingsField>
          </div>
          <SettingsField label={t("team.instructions")} stacked>
            <textarea
              className="mem-textarea"
              rows={3}
              placeholder={t("team.instructionsExample")}
              maxLength={8000}
              value={draft.instructions}
              disabled={operation.busy}
              onChange={(e) => patch({ instructions: e.target.value })}
            />
          </SettingsField>
          <div className="team-settings__member-options">
            <details className="team-settings__options">
              <summary>{t("team.avatarOptions")}</summary>
              <SettingsField label={t("agentPresets.icon")}>
                <AgentPresetIconPicker
                  icon={draft.avatar.glyph}
                  color={draft.avatar.color}
                  image={draft.avatar.image}
                  disabled={operation.busy}
                  onEditingChange={setEditingIcon}
                  onChange={(glyph, image, color) => patch({ avatar: { glyph, image, color } })}
                />
              </SettingsField>
            </details>
            <details className="team-settings__options">
              <summary>{t("team.advancedMember")}</summary>
              <SettingsField label={t("team.preset")} hint={t("team.presetHint")}>
                <SettingsSelect
                  value={presetID ?? ""}
                  disabled={operation.busy}
                  onValueChange={(id) => {
                    setPresetID(id || undefined);
                    const p = presets.view?.presets.find((p) => p.id === id);
                    if (p)
                      patch({ preset: presetCopy(p), avatar: { glyph: p.icon, color: p.iconColor, image: p.iconImage } });
                  }}
                  options={[
                    { value: "", label: t("common.none") },
                    ...(presets.view?.presets ?? []).map((p) => ({ value: p.id, label: p.name })),
                  ]}
                />
              </SettingsField>
              <button
                className="btn btn--small"
                type="button"
                disabled={operation.busy}
                onClick={() => setEditingPreset(true)}
              >
                {t("agentPresets.edit")}
              </button>
              <SettingsField label={t("team.model")}>
                <SettingsSelect
                  value={draft.initialModel}
                  disabled={operation.busy}
                  onValueChange={(initialModel) => patch({ initialModel })}
                  options={[
                    { value: "", label: t("agentPresets.default") },
                    ...models.map((m) => ({ value: m.ref, label: m.displayName || m.ref })),
                  ]}
                />
              </SettingsField>
              <TeamDirectoryField
                value={draft.folder}
                disabled={operation.busy || !writable}
                onChange={(folder) => patch({ folder })}
              />
            </details>
          </div>
          <div className="team-settings__member-access">
            <SettingsField label={t("settings.tab.permissions")}>
              <PermissionPresetChoice
                value={normalizeToolApprovalMode(draft.permission)}
                disabled={operation.busy}
                scopeKey={`team-member:${memberID}:${revision}`}
                projectConfirmationKey={fullAccessProjectConfirmationKey({ workspacePath: draft.folder })}
                onPick={(permission) => patch({ permission })}
              />
            </SettingsField>
            <div className="team-settings__choices">
              <TeamCheck
                label={t("team.main")}
                checked={draft.main}
                disabled={operation.busy || requiredMain}
                onChange={(main) => patch({ main })}
              />
              <TeamCheck
                label={t("team.pinned")}
                checked={draft.pinned}
                disabled={operation.busy}
                onChange={(pinned) => patch({ pinned })}
              />
              <TeamCheck
                label={t("team.hidden")}
                checked={draft.hidden}
                disabled={operation.busy}
                onChange={(hidden) => patch({ hidden })}
              />
            </div>
          </div>
          {requiredMain && <p className="team-settings__hint">{t("team.requiredMain")}</p>}
        </SettingsSection>
        <TeamEditorActions
          name={name}
          busy={operation.busy}
          error={operation.error}
          invalid={invalid}
          dirty={dirty}
          cancel={() => guard.leave(onCancel)}
          reload={onReload}
        />
      </form>
      {memberID ? (
        <SettingsSection title={bt.channelsSection} description={bt.memberHint}>
          <button className="btn" type="button" disabled={dirty || operation.busy} onClick={() => setChannelsOpen(true)}>
            {bt.channelsSection}
          </button>
          {dirty && <SettingsFeedback kind="info">{bt.memberSavedFirst}</SettingsFeedback>}
        </SettingsSection>
      ) : null}
    </>
  );
}

export function TeamGroupEditor({
  joining,
  records,
  writable,
  initial,
  groupID,
  revision,
  members,
  onSaved,
  onCancel,
  onReload,
}: {
  joining?: string;
  records: NamedTarget[];
  writable: boolean;
  initial: TeamGroupSettings;
  groupID: string;
  revision: number;
  members: Agent[];
  onSaved: (result: TeamMutationResult) => Promise<boolean>;
  onCancel: () => void;
  onReload: () => void;
}) {
  const t = useT();
  const [draft, setDraft] = useState(() => (joining ? { ...initial, members: [...initial.members, joining] } : initial));
  const [limit, setLimit] = useState(String(initial.relayLimit));
  const badLimit = !limit.trim() || !Number.isInteger(draft.relayLimit) || draft.relayLimit < 0 || draft.relayLimit > 200;
  const operation = useTeamSave(onSaved);
  const patch = (next: Partial<TeamGroupSettings>) => setDraft((previous) => ({ ...previous, ...next }));
  const name = useRosterName("group", groupID, records, draft.name, (value) => patch({ name: value }), operation);
  const opening =
    draft.mode === "admin" ? [draft.admin].filter(Boolean) : [...new Set([draft.admin, ...draft.members].filter(Boolean))];
  const speakers = opening
    .map((id) => members.find((m) => m.id === id)?.name)
    .filter(Boolean)
    .join(" → ");
  const dirty = badLimit || JSON.stringify(draft) !== JSON.stringify(initial);
  const [stopping, setStopping] = useState(false);
  const [stopFeedback, setStopFeedback] = useState<{ error: boolean; message: string }>();
  const stop = async () => {
    if (stopping || !writable) return;
    setStopping(true);
    setStopFeedback(undefined);
    try {
      await app.StopTeamGroup(groupID);
      operation.clearError();
      notifyTeamChanged();
      setStopFeedback({ error: false, message: t("team.stopRequested") });
    } catch (cause) {
      setStopFeedback({ error: true, message: String(cause) });
    } finally {
      setStopping(false);
    }
  };
  const invalid =
    !writable ||
    !!name.error ||
    stopping ||
    operation.error === "conflict" ||
    !draft.name.trim() ||
    draft.members.length < 2 ||
    draft.members.length > 12 ||
    badLimit ||
    ((draft.mode === "admin" || !!draft.admin) && !draft.members.includes(draft.admin));
  const submit = () => {
    setStopFeedback(undefined);
    return operation.save(draft, (requestId) =>
      app.SaveTeamGroup({
        id: groupID,
        expectedRevision: revision,
        requestId,
        settings: { ...draft, name: draft.name.trim() },
      }),
    );
  };
  const guard = useSettingsDraft({
    label: t("team.groups"),
    dirty,
    busy: operation.busy,
    canSave: !invalid,
    save: submit,
    discard: () => {
      setDraft(initial);
      setLimit(String(initial.relayLimit));
    },
  });
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (name.error) name.focus();
        else if (dirty && !invalid && !operation.busy) void submit();
      }}
    >
      <SettingsSubpageHeader
        title={groupID ? draft.name : t("team.newGroup")}
        description={t("team.groupHint")}
        onBack={onCancel}
      />
      {operation.error === "busy" && groupID && (
        <InlineConfirmButton
          label={t("team.stop")}
          confirmLabel={t("team.confirmStop")}
          cancelLabel={t("common.cancel")}
          danger
          disabled={stopping || !writable}
          onConfirm={stop}
        />
      )}
      {stopFeedback && (
        <SettingsFeedback kind={stopFeedback.error ? "error" : "info"}>{stopFeedback.message}</SettingsFeedback>
      )}
      <SettingsSection>
        {name.field}
        <SettingsField label={t("team.notice")} stacked>
          <textarea
            className="mem-textarea"
            rows={4}
            maxLength={2000}
            value={draft.notice}
            disabled={operation.busy}
            onChange={(e) => patch({ notice: e.target.value })}
          />
        </SettingsField>
        <SettingsField
          label={t("team.members")}
          stacked
          hint={t(draft.members.length < 2 ? "team.selectedMembers" : "team.selectedCount", { count: draft.members.length })}
        >
          <div className="team-settings__choices">
            {members.map((member) => (
              <TeamCheck
                key={member.id}
                label={member.name}
                checked={draft.members.includes(member.id)}
                disabled={operation.busy || (draft.members.length >= 12 && !draft.members.includes(member.id))}
                onChange={(checked) =>
                  patch({
                    members: checked ? [...draft.members, member.id] : draft.members.filter((id) => id !== member.id),
                    admin: !checked && draft.admin === member.id ? "" : draft.admin,
                  })
                }
              />
            ))}
          </div>
        </SettingsField>
        <SettingsField
          label={t("team.admin")}
          hint={draft.mode === "admin" && !draft.admin ? t("team.adminRequired") : undefined}
        >
          <SettingsSelect
            value={draft.admin}
            disabled={operation.busy}
            onValueChange={(admin) => patch({ admin })}
            options={[
              { value: "", label: t("common.none") },
              ...members
                .filter((member) => draft.members.includes(member.id))
                .map((member) => ({ value: member.id, label: member.name })),
            ]}
          />
        </SettingsField>
        <SettingsField label={t("team.mode")}>
          <SettingsSelect
            value={draft.mode}
            disabled={operation.busy}
            onValueChange={(mode) => patch({ mode })}
            options={[
              { value: "everyone", label: t("team.modeEveryone") },
              { value: "admin", label: t("team.modeAdmin") },
            ]}
          />
        </SettingsField>
        {draft.members.length >= 2 && speakers && (
          <div className="team-settings__preview" role="status">
            {draft.mode === "admin" ? (
              t("team.groupModeAdmin", { name: speakers })
            ) : (
              <>
                <p>{t("team.groupOpening")}</p>
                <p>{speakers}</p>
              </>
            )}
          </div>
        )}
        <SettingsField label={t("team.relayLimit")} hint={<span>{t("team.relayHelp")}</span>}>
          <input
            className="mem-input"
            type="number"
            min={0}
            max={200}
            step={1}
            required
            value={limit}
            aria-invalid={badLimit}
            disabled={operation.busy}
            onChange={(e) => {
              setLimit(e.target.value);
              patch({ relayLimit: Number(e.target.value) });
            }}
          />
          <span className={badLimit ? "team-settings__invalid" : "team-settings__hint"} role="status">
            {badLimit
              ? t("team.relayInvalid")
              : draft.relayLimit === 0
                ? t("team.relayAutomatic", { count: 3 * draft.members.length })
                : t("team.relayFixed", { count: draft.relayLimit })}
          </span>
        </SettingsField>
        <TeamDirectoryField
          group
          value={draft.folder}
          disabled={operation.busy || !writable}
          onChange={(folder) => patch({ folder })}
        />
        <div className="team-settings__choices">
          <TeamCheck
            label={t("team.pinned")}
            checked={draft.pinned}
            disabled={operation.busy}
            onChange={(pinned) => patch({ pinned })}
          />
          <TeamCheck
            label={t("team.hidden")}
            checked={draft.hidden}
            disabled={operation.busy}
            onChange={(hidden) => patch({ hidden })}
          />
        </div>
        {groupID && (
          <TeamCheck
            label={t("team.archived")}
            checked={draft.archived}
            disabled={operation.busy}
            onChange={(archived) => patch({ archived })}
          />
        )}
      </SettingsSection>
      <TeamEditorActions
        name={name}
        busy={operation.busy}
        error={operation.error}
        invalid={invalid}
        dirty={dirty}
        cancel={() => guard.leave(onCancel)}
        reload={onReload}
      />
    </form>
  );
}
