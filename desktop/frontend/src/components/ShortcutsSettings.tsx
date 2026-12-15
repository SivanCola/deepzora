import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { useState, useEffect, type KeyboardEvent as ReactKeyboardEvent } from "react";
import {
  detectShortcutPlatform,
  type ShortcutAction,
  onShortcutsChanged,
  shortcutDefinitions,
  comboFromKeyboardEvent,
  shortcutAcceptsCombo,
  shortcutConflict,
  saveCustomShortcut,
  resetCustomShortcuts,
  resolvedShortcutCombo,
  formatShortcutCombo,
} from "../lib/keyboardShortcuts";
import { SettingsSection } from "./SettingsForm";
import { RefreshCw } from "lucide-react";
import { ShortcutComboDisplay } from "./ShortcutComboDisplay";

export function ShortcutsSection() {
  const t = useT();
  const [platform] = useState(() => detectShortcutPlatform());
  const [revision, setRevision] = useState(0);
  const [recording, setRecording] = useState<ShortcutAction | null>(null);
  const [conflict, setConflict] = useState<{ action: ShortcutAction; conflictAction: ShortcutAction } | null>(null);
  const [unsupportedAction, setUnsupportedAction] = useState<ShortcutAction | null>(null);

  useEffect(() => onShortcutsChanged(() => setRevision((value) => value + 1)), []);

  const definitions = shortcutDefinitions();
  const commitShortcut = (action: ShortcutAction, event: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      setConflict(null);
      setUnsupportedAction(null);
      setRecording(null);
      return;
    }
    const combo = comboFromKeyboardEvent(event.nativeEvent);
    if (!combo) return;
    if (!shortcutAcceptsCombo(action, combo)) {
      // Let the browser move focus before onBlur cancels recording. Updating
      // recording state synchronously here can keep focus on the re-rendered
      // button in WebKit.
      if (event.key === "Tab") {
        const recorder = event.currentTarget;
        queueMicrotask(() => {
          // Native Tab normally moves focus first. If this WebView does not,
          // release focus so the recorder cannot become a keyboard trap.
          if (document.activeElement === recorder) recorder.blur();
        });
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      setConflict(null);
      setUnsupportedAction(action);
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    const conflictDefinition = shortcutConflict(action, combo, platform);
    if (conflictDefinition) {
      setUnsupportedAction(null);
      setConflict({ action, conflictAction: conflictDefinition.action });
      return;
    }
    saveCustomShortcut(action, combo);
    setConflict(null);
    setUnsupportedAction(null);
    setRecording(null);
    setRevision((value) => value + 1);
  };

  return (
    <SettingsSection
      title={t("settings.shortcutsTitle")}
      description={t("settings.shortcutsHint")}
      actions={
        <button
          className="chip chip--icon"
          type="button"
          title={t("settings.shortcutsResetAll")}
          aria-label={t("settings.shortcutsResetAll")}
          onClick={() => {
            resetCustomShortcuts();
            setConflict(null);
            setUnsupportedAction(null);
            setRecording(null);
            setRevision((value) => value + 1);
          }}
        >
          <RefreshCw size={14} />
        </button>
      }
    >
      <div className="shortcuts-settings" data-revision={revision}>
        {conflict && (
          <div className="shortcuts-settings__conflict" role="alert">
            {t("settings.shortcutsConflict", {
              action: t(definitions.find((definition) => definition.action === conflict.action)?.labelKey ?? "settings.tab.shortcuts"),
              conflict: t(definitions.find((definition) => definition.action === conflict.conflictAction)?.labelKey ?? "settings.tab.shortcuts"),
            })}
          </div>
        )}
        {unsupportedAction && (
          <div className="shortcuts-settings__conflict" role="alert">
            {t("settings.shortcutsEnterOnly", {
              action: t(definitions.find((definition) => definition.action === unsupportedAction)?.labelKey ?? "settings.tab.shortcuts"),
            })}
          </div>
        )}
        {definitions.map((definition) => {
          const resolved = resolvedShortcutCombo(definition.action, platform);
          const defaultCombo = definition.defaults[platform];
          const display = formatShortcutCombo(resolved, platform);
          const isCustom = formatShortcutCombo(resolved, platform) !== formatShortcutCombo(defaultCombo, platform);
          const isRecording = recording === definition.action;
          return (
            <div className="shortcuts-settings__row" key={definition.action}>
              <div className="shortcuts-settings__copy">
                <div className="shortcuts-settings__label">{t(definition.labelKey)}</div>
                <div className="shortcuts-settings__desc">{t(definition.descriptionKey)}</div>
              </div>
              <div className="shortcuts-settings__control">
                <button
                  className={`shortcuts-settings__key${isRecording ? " shortcuts-settings__key--recording" : ""}${definition.configurable === false ? " shortcuts-settings__key--locked" : ""}`}
                  type="button"
                  data-shortcut-action={definition.action}
                  disabled={definition.configurable === false}
                  aria-label={isRecording ? t("settings.shortcutsRecording") : display}
                  aria-pressed={isRecording}
                  onClick={(event) => {
                    setRecording(definition.action);
                    setConflict(null);
                    setUnsupportedAction(null);
                    // WebKit (the desktop WKWebView) does not focus buttons on
                    // click, and the recorder listens for keys on the button —
                    // without this the recorder never receives any keydown.
                    event.currentTarget.focus();
                  }}
                  onBlur={() => {
                    if (!isRecording) return;
                    setConflict(null);
                    setUnsupportedAction(null);
                    setRecording(null);
                  }}
                  onKeyDown={(event) => isRecording && commitShortcut(definition.action, event)}
                >
                  {isRecording ? t("settings.shortcutsRecording") : <ShortcutComboDisplay combo={resolved} platform={platform} />}
                </button>
                <button
                  className="chip"
                  type="button"
                  disabled={!isCustom}
                  onClick={() => {
                    saveCustomShortcut(definition.action, null);
                    setConflict(null);
                    setUnsupportedAction(null);
                    setRecording(null);
                    setRevision((value) => value + 1);
                  }}
                >
                  {t("settings.shortcutsReset")}
                </button>
              </div>
            </div>
          );
        })}
      </div>
    </SettingsSection>
  );
}
