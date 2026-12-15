import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { useId } from "react";

export function ProviderModelSummary({
  configured,
  models,
  hiddenModelCount,
  compact = false,
}: {
  configured: boolean;
  models: string[];
  hiddenModelCount: number;
  compact?: boolean;
}) {
  const t = useT();
  const label = t(configured ? "settings.enabledModels" : "settings.modelList");
  return (
    <div className={`provider-card-block${compact ? " provider-card-block--inline" : ""}`}>
      <div className="provider-card-block__label">{label}</div>
      <div className="provider-model-chips" aria-label={label}>
        {models.length > 0 ? models.map((model) => (
          <span className="provider-model-chip" key={model}>
            {model}
          </span>
        )) : <span className="provider-model-chip provider-model-chip--empty">{t("settings.noModelsConfigured")}</span>}
        {hiddenModelCount > 0 && (
          <span className="provider-model-chip provider-model-chip--more">
            {t("settings.moreModels", { n: hiddenModelCount })}
          </span>
        )}
      </div>
    </div>
  );
}

export function ProviderServiceCapabilities({
  supported,
  configured,
  models,
  hiddenModelCount,
  showModelSummary = false,
  enabled,
  disabled,
  onChange,
}: {
  supported: boolean;
  configured?: boolean;
  models: string[];
  hiddenModelCount?: number;
  showModelSummary?: boolean;
  enabled: boolean;
  disabled: boolean;
  onChange: (enabled: boolean) => void;
}) {
  const t = useT();
  const capabilityID = useId();
  if (!supported) return null;
  return (
    <section className="provider-capabilities" aria-labelledby={capabilityID}>
      <div className="provider-card-block__label" id={capabilityID}>
        {t("settings.providerCapabilities")}
      </div>
      {showModelSummary && (
        <ProviderModelSummary
          configured={Boolean(configured)}
          models={models}
          hiddenModelCount={hiddenModelCount ?? 0}
          compact
        />
      )}
      <label className="provider-capability-row">
        <span className="provider-capability-row__copy">
          <span className="provider-capability-row__title">
            {t("settings.serverWebSearch")}
            <span className="badge badge--project">{t("settings.recommended")}</span>
          </span>
          <span>{t("settings.serverWebSearchHint")}</span>
        </span>
        <input
          className="provider-capability-row__switch"
          type="checkbox"
          role="switch"
          checked={enabled}
          disabled={disabled}
          onChange={(event) => onChange(event.target.checked)}
        />
      </label>
    </section>
  );
}
