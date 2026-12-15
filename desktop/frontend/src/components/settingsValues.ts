import { type LangPref, normalizeLangPref } from "../lib/i18n";
import { type NetworkView, type SettingsView, normalizeToolApprovalMode } from "../lib/types";
import { asArray } from "../lib/array";
import { normalizeProviderView, normalizeProviderPresetView } from "./providerSettingsValues";
import { normalizeThemePreference, normalizeThemeStyle } from "../lib/theme";
import { normalizeTerminalThemePreference } from "../lib/terminalTheme";
import { normalizeStatusBarItems } from "../lib/statusBarItems";
import { normalizeConversationWidth } from "../lib/conversationWidth";
import { useProviderT as useT } from "../lib/providerSettingsLocale";

export const PROXY_MODES = ["auto", "custom", "off"] as const;

export const COMPACT_RATIO_PRESETS = [
  [0.7, "settings.compactRatioPreset.70", "settings.compactRatioPresetEffect.70"],
  [0.8, "settings.compactRatioPreset.80", "settings.compactRatioPresetEffect.80"],
  [0.85, "settings.compactRatioPreset.85", "settings.compactRatioPresetEffect.85"],
] as const;

export const PROXY_TYPES = ["http", "https", "socks5", "socks5h"] as const;

export const LANGUAGE_PREFS: LangPref[] = ["", "zh", "en"];

export type ProxyMode = (typeof PROXY_MODES)[number];

export function normalizeProxyMode(mode: string): ProxyMode {
  switch (mode) {
    case "custom":
      return "custom";
    case "off":
      return "off";
    default:
      return "auto";
  }
}

export function normalizeNetworkView(network: NetworkView): NetworkView {
  return { ...network, proxyMode: normalizeProxyMode(network.proxyMode) };
}

function normalizeReasoningLanguage(lang: string | undefined): string {
  const v = String(lang ?? "").trim().toLowerCase();
  return v === "zh" || v === "en" ? v : "auto";
}

export function normalizeSettingsView(view: SettingsView | null | undefined): SettingsView | null {
  if (!view) return null;
  const permissions = view.permissions ?? { mode: "ask", allow: [], ask: [], deny: [] };
  const sandbox = view.sandbox ?? { bash: "enforce", network: false, workspaceRoot: "", allowWrite: [], effectiveWorkspaceRoot: "", effectiveWriteRoots: [], shell: "auto", effectiveShell: "" };
  const network = view.network ?? {
    proxyMode: "auto",
    proxyUrl: "",
    noProxy: "",
    proxy: { type: "socks5", server: "", port: 0, username: "", password: "" },
  };
  const agent = view.agent ?? { temperature: 0, maxSteps: 0, plannerMaxSteps: 0, maxSubagentDepth: 2, maxSubagentConcurrency: 6, maxParallelWriters: 3, systemPrompt: "", reasoningLanguage: "auto", compactRatio: 0.80 };
  agent.plannerMaxSteps = Number.isFinite(agent.plannerMaxSteps) ? Math.max(0, Math.trunc(agent.plannerMaxSteps)) : 0;
  agent.maxSteps = Number.isFinite(agent.maxSteps) ? Math.max(0, Math.trunc(agent.maxSteps)) : 0;
  agent.maxSubagentDepth = Number.isFinite(agent.maxSubagentDepth) && agent.maxSubagentDepth <= 1 ? 1 : 2;
  agent.reasoningLanguage = normalizeReasoningLanguage(agent.reasoningLanguage);
  agent.compactRatio = Number.isFinite(agent.compactRatio) && Number(agent.compactRatio) > 0 ? Number(agent.compactRatio) : 0.80;
  agent.effectiveCompactRatio = Number.isFinite(agent.effectiveCompactRatio) && Number(agent.effectiveCompactRatio) > 0
    ? Number(agent.effectiveCompactRatio)
    : agent.compactRatio;
  agent.compactRatioOverridden = Boolean(agent.compactRatioOverridden);
  return {
    ...view,
    webSearchModel: view.webSearchModel || "auto",
    webSearchModels: asArray(view.webSearchModels).filter((ref): ref is string => typeof ref === "string"),
    providers: asArray(view.providers).map(normalizeProviderView),
    officialProviders: asArray(view.officialProviders).map(normalizeProviderView),
    providerPresets: asArray(view.providerPresets).map(normalizeProviderPresetView).filter((p) => p.id),
    providerKinds: asArray(view.providerKinds),
    permissions: {
      ...permissions,
      allow: asArray(permissions.allow),
      ask: asArray(permissions.ask),
      deny: asArray(permissions.deny),
    },
    sandbox: {
      ...sandbox,
      allowWrite: asArray(sandbox.allowWrite),
      effectiveWorkspaceRoot: String(sandbox.effectiveWorkspaceRoot ?? ""),
      effectiveWriteRoots: asArray(sandbox.effectiveWriteRoots),
      effectiveShell: String(sandbox.effectiveShell ?? sandbox.shell ?? ""),
    },
    network: {
      ...network,
      proxy: network.proxy ?? { type: "socks5", server: "", port: 0, username: "", password: "" },
    },
    agent,
    defaultToolApprovalMode: normalizeToolApprovalMode(view.defaultToolApprovalMode),
    autoApproveTools: Boolean(view.autoApproveTools),
    desktopLanguage: normalizeLangPref(view.desktopLanguage),
    desktopCurrency: normalizeDesktopCurrency(view.desktopCurrency),
    desktopTheme: normalizeThemePreference(view.desktopTheme),
    desktopThemeStyle: normalizeThemeStyle(view.desktopThemeStyle),
    desktopTerminalTheme: normalizeTerminalThemePreference(view.desktopTerminalTheme),
    closeBehavior: normalizeCloseBehavior(view.closeBehavior),
    sessionExperience: view.sessionExperience === "deep" ? "deep" : "standard",
    statusBarStyle: normalizeStatusBarStyle(view.statusBarStyle),
    statusBarItems: normalizeStatusBarItems(view.statusBarItems),
    conversationWidth: normalizeConversationWidth(view.conversationWidth),
    checkUpdates: view.checkUpdates !== false,
    updaterEnabled: view.updaterEnabled === true,
    updateChannel: "stable",
  };
}

export type DesktopCurrency = "" | "CNY" | "USD";

export function normalizeDesktopCurrency(currency: string | undefined): DesktopCurrency {
  return currency === "CNY" || currency === "USD" ? currency : "";
}

type CloseBehavior = "background" | "quit";

export function normalizeCloseBehavior(mode: string | undefined): CloseBehavior {
  return mode === "quit" ? "quit" : "background";
}

type StatusBarStyle = "icon" | "text";

export function normalizeStatusBarStyle(style: string | undefined): StatusBarStyle {
  return style === "text" ? "text" : "icon";
}

export function closeBehaviorLabel(mode: CloseBehavior, t: ReturnType<typeof useT>): string {
  return mode === "quit" ? t("settings.closeBehavior.quit") : t("settings.closeBehavior.background");
}
