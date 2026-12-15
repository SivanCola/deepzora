import type { SectionProps } from "./settingsSectionTypes";
import { useI18n, normalizeLangPref, type LangPref, type DictKey } from "../lib/i18n";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import {
  normalizeCloseBehavior,
  normalizeDesktopCurrency,
  normalizeStatusBarStyle,
  LANGUAGE_PREFS,
  type DesktopCurrency,
  closeBehaviorLabel,
} from "./settingsValues";
import { useId, useState, useEffect } from "react";
import {
  type GenerativePreset,
  getGenerativePreset,
  setGenerativePreset,
  generativeMusic,
} from "../lib/generative-music";
import {
  type SoundWavPref,
  getSuccessPreference,
  getAttentionPreference,
  getNotificationVolume,
  setNotificationVolume as persistNotificationVolume,
  setSuccessPreference,
  playSuccessChime,
  setAttentionPreference,
  playAttentionChime,
} from "../lib/sound";
import { desktopHost } from "../lib/desktopHost";
import { normalizeStatusBarItems, type StatusBarItemId, statusBarItemLabel } from "../lib/statusBarItems";
import { app } from "../lib/bridge";
import { SettingsSection, SettingsField } from "./SettingsForm";
import {
  Languages,
  CircleDollarSign,
  Monitor,
  Power,
  Volume2,
  ChevronUp,
  ChevronDown,
  PanelBottom,
  ListChecks,
  Play,
} from "lucide-react";
import { SettingsOptions } from "./SettingsOptions";
import { SessionExperienceSettings } from "./SessionExperienceSettings";
import { ErrorMessage } from "./ErrorMessage";
import { ToggleSegment } from "./ToggleSegment";
import { DesktopCloseBehaviorHint } from "./DesktopCloseBehaviorHint";
import { Tooltip } from "./Tooltip";
import { NotificationVolumeSlider } from "./NotificationVolumeSlider";
import { SoundSelect } from "./SoundSelect";
import { StatusBarItemsEditor } from "./StatusBarItemsEditor";
import { SettingsSelect } from "./SettingsSelect";

export function GeneralSection({ s, busy, apply, agentRunning, onStatusBarItems }: SectionProps & {
  agentRunning: boolean;
  onStatusBarItems: (items: StatusBarItemId[]) => void;
}) {
  const { setPref } = useI18n();
  const t = useT();
  const closeBehavior = normalizeCloseBehavior(s.closeBehavior);
  const soundPanelId = useId();
  const languagePref = normalizeLangPref(s.desktopLanguage);
  const desktopCurrency = normalizeDesktopCurrency(s.desktopCurrency);
  const [genMusicPreset, setGenMusicPreset] = useState<GenerativePreset>(getGenerativePreset());
  const [soundPref, setSoundPref] = useState<SoundWavPref>(getSuccessPreference());
  const [attentionPref, setAttentionPref] = useState<SoundWavPref>(getAttentionPreference());
  const [notificationVolume, setNotificationVolume] = useState(getNotificationVolume);
  const [soundExpanded, setSoundExpanded] = useState(false);
  const [graphics, setGraphics] = useState<import("../lib/desktopHost").GraphicsSettingsState | null>(null);
  const [graphicsBusy, setGraphicsBusy] = useState(false);
  const [graphicsError, setGraphicsError] = useState<string | null>(null);
  useEffect(() => {
    let active = true;
    const host = desktopHost();
    if (host.kind === "electron") void host.native.graphics.get().then((value) => { if (active) setGraphics(value); }).catch(() => undefined);
    return () => { active = false; };
  }, []);
  const updateGraphics = (enabled: boolean) => {
    const host = desktopHost();
    if (host.kind !== "electron" || graphicsBusy) return;
    setGraphicsBusy(true); setGraphicsError(null);
    void host.native.graphics.setHardwareAcceleration(enabled).then((value) => { setGraphics(value); }).catch((error: unknown) => { setGraphicsError(error instanceof Error ? error.message : String(error)); }).finally(() => setGraphicsBusy(false));
  };
  const statusBarStyle = normalizeStatusBarStyle(s.statusBarStyle);
  const statusBarItems = normalizeStatusBarItems(s.statusBarItems);
  const soundStatus = summarizeSoundStatus(genMusicPreset, soundPref, attentionPref, notificationVolume);
  const setLanguage = (next: LangPref) => {
    setPref(next);
    void apply(() => app.SetDesktopLanguage(next));
  };
  return (
    <>
      <SettingsSection title={t("settings.general.sectionAppearance")} description={t("settings.general.sectionAppearanceHint")}>
      <SettingsField label={t("settings.language")} hint={t("settings.languageHint")} icon={<Languages size={18} />}>
        <SettingsOptions layout="field" className="set-seg">
          {LANGUAGE_PREFS.map((pref) => (
            <button
              key={pref || "auto"}
              className={`set-seg__btn${languagePref === pref ? " set-seg__btn--on" : ""}`}
              disabled={busy}
              onClick={() => setLanguage(pref)}
            >
              {pref === "" ? t("settings.langAuto") : pref === "zh" ? "中文" : "English"}
            </button>
          ))}
        </SettingsOptions>
      </SettingsField>
      <SettingsField label={t("settings.currency")} hint={t("settings.currencyHint")} icon={<CircleDollarSign size={18} />}>
        <SettingsOptions layout="field" className="set-seg">
          {(["", "CNY", "USD"] as DesktopCurrency[]).map((currency) => (
            <button
              key={currency || "auto"}
              className={`set-seg__btn${desktopCurrency === currency ? " set-seg__btn--on" : ""}`}
              disabled={busy || agentRunning}
              onClick={() => void apply(() => app.SetDesktopCurrency(currency))}
            >
              {currency === "" ? t("settings.currencyAuto") : currency}
            </button>
          ))}
        </SettingsOptions>
      </SettingsField>
      </SettingsSection>

      <SessionExperienceSettings snapshot={s} busy={busy} apply={apply} />

      <SettingsSection title={t("settings.general.sectionSystem")} description={t("settings.general.sectionSystemHint")}>
      {graphics && <SettingsField label={<span className="settings-graphics-label"><span>{t("settings.hardwareAcceleration")}</span>{graphics.restartRequired && graphics.override === "none" && <span className="settings-graphics-status">{t("settings.hardwareAccelerationRestartShort")}</span>}{graphics.override !== "none" && <span className="settings-graphics-status settings-graphics-status--warning">{t("settings.hardwareAccelerationOverride")}</span>}{graphicsError && <span className="settings-graphics-status settings-graphics-status--error" role="alert"><ErrorMessage error={graphicsError} /></span>}</span>} hint={t("settings.hardwareAccelerationHint")} icon={<Monitor size={18} />}>
        <div className="settings-graphics-control">
          <ToggleSegment value={graphics.hardwareAcceleration} disabled={graphicsBusy || !graphics.writable || graphics.override !== "none"} onChange={updateGraphics} />
        </div>
      </SettingsField>}
      <SettingsField label={t("settings.closeBehavior")} hint={<DesktopCloseBehaviorHint backgroundSelected={closeBehavior === "background"} hint={t("settings.closeBehaviorHint")} unavailableHint={t("settings.closeBehaviorUnavailable")} />} icon={<Power size={18} />}>
        <SettingsOptions layout="field" className="set-seg">
          {(["background", "quit"] as const).map((mode) => (
            <button
              key={mode}
              className={`set-seg__btn${closeBehavior === mode ? " set-seg__btn--on" : ""}`}
              disabled={busy}
              onClick={() => void apply(() => app.SetCloseBehavior(mode))}
            >
              {closeBehaviorLabel(mode, t)}
            </button>
          ))}
        </SettingsOptions>
      </SettingsField>
      <SettingsField label={t("settings.sound")} hint={t("settings.soundHint")} icon={<Volume2 size={18} />} stacked>
        <div className={`settings-sound-editor${soundExpanded ? " settings-sound-editor--expanded" : ""}`}>
          <div className="settings-sound-editor__summary">
            <span className={`settings-sound-editor__status settings-sound-editor__status--${soundStatus}`}>
              {t(`settings.soundStatus.${soundStatus}`)}
            </span>
            <Tooltip label={t(soundExpanded ? "settings.soundCollapse" : "settings.soundExpand")}>
              <button
                type="button"
                className="settings-sound-editor__toggle"
                aria-expanded={soundExpanded}
                aria-controls={soundPanelId}
                aria-label={t(soundExpanded ? "settings.soundCollapse" : "settings.soundExpand")}
                onClick={() => setSoundExpanded((open) => !open)}
              >
                {soundExpanded ? <ChevronUp size={15} aria-hidden="true" /> : <ChevronDown size={15} aria-hidden="true" />}
              </button>
            </Tooltip>
          </div>
          {soundExpanded && (
            <div className="settings-sound-editor__list" id={soundPanelId}>
              <div className="settings-sound-row">
                <span className="settings-sound-row__label">{t("settings.generativeMusic")}</span>
                <GenMusicSelect
                  value={genMusicPreset}
                  onChange={(next) => {
                    setGenMusicPreset(next);
                    setGenerativePreset(next);
                    if (next === "off") {
                      generativeMusic.stop();
                    } else {
                      if (generativeMusic.isRunning) {
                        generativeMusic.setPreset(next);
                      } else if (agentRunning) {
                        generativeMusic.start(next);
                      }
                      generativeMusic.playPreview(next);
                    }
                  }}
                  onPreview={() => { if (genMusicPreset !== "off") generativeMusic.playPreview(genMusicPreset); }}
                  previewDisabled={genMusicPreset === "off"}
                />
              </div>
              <div className="settings-sound-row">
                <span className="settings-sound-row__label">{t("settings.notificationVolume")}</span>
                <NotificationVolumeSlider
                  value={notificationVolume}
                  onChange={(next) => setNotificationVolume(persistNotificationVolume(next))}
                />
              </div>
              <div className="settings-sound-row">
                <span className="settings-sound-row__label">{t("settings.notificationSoundSuccess")}</span>
                <SoundSelect
                  value={soundPref}
                  onChange={(next) => {
                    setSoundPref(next);
                    setSuccessPreference(next);
                    playSuccessChime();
                  }}
                  onPreview={playSuccessChime}
                  previewDisabled={soundPref === "off"}
                />
              </div>
              <div className="settings-sound-row">
                <span className="settings-sound-row__label">{t("settings.notificationSoundAttention")}</span>
                <SoundSelect
                  value={attentionPref}
                  onChange={(next) => {
                    setAttentionPref(next);
                    setAttentionPreference(next);
                    playAttentionChime();
                  }}
                  onPreview={playAttentionChime}
                  previewDisabled={attentionPref === "off"}
                />
              </div>
            </div>
          )}
        </div>
      </SettingsField>
      <SettingsField label={t("settings.statusBarStyle")} hint={t("settings.statusBarStyleHint")} icon={<PanelBottom size={18} />}>
        <SettingsOptions layout="field" className="set-seg">
          {(["icon", "text"] as const).map((style) => (
            <button
              key={style}
              className={`set-seg__btn${statusBarStyle === style ? " set-seg__btn--on" : ""}`}
              disabled={busy}
              onClick={() => void apply(() => app.SetStatusBarStyle(style))}
            >
              {t(`settings.statusBarStyle.${style}`)}
            </button>
          ))}
        </SettingsOptions>
      </SettingsField>
      <SettingsField label={t("settings.statusBarItems")} hint={t("settings.statusBarItemsHint")} icon={<ListChecks size={18} />} className="status-bar-items-setting" stacked>
        <StatusBarItemsEditor
          items={statusBarItems}
          busy={busy}
          onChange={onStatusBarItems}
          itemLabel={(id) => statusBarItemLabel(id, t)}
        />
      </SettingsField>
    </SettingsSection>
    </>
  );
}

const GENRE_OPTIONS: { value: GenerativePreset; labelKey: DictKey }[] = [
  { value: "off", labelKey: "settings.generativeMusic.off" },
  { value: "ethereal", labelKey: "settings.generativeMusic.presets.ethereal" },
  { value: "classic", labelKey: "settings.generativeMusic.presets.classic" },
  { value: "digital", labelKey: "settings.generativeMusic.presets.digital" },
  { value: "retro", labelKey: "settings.generativeMusic.presets.retro" },
];

function summarizeSoundStatus(
  music: GenerativePreset,
  success: SoundWavPref,
  attention: SoundWavPref,
  notificationVolume: number,
): "allOff" | "enabled" | "custom" {
  const notificationsAudible = notificationVolume > 0;
  const enabledCount = [
    music !== "off",
    notificationsAudible && success !== "off",
    notificationsAudible && attention !== "off",
  ].filter(Boolean).length;
  if (enabledCount === 0) return "allOff";
  if (enabledCount === 1) return "enabled";
  return "custom";
}

function GenMusicSelect({
  value,
  onChange,
  onPreview,
  previewDisabled,
}: {
  value: GenerativePreset;
  onChange: (v: GenerativePreset) => void;
  onPreview: () => void;
  previewDisabled?: boolean;
}) {
  const t = useT();
  return (
    <div className="sound-select">
      <SettingsSelect value={value} onValueChange={next => onChange(next as GenerativePreset)}
        aria-label={t("settings.generativeMusic")}
        options={GENRE_OPTIONS.map(option => ({ value: option.value, label: t(option.labelKey) }))} />
      {!previewDisabled && (
        <button className="chip chip--icon" type="button" title={t("settings.generativeMusicPreview")} aria-label={t("settings.generativeMusicPreview")} onClick={onPreview}>
          <Play size={13} aria-hidden="true" />
        </button>
      )}

    </div>
  );
}
