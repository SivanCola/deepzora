import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import React, { act } from "react";
import { installDesktopHostStub } from "./desktopHostStub";
import { baseSettings } from "../test-support/settingsTestFixtures";
import type { ModelSettingsChange, ModelSettingsResult, ProviderView, SettingsView } from "../lib/types";
import { mockProviderTemplate } from "../lib/mockProviderTemplates";
import { selectSettingsValue } from "./settingsSelectTestUtils";

const dom = new JSDOM('<div id="root"></div>', { url: "http://localhost", pretendToBeVisual: true });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage,
  Node: dom.window.Node, HTMLElement: dom.window.HTMLElement, Element: dom.window.Element, Event: dom.window.Event,
  IS_REACT_ACT_ENVIRONMENT: true });
window.matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} }) as unknown as MediaQueryList;
const { createRoot } = await import("react-dom/client");
const { ProvidersSection, SettingsPanel } = await import("../components/SettingsPanel");
const { LocaleProvider } = await import("../lib/i18n");
const { SettingsExperienceProvider } = await import("../components/SettingsExperience");
const root = createRoot(document.getElementById("root")!);
const template = { ...mockProviderTemplate({ name: "deepseek-flash", kind: "openai", baseUrl: "https://api.deepseek.com",
  apiKeyEnv: "DEEPSEEK_API_KEY", models: ["deepseek-flash"], default: "deepseek-flash", keySet: true }), builtIn: true, added: false };
const connection: ProviderView = { ...template, added: true, builtIn: false, name: "saved-provider", apiKeyEnv: "SAVED_KEY",
  models: ["deepseek-flash", "deepseek-v4-pro"], baseUrl: "https://api.deepseek.com/v1", keySet: true, requiresKey: true, configured: true };
const initial = { ...baseSettings(), officialProviders: [template], providers: [template], providerPresets: [] };
const mutations: ModelSettingsChange[] = [];
const probes: string[] = [];
let starts = 0;
let fail = true;
let refreshFails = false;
let application: ModelSettingsResult["application"] = "not_required";
let hold: Promise<void> | undefined;
let readback: SettingsView = initial;
const stub = installDesktopHostStub({
  Settings: async () => readback,
  GetModelSettingsApplication: async () => ({ application, issues: [], targets: [], appliedCatalogs: [] }),
  ApplyModelSettings: async (change: ModelSettingsChange) => {
    mutations.push(change);
    if (change.kind === "connection_add") readback = { ...initial, providers: [template, connection], modelSettingsFingerprint: "saved" };
    return { persisted: true, requestId: change.requestId, application, issues: [], targets: [], appliedCatalogs: [], revision: "saved", addedConnections: [connection.name] };
  },
  TestProviderModel: async (provider: ProviderView, model: string, key: string) => {
    probes.push([provider.name, model, key].join("/"));
    if (hold) await hold;
    if (fail) throw new Error("401 invalid key test-draft-value");
  },
});
let readbackRevision = "saved";
function Harness() {
  const [settings, setSettings] = React.useState<SettingsView>(initial);
  const apply = async (operation: () => Promise<unknown>, refreshed?: (view: SettingsView | null) => void) => {
    await operation();
    if (refreshFails) return false;
    const next = { ...settings, providers: [template, { ...connection, name: "another" }, connection], modelSettingsFingerprint: readbackRevision };
    setSettings(next);
    refreshed?.(next);
    return true;
  };
  return <ProvidersSection onboarding s={settings} busy={false} apply={apply} onOnboardingStart={async () => { starts++; }} />;
}
const paint = (id: string) => act(async () => root.render(<LocaleProvider><Harness key={id}/></LocaleProvider>));
const detail = () => document.querySelector<HTMLElement>(".provider-catalog__detail")!;
const primary = () => detail().querySelector<HTMLButtonElement>(".btn--primary")!;
const input = () => detail().querySelector<HTMLInputElement>('input[type="password"]')!;
const typeKey = async () => act(async () => {
  Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!.call(input(), "test-draft-value");
  input().dispatchEvent(new window.Event("input", { bubbles: true }));
});
try {
  await paint("first");
  assert.equal(detail().querySelector("details")?.open, false, "protocol and address are progressively disclosed");
  assert.match(primary().textContent!, /save.*later/i);
  await typeKey();
  await selectSettingsValue(detail().querySelector<HTMLButtonElement>('button[id$="-model"]')!, "deepseek-v4-pro");
  assert.match(primary().textContent!, /save.*verify/i);
  assert.equal(probes.length, 0);
  await act(async () => primary().click());
  assert.ok(mutations[0]?.kind === "connection_add");
  assert.equal(mutations[0].initialModel, "deepseek-v4-pro");
  assert.deepEqual(probes, ["saved-provider/deepseek-v4-pro/"], "probe uses the newly persisted identity and credential");
  assert.equal(input().value, "test-draft-value", "a failed verification keeps the masked input");
  assert.ok(detail().querySelector('[role="alert"]'));
  assert.doesNotMatch(detail().textContent!, /test-draft-value|start conversation/i);
  assert.match(primary().textContent!, /retry/i);
  fail = false;
  let release!: () => void;
  hold = new Promise(resolve => { release = resolve; });
  await act(async () => { primary().click(); primary().click(); });
  assert.equal(probes.length, 2);
  assert.ok(primary().disabled);
  assert.equal(mutations.length, 1, "retry does not add a duplicate");
  await act(async () => { release(); await hold; });
  assert.equal(starts, 0, "verification never auto-starts a conversation");
  assert.match(primary().textContent!, /start conversation/i);
  await act(async () => { primary().click(); primary().click(); });
  assert.equal(starts, 1);
  const preference = mutations[1];
  assert.ok(preference.kind === "preference" && "ref" in preference);
  assert.equal(preference.ref, "saved-provider/deepseek-v4-pro");
  assert.equal(preference.expectedFingerprint, "saved");

  readback = initial;
  await act(async () => root.render(<LocaleProvider><SettingsPanel desktopPlatform="darwin"
    initialTab="providers" initialFocus={{target: "model-access", requestId: 1, onboarding: true}}
    onClose={() => {}} onChanged={() => {}} onUseSubagent={() => {}} onOnboardingStart={async () => { throw new Error("raw-start-failure"); }}/>
  </LocaleProvider>));
  const back = document.querySelector<HTMLButtonElement>(".provider-add-panel__head .settings-back-button")!;
  assert.equal(back.textContent?.trim(), "Back to connections", "subpage back must be distinct from leaving the workspace settings");
  await typeKey();
  const leave = () => document.querySelector<HTMLDialogElement>(".settings-leave-dialog")!;
  for (const button of [back, document.querySelector<HTMLButtonElement>("#management-back")!]) {
    await act(async () => button.click());
    assert.ok(leave(), "both exits must protect the provider draft");
    await act(async () => leave().querySelector<HTMLButtonElement>("[data-keep-editing]")!.click());
    assert.equal(input().value, "test-draft-value");
  }
  await act(async () => back.click());
  await act(async () => leave().querySelector<HTMLButtonElement>(".btn--danger")!.click());
  assert.ok(!detail(), "subpage back returns to connections without closing settings");
  await act(async () => document.querySelector<HTMLButtonElement>(".provider-empty__actions button")!.click());
  assert.equal(input().value, "", "discarding does not retain the previous key");
  await typeKey();
  application = "pending";
  await act(async () => primary().click());
  assert.match(detail().textContent!, /connection verified/i);
  const pendingMessage = /Affected sessions will apply/i;
  assert.match(document.body.textContent!, pendingMessage, "a good probe cannot imply runtime changes were already applied");
  application = "applied";
  await act(async () => { window.dispatchEvent(new window.Event("focus")); });
  assert.doesNotMatch(document.body.textContent!, pendingMessage, "a successful runtime refresh clears the pending indicator");
  assert.equal(starts, 1);
  await act(async () => primary().click());
  assert.match(document.body.textContent!, /could not start the conversation/i);
  assert.doesNotMatch(document.body.textContent!, /raw-start-failure/);
  await paint("saved-readback-unavailable");
  application = "not_required";
  refreshFails = true;
  await typeKey();
  const attempts = probes.length;
  await act(async () => primary().click());
  assert.equal(probes.length, attempts, "a missing fresh snapshot must never probe a stale provider");
  assert.match(detail().textContent!, /Saved.*open the connection/i, "persisted change stays saved even if refreshing settings fails");
  assert.ok(!detail().querySelector(".btn--primary"), "an uncertain readback cannot offer to add another connection");
  refreshFails = false;
  readbackRevision = "superseded";
  await paint("concurrent-update");
  await typeKey();
  await act(async () => primary().click());
  assert.equal(probes.length,attempts,"never verify another revision even when the connection name matches");
  assert.match(detail().textContent!, /Saved.*open the connection/i);

  const focus = (id?: number) => act(async () => root.render(<LocaleProvider><SettingsExperienceProvider>
    <ProvidersSection s={id ? {...initial,providers:[template,connection]} : initial} busy={false} onboarding
      focusRequestId={id} focusProvider={id ? connection.name : undefined} apply={async () => false}/>
  </SettingsExperienceProvider></LocaleProvider>));
  await focus();
  await typeKey();
  await focus(1);
  await act(async () => document.querySelector<HTMLButtonElement>("[data-keep-editing]")!.click());
  assert.equal(input().value,"test-draft-value","refusing navigation retains the unsaved catalog key");
  await focus(2);
  await act(async () => document.querySelector<HTMLButtonElement>("dialog .btn--danger")!.click());
  assert.equal(detail(),null,"accepting navigation dismisses the catalog");
  assert.ok(document.querySelector(".provider-connections__detail"));
  assert.equal(document.querySelector<HTMLInputElement>('.provider-connections__detail input[type="password"]')?.value,"");
  console.log("PASS explicit save, independent probe, retained input, redaction, retry, double clicks, model choice and runtime status");
} finally { await act(async () => root.unmount()); stub.uninstall(); dom.window.close(); }
