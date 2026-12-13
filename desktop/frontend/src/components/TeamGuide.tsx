import { ExternalLink } from "lucide-react";
import en from "../../../../docs/TEAM.md?raw";
import zh from "../../../../docs/TEAM.zh-CN.md?raw";
import { openExternal } from "../lib/bridge";
import { useI18n } from "../lib/i18n";
import { useTeamT } from "../lib/teamSettings.i18n";
import { Markdown } from "./Markdown";
import { SettingsSubpageHeader } from "./SettingsExperience";

// Use the same offline Quick start as the user and agent documentation.
export default function TeamGuide({
  writable,
  onBack,
  onTemplates,
  onCreate,
}: {
  writable: boolean;
  onBack: () => void;
  onTemplates: () => void;
  onCreate: () => void;
}) {
  const t = useTeamT();
  const { locale } = useI18n();
  const chinese = locale === "zh";
  const source = (chinese ? zh : en).replace(/\r\n/g, "\n");
  const quickStart = source.split(/^## /m)[1]?.split("\n").slice(1).join("\n").trim();
  const link = "https://github.com/SivanCola/deepzora/blob/main/docs/" + (chinese ? "TEAM.zh-CN.md" : "TEAM.md");
  return (
    <>
      <SettingsSubpageHeader
        mode="action"
        title={t("team.guide")}
        onBack={onBack}
        backLabel={t("team.tabRoster")}
        actions={
          <button type="button" className="btn btn--small" onClick={() => openExternal(link)}>
            {t("team.guideFull")} <ExternalLink size={14} aria-hidden="true" />
          </button>
        }
      />
      <section className="team-help">
        <div className="team-help__actions">
          <button className="btn btn--primary" type="button" disabled={!writable} onClick={onTemplates}>
            {t("team.fromTemplate")}
          </button>
          <button className="btn" type="button" disabled={!writable} onClick={onCreate}>
            {t("team.guideStart")}
          </button>
        </div>
        <Markdown text={quickStart || source} />
      </section>
    </>
  );
}
