import type { ProviderPresetView, ProviderView } from "../lib/types";
import {
  type CatalogSubmission,
  type CatalogSave,
  type CatalogChoice,
  ProviderCatalogPicker,
} from "./ProviderCatalogPicker";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { catalogForPreset } from "../lib/providerCatalog";
import { useSettingsExperience, SettingsSubpageHeader } from "./SettingsExperience";
import { SettingsOptions } from "./SettingsOptions";
import { ProviderEditor } from "./ProviderEditor";

export type AddProviderMode = null | "official" | "custom";

export function AddProviderPanel({
  mode,
  kinds,
  providerPresets,
  busy,
  onMode,
  onCancel,
  onAddPreset,
  revision,
  onStart,
  onViewPresetConflict,
  onResetPreset,
  onAddCustom,
}: {
  mode: AddProviderMode; kinds: string[];
  providerPresets: ProviderPresetView[];
  busy: boolean;
  onMode: (mode: AddProviderMode) => void;
  onCancel: () => void;
  revision?: string;
  onStart?: (provider: ProviderView, model: string) => Promise<void>;
  onAddPreset: (submission: CatalogSubmission) => Promise<CatalogSave | void>;
  onViewPresetConflict: (providerName: string) => void;
  onResetPreset: (id: string) => Promise<void>;
  onAddCustom: (p: ProviderView, key?: string) => void | Promise<void>;
}) {
  const t = useT();
  // Always use the curated two-model preset. Cloning a pre-existing
  // deepseek-flash connection would silently discard the Pro selection.
  const official = providerPresets.find(preset => preset.id === "deepseek-chat");
  const choices: CatalogChoice[] = [
    {
      id: "deepseek-chat",
      catalog: official ? catalogForPreset(official) : {
        brandId: "deepseek", brandLabel: "DeepSeek", region: "global",
        product: "api", format: "openai", baseUrl: "https://api.deepseek.com/v1",
      },
      keyEnv: "DEEPSEEK_API_KEY", requiresKey: true,
      models: official?.models ?? ["deepseek-flash", "deepseek-v4-pro"],
      canAdd: true, status: "available", statusLabel: "",
    },
    ...providerPresets.filter(preset => preset.id !== "deepseek-chat").map(preset => ({
      id: preset.id, label: preset.label, catalog: catalogForPreset(preset),
      keyEnv: preset.keyEnv, requiresKey: preset.requiresKey, models: preset.models,
      canAdd: true, status: "available", statusLabel: "",
    })),
  ];
  const { requestLeave } = useSettingsExperience();
  return <div className="provider-add-panel">
    <SettingsSubpageHeader className="provider-add-panel__head" title={t("settings.addProvider.chooseTitle")}
      onBack={onCancel} backLabel={t("settings.connections.back")} mode="action" actions={
        <SettingsOptions className="provider-add-segmented" role="tablist" aria-label={t("settings.addProvider.chooseTitle")}>
          <button type="button" role="tab" aria-selected={mode === "official"} className="provider-add-segmented__item" disabled={busy} onClick={() => requestLeave(() => onMode("official"))}>{t("settings.addProvider.officialChoice")}</button>
          <button type="button" role="tab" aria-selected={mode === "custom"} className="provider-add-segmented__item" disabled={busy} onClick={() => requestLeave(() => onMode("custom"))}>{t("settings.addProvider.customChoice")}</button>
        </SettingsOptions>
      } />
    {mode === "official" && <ProviderCatalogPicker choices={choices} busy={busy} revision={revision} onStart={onStart}
      onConnect={onAddPreset} onView={onViewPresetConflict} onReset={id => void onResetPreset(id)} />}
    {mode === "custom" && <ProviderEditor kinds={kinds} busy={busy} onCancel={onCancel} onSave={onAddCustom} />}
  </div>;
}
