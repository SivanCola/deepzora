import type { SettingsView, ProviderView } from "../lib/types";
import { providerIsConfigured, providerRequiresKey } from "../lib/providerModels";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { useMemo } from "react";
import { SettingsSelect } from "./SettingsSelect";
import { providerGroupLabel } from "./providerSettingsValues";

// allRefs flattens providers into "provider/model" refs for the model selectors.
export function allRefs(s: SettingsView): string[] {
  const out: string[] = [];
  for (const p of s.providers) {
    if (!p.added || !providerIsConfigured(p)) continue;
    for (const m of p.models) out.push(`${p.name}/${m}`);
  }
  return out;
}

// toRef normalises a stored model id (a provider name, a bare model, or a ref) to
// a "provider/model" ref so a <select> of refs can show it selected.
export function toRef(model: string, s: SettingsView): string {
  if (!model) return "";
  if (model.includes("/")) return model;
  const byName = s.providers.find((p) => p.name === model);
  if (byName) return `${byName.name}/${byName.default || byName.models[0] || ""}`;
  const byModel = s.providers.find((p) => p.models.includes(model));
  if (byModel) return `${byModel.name}/${model}`;
  return model;
}

// EFFORT_PRESETS is the canonical union of /effort levels the kernel recognises.
// The settings UI uses it for subagent defaults; provider-specific levels are
// inferred by the backend or edited in TOML for rare gateways.
export const EFFORT_PRESETS: readonly string[] = ["low", "medium", "high", "xhigh", "max"];

type ModelPickerOption = {
  ref: string;
  provider: string;
  model: string;
  providerView?: ProviderView;
};

export function ModelPicker({
  s,
  refs,
  value,
  disabled,
  includeSameDefault = false,
  ariaLabel,
  emptyOptionLabel,
  emptyOptionHint,
  autoOptionLabel,
  autoOptionHint,
  onPick,
}: {
  s: SettingsView;
  refs: string[];
  value: string;
  disabled: boolean;
  includeSameDefault?: boolean;
  ariaLabel?: string;
  emptyOptionLabel?: string;
  emptyOptionHint?: string;
  autoOptionLabel?: string;
  autoOptionHint?: string;
  onPick: (ref: string) => void;
}) {
  const t = useT();
  const emptyLabel = includeSameDefault ? t("settings.plannerNone") : emptyOptionLabel;
  const emptyHint = includeSameDefault ? t("settings.plannerNoneHint") : emptyOptionHint;
  const emptyMeta = includeSameDefault ? t("settings.plannerNoneHintShort") : emptyOptionHint;
  const autoLabel = autoOptionLabel;
  const autoHint = autoOptionHint;
  const selected = refs.includes(value) ? modelOptionFromRef(value, s) : null;
  const selectedLabel = value === "auto" && autoLabel
    ? autoLabel
    : value === "" && emptyLabel
    ? emptyLabel
    : selected?.model || value || t("common.none");
  const selectedMeta = value === "auto" && autoLabel
    ? autoHint || ""
    : value === "" && emptyLabel
    ? emptyMeta || ""
    : selected
    ? modelOptionMeta(selected, t)
    : t("settings.noModelsConfigured");

  const groups = useMemo(() => {
    const providerOrder: string[] = [];
    const providerSeen = new Set<string>();
    for (const p of s.providers) {
      const id = p.name;
      if (!providerSeen.has(id)) {
        providerOrder.push(id);
        providerSeen.add(id);
      }
    }
    const options = refs
      .map((ref) => modelOptionFromRef(ref, s))
      .filter((opt): opt is ModelPickerOption => Boolean(opt))
;
    for (const opt of options) {
      const groupID = modelOptionGroupID(opt);
      if (!providerSeen.has(groupID)) {
        providerOrder.push(groupID);
        providerSeen.add(groupID);
      }
    }
    return providerOrder
      .map((groupID) => {
        const providerViews = s.providers.filter((p) => p.name === groupID);
        const firstProvider = providerViews[0];
        return {
          groupID,
          label: firstProvider ? (firstProvider.displayName || firstProvider.name) : groupID,
          keySet: providerViews.some((p) => p.keySet),
          requiresKey: providerViews.every((p) => providerRequiresKey(p)),
          options: uniqueModelOptions(options.filter((opt) => modelOptionGroupID(opt) === groupID)),
        };
      })
      .filter((group) => group.options.length > 0);
  }, [refs, s, t]);

  return (
    <div className="settings-model-picker">
      <SettingsSelect
        value={value}
        selectedLabel={selectedLabel}
        title={selectedMeta || undefined}
        disabled={disabled || (!emptyLabel && !autoLabel && refs.length === 0)}
        aria-label={ariaLabel}
        searchPlaceholder={t("settings.searchModels")}
        emptyLabel={t("settings.noMatchingModels")}
        onValueChange={onPick}
        options={[
          ...(emptyLabel ? [{ value: "", label: emptyLabel, hint: emptyHint }] : []),
          ...(autoLabel ? [{ value: "auto", label: autoLabel, hint: autoHint }] : []),
          ...groups.flatMap(group => group.options.map(opt => ({
            value: opt.ref,
            label: opt.model,
            group: group.groupID,
            groupLabel: group.requiresKey && !group.keySet ? `${group.label} · ${t("settings.noKey")}` : group.label,
            searchText: `${opt.ref} ${modelProviderLabel(opt.provider, opt.providerView, t)}`,
          }))),
        ]}
      />
    </div>
  );
}

export function modelOptionFromRef(ref: string, s: SettingsView): ModelPickerOption | null {
  if (!ref) return null;
  const [provider, ...modelParts] = ref.split("/");
  const model = modelParts.join("/") || ref;
  return {
    ref,
    provider,
    model,
    providerView: s.providers.find((p) => p.name === provider),
  };
}

export function modelOptionMeta(option: ModelPickerOption, t: ReturnType<typeof useT>): string {
  const key = option.providerView ? providerKeyStatusLabel(option.providerView, t) : t("settings.noKey");
  return `${option.providerView?.displayName || option.provider}${option.providerView && providerRequiresKey(option.providerView) && !option.providerView.keySet ? ` · ${key}` : ""}`;
}

export function providerKeyStatusLabel(provider: { keySet: boolean; requiresKey?: boolean; apiKeyEnv?: string }, t: ReturnType<typeof useT>): string {
  if (!providerRequiresKey(provider)) return t("settings.noKeyRequired");
  return provider.keySet ? t("settings.keySet") : t("settings.noKey");
}

export function modelProviderLabel(provider: string, providerView: ProviderView | undefined, t: ReturnType<typeof useT>): string {
  return providerView?.displayName || (providerView ? providerGroupLabel(providerView, t) : provider);
}

function modelOptionGroupID(option: ModelPickerOption): string {
  return option.provider;
}

function uniqueModelOptions(options: ModelPickerOption[]): ModelPickerOption[] {
  const indexByModel = new Map<string, number>();
  const out: ModelPickerOption[] = [];
  for (const option of options) {
    const existingIndex = indexByModel.get(option.model);
    if (existingIndex !== undefined) {
      const existing = out[existingIndex];
      if (!existing?.providerView?.webSearch && option.providerView?.webSearch) {
        out[existingIndex] = option;
      }
      continue;
    }
    indexByModel.set(option.model, out.length);
    out.push(option);
  }
  return out;
}

export function sameStringList(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false;
  return a.every((value, i) => value === b[i]);
}
