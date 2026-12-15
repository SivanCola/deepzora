import { lazy, useRef, useMemo, useState, useEffect, Suspense } from "react";
import type { ModelsSectionProps } from "./settingsSectionTypes";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import {
  allRefs,
  toRef,
  modelOptionFromRef,
  modelProviderLabel,
  sameStringList,
  ModelPicker,
  modelOptionMeta,
} from "./ModelPicker";
import { providerIsConfigured, mergedFetchedProviderModels, providerDefaultModel } from "../lib/providerModels";
import { COMPACT_RATIO_PRESETS } from "./settingsValues";
import { COMPACT_RATIO_MIN_PERCENT, COMPACT_RATIO_MAX_PERCENT, app } from "../lib/bridge";
import { providerVisionModelsForView } from "../lib/providerVisionCapability";
import { useSettingsDraft, SettingsFeedback } from "./SettingsExperience";
import { providerAccessGroups, type ProviderAccessGroup } from "./providerSettingsValues";
import type { ProviderView, ProviderModelCapabilityView, ProviderModelCatalogUpdate } from "../lib/types";
import { shouldSkipAutoRefresh, cachedFetchProviderModelCatalog } from "../lib/providerModelCache";
import { saveModelSettings } from "../lib/modelSettings";
import { SettingsSection, SettingsField } from "./SettingsForm";
import { ModelSettingHelp } from "./ModelSettingHelp";
import { SettingsSelect } from "./SettingsSelect";
import { ErrorMessage } from "./ErrorMessage";
import { SettingsOptions } from "./SettingsOptions";
import { ProvidersSection } from "./ProvidersSection";

const UsageStatsPanel = lazy(() => import("./UsageStatsPanel").then((module) => ({ default: module.UsageStatsPanel })));

export function ModelsSection({ s, busy, apply, backgroundApply, subtab, onboarding, focusProvider, focusRequestId, onOnboardingComplete, onOnboardingStart, onOpenProviders }: ModelsSectionProps) {
  const t = useT();
  const autoRefreshKeyRef = useRef("");
  const autoRefreshGenerationRef = useRef(0);
  const refs = useMemo(() => allRefs(s), [s.providers]);
  const defaultRef = toRef(s.defaultModel, s);
  const plannerRef = toRef(s.plannerModel, s);
  const subagentRef = toRef(s.subagentModel, s);
  const subagentOption = modelOptionFromRef(subagentRef, s);
  const subagentOverride = subagentOption?.providerView?.modelOverrides?.find(item => item.model === subagentOption.model);
  const subagentLevels = subagentRef ? (subagentOverride?.supportedEfforts?.length ? subagentOverride.supportedEfforts : subagentOption?.providerView?.supportedEfforts ?? []) : [];

  const visionRef = s.visionModel === "auto" ? "auto" : toRef(s.visionModel, s);
  const plannerSelectRef = plannerRef === defaultRef ? "" : plannerRef;
  const [defaultProvider] = defaultRef.split("/");
  const defaultProviderView = s.providers.find((p) => p.name === defaultProvider);
  const modelIssue = !defaultProviderView
    ? t("settings.modelUnavailable", { ref: defaultRef || t("common.none") })
    : !providerIsConfigured(defaultProviderView)
      ? t("settings.modelNeedsKey", { provider: modelProviderLabel(defaultProvider, defaultProviderView, t) })
      : "";
  const agent = s.agent ?? { temperature: 0, maxSteps: 0, plannerMaxSteps: 0, maxSubagentDepth: 2, maxSubagentConcurrency: 6, maxParallelWriters: 3, systemPrompt: "", reasoningLanguage: "auto", compactRatio: 0.80 };
  const compactRatio = agent.compactRatio ?? 0.80;
  const compactRatioPercent = Math.round(compactRatio * 1000) / 10;
  const compactRatioPreset = COMPACT_RATIO_PRESETS.find(([ratio]) => Math.abs(compactRatio - ratio) < 0.0001);
  const [compactRatioDraft, setCompactRatioDraft] = useState(() => compactRatioPreset ? "" : String(compactRatioPercent));
  const [compactRatioCustomEditing, setCompactRatioCustomEditing] = useState(false);
  const compactRatioCustomInputRef = useRef<HTMLInputElement>(null);
  const compactRatioCancelBlurRef = useRef(false);
  const compactRatioDraftPercent = Number(compactRatioDraft);
  const compactRatioDraftValid = compactRatioDraft !== ""
    && Number.isFinite(compactRatioDraftPercent)
    && compactRatioDraftPercent >= COMPACT_RATIO_MIN_PERCENT
    && compactRatioDraftPercent <= COMPACT_RATIO_MAX_PERCENT;
  const compactRatioImpact = t("settings.compactRatioImpact");
  const compactRatioOverrideHint = agent.compactRatioOverridden
    ? t("settings.compactRatioProjectOverride", { percent: Math.round((agent.effectiveCompactRatio ?? compactRatio) * 100) })
    : "";
  const subagentConcurrency = Number.isFinite(agent.maxSubagentConcurrency) && agent.maxSubagentConcurrency > 0
    ? Math.max(1, Math.min(8, Math.floor(agent.maxSubagentConcurrency))) : 6;
  const visionRefs = useMemo(() => {
    const defaultProviderName = defaultRef.split("/")[0];
    const candidates = refs.filter((ref) => {
      const [provider, ...parts] = ref.split("/");
      const model = parts.join("/");
      const view = s.providers.find((item) => item.name === provider);
      return Boolean(view && providerVisionModelsForView(view).includes(model));
    });
    return candidates.sort((a, b) => {
      const aSame = a.startsWith(`${defaultProviderName}/`);
      const bSame = b.startsWith(`${defaultProviderName}/`);
      return aSame === bSame ? a.localeCompare(b) : aSame ? -1 : 1;
    });
  }, [defaultRef, refs, s.providers]);

  useEffect(() => {
    if (!compactRatioCustomEditing) setCompactRatioDraft(compactRatioPreset ? "" : String(compactRatioPercent));
  }, [compactRatioCustomEditing, compactRatioPercent, compactRatioPreset]);

  const persistCompactRatio = async (ratio: number) => {
    return await apply(() => app.SetCompactRatio(ratio));
  };

  const focusCompactRatioCustom = () => {
    setCompactRatioCustomEditing(true);
    requestAnimationFrame(() => compactRatioCustomInputRef.current?.focus());
  };

  const selectCompactRatioPreset = async (ratio: number) => {
    // A preset click replaces the draft; do not also persist it on blur.
    if (document.activeElement === compactRatioCustomInputRef.current) {
      compactRatioCancelBlurRef.current = true;
      compactRatioCustomInputRef.current?.blur();
    }
    setCompactRatioCustomEditing(false);
    if (Math.abs(compactRatio - ratio) < 0.0001) {
      return;
    }
    await persistCompactRatio(ratio);
  };

  const commitCompactRatioDraft = async (rawValue: string) => {
    const percent = Number(rawValue);
    const valid = rawValue !== ""
      && Number.isFinite(percent)
      && percent >= COMPACT_RATIO_MIN_PERCENT
      && percent <= COMPACT_RATIO_MAX_PERCENT;
    const dirty = valid && Math.abs(percent / 100 - compactRatio) > 0.0001;
    if (!valid && rawValue !== "") return false;
    if (!valid || busy) {
      setCompactRatioCustomEditing(false);
      return !busy;
    }
    if (dirty && !await persistCompactRatio(percent / 100)) return false;
    setCompactRatioCustomEditing(false);
    return true;
  };
  useSettingsDraft({ label: t("settings.compactRatio"),
    dirty: subtab === "usage" && compactRatioCustomEditing && compactRatioDraft !== "" && (!compactRatioDraftValid || Math.abs(compactRatioDraftPercent / 100 - compactRatio) > 0.0001),
    busy, canSave: compactRatioDraftValid, save: () => commitCompactRatioDraft(compactRatioDraft),
    discard: () => { setCompactRatioCustomEditing(false); setCompactRatioDraft(compactRatioPreset ? "" : String(compactRatioPercent)); } });

  useEffect(() => {
    const generation = ++autoRefreshGenerationRef.current;
    let cancelled = false;
    const stale = () => cancelled || autoRefreshGenerationRef.current !== generation;
    if (subtab !== "usage") return;
    const groups = providerAccessGroups(s.providers.filter((p) => p.added), t);
    const candidates = groups
      .map((group) => {
        const provider = group.providers.find((p) => providerIsConfigured(p) && p.baseUrl);
        return provider ? { group, provider } : null;
      })
      .filter((item): item is { group: ProviderAccessGroup; provider: ProviderView } => Boolean(item));
    // The backend token covers provider identity, current catalog, headers,
    // and credential revision without persisting sensitive header values in
    // sessionStorage. Older payloads without the token simply skip this
    // opportunistic background refresh; manual refresh remains available.
    if (candidates.some(({ provider }) => !provider.modelCatalogFingerprint?.trim())) return;
    const refreshKey = candidates.map(({ group, provider }) => JSON.stringify([
      group.id,
      provider.modelCatalogFingerprint!.trim(),
    ])).join("|");
    if (!refreshKey || autoRefreshKeyRef.current === refreshKey) return;

    // Session-level cooldown per provider set: reopening the panel does not
    // refetch the same providers, while a changed set refreshes immediately.
    const autoRefreshStorageKey = `settings-auto-refresh-at:${refreshKey}`;
    const lastAutoRefresh = sessionStorage.getItem(autoRefreshStorageKey);
    if (lastAutoRefresh && Date.now() - Number(lastAutoRefresh) < 30_000) return;

    // Respect slow network hints; background model-list refresh can wait.
    if (shouldSkipAutoRefresh()) return;

    autoRefreshKeyRef.current = refreshKey;
    sessionStorage.setItem(autoRefreshStorageKey, String(Date.now()));

    void backgroundApply(async () => {
      // Batch-fetch models for all candidates in one round-trip.
      const providersToFetch = candidates.map((c) => c.provider).filter((p) => p.models && p.models.length > 0);
      let batchResults: Record<string, ProviderModelCapabilityView[]> = {};
      try {
        batchResults = await app.FetchAllProviderModelCatalogs(providersToFetch);
      } catch {
        // Batch failed entirely — fall back to per-provider cached calls below.
      }
      if (stale()) return;

      const updates: ProviderModelCatalogUpdate[] = [];
      for (const { provider } of candidates) {
        if (stale()) return;
        if (!provider.models || provider.models.length === 0) continue;
        try {
          const catalog = batchResults[provider.name]
            ?? await cachedFetchProviderModelCatalog((p) => app.FetchProviderModelCatalog(p), provider);
          const fetched = catalog.map((item) => item.model);
          if (stale()) return;
          if (!fetched || fetched.length === 0) continue;
          const models = mergedFetchedProviderModels(provider.models, fetched, { preserveCurated: true });
          const currentDefault = providerDefaultModel(provider.default, models);
          if (sameStringList(provider.models, models) && provider.default === currentDefault) continue;
          const expectedFingerprint = provider.modelCatalogFingerprint?.trim() ?? "";
          if (!expectedFingerprint) continue;
          updates.push({ name: provider.name, expectedFingerprint, models, default: currentDefault, modelCapabilities: catalog.map(({model,inputModalities}) => ({model,inputModalities})) });
        } catch {
          // Background discovery is opportunistic; manual refresh shows errors.
        }
      }
      if (updates.length > 0) {
        try {
          if (stale()) return;
          // Compare and apply narrow catalog updates in one transaction.
          await saveModelSettings(s, {kind: "catalogs", catalogs: updates});
        } catch {
          // Background discovery is opportunistic; explicit edits show errors.
        }
      }
    });
    return () => {
      cancelled = true;
      if (autoRefreshGenerationRef.current === generation) autoRefreshGenerationRef.current += 1;
    };
  }, [backgroundApply, s.providers, subtab, t]);

  return (
    <>
      {subtab === "usage" ? (
        <div className="model-preferences">
          <SettingsSection className="model-assignment-section" title={t("settings.models.assignments")} description={t("settings.models.preferencesApplyHint")}>
            <div className="model-assignment-head"><span>{t("settings.modelPurpose")}</span><span>{t("settings.modelUsage")}</span><span>{t("settings.modelConnection")}</span></div>
            <SettingsField className="model-assignment-row" label={<ModelSettingHelp label={t("settings.defaultModel")} text={t("providerUI.defaultModelHelp")} />}>
              <ModelPicker
                s={s}
                refs={refs}
                value={toRef(s.defaultModel, s)}
                disabled={busy}
                ariaLabel={t("settings.defaultModel")}
                onPick={(ref) => void apply(() => saveModelSettings(s, {kind: "preference", field: "default", ref: ref}))}
              />
            <span className="model-assignment-connection">{toRef(s.defaultModel, s) && toRef(s.defaultModel, s) !== "auto" ? modelOptionMeta(modelOptionFromRef(toRef(s.defaultModel, s), s)!, t) : t("settings.connectionAutomatic")}</span>
            </SettingsField>

            <SettingsField className="model-assignment-row" label={<ModelSettingHelp label={t("settings.plannerModel")} text={t("providerUI.plannerModelHelp")} />}>
              <ModelPicker
                s={s}
                refs={refs}
                value={plannerSelectRef}
                disabled={busy}
                ariaLabel={t("settings.plannerModel")}
                includeSameDefault
                onPick={(ref) => void apply(() => saveModelSettings(s, {kind: "preference", field: "planner", ref: ref}))}
              />
            <span className="model-assignment-connection">{plannerSelectRef && plannerSelectRef !== "auto" ? modelOptionMeta(modelOptionFromRef(plannerSelectRef, s)!, t) : t("settings.connectionFollowSession")}</span>
            </SettingsField>

            <SettingsField className="model-assignment-row" label={<ModelSettingHelp label={t("settings.imageUnderstandingModel")} text={t("providerUI.visionModelHelp")} />}>
              <ModelPicker
                s={s}
                refs={visionRefs}
                value={visionRef}
                disabled={busy}
                ariaLabel={t("settings.imageUnderstandingModel")}
                emptyOptionLabel={t("common.none")}
                autoOptionLabel={t("common.auto")}
                onPick={(ref) => void apply(() => saveModelSettings(s, {kind: "preference", field: "vision", ref: ref}))}
              />
            <span className="model-assignment-connection">{visionRef && visionRef !== "auto" ? modelOptionMeta(modelOptionFromRef(visionRef, s)!, t) : (visionRef === "auto" ? t("settings.connectionAutomatic") : t("common.none"))}</span>
            </SettingsField>


            <SettingsField className="model-assignment-row" label={<ModelSettingHelp label={t("settings.webSearchModel")} text={t("providerUI.searchModelHelp")} />}>
              <div className="web-search-assignment-control">
                <ModelPicker s={s} refs={s.webSearchModels ?? []} value={s.webSearchModel || "auto"}
                  disabled={busy} ariaLabel={t("settings.webSearchModel")} autoOptionLabel={t("common.auto")}
                  onPick={(ref) => void apply(() => saveModelSettings(s, {kind: "preference", field: "search", ref: ref}))} />
                {(s.webSearchModelStatus === "invalid" || Boolean(s.webSearchModel && s.webSearchModel !== "auto" && !(s.webSearchModels ?? []).includes(s.webSearchModel))) && <p role="status" className="web-search-assignment-hint">{t("settings.webSearchModelUnavailable")} {s.webSearchModelReason}</p>}
                {s.webSearchModelOverridden && <p className="web-search-assignment-hint">{t("settings.webSearchModelOverride", { model: s.effectiveWebSearchModel || t("common.auto") })}</p>}
                {(s.webSearchModels ?? []).length === 0 && <p className="web-search-assignment-hint">{t("settings.webSearchModelEmpty")} {onOpenProviders && <button type="button" className="btn btn--small" onClick={onOpenProviders}>{t("settings.webSearchModelConnections")}</button>}</p>}
              </div>
              <span className="model-assignment-connection">{!s.webSearchModel || s.webSearchModel === "auto" ? t("settings.webSearchModelAutomatic") : (s.providers.find(p => p.name === s.webSearchModel?.split("/")[0])?.displayName || s.webSearchModel.split("/")[0])}</span>
            </SettingsField>

            <SettingsField className="model-assignment-row" label={<ModelSettingHelp label={t("settings.subagentModel")} text={t("providerUI.subagentModelHelp")} />}>
              <ModelPicker
                s={s}
                refs={refs}
                value={subagentRef}
                disabled={busy}
                ariaLabel={t("settings.subagentModel")}
                emptyOptionLabel={t("settings.subagentModelDefault")}
                emptyOptionHint={t("settings.subagentModelFollowHint")}
                onPick={(ref) => void apply(() => saveModelSettings(s, {kind: "preference", field: "subagent", ref: ref}))}
              />
            <span className="model-assignment-connection">{subagentRef && subagentRef !== "auto" ? modelOptionMeta(modelOptionFromRef(subagentRef, s)!, t) : t("settings.connectionFollowParent")}</span>
            </SettingsField>

            <SettingsField className="model-assignment-effort" label={<ModelSettingHelp label={t("settings.subagentReasoning")} text={t("providerUI.subagentEffortHelp")} />}>
              <SettingsSelect
                className="mem-select set-grow"
                aria-label={t("settings.subagentReasoning")}
                value={s.subagentEffort || ""}
                disabled={busy}
                onValueChange={(value) => void apply(() => saveModelSettings(s, {kind: "preference", field: "subagent_effort", ref: value}))}
              >
                <option value="">{t("settings.subagentEffortDefault")}</option>
                {s.subagentEffort && !subagentLevels.includes(s.subagentEffort) && <option value={s.subagentEffort} disabled>{s.subagentEffort}</option>}
                {subagentLevels.map((level) => (
                  <option key={level} value={level}>
                    {level}
                  </option>
                ))}
              </SettingsSelect>
            </SettingsField>

            <details className="settings-subagent-advanced"><summary>{t("settings.subagentAdvanced")}</summary>
            <SettingsField label={t("settings.subagentConcurrency")} hint={t("settings.subagentConcurrencyHint")}>
              <input
                className="mem-input"
                type="number"
                min={1}
                max={8}
                value={subagentConcurrency}
                disabled={busy}
                onChange={(e) => {
                  const n = Number(e.target.value);
                  if (!Number.isFinite(n)) return;
                  void apply(() => saveModelSettings(s, {kind: "preference", field: "concurrency", number: n}));
                }}
              />
            </SettingsField>

            {modelIssue && <div className="provider-fetch-banner provider-fetch-banner--warn"><ErrorMessage error={modelIssue} /></div>}
          </details>
          </SettingsSection>
          <SettingsSection className="model-runtime-preferences" title={t("settings.runtimePreferences")}>
            <SettingsField label={t("settings.reasoningLanguage")} hint={t("settings.reasoningLanguageHint")}>
              <SettingsOptions layout="field" className="set-seg" role="radiogroup" aria-label={t("settings.reasoningLanguage")}>
                {(["auto", "zh", "en"] as const).map((lang) => (
                  <button
                    key={lang}
                    type="button"
                    role="radio"
                    aria-checked={agent.reasoningLanguage === lang}
                    className={`set-seg__btn${agent.reasoningLanguage === lang ? " set-seg__btn--on" : ""}`}
                    disabled={busy}
                    onClick={() => void apply(() => app.SetReasoningLanguage(lang))}
                  >
                    {t(`settings.reasoningLanguage.${lang}`)}
                  </button>
                ))}
              </SettingsOptions>
            </SettingsField>
            <SettingsField label={t("settings.compactRatio")} hint={t("settings.compactRatioHint")} stacked>
              <div className="compact-ratio-controls">
                <fieldset className="compact-ratio-choice-list">
                  <legend className="sr-only">{t("settings.compactRatio")}</legend>
                  {COMPACT_RATIO_PRESETS.map(([ratio, labelKey, effectKey]) => {
                    const selected = Math.abs(compactRatio - ratio) < 0.0001;
                    const active = selected;
                    const [percent, name] = t(labelKey).split(" · ");
                    return (
                      <div key={ratio} className="compact-ratio-choice" data-selected={active || undefined}>
                        <label className="compact-ratio-choice__row"
                          onPointerDown={(event) => {
                            if (event.button === 0 && document.activeElement === compactRatioCustomInputRef.current) event.preventDefault();
                          }}
                          onMouseDown={(event) => {
                            // Keep focus until click so blur cannot disable the intended preset.
                            if (event.button === 0 && document.activeElement === compactRatioCustomInputRef.current) event.preventDefault();
                          }}
                          onClick={() => {
                            if (selected && !busy) void selectCompactRatioPreset(ratio);
                          }}
                        >
                          <input
                            type="radio"
                            name="settings-compact-ratio"
                            value={ratio}
                            checked={active}
                            disabled={busy}
                            aria-label={t(labelKey)}
                            onChange={() => void selectCompactRatioPreset(ratio)}
                          />
                          <span className="compact-ratio-choice__name">{name}</span>
                          <span className="compact-ratio-choice__percent">{percent}</span>
                          <span className="compact-ratio-choice__effect">— {t(effectKey)}</span>
                          {Math.abs(ratio - 0.8) < 0.0001 && <span className="compact-ratio-choice__badge">{t("settings.recommended")}</span>}
                        </label>
                      </div>
                    );
                  })}
                  <div className="compact-ratio-choice" data-selected={!compactRatioPreset || undefined}>
                    <div className="compact-ratio-choice__row compact-ratio-choice__row--custom">
                      <input
                        id="settings-compact-ratio-custom-choice"
                        type="radio"
                        name="settings-compact-ratio"
                        value="custom"
                        checked={!compactRatioPreset}
                        disabled={busy}
                        aria-label={t("settings.compactRatioCustomOption")}
                        onChange={focusCompactRatioCustom}
                      />
                      <label className="compact-ratio-choice__name" htmlFor="settings-compact-ratio-custom-choice">
                        {t("settings.typography.customized")}
                      </label>
                      <label className="compact-ratio-choice__inline-input" htmlFor="settings-compact-ratio-custom">
                        <input
                          ref={compactRatioCustomInputRef}
                          id="settings-compact-ratio-custom"
                          type="number"
                          min={COMPACT_RATIO_MIN_PERCENT}
                          max={COMPACT_RATIO_MAX_PERCENT}
                          step={0.1}
                          inputMode="decimal"
                          value={compactRatioDraft}
                          placeholder={t("settings.compactRatioCustomPlaceholder")}
                          disabled={busy}
                          aria-label={t("settings.compactRatioCustomAria")}
                          aria-invalid={compactRatioDraft !== "" && !compactRatioDraftValid}
                          onFocus={() => setCompactRatioCustomEditing(true)}
                          onInput={(event) => setCompactRatioDraft(event.currentTarget.value)}
                          onBlur={(event) => {
                            if (compactRatioCancelBlurRef.current) {
                              compactRatioCancelBlurRef.current = false;
                              return;
                            }
                            void commitCompactRatioDraft(event.currentTarget.value);
                          }}
                          onKeyDown={(event) => {
                            if (event.key === "Enter") {
                              event.preventDefault();
                              event.currentTarget.blur();
                            }
                            if (event.key === "Escape") {
                              event.preventDefault();
                              compactRatioCancelBlurRef.current = true;
                              setCompactRatioDraft(compactRatioPreset ? "" : String(compactRatioPercent));
                              setCompactRatioCustomEditing(false);
                              event.currentTarget.blur();
                            }
                          }}
                        />
                        <span aria-hidden="true">%</span>
                      </label>
                    </div>
                  </div>
                </fieldset>
                <div className="compact-ratio-impact">{compactRatioImpact}</div>
              </div>
            </SettingsField>
            {compactRatioOverrideHint && <div className="provider-fetch-banner provider-fetch-banner--warn">{compactRatioOverrideHint}</div>}
          </SettingsSection>
        </div>
      ) : null}
      <div className="model-access-page" hidden={subtab !== "access"}>
        <ProvidersSection s={s} busy={busy} apply={apply} onboarding={onboarding} focusProvider={focusProvider} focusRequestId={focusRequestId} onOnboardingComplete={onOnboardingComplete} onOnboardingStart={onOnboardingStart} />
      </div>
      {subtab === "stats" && (
        <Suspense fallback={<SettingsFeedback kind="loading" />}>
          <UsageStatsPanel />
        </Suspense>
      )}
    </>
  );
}
