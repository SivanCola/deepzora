// Run: tsx src/__tests__/model-switcher-refresh.test.tsx

import { JSDOM } from "jsdom";
import React, { act } from "react";
import { ModelSwitcher, normalizeModelInfo } from "../components/ModelSwitcher";
import { LocaleProvider } from "../lib/i18n";
import type { ModelInfo } from "../lib/types";
import { installDesktopHostStub } from "./desktopHostStub";
import providerCatalog from "../lib/providerCatalog.generated.json";
import { providerBrandIcons } from "../lib/providerBrandIcons";
import { providerBrandID } from "../lib/providerBrand";
import { access } from "node:fs/promises";

class TestResizeObserver {
  observe() {}
  disconnect() {}
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

const dom = new JSDOM("<!doctype html><html><body><div id=\"root\"></div></body></html>", {
  pretendToBeVisual: true,
  url: "http://localhost/",
});
dom.window.localStorage.clear();
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
globalThis.window = dom.window as unknown as Window & typeof globalThis;
globalThis.document = dom.window.document;
globalThis.localStorage = dom.window.localStorage;
globalThis.Event = dom.window.Event;
globalThis.MouseEvent = dom.window.MouseEvent;
globalThis.HTMLElement = dom.window.HTMLElement;
globalThis.HTMLInputElement = dom.window.HTMLInputElement;
globalThis.Node = dom.window.Node;
globalThis.ResizeObserver = TestResizeObserver as unknown as typeof ResizeObserver;
globalThis.requestAnimationFrame = dom.window.requestAnimationFrame.bind(dom.window);
globalThis.cancelAnimationFrame = dom.window.cancelAnimationFrame.bind(dom.window);
// JSDOM has no layout. Keep the actual popover's anchor and menu measurable so
// its invalid-anchor guard does not dismiss the menu after eight animation frames.
const originalGetBoundingClientRect = dom.window.HTMLElement.prototype.getBoundingClientRect;
dom.window.HTMLElement.prototype.getBoundingClientRect = function () {
  if (this.classList.contains("modelsw__trigger")) return new dom.window.DOMRect(100, 600, 200, 32);
  if (this.classList.contains("modelsw__menu")) return new dom.window.DOMRect(100, 100, 480, 400);
  return originalGetBoundingClientRect.call(this);
};
Object.defineProperty(dom.window.HTMLElement.prototype, "attachEvent", { configurable: true, value: () => {} });
Object.defineProperty(dom.window.HTMLElement.prototype, "detachEvent", { configurable: true, value: () => {} });
Object.defineProperty(window, "matchMedia", {
  configurable: true,
  value: () => ({
    matches: true,
    media: "(prefers-reduced-motion: reduce)",
    onchange: null,
    addEventListener() {},
    removeEventListener() {},
    addListener() {},
    removeListener() {},
    dispatchEvent: () => false,
  }),
});
const { createRoot } = await import("react-dom/client");

const stale = deferred<ModelInfo[]>();
const fresh = deferred<ModelInfo[]>();
let calls = 0;
const picked: string[] = [];
const pickGates: Array<ReturnType<typeof deferred<boolean>>> = [];
let catalogLoader: (() => Promise<ModelInfo[]>) | undefined;
const normalizedNullMetadata = normalizeModelInfo({
  ref: "provider-a/model-a",
  provider: null,
  model: null,
  current: true,
} as unknown as ModelInfo);
if (normalizedNullMetadata.provider !== "" || normalizedNullMetadata.model !== "") {
  throw new Error(`null model metadata was not normalized: ${JSON.stringify(normalizedNullMetadata)}`);
}
let currentCatalog: ModelInfo[] = [
  { ref: "glm-cn/glm-5.2", provider: "glm-cn", model: "glm-5.2", current: true },
];
installDesktopHostStub(({
  main: {
    App: {
      ModelsForTab: async () => {
        calls += 1;
        if (calls === 1) return stale.promise;
        if (calls === 2) return fresh.promise;
        if (catalogLoader) return catalogLoader();
        return currentCatalog;
      },
    },
  },
}).main.App);

const root = createRoot(document.getElementById("root")!);
const renderSwitcher = (label: string, tabId: string, ready = true, sessionKey?: string, disabled = false, dismissSignal?: number) => (
  <LocaleProvider>
    <ModelSwitcher
      label={label}
      tabId={tabId}
      ready={ready}
      sessionKey={sessionKey}
      disabled={disabled}
      dismissSignal={dismissSignal}
      onPick={(ref) => {
        picked.push(ref);
        return pickGates.shift()?.promise ?? Promise.resolve(true);
      }}
    />
  </LocaleProvider>
);
await act(async () => {
  root.render(renderSwitcher("deepseek-v4-flash", "tab-a"));
});

await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  fresh.resolve([{ ref: "glm-cn/glm-5.2", provider: "glm-cn", model: "glm-5.2", current: true }]);
  await fresh.promise;
});
await act(async () => {
  stale.resolve([{ ref: "deepseek/deepseek-v4-flash", provider: "deepseek", model: "deepseek-v4-flash", current: true }]);
  await stale.promise;
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});

const options = Array.from(document.querySelectorAll<HTMLElement>("[role='option']")).map((item) => item.textContent?.trim());
if (options.length !== 1 || !options[0]?.includes("glm-5.2") || !options[0]?.includes("glm-cn")) {
  throw new Error(`model catalog did not keep the fresh result: ${JSON.stringify(options)}`);
}
if (calls < 3) throw new Error(`expected mount, settings refresh, and open loads; got ${calls}`);

await act(async () => {
  (document.querySelector("[role='option'][aria-selected='true']") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
if (picked.length !== 0) throw new Error(`current model should be a no-op, picked ${JSON.stringify(picked)}`);
if ((document.querySelector(".modelsw__trigger") as HTMLButtonElement).getAttribute("aria-expanded") !== "false") {
  throw new Error("current-model no-op did not close the menu");
}

currentCatalog = [
  { ref: "glm-cn/glm-5.2", provider: "glm-cn", model: "glm-5.2", current: true },
  { ref: "deepseek/deepseek-v4-flash", provider: "deepseek", model: "deepseek-v4-flash", current: false },
];
const pendingPickGate = deferred<boolean>();
pickGates.push(pendingPickGate, pendingPickGate);
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const next = Array.from(document.querySelectorAll<HTMLButtonElement>("[role='option']"))
  .find((option) => option.textContent?.includes("deepseek-v4-flash"));
if (!next) throw new Error("pending-switch model option did not load");
await act(async () => {
  next.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
if (picked[0] !== "deepseek/deepseek-v4-flash") {
  throw new Error(`non-current model was not selected: ${JSON.stringify(picked)}`);
}

// The backend catalog may still identify the outgoing GLM model as current
// while the first switch is pending. Selecting it now must enqueue a rollback.
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const rollback = document.querySelector<HTMLButtonElement>("[role='option'][aria-selected='true']");
if (!rollback) throw new Error("pending-switch rollback option did not load");
await act(async () => {
  rollback.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
if (picked[1] !== "glm-cn/glm-5.2") {
  throw new Error(`pending current-model rollback was swallowed: ${JSON.stringify(picked)}`);
}

// Pending work belongs to tab A. Reusing the mounted switcher for tab B must
// not turn B's settled current model into another rollback request.
currentCatalog = [
  { ref: "provider-b/model-b", provider: "provider-b", model: "model-b", current: true },
];
await act(async () => {
  root.render(renderSwitcher("model-b", "tab-b"));
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const tabBCurrent = document.querySelector<HTMLButtonElement>("[role='option'][aria-selected='true']");
if (!tabBCurrent) throw new Error("tab B current model did not load");
await act(async () => {
  tabBCurrent.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
if (picked.length !== 2) {
  throw new Error(`tab A pending picks leaked into tab B: ${JSON.stringify(picked)}`);
}

await act(async () => {
  pendingPickGate.resolve(true);
  await pendingPickGate.promise;
});

// A failed latest pick must immediately roll back its optimistic selection,
// then reconcile from the authoritative backend catalog. Retrying the same
// target before that catalog request completes must remain possible.
currentCatalog = [
  { ref: "provider-a/model-a", provider: "provider-a", model: "model-a", current: true },
  { ref: "provider-b/model-b", provider: "provider-b", model: "model-b", current: false },
];
await act(async () => {
  root.render(renderSwitcher("model-a", "tab-c"));
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const failedTarget = Array.from(document.querySelectorAll<HTMLButtonElement>("[role='option']"))
  .find((option) => option.textContent?.includes("model-b"));
if (!failedTarget) throw new Error("failed-switch target did not load");
const failedPickGate = deferred<boolean>();
pickGates.push(failedPickGate);
const catalogReloadGate = deferred<ModelInfo[]>();
catalogLoader = () => catalogReloadGate.promise;
await act(async () => {
  failedTarget.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
failedPickGate.resolve(false);
await act(async () => {
  await failedPickGate.promise;
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const rolledBackCurrent = document.querySelector<HTMLButtonElement>("[role='option'][aria-selected='true']");
if (!rolledBackCurrent?.textContent?.includes("model-a")) {
  throw new Error(`failed pick did not immediately roll back: ${rolledBackCurrent?.textContent ?? "missing"}`);
}
const retryTarget = Array.from(document.querySelectorAll<HTMLButtonElement>("[role='option']"))
  .find((option) => option.textContent?.includes("model-b"));
if (!retryTarget) throw new Error("failed-switch target was not available for immediate retry");
const retryPickGate = deferred<boolean>();
pickGates.push(retryPickGate);
await act(async () => {
  retryTarget.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
if (picked.filter((ref) => ref === "provider-b/model-b").length !== 2) {
  throw new Error(`failed target could not be retried: ${JSON.stringify(picked)}`);
}

// The failed attempt's catalog request describes the pre-retry backend state.
// Its late completion must not overwrite the newer optimistic retry.
catalogReloadGate.resolve(currentCatalog);
await act(async () => {
  await catalogReloadGate.promise;
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const retryTriggerLabel = (document.querySelector(".modelsw__trigger") as HTMLButtonElement)
  .getAttribute("aria-label") ?? "";
if (!retryTriggerLabel.includes("provider-b")) {
  throw new Error(`stale failure reconciliation overwrote the retry: ${retryTriggerLabel}`);
}
retryPickGate.resolve(true);
await act(async () => {
  await retryPickGate.promise;
  await new Promise((resolve) => setTimeout(resolve, 0));
});
catalogLoader = undefined;

// An older superseded failure also must not roll back a newer pending pick.
currentCatalog = [
  { ref: "provider-a/model-a", provider: "provider-a", model: "model-a", current: true },
  { ref: "provider-b/model-b", provider: "provider-b", model: "model-b", current: false },
  { ref: "provider-c/model-c", provider: "provider-c", model: "model-c", current: false },
];
await act(async () => {
  root.render(renderSwitcher("model-a", "tab-d"));
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const olderTarget = Array.from(document.querySelectorAll<HTMLButtonElement>("[role='option']"))
  .find((option) => option.textContent?.includes("model-b"));
if (!olderTarget) throw new Error("older switch target did not load");
const olderPickGate = deferred<boolean>();
pickGates.push(olderPickGate);
await act(async () => {
  olderTarget.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const newerTarget = Array.from(document.querySelectorAll<HTMLButtonElement>("[role='option']"))
  .find((option) => option.textContent?.includes("model-c"));
if (!newerTarget) throw new Error("newer switch target did not load");
const newerPickGate = deferred<boolean>();
pickGates.push(newerPickGate);
await act(async () => {
  newerTarget.click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
olderPickGate.resolve(false);
await act(async () => {
  await olderPickGate.promise;
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const newerTriggerLabel = (document.querySelector(".modelsw__trigger") as HTMLButtonElement)
  .getAttribute("aria-label") ?? "";
if (!newerTriggerLabel.includes("provider-c")) {
  throw new Error(`superseded failure rolled back the newer pick: ${newerTriggerLabel}`);
}
newerPickGate.resolve(true);
await act(async () => {
  await newerPickGate.promise;
});

// Legacy or malformed settings can surface null display metadata despite the
// bridge contract. Catalog loading must normalize it before grouping/search.
currentCatalog = [
  { ref: "provider-a/model-a", provider: null, model: null, current: true } as unknown as ModelInfo,
  { ref: "provider-b/model-b", provider: "provider-b", model: "model-b", current: false },
];
await act(async () => {
  root.render(renderSwitcher("model-a", "tab-null-metadata"));
  await new Promise((resolve) => setTimeout(resolve, 0));
});
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise((resolve) => setTimeout(resolve, 0));
});
const nullSafeOptions = Array.from(document.querySelectorAll<HTMLElement>("[role='option']"));
if (nullSafeOptions.length !== 2) {
  throw new Error(`null model metadata prevented catalog rendering: ${nullSafeOptions.length}`);
}

// Connection order and duplicate model IDs must survive selection and renaming.
currentCatalog = [
  { ref: "z/shared", provider: "z", displayName: "First connection", model: "shared", current: false },
  { ref: "a/shared", provider: "a", displayName: "Second connection", model: "shared", current: true },
];
await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  await new Promise(resolve => setTimeout(resolve, 0));
});
const connectionLabels = Array.from(document.querySelectorAll(".modelsw__meta"), el => el.textContent);
if (connectionLabels.join("|") !== "First connection|Second connection · Current model") {
  throw new Error(`connection labels or catalog order differ: ${connectionLabels}`);
}
if (document.querySelectorAll("[role='option']").length !== 2) {
  throw new Error("same model ID in separate connections was merged");
}

// Favorites are keyed by the full provider/model ref, remain in the open menu,
// and can be used as a rail filter without switching the active model.
const firstFavorite = document.querySelector<HTMLButtonElement>(".modelsw__favorite");
if (!firstFavorite) throw new Error("favorite control was not rendered");
const pickedBeforeFavorite = picked.length;
await act(async () => { firstFavorite.click(); });
if (picked.length !== pickedBeforeFavorite) throw new Error("favorite action triggered a model switch");
if (localStorage.getItem("deepzora-model-favorites-v1") !== JSON.stringify(["z/shared"])) {
  throw new Error(`favorite ref was not persisted: ${localStorage.getItem("deepzora-model-favorites-v1")}`);
}
const favoriteFilter = document.querySelector<HTMLButtonElement>('.modelsw__rail-item[aria-label="Favorites"]');
if (!favoriteFilter) throw new Error("favorites rail filter was not rendered");
await act(async () => { favoriteFilter.click(); });
const favoriteOptions = Array.from(document.querySelectorAll<HTMLElement>("[role='option']"));
if (favoriteOptions.length !== 1 || !favoriteOptions[0]?.textContent?.includes("First connection")) {
  throw new Error(`favorites filter did not isolate the saved connection: ${favoriteOptions.map(el => el.textContent)}`);
}
const allFilter = document.querySelector<HTMLButtonElement>('.modelsw__rail-item[aria-label="All models"]');
await act(async () => { allFilter?.click(); });

// Search is catalog-wide even when the user was browsing one provider. The
// top-level field moves back to All models before applying its keyword.
currentCatalog = [
  { ref: "deepseek/deepseek-v4-flash", provider: "deepseek", displayName: "DeepSeek Official", model: "deepseek-v4-flash", current: true },
  { ref: "moonshot/kimi-k2", provider: "moonshot", displayName: "Moonshot", model: "kimi-k2", current: false },
];
await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  await new Promise(resolve => setTimeout(resolve, 0));
});
const deepseekFilter = document.querySelector<HTMLButtonElement>('.modelsw__rail-item[aria-label="DeepSeek Official"]');
if (!deepseekFilter) throw new Error("DeepSeek provider filter was not rendered");
await act(async () => { deepseekFilter.click(); });
if (document.querySelectorAll("[role='option']").length !== 1) {
  throw new Error("provider browsing did not narrow the model catalog");
}
const catalogSearch = document.querySelector<HTMLInputElement>(".modelsw__search-input");
if (!catalogSearch) throw new Error("catalog search input was not rendered");
await act(async () => {
  Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(catalogSearch, "kimi");
  catalogSearch.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
  await new Promise(resolve => setTimeout(resolve, 0));
});
const globalSearchOptions = Array.from(document.querySelectorAll<HTMLElement>("[role='option']"));
if (globalSearchOptions.length !== 1 || !globalSearchOptions[0]?.textContent?.includes("kimi-k2")) {
  throw new Error(`provider filter constrained global search: ${globalSearchOptions.map(item => item.textContent)}`);
}
if (allFilter?.getAttribute("aria-pressed") !== "true") {
  throw new Error("global search did not activate the All models rail state");
}

currentCatalog = [
  { ref: "z/shared", provider: "z", displayName: "First connection", model: "shared", current: false },
  { ref: "a/shared", provider: "a", displayName: "Second connection", model: "shared", current: true },
];
await act(async () => {
  Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(catalogSearch, "");
  catalogSearch.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  await new Promise(resolve => setTimeout(resolve, 0));
});

// Cold restoration can finish after the initial catalog read while retaining
// the same tab and model label. Readiness and session identity must refresh
// the connection without requiring the user to open the menu.
await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  currentCatalog = currentCatalog.map(m => ({ ...m, current: m.provider === "z" }));
  root.render(renderSwitcher("shared", "tab-restored", false, "session-one"));
});
await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
const restoredLabel = () => document.querySelector(".modelsw__trigger")?.getAttribute("aria-label") ?? "";
if (!restoredLabel().includes("First connection")) throw new Error("cold catalog fixture did not load");
await act(async () => {
  currentCatalog = currentCatalog.map(m => ({ ...m, current: m.provider === "a" }));
  root.render(renderSwitcher("shared", "tab-restored", true, "session-one"));
});
await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
if (!restoredLabel().includes("Second connection")) throw new Error("ready session retained the startup connection label");
await act(async () => {
  currentCatalog = currentCatalog.map(m => ({ ...m, current: m.provider === "z" }));
  root.render(renderSwitcher("shared", "tab-restored", true, "session-two"));
});
await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
if (!restoredLabel().includes("First connection")) throw new Error("resumed session retained another session's connection label");

await act(async () => {
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise(resolve => setTimeout(resolve, 0));
});
if (!document.querySelector(".modelsw__menu")) throw new Error("model menu did not open before suspension");
await act(async () => { root.render(renderSwitcher("shared", "tab-restored", true, "session-two", true, 1)); });
await act(async () => { root.render(renderSwitcher("shared", "tab-restored", true, "session-two", false, 1)); });
if (document.querySelector(".modelsw__menu")) throw new Error("suspended model menu reopened after recovery");

currentCatalog = [{ ref: "magpie-fixture/opencode-go/deepseek-v4-pro", provider: "magpie-fixture", displayName: "Magpie", model: "opencode-go/deepseek-v4-pro", modelDisplayName: "DeepSeek V4 Pro (New) · OpenCode Go", current: false }];
await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  await new Promise(resolve => setTimeout(resolve, 0));
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise(resolve => setTimeout(resolve, 0));
});
const magpieLabel = document.querySelector(".modelsw__model");
if (magpieLabel?.textContent !== "DeepSeek V4 Pro (New) · OpenCode Go" || magpieLabel.getAttribute("title") !== "opencode-go/deepseek-v4-pro") throw new Error("gateway label lost or routing ID changed");
if (document.querySelector(".modelsw__meta")?.textContent !== "opencode-go/deepseek-v4-pro · Magpie") throw new Error("friendly model name hid the routing ID or connection");
for (const selector of ['.modelsw__rail-item[aria-label="Magpie"]', '[role="option"]']) {
  if (!document.querySelector(`${selector} .modelsw__provider-icon`)?.getAttribute("style")?.includes("magpie.svg")) {
    throw new Error(`Magpie official icon missing from ${selector}`);
  }
}
const magpieSearch = document.querySelector<HTMLInputElement>(".modelsw__search-input")!;
await act(async () => {
  Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(magpieSearch, "OpenCode Go");
  magpieSearch.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
});
if (document.querySelectorAll("[role='option']").length !== 1) throw new Error("friendly gateway labels are not searchable");
for (const query of ["opencode-go/deepseek-v4-pro", "Magpie"]) {
  await act(async () => {
    Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(magpieSearch, query);
    magpieSearch.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
  });
  if (document.querySelectorAll("[role='option']").length !== 1) throw new Error(`model ID or connection search failed: ${query}`);
}
await act(async () => {
  (document.querySelector("[role='option']") as HTMLButtonElement).click();
  await new Promise(resolve => setTimeout(resolve, 0));
});
if (picked.at(-1) !== "magpie-fixture/opencode-go/deepseek-v4-pro") throw new Error("picker sent a display label instead of the stable routing ref");
if (document.querySelector(".modelsw__label")?.textContent !== "DeepSeek V4 Pro (New) · OpenCode Go") throw new Error("selected model trigger lost its friendly name");
if (!document.querySelector(".modelsw__trigger")?.getAttribute("aria-label")?.includes("opencode-go/deepseek-v4-pro")) throw new Error("selected model tooltip hid the routing ID");

// Verify the upstream rail independently from the connection tabs. Two
// connections can advertise the same route and still need different picks.
currentCatalog = ["magpie-agent", "magpie-manual", "openrouter"].map(provider => ({
  provider, model: "ollama-cloud/vendor/glm:5.3", ref: provider + "/ollama-cloud/vendor/glm:5.3",
  displayName: provider === "openrouter" ? "OpenRouter" : "Magpie", current: false,
}));
currentCatalog.push({ provider: "magpie-agent", model: "codex/other", ref: "magpie-agent/codex/other", displayName: "Magpie", current: false });
await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
});
const ollamaRail = document.querySelector<HTMLButtonElement>('.modelsw__rail-item[aria-label="Ollama Cloud · Magpie"]');
if (!ollamaRail?.querySelector(".modelsw__provider-icon")?.getAttribute("style")?.includes("ollama.svg")) throw new Error("missing Ollama upstream filter or icon");
await act(async () => ollamaRail.click());
const sourceGroups = [...document.querySelectorAll<HTMLElement>('.modelsw__catalog [role="group"]')];
if (sourceGroups.length !== 2 || !sourceGroups.every(g => g.querySelectorAll('[role="option"]').length === 1)
  || !sourceGroups[1].getAttribute("aria-label")?.includes("magpie-manual")) throw new Error("upstream filter mixed unrelated routes or collapsed distinct connections");
await act(async () => sourceGroups[1].querySelector<HTMLButtonElement>('[role="option"]')!.click());
if (picked.at(-1) !== "magpie-manual/ollama-cloud/vendor/glm:5.3") throw new Error("upstream filter changed the picked route");

// Brand metadata survives renamed connections and takes precedence over vendor
// names. Legacy catalogs still recognize Magpie aliases and exact display names.
const brands = [
  { provider: "openai-work", displayName: "Local gateway", brandId: "magpie", icon: "magpie" },
  { provider: "connection-42", displayName: "  mAgPiE  ", icon: "magpie" },
  { provider: "MAGPIE_2", displayName: "Backup gateway", icon: "magpie" },
  { provider: "magpie", displayName: "Magpie preset", icon: "magpie" },
  { provider: "magpie-custom", displayName: "Another preset", brandId: "deepseek", icon: "deepseek" },
  { provider: "magpiex", displayName: "Unknown gateway", icon: "" },
  { provider: "openai-proxy", displayName: "Missing icon", brandId: "unbundled-brand", icon: "" },
];
currentCatalog = brands.map(({ provider, displayName, brandId }) => ({
  ref: `${provider}/model`, provider, displayName, brandId, model: "model", current: false,
}));
await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  await new Promise(resolve => setTimeout(resolve, 0));
  (document.querySelector(".modelsw__trigger") as HTMLButtonElement).click();
  await new Promise(resolve => setTimeout(resolve, 0));
});
for (const [index, fixture] of brands.entries()) {
  const rail = document.querySelector(`.modelsw__rail-item[aria-label="${fixture.displayName.trim()}"]`)!;
  const row = document.querySelectorAll('[role="option"]')[index];
  for (const element of [rail, row]) {
    const icon = element.querySelector(".modelsw__provider-icon");
    if (fixture.icon) {
      if (!icon?.getAttribute("style")?.includes(`${fixture.icon}.svg`) || element.querySelector(".modelsw__provider-monogram")) {
        throw new Error(`wrong brand icon for ${fixture.provider}`);
      }
    } else if (icon || !element.querySelector(".modelsw__provider-monogram")) {
      throw new Error(`unknown connection ${fixture.provider} lost its monogram fallback`);
    }
  }
  await act(async () => (rail as HTMLButtonElement).click());
  if (document.querySelectorAll('[role="option"]').length !== 1 || !document.querySelector('.modelsw__meta')?.textContent?.includes(fixture.displayName.trim())) {
    throw new Error(`brand matching changed provider filtering for ${fixture.provider}`);
  }
  await act(async () => (document.querySelectorAll<HTMLButtonElement>('.modelsw__rail-item')[1]).click());
}

// Audit every preset route in both surfaces, with old and new host payloads.
// In particular, protocol suffixes must not turn third-party brands into
// OpenAI/Anthropic, including brands that have no bundled icon yet.
const presetBrands = Object.entries(providerCatalog.catalogs).flatMap(([id, catalog], index) => [
  { provider: id, displayName: `Legacy ${id}`, expectedBrand: catalog.brandId },
  { provider: `${id}_2`, displayName: `Alias ${id}`, expectedBrand: catalog.brandId },
  { provider: `renamed-${index}-openai-anthropic`, displayName: `Renamed ${id}`, brandId: catalog.brandId, expectedBrand: catalog.brandId },
  { provider: `legacy-renamed-${index}`, displayName: catalog.brandLabel, expectedBrand: catalog.brandId },
]);
currentCatalog = presetBrands.map(({ expectedBrand: _expectedBrand, ...fixture }) => ({
  ...fixture, ref: `${fixture.provider}/model`, model: "model", current: false,
}));
await act(async () => {
  window.dispatchEvent(new Event("deepzora:model-catalog-changed"));
  // Exercise more frames than the popover's initial measurement retry budget.
  for (let frame = 0; frame < 12; frame++) {
    await new Promise<void>(resolve => window.requestAnimationFrame(() => resolve()));
  }
});
const presetRail = document.querySelectorAll('.modelsw__rail-item');
const presetRows = document.querySelectorAll('[role="option"]');
if (presetRail.length !== presetBrands.length + 2 || presetRows.length !== presetBrands.length) throw new Error("preset icon audit did not render all connections");
for (const [index, fixture] of presetBrands.entries()) {
  if (providerBrandID(fixture.provider, fixture.displayName, fixture.brandId) !== fixture.expectedBrand) {
    throw new Error(`incorrect brand identity for ${fixture.provider}`);
  }
  for (const element of [presetRail[index + 2], presetRows[index]]) {
    const icon = element.querySelector('.modelsw__provider-icon');
    const monogram = element.querySelector('.modelsw__provider-monogram');
    if (providerBrandIcons.has(fixture.expectedBrand)) {
      if (!icon?.getAttribute('style')?.includes(`/${fixture.expectedBrand}.svg`) || monogram) throw new Error(`incorrect preset icon for ${fixture.provider}`);
    } else if (icon || !monogram) {
      throw new Error(`unbundled brand ${fixture.expectedBrand} borrowed another vendor's icon`);
    }
  }
}
await Promise.all([...providerBrandIcons].map(id => access(new URL(`../../public/provider-icons/${id}.svg`, import.meta.url))));

// Catalogs belong to the selected surface. Neither a delayed response nor a
// failed pick in an old session may replace the new session's model name.
const delayedCatalog = deferred<ModelInfo[]>();
catalogLoader = () => delayedCatalog.promise;
await act(async () => root.render(renderSwitcher("org/new-model", "new-tab", false, "new-session")));
const modelText = () => document.querySelector(".modelsw__label")?.textContent;
if (modelText() !== "org/new-model") throw new Error("new tab displayed the outgoing session's catalog while loading");
await act(async () => {
  delayedCatalog.resolve([{ ref: "connection/org/new-model", provider: "connection", model: "org/new-model", current: true }]);
  await delayedCatalog.promise;
});
await act(async () => root.render(renderSwitcher("connection/org/new-model", "new-tab", false, "new-session")));
if (modelText() !== "org/new-model") throw new Error("a model without a friendly name exposed its connection ref");
await act(async () => root.render(renderSwitcher("org/new-model", "new-tab", true, "new-session")));
if (modelText() !== "org/new-model") throw new Error("runtime readiness changed the displayed model name");
await act(async () => root.render(renderSwitcher("org/new-model + planner custom", "new-tab", true, "new-session")));
if (modelText() !== "org/new-model + planner custom") throw new Error("catalog fallback hid the composite planner label");

const replacedCatalog = deferred<ModelInfo[]>();
catalogLoader = () => replacedCatalog.promise;
await act(async () => root.render(renderSwitcher("org/rebound-model", "new-tab", false, "rebound-session")));
if (modelText() !== "org/rebound-model") throw new Error("rebinding a tab displayed another session's catalog");
const latestCatalog = deferred<ModelInfo[]>();
catalogLoader = () => latestCatalog.promise;
await act(async () => root.render(renderSwitcher("org/latest-model", "new-tab", false, "latest-session")));
await act(async () => {
  replacedCatalog.resolve([{ ref: "old/org/rebound-model", provider: "old", model: "org/rebound-model", current: true }]);
  await replacedCatalog.promise;
});
if (modelText() !== "org/latest-model") throw new Error("late catalog replaced a rebound session's model label");
await act(async () => {
  latestCatalog.resolve([{ ref: "latest/org/latest-model", provider: "latest", model: "org/latest-model", current: true }]);
  await latestCatalog.promise;
});

// A composer submit can move focus immediately after the portal is shown.
// Opening the menu must not schedule a second focus that steals that Enter.
const modelTrigger = document.querySelector<HTMLButtonElement>(".modelsw__trigger")!;
const composer = document.createElement("textarea");
document.body.append(composer);
const scheduleFrame = window.requestAnimationFrame;
const frames: FrameRequestCallback[] = [];
window.requestAnimationFrame = callback => frames.push(callback);
try {
  await act(async () => {
    modelTrigger.focus();
    modelTrigger.click();
  });
  const searchInput = document.querySelector<HTMLInputElement>(".modelsw__search-input");
  if (!searchInput || document.activeElement !== searchInput) throw new Error("model search must focus on first visible placement");
  composer.focus();
  await act(async () => {
    for (const callback of frames.splice(0)) callback(performance.now());
  });
  if (document.querySelector(":focus") !== composer) throw new Error("late model menu focus stole composer input");
} finally {
  window.requestAnimationFrame = scheduleFrame;
  composer.remove();
}

await act(async () => root.unmount());
console.log(`model switcher refresh: PASS (${Object.keys(providerCatalog.catalogs).length} presets, ${presetBrands.length} brand cases in rail and list)`);
