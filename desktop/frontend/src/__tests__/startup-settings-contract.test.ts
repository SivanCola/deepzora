// Run: tsx src/__tests__/startup-settings-contract.test.ts

import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import {
  ONBOARDING_DISMISSED_STORAGE_KEY,
  dismissOnboarding,
  onboardingWasDismissed,
  shouldOpenOnboarding,
} from "../lib/onboarding";

let passed = 0;
let failed = 0;

function ok(cond: boolean, label: string) {
  if (cond) {
    process.stdout.write(`  PASS  ${label}\n`);
    passed += 1;
  } else {
    process.stdout.write(`  FAIL  ${label}\n`);
    failed += 1;
  }
}

const here = dirname(fileURLToPath(import.meta.url));
const paletteSource = readFileSync(resolve(here, "../app-runtime/usePaletteCommands.tsx"), "utf8");
const bridgeSource = readFileSync(resolve(here, "../lib/bridgeBindings.ts"), "utf8");
const previewSettings = readFileSync(resolve(here, "../lib/mockBrowserSettings.ts"), "utf8");
const previewDefaults = readFileSync(resolve(here, "../lib/mockBrowserWorkspace.ts"), "utf8");
const previewCatalog = readFileSync(resolve(here, "../lib/mockPresetCatalog.ts"), "utf8");
const configWarningsSource = readFileSync(resolve(here, "../lib/useConfigLoadWarnings.ts"), "utf8");
const settingsModule = (name: string) => readFileSync(resolve(here, "../components/" + name), "utf8");
const settingsSource = settingsModule("SettingsPanel.tsx");
const generalSettings = settingsModule("GeneralSettings.tsx");
const addConnection = settingsModule("AddProviderPanel.tsx");
const connectionFlow = settingsModule("useProviderConnection.ts");
const providers = settingsModule("ProvidersSection.tsx");
const providerCards = ["ProviderAccessCard.tsx", "ProviderServiceCapabilities.tsx", "ProviderEditor.tsx", "providerSettingsValues.ts"]
  .map(settingsModule).join("\n");
const settingsNavigationSource = readFileSync(resolve(here, "../components/SettingsNavigation.tsx"), "utf8");
const stylesSource = readFileSync(resolve(here, "../styles.css"), "utf8") +
  readFileSync(resolve(here, "../components/ProviderAccessSettings.css"), "utf8") +
  readFileSync(resolve(here, "../components/SettingsPanel.css"), "utf8");
const enLocaleSource = readFileSync(resolve(here, "../locales/en.ts"), "utf8");
const zhLocaleSource = readFileSync(resolve(here, "../locales/zh.ts"), "utf8");

console.log("\nstartup settings contract");

ok(
  bridgeSource.includes("DesktopStartupSettings()"),
  "bridge exposes a lightweight desktop startup settings call",
);
ok(
  configWarningsSource.includes("revision < latestRevision.current") &&
    configWarningsSource.includes("seenKeys.current.has(key)"),
  "startup and reload barriers reject stale events while repeated session builds stay deduplicated",
);
ok(
  previewDefaults.includes('sessionExperience: "standard"'),
  "browser startup defaults include the canonical standard session experience",
);
ok(
  /initialFocus\?\.target === "model-access"[\s\S]*?initialFocus\?\.target === "model-stats"[\s\S]*?"usage"/.test(settingsSource),
  "model settings honor access and statistics focus targets while preserving usage as the default",
);
ok(
  !settingsSource.includes("modelFocusHandledRef"),
  "each fresh model focus object can re-target the same subtab again",
);
ok(
  /setSettingsFocus\(\(current\) => \(\{[\s\S]*?target: "model-stats",[\s\S]*?requestId: \(current\?\.requestId \?\? 0\) \+ 1,[\s\S]*?\}\)\)/.test(paletteSource) &&
    /initialFocus\?\.requestId/.test(settingsSource),
  "usage statistics commands derive a monotonic request id from the shared focus state",
);
ok(
  addConnection.includes("ProviderCatalogPicker") && !addConnection.includes("function providerPresetDescription"),
  "provider setup uses the brand catalog instead of the former flat preset cards",
);
ok(
  [enLocaleSource, zhLocaleSource].every(source =>
    ["settings.catalog.region", "settings.catalog.product", "settings.catalog.productCoding", "settings.providerProtocol"].every(key => source.includes(`"${key}"`))),
  "account platform, plan and API format labels exist in every locale",
);
ok(
  [enLocaleSource, zhLocaleSource].every((source) =>
    source.includes('"settings.reasoningProtocol.glm"'),
  ),
  "GLM reasoning protocol is localized in every supported locale",
);
ok(
  [enLocaleSource, zhLocaleSource].every((source) =>
    source.includes('"settings.sessionExperience"') &&
    source.includes('"settings.sessionExperienceHint"') &&
    source.includes('"settings.sessionExperience.standard"') &&
    source.includes('"settings.sessionExperience.deep"'),
  ),
  "session experience labels are localized in every supported locale",
);
ok(
  stylesSource.includes(".settings-page--general .settings-section") &&
    stylesSource.includes("grid-template-columns: minmax(260px, 1fr) max-content") &&
    stylesSource.includes(".settings-field__copy--icon") &&
    stylesSource.includes("container: settings-general / inline-size") &&
    stylesSource.includes("@container settings-general (max-width: 620px)") &&
    stylesSource.includes("@media (max-width: 980px)"),
  "General controls use the selected flat responsive section layout",
);
ok(
  settingsNavigationSource.includes('settings.searchPlaceholder') &&
    settingsNavigationSource.includes('SETTINGS_TAB_GROUPS') &&
    settingsNavigationSource.includes('settings-center__navgroup') &&
    settingsNavigationSource.includes('settingsTabIcon(id)') &&
    [enLocaleSource, zhLocaleSource].every((source) =>
      source.includes('"settings.navGroup.preferences"') &&
      source.includes('"settings.searchNoResults"'),
    ),
  "settings navigation provides searchable localized groups and visible category icons",
);
ok(
  /function settingsTabMeta[\s\S]*?case "skills":\s+return t\("settings\.tabSub\.skills"\)/.test(settingsSource) &&
    enLocaleSource.includes('"settings.tab.skills": "Agent Skills"') &&
    enLocaleSource.includes('"settings.tabSub.skills": "Reusable instructions, tools & workflows"') &&
    zhLocaleSource.includes('"settings.tab.skills": "Agent Skills"') &&
    zhLocaleSource.includes('"settings.tabSub.skills": "可复用的指令、工具与工作流"'),
  "Agent Skills navigation uses the dedicated reusable-workflow description in every supported locale",
);
ok(
  [settingsSource, generalSettings, providers, providerCards, addConnection, enLocaleSource, zhLocaleSource, stylesSource].every((source) =>
    !source.includes("settings.workProcess") &&
    !source.includes("settings-work-process"),
  ),
  "the superseded work-process-only visual group does not return",
);
ok(
  [settingsSource, generalSettings, providers, providerCards, addConnection, enLocaleSource, zhLocaleSource].every((source) =>
    !source.includes("settings.reasoningSummary"),
  ),
  "the retired standalone reasoning-summary setting does not return",
);
ok(
  generalSettings.includes('t("settings.notificationVolume")') &&
    generalSettings.includes("<NotificationVolumeSlider") &&
    [enLocaleSource, zhLocaleSource].every((source) =>
      source.includes('"settings.notificationVolume"'),
    ),
  "sound settings expose the persisted notification volume control in every locale",
);
ok(
  !/mockPreset\("deepseek-anthropic",/.test(previewCatalog),
  "browser mock hides the redundant DeepSeek Anthropic preset",
);
ok(
  /async ConnectKey\(apiKey: string\)[\s\S]*?await this\.AddOfficialProviderAccess\("deepseek", apiKey\)/.test(previewSettings),
  "browser onboarding installs the same current DeepSeek official template as production",
);
ok(
  addConnection.includes('id: "deepseek-chat"') &&
    addConnection.includes('canAdd: true, status: "available"') &&
    !addConnection.includes("keySet: Boolean(provider?.keySet)") &&
    connectionFlow.includes("addedConnections.includes(p.name)"),
  "new connections use the curated model list and their own credential state",
);
ok(
  providers.includes("const providerNames = group.providers.map((provider) => provider.name)") &&
    providers.includes('kind: "web_search_capability", names: providerNames, enabled') &&
    !providers.includes("app.SaveProvider({ ...provider, webSearch: enabled })"),
  "grouped DeepSeek profiles update server-side web search through one atomic backend call",
);
ok(
  providerCards.includes('className="provider-technical-details"') &&
    providerCards.includes('t("settings.providerCapabilities")') &&
    providerCards.includes('showModelSummary && (') &&
    providerCards.includes('hiddenModelCount={hiddenModelCount ?? 0}') &&
    !providerCards.includes('className="provider-capability-badges"') &&
    !providerCards.includes('t("settings.anthropicCompatible")') &&
    stylesSource.includes('.provider-card-block--inline') &&
    stylesSource.includes('.provider-technical-details'),
  "provider cards keep descriptions out of the action row and collapse repeated diagnostics into compact details",
);
ok(
  !providerCards.includes("return p.baseUrl;") &&
    providerCards.includes("group.providers.every(providerSupportsServerWebSearchForView)") &&
    providerCards.includes("group.providers.every((provider) => Boolean(provider.webSearch))") &&
    providerCards.includes("supported={supportsServerWebSearch}"),
  "all provider cards keep endpoint details collapsed and use backend web-search capability authority",
);
ok(
  providerCards.includes('className="btn btn--small provider-profile-row__refresh"') &&
    providerCards.includes('className="btn btn--small provider-profile-row__configure"') &&
    stylesSource.includes('"profile-refresh profile-configure"') &&
    stylesSource.includes(".provider-profile-row__refresh") &&
    stylesSource.includes(".provider-profile-row__configure"),
  "multi-profile provider actions move into stable narrow-screen grid areas",
);
ok(
  /@media \(max-width: 900px\)[\s\S]*?\.settings-section__head\s*\{[\s\S]*?flex-direction:\s*column;[\s\S]*?align-items:\s*stretch;/.test(stylesSource),
  "narrow settings section headings stretch so descriptions wrap inside the viewport",
);
ok(
  [enLocaleSource, zhLocaleSource].every((source) =>
    source.includes('"settings.upgradeRecommendedProtocol"') &&
    source.includes('"settings.providerAccess"') &&
    source.includes('"settings.providerBaseUrlLabel"') &&
    source.includes('"settings.providerApiKeyEnv"') &&
    !source.includes('"settings.anthropicCompatible"'),
  ),
  "the compact DeepSeek access and upgrade flows are localized in every supported locale",
);
ok(
  enLocaleSource.includes('"settings.serverWebSearchHint": "Searches only when needed; content is sent to the current model provider') &&
    zhLocaleSource.includes('"settings.serverWebSearchHint": "仅在需要时搜索；内容会发送给当前供应商'),
  "server web-search disclosure stays provider-neutral for compatible services",
);
ok(
  /mockPreset\("token-rhythm",\s*"Token Rhythm"/.test(previewCatalog),
  "browser mock exposes the Token Rhythm preset",
);
ok(
  /function mockProviderPresetDisplayRank\(id: string\): number \{\s*if \(id === "opencode-go-recommended"\) return -3;\s*if \(id === "deepseek-responses"\) return -2;/.test(previewCatalog),
  "browser mock keeps OpenCode Go recommended first and DeepSeek Responses next",
);

const values = new Map<string, string>();
const storage = {
  getItem: (key: string) => values.get(key) ?? null,
  setItem: (key: string, value: string) => values.set(key, value),
  removeItem: (key: string) => values.delete(key),
  clear: () => values.clear(),
  key: (index: number) => [...values.keys()][index] ?? null,
  get length() { return values.size; },
} as Storage;

ok(!onboardingWasDismissed(storage), "fresh installs have no onboarding dismissal marker");
ok(shouldOpenOnboarding(true, storage), "missing providers open the guide before dismissal");
ok(!shouldOpenOnboarding(false, storage), "configured providers never open the guide");
dismissOnboarding(storage);
ok(values.get(ONBOARDING_DISMISSED_STORAGE_KEY) === "1", "skip persists a versioned dismissal marker");
ok(!shouldOpenOnboarding(true, storage), "persisted skip prevents repeated full-screen interruption");

console.log(`\n${passed} passed, ${failed} failed`);
if (failed > 0) process.exit(1);
