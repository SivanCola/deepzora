import type { StatusBarItemId } from "../lib/statusBarItems";
import type { TeamFocus, OpenTeamChat } from "../lib/teamNavigation";
import { lazy, useState, useRef, useCallback, useEffect, useMemo, Suspense, type ReactNode } from "react";
import { SettingsExperienceProvider, useSettingsExperience, SettingsFeedback } from "./SettingsExperience";
import type { SettingsView, SettingsTab } from "../lib/types";
import type { DesktopPlatform } from "./settingsSectionTypes";
import { useProviderT as useT } from "../lib/providerSettingsLocale";
import type { ModelSettingsResult } from "../lib/modelSettingsTypes";
import {
  type Theme,
  getTheme,
  type ThemeStyle,
  getThemeStyle,
  normalizeThemePreference,
  normalizeThemeStyle,
  applyTheme,
} from "../lib/theme";
import {
  type TerminalThemePreference,
  getTerminalThemePreference,
  createTerminalThemeSaveQueue,
  applyTerminalThemePreference,
  normalizeTerminalThemePreference,
} from "../lib/terminalTheme";
import { type ConversationWidth, getCachedConversationWidth, applyConversationWidth } from "../lib/conversationWidth";
import { type TextSize, getTextSize, applyTextSize } from "../lib/textSize";
import { zoomToPercent, getRestartZoom, snapZoom, saveRestartZoom, type ZoomLevel } from "../lib/dpiScale";
import {
  type FontFamily,
  getFontFamily,
  type MonoFontFamily,
  getMonoFontFamily,
  getCustomFontName,
  getCustomMonoFontName,
  applyFontFamily,
  applyMonoFontFamily,
  setCustomFontName,
  setCustomMonoFontName,
} from "../lib/fontFamily";
import { app, onRuntimeRebuilt } from "../lib/bridge";
import { normalizeSettingsView, normalizeProxyMode } from "./settingsValues";
import { desktopHost } from "../lib/desktopHost";
import { isModelSettingsResult } from "../lib/modelSettings";
import { formatSettingsError } from "./providerSettingsValues";
import { SETTINGS_NAV_TABS, SettingsNavigation } from "./SettingsNavigation";
import type { DictKey } from "../lib/i18n";
import { ManagementPageShell } from "./ManagementPageShell";
import { ErrorMessage } from "./ErrorMessage";
import { GeneralSection } from "./GeneralSettings";
import { ModelsSection } from "./ModelsSection";
import { HooksSection } from "./HooksSettings";
import { ShortcutsSection } from "./ShortcutsSettings";
import { PermissionsSection, SandboxSection } from "./SecuritySettings";
import { NetworkSection, proxyModeLabel } from "./NetworkSettings";
import { AppearanceOverview } from "./AppearanceOverview";
import { applyConfiguredBaseAppearance, setBaseAppearance } from "../lib/themePack";
import { AboutSection } from "./AboutSettings";
import { toRef, modelProviderLabel } from "./ModelPicker";

export { ShortcutsSection } from "./ShortcutsSettings";
export { allRefs, toRef, EFFORT_PRESETS, ModelPicker } from "./ModelPicker";
export { providerEditorEffectiveKind, formatProviderExtraBody, parseProviderExtraBody, providerExtraBodyParseError, normalizeProviderView, type ProviderAccessGroup, providerAccessGroups, providerSupportsServerWebSearchForView, providerVisionCapabilityForView } from "./providerSettingsValues";
export { ModelsSection } from "./ModelsSection";
export { ProvidersSection } from "./ProvidersSection";
export { AddProviderPanel } from "./AddProviderPanel";
export { ProviderAccessCard } from "./ProviderAccessCard";
export { ProviderEditorModelPicker, ProviderEditor } from "./ProviderEditor";

export { providerSupportsServerWebSearch } from "../lib/providerSearch";

export type SettingsInitialFocus =
  | TeamFocus
  | { target: "agent-preset-create"; requestId: number }
  | { target: "model-access"; requestId?: number; onboarding?: boolean; providerName?: string; sourceTabId?: string }
  | { target: "model-stats"; requestId: number };

const MCPServersSettingsPage = lazy(() => import("./CapabilitiesPanel").then((module) => ({ default: module.MCPServersSettingsPage })));

const SkillsSettingsPage = lazy(() => import("./CapabilitiesPanel").then((module) => ({ default: module.SkillsSettingsPage })));

const PluginsSettingsPage = lazy(() => import("./CapabilitiesPanel").then((module) => ({ default: module.PluginsSettingsPage })));

const MemorySettingsPage = lazy(() => import("./MemoryPanel").then((module) => ({ default: module.MemorySettingsPage })));

const SubagentsSettingsPage = lazy(() => import("./SubagentsPanel").then((module) => ({ default: module.SubagentsSettingsPage })));

const AgentPresetsSettingsPage = lazy(() => import("./AgentPresetsSettingsPage").then((module) => ({ default: module.AgentPresetsSettingsPage })));

const BotChannelsSettingsPage = lazy(() => import("./BotChannelsSettingsPage").then((module) => ({ default: module.BotChannelsSettingsPage })));

const TeamSettingsPage = lazy(() => import("./TeamSettingsPage").then(module => ({ default: module.TeamSettingsPage })));

const DiagnosticsSettingsPage = lazy(() => import("./DiagnosticsSettingsPage").then((module) => ({ default: module.DiagnosticsSettingsPage })));

const StorageSettingsPage = lazy(() => import("./StorageSettingsPage").then((module) => ({ default: module.StorageSettingsPage })));

const BrowserControlSettingsPage = lazy(() => import("./BrowserControlSettingsPage").then((module) => ({ default: module.BrowserControlSettingsPage })));

// SettingsPanel owns a full-window settings page while the workspace stays mounted.
export function SettingsPanel(props: Parameters<typeof SettingsPanelContent>[0]) {
  return <SettingsExperienceProvider><SettingsPanelContent {...props} /></SettingsExperienceProvider>;
}

function SettingsPanelContent({
  onClose,
  onOnboardingStart,
  onChanged,
  initialTab,
  onNavigate,
  initialFocus,
  agentRunning = false,
  desktopPlatform,
  onUseSubagent,
  onOpenTeamChat,
  activeWorkspaceKey = "",
  activeTabId = "",
}: {
  onClose: () => void;
  onOnboardingStart?: () => Promise<void>;
  onChanged: (settings?: SettingsView | null) => void;
  initialTab?: SettingsTab;
  onNavigate?: (tab: SettingsTab) => void;
  workspaceRef?: { readonly current: HTMLDivElement | null };
  initialFocus?: SettingsInitialFocus;
  agentRunning?: boolean;
  desktopPlatform: DesktopPlatform;
  onUseSubagent: (command: string) => void;
  onOpenTeamChat?: OpenTeamChat;
  activeWorkspaceKey?: string;
  activeTabId?: string;
}) {
  const t = useT();
  const { requestLeave, announce } = useSettingsExperience();
  const [s, setS] = useState<SettingsView | null>(null);
  const [loadingSettings, setLoadingSettings] = useState(true);
  const [settingsLoadFailed, setSettingsLoadFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [warning, setWarning] = useState<string | null>(null);
  const [modelApplication, setModelApplication] = useState<ModelSettingsResult | null>(null);
  const modelApplicationSeq = useRef(0);
  const settingsLoadSeq = useRef(0);
  const settingsApplySeq = useRef(0);
  const [theme, setThemeState] = useState<Theme>(getTheme());
  const [themeStyle, setThemeStyleState] = useState<ThemeStyle>(() => getThemeStyle());
  const [terminalTheme, setTerminalThemeState] = useState<TerminalThemePreference>(getTerminalThemePreference());
  const [conversationWidth, setConversationWidth] = useState<ConversationWidth>(() => getCachedConversationWidth());
  const [textSize, setTextSizeState] = useState<TextSize>(getTextSize());
  const [zoomPct, setZoomPct] = useState<number>(zoomToPercent(getRestartZoom()));
  const [fontFamily, setFontFamilyState] = useState<FontFamily>(getFontFamily());
  const [monoFontFamily, setMonoFontFamilyState] = useState<MonoFontFamily>(getMonoFontFamily());
  const [customFontName, setCustomFontNameState] = useState<string>(getCustomFontName());
  const [customMonoFontName, setCustomMonoFontNameState] = useState<string>(getCustomMonoFontName());
  const [tab, setTab] = useState<SettingsTab>(initialTab ?? "general");
  const [acceptedFocus, setAcceptedFocus] = useState(initialFocus);
  const settingsContentRef = useRef<HTMLElement>(null);
  const pendingSubagentCommandRef = useRef<string | null>(null);
  const requestClose = useCallback(() => requestLeave(() => {
    const command = pendingSubagentCommandRef.current;
    pendingSubagentCommandRef.current = null;
    onClose();
    if (command) onUseSubagent(command);
  }), [onClose, onUseSubagent, requestLeave]);
  const zoomSaveSeq = useRef(0);
  const terminalThemeSaveSeq = useRef(0);
  const terminalThemeSavePending = useRef(false);
  const terminalThemeSaveQueue = useRef<ReturnType<typeof createTerminalThemeSaveQueue> | null>(null);
  if (!terminalThemeSaveQueue.current) {
    terminalThemeSaveQueue.current = createTerminalThemeSaveQueue((next) => app.SetDesktopTerminalTheme(next));
  }

  const reload = useCallback(async () => {
    const seq = ++settingsLoadSeq.current;
    const applicationSeq = ++modelApplicationSeq.current;
    setLoadingSettings(true);
    setSettingsLoadFailed(false);
    try {
      const [view, application] = await Promise.all([
        app.Settings(),
        Promise.resolve().then(() => app.GetModelSettingsApplication()).catch(() => null),
      ]);
      const next = normalizeSettingsView(view);
      if (seq !== settingsLoadSeq.current) return next;
      setS(next);
      if (application && applicationSeq === modelApplicationSeq.current) setModelApplication(application);
      return next;
    } catch {
      if (seq !== settingsLoadSeq.current) return null;
      setSettingsLoadFailed(true);
      return null;
    } finally {
      if (seq === settingsLoadSeq.current) setLoadingSettings(false);
    }
  }, []);
  useEffect(() => {
    void reload();
  }, [reload]);
  const refreshModelApplication = useCallback(async () => {
    const seq = ++modelApplicationSeq.current;
    try {
      const result = await app.GetModelSettingsApplication();
      if (seq === modelApplicationSeq.current) setModelApplication(result);
    } catch { /* Keep the last confirmed status until the next read. */ }
  }, []);
  useEffect(() => {
    const refresh = () => { void refreshModelApplication(); };
    const unsubscribe = onRuntimeRebuilt(refresh);
    window.addEventListener("focus", refresh);
    return () => {
      unsubscribe();
      window.removeEventListener("focus", refresh);
      modelApplicationSeq.current += 1;
    };
  }, [refreshModelApplication]);
  useEffect(() => {
    if (modelApplication?.application !== "pending" && modelApplication?.application !== "failed") return;
    const timer = window.setInterval(() => { void refreshModelApplication(); }, 2000);
    return () => window.clearInterval(timer);
  }, [modelApplication?.application, refreshModelApplication]);
  const externalTarget = useRef(initialTab);
  useEffect(() => {
    if (externalTarget.current === initialTab) return;
    externalTarget.current = initialTab;
    if (initialTab && initialTab !== tab) requestLeave(() => setTab(initialTab), undefined, () => onNavigate?.(tab));
  }, [initialTab, tab, requestLeave, onNavigate]);
  const externalFocus = useRef("");
  useEffect(() => {
    const key = `${initialFocus?.target ?? ""}:${initialFocus?.requestId ?? ""}:${initialFocus?.target === "model-access" ? initialFocus.providerName ?? "" : ""}`;
    if (externalFocus.current === key) return;
    externalFocus.current = key;
    const target = initialFocus?.target === "team" ? "team" : initialFocus?.target === "model-access" ? "providers" : initialFocus?.target === "model-stats" ? "model-stats" : initialFocus?.target === "agent-preset-create" ? "agent-presets" : null;
    if (target) requestLeave(() => { setAcceptedFocus(initialFocus); setTab(target); onNavigate?.(target); }, undefined, () => onNavigate?.(tab));
  }, [initialFocus, requestLeave, tab, onNavigate]);
  useEffect(() => {
    const content = settingsContentRef.current;
    if (!content) return;
    content.scrollTop = 0;
    content.scrollLeft = 0;
  }, [tab]);
  useEffect(() => {
    if (!s) return;
    const nextTheme = normalizeThemePreference(s.desktopTheme);
    const nextStyle = normalizeThemeStyle(s.desktopThemeStyle);
    setThemeState(nextTheme);
    setThemeStyleState(nextStyle);
    if (!terminalThemeSavePending.current) {
      setTerminalThemeState(applyTerminalThemePreference(s.desktopTerminalTheme));
    }
    setConversationWidth(applyConversationWidth(s.conversationWidth));
  }, [s?.conversationWidth, s?.desktopTheme, s?.desktopThemeStyle, s?.desktopTerminalTheme]);
  useEffect(() => {
    const host = desktopHost();
    if (host.kind === "none" && desktopPlatform !== "windows") return;
    let cancelled = false;
    void (async () => {
      try {
        const persisted = host.kind === "electron"
          ? await host.native.getAppZoom()
          : await app.GetDesktopZoomFactor();
        if (cancelled || typeof persisted !== "number" || !Number.isFinite(persisted)) return;
        const snapped = snapZoom(persisted);
        saveRestartZoom(snapped);
        setZoomPct(zoomToPercent(snapped));
      } catch {
        // Older mocks or startup races can lack the binding; keep the local fallback.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [desktopPlatform]);

  // apply runs a mutation, re-reads settings, and refreshes the topbar/model.
  const pendingSettingsApplies = useRef(0);
  const apply = useCallback(async (fn: () => Promise<unknown>, refreshed?: (view: SettingsView | null) => void) => {
    const seq = ++settingsApplySeq.current;
    pendingSettingsApplies.current += 1;
    setBusy(true);
    setErr(null);
    setWarning(null);
    try {
      const result = await fn();
      if (seq !== settingsApplySeq.current) return isModelSettingsResult(result) ? result.persisted : true;
      if (isModelSettingsResult(result)) {
        modelApplicationSeq.current += 1;
        setModelApplication(result);
      }
      const next = await reload();
      if (seq !== settingsApplySeq.current) return isModelSettingsResult(result) ? result.persisted : true;
      onChanged(next);
      window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
      if (isModelSettingsResult(result)) {
        if (!result.persisted) throw new Error(result.issues.map(issue => issue.message).join("\n"));
      }
      if (typeof result === "string" && result.trim()) {
        setWarning(result.trim());
      }
      refreshed?.(next);
      const state = isModelSettingsResult(result) ? result.application : undefined;
      if (!refreshed) announce("success", state === "pending" ? t("settings.models.savedPending")
        : state === "failed" ? t("settings.models.savedApplyFailed") : undefined);
      return true;
    } catch (e) {
      if (seq !== settingsApplySeq.current) return false;
      // Settings writes can be two-phase: persistence may succeed before a
      // runtime refresh reports a real boot error. Re-read the authoritative
      // state even on failure so the UI never offers an action that already
      // committed (for example, a DeepSeek protocol upgrade).
      try {
        const next = await reload();
        if (seq !== settingsApplySeq.current) return false;
        onChanged(next);
        window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
      } catch {
        // Keep the original mutation error; it is the actionable failure.
      }
      if (seq !== settingsApplySeq.current) return false;
      setErr(formatSettingsError(e, t));
      return false;
    } finally {
      pendingSettingsApplies.current -= 1;
      setBusy(pendingSettingsApplies.current > 0);
    }
  }, [reload, onChanged, t, announce]);
  const applyStatusBarItems = (items: StatusBarItemId[]) => {
    const content = settingsContentRef.current;
    const editor = content?.querySelector(".status-bar-items-editor");
    const nav = content?.parentElement?.querySelector<HTMLElement>(".settings-center__navgroups");
    const top = content?.scrollTop ?? 0;
    const navTop = nav?.scrollTop ?? 0;
    const active = document.activeElement;
    if (active instanceof HTMLElement && editor?.contains(active)) active.blur();
    const save = apply(() => app.SetStatusBarItems(items));
    const sequence = settingsApplySeq.current;
    // A newer save, settings navigation or a closed panel owns its own scroll.
    void save.finally(() => {
      if (!content || !editor?.isConnected) return;
      requestAnimationFrame(() => {
        if (sequence !== settingsApplySeq.current || !editor.isConnected || settingsContentRef.current !== content) return;
        window.scrollTo(0, 0);
        content.scrollTop = Math.min(top, Math.max(0, content.scrollHeight - content.clientHeight));
        if (nav?.isConnected) nav.scrollTop = navTop;
      });
    });
  };
  const backgroundApply = useCallback(async (fn: () => Promise<void>) => {
    const seq = ++settingsApplySeq.current;
    setErr(null);
    setWarning(null);
    try {
      await fn();
      if (seq !== settingsApplySeq.current) return;
      const next = await reload();
      if (seq !== settingsApplySeq.current) return;
      onChanged(next);
      window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
    } catch (e) {
      if (seq !== settingsApplySeq.current) return;
      setErr(formatSettingsError(e, t));
      try {
        const current = await reload();
        if (seq === settingsApplySeq.current) onChanged(current);
      } catch { /* Keep the original save issue if readback is unavailable. */ }
    }
  }, [reload, onChanged, t]);
  const setTerminalThemePreference = useCallback((next: TerminalThemePreference) => {
    const seq = ++terminalThemeSaveSeq.current;
    const previous = getTerminalThemePreference();
    terminalThemeSavePending.current = true;
    setErr(null);
    setWarning(null);
    applyTerminalThemePreference(next);
    setTerminalThemeState(next);

    void terminalThemeSaveQueue.current!(next)
      .then(async () => {
        if (seq !== terminalThemeSaveSeq.current) return;
        const refreshed = await reload();
        if (seq !== terminalThemeSaveSeq.current) return;
        terminalThemeSavePending.current = false;
        onChanged(refreshed);
      })
      .catch(async (error) => {
        if (seq !== terminalThemeSaveSeq.current) return;
        const refreshed = await reload();
        if (seq !== terminalThemeSaveSeq.current) return;
        const restored = normalizeTerminalThemePreference(refreshed?.desktopTerminalTheme ?? previous);
        applyTerminalThemePreference(restored);
        setTerminalThemeState(restored);
        terminalThemeSavePending.current = false;
        setErr(formatSettingsError(error, t));
        onChanged(refreshed);
      });
  }, [onChanged, reload, t]);
  const setRestartZoom = useCallback(async (zoom: ZoomLevel) => {
    const snapped = snapZoom(zoom);
    const seq = ++zoomSaveSeq.current;
    setErr(null);
    setWarning(null);
    setZoomPct(zoomToPercent(snapped));
    try {
      const host = desktopHost();
      if (host.kind === "electron") await host.native.setAppZoom(snapped);
      else await app.SetDesktopZoomFactor(snapped);
      if (seq === zoomSaveSeq.current) saveRestartZoom(snapped);
    } catch (e) {
      if (seq !== zoomSaveSeq.current) return;
      setErr(formatSettingsError(e, t));
      setZoomPct(zoomToPercent(getRestartZoom()));
    }
  }, [t]);

  const selectTab = (next: SettingsTab) => { if (next !== tab) requestLeave(() => { if (acceptedFocus?.target === "team") setAcceptedFocus(undefined); setTab(next); onNavigate?.(next); }); };

  // These pages need SettingsView; capability pages load their own data.
  const needsSettings = tab === "general" || tab === "models" || tab === "providers" || tab === "model-stats" || tab === "subagents" || tab === "network" || tab === "permissions" || tab === "sandbox" || tab === "appearance" || tab === "updates";
  const lazySettingsPageFallback = <SettingsFeedback kind="loading" />;
  const settingsNavigationItems = useMemo(() => SETTINGS_NAV_TABS.map((id) => ({
    id,
    label: settingsTabLabel(id, t),
    meta: s ? settingsTabMeta(id, s, t) : "",
    searchTerms: id === "general" ? [
      "settings.language", "settings.currency",
      "settings.closeBehavior",
      "settings.defaultToolApprovalMode", "settings.sound", "settings.statusBarStyle", "settings.statusBarItems",
      "settings.hardwareAcceleration", "GPU", "白屏", "闪烁", "渲染",
    ].map((key) => t(key as DictKey)).join(" ") : "",
  })), [s, t]);

  return (
    <ManagementPageShell title={t("settings.title")} className="settings-screen" onBack={requestClose} contentRef={settingsContentRef}
      navigation={<SettingsNavigation items={settingsNavigationItems} activeTab={tab} onSelect={selectTab} />}>
      <div className="settings-page-content">
            {needsSettings && settingsLoadFailed && (
              <div className="settings-load-error">
                <SettingsFeedback kind="error" onRetry={() => void reload()}>{t("settings.loadFailed")}</SettingsFeedback>
              </div>
            )}
            {needsSettings && err && <SettingsFeedback kind="error"><ErrorMessage error={err} /></SettingsFeedback>}
            {needsSettings && warning && <div className="banner banner--warning" role="status"><ErrorMessage error={warning} /></div>}
            {needsSettings && (tab === "models" || tab === "providers") && modelApplication && (modelApplication.application === "pending" || modelApplication.application === "failed") && (
              <div className="banner banner--warning" role="status">
                <span>{t(modelApplication.application === "pending" ? "settings.models.savedPending" : "settings.models.savedApplyFailed")}</span>
                {modelApplication.issues.map((issue, index) => <span key={`${issue.code}:${index}`}><ErrorMessage error={issue} /></span>)}
                {modelApplication.targets.filter(target => target.application === "failed").map(target => (
                  <button className="btn btn--small" key={target.tabId} type="button" disabled={busy} onClick={() => void apply(() => app.RetryModelSettingsApplication(target.tabId))}>{t("settings.models.applyRetry")}{target.title ? ` · ${target.title}` : ""}</button>
                ))}
              </div>
            )}
            {needsSettings && !s ? (
              loadingSettings ? <SettingsFeedback kind="loading" /> : null
            ) : (
              <>
                {tab === "general" && s && <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}><GeneralSection s={s} busy={busy} apply={apply} agentRunning={agentRunning} onStatusBarItems={applyStatusBarItems} /></SettingsPageShell>}
                {(tab === "models" || tab === "providers" || tab === "model-stats") && s && <SettingsPageShell key="model-pages" s={s} tab={tab} busy={busy} apply={apply}><ModelsSection onOpenProviders={() => selectTab("providers")} s={s} busy={busy} apply={apply} backgroundApply={backgroundApply} onboarding={acceptedFocus?.target === "model-access" && acceptedFocus.onboarding} focusProvider={acceptedFocus?.target === "model-access" ? acceptedFocus.providerName : undefined} focusRequestId={acceptedFocus?.target === "model-access" ? acceptedFocus.requestId : undefined} onOnboardingComplete={requestClose} onOnboardingStart={onOnboardingStart} subtab={tab === "providers" ? "access" : tab === "model-stats" ? "stats" : "usage"} /></SettingsPageShell>}
                {tab === "mcp" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><MCPServersSettingsPage /></Suspense></SettingsPageShell>}
                {tab === "bot-channels" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><BotChannelsSettingsPage /></Suspense></SettingsPageShell>}
                {tab === "skills" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><SkillsSettingsPage activeWorkspaceKey={activeWorkspaceKey} /></Suspense></SettingsPageShell>}
                {tab === "agent-presets" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><AgentPresetsSettingsPage key={activeWorkspaceKey} tabId={activeTabId} workspaceKey={activeWorkspaceKey} createRequestId={acceptedFocus?.target === "agent-preset-create" ? acceptedFocus.requestId : null} /></Suspense></SettingsPageShell>}
                {tab === "team" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><TeamSettingsPage tabId={activeTabId} workspaceKey={activeWorkspaceKey} focus={acceptedFocus?.target === "team" ? acceptedFocus : undefined} onOpenChat={onOpenTeamChat}/></Suspense></SettingsPageShell>}
                {tab === "subagents" && s && <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}><Suspense fallback={lazySettingsPageFallback}><SubagentsSettingsPage s={s} onUseInChat={(command) => {
                  pendingSubagentCommandRef.current = command;
                  requestClose();
                }} /></Suspense></SettingsPageShell>}
                {tab === "plugins" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><PluginsSettingsPage /></Suspense></SettingsPageShell>}
                {tab === "memory" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><MemorySettingsPage /></Suspense></SettingsPageShell>}
                {tab === "hooks" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><HooksSection onChanged={onChanged} /></SettingsPageShell>}
                {tab === "diagnostics" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><DiagnosticsSettingsPage onNavigate={selectTab} /></Suspense></SettingsPageShell>}
                {tab === "shortcuts" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><ShortcutsSection /></SettingsPageShell>}
                {tab === "permissions" && s && <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}><PermissionsSection s={s} busy={busy} apply={apply} /></SettingsPageShell>}
                {tab === "sandbox" && s && <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}><SandboxSection s={s} busy={busy} apply={apply} windows={desktopPlatform === "windows"} /></SettingsPageShell>}
                {tab === "network" && s && <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}><NetworkSection s={s} busy={busy} apply={apply} /></SettingsPageShell>}
                {tab === "appearance" && s && (
                  <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}>
                    <AppearanceOverview
                      theme={theme}
                      themeStyle={themeStyle}
                      terminalTheme={terminalTheme}
                      conversationWidth={conversationWidth}
                      textSize={textSize}
                      showDisplayZoom={desktopHost().kind !== "none" || desktopPlatform === "windows"}
                      zoomPct={zoomPct}
                      fontFamily={fontFamily}
                      monoFontFamily={monoFontFamily}
                      customFontName={customFontName}
                      customMonoFontName={customMonoFontName}
                      onTheme={(nextTheme) => {
                        applyConfiguredBaseAppearance(nextTheme, themeStyle);
                        setThemeState(nextTheme);
                        void apply(() => app.SetDesktopAppearance(nextTheme, themeStyle));
                      }}
                      onConversationWidth={(width) => {
                        applyConversationWidth(width);
                        setConversationWidth(width);
                        void apply(() => app.SetDesktopConversationWidth(width));
                      }}
                      onThemeStyle={(style) => {
                        // AppearanceOverview already persists via ActivateBaseStyle /
                        // experience APIs. Parent only mirrors React + DOM state.
                        applyTheme(getTheme(), style, { persist: false });
                        setThemeStyleState(style);
                        setBaseAppearance(getTheme(), style);
                      }}
                      onTerminalTheme={setTerminalThemePreference}
                      onTextSize={(size) => {
                        applyTextSize(size);
                        setTextSizeState(size);
                      }}
                      onRestartZoom={setRestartZoom}
                      onFontFamily={(font) => {
                        applyFontFamily(font);
                        setFontFamilyState(font);
                      }}
                      onMonoFontFamily={(font) => {
                        applyMonoFontFamily(font);
                        setMonoFontFamilyState(font);
                      }}
                      onCustomFontNameChange={(name) => {
                        setCustomFontNameState(name);
                        setCustomFontName(name);
                        applyFontFamily("custom");
                      }}
                      onCustomMonoFontNameChange={(name) => {
                        setCustomMonoFontNameState(name);
                        setCustomMonoFontName(name);
                        applyMonoFontFamily("custom");
                      }}
                    />
                  </SettingsPageShell>
                )}
                {tab === "storage" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><StorageSettingsPage /></Suspense></SettingsPageShell>}
                {tab === "browser" && <SettingsPageShell key={tab} s={s} tab={tab} busy={false} apply={apply}><Suspense fallback={lazySettingsPageFallback}><BrowserControlSettingsPage /></Suspense></SettingsPageShell>}
                {tab === "updates" && s && (
                  <SettingsPageShell key={tab} s={s} tab={tab} busy={busy} apply={apply}>
                    <AboutSection
                      configPath={s.configPath}
                      shadowedByPath={s.shadowedByPath}
                      checkUpdates={s.checkUpdates}
                      updaterEnabled={s.updaterEnabled === true}
                      telemetry={s.telemetry !== false}
                      metrics={s.metrics !== false}
                      settingsBusy={busy}
                      applySettings={apply}
                    />
                  </SettingsPageShell>
                )}
              </>
            )}
      </div>
    </ManagementPageShell>
  );
}

function SettingsPageShell({ s: _s, tab, children }: { s: SettingsView | null; tab: SettingsTab; busy: boolean; apply: (fn: () => Promise<unknown>) => Promise<boolean>; children: ReactNode }) {
  const t = useT();
  const automatic = ["general", "models", "permissions", "sandbox", "appearance", "shortcuts", "browser"].includes(tab);
  const manual = ["providers", "network", "hooks", "bot-channels"].includes(tab);
  return (
    <div aria-label={settingsTabPageTitle(tab, t)} className={`settings-page settings-page--${settingsPageKind(tab)} settings-page--${tab}`} data-layout={settingsPageLayout(tab)}>
      <header className="settings-page__header">
        <h1 className="settings-page__title">{settingsTabPageTitle(tab, t)}</h1>
        {(automatic || manual) && <p className="settings-page__desc">{t(automatic ? "settings.saveAutomatically" : "settings.saveExplicitly")}</p>}
      </header>
      {children}
    </div>
  );
}

export function settingsPageLayout(tab: SettingsTab): "form" | "list" | "detail" | "tool" {
  if (tab === "bot-channels") return "list";
  if (tab === "providers") return "detail";
  if (["model-stats", "diagnostics", "hooks", "updates"].includes(tab)) return "tool";
  if (["mcp", "skills", "agent-presets", "team", "subagents", "plugins", "memory", "shortcuts"].includes(tab)) return "list";
  return "form";
}

function settingsPageKind(tab: SettingsTab): "form" | "manager" {
  switch (tab) {
    case "providers":
    case "model-stats":
    case "hooks":
    case "diagnostics":
    case "mcp":
    case "skills":
    case "agent-presets":
    case "team":
    case "subagents":
    case "plugins":
    case "memory":
    case "appearance":
      return "manager";
    default:
      return "form";
  }
}

function settingsTabPageTitle(id: SettingsTab, t: ReturnType<typeof useT>): string {
  switch (id) {
    case "mcp": return t("settings.tab.mcp");
    case "skills": return t("settings.tab.skills");
    case "plugins": return t("settings.tab.plugins");
    case "memory": return t("settings.tab.memory");
    case "diagnostics": return t("settings.tab.diagnostics");
    case "shortcuts": return t("settings.tab.shortcuts");
    default: return settingsTabLabel(id, t);
  }
}

function settingsTabLabel(id: SettingsTab, t: ReturnType<typeof useT>): string {
  switch (id) {
    case "bot-channels": return t("settings.tab.botChannels");
    case "team": return t("settings.tab.team");
    case "model-stats": return t("settings.modelTab.stats");
    case "general":
      return t("settings.tab.general");
    case "models":
      return t("settings.models.preferences");
    case "providers":
      return t("settings.models.services");
    case "mcp":
      return t("settings.tab.mcp");
    case "skills":
      return t("settings.tab.skills");
    case "agent-presets":
      return t("settings.tab.agentPresets");
    case "subagents":
      return t("settings.tab.subagents");
    case "plugins":
      return t("settings.tab.plugins");
    case "memory":
      return t("settings.tab.memory");
    case "hooks":
      return t("settings.tab.hooks");
    case "diagnostics":
      return t("settings.tab.diagnostics");
    case "shortcuts":
      return t("settings.tab.shortcuts");
    case "network":
      return t("settings.tab.network");
    case "permissions":
      return t("settings.tab.permissions");
    case "sandbox":
      return t("settings.tab.sandbox");
    case "appearance": return t("settings.tab.appearance");
    case "storage": return t("settings.tab.storage");
    case "browser": return t("settings.tab.browser");
    case "updates":
      return t("settings.tab.updates");
  }
}

function settingsTabMeta(id: SettingsTab, s: SettingsView, t: ReturnType<typeof useT>): string {
  switch (id) {
    case "bot-channels": return "Weixin · Feishu · Lark · Telegram";
    case "team": return t("team.navHint");
    case "model-stats": return "";
    case "models":
      return settingsModelMeta(s, t);
    case "general":
      return s.sessionExperience === "deep" ? t("settings.sessionExperience.deep") : t("settings.sessionExperience.standard");
    case "providers":
      return t("settings.providerCount", { n: s.providers.length });
    case "mcp":
      return t("caps.connectorsTab");
    case "skills":
      return t("settings.tabSub.skills");
    case "agent-presets":
      return t("agentPresets.navHint");
    case "subagents":
      return t("subagents.tabHint");
    case "plugins":
      return t("settings.tabSub.plugins");
    case "memory":
      return t("settings.tabSub.memory");
    case "hooks":
      return t("settings.tabSub.hooks");
    case "diagnostics":
      return t("settings.tabSub.diagnostics");
    case "shortcuts":
      return t("settings.tabSub.shortcuts");
    case "network":
      return proxyModeLabel(normalizeProxyMode(s.network.proxyMode), t);
    case "permissions":
      return "";
    case "sandbox":
      return "";
    case "appearance": return t("settings.appearanceMeta");
    case "storage": return t("settings.storageMeta");
    case "browser": return t("settings.browserMeta");
    case "updates":
      return t("settings.updatesMeta");
  }
}

function settingsModelMeta(s: SettingsView, t: ReturnType<typeof useT>): string {
  const ref = toRef(s.defaultModel, s);
  if (!ref) return t("common.none");
  if (!ref.includes("/")) return ref;
  const [provider, ...modelParts] = ref.split("/");
  const model = modelParts.join("/") || ref;
  const providerView = s.providers.find((p) => p.name === provider);
  return `${modelProviderLabel(provider, providerView, t)} · ${model}`;
}
