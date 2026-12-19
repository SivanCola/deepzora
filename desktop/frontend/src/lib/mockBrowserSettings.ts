import {
  COMPACT_RATIO_MIN_PERCENT,
  COMPACT_RATIO_MAX_PERCENT,
  type AppBindings,
  type DesktopShellStatusView,
} from "./bridge";
import { makeMockModelSettingsBindings } from "./modelSettingsBridge";
import { makeMockTaskCatalogBindings } from "./taskCatalogBridge";
import { t } from "./i18n";
import {
  providerEndpointAllowsMissingKey,
  providerIsConfigured,
  providerRequiresKey,
  removeProviderAccessesForMock,
} from "./providerModels";
import { registerTrustedThemeBackgroundURLs } from "./themePack";
import { normalizeToolApprovalMode } from "./types";
import { createDesktopPreferencesMock } from "./desktopPreferencesMock";
import type {
  DesktopStartupSettingsView,
  HookConfigView,
  HooksSettingsView,
  NetworkView,
  ProviderModelCapabilityView,
  ProviderModelCatalogUpdate,
  ProviderView,
  ShellInstallResult,
} from "./types";
import { browserPreviewShellSupport, reloadBrowserPreviewShell } from "./shellSupportPreview";
import { emitUpdater, delay, browserPlatformOverride, browserPreviewEffectiveShell } from "./mockBrowserRuntime";
import {
  loadMockProviderCatalog,
  mockProviderPresetViews,
  mockProviderPresetTemplates,
  cloneMockProviderTemplates,
} from "./mockPresetCatalog";
import type { BrowserWorkspace } from "./mockBrowserWorkspace";

export function makeMockSettings(workspace: BrowserWorkspace) {
  const {
    settings,
  } = workspace;
  let mockDesktopZoomFactor = 1.0;
  let mockActiveThemeId = "";
  let mockBaseStyle = "graphite";
  let mockThemeMode: "auto" | "light" | "dark" = "dark";
  let mockHeartbeatRevision = 0;
  let mockHeartbeatTasks: unknown[] = [];
  // Vite rewrites these literal asset URLs in both dev and production builds.
  // Keeping them on the browser mock makes local visual acceptance match the
  // desktop bridge, whose ListThemePacks response carries the same two URLs.
  const mockOfficialThemeAssets = {
    "official-rose-dawn": {
      previewUrl: new URL("../../../themes/official/official-rose-dawn/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-rose-dawn/background.webp", import.meta.url).href,
    },
    "official-fortune-forge": {
      previewUrl: new URL("../../../themes/official/official-fortune-forge/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-fortune-forge/background.webp", import.meta.url).href,
    },
    "official-crimson-horizon": {
      previewUrl: new URL("../../../themes/official/official-crimson-horizon/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-crimson-horizon/background.webp", import.meta.url).href,
    },
    "official-sage-breeze": {
      previewUrl: new URL("../../../themes/official/official-sage-breeze/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-sage-breeze/background.webp", import.meta.url).href,
    },
    "official-spark-notebook": {
      previewUrl: new URL("../../../themes/official/official-spark-notebook/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-spark-notebook/background.webp", import.meta.url).href,
    },
    "official-violet-starlight": {
      previewUrl: new URL("../../../themes/official/official-violet-starlight/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-violet-starlight/background.webp", import.meta.url).href,
    },
    "official-cyan-stage": {
      previewUrl: new URL("../../../themes/official/official-cyan-stage/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-cyan-stage/background.webp", import.meta.url).href,
    },
    "official-noir-gold": {
      previewUrl: new URL("../../../themes/official/official-noir-gold/preview.webp", import.meta.url).href,
      backgroundUrl: new URL("../../../themes/official/official-noir-gold/background.webp", import.meta.url).href,
    },
  } as const;
  registerTrustedThemeBackgroundURLs(Object.values(mockOfficialThemeAssets).map((asset) => asset.backgroundUrl));
  let mockThemePacks: import("./themePack").ThemePackView[] = [
    { id: "graphite", name: "Graphite", author: "Deepzora", baseStyle: "graphite", builtin: true, kind: "base", active: false, hasBackground: false, tokens: {}, recipes: { density: "comfortable", corners: "soft" } },
    { id: "aurora", name: "Aurora", author: "Deepzora", baseStyle: "aurora", builtin: true, kind: "base", active: false, hasBackground: false, tokens: {}, recipes: { density: "comfortable", corners: "soft" } },
    { id: "slate", name: "Slate", author: "Deepzora", baseStyle: "slate", builtin: true, kind: "base", active: false, hasBackground: false, tokens: {}, recipes: { density: "comfortable", corners: "soft" } },
    { id: "carbon", name: "Carbon", author: "Deepzora", baseStyle: "carbon", builtin: true, kind: "base", active: false, hasBackground: false, tokens: {}, recipes: { density: "comfortable", corners: "soft" } },
    { id: "nocturne", name: "Nocturne", author: "Deepzora", baseStyle: "nocturne", builtin: true, kind: "base", active: false, hasBackground: false, tokens: {}, recipes: { density: "comfortable", corners: "soft" } },
    { id: "amber", name: "Amber", author: "Deepzora", baseStyle: "amber", builtin: true, kind: "base", active: false, hasBackground: false, tokens: {}, recipes: { density: "comfortable", corners: "soft" } },
    { ...mockOfficialThemeAssets["official-rose-dawn"], id: "official-rose-dawn", name: "Rose Dawn", author: "Deepzora Contributors", license: "MIT", baseStyle: "graphite", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-rose-dawn.name", descriptionKey: "settings.themes.official.official-rose-dawn.description", tokens: { light: { bg: "#FFF7F8", fg: "#3A252C", accent: "#B43F65" }, dark: { bg: "#1E1419", fg: "#FFF3F6", accent: "#E26D91" } }, recipes: { density: "comfortable", corners: "round" }, background: { focusX: 0.72, focusY: 0.43, safeArea: "left", homeOpacity: 1, taskOpacity: 0.2, overlayStrength: 0.68, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-fortune-forge"], id: "official-fortune-forge", name: "Fortune Forge", author: "Deepzora Contributors", license: "MIT", baseStyle: "amber", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-fortune-forge.name", descriptionKey: "settings.themes.official.official-fortune-forge.description", tokens: { light: { bg: "#FFF8E8", fg: "#382116", accent: "#A92D22" }, dark: { bg: "#1D140D", fg: "#FFF2D1", accent: "#E8AD38" } }, recipes: { density: "comfortable", corners: "soft" }, background: { focusX: 0.74, focusY: 0.44, safeArea: "left", homeOpacity: 1, taskOpacity: 0.2, overlayStrength: 0.7, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-crimson-horizon"], id: "official-crimson-horizon", name: "Crimson Horizon", author: "Deepzora Contributors", license: "MIT", baseStyle: "graphite", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-crimson-horizon.name", descriptionKey: "settings.themes.official.official-crimson-horizon.description", tokens: { light: { bg: "#FFF8F7", fg: "#301D1D", accent: "#B92B38" }, dark: { bg: "#190D11", fg: "#FFF1F2", accent: "#FF6772" } }, recipes: { density: "comfortable", corners: "soft" }, background: { focusX: 0.75, focusY: 0.45, safeArea: "left", homeOpacity: 0.98, taskOpacity: 0.22, overlayStrength: 0.66, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-sage-breeze"], id: "official-sage-breeze", name: "Sage Breeze", author: "Deepzora Contributors", license: "MIT", baseStyle: "slate", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-sage-breeze.name", descriptionKey: "settings.themes.official.official-sage-breeze.description", tokens: { light: { bg: "#F7F7EF", fg: "#26332D", accent: "#47735F" }, dark: { bg: "#101814", fg: "#EEF6F0", accent: "#84CBA7" } }, recipes: { density: "comfortable", corners: "soft" }, background: { focusX: 0.73, focusY: 0.44, safeArea: "left", homeOpacity: 1, taskOpacity: 0.2, overlayStrength: 0.68, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-spark-notebook"], id: "official-spark-notebook", name: "Spark Notebook", author: "Deepzora Contributors", license: "MIT", baseStyle: "aurora", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-spark-notebook.name", descriptionKey: "settings.themes.official.official-spark-notebook.description", tokens: { light: { bg: "#FFF9ED", fg: "#2B2F35", accent: "#007B78" }, dark: { bg: "#14171A", fg: "#F8F5E9", accent: "#42D1C6" } }, recipes: { density: "comfortable", corners: "round" }, background: { focusX: 0.74, focusY: 0.46, safeArea: "left", homeOpacity: 0.98, taskOpacity: 0.2, overlayStrength: 0.68, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-violet-starlight"], id: "official-violet-starlight", name: "Violet Starlight", author: "Deepzora Contributors", license: "MIT", baseStyle: "nocturne", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-violet-starlight.name", descriptionKey: "settings.themes.official.official-violet-starlight.description", tokens: { light: { bg: "#F7F4FF", fg: "#251F3C", accent: "#6242C7" }, dark: { bg: "#0C1022", fg: "#F4F2FF", accent: "#9B86FF" } }, recipes: { density: "comfortable", corners: "round" }, background: { focusX: 0.73, focusY: 0.44, safeArea: "left", homeOpacity: 0.96, taskOpacity: 0.18, overlayStrength: 0.72, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-cyan-stage"], id: "official-cyan-stage", name: "Cyan Stage", author: "Deepzora Contributors", license: "MIT", baseStyle: "carbon", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-cyan-stage.name", descriptionKey: "settings.themes.official.official-cyan-stage.description", tokens: { light: { bg: "#F1FCFD", fg: "#173238", accent: "#007C92" }, dark: { bg: "#07181D", fg: "#E9FCFF", accent: "#37D7E4" } }, recipes: { density: "comfortable", corners: "round" }, background: { focusX: 0.74, focusY: 0.45, safeArea: "left", homeOpacity: 0.96, taskOpacity: 0.18, overlayStrength: 0.72, paneOpacity: 0.50 } },
    { ...mockOfficialThemeAssets["official-noir-gold"], id: "official-noir-gold", name: "Noir Gold", author: "Deepzora Contributors", license: "MIT", baseStyle: "carbon", builtin: true, kind: "official", active: false, hasBackground: true, nameKey: "settings.themes.official.official-noir-gold.name", descriptionKey: "settings.themes.official.official-noir-gold.description", tokens: { light: { bg: "#FCF8EE", fg: "#2A241B", accent: "#7A5A16" }, dark: { bg: "#0D0B09", fg: "#F8F1DF", accent: "#D9B45B" } }, recipes: { density: "comfortable", corners: "soft" }, background: { focusX: 0.73, focusY: 0.43, safeArea: "left", homeOpacity: 0.94, taskOpacity: 0.18, overlayStrength: 0.74, paneOpacity: 0.50 } },
  ];
  const hookEvents = ["PreToolUse", "PostToolUse", "UserPromptSubmit", "Stop", "PostLLMCall", "SessionStart", "SessionEnd", "SubagentStop", "Notification", "PreCompact"];
  const hookSettings: Record<string, HooksSettingsView> = {
    global: {
      scope: "global",
      path: "~/.deepzora/settings.json",
      projectRoot: "",
      trusted: true,
      events: hookEvents,
      hooks: [
        { event: "Stop", command: "echo turn done", description: "Notify after each turn" },
      ],
    },
    project: {
      scope: "project",
      path: "./.deepzora/settings.json",
      projectRoot: "/mock/project",
      trusted: false,
      events: hookEvents,
      hooks: [],
    },
  };
  return {
    async DesktopStartupSettings() {
      const { desktopLanguage, desktopTheme, desktopThemeStyle, desktopTerminalTheme, sessionExperience, statusBarStyle, statusBarItems, checkUpdates, updaterEnabled, conversationWidth } = settings;
      return JSON.parse(JSON.stringify({
        desktopLanguage,
        desktopTheme,
        desktopThemeStyle,
        desktopTerminalTheme,
        sessionExperience,
        statusBarStyle,
        statusBarItems,
        checkUpdates,
        updaterEnabled,
        conversationWidth,
      })) as DesktopStartupSettingsView;
    },
    ...makeMockModelSettingsBindings(settings, loadMockProviderCatalog, mockProviderPresetViews),
    async StorageSettings() { return { defaultWorkspace: workspace.cwd, statePath: `${workspace.cwd}/.deepzora`, cachePath: `${workspace.cwd}/.deepzora/cache`, extensionsPath: `${workspace.cwd}/.deepzora/plugins` }; },
    async Modules() { return [
      { id: "coding", installed: true, enabled: true, source: "builtin" },
      { id: "browser", installed: false, enabled: false, source: "missing" },
      { id: "team", installed: false, enabled: false, source: "missing" },
      { id: "scheduler", installed: false, enabled: false, source: "missing" },
      { id: "bots", installed: false, enabled: false, source: "missing" },
    ]; },
    async HooksSettings(scope: string) {
      const key = scope === "project" ? "project" : "global";
      return JSON.parse(JSON.stringify(hookSettings[key])) as HooksSettingsView;
    },
    async SaveHooksSettings(scope: string, hooks: HookConfigView[]) {
      const key = scope === "project" ? "project" : "global";
      hookSettings[key].hooks = JSON.parse(JSON.stringify(hooks)) as HookConfigView[];
    },
    async SaveHooksSettingsForRoot(scope: string, _projectRoot: string, hooks: HookConfigView[]) {
      const key = scope === "project" ? "project" : "global";
      hookSettings[key].hooks = JSON.parse(JSON.stringify(hooks)) as HookConfigView[];
    },
    async TrustProjectHooks() {
      hookSettings.project.trusted = true;
    },
    async TrustProjectHooksForRoot(_projectRoot: string) {
      hookSettings.project.trusted = true;
    },
    async SetDefaultModel(ref: string) {
      settings.defaultModel = ref;
    },
    async SetPlannerModel(ref: string) {
      settings.plannerModel = ref;
    },
    async SetWebSearchModel(ref: string) {
      if (ref && ref !== "auto" && !(settings.webSearchModels ?? []).includes(ref)) throw new Error("Search model unavailable");
      settings.webSearchModel = ref || "auto";
      settings.effectiveWebSearchModel = settings.webSearchModel;
      settings.webSearchModelStatus = "ready";
      settings.webSearchModelReason = "";
    },
    async SetVisionModel(ref: string) {
      settings.visionModel = ref;
    },
    async SetSubagentModel(ref: string) {
      settings.subagentModel = ref;
    },
    async SetSubagentEffort(level: string) {
      settings.subagentEffort = level;
    },
    async SetMaxSubagentDepth(depth: number) {
      settings.agent = { ...settings.agent, maxSubagentDepth: depth <= 1 ? 1 : 2 };
    },
    async SetMaxSubagentConcurrency(n: number) {
      const total = Math.max(1, Math.min(32, Math.floor(n) || 6));
      const writers = Math.min(total, Math.max(1, settings.agent.maxParallelWriters || 3));
      settings.agent = { ...settings.agent, maxSubagentConcurrency: total, maxParallelWriters: writers };
    },
    async SetMaxParallelWriters(n: number) {
      const total = Math.max(1, Math.min(32, settings.agent.maxSubagentConcurrency || 6));
      const writers = Math.max(1, Math.min(total, Math.floor(n) || 3));
      settings.agent = { ...settings.agent, maxParallelWriters: writers };
    },
    async SetDefaultToolApprovalMode(mode: string) {
      settings.defaultToolApprovalMode = normalizeToolApprovalMode(mode);
    },
    async SetConnectionKey(name: string, value: string) {
      const p = settings.providers.find(p => p.name === name);
      if (!p) throw new Error("Connection not found");
      p.apiKeyEnv = `DEEPZORA_CONNECTION_${crypto.randomUUID().replaceAll("-", "")}_KEY`;
      p.keySet = Boolean(value.trim());
      return "";
    },
    async AddProviderConnectionWithOptions(presetID: string, sourceName: string, key: string, baseURL: string, kind: string) {
      const preset = mockProviderPresetTemplates.find(p => p.id === presetID);
      const sources = preset ? preset.providers ?? [preset.provider] : settings.providers.filter(p => p.name === sourceName);
      if (!sources.length) throw new Error("Connection template unavailable in preview");
      for (const source of sources) {
        const url = baseURL || source.baseUrl;
        const requiresKey = !providerEndpointAllowsMissingKey(new URL(url).hostname);
        settings.providers.push({
          ...source, kind: kind || source.kind, baseUrl: url, requestUrl: "", modelsUrl: "",
          name: `${source.name}-${crypto.randomUUID()}`, displayName: preset?.label ?? source.displayName ?? source.name,
          builtIn: false, added: true, headers: undefined,
          apiKeyEnv: `DEEPZORA_CONNECTION_${crypto.randomUUID().replaceAll("-", "")}_KEY`,
          requiresKey, keySet: !!key.trim(), configured: !requiresKey || !!key.trim(),
        });
      }
      return "";
    },
    async AddProviderConnectionWithURL(_presetID: string, sourceName: string, key: string, baseURL: string) {
      const source = settings.providers.find(p => p.name === sourceName);
      if (!source) throw new Error("Connection template unavailable in preview");
      settings.providers.push({ ...source, baseUrl: baseURL, requestUrl: "", modelsUrl: "", name: `${source.name}-${crypto.randomUUID()}`, builtIn: false, added: true, apiKeyEnv: `DEEPZORA_CONNECTION_${crypto.randomUUID().replaceAll("-", "")}_KEY`, keySet: Boolean(key.trim()) });
      return "";
    },
    async AddProviderConnection(_presetID: string, sourceName: string, key: string) {
      const source = settings.providers.find(p => p.name === sourceName);
      if (!source) throw new Error("Connection template unavailable in preview");
      settings.providers.push({ ...source, name: `${source.name}-${crypto.randomUUID()}`, builtIn: false, added: true, apiKeyEnv: `DEEPZORA_CONNECTION_${crypto.randomUUID().replaceAll("-", "")}_KEY`, keySet: Boolean(key.trim()) });
      return "";
    },
    async RenameProviderConnections(names: string[], displayName: string) {
      for (const name of names) if (!settings.providers.some(p => p.name === name)) throw new Error(`Provider ${name} not found`);
      settings.providers = settings.providers.map(p => names.includes(p.name) ? { ...p, displayName: displayName.trim() } : p);
    },
    async SaveProvider(p: ProviderView) {
      p.added = true;
      const i = settings.providers.findIndex((x) => x.name === p.name);
      if (i >= 0) settings.providers[i] = { ...settings.providers[i], ...p };
      else settings.providers.push(p);
    },
    async SetProviderWebSearch(names: string[], enabled: boolean) {
      const requested = new Set(names);
      settings.providers = settings.providers.map((provider) => (
        requested.has(provider.name) ? { ...provider, webSearch: enabled } : provider
      ));
    },
    async SaveProviderModelCatalogs(updates: ProviderModelCatalogUpdate[]) {
      const applied: string[] = [];
      for (const update of updates) {
        const i = settings.providers.findIndex((provider) => provider.name === update.name);
        if (i < 0) continue;
        const current = settings.providers[i];
        if (!update.expectedFingerprint || current.modelCatalogFingerprint !== update.expectedFingerprint) continue;
        settings.providers[i] = {
          ...current,
          models: [...update.models],
          default: update.default,
          modelCapabilities: update.modelCapabilities?.map((m) => ({ ...m, state: m.inputModalities.includes("image") ? "supported" : "unsupported", source: "adapter" })),
          modelCatalogFingerprint: `${update.expectedFingerprint}:updated`,
        };
        applied.push(update.name);
      }
      return applied;
    },
    async SaveProviderWithKey(p: ProviderView, key: string) {
      p.added = true;
      p.keySet = Boolean(key.trim()) || p.keySet;
      const i = settings.providers.findIndex((x) => x.name === p.name);
      if (i >= 0) settings.providers[i] = p;
      else settings.providers.push(p);
      return "";
    },
    async AddOfficialProviderAccess(kind: string, key: string) {
      const templates: Record<string, ProviderView> = {
        deepseek: { name: "deepseek", builtIn: true, added: true, kind: "openai", baseUrl: "https://api.deepseek.com", modelsUrl: "", models: ["deepseek-flash", "deepseek-v4-pro"], visionModels: [], default: "deepseek-flash", apiKeyEnv: "DEEPSEEK_API_KEY", keySet: !!key.trim(), balanceUrl: "https://api.deepseek.com/user/balance", contextWindow: 1_000_000, reasoningProtocol: "", thinking: "enabled", webSearch: true, serverWebSearchCapability: true, supportedEfforts: [], defaultEffort: "", modelOverrides: [{ model: "deepseek-flash", reasoningProtocol: "", supportedEfforts: ["disabled", "low", "high", "max"], defaultEffort: "high" }, { model: "deepseek-v4-pro", reasoningProtocol: "", supportedEfforts: ["disabled", "high", "max"], defaultEffort: "high" }] },
      };
      const next = templates[kind];
      if (!next) throw new Error(`unknown official provider template ${kind}`);
      const i = settings.providers.findIndex((x) => x.name === next.name);
      if (i >= 0) settings.providers[i] = { ...settings.providers[i], ...next, keySet: next.keySet || settings.providers[i].keySet };
      else settings.providers.push(next);
      return "";
    },
    async AddProviderPresetAccess(id: string, key: string) {
      const preset = settings.providerPresets.find((p) => p.id === id);
      if (!preset) throw new Error(`unknown provider preset ${id}`);
      const next = cloneMockProviderTemplates(id, key);
      if (!next) throw new Error(`unknown provider preset ${id}`);
      for (const provider of next) {
        const i = settings.providers.findIndex((x) => x.name === provider.name);
        if (i >= 0) settings.providers[i] = { ...settings.providers[i], ...provider, keySet: provider.keySet || settings.providers[i].keySet };
        else settings.providers.push(provider);
      }
      preset.added = true;
      preset.status = "installed";
      preset.statusProviderNames = [...preset.providerNames];
      preset.keySet = preset.keySet || !!key.trim();
      preset.configured = !preset.requiresKey || preset.keySet;
      return "";
    },
    async ResetProviderPresetAccess(id: string) {
      const preset = settings.providerPresets.find((p) => p.id === id);
      if (!preset) throw new Error(`unknown provider preset ${id}`);
      const next = cloneMockProviderTemplates(id, "");
      if (!next) throw new Error(`unknown provider preset ${id}`);
      for (const provider of next) {
        const i = settings.providers.findIndex((x) => x.name === provider.name);
        if (i < 0) throw new Error(`provider preset ${id} cannot be reset because no same-name provider exists`);
        const existing = settings.providers[i];
        settings.providers[i] = {
          ...provider,
          added: true,
          keySet: existing.apiKeyEnv === provider.apiKeyEnv ? existing.keySet : provider.keySet,
        };
      }
      preset.added = true;
      preset.status = "installed";
      preset.statusProviderNames = [...preset.providerNames];
      preset.keySet = preset.keySet || next.every((provider) => settings.providers.some((item) => item.name === provider.name && item.keySet));
      preset.configured = !preset.requiresKey || preset.keySet;
    },
    async FetchProviderModelCatalogDraft(p: ProviderView, _key: string) {
      return this.FetchProviderModelCatalog(p);
    },
    async TestProviderModel(_p: ProviderView, _model: string, _key: string) { },
    async FetchProviderModelCatalog(p: ProviderView) {
      if (!p.baseUrl.trim()) throw new Error(t("settings.fetchModelsMissingBaseUrl"));
      if (providerRequiresKey(p) && !p.apiKeyEnv.trim()) throw new Error(t("settings.fetchModelsMissingKeyEnv"));
      await delay(350);
      const deepSeek = p.baseUrl.includes("deepseek");
      const models = deepSeek ? ["deepseek-flash", "deepseek-v4-pro"]
        : p.baseUrl.includes("token-plan") ? ["mimo-v2.5", "mimo-v2.5-pro"]
          : p.baseUrl.includes("xiaomimimo") ? ["mimo-v2.5-pro", "mimo-v2.5"]
            : ["gpt-5", "gpt-5-mini", "qwen3-coder"];
      return models.map((model) => ({
        model,
        displayName: deepSeek ? model === "deepseek-flash" ? "DeepSeek-V4.1-Flash" : "DeepSeek-V4-Pro" : undefined,
        inputModalities: deepSeek ? model === "deepseek-flash" ? ["text", "image"] : ["text"] : p.modelCapabilities?.find((item) => item.model === model)?.inputModalities ?? [],
        state: deepSeek ? model === "deepseek-flash" ? "supported" : "unsupported" : p.modelCapabilities?.find((item) => item.model === model)?.state ?? "unknown",
        source: "adapter",
      }));
    },
    async FetchAllProviderModelCatalogs(providers: ProviderView[]) {
      const out: Record<string, ProviderModelCapabilityView[]> = {};
      for (const p of providers) {
        try {
          out[p.name] = await this.FetchProviderModelCatalog(p);
        } catch {
          out[p.name] = [];
        }
      }
      return out;
    },
    async DeleteProvider(name: string) {
      settings.providers = settings.providers.filter((p) => p.name !== name);
    },
    async RemoveProviderAccess(name: string) { settings.providers = removeProviderAccessesForMock(settings.providers, [name]); },
    async RemoveProviderAccesses(names: string[]) { settings.providers = removeProviderAccessesForMock(settings.providers, names); },
    async SaveProviderKey(apiKeyEnv: string, _value: string) {
      settings.providers.forEach((p) => {
        if (p.apiKeyEnv === apiKeyEnv) p.keySet = true;
      });
      return "";
    },
    async SetProviderKey(apiKeyEnv: string, _value: string) {
      settings.providers.forEach((p) => {
        if (p.apiKeyEnv === apiKeyEnv) p.keySet = true;
      });
      return "";
    },
    async ClearProviderKey(apiKeyEnv: string) {
      settings.providers.forEach((p) => {
        if (p.apiKeyEnv === apiKeyEnv) p.keySet = false;
      });
    },
    async SetPermissionMode(mode: string) {
      settings.permissions.mode = mode;
    },
    async AddPermissionRule(list: string, rule: string) {
      const k = list as "allow" | "ask" | "deny";
      if (settings.permissions[k] && !settings.permissions[k].includes(rule)) settings.permissions[k].push(rule);
    },
    async RemovePermissionRule(list: string, rule: string) {
      const k = list as "allow" | "ask" | "deny";
      settings.permissions[k] = settings.permissions[k].filter((r) => r !== rule);
    },
    async ReloadSettings() { reloadBrowserPreviewShell(settings.sandbox); },
    async SetShellPreference(prefer: string) {
      const sb = settings.sandbox;
      if (!sb) return;
      sb.shell = prefer;
      sb.resolvedShell = browserPreviewEffectiveShell(prefer);
      reloadBrowserPreviewShell(sb);
    },
    async InstallShellSupport(id: string): Promise<ShellInstallResult> {
      if (id !== "git-for-windows") throw new Error(`unknown shell support action ${id}`);
      if (browserPlatformOverride() !== "windows") return { status: "unsupported_platform", reason: "shell helper install is only available on Windows" };
      return {
        status: "manual_required",
        reason: "automatic installation is disabled because Git for Windows cannot reliably honor user scope",
        manualUrl: "https://git-scm.com/download/win",
      };
    },
    async SetSandbox(bash: string, network: boolean, workspaceRoot: string, allowWrite: string[], shell: string) {
      const effectiveWorkspaceRoot = workspaceRoot.trim() || workspace.cwd;
      const prev = settings.sandbox;
      const effectiveShell = browserPreviewEffectiveShell(shell);
      const shellSupport = browserPreviewShellSupport(browserPlatformOverride());
      settings.sandbox = {
        bash, network, workspaceRoot, allowWrite, effectiveWorkspaceRoot, effectiveWriteRoots: [effectiveWorkspaceRoot, ...allowWrite], shell, effectiveShell,
        resolvedShell: effectiveShell, shellReloadRequired: false,
        shellCapabilities: prev?.shellCapabilities ?? shellSupport.shellCapabilities, shellInstallAction: prev?.shellInstallAction ?? shellSupport.shellInstallAction,
        shellRepairGuidance: prev?.shellRepairGuidance ?? shellSupport.shellRepairGuidance,
        gitCapability: prev?.gitCapability ?? shellSupport.gitCapability, gitRepairGuidance: prev?.gitRepairGuidance ?? shellSupport.gitRepairGuidance
      };
    },
    async SetNetwork(n: NetworkView) {
      settings.network = n;
    },










    ...createDesktopPreferencesMock(settings),
    async SetDesktopAppearance(theme: string, style: string) {
      settings.desktopTheme = theme === "auto" || theme === "light" ? theme : "dark";
      settings.desktopThemeStyle = style;
      mockThemeMode = settings.desktopTheme as "auto" | "light" | "dark";
      if (["graphite", "aurora", "slate", "carbon", "nocturne", "amber"].includes(style)) {
        mockBaseStyle = style;
      }
    },
    async SetDesktopTerminalTheme(theme: string) {
      settings.desktopTerminalTheme = theme === "dark" || theme === "light" ? theme : "auto";
    },
    async ListThemePacks() {
      const baseActive = !mockActiveThemeId;
      return mockThemePacks.map((p) => {
        const kind = p.kind || (p.builtin ? "base" : "user");
        let active = false;
        if (kind === "base") active = baseActive && p.id === mockBaseStyle;
        else active = p.id === mockActiveThemeId;
        return { ...p, active, tokens: { light: { ...(p.tokens.light || {}) }, dark: { ...(p.tokens.dark || {}) } }, recipes: { ...p.recipes } };
      });
    },
    async GetActiveThemePack() {
      // Base style ids are never active packs in the redesigned model.
      const pack = mockActiveThemeId && !["graphite", "aurora", "slate", "carbon", "nocturne", "amber"].includes(mockActiveThemeId)
        ? mockThemePacks.find((p) => p.id === mockActiveThemeId)
        : null;
      return { activeThemeId: pack ? mockActiveThemeId : "", pack: pack ? { ...pack, active: true } : null };
    },
    async GetThemeExperience() {
      const pack = mockActiveThemeId && !["graphite", "aurora", "slate", "carbon", "nocturne", "amber"].includes(mockActiveThemeId)
        ? mockThemePacks.find((p) => p.id === mockActiveThemeId)
        : null;
      return {
        themeMode: mockThemeMode,
        baseStyle: mockBaseStyle,
        effectiveStyle: pack?.baseStyle || mockBaseStyle,
        activeThemeId: pack ? mockActiveThemeId : "",
        activePack: pack ? { ...pack, active: true } : null,
      };
    },
    async ActivateThemePack(id: string) {
      const next = String(id || "").trim();
      if (["graphite", "aurora", "slate", "carbon", "nocturne", "amber"].includes(next)) {
        throw new Error(`base style ${next} is not a theme pack; use ActivateBaseStyle`);
      }
      mockActiveThemeId = next;
    },
    async ActivateBaseStyle(style: string) {
      const s = String(style || "").trim().toLowerCase();
      if (!["graphite", "aurora", "slate", "carbon", "nocturne", "amber"].includes(s)) {
        throw new Error(`unknown base style ${s}`);
      }
      mockBaseStyle = s;
      mockActiveThemeId = "";
    },
    async DisableThemePack() {
      mockActiveThemeId = "";
    },
    async RestoreGraphiteAppearance() {
      mockBaseStyle = "graphite";
      mockActiveThemeId = "";
    },
    async SaveThemePack(input: import("./themePack").ThemeSaveInput) {
      const pack: import("./themePack").ThemePackView = {
        id: input.id,
        name: input.name,
        author: input.author,
        description: input.description,
        license: input.license,
        baseStyle: input.baseStyle,
        builtin: false,
        kind: "user",
        active: Boolean(input.activate),
        hasBackground: Boolean(
          (input.background && (input.backgroundDataUrl || input.background.image)) ||
          (input.taskBackground && (input.taskBackgroundDataUrl || input.taskBackground.image)),
        ),
        backgroundUrl: input.backgroundDataUrl || "",
        taskBackgroundUrl: input.taskBackgroundDataUrl || "",
        tokens: input.tokens || {},
        recipes: input.recipes || { density: "comfortable", corners: "soft" },
        background: input.background ?? undefined,
        taskBackground: input.taskBackground ?? undefined,
      };
      const idx = mockThemePacks.findIndex((p) => p.id === pack.id);
      if (idx >= 0) mockThemePacks[idx] = pack;
      else mockThemePacks.push(pack);
      if (input.activate) mockActiveThemeId = pack.id;
      return pack;
    },
    async DeleteThemePack(id: string) {
      mockThemePacks = mockThemePacks.filter((p) => p.id !== id || p.builtin);
      if (mockActiveThemeId === id) mockActiveThemeId = "";
    },
    async CopyThemePack(sourceID: string, newID: string, newName: string) {
      const src = mockThemePacks.find((p) => p.id === sourceID);
      if (!src) throw new Error("source theme not found");
      const pack: import("./themePack").ThemePackView = {
        ...src,
        id: newID,
        name: newName || `${src.name} Copy`,
        builtin: false,
        kind: "user",
        nameKey: undefined,
        descriptionKey: undefined,
        active: false,
      };
      mockThemePacks.push(pack);
      return pack;
    },
    async ImportThemePack(_sourcePath: string, replace: boolean) {
      if (replace) {
        return { pack: mockThemePacks[0], replaced: true };
      }
      // Simulate conflict path without re-prompting for a file on confirm.
      return { pack: mockThemePacks[0], replaced: false, needsReplace: true, pendingId: "pending-mock" };
    },
    async ExportThemePack(_id: string, _destPath: string) {
      return "";
    },
    async PickThemeBackground() {
      return "";
    },
    // The layout-style preference was removed from the UI; the binding
    // stays because the generated host contract still declares it.
    async SetDesktopLayoutStyle(_style: string) { },
    async SetDesktopZoomFactor(factor: number) {
      mockDesktopZoomFactor = Math.min(2.0, Math.max(0.5, Number.isFinite(factor) ? factor : 1.0));
    },
    async GetDesktopZoomFactor() {
      return mockDesktopZoomFactor;
    },
    async RestartApplication() {
      // no-op in mock
    },
    async ReportDesktopWebViewReady() {
      // no-op in mock
    },
    async GetDesktopShellStatus() {
      return { trayState: "ready", backgroundCloseAvailable: true } as DesktopShellStatusView;
    },
    async SetAgentParams(temperature: number, systemPrompt: string) {
      settings.agent = { ...settings.agent, temperature, systemPrompt };
    },
    async SetCompactRatio(ratio: number) {
      if (!Number.isFinite(ratio)
        || ratio < COMPACT_RATIO_MIN_PERCENT / 100
        || ratio > COMPACT_RATIO_MAX_PERCENT / 100) {
        throw new Error(`compact ratio must be between ${COMPACT_RATIO_MIN_PERCENT / 100} and ${COMPACT_RATIO_MAX_PERCENT / 100}`);
      }
      settings.agent = { ...settings.agent, compactRatio: ratio };
    },
    async SetReasoningLanguage(lang: string) {
      const normalized = lang === "zh" || lang === "en" ? lang : "auto";
      settings.agent = { ...settings.agent, reasoningLanguage: normalized };
    },
    // ── Heartbeat mock ──
    async HeartbeatListTasks() { return mockHeartbeatTasks; },
    async HeartbeatReloadTasks() { return mockHeartbeatTasks; },
    async HeartbeatSaveTasks(tasks: unknown) { mockHeartbeatTasks = Array.isArray(tasks) ? tasks : []; },
    async HeartbeatReloadConfig() { return { revision: mockHeartbeatRevision, etag: `mock-${mockHeartbeatRevision}`, tasks: mockHeartbeatTasks }; },
    async HeartbeatSaveConfig(update: unknown) {
      const tasks = (update as { tasks?: unknown[] } | null)?.tasks;
      mockHeartbeatTasks = Array.isArray(tasks) ? tasks : [];
      mockHeartbeatRevision += 1;
      return { revision: mockHeartbeatRevision, etag: `mock-${mockHeartbeatRevision}`, tasks: mockHeartbeatTasks };
    },
    async HeartbeatTriggerNow(_id: string) { },
    async HeartbeatGenerateID() { return "mock-" + Date.now().toString(36); },
    ...makeMockTaskCatalogBindings(),
    async OpenTaskSessionForTab() { return { schema_version: 1, command: "open_session", task_id: "", accepted: false, idempotent: false, error: { code: "mock", message: "not available in browser mock" } }; },
    async SetTrayLocale(_locale: "en" | "zh") { },
    async Version() {
      return "v1.0.0 (browser dev)";
    },
    async CheckUpdate(channel: string) {
      void channel;
      // Keep the default browser preview focused on the primary product surface.
      // Updater methods remain mocked for explicit updater-flow tests.
      return {
        available: false,
        current: "v1.0.0",
        latest: "v1.0.0",
        notes: "",
        channel: "stable",
        canSelfUpdate: false,
        manualOnly: true,
        installMode: "manual",
        manualReason: "browser preview",
        downloaded: false,
        downloadUrl: "",
        assetSize: 0,
      };
    },
    async ApplyUpdateRequest(channel: string, expectedVersion: string, requestId: string) {
      void channel;
      const selectedChannel = "stable";
      const total = 12_345_678;
      for (let r = 0; r <= total; r += 1_800_000) {
        emitUpdater({ requestId, version: expectedVersion, channel: selectedChannel, phase: "downloading", received: Math.min(r, total), total });
        await delay(120);
      }
      emitUpdater({ requestId, version: expectedVersion, channel: selectedChannel, phase: "verifying", received: total, total });
      await delay(300);
      emitUpdater({ requestId, version: expectedVersion, channel: selectedChannel, phase: "installing", received: total, total });
      await delay(300);
      emitUpdater({ requestId, version: expectedVersion, channel: selectedChannel, phase: "relaunching", received: 0, total: 0 });
    },
    async AbandonPendingUpdate() { },
    async OpenDownloadPage() {
      if (typeof window !== "undefined") {
        window.open("https://github.com/SivanCola/deepzora/releases", "_blank", "noopener");
      }
    },
    async OpenUserConfigPath() { },
    async ReloadUserConfig() {
      return { configWarnings: [], configWarningsRevision: 0, configPath: "" };
    },
    // Dev seam: match the backend's provider-agnostic onboarding predicate.
    async NeedsOnboarding() {
      return !settings.providers.some((p) => p.models.length > 0 && providerIsConfigured(p));
    },
    async ConnectKey(apiKey: string) {
      if (!apiKey.trim()) throw new Error("key is required");
      // Match the production onboarding path: saving a DeepSeek key also
      // restores the current official provider template instead of merely
      // marking a possibly stale legacy entry as configured.
      await this.AddOfficialProviderAccess("deepseek", apiKey);
      await delay(300);
      return "";
    },
    async ReportCrash() { await delay(300); },
    async RecordUIPerf() { },
  } satisfies Partial<AppBindings> & ThisType<AppBindings>;
}
