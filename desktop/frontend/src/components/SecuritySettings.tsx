import type { SectionProps } from "./settingsSectionTypes";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { SettingsSection, SettingsField } from "./SettingsForm";
import { RuleList } from "./SettingsRuleList";
import { app } from "../lib/bridge";
import { useState, useRef } from "react";
import { asArray } from "../lib/array";
import { useSettingsDraft } from "./SettingsExperience";
import { Tooltip } from "./Tooltip";
import { RefreshCw, CheckCircle2 } from "lucide-react";
import { ShellInterpreterFields } from "./SettingsShellSupport";
import { CopyButton } from "./CopyButton";

export function PermissionsSection({ s, busy, apply }: SectionProps) {
  const t = useT();
  return (
    <SettingsSection title={t("settings.permissionRules")} description={t("settings.ruleForm")}>
      <div className="set-rules-grid">
        {(["deny", "ask", "allow"] as const).map((list) => (
          <RuleList
            key={list}
            list={list}
            rules={s.permissions[list]}
            busy={busy}
            onAdd={(rule) => apply(() => app.AddPermissionRule(list, rule))}
            onRemove={async (rule) => { await apply(() => app.RemovePermissionRule(list, rule)); }}
          />
        ))}
      </div>
    </SettingsSection>
  );
}

export function SandboxSection({ s, busy, apply, windows }: SectionProps & { windows: boolean }) {
  const t = useT();
  const sb = s.sandbox;
  // A draft belongs to the snapshot it was edited against. A fresh authoritative
  // root wins immediately; a failed save of the same snapshot retains the draft.
  const [rootDraft, setRootDraft] = useState<{ base: string; value: string } | null>(null);
  const root = rootDraft?.base === sb.workspaceRoot ? rootDraft.value : sb.workspaceRoot;
  const rootSaving = useRef(false);
  const [saveResult, setSaveResult] = useState<boolean | null>(null);
  const effectiveWriteRoots = asArray(sb.effectiveWriteRoots).filter((path) => String(path).trim());
  const set = async (next: Partial<typeof sb>) => {
    const result = await apply(() => app.SetSandbox(next.bash ?? sb.bash, next.network ?? sb.network, next.workspaceRoot ?? sb.workspaceRoot, next.allowWrite ?? sb.allowWrite, next.shell ?? sb.shell));
    setSaveResult(result);
    return result;
  };
  const saveRoot = async () => {
    if (busy || rootSaving.current) return false;
    if (root === sb.workspaceRoot) return true;
    rootSaving.current = true;
    try {
      if (await set({ workspaceRoot: root })) {
        setRootDraft(current => current?.base === sb.workspaceRoot && current.value === root ? null : current);
        return true;
      }
      return false;
    }
    finally { rootSaving.current = false; }
  };
  useSettingsDraft({ label: t("settings.workspaceRoot"), dirty: root !== sb.workspaceRoot, busy, save: saveRoot, discard: () => setRootDraft(null) });
  const reloadSession = async () => {
    if (await apply(() => app.ReloadSettings())) { setRootDraft(null); setSaveResult(null); }
  };

  return (
    <SettingsSection
      className="sandbox-settings"
      title={t("settings.sandboxTitle")}
      description={t("settings.sandboxSaveScope")}
      actions={
        <Tooltip label={t("settings.reloadSessionConfigHint")}>
          <button type="button" className="btn btn--small" disabled={busy} onClick={() => void reloadSession()}>
            <RefreshCw size={14} aria-hidden="true" />
            <span>{t("settings.reloadSessionConfig")}</span>
          </button>
        </Tooltip>
      }
    >
      <ShellInterpreterFields sb={sb} windows={windows} busy={busy} setShell={(prefer) => void apply(() => app.SetShellPreference(prefer))} reloadSession={() => void reloadSession()} />
      <SettingsField className="sandbox-network" label={t(windows ? "settings.shellNetworkAccess" : "settings.allowNetwork")}>
        {windows ? <div className="sandbox-network__status"><span>{t("settings.shellNetworkUnrestricted")}</span><p className="sandbox-group__hint">{t("settings.shellNetworkUnrestrictedHint")}</p></div> :
        <label className="set-check set-check--inline">
          <input type="checkbox" checked={sb.network} disabled={busy} onChange={(e) => void set({ network: e.target.checked })} />
          {t("settings.allowNetwork")}
        </label>}
      </SettingsField>
      <div className="sandbox-group sandbox-group--files">
        <div className="sandbox-group__heading"><h3>{t(windows ? "settings.fileToolWriteScope" : "settings.writeScope")}</h3>
          <span className="sandbox-save-status" role="status">{busy ? t("settings.sandboxSaving") : saveResult === false ? t("settings.sandboxSaveFailed") : root !== sb.workspaceRoot ? t("settings.models.unsaved") : saveResult === true ? <><CheckCircle2 size={14} aria-hidden="true" />{t("settings.sandboxSaved")}</> : null}</span>
        </div>
        <p className="sandbox-group__hint">{t(windows ? "settings.fileToolWriteScopeHint" : "settings.writeScopeHint")}</p>
      <SettingsField label={t("settings.workspaceRoot")}>
        <div className="sandbox-root-control">
        <input
          className="mem-input set-grow"
          placeholder={t("settings.workspaceDefault")}
          aria-label={t("settings.workspaceRoot")}
          value={root}
          disabled={busy}
          onChange={(e) => { setRootDraft({ base: sb.workspaceRoot, value: e.target.value }); setSaveResult(null); }}
          onBlur={() => void saveRoot()}
          onKeyDown={(e) => { if (e.key === "Enter" && !e.nativeEvent.isComposing) { e.preventDefault(); void saveRoot(); } }}
        />
          <div className="sandbox-write-roots">
            <span>{t("settings.effectiveWriteRoots")}</span>
            {effectiveWriteRoots.length === 0 && <span className="mem-empty" role="status">{t("settings.noEffectiveWriteRoots")}</span>}
            {effectiveWriteRoots.map((path, index) => (
              <span className="set-rule set-rule--path" key={`${path}-${index}`}>
                <span>{path}</span><CopyButton text={path} showInlineLabel={false} label={t("settings.copyDirectory")} />
              </span>
            ))}
          </div>
        </div>
      </SettingsField>
      <RuleList
        list="allow_write"
        rules={sb.allowWrite}
        busy={busy}
        onAdd={(d) => set({ allowWrite: [...sb.allowWrite, d] })}
        onRemove={(d) => set({ allowWrite: sb.allowWrite.filter((x) => x !== d) })}
      />
      </div>
    </SettingsSection>
  );
}
