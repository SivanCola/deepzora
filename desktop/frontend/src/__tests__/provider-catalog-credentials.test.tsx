import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import React from "react";
import catalog from "../lib/providerCatalog.generated.json";
import { mockProviderTemplate } from "../lib/mockProviderTemplates";
import type { ModelSettingsChange, ProviderView } from "../lib/types";
import { baseSettings } from "../test-support/settingsTestFixtures";
import { selectSettingsValue } from "./settingsSelectTestUtils";
import { installDesktopHostStub } from "./desktopHostStub";

const dom = new JSDOM('<div id="root"></div>', { url: "http://localhost/", pretendToBeVisual: true });
Object.assign(globalThis, {
  window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage,
  Element: dom.window.Element, Event: dom.window.Event, Node: dom.window.Node, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true,
});
window.matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList;
const { createRoot } = await import("react-dom/client");
const { ProvidersSection } = await import("../components/SettingsPanel");
const { LocaleProvider } = await import("../lib/i18n");
const root = createRoot(document.getElementById("root")!);
const template: ProviderView = {
  ...mockProviderTemplate({ name: "deepseek-flash", kind: "openai", baseUrl: "https://api.deepseek.com/v1",
    apiKeyEnv: "DEEPSEEK_API_KEY", models: ["deepseek-flash"], default: "deepseek-flash", keySet: true }),
  builtIn: true, added: false, requiresKey: true,
};
const local = catalog.catalogs.lmstudio;
const settings = {
  ...baseSettings(), providers: [template], officialProviders: [template],
  providerPresets: [{ id: "lmstudio", label: local.brandLabel, description: "", catalog: local,
    keyEnv: "LM_STUDIO_API_KEY", providerNames: ["lmstudio"], models: ["qwen3-8b"],
    added: false, requiresKey: false, keySet: false }],
};
const changes: ModelSettingsChange[] = [];
let probes = 0;
installDesktopHostStub({
  ApplyModelSettings: async (change: ModelSettingsChange) => {
    changes.push(change);
    return { persisted: true, application: "not_required", issues: [] };
  },
  TestProviderModel: async () => { probes++; },
});
const paint = (id: string) => React.act(async () => root.render(<LocaleProvider>
  <ProvidersSection key={id} s={settings} busy={false} onboarding
    apply={async operation => { await operation(); return true; }}
    onOnboardingStart={async () => assert.fail("saving cannot start a conversation")} />
</LocaleProvider>));
const detail = () => document.querySelector<HTMLElement>(".provider-catalog__detail")!;
const saveBlank = async () => {
  const save = Array.from(document.querySelectorAll<HTMLButtonElement>(".provider-add-panel button")).find(button =>
    /add provider|save/i.test(button.textContent ?? "") && !/verify|test/i.test(button.textContent ?? ""));
  assert.ok(save && !save.disabled, "can explicitly save without testing a blank key");
  const count = changes.length;
  await React.act(async () => save.click());
  assert.equal(changes.length, count + 1);
  const change = changes[count];
  assert.ok(change?.kind === "connection_add");
  assert.equal(change.key, "", "a new connection does not inherit the template's saved key");
  assert.equal(probes, 0, "save-only must not test a connection");
  return change;
};

try {
  await paint("local");
  await React.act(async () => Array.from(document.querySelectorAll("button")).find(b => b.textContent === local.brandLabel)!.click());
  const address = detail().querySelector<HTMLInputElement>('input[id$="-url"]')!;
  const changeEndpoint = (url: string) => React.act(async () => {
    Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(address, url);
    address.dispatchEvent(new window.Event("input", { bubbles: true }));
  });
  const primary = () => detail().querySelector<HTMLButtonElement>(".btn--primary")!.textContent ?? "";
  assert.match(primary(), /save.*verify/i);
  await changeEndpoint("https://models.example.org/v1");
  assert.match(primary(), /save.*later/i, "changing a local preset to a public endpoint requires its own credential");
  for (const url of ["http://localhost:1234/v1", "http://192.168.1.5:1234/v1", "http://[::1]:1234/v1", "http://[fd01::1]:1234/v1"]) {
    await changeEndpoint(url);
    assert.match(primary(), /save.*verify/i, "local network services can still verify without a key");
  }
  assert.equal((await saveBlank()).presetId, "lmstudio", "no-auth local models accept a blank key");

  await paint("independent");
  const description = detail().textContent ?? "";
  assert.equal(detail().querySelector<HTMLInputElement>('input[type="password"]')!.value, "");
  await selectSettingsValue(detail().querySelector<HTMLButtonElement>('button[id$="-model"]')!, "deepseek-v4-pro");
  const independent = await saveBlank();
  assert.equal(independent.initialModel, "deepseek-v4-pro", "saving without verification still remembers the chosen model");
  assert.equal(independent.presetId, "deepseek-chat", "use the two-model catalog, not a single-model legacy template");
  settings.providers = [template, { ...template, name: "independent", builtIn: false, added: true,
    apiKeyEnv: "FRESH_KEY", keySet: false, configured: false }];
  await paint("independent");
  const connection = document.querySelector<HTMLElement>(".provider-connections__detail")!;
  assert.match(connection.textContent ?? "", /no key|set a key|missing key|key required/i);
  assert.doesNotMatch(connection.textContent ?? "", /finish setup and start|connection verified|verification passed/i);
  assert.doesNotMatch(description, /a saved key is available for this connection/i,
    "the catalog cannot advertise another connection's credentials on an empty new connection");
  console.log("PASS independent credential status, save-only behavior and no-auth local providers");
} finally {
  await React.act(async () => root.unmount());
  dom.window.close();
}
