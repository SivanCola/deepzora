import { SettingsSelect } from "./SettingsSelect";
import { SettingsFeedback, useSettingsDraft } from "./SettingsExperience";
import { protocolsForCatalog } from "../lib/providerCatalog";
import { RotateCcw } from "lucide-react";
import { isLikelyChatModel, providerEndpointAllowsMissingKey } from "../lib/providerModels";
import { providerProtocolLabel } from "../lib/providerProtocol";
import { providerBrandIcons } from "../lib/providerBrandIcons";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useT, type DictKey } from "../lib/i18n";
import type { ProviderCatalog, ProviderView } from "../lib/types";
import { ProbeFeedback, useProviderProbe, useProviderSetupText } from "./ProviderVerification";

export interface CatalogSubmission {
  presetId: string;
  key: string;
  baseURL?: string;
  protocol?: string;
  model: string;
  verify: boolean;
}

export interface CatalogSave {
  provider?: ProviderView;
  model: string;
  revision: string;
}

export interface CatalogChoice {
  id: string;
  label?: string;
  catalog: ProviderCatalog;
  keyEnv: string;
  requiresKey?: boolean;
  models: string[];
  canAdd: boolean;
  status: string;
  statusLabel: string;
  conflictName?: string;
}

export const apiFormatLabel = providerProtocolLabel;

const genericFormat = (value: string) => value === "dashscope-responses" ? "responses" : value;

// The first protocol row in these catalogs can be Anthropic even though
// new connections start with Chat Completions.
function defaultFormatFor({ catalog }: CatalogChoice) {
  return (catalog.brandId === "deepseek" && catalog.product === "api") || catalog.brandId === "mimo"
    ? "openai" : genericFormat(catalog.format);
}

const regionKeys: Record<string, DictKey> = {
  cn: "settings.catalog.regionChina", global: "settings.catalog.regionGlobal",
  sgp: "settings.catalog.regionSingapore", ams: "settings.catalog.regionEurope",
  local: "settings.catalog.regionLocal",
};
const productKeys: Record<string, DictKey> = {
  api: "settings.catalog.productAPI", coding: "settings.catalog.productCoding", token: "settings.catalog.productToken",
  go: "settings.catalog.productGo", zen: "settings.catalog.productZen", local: "settings.catalog.productLocal",
};
const clusterKeys: Record<string, DictKey> = {
  cn: "settings.catalog.clusterChina", sgp: "settings.catalog.clusterSingapore", ams: "settings.catalog.clusterEurope",
};

export function ProviderCatalogPicker({ choices, busy: externalBusy, revision, onConnect, onView, onReset, onStart }: {
  choices: CatalogChoice[];
  busy: boolean;
  revision?: string;
  onConnect: (submission: CatalogSubmission) => Promise<CatalogSave | void> | void;
  onStart?: (provider: ProviderView, model: string) => Promise<void>;
  onView: (name: string) => void;
  onReset: (id: string) => void;
}) {
  const t = useT();
  const uid = useId();
  const copy = useProviderSetupText();
  const probe = useProviderProbe();
  const [saved, setSaved] = useState<CatalogSave | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [failedSave, setFailedSave] = useState(false);
  const lock = useRef(false);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  const pending = externalBusy || submitting || probe.status === "verifying";
  const busy = pending || !!saved;
  const [modelChoice, setModelChoice] = useState({ id: "", name: "" });
  const [selectedID, setSelectedID] = useState(choices.find(c => c.canAdd)?.id ?? choices[0]?.id ?? "");
  const [keyDraft, setKeyDraft] = useState({ id: "", keyEnv: "", value: "" });
  const [urlDraft, setUrlDraft] = useState<{ id: string; value: string }>();
  const [formatDraft, setFormatDraft] = useState<{ id: string; value: string }>();
  const [query, setQuery] = useState("");
  const [confirmReset, setConfirmReset] = useState(false);
  const clearDraft = () => {
    setKeyDraft({ id: "", keyEnv: "", value: "" });
    setUrlDraft(undefined);
    setFormatDraft(undefined);
    setModelChoice({ id: "", name: "" });
    setFailedSave(false);
  };
  const guard = useSettingsDraft({
    label: t("settings.addProvider.chooseTitle"),
    dirty: !saved && Boolean(keyDraft.value || urlDraft !== undefined || formatDraft || modelChoice.name),
    busy: pending, discard: clearDraft,
  });
  const selected = choices.find(c => c.id === selectedID) ?? choices[0];
  const brands = useMemo(() => {
    const entries = [...new Map(choices.map(c => [c.catalog.brandId,
      c.catalog.brandId === "token-rhythm" ? t("settings.addProvider.preset.tokenRhythmLabel") : c.catalog.brandLabel])).entries()];
    const magpieIndex = entries.findIndex(([id]) => id === "magpie");
    if (magpieIndex >= 0) {
      const [magpie] = entries.splice(magpieIndex, 1);
      entries.splice(2, 0, magpie);
    }
    return entries;
  }, [choices, t]);
  if (!selected) return null;
  const format = formatDraft?.id === selected.id ? formatDraft.value : defaultFormatFor(selected);
  const protocols = protocolsForCatalog(selected.catalog);
  const defaultURL = protocols[format]?.baseUrl ?? selected.catalog.baseUrl ?? "";
  const baseURL = urlDraft?.id === selected.id ? urlDraft.value : defaultURL;
  let validURL = !selected.catalog.baseUrl;
  const presetNeedsKey = selected.requiresKey ?? selected.catalog.region !== "local";
  let requiresKey = presetNeedsKey;
  try {
    const u = new URL(baseURL);
    validURL = (u.protocol === "https:" || u.protocol === "http:") && Boolean(u.hostname) && !u.username && !u.password && !u.hash;
    if (validURL && baseURL !== defaultURL) requiresKey = !providerEndpointAllowsMissingKey(u.hostname);
  } catch { /* invalid draft */ }
  const showCredential = presetNeedsKey || requiresKey;
  const key = keyDraft.id === selected.id && keyDraft.keyEnv === selected.keyEnv ? keyDraft.value : "";
  const discovery = selected.catalog.brandId === "magpie";
  const models = discovery ? [] : [...new Set(selected.models.filter(isLikelyChatModel))];
  const model = modelChoice.id === selected.id && models.includes(modelChoice.name) ? modelChoice.name : models[0] ?? "";
  const needsKey = requiresKey && !key.trim();
  const canVerify = !needsKey && (discovery || !!model);
  const submit = async (verify: boolean) => {
    if (lock.current || busy || !validURL || !selected.canAdd || (verify && !canVerify)) return;
    lock.current = true;
    setSubmitting(true);
    setFailedSave(false);
    try {
      const result = await onConnect({
        presetId: selected.id, key: key.trim(), baseURL: baseURL.trim() || undefined,
        protocol: format === genericFormat(selected.catalog.format) ? undefined : format,
        model, verify,
      });
      if (!mounted.current) return;
      if (!result) { if (verify) setFailedSave(true); return; }
      setSaved(result);
      if (!verify || !result.provider) {
        setKeyDraft({ id: "", keyEnv: "", value: "" });
        return;
      }
      const ok = await probe.verify(result.provider, result.model);
      if (ok && mounted.current) setKeyDraft({ id: "", keyEnv: "", value: "" });
    } catch {
      if (mounted.current) setFailedSave(true);
    } finally {
      lock.current = false;
      if (mounted.current) setSubmitting(false);
    }
  };
  const retry = async () => {
    if (pending || !saved?.provider || saved.revision !== revision) return;
    const ok = await probe.verify(saved.provider, saved.model);
    if (ok && mounted.current) setKeyDraft({ id: "", keyEnv: "", value: "" });
  };
  const siblings = choices.filter(c => c.catalog.brandId === selected.catalog.brandId);
  const productChoices = siblings.filter(c => c.catalog.product === selected.catalog.product);
  const formatChoices = productChoices.filter(c => c.catalog.region === selected.catalog.region);
  const pick = (choice: CatalogChoice | undefined, keepFormat = false) => {
    if (!choice || choice.id === selected.id) return;
    guard.leave(() => {
      clearDraft();
      setSelectedID(choice.id);
      setConfirmReset(false);
      if (keepFormat && genericFormat(choice.catalog.format) === format && format !== defaultFormatFor(choice)) {
        setFormatDraft({ id: choice.id, value: format });
      }
    });
  };
  const chooseDimension = (dimension: "region" | "product", value: string) => {
    const candidates = (dimension === "product" ? siblings : productChoices)
      .filter(c => c.catalog[dimension] === value);
    const choice = candidates.find(c => c.catalog.region === selected.catalog.region && genericFormat(c.catalog.format) === format)
      ?? candidates.find(c => genericFormat(c.catalog.format) === format)
      ?? candidates.find(c => c.catalog.region === selected.catalog.region) ?? candidates[0];
    pick(choice, true);
  };
  const field = (dimension: "region" | "product", label: DictKey, candidates: CatalogChoice[]) => {
    const values = [...new Set(candidates.map(c => c.catalog[dimension]))];
    const labels = dimension === "region" ? (label === "settings.catalog.cluster" ? clusterKeys : regionKeys) : productKeys;
    return <div className="provider-catalog__field">
      <label className="set-label" htmlFor={`${uid}-${dimension}`}>{t(label)}</label>
      <SettingsSelect id={`${uid}-${dimension}`} className="mem-select" disabled={busy || values.length < 2}
        value={selected.catalog[dimension]} onValueChange={value => chooseDimension(dimension, value)}>
        {values.map(value => <option key={value} value={value}>{labels[value] ? t(labels[value]) : value}</option>)}
      </SettingsSelect>
    </div>;
  };
  const hasProducts = new Set(siblings.map(c => c.catalog.product)).size > 1;
  const hasRegions = new Set(productChoices.map(c => c.catalog.region)).size > 1;
  const filteredBrands = brands.filter(([id, label]) => `${id} ${label}`.toLowerCase().includes(query.trim().toLowerCase()));
  const credential = <div className="provider-catalog__field">
    <label className="set-label" htmlFor={`${uid}-key`}>{requiresKey ? "API Key" : copy.optional}</label>
    <input id={`${uid}-key`} className="mem-input" type="password" autoComplete="off" spellCheck={false}
      placeholder={saved && !key && saved.provider?.keySet ? t("onboarding.keySaved") : !selected.keyEnv || selected.keyEnv.startsWith("DEEPZORA_CONNECTION_") ? copy.enterKey : `${copy.enterKey} · ${selected.keyEnv}`}
      value={key} aria-describedby={`${uid}-key-hint`} disabled={busy || !selected.canAdd}
      onChange={event => setKeyDraft({id: selected.id, keyEnv: selected.keyEnv, value: event.target.value})} />
    <div className="mem-hint" id={`${uid}-key-hint`}>{copy.independent}</div>
  </div>;
  return <div className="provider-catalog">
    <aside className="provider-catalog__sidebar">
      <input className="mem-input" aria-label={t("settings.catalog.search")} placeholder={t("settings.catalog.search")}
        value={query} disabled={busy} onChange={e => setQuery(e.target.value)} />
      <div className="provider-catalog__brands" aria-label={t("settings.catalog.providers")}>
        {filteredBrands.length === 0 && <SettingsFeedback kind="empty"><span>{t("settings.connections.noResults")}</span>
          <button type="button" className="btn btn--small" onClick={() => setQuery("")}>{t("settings.clearModelSelection")}</button>
        </SettingsFeedback>}
        {filteredBrands.map(([id, label]) =>
          <button key={id} type="button" className="provider-catalog__brand" aria-pressed={selected.catalog.brandId === id}
            disabled={busy} onClick={() => { if (id !== selected.catalog.brandId) pick(choices.find(c => c.catalog.brandId === id && c.canAdd) ?? choices.find(c => c.catalog.brandId === id)); }}>
            {providerBrandIcons.has(id)
              ? <span className="provider-catalog__icon" aria-hidden="true" style={{maskImage: `url(/provider-icons/${id}.svg)`, WebkitMaskImage: `url(/provider-icons/${id}.svg)`}} />
              : <span className="provider-catalog__monogram" aria-hidden="true">{label.slice(0, 1)}</span>}<span>{label}</span>
          </button>)}
      </div>
    </aside>
    <section className="provider-catalog__detail" aria-label={selected.catalog.brandLabel}>
      <div className="provider-catalog__heading">
        <strong className="provider-catalog__title">{selected.catalog.brandLabel}</strong>
        {!requiresKey && <span>{t("settings.noKeyRequired")}</span>}
      </div>
      {(hasProducts || hasRegions) && <div className="provider-catalog__options">
        {hasProducts && field("product", "settings.catalog.product", siblings)}
        {hasRegions && field("region", selected.catalog.brandId === "mimo" && selected.catalog.product === "token" ? "settings.catalog.cluster" : "settings.catalog.region", productChoices)}
      </div>}
      <div className="provider-catalog__field provider-catalog__models">
        <label className="set-label" htmlFor={models.length ? `${uid}-model` : undefined}>{t("onboarding.conversationModel")}</label>
        {models.length ? <SettingsSelect id={`${uid}-model`} className="mem-select" value={model} disabled={busy || models.length === 1}
          aria-label={t("onboarding.conversationModel")} title={models.join(", ")}
          onValueChange={name => setModelChoice({ id: selected.id, name: name === models[0] ? "" : name })}>
          {models.map(value => <option key={value} value={value}>{value}</option>)}
        </SettingsSelect> : <span>{saved?.model || t("settings.catalog.modelsAfterConnect")}</span>}
      </div>
      {showCredential && credential}
      <details className="provider-catalog__advanced">
        <summary><span>{copy.advanced}</span><span title={baseURL}>{baseURL || apiFormatLabel(format)}</span></summary>
        {!showCredential && credential}
      <div className="provider-catalog__field">
        <label className="set-label" htmlFor={`${uid}-format`}>{t("settings.providerProtocol")}</label>
        <SettingsSelect id={`${uid}-format`} className="mem-select" disabled={busy} value={format}
          onValueChange={next => {
            const match = formatChoices.find(c => genericFormat(c.catalog.format) === next);
            if (match) {
              setKeyDraft({id: match.id, keyEnv: match.keyEnv, value: key});
              setSelectedID(match.id);
              if (urlDraft?.id === selected.id) setUrlDraft({ id: match.id, value: urlDraft.value });
              setModelChoice({ id: match.id, name: modelChoice.name && match.models.includes(model) ? model : "" });
            }
            const choice = match ?? selected;
            setFormatDraft(next === defaultFormatFor(choice) ? undefined : { id: choice.id, value: next });
          }}>
          {["openai", "responses", "anthropic"].map(value => <option key={value} value={value}>{apiFormatLabel(value)}</option>)}
          {selected.catalog.format === "bundle" && <option value="bundle">{t("settings.catalog.formatBundle")}</option>}
        </SettingsSelect>
        {!protocols[format] && !formatChoices.some(c => genericFormat(c.catalog.format) === format) && <div className="mem-hint">{t("settings.catalog.verifyFormat")}</div>}
      </div>
      {formatChoices.filter(c => c.catalog.format === selected.catalog.format).length > 1 && <div className="provider-catalog__field">
        <label className="set-label" htmlFor={`${uid}-variant`}>{t("settings.catalog.variant")}</label>
        <SettingsSelect id={`${uid}-variant`} className="mem-select" value={selected.id} disabled={busy} onValueChange={value => pick(choices.find(c => c.id === value))}>
          {formatChoices.filter(c => c.catalog.format === selected.catalog.format).map(c => <option key={c.id} value={c.id}>{c.label || c.id}</option>)}
        </SettingsSelect>
      </div>}
      {selected.catalog.baseUrl && <div className="provider-catalog__field">
        <label className="set-label" htmlFor={`${uid}-url`}>Base URL</label>
        <div className="provider-catalog__url-control">
        <input id={`${uid}-url`} className="mem-input" value={baseURL} disabled={busy} aria-invalid={!validURL} onChange={e => setUrlDraft(e.target.value === defaultURL ? undefined : { id: selected.id, value: e.target.value })} />
        {baseURL !== defaultURL && <button type="button" className="provider-catalog__restore" disabled={busy} aria-label={t("settings.catalog.restoreURL")} title={t("settings.catalog.restoreURL")} onClick={() => setUrlDraft(undefined)}><RotateCcw size={16}/></button>}
        </div>
        <div className="mem-hint">{t("settings.catalog.endpointHint")}</div>
      </div>}
      </details>
      {!validURL && <SettingsFeedback kind="error">{copy.invalidURL}</SettingsFeedback>}
      {selected.statusLabel && <div role="status" className="mem-hint">{selected.statusLabel}</div>}
      {failedSave && <SettingsFeedback kind="error">{t("settings.saveFailedKeepDraft")}</SettingsFeedback>}
      {saved ? <div className="provider-catalog__result">
        {saved.provider && saved.revision === revision
          ? <ProbeFeedback status={probe.status} model={saved.model} />
          : <SettingsFeedback kind="info">{copy.savedUnknown}</SettingsFeedback>}
        {saved.revision === revision && probe.status === "verified" && onStart && <div className="mem-hint">{copy.defaultHint}</div>}
        <div className="prov-card__actions">
          <button type="button" className="btn btn--small" disabled={pending} onClick={() => onView(saved.provider?.name ?? "")}>
            {saved.provider ? copy.edit : t("settings.connections.back")}
          </button>
          {saved.provider && saved.revision === revision && (probe.status !== "verified"
            ? <button type="button" className="btn btn--small btn--primary" disabled={pending} onClick={() => void retry()}>
                {probe.status === "verifying" ? copy.verifying : copy.retry}
              </button>
            : onStart && <button type="button" className="btn btn--small btn--primary" disabled={pending}
                onClick={() => void onStart(saved.provider!, saved.model)}>{t("onboarding.startUsing")}</button>)}
        </div>
      </div> : <>
      {canVerify && <div className="mem-hint">{copy.request}</div>}
      <div className="prov-card__actions">
        {selected.conflictName && <button type="button" className="btn btn--small" disabled={busy} onClick={() => onView(selected.conflictName!)}>{t("settings.addProvider.viewPresetProvider")}</button>}
        {(selected.status === "name_conflict" || selected.status === "installed_modified") && <button type="button" className="btn btn--small" disabled={busy}
          onClick={() => { if (confirmReset) { onReset(selected.id); setConfirmReset(false); } else setConfirmReset(true); }}>
          {t(confirmReset ? "settings.addProvider.confirmResetPreset" : "settings.addProvider.resetPreset")}
        </button>}
        {canVerify && <button type="button" className="btn btn--small" disabled={busy || !selected.canAdd || !validURL}
          onClick={() => void submit(false)}>{copy.only}</button>}
        <button type="button" className="btn btn--small btn--primary" disabled={busy || !selected.canAdd || !validURL}
          onClick={() => void submit(canVerify)}>{canVerify ? copy.saveVerify : needsKey ? copy.later : copy.only}</button>
      </div>
      </>}
      {selected.catalog.brandId === "mimo" && selected.catalog.product === "token" && <div className="mem-hint">{t("settings.catalog.mimoTokenPlanHint")}</div>}
      {selected.catalog.brandId === "anthropic" && <div className="mem-hint">{t("settings.catalog.anthropicHint")}</div>}
      {selected.catalog.region === "local" && <div className="mem-hint">{t(selected.catalog.brandId === "magpie" ? "settings.catalog.magpieHint" : "settings.catalog.localHint")}</div>}
    </section>
  </div>;
}
