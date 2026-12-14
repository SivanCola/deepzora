import { useCallback, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Brain, CircleAlert, SlidersHorizontal, X } from "lucide-react";
import { AgentPresetChoice, type PresetIndicator } from "./AgentPresetChoice";
import { ComposerChoice } from "./ComposerChoice";
import { Tooltip } from "./Tooltip";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerControlsState } from "./composerControls";
import "./ComposerOptions.css";

// Keep the pending preset write alive when the disclosure closes. The panel
// lives outside the resizable card, so it never consumes draft input height.
export function useComposerOptions(session: ComposerSessionState, controls: ComposerControlsState) {
  const {
    t, tabId, sessionKey, draftKey, teamMember, running, disabled, readOnly, decisionPending,
    agentPreset, agentPresetLocked, setAgentPresetPending, heroMode, transientDismissSignal,
  } = session;
  const { hasEffort, effortLabel, currentEffort, chooseEffortLevel, effortLevels } = controls;
  const id = useId();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const presetTab = teamMember ? undefined : tabId;
  const available = !heroMode && (Boolean(presetTab) || hasEffort);
  const scope = useMemo(() => ({}), [tabId, sessionKey, draftKey, teamMember?.id, available, transientDismissSignal]);
  const [expandedFor, setExpandedFor] = useState<object | null>(null);
  const open = available && expandedFor === scope;
  const [indicator, setIndicator] = useState<(PresetIndicator & { scope: object }) | null>(null);
  const onIndicator = useCallback((next: PresetIndicator) => setIndicator({ ...next, scope }), [scope]);
  const summary = presetTab && indicator?.scope === scope ? indicator : null;
  const close = () => {
    setExpandedFor(null);
    triggerRef.current?.focus({ preventScroll: true });
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (!open || event.key !== "Escape" || event.defaultPrevented || event.nativeEvent.isComposing) return;
    event.preventDefault();
    event.stopPropagation();
    close();
  };
  useLayoutEffect(() => {
    if (open) panelRef.current?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({ preventScroll: true });
  }, [open]);
  const preset = presetTab && <div className="composer-meta__control composer-meta__control--agent-preset">
    {!heroMode && <span className="composer-options__label">{t("agentPresets.picker")}</span>}
    <AgentPresetChoice key={`${presetTab}:${sessionKey ?? ""}`} tabId={presetTab} sessionKey={sessionKey}
      current={agentPreset} locked={agentPresetLocked} running={running}
      disabled={disabled || readOnly || decisionPending || (!heroMode && !open)}
      dismissSignal={transientDismissSignal} onPendingChange={setAgentPresetPending} onIndicator={heroMode ? undefined : onIndicator} />
  </div>;
  // Creation already has only the model and preset. Keep that choice direct.
  if (!available) return { heroPreset: heroMode ? preset : null, panel: null, trigger: null };
  const label = t("composer.options");
  const detail = [
    presetTab && [t("agentPresets.picker"), summary?.name].filter(Boolean).join(" · "),
    hasEffort && `${t("status.effortTitle")} · ${effortLabel(currentEffort)}`,
    summary?.warning,
  ].filter(Boolean).join("\n");
  const customized = summary?.custom || (hasEffort && currentEffort !== "auto");
  const trigger = <div className="composer-meta__control composer-meta__control--options">
    <Tooltip label={detail} disabled={open}>
      <button className="composer-options-trigger" ref={triggerRef} type="button"
        aria-controls={id} aria-expanded={open} aria-label={label} aria-description={detail}
        data-custom={customized || undefined} data-warning={Boolean(summary?.warning) || undefined}
        onKeyDown={onKeyDown} onClick={() => open ? close() : setExpandedFor(scope)}>
        {summary?.warning ? <CircleAlert size={16} aria-hidden="true" /> : <SlidersHorizontal size={16} aria-hidden="true" />}
        <span>{label}</span>
      </button>
    </Tooltip>
  </div>;
  const panel = <div ref={panelRef} role="group" id={id} aria-label={label}
    className="composer-options" hidden={!open} onKeyDown={onKeyDown}>
    <div className="composer-options__fields">
      {preset}
      {hasEffort && <div className="composer-effort-control">
        <span className="composer-options__label">{t("status.effortTitle")}</span>
        <ComposerChoice key={`${tabId}:${sessionKey ?? ""}`} label={effortLabel(currentEffort)}
          ariaLabel={`${t("status.effortTitle")}: ${effortLabel(currentEffort)}`}
          icon={<Brain size={16} aria-hidden="true" />} showChevron
          value={currentEffort} disabled={!open || disabled || readOnly || running || decisionPending}
          dismissSignal={transientDismissSignal} onPick={chooseEffortLevel}
          options={effortLevels.map(level => ({ value: level, label: effortLabel(level) }))} />
      </div>}
    </div>
    <button className="composer-options__close" aria-label={t("common.close")} type="button" onClick={close}>
      <X size={16} aria-hidden="true" />
    </button>
  </div>;
  return { heroPreset: null, trigger, panel };
}
