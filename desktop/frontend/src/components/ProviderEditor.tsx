import {
  lazy,
  memo,
  type ReactNode,
  useState,
  useEffect,
  useDeferredValue,
  useId,
  useRef,
  useMemo,
  Suspense,
} from "react";
import type { ProviderModelCapabilityView, ProviderView, ProviderPresetView } from "../lib/types";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import {
  MoreHorizontal,
  SlidersHorizontal,
  ChevronDown,
  EyeOff,
  Eye,
  CheckCircle2,
  Loader2,
  RefreshCw,
} from "lucide-react";
import { providerModelVisionCapability, providerVisionModelsForView } from "../lib/providerVisionCapability";
import {
  providerRequestURLFromConfig,
  providerEndpointMismatchDetail,
  providerBaseURLForSave,
  trimmedBaseURL,
  providerRequestURLForCatalogFormatChange,
} from "../lib/providerEndpoint";
import {
  formatProviderHeaders,
  formatProviderExtraBody,
  normalizeReasoningProtocol,
  normalizeThinkingMode,
  providerEditorEffectiveKind,
  parseProviderHeaders,
  parseProviderExtraBody,
  providerExtraBodyParseError,
  parseProviderListInput,
  uniqueStrings,
  providerModelFetchFallbackMessage,
  REASONING_PROTOCOLS,
  reasoningProtocolLabel,
  THINKING_MODES,
  thinkingModeLabel,
  providerKindHint,
  providerKindLabel,
} from "./providerSettingsValues";
import {
  providerModelContextWindowDrafts,
  providerIsConfigured,
  providerDefaultModel,
  providerApiKeyEnvForSave,
  mergeProviderModelContextWindows,
} from "../lib/providerModels";
import { SavedProviderVerification } from "./ProviderVerification";
import { catalogForPreset } from "../lib/providerCatalog";
import { providerProtocolChoices } from "../lib/providerProtocol";
import { providerSupportsServerWebSearch } from "../lib/providerSearch";
import { app } from "../lib/bridge";
import { cachedFetchProviderModelCatalog } from "../lib/providerModelCache";
import { useSettingsDraft } from "./SettingsExperience";
import type { ModelDetailsDraft } from "./ProviderModelDialog";
import { ProviderServiceCapabilities } from "./ProviderServiceCapabilities";
import { ErrorMessage } from "./ErrorMessage";
import { SettingsSelect } from "./SettingsSelect";

const ProviderModelDialog = lazy(() => import("./ProviderModelDialog"));

export const ProviderEditorModelPicker = memo(function ProviderEditorModelPicker({
  actions,
  conversationModel,
  candidates,
  selectedModels,
  visionModels,
  modelCapabilities,
  contextWindows,
  inheritedContextWindow,
  disabled,
  onToggleModel,
  onEditModel,
  onSelectAll,
  onClear,
}: {
  actions?: ReactNode;
  conversationModel?: string;
  candidates: string[];
  selectedModels: string[];
  visionModels: string[];
  modelCapabilities: ProviderModelCapabilityView[];
  contextWindows: Record<string, string>;
  inheritedContextWindow?: number;
  disabled: boolean;
  onToggleModel: (model: string) => void;
  onEditModel?: (model: string) => void;
  onSelectAll: () => void;
  onClear: () => void;
}) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedQuery(query), 150);
    return () => clearTimeout(timer);
  }, [query]);
  const q = debouncedQuery.trim().toLowerCase();
  const visibleCandidates = q
    ? candidates.filter((model) => `${model} ${modelCapabilities.find(item => item.model === model)?.displayName ?? ""}`.toLowerCase().includes(q))
    : candidates;
  const deferredCandidates = useDeferredValue(visibleCandidates);
  const selected = new Set(selectedModels);
  return (
    <div className="provider-model-draft provider-model-draft--inline">
      <div className="provider-model-draft__head provider-model-toolbar">
        <strong>{t("settings.modelList")}</strong>
        <span>{t("settings.modelCandidatesSelected", { n: selectedModels.length })}</span>
        <div className="provider-model-draft__tools">
          {actions}
          <details className="provider-key-compact__more">
            <summary className="btn provider-icon-action" title={t("settings.themeGallery.moreActions")} aria-label={t("settings.themeGallery.moreActions")}><MoreHorizontal size={17} /></summary>
            <div className="provider-key-compact__menu">
              <button type="button" className="btn" disabled={disabled || selectedModels.length === candidates.length} onClick={onSelectAll}>{t("settings.selectAllModels")}</button>
              <button type="button" className="btn" disabled={disabled || selectedModels.length === 0} onClick={onClear}>{t("settings.clearModelSelection")}</button>
            </div>
          </details>
        </div>
      </div>

      {candidates.length > 8 && (
        <input
          className="mem-input provider-model-draft__search"
          placeholder={t("settings.modelCandidateSearch")}
          value={query}
          disabled={disabled}
          onChange={(e) => setQuery(e.target.value)}
        />
      )}
      <div className="provider-model-draft__list" role="list" aria-label={t("settings.modelList")}>
        {deferredCandidates.length > 0 ? deferredCandidates.map((model) => {
          const enabled = selected.has(model);
          const displayName = modelCapabilities.find(item => item.model === model)?.displayName?.trim();
          const capability = providerModelVisionCapability(
            {modelCapabilities},
            model,
            visionModels,
          );
          return (
            <div className="provider-model-draft__option" key={model} role="listitem">
              <label className="provider-model-draft__model">
                <input
                  type="checkbox"
                  checked={enabled}
                  disabled={disabled}
                  onChange={() => onToggleModel(model)}
                />
                <span className="provider-model-draft__identity">
                  <span className="provider-model-draft__name" title={model}>{displayName || model}</span>
                  {displayName && displayName !== model && <code className="provider-model-draft__id">ID: {model}</code>}
                </span>
                {conversationModel === model && <small className="provider-conversation-model">{t("onboarding.conversationModel")}</small>}
              </label>
              <div className="provider-model-draft__capabilities" aria-label={t("settings.modelCapabilitiesAria", { model })}>
                {capability === "supported" && <span>{t("settings.visionModel")}</span>}
                {capability === "unknown" && <span>{t("settings.imageInputUnknown")}</span>}
              </div>
              <span className="provider-context-badge">{Number(contextWindows[model]) || inheritedContextWindow ? new Intl.NumberFormat("en", {notation:"compact",maximumFractionDigits:1}).format(Number(contextWindows[model]) || inheritedContextWindow!) : t("settings.models.inherit")}</span>
              <button type="button" className="btn provider-icon-action" title={t("settings.models.options")} aria-label={`${t("settings.models.options")}: ${model}`} aria-haspopup="dialog" disabled={disabled || !onEditModel} onClick={()=>onEditModel?.(model)}><SlidersHorizontal size={17}/></button>
            </div>
          );
        }) : (
          <div className="provider-model-draft__empty">{t("settings.noMatchingCandidateModels")}</div>
        )}
      </div>
    </div>
  );
});

export function ProviderEditor({
  hideConnectionName = false,
  onOnboardingStart,
  onOnboardingLater,
  initial,
  providerPresets = [],
  kinds,
  busy,
  onCancel,
  onSave,
}: {
  hideConnectionName?: boolean;
  onOnboardingStart?: () => Promise<void>;
  onOnboardingLater?: () => void;
  initial?: ProviderView;
  providerPresets?: ProviderPresetView[];
  kinds: string[];
  busy: boolean;
  onCancel: () => void;
  onSave: (p: ProviderView, key?: string) => void | Promise<void>;
  onSaveKey?: (apiKeyEnv: string, value: string) => Promise<void>;
  onClearKey?: (apiKeyEnv: string) => Promise<void>;
}) {
  const t = useT();
  const [name, setName] = useState(initial?.name ?? "");
  const [displayName, setDisplayName] = useState(initial?.displayName ?? "");
  const [kind, setKind] = useState(initial?.kind ?? "openai");
  const [requestUrl, setRequestUrl] = useState(() => providerRequestURLFromConfig(initial?.kind ?? "openai", initial?.baseUrl ?? "", initial?.requestUrl ?? ""));
  const providerNameInputId = useId();
  const providerUrlInputId = useId();
  const providerUrlHelpId = useId();
  const [models, setModels] = useState((initial?.models ?? []).join(", "));
  const [modelDialog, setModelDialog] = useState<string | null>(null);
  const [modelOverrides, setModelOverrides] = useState(initial?.modelOverrides ?? []);
  const [showKey, setShowKey] = useState(false);
  const [modelCandidates, setModelCandidates] = useState<string[]>(initial?.models ?? []);
  const [modelCapabilities, setModelCapabilities] = useState<ProviderModelCapabilityView[]>(initial?.modelCapabilities ?? []);
  const [modelsUrl, setModelsUrl] = useState(initial?.modelsUrl ?? "");
  const [apiKeyEnv, setApiKeyEnv] = useState(initial?.apiKeyEnv ?? "");
  useEffect(() => { if (initial) setApiKeyEnv(initial.apiKeyEnv); }, [initial?.apiKeyEnv]);
  const [headersDraft, setHeadersDraft] = useState(formatProviderHeaders(initial?.headers));
  const [extraBodyDraft, setExtraBodyDraft] = useState(formatProviderExtraBody(initial?.extraBody));
  const [authHeader, setAuthHeader] = useState(Boolean(initial?.authHeader));
  const [noProxy, setNoProxy] = useState(Boolean(initial?.noProxy));
  const [keyDraft, setKeyDraft] = useState("");
  const [balanceUrl, setBalanceUrl] = useState(initial?.balanceUrl ?? "");
  // Empty when unset so the placeholder (and its "0 = disabled" hint) reads instead
  // of a bare "0"; saved back as 0.
  const [ctx, setCtx] = useState(initial?.contextWindow ? String(initial.contextWindow) : "");
  const [modelContextWindows, setModelContextWindows] = useState<Record<string, string>>(
    () => providerModelContextWindowDrafts(initial?.modelOverrides),
  );
  const [reasoningProtocol, setReasoningProtocol] = useState(normalizeReasoningProtocol(initial?.reasoningProtocol));
  const [thinking, setThinking] = useState(normalizeThinkingMode(initial?.thinking));
  const [webSearch, setWebSearch] = useState(Boolean(initial?.webSearch));
  const [supportedEfforts] = useState<string[]>(initial?.supportedEfforts ?? []);
  const [defaultEffort] = useState(initial?.defaultEffort ?? "");
  const [fetchingModels, setFetchingModels] = useState(false);
  const [fetchStatus, setFetchStatus] = useState<string | null>(null);
  const [fetchFallback, setFetchFallback] = useState<string | null>(null);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const draftSnapshot = JSON.stringify([name, hideConnectionName ? "" : displayName, kind, requestUrl, models, modelsUrl, headersDraft, extraBodyDraft, authHeader, noProxy, keyDraft, balanceUrl, ctx, modelContextWindows, modelOverrides, modelCapabilities, reasoningProtocol, thinking, webSearch]);
  const [savedSnapshot, setSavedSnapshot] = useState(draftSnapshot);
  const latestDraftSnapshot = useRef(draftSnapshot);
  const saveGeneration = useRef(0);
  latestDraftSnapshot.current = draftSnapshot;
  const dirty = draftSnapshot !== savedSnapshot;
  const savedProvider = initial?.added && providerIsConfigured(initial) && initial.models.length && !dirty ? initial : null;
  const onboardingReady = Boolean(onOnboardingStart && savedProvider);
  const conversationModel = onboardingReady ? providerDefaultModel(initial!.default, initial!.models) : undefined;
  const startConversation = async () => {
    if (!onboardingReady || busy) return;
    setFetchFallback(null);
    try { await onOnboardingStart?.(); }
    catch (error) { setFetchFallback(String((error as Error)?.message ?? error)); }
  };
  const verification = savedProvider && <SavedProviderVerification
    key={JSON.stringify([savedProvider.name, savedProvider.apiKeyEnv, savedProvider.baseUrl, savedProvider.kind, savedProvider.default, savedProvider.modelCatalogFingerprint])}
    provider={savedProvider} model={providerDefaultModel(savedProvider.default, savedProvider.models)}
    busy={busy || fetchingModels} onStart={onOnboardingStart ? startConversation : undefined} onLater={onOnboardingLater} />;
  const isNewCustomProvider = !initial;
  const editorCatalog = useMemo(() => {
    if (initial?.catalog) return initial.catalog;
    if (initial?.presetId) {
      const preset = providerPresets.find(item => item.id === initial.presetId);
      if (preset) return catalogForPreset(preset);
    }
    const catalogs = providerPresets.map(catalogForPreset);
    return catalogs.find(catalog => Object.entries(catalog.protocols ?? {}).some(([routeKind, route]) =>
      providerRequestURLFromConfig(routeKind, route.baseUrl, "") === requestUrl,
    ));
  }, [initial?.catalog, initial?.presetId, providerPresets, requestUrl]);
  const providerKindChoices = useMemo(() => {
    const registered = editorCatalog ? Object.keys(editorCatalog.protocols ?? {}) : kinds;
    const choices = providerProtocolChoices(kind, initial?.kind, registered, Boolean(editorCatalog));
    return choices.length > 0 ? choices : ["openai"];
  }, [editorCatalog, kind, initial?.kind, kinds]);
  const effectiveKind = providerEditorEffectiveKind(isNewCustomProvider, kind, providerKindChoices);
  const effectiveRequestUrl = requestUrl.trim();
  const endpointMismatch = providerEndpointMismatchDetail(effectiveKind, effectiveRequestUrl, editorCatalog);
  const effectiveBaseUrl = providerBaseURLForSave(initial, effectiveKind, effectiveRequestUrl);
  const effectiveModelsUrl = modelsUrl.trim();
  const initialEffectiveBaseUrl = initial ? trimmedBaseURL(initial.baseUrl) : "";
  const retainedServerWebSearchCapability = initial &&
    effectiveKind.trim().toLowerCase() === initial.kind.trim().toLowerCase() &&
    trimmedBaseURL(effectiveBaseUrl) === initialEffectiveBaseUrl
    ? initial.serverWebSearchCapability
    : undefined;
  const effectiveServerWebSearchCapability = retainedServerWebSearchCapability ??
    providerSupportsServerWebSearch(effectiveKind, effectiveBaseUrl);
  const effectiveHeaders = parseProviderHeaders(headersDraft);
  const extraBodyParse = useMemo(() => {
    try {
      return { value: parseProviderExtraBody(extraBodyDraft, t), error: "" };
    } catch (e) {
      return { value: {}, error: providerExtraBodyParseError(e, t) };
    }
  }, [extraBodyDraft, t]);
  const effectiveExtraBody = extraBodyParse.value;
  const extraBodyInvalid = Boolean(extraBodyDraft.trim() && extraBodyParse.error);
  const modelNames = useMemo(
    () => parseProviderListInput(models),
    [models],
  );
  const modelCandidateNames = useMemo(
    () => uniqueStrings([...modelCandidates, ...modelNames]),
    [modelCandidates, modelNames],
  );
  const visionModelNames = useMemo(
    () => providerVisionModelsForView({models:modelNames, modelOverrides, modelCapabilities}),
    [modelNames, modelOverrides, modelCapabilities],
  );

  // Empty supportedEfforts means "use protocol defaults". The simplified
  // provider flow no longer edits these levels directly, but it preserves
  // existing advanced TOML unless the user explicitly disables reasoning.
  const cleanedSupportedEfforts = reasoningProtocol !== "none"
    ? uniqueStrings(
        supportedEfforts
          .map((level) => level.toLowerCase().trim())
          .filter((level) => level && level !== "auto")
      )
    : [];
  const normalizedDefaultEffort = defaultEffort.toLowerCase().trim();
  const cleanDefaultEffort = cleanedSupportedEfforts.includes(normalizedDefaultEffort) ? normalizedDefaultEffort : "";

  const fetchModels = async () => {
    if (extraBodyInvalid) return;
    setFetchingModels(true);
    setFetchStatus(null);
    setFetchFallback(null);
    try {
      const effectiveApiKeyEnv = providerApiKeyEnvForSave(name, apiKeyEnv, keyDraft);
      if (!apiKeyEnv.trim()) setApiKeyEnv(effectiveApiKeyEnv);
      const fetchCatalog = (provider: ProviderView) => keyDraft.trim()
        ? app.FetchProviderModelCatalogDraft(provider, keyDraft.trim())
        : cachedFetchProviderModelCatalog(p => app.FetchProviderModelCatalog(p), provider, true);
      const fetchedCapabilities = await fetchCatalog({
        name: name.trim() || t("settings.newProviderDraftName"),
        builtIn: initial?.builtIn ?? false,
        added: initial?.added ?? true,
        kind: effectiveKind,
        baseUrl: effectiveBaseUrl,
        requestUrl: effectiveRequestUrl,
        modelsUrl: effectiveModelsUrl,
        models: [],
        visionModels: [],

        default: "",
        apiKeyEnv: effectiveApiKeyEnv,
        headers: effectiveHeaders,
        extraBody: effectiveExtraBody,
        authHeader,
        noProxy,
        keySet: Boolean(keyDraft.trim()) || (initial?.keySet ?? false),
        balanceUrl: balanceUrl.trim(),
        contextWindow: Number(ctx) || 0,
        reasoningProtocol,
        thinking,
        webSearch: effectiveServerWebSearchCapability && webSearch,
        serverWebSearchCapability: effectiveServerWebSearchCapability,
        supportedEfforts: cleanedSupportedEfforts,
        defaultEffort: cleanDefaultEffort,
        modelOverrides: mergeProviderModelContextWindows(modelOverrides, parseProviderListInput(models), modelContextWindows),
      });
      const fetched = fetchedCapabilities.map((item) => item.model);
      if (fetched.length === 0) {
        setFetchFallback(t("settings.fetchModelsManualFallbackEmpty"));
        return;
      }
      setModelCandidates(current => uniqueStrings([...current, ...fetched]));
      setModelCapabilities(current => [...current.filter(item => !fetched.includes(item.model)), ...fetchedCapabilities]);
      setFetchStatus(t("settings.fetchModelsSuccess", { n: fetched.length }));
    } catch (e) {
      setFetchFallback(providerModelFetchFallbackMessage(e, t));
    } finally {
      setFetchingModels(false);
    }
  };

  const save = async () => {
    if (extraBodyInvalid) return false;
    const generation = ++saveGeneration.current;
    setFetchStatus(null);
    setFetchFallback(null);
    const ms = parseProviderListInput(models);
    const vms = providerVisionModelsForView({models: ms, modelOverrides, modelCapabilities});
    const effectiveApiKeyEnv = providerApiKeyEnvForSave(name, apiKeyEnv, keyDraft);
    const provider: ProviderView = {
      name: name.trim(),
      ...(hideConnectionName ? {} : { displayName: displayName.trim() }),
      ...(initial?.presetId ? { presetId: initial.presetId } : {}),
      ...(initial?.catalog ? { catalog: initial.catalog } : {}),
      builtIn: initial?.builtIn ?? false,
      added: initial?.added ?? true,
      kind: effectiveKind,
      baseUrl: effectiveBaseUrl,
      requestUrl: effectiveRequestUrl,
      models: ms,
      visionModels: vms,
      default: providerDefaultModel(initial?.default ?? "", ms),
      apiKeyEnv: effectiveApiKeyEnv,
      headers: effectiveHeaders,
      extraBody: effectiveExtraBody,
      authHeader,
      noProxy,
      modelsUrl: effectiveModelsUrl,
      keySet: Boolean(keyDraft.trim()) || (initial?.keySet ?? false),
      balanceUrl: balanceUrl.trim(),
      contextWindow: Number(ctx) || 0,
      reasoningProtocol,
      thinking,
      webSearch: effectiveServerWebSearchCapability && webSearch,
      serverWebSearchCapability: effectiveServerWebSearchCapability,
      supportedEfforts: cleanedSupportedEfforts,
      // Clear the stored default if no levels are selected; the backend's
      // NormalizeEffort would otherwise silently ignore an unsupported value.
      defaultEffort: cleanedSupportedEfforts.length > 0 ? cleanDefaultEffort : "",
      modelOverrides: mergeProviderModelContextWindows(modelOverrides, ms, modelContextWindows),
      modelCapabilities,
    };
    try {
      await onSave(provider, keyDraft.trim() || undefined);
      if (generation !== saveGeneration.current) return false;
      setShowKey(false);
      if (latestDraftSnapshot.current === draftSnapshot) {
        const committed = JSON.parse(draftSnapshot) as unknown[];
        committed[10] = ""; // The key draft is cleared only if no newer edit exists.
        setKeyDraft("");
        setSavedSnapshot(JSON.stringify(committed));
      } else {
        setSavedSnapshot(draftSnapshot);
      }
      return true;
    } catch (e) {
      if (generation === saveGeneration.current && latestDraftSnapshot.current === draftSnapshot) {
        setFetchFallback(String((e as Error)?.message ?? e));
      }
      return false;
    }
  };
  const draftGuard = useSettingsDraft({ label: displayName || name || t("settings.models.services"), dirty, busy: busy || fetchingModels,
    canSave: Boolean(name.trim() && effectiveBaseUrl && models.trim() && !extraBodyInvalid && !endpointMismatch.mismatch), save,
    discard: onCancel });

  const canFetch = Boolean(name.trim() && effectiveBaseUrl);

  const setModelsFromList = (nextModels: string[]) => {
    setModels(uniqueStrings(nextModels).join(", "));
  };

  const toggleEditorModel = (model: string) => {
    const selected = new Set(modelNames);
    if (selected.has(model)) selected.delete(model);
    else selected.add(model);
    setModelsFromList(modelCandidateNames.filter((candidate) => selected.has(candidate)));
  };

  const applyModelDetails = (draft: ModelDetailsDraft) => {
    if (modelDialog === "") {
      setModelCandidates(current => uniqueStrings([...current, draft.model]));
      setModels(current => uniqueStrings([...parseProviderListInput(current), draft.model]).join(", "));
    }
    setModelContextWindows(current => ({...current, [draft.model]:draft.contextWindow}));
    setModelOverrides(current => {
      const previous = current.find(item => item.model === draft.model);
      return [...current.filter(item => item.model !== draft.model), {...previous, model:draft.model, displayName:draft.displayName, reasoningProtocol:previous?.reasoningProtocol ?? "", supportedEfforts:draft.supportedEfforts, defaultEffort:draft.defaultEffort, vision:draft.vision, webSearch:draft.webSearch, maxOutputTokens:draft.maxOutputTokens}];
    });
    setModelDialog(null);
  };

  const deleteModel = () => {
    if (!modelDialog || busy || fetchingModels) return;
    const model = modelDialog;
    setModels(current => parseProviderListInput(current).filter(item => item !== model).join(", "));
    setModelCandidates(current => current.filter(item => item !== model));
    setModelOverrides(current => current.filter(item => item.model !== model));
    setModelCapabilities(current => current.filter(item => item.model !== model));
    setModelContextWindows(current => Object.fromEntries(Object.entries(current).filter(([key]) => key !== model)));
    setModelDialog(null);
  };

  const selectAllEditorModels = () => {
    setModelsFromList(modelCandidateNames);
  };

  const clearEditorModels = () => {
    setModels("");
  };

  const serviceCapabilities = <ProviderServiceCapabilities
    supported={effectiveServerWebSearchCapability} models={modelNames} enabled={webSearch}
    disabled={busy || fetchingModels} onChange={setWebSearch} />;
  const advancedFields = (
    <details className="provider-editor-advanced" open={advancedOpen} onToggle={(e) => setAdvancedOpen(e.currentTarget.open)}>
      <summary>
        <span className="provider-editor-advanced__title">
          <ChevronDown className="provider-editor-advanced__icon" size={16} aria-hidden="true" />
          {t("settings.providerAdvancedSettings")}
        </span>
        <span className="provider-editor-advanced__hint">
          {advancedOpen ? t("settings.providerAdvancedCollapseHint") : t("settings.providerAdvancedExpandHint")}
        </span>
      </summary>
      <div className="provider-editor-advanced__body">
        {onOnboardingStart ? serviceCapabilities : null}
        <label className="set-label">{t("settings.providerModelsUrl")}</label>
        <input
          className="mem-input"
          placeholder={t("settings.providerModelsUrlPlaceholder")}
          value={modelsUrl}
          onChange={(e) => setModelsUrl(e.target.value)}
        />
        <div className="mem-hint">{t("settings.providerModelsUrlHint")}</div>
        <label className="set-label">{t("settings.providerHeaders")}</label>
        <textarea
          className="mem-textarea provider-headers-textarea"
          placeholder={t("settings.providerHeadersPlaceholder")}
          value={headersDraft}
          onChange={(e) => setHeadersDraft(e.target.value)}
          rows={3}
        />
        <div className="mem-hint">{t("settings.providerHeadersHint")}</div>
        <label className="set-label">{t("settings.providerExtraBody")}</label>
        <textarea
          className="mem-textarea provider-headers-textarea"
          placeholder={t("settings.providerExtraBodyPlaceholder")}
          value={extraBodyDraft}
          onChange={(e) => setExtraBodyDraft(e.target.value)}
          rows={4}
        />
        <div className={`mem-hint${extraBodyInvalid ? " mem-hint--error" : ""}`}>
          {extraBodyInvalid ? <ErrorMessage error={extraBodyParse.error} /> : t("settings.providerExtraBodyHint")}
        </div>
        <label className="set-check">
          <input
            type="checkbox"
            checked={authHeader}
            onChange={(e) => setAuthHeader(e.target.checked)}
          />
          {t("settings.providerAuthHeader")}
        </label>
        <div className="mem-hint">{t("settings.providerAuthHeaderHint")}</div>
        <label className="set-check">
          <input
            type="checkbox"
            checked={noProxy}
            onChange={(e) => setNoProxy(e.target.checked)}
          />
          {t("settings.providerNoProxy")}
        </label>
        <div className="mem-hint">{t("settings.providerNoProxyHint")}</div>
        <label className="set-label">{t("settings.reasoningProtocol")}</label>
        <SettingsSelect className="mem-select" aria-label={t("settings.reasoningProtocol")} value={reasoningProtocol} onValueChange={(value) => setReasoningProtocol(value)}>
          {REASONING_PROTOCOLS.map((protocol) => (
            <option key={protocol || "auto"} value={protocol}>
              {reasoningProtocolLabel(protocol, t)}
            </option>
          ))}
        </SettingsSelect>
        <div className="mem-hint">{t("settings.reasoningProtocolHint")}</div>
        <label className="set-label">{t("settings.thinkingMode")}</label>
        <SettingsSelect className="mem-select" aria-label={t("settings.thinkingMode")} value={thinking} onValueChange={(value) => setThinking(normalizeThinkingMode(value))}>
          {THINKING_MODES.map((mode) => (
            <option key={mode || "auto"} value={mode}>
              {thinkingModeLabel(mode, t)}
            </option>
          ))}
        </SettingsSelect>
        <div className="mem-hint">{t("settings.thinkingModeHint")}</div>
        <label className="set-label">{t("settings.providerBalanceUrl")}</label>
        <input
          className="mem-input"
          placeholder={t("settings.balanceUrlPlaceholder")}
          value={balanceUrl}
          onChange={(e) => setBalanceUrl(e.target.value)}
        />
        <div className="mem-hint">{t("settings.balanceUrlHint")}</div>
        <label className="set-label">{t("settings.providerContextWindow")}</label>
        <input
          className="mem-input"
          inputMode="numeric"
          min={0}
          placeholder={t("settings.contextWindowPlaceholder")}
          type="number"
          value={ctx}
          onChange={(e) => setCtx(e.target.value)}
        />
        <div className="mem-hint">{t("settings.contextWindowHint")}</div>
      </div>
    </details>
  );

  return (
    <div className={`provider-editor provider-editor--compact${isNewCustomProvider ? " provider-editor--wizard" : ""}`}>
      <div className="provider-editor__body">
      {!hideConnectionName && <>
      <label className="set-label" htmlFor={providerNameInputId}>{t(initial ? "settings.connections.name" : "settings.customProviderName")}</label>
      <input id={providerNameInputId} className="mem-input provider-name-input"
        placeholder={initial ? initial.name : t("settings.customProviderNamePlaceholder")}
        value={initial ? displayName : name} disabled={busy}
        onChange={(e) => initial ? setDisplayName(e.target.value) : setName(e.target.value)} />
      {initial && <details className="mem-hint"><summary>{t("settings.connections.id")}</summary><code>{initial.name}</code></details>}
      </>}
      <section className="provider-connection-fields">
      <div className="provider-connection-field">
      <label className="set-label" htmlFor={providerUrlInputId}>
        {t("settings.providerBaseUrlLabel")}
      </label>
      <input
        id={providerUrlInputId}
        className="mem-input provider-url-input"
        aria-describedby={providerUrlHelpId}
        placeholder={t("settings.providerChatUrlPlaceholder")}
        value={requestUrl}
        onChange={(e) => setRequestUrl(e.target.value)}
      />
      <span id={providerUrlHelpId} className="provider-field-help">{t("settings.providerRequestUrlHint")}</span>
      </div>
      <div className="provider-connection-field">
      <label className="set-label">{t("settings.providerProtocol")}</label>
      <SettingsSelect className="mem-select" aria-label={t("settings.providerProtocol")} title={providerKindHint(effectiveKind, t)} value={kind} disabled={busy || fetchingModels} onValueChange={(value) => {
        const nextKind = value;
        setRequestUrl(current => {
          return providerRequestURLForCatalogFormatChange(kind, nextKind, current, editorCatalog);
        });
        setKind(nextKind);
      }}>
        {providerKindChoices.map((choice) => (
          <option key={choice} value={choice}>
            {providerKindLabel(choice, t)}
          </option>
        ))}
      </SettingsSelect>
      {endpointMismatch.mismatch && <div role="alert" className="banner banner--warning">
        <span>{t("settings.providerProtocolMismatch")}</span>
        {endpointMismatch.recommendedUrl && <button type="button" className="btn btn--small" title={endpointMismatch.recommendedUrl} onClick={() => setRequestUrl(endpointMismatch.recommendedUrl)}>{t("settings.compactRatioApply")}</button>}
      </div>}
      </div>
      <div className="provider-key-single">
        <label htmlFor={`provider-key-${initial?.name ?? "new"}`}>API Key</label>
        <div className="provider-key-single__input">
          <input id={`provider-key-${initial?.name ?? "new"}`} className="mem-input"
            type={showKey ? "text" : "password"} autoComplete="new-password" spellCheck={false}
            placeholder={initial?.keySet ? "••••••••••••••••••••" : "API Key"}
            value={keyDraft} disabled={busy}
            onChange={e => setKeyDraft(e.target.value)} />
          <button type="button" className="btn provider-icon-action" aria-label={t(showKey ? "settings.hideApiKey" : "settings.showApiKey")}
            title={t(showKey ? "settings.hideApiKey" : "settings.showApiKey")} aria-pressed={showKey}
            disabled={!keyDraft} onClick={() => setShowKey(value => !value)}>
            {showKey ? <EyeOff size={17} /> : <Eye size={17} />}
          </button>
        </div>
      {onOnboardingStart && initial?.keySet && !keyDraft && <p className="provider-key-saved" role="status"><CheckCircle2 size={18} aria-hidden="true" />{t("onboarding.keySaved")}</p>}
      </div>
      </section>
      {fetchStatus && <div role="status" className="provider-fetch-status provider-fetch-status--ok">{fetchStatus}</div>}
      {fetchFallback && <div role="alert" className="provider-fetch-status provider-fetch-status--warn"><ErrorMessage error={fetchFallback} /></div>}
      {modelDialog !== null && <Suspense fallback={null}><ProviderModelDialog
        baseURL={effectiveRequestUrl} candidates={modelCandidateNames} contextDefault={Number(ctx) || undefined}
        effortOptions={Array.from(new Set([...(modelCapabilities.find(item=>item.model === modelDialog)?.reasoning?.options ?? []).map(option=>option.id), ...(modelOverrides.find(item=>item.model === modelDialog)?.supportedEfforts ?? supportedEfforts ?? [])])).filter(Boolean)}
        initial={modelDialog ? (() => { const override = modelOverrides.find(item=>item.model === modelDialog); return {model:modelDialog, displayName:override?.displayName ?? "", contextWindow:modelContextWindows[modelDialog] ?? "", maxOutputTokens:override?.maxOutputTokens ?? 0, vision:override?.vision ?? null, webSearch:override?.webSearch ?? null, supportedEfforts:override?.supportedEfforts ?? [], defaultEffort:override?.defaultEffort ?? ""}; })() : undefined}
        webSearchSupported={effectiveServerWebSearchCapability || effectiveKind === "anthropic" || effectiveKind === "responses"} webSearchDefault={effectiveServerWebSearchCapability && webSearch}
        capability={modelCapabilities.find(item=>item.model === modelDialog)} busy={busy || fetchingModels}
        onClose={()=>setModelDialog(null)} onApply={applyModelDetails} onDelete={deleteModel}/></Suspense>}
      <ProviderEditorModelPicker
        conversationModel={conversationModel}
        actions={<>
        <button type="button" className="btn provider-icon-action" title={t("settings.fetchModels")} aria-label={t(fetchingModels ? "settings.fetchingModels" : "settings.fetchModels")} disabled={busy || fetchingModels || !canFetch || extraBodyInvalid} onClick={() => void fetchModels()}>{fetchingModels ? <Loader2 size={17} /> : <RefreshCw size={17} />}</button>
        <button className="btn btn--small" disabled={busy || fetchingModels} onClick={() => setModelDialog("")}>{t("settings.models.add")}</button>
        </>}
        candidates={modelCandidateNames}
        selectedModels={modelNames}
        visionModels={visionModelNames}
        modelCapabilities={modelCandidateNames.map(model => { const override = modelOverrides.find(item=>item.model === model)?.vision; const info = modelCapabilities.find(item=>item.model === model); return override == null ? info : {...info, model, state:override ? "supported" : "unsupported", inputModalities:override ? ["text","image"] : ["text"], source:"override"}; }).filter((item): item is ProviderModelCapabilityView => Boolean(item))}
        contextWindows={modelContextWindows}
        inheritedContextWindow={Number(ctx) || undefined}
        disabled={busy || fetchingModels}
        onToggleModel={toggleEditorModel}
        onEditModel={setModelDialog}
        onSelectAll={selectAllEditorModels}
        onClear={clearEditorModels}
      />
      {!onOnboardingStart ? serviceCapabilities : null}
      {advancedFields}
      </div>
      {onboardingReady ? verification : <div className="prov-card__actions provider-editor-footer">
        {verification || <span role="status">{t(dirty ? "settings.models.unsaved" : "settings.models.saved")}</span>}
        <button className="btn btn--small" onClick={() => draftGuard.leave(onCancel)} disabled={busy}>
          {t("common.cancel")}
        </button>
        <button className="btn btn--primary btn--small" onClick={() => void save()} disabled={busy || fetchingModels || (Boolean(initial) && !dirty) || !name.trim() || !effectiveBaseUrl || !models.trim() || extraBodyInvalid || endpointMismatch.mismatch}>
          {t("settings.models.saveChanges")}
        </button>
      </div>}
    </div>
  );
}
