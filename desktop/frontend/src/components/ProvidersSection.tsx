import { useProviderConnection, type ProvidersSectionProps } from "./useProviderConnection";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { useState, useMemo, startTransition } from "react";
import { AddProviderPanel } from "./AddProviderPanel";
import type { ProviderView, ProviderModelCapabilityView } from "../lib/types";
import {
  providerDefaultModel,
  createLatestRequestGate,
  providerModelCandidates,
  mergedFetchedProviderModels,
} from "../lib/providerModels";
import { saveModelSettings } from "../lib/modelSettings";
import {
  type ProviderFetchResult,
  type ProviderModelDraft,
  providerAccessGroups,
  type ProviderAccessGroup,
  uniqueStrings,
} from "./providerSettingsValues";
import { providerVisionModelsForView } from "../lib/providerVisionCapability";
import { cachedFetchProviderModelCatalog, invalidateProviderCacheByAPIKeyEnv } from "../lib/providerModelCache";
import { app } from "../lib/bridge";
import { SettingsSection } from "./SettingsForm";
import { ProviderConnections } from "./ProviderConnections";
import { ProviderAccessCard } from "./ProviderAccessCard";

export function ProvidersSection(props: ProvidersSectionProps) {
  const { s, busy, apply, onboarding, onOnboardingComplete } = props;
  const t = useT();
  const {
    editing, setEditing, adding, setAdding, revealedProvider, setRevealedProvider,
    startingConversation, startUsing, revealConnection, connectPreset,
  } = useProviderConnection(props);
  const [fetchingProviders, setFetchingProviders] = useState<Set<string>>(() => new Set());
  const fetchGate = useMemo(createLatestRequestGate, []);
  const [fetchResults, setFetchResults] = useState<Record<string, ProviderFetchResult>>({});
  const [modelDrafts, setModelDrafts] = useState<Record<string, ProviderModelDraft>>({});
  const visibleProviders = useMemo(() => s.providers.filter((p) => p.added || p.name === revealedProvider), [s.providers, revealedProvider]);
  const groups = useMemo(() => visibleProviders.map(p => ({...providerAccessGroups([p], t)[0], id: `connection:${p.name}`, label: p.displayName || p.name})), [visibleProviders, t]);

  const setGroupFetchResult = (groupID: string, result: ProviderFetchResult | null) => {
    setFetchResults((prev) => {
      const next = { ...prev };
      if (result) next[groupID] = result;
      else delete next[groupID];
      return next;
    });
  };

  const setGroupModelDraft = (groupID: string, draft: ProviderModelDraft | null) => {
    setModelDrafts((prev) => {
      const next = { ...prev };
      if (draft) next[groupID] = draft;
      else delete next[groupID];
      return next;
    });
  };

  const beginGroupFetch = (groupID: string): number => {
    const generation = fetchGate.begin(groupID);
    setFetchingProviders((current) => {
      if (current.has(groupID)) return current;
      const next = new Set(current);
      next.add(groupID);
      return next;
    });
    return generation;
  };

  const groupFetchIsCurrent = (groupID: string, generation: number): boolean => (
    fetchGate.isCurrent(groupID, generation)
  );

  const finishGroupFetch = (groupID: string, generation: number) => {
    if (!groupFetchIsCurrent(groupID, generation)) return;
    setFetchingProviders((current) => {
      if (!current.has(groupID)) return current;
      const next = new Set(current);
      next.delete(groupID);
      return next;
    });
  };

  const cancelGroupFetch = (groupID: string) => {
    fetchGate.cancel(groupID);
    setFetchingProviders((current) => {
      if (!current.has(groupID)) return current;
      const next = new Set(current);
      next.delete(groupID);
      return next;
    });
  };

  const modelDraftForFetch = (p: ProviderView, fetched: string[], capabilities: ProviderModelCapabilityView[] = []): ProviderModelDraft => {
    const candidates = providerModelCandidates(p.models, fetched);
    const selected = mergedFetchedProviderModels(p.models, fetched, { preserveCurated: true });
    const configuredVision = providerVisionModelsForView(p, candidates);
    return {
      providerName: p.name,
      candidates,
      selected: candidates.filter((model) => selected.includes(model)),
      visionModels: configuredVision,

      modelCapabilities: capabilities,
    };
  };

  const updateModelDraftSelection = (groupID: string, nextSelected: (draft: ProviderModelDraft) => string[]) => {
    setModelDrafts((prev) => {
      const draft = prev[groupID];
      if (!draft) return prev;
      const selectedSet = new Set(nextSelected(draft));
      return {
        ...prev,
        [groupID]: {
          ...draft,
          selected: draft.candidates.filter((model) => selectedSet.has(model)),
        },
      };
    });
  };


  const refreshModels = async (group: ProviderAccessGroup, p: ProviderView) => {
    const generation = beginGroupFetch(group.id);
    setGroupFetchResult(group.id, null);
    setGroupModelDraft(group.id, null);
    try {
      let fetched: string[];
      let fetchedCapabilities: ProviderModelCapabilityView[] = [];
      try {
        fetchedCapabilities = await cachedFetchProviderModelCatalog((provider) => app.FetchProviderModelCatalog(provider), p, true);
        fetched = fetchedCapabilities.map((item) => item.model);
      } catch (e) {
        if (!groupFetchIsCurrent(group.id, generation)) return;
        setGroupFetchResult(group.id, {
          kind: "warn",
          text: t("settings.fetchModelsFailedForProvider", { provider: group.label, err: String((e as Error)?.message ?? e) }),
        });
        return;
      }
      if (!groupFetchIsCurrent(group.id, generation)) return;
      if (fetched.length === 0) {
        setGroupFetchResult(group.id, {
          kind: "warn",
          text: t("settings.fetchModelsEmptyForProvider", { provider: group.label }),
        });
        return;
      }
      const draft = modelDraftForFetch(p, fetched, fetchedCapabilities);
      startTransition(() => {
        setGroupModelDraft(group.id, draft);
        setGroupFetchResult(group.id, {
          kind: "ok",
          text: t("settings.fetchModelsReadyForProvider", { provider: group.label, n: draft.candidates.length }),
        });
      });
    } finally {
      finishGroupFetch(group.id, generation);
    }
  };

  const saveProviderKey = async (group: ProviderAccessGroup, apiKeyEnv: string, value: string) => {
    if (!apiKeyEnv) return;
    cancelGroupFetch(group.id);
    setGroupFetchResult(group.id, null);
    setGroupModelDraft(group.id, null);
    const saved = await apply(async () => {
      const warning = await saveModelSettings(s, {kind: "credential", names: group.providers.filter(p => p.apiKeyEnv === apiKeyEnv).map(p => p.name), key: value});
      invalidateProviderCacheByAPIKeyEnv(apiKeyEnv);
      return warning;
    });
    if (!saved) throw new Error(t("settings.models.keySaveFailed"));
  };

  const clearProviderKey = async (group: ProviderAccessGroup, apiKeyEnv: string) => {
    if (!apiKeyEnv) return;
    cancelGroupFetch(group.id);
    await apply(async () => {
      await saveModelSettings(s, {kind: "credential", names: group.providers.filter(p => p.apiKeyEnv === apiKeyEnv).map(p => p.name), key: ""});
      invalidateProviderCacheByAPIKeyEnv(apiKeyEnv);
    });
  };

  const saveProvider = async (provider: ProviderView, key: string, create = false) => {
    if (create || !s.providers.some(p => p.name === provider.name)) {
      const id = crypto.randomUUID().replaceAll("-", "");
      provider = {...provider, displayName: provider.displayName || provider.name, name: `${provider.name}-${id}`, apiKeyEnv: `DEEPZORA_CONNECTION_${id.toUpperCase()}_KEY`};
    }
    if (key) {
      provider = {...provider, apiKeyEnv: `DEEPZORA_CONNECTION_${crypto.randomUUID().replaceAll("-", "").toUpperCase()}_KEY`};
      const warning = await saveModelSettings(s, {kind: "provider_save", provider, key});
      invalidateProviderCacheByAPIKeyEnv(provider.apiKeyEnv);
      return warning;
    }
    return saveModelSettings(s, {kind: "provider_save", provider});
  };

  const saveModelDraft = async (group: ProviderAccessGroup) => {
    const draft = modelDrafts[group.id];
    const provider = draft ? group.providers.find((p) => p.name === draft.providerName) : null;
    const models = uniqueStrings(draft?.selected ?? []);
    if (!draft || !provider || models.length === 0) return false;
    let saved = false;
    await apply(async () => {
      const result = await saveModelSettings(s, {kind: "provider_save", provider: {
        ...provider,
        models,
        // Vision capability is derived from model metadata. Keep legacy
        // fields untouched so old configurations remain readable.
        default: providerDefaultModel(provider.default, models),
      }});
      saved = true;
      return result;
    });
    if (!saved) return false;
    setGroupModelDraft(group.id, null);
    setGroupFetchResult(group.id, {
      kind: "ok",
      text: t("settings.enabledModelsSavedForProvider", { provider: group.label, n: models.length }),
    });
    return true;
  };

  return (
    <SettingsSection
      title={t("settings.providerAccess")}
      description={t("settings.providerAccessHint")}
      actions={
        <button className="btn btn--small" disabled={busy || adding !== null} onClick={() => setAdding("official")}>
          {t("settings.addProvider")}
        </button>
      }
    >
      <div className="provider-access-grid">
        {groups.length === 0 && adding === null && (
          <div className="provider-empty">
            <strong>{t("settings.providerAccessEmptyTitle")}</strong>
            <span>{t("settings.providerAccessEmptyHint")}</span>
            <div className="provider-empty__actions">
              <button type="button" className="btn btn--small" disabled={busy} onClick={() => setAdding("official")}>
                {t("settings.addProvider.officialChoice")}
              </button>
              <button type="button" className="btn btn--small" disabled={busy} onClick={() => setAdding("custom")}>
                {t("settings.addProvider.customChoice")}
              </button>
            </div>
          </div>
        )}
        {adding !== null && (
          <AddProviderPanel
            mode={adding}
            kinds={s.providerKinds}
            providerPresets={s.providerPresets}
            busy={busy || startingConversation}
            onMode={setAdding}
            onCancel={() => setAdding(null)}
            revision={s.modelSettingsFingerprint}
            onStart={onboarding ? startUsing : undefined}
            onAddPreset={connectPreset}
            onViewPresetConflict={revealConnection}
            onResetPreset={(id) => apply(() => saveModelSettings(s, {kind: "preset_reset", presetId: id})).then(saved => { if (saved) setAdding(null); })}
            onAddCustom={(pv, key) => apply(() => saveProvider(pv, key ?? "", true)).then(saved => { if (!saved) throw new Error(t("settings.saveFailedKeepDraft")); setAdding(null); })}
          />
        )}
        <ProviderConnections groups={groups} presets={s.providerPresets} revealedProvider={revealedProvider} hidden={adding !== null} busy={busy} onAdd={() => setAdding("official")} onSelect={() => setRevealedProvider(null)} renderDetail={(group) => (
          <ProviderAccessCard
            key={group.id}
            detail
            onCopy={() => void apply(() => saveModelSettings(s, {kind: "connection_add", name: group.providers[0].name, key: ""}))}
            onRename={(label) => apply(() => {
              if (typeof app.RenameProviderConnections !== "function") throw new Error(t("settings.connections.restartRequired"));
              return saveModelSettings(s, {kind: "rename", names: group.providers.map(p => p.name), ref: label});
            })}
            group={group}
            onOnboardingStart={onboarding ? startUsing : undefined}
            onOnboardingLater={onboarding ? onOnboardingComplete : undefined}
            providerPresets={s.providerPresets}
            busy={busy || startingConversation}
            fetching={fetchingProviders.has(group.id)}
            fetchResult={fetchResults[group.id]}
            modelDraft={modelDrafts[group.id]}
            editing={editing}
            kinds={s.providerKinds}
            onEdit={setEditing}
            onCancelEdit={() => setEditing(null)}
            onSave={(pv, key) => {
              cancelGroupFetch(group.id);
              return apply(() => saveProvider(pv, key ?? "")).then((saved) => {
                if (!saved) throw new Error(t("settings.connections.renameFailed"));
                setGroupModelDraft(group.id, null);
              });
            }}
            onRefresh={(provider) => void refreshModels(group, provider)}
            onToggleDraftModel={(model) => updateModelDraftSelection(group.id, (draft) => (
              draft.selected.includes(model)
                ? draft.selected.filter((candidate) => candidate !== model)
                : [...draft.selected, model]
            ))}
            onSelectAllDraftModels={() => updateModelDraftSelection(group.id, (draft) => draft.candidates)}
            onClearDraftModels={() => updateModelDraftSelection(group.id, () => [])}
            onCancelDraftModels={() => {
              setGroupModelDraft(group.id, null);
              setGroupFetchResult(group.id, null);
            }}
            onSaveDraftModels={() => saveModelDraft(group)}
            onToggleWebSearch={(enabled) => {
              if (group.id === "custom:opencode-go") {
                const searchProviderNames = group.providers
                  .map((provider) => provider.name)
                  .filter((name) => name.startsWith("opencode-go-deepseek-"));
                if (enabled) {
                  void apply(() => saveModelSettings(s, {kind: "preset_add", presetId: "opencode-go-deepseek-responses", key: ""}));
                } else if (searchProviderNames.length > 0) {
                  void apply(() => saveModelSettings(s, {kind: "access_remove", names: searchProviderNames}));
                }
                return;
              }
              const providerNames = group.providers.map((provider) => provider.name);
              if (providerNames.length === 0) return;
              void apply(() => saveModelSettings(s, {kind: "web_search_capability", names: providerNames, enabled}));
            }}
            onSaveEditorKey={(env, value) => saveProviderKey(group, env, value)}
            onClearEditorKey={(env) => clearProviderKey(group, env)}
            onDelete={(providers) => {
              cancelGroupFetch(group.id);
              const providerNames = providers.map(({ name }) => name);
              return apply(() => saveModelSettings(s, {kind: "access_remove", names: providerNames})).then(() => {
                if (revealedProvider && providerNames.includes(revealedProvider)) {
                  setRevealedProvider(null);
                  setEditing(null);
                }
              });
            }}
          />
        )} />
      </div>
    </SettingsSection>
  );
}
