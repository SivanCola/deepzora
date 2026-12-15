import type { SectionProps } from "./settingsSectionTypes";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { normalizeNetworkView, PROXY_MODES, PROXY_TYPES, type ProxyMode } from "./settingsValues";
import { useState, useEffect } from "react";
import type { NetworkView } from "../lib/types";
import { useSettingsDraft } from "./SettingsExperience";
import { app } from "../lib/bridge";
import { SettingsSection, SettingsField } from "./SettingsForm";
import type { DictKey } from "../lib/i18n";
import { SettingsOptions } from "./SettingsOptions";

export function NetworkSection({ s, busy, apply }: SectionProps) {
  const t = useT();
  const savedNetwork = normalizeNetworkView(s.network);
  const [draft, setDraft] = useState<NetworkView>(savedNetwork);
  useEffect(() => setDraft(normalizeNetworkView(s.network)), [s.network]);
  const dirty = JSON.stringify(draft) !== JSON.stringify(savedNetwork);
  const setProxy = (next: Partial<NetworkView["proxy"]>) => {
    setDraft({ ...draft, proxy: { ...draft.proxy, ...next } });
  };
  const valid = draft.proxyMode !== "custom" || Boolean(draft.proxyUrl.trim() || (draft.proxy.server.trim() && draft.proxy.port > 0 && draft.proxy.port <= 65535));
  useSettingsDraft({ label: t("settings.tab.network"), dirty, busy, canSave: valid,
    save: () => apply(() => app.SetNetwork(draft)), discard: () => setDraft(savedNetwork) });

  return (
    <SettingsSection>
      <SettingsField label={t("settings.proxyMode")} hint={t(`settings.proxyMode.${draft.proxyMode}Hint` as DictKey)}>
        <SettingsOptions layout="field" className="set-seg" role="radiogroup" aria-label={t("settings.proxyMode")}>
          {PROXY_MODES.map((mode) => (
            <button
              key={mode}
              role="radio"
              aria-checked={draft.proxyMode === mode}
              className={`set-seg__btn${draft.proxyMode === mode ? " set-seg__btn--on" : ""}`}
              disabled={busy}
              onClick={() => setDraft({ ...draft, proxyMode: mode })}
            >
              {proxyModeLabel(mode, t)}
            </button>
          ))}
        </SettingsOptions>
      </SettingsField>

      {draft.proxyMode === "custom" && (
        <>
          <SettingsField label={t("settings.proxyType")}>
            <SettingsOptions layout="field" className="set-seg" role="radiogroup" aria-label={t("settings.proxyType")}>
              {PROXY_TYPES.map((typ) => (
                <button
                  key={typ}
                  role="radio"
                  aria-checked={draft.proxy.type === typ}
                  className={`set-seg__btn${draft.proxy.type === typ ? " set-seg__btn--on" : ""}`}
                  disabled={busy}
                  onClick={() => setProxy({ type: typ })}
                >
                  {typ.toUpperCase()}
                </button>
              ))}
            </SettingsOptions>
          </SettingsField>
          <SettingsField label={t("settings.proxyServer")}>
            <div className="settings-inline-controls">
            <input
              className="mem-input set-grow"
              placeholder="127.0.0.1"
              aria-label={t("settings.proxyServer")}
              value={draft.proxy.server}
              disabled={busy || !!draft.proxyUrl.trim()}
              onChange={(e) => setProxy({ server: e.target.value })}
            />
            <label className="set-label">{t("settings.proxyPort")}</label>
            <input
              className="mem-input set-narrow"
              placeholder="7890"
              aria-label={t("settings.proxyPort")}
              value={draft.proxy.port ? String(draft.proxy.port) : ""}
              disabled={busy || !!draft.proxyUrl.trim()}
              inputMode="numeric"
              onChange={(e) => setProxy({ port: Number(e.target.value) || 0 })}
            />
            </div>
          </SettingsField>
          <SettingsField label={t("settings.proxyUsername")}>
            <div className="settings-inline-controls">
            <input
              className="mem-input set-grow"
              value={draft.proxy.username}
              aria-label={t("settings.proxyUsername")}
              disabled={busy || !!draft.proxyUrl.trim()}
              onChange={(e) => setProxy({ username: e.target.value })}
            />
            <label className="set-label">{t("settings.proxyPassword")}</label>
            <input
              className="mem-input set-grow"
              type="password"
              aria-label={t("settings.proxyPassword")}
              value={draft.proxy.password}
              disabled={busy || !!draft.proxyUrl.trim()}
              onChange={(e) => setProxy({ password: e.target.value })}
            />
            </div>
          </SettingsField>
          <SettingsField label={t("settings.proxyUrl")} hint={t("settings.proxyUrlHint")}>
              <input
                className="mem-input set-grow"
                placeholder="socks5://127.0.0.1:7890"
                value={draft.proxyUrl}
                disabled={busy}
                onChange={(e) => setDraft({ ...draft, proxyUrl: e.target.value })}
              />
          </SettingsField>
          <SettingsField label={t("settings.noProxy")}>
            <input
              className="mem-input set-grow"
              placeholder="localhost,127.0.0.1,.local"
              value={draft.noProxy}
              disabled={busy}
              onChange={(e) => setDraft({ ...draft, noProxy: e.target.value })}
            />
          </SettingsField>
        </>
      )}
      <div className="settings-save-bar">
        <span role="status">{t(dirty ? "settings.models.unsaved" : "settings.models.saved")}</span>
        <button className="btn btn--small" disabled={busy || !dirty} onClick={() => setDraft(savedNetwork)}>{t("common.cancel")}</button>
        <button className="btn btn--primary btn--small" disabled={busy || !dirty || !valid} onClick={() => void apply(() => app.SetNetwork(draft))}>{t("settings.saveNetwork")}</button>
      </div>
    </SettingsSection>
  );
}

export function proxyModeLabel(mode: ProxyMode, t: ReturnType<typeof useT>): string {
  switch (mode) {
    case "auto":
      return t("settings.proxyMode.auto");
    case "custom":
      return t("settings.proxyMode.custom");
    case "off":
      return t("settings.proxyMode.off");
  }
}
