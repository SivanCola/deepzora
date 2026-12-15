import { useEffect, useRef, useState } from "react";
import { FolderOpen } from "lucide-react";
import { app } from "../lib/bridge";
import { useTeamT } from "../lib/teamSettings.i18n";
import { SettingsField } from "./SettingsForm";
import { SettingsFeedback } from "./SettingsExperience";

export function TeamDirectoryField({
  value,
  onChange,
  disabled,
  group = false,
}: {
  value: string;
  onChange: (folder: string) => void;
  disabled: boolean;
  group?: boolean;
}) {
  const t = useTeamT();
  const [picking, setPicking] = useState(false);
  const [error, setError] = useState(false);
  const generation = useRef(0);
  useEffect(
    () => () => {
      generation.current++;
    },
    [],
  );
  async function choose() {
    if (disabled || picking) return;
    const own = ++generation.current;
    setPicking(true);
    setError(false);
    try {
      const path = await app.PickTeamDirectory(value);
      if (generation.current === own && path) onChange(path);
    } catch {
      if (generation.current === own) setError(true);
    } finally {
      if (generation.current === own) setPicking(false);
    }
  }
  const label = t(group ? "team.templateFolder" : "team.folder");
  return (
    <>
      <SettingsField
        label={label}
        className="team-directory-field"
        hint={group ? <span>{t("team.templateFolderHint")}</span> : undefined}
      >
        <input
          className="mem-input set-grow"
          value={value}
          aria-label={label}
          placeholder={t("team.templateOwnFolder")}
          disabled={disabled || picking}
          onChange={(event) => {
            setError(false);
            onChange(event.target.value);
          }}
        />
        <button
          type="button"
          className="btn btn--small"
          title={t("team.templatePick")}
          aria-label={t("team.templatePick")}
          onClick={() => void choose()}
          disabled={disabled || picking}
        >
          <FolderOpen size={15} aria-hidden="true" />
        </button>
      </SettingsField>
      {error && <SettingsFeedback kind="error">{t("team.templateDirectoryFailed")}</SettingsFeedback>}
    </>
  );
}
