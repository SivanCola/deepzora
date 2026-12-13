import { useEffect, useRef, useState } from "react";
import { saveModelSettings } from "../lib/modelSettings";
import type { ModelSettingsResult } from "../lib/modelSettingsTypes";
import { providerDefaultModel, providerIsConfigured } from "../lib/providerModels";
import type { ProviderView, SettingsView } from "../lib/types";
import type { AddProviderMode } from "./AddProviderPanel";
import type { CatalogSubmission, CatalogSave } from "./ProviderCatalogPicker";
import { useProviderSetupText } from "./ProviderVerification";
import { useSettingsExperience } from "./SettingsExperience";
import type { ModelsSectionProps } from "./settingsSectionTypes";

export type ProvidersSectionProps = Omit<ModelsSectionProps, "subtab" | "backgroundApply" | "onOpenProviders">;

// Keep the catalog, editor and first-conversation flow under one navigation
// owner. A save receipt identifies the only connections eligible for a probe.
export function useProviderConnection({
  s, apply, onboarding, focusProvider, focusRequestId, onOnboardingComplete, onOnboardingStart,
}: ProvidersSectionProps) {
  const { requestLeave, announce } = useSettingsExperience();
  const setupText = useProviderSetupText();
  const handledFocus = useRef("");
  const existingConnection = s.providers.find(p => p.added);
  const [editing, setEditing] = useState<string | null>(() => onboarding ? existingConnection?.name ?? null : null);
  const [adding, setAdding] = useState<AddProviderMode>(() => onboarding && !existingConnection ? "official" : null);
  const [revealedProvider, setRevealedProvider] = useState<string | null>(() => onboarding ? existingConnection?.name ?? null : null);
  useEffect(() => {
    if (!focusProvider) return;
    const exists = s.providers.some((provider) => provider.name === focusProvider);
    const key = `${focusProvider}:${focusRequestId ?? ""}:${exists}`;
    if (handledFocus.current === key) return;
    handledFocus.current = key;
    requestLeave(() => {
      setAdding(null);
      setRevealedProvider(exists ? focusProvider : null);
      setEditing(exists ? focusProvider : null);
    });
  }, [focusProvider, focusRequestId, s.providers, requestLeave]);
  const [startingConversation, setStartingConversation] = useState(false);
  const startingConversationRef = useRef(false);
  const startUsing = async (provider: ProviderView, selectedModel?: string) => {
    if (startingConversationRef.current || !provider.added || !providerIsConfigured(provider) || !provider.models.length) return;
    startingConversationRef.current = true;
    setStartingConversation(true);
    try {
      const model = selectedModel || providerDefaultModel(provider.default, provider.models);
      if (!provider.models.includes(model)) return;
      let ready = false;
      const saved = await apply(async () => {
        const result = await saveModelSettings(s, {kind: "preference", field: "default", ref: `${provider.name}/${model}`});
        ready = result.application !== "failed" && result.application !== "pending";
        return result;
      });
      if (saved && ready) {
        if (onOnboardingStart) await onOnboardingStart();
        else onOnboardingComplete?.();
      }
    } catch {
      announce("error", setupText.startFailed);
    } finally {
      startingConversationRef.current = false;
      setStartingConversation(false);
    }
  };
  const revealConnection = (name: string) => {
    setRevealedProvider(name || null);
    setEditing(name || null);
    setAdding(null);
  };
  const connectPreset = async ({ presetId, key, baseURL, protocol, model, verify }: CatalogSubmission): Promise<CatalogSave | void> => {
    const saved: { receipt?: ModelSettingsResult; view?: SettingsView | null } = {};
    const ok = await apply(async () => {
      const receipt = await saveModelSettings(s, {kind: "connection_add", presetId, key, baseURL, protocol, initialModel: model || undefined});
      saved.receipt = receipt;
      return receipt;
    }, view => { saved.view = view; });
    if (!saved.receipt?.persisted) return;
    const { addedConnections = [], revision } = saved.receipt;
    if (!ok || !saved.view) return { model, revision };
    // A concurrent settings edit or a recovered receipt without connection
    // IDs must not redirect the probe to an existing provider.
    const candidates = saved.view?.modelSettingsFingerprint === revision
      ? saved.view?.providers.filter(p => p.added && addedConnections.includes(p.name)) ?? [] : [];
    const selected = candidates.find(p => p.models.length && (!model || p.models.includes(model)));
    if (!verify) {
      revealConnection(selected?.name ?? candidates[0]?.name ?? "");
      return;
    }
    const provider = selected && providerIsConfigured(selected) ? selected : undefined;
    return { provider, model: model || (provider ? providerDefaultModel(provider.default, provider.models) : ""), revision };
  };
  useEffect(() => {
    if (revealedProvider && !s.providers.some((p) => p.name === revealedProvider)) {
      setRevealedProvider(null);
      if (editing === revealedProvider) setEditing(null);
    }
  }, [editing, revealedProvider, s.providers]);

  return {
    editing, setEditing, adding, setAdding, revealedProvider, setRevealedProvider,
    startingConversation, startUsing, revealConnection, connectPreset,
  };
}
