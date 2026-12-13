import type { ProviderView, ProviderPresetView } from "../lib/types";
import {
  type ProviderAccessGroup,
  type ProviderFetchResult,
  type ProviderModelDraft,
  providerSupportsServerWebSearchForView,
  providerVisionCapabilityForView,
} from "./providerSettingsValues";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import { connectionBrand } from "./ProviderConnections";
import { useState, useRef, useEffect, useMemo, useDeferredValue } from "react";
import { providerIsConfigured } from "../lib/providerModels";
import { providerBrandIcons } from "../lib/providerBrandIcons";
import { ConnectionTitle } from "./ConnectionTitle";
import { providerKeyStatusLabel } from "./ModelPicker";
import { Files, MoreHorizontal, Trash2, ListChecks, Check } from "lucide-react";
import { ProviderModelSummary, ProviderServiceCapabilities } from "./ProviderServiceCapabilities";
import { ErrorMessage } from "./ErrorMessage";
import { ProviderEditor } from "./ProviderEditor";
import { providerProtocolLabel } from "../lib/providerProtocol";
import { Tooltip } from "./Tooltip";
import { AnchoredPopover } from "./AnchoredPopover";
import { InlineConfirmButton } from "./InlineConfirmButton";
import { useSettingsDraft } from "./SettingsExperience";
import { providerModelVisionCapability } from "../lib/providerVisionCapability";

export function ProviderAccessCard({
  detail = false,
  onOnboardingStart,
  onOnboardingLater,
  onCopy,
  onRename,
  group,
  providerPresets,
  busy,
  fetching,
  fetchResult,
  modelDraft,
  editing,
  kinds,
  onEdit,
  onCancelEdit,
  onSave,
  onRefresh,
  onToggleDraftModel,
  onSelectAllDraftModels,
  onClearDraftModels,
  onCancelDraftModels,
  onSaveDraftModels,
  onToggleWebSearch,
  onSaveEditorKey,
  onClearEditorKey,
  onDelete,
}: {
  detail?: boolean;
  onOnboardingStart?: (provider: ProviderView) => Promise<void>;
  onOnboardingLater?: () => void;
  onCopy?: () => void;
  onRename?: (label: string) => Promise<boolean>;
  group: ProviderAccessGroup;
  providerPresets?: ProviderPresetView[];
  busy: boolean;
  fetching: boolean;
  fetchResult?: ProviderFetchResult;
  modelDraft?: ProviderModelDraft;
  editing: string | null;
  kinds: string[];
  onEdit: (name: string) => void;
  onCancelEdit: () => void;
  onSave: (p: ProviderView, key?: string) => void | Promise<void>;
  onRefresh: (p: ProviderView) => void;
  onToggleDraftModel: (model: string) => void;
  onSelectAllDraftModels: () => void;
  onClearDraftModels: () => void;
  onCancelDraftModels: () => void;
  onSaveDraftModels: () => void | Promise<boolean>;
  onToggleWebSearch: (enabled: boolean) => void;
  onSaveEditorKey: (apiKeyEnv: string, value: string) => Promise<void>;
  onClearEditorKey?: (apiKeyEnv: string) => Promise<void>;
  onDelete?: (providers: ProviderView[]) => Promise<void>;
}) {
  const t = useT();
  const editableProvider = group.providers[0];
  const brand = onOnboardingStart ? connectionBrand(group, providerPresets ?? []) : undefined;
  const isOpenCodeGoConnection = group.id === "custom:opencode-go";
  const [editorRevision, setEditorRevision] = useState(0);
  const editingProvider = group.providers.find((p) => editing === p.name) ?? (detail && !isOpenCodeGoConnection ? editableProvider : undefined);
  const primaryProviderExpanded = Boolean(editableProvider && editing === editableProvider.name);
  const supportsServerWebSearch = isOpenCodeGoConnection
    || (group.providers.length > 0 && group.providers.every(providerSupportsServerWebSearchForView));
  const webSearchEnabled = supportsServerWebSearch && (isOpenCodeGoConnection
    ? group.providers.some((provider) => provider.name.startsWith("opencode-go-deepseek-") && Boolean(provider.webSearch))
    : group.providers.every((provider) => Boolean(provider.webSearch)));
  const visibleModels = group.models.slice(0, 6);
  const hiddenModelCount = Math.max(0, group.models.length - visibleModels.length);
  const providerProfiles = (
    <div className="provider-profiles">
      {group.providers.map((p) => {
        const profileExpanded = editing === p.name;
        return (
          <div className="provider-profile-row" key={p.name}>
            <span>{p.name}</span>
            <span>{p.models.join(", ") || t("common.none")}</span>
            <button
              className="btn btn--small provider-profile-row__refresh"
              disabled={busy || fetching || !p.baseUrl || !providerIsConfigured(p)}
              onClick={() => onRefresh(p)}
            >
              {fetching ? t("settings.fetchingModels") : t("settings.fetchModels")}
            </button>
            <button
              className="btn btn--small provider-profile-row__configure"
              disabled={busy}
              aria-expanded={profileExpanded}
              onClick={() => profileExpanded ? onCancelEdit() : onEdit(p.name)}
            >
              {profileExpanded ? t("common.collapse") : t("settings.configureProfile")}
            </button>
          </div>
        );
      })}
    </div>
  );
  return (
    <article className={`provider-access-card${detail ? " provider-access-card--detail" : ""}${group.builtIn ? " provider-access-card--builtin" : ""}${onOnboardingStart ? " provider-access-card--onboarding" : ""}`}>
      <div className="provider-access-card__head">
        <div className="provider-access-card__identity">
          <div className="provider-access-card__title">
            {brand && providerBrandIcons.has(brand.id) && <span className="provider-catalog__icon provider-onboarding-brand" style={{ maskImage: `url(/provider-icons/${brand.id}.svg)`, WebkitMaskImage: `url(/provider-icons/${brand.id}.svg)` }} aria-hidden="true" />}
            {onRename ? <ConnectionTitle label={group.label} busy={busy} onSave={onRename} /> : group.label}
            {!detail && <span className={`badge ${group.builtIn ? "badge--project" : "badge--neutral"}`}>
              {group.builtIn ? t("settings.builtinProviderBadge") : t("settings.customProviderBadge")}
            </span>}
            <span className={`badge ${group.keySet ? "badge--project" : "badge--feedback"}`}>
              {providerKeyStatusLabel(group, t)}
            </span>
          </div>
        </div>
        <div className="provider-access-card__actions">
          {onCopy && <button type="button" className="btn provider-icon-action" disabled={busy} onClick={onCopy} title={t("settings.connections.copy")} aria-label={t("settings.connections.copy")}><Files size={17} /></button>}
          {editableProvider && !isOpenCodeGoConnection && !detail && (
            <button
              className="btn btn--small"
              disabled={busy}
              aria-expanded={primaryProviderExpanded}
              onClick={() => primaryProviderExpanded ? onCancelEdit() : onEdit(editableProvider.name)}
            >
              {primaryProviderExpanded ? t("common.collapse") : t("settings.configureProvider")}
            </button>
          )}
          {editableProvider && group.providers.length === 1 && !detail && (
            <button
              className="btn btn--small"
              disabled={busy || fetching || !editableProvider.baseUrl || !group.configured}
              onClick={() => onRefresh(editableProvider)}
            >
              {fetching ? t("settings.fetchingModels") : t("settings.fetchModels")}
            </button>
          )}
          {editableProvider && onDelete && (
            <ProviderAccessMoreMenu
              busy={busy}
              builtIn={group.builtIn}
              onRemove={() => onDelete(group.providers)}
            />
          )}
        </div>
      </div>
      {group.description && !editingProvider && <div className="provider-access-card__desc">{group.description}</div>}


      {!supportsServerWebSearch && !(detail && editingProvider) && (
        <ProviderModelSummary
          configured={group.configured}
          models={visibleModels}
          hiddenModelCount={hiddenModelCount}
        />
      )}

      {!group.configured && group.requiresKey && (
        <div className="provider-card-status provider-card-status--warn">
          {t("settings.modelsRequireKey")}
        </div>
      )}
      {fetchResult && (
        <div className={`provider-card-status provider-card-status--${fetchResult.kind}`}>
          {fetchResult.kind === "warn" ? <ErrorMessage error={fetchResult.text} /> : fetchResult.text}
        </div>
      )}

      {modelDraft && (
        <ProviderModelDraftPicker
          draft={modelDraft}
          busy={busy}
          fetching={fetching}
          onToggle={onToggleDraftModel}
          onSelectAll={onSelectAllDraftModels}
          onClear={onClearDraftModels}
          onCancel={onCancelDraftModels}
          onSave={onSaveDraftModels}
        />
      )}

      {editableProvider && !(detail && editingProvider) && (
        <ProviderServiceCapabilities
          supported={supportsServerWebSearch}
          configured={group.configured}
          models={visibleModels}
          hiddenModelCount={hiddenModelCount}
          showModelSummary
          enabled={webSearchEnabled}
          disabled={busy}
          onChange={onToggleWebSearch}
        />
      )}

      {!detail && <ProviderTechnicalDetails group={group} />}

      {group.providers.length > 1 && (isOpenCodeGoConnection ? (
        <details className="provider-route-settings">
          <summary>{t("settings.addProvider.manageRoutes")}</summary>
          {providerProfiles}
        </details>
      ) : providerProfiles)}

      {editingProvider && (
        <ProviderEditor
          key={`${editingProvider.name}:${editorRevision}`}
          initial={editingProvider}
          hideConnectionName={detail}
          providerPresets={providerPresets}
          kinds={kinds}
          busy={busy}
          onCancel={() => { onCancelEdit(); setEditorRevision((n) => n + 1); }}
          onOnboardingStart={onOnboardingStart ? () => onOnboardingStart(editingProvider) : undefined}
          onOnboardingLater={onOnboardingLater}
          onSave={onSave}
          onSaveKey={onSaveEditorKey}
          onClearKey={onClearEditorKey}
        />
      )}
    </article>
  );
}

function ProviderTechnicalDetails({ group }: { group: ProviderAccessGroup }) {
  const t = useT();
  const imageInputUnsupported = group.providers.length > 0 && group.providers.every((provider) => providerVisionCapabilityForView(provider) === "unsupported");
  return (
    <details className="provider-technical-details">
      <summary>{t("settings.providerAccess")}</summary>
      <dl>
        {group.providers.length === 1 ? (
          <>
            <div><dt>{t("settings.providerProtocol")}</dt><dd>{providerProtocolDisplayName(group.kind)}</dd></div>
            <div><dt>{t("settings.providerBaseUrlLabel")}</dt><dd>{group.baseUrl || t("common.none")}</dd></div>
          </>
        ) : group.providers.map((provider) => (
          <div key={provider.name}><dt>{provider.name}</dt><dd>{providerProtocolDisplayName(provider.kind)} · {provider.baseUrl || t("common.none")}</dd></div>
        ))}
        <div>
          <dt>{t("settings.providerApiKeyEnv")}</dt>
          <dd>{group.apiKeyEnv || t("common.none")}</dd>
        </div>
        {imageInputUnsupported && (
          <div>
            <dt>{t("settings.visionModel")}</dt>
            <dd>{t("settings.imageInputUnsupported")}</dd>
          </div>
        )}
        {group.keySource && (
          <div>
            <dt>{t("settings.providerKey")}</dt>
            <dd title={group.keySourcePath || undefined}>{group.keySource}</dd>
          </div>
        )}
      </dl>
    </details>
  );
}

function providerProtocolDisplayName(kind: string): string {
  return providerProtocolLabel(kind);
}

function ProviderAccessMoreMenu({
  busy,
  builtIn,
  onRemove,
}: {
  busy: boolean;
  builtIn: boolean;
  onRemove: () => void | Promise<void>;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const disabled = busy;
  const tooltip = t("settings.themeGallery.moreActions");

  return (
    <div className="provider-access-more">
      <Tooltip label={tooltip}>
        <button
          ref={triggerRef}
          type="button"
          className="btn btn--small provider-access-more__trigger"
          aria-label={t("settings.themeGallery.moreActions")}
          aria-haspopup="menu"
          aria-expanded={open}
          disabled={disabled}
          onClick={() => setOpen((current) => !current)}
        >
          <MoreHorizontal size={16} aria-hidden="true" />
        </button>
      </Tooltip>
      <AnchoredPopover
        open={open && !disabled}
        anchorRef={triggerRef}
        onClose={() => setOpen(false)}
        className="provider-access-more__menu"
        align="end"
        placement="bottom"
      >
        <div className="provider-access-more__items" role="menu" aria-label={t("settings.themeGallery.moreActions")}>
          <InlineConfirmButton
            label={<><Trash2 size={14} aria-hidden="true" />{t("settings.removeProviderAccess")}</>}
            confirmLabel={builtIn ? t("settings.confirmRemoveProviderAccess") : t("settings.confirmDeleteProvider")}
            cancelLabel={t("common.cancel")}
            danger={!builtIn}
            buttonRole="menuitem"
            onConfirm={async () => {
              setOpen(false);
              await onRemove();
            }}
          />
        </div>
      </AnchoredPopover>
    </div>
  );
}

function ProviderModelDraftPicker({
  draft,
  busy,
  fetching,
  onToggle,
  onSelectAll,
  onClear,
  onCancel,
  onSave,
}: {
  draft: ProviderModelDraft;
  busy: boolean;
  fetching: boolean;
  onToggle: (model: string) => void;
  onSelectAll: () => void;
  onClear: () => void;
  onCancel: () => void;
  onSave: () => void | Promise<boolean>;
}) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  // Debounce search to avoid expensive filtering on every keystroke
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedQuery(query), 150);
    return () => clearTimeout(timer);
  }, [query]);
  const selected = new Set(draft.selected);
  const q = debouncedQuery.trim().toLowerCase();
  const visibleCandidates = useMemo(
    () => (q ? draft.candidates.filter((model) => model.toLowerCase().includes(q)) : draft.candidates),
    [draft.candidates, q],
  );
  const deferredCandidates = useDeferredValue(visibleCandidates);
  const disabled = busy || fetching;
  const guard = useSettingsDraft({ label: t("settings.saveEnabledModels"), dirty: true, busy: disabled,
    canSave: draft.selected.length > 0, save: async () => await onSave() !== false, discard: onCancel });

  return (
    <div className="provider-model-draft">
      <div className="provider-model-draft__head">
        <div>
          <span>{t("settings.modelCandidatesSelected", { n: draft.selected.length })}</span>
        </div>
        <div className="provider-model-draft__tools">
          <button type="button" className="btn btn--small" disabled={disabled || draft.selected.length === draft.candidates.length} onClick={onSelectAll} title={t("settings.selectAllModels")} aria-label={t("settings.selectAllModels")}>
            <ListChecks size={17} />
          </button>
          <button type="button" className="btn btn--small" disabled={disabled || draft.selected.length === 0} onClick={onClear} title={t("settings.clearModelSelection")} aria-label={t("settings.clearModelSelection")}>
            <Check size={17} style={{ opacity: .4 }} />
          </button>
        </div>
      </div>
      <input
        className="mem-input provider-model-draft__search"
        placeholder={t("settings.modelCandidateSearch")}
        value={query}
        disabled={disabled}
        onChange={(e) => setQuery(e.target.value)}
      />
      <div className="provider-model-draft__list" role="list" aria-label={t("settings.modelList")}>
        {deferredCandidates.length > 0 ? deferredCandidates.map((model) => {
          const enabled = selected.has(model);
          const capability = providerModelVisionCapability(
            {modelCapabilities: draft.modelCapabilities},
            model,
            draft.visionModels,
          );
          return (
            <div className="provider-model-draft__option" key={model} role="listitem">
              <label className="provider-model-draft__model">
                <input
                  type="checkbox"
                  checked={enabled}
                  disabled={disabled}
                  onChange={() => onToggle(model)}
                />
                <span>{model}</span>
              </label>
              <div className="provider-model-draft__capabilities" aria-label={t("settings.modelCapabilitiesAria", { model })}>
                <span>{t("settings.textInput")}</span>
                <span>{capability === "supported"
                  ? t("settings.visionModel")
                  : capability === "unsupported"
                    ? t("settings.imageInputUnsupported")
                    : t("settings.imageInputUnknown")}</span>
              </div>
            </div>
          );
        }) : (
          <div className="provider-model-draft__empty">{t("settings.noMatchingCandidateModels")}</div>
        )}
      </div>
      <div className="provider-model-draft__actions settings-save-bar">
        <span role="status">{t("settings.models.unsaved")}</span>
        <button type="button" className="btn btn--small" disabled={disabled} onClick={() => guard.leave(onCancel)}>
          {t("common.cancel")}
        </button>
        <button type="button" className="btn btn--primary btn--small" disabled={disabled || draft.selected.length === 0} onClick={onSave}>
          {t("settings.saveEnabledModels")}
        </button>
      </div>
    </div>
  );
}
