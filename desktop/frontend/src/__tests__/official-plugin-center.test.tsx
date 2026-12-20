import React, { act } from "react";
import { createRoot } from "react-dom/client";
import { PluginMarket } from "../components/PluginMarket";
import type { AppBindings } from "../lib/bridge";
import { LocaleProvider } from "../lib/i18n";
import { findButton, flush, installDom, setInputValue, waitFor } from "./capabilities-test-helpers";
import { installDesktopHostStub } from "./desktopHostStub";

function ok(value: unknown, message: string) {
  if (!value) throw new Error(message);
}

{
  const dom = installDom();
  const rootEl = document.getElementById("root");
  if (!rootEl) throw new Error("missing root");
  const root = createRoot(rootEl);
  let discoverCalls = 0;
  let planCalls = 0;
  let installCalls = 0;
  let installedRefresh = 0;
  const planArgs: Array<[string, string, string, boolean, boolean]> = [];
  const installArgs: Array<[string, string, string, string, boolean, boolean]> = [];
  const descriptor = {
    schemaVersion: 1,
    id: "official/browser",
    name: "Browser",
    version: "1.0.0",
    description: "Official browser module.",
    platform: "darwin",
    arch: "arm64",
    engineVersion: "1.5.0",
    hostProtocol: "deepzora.host/v1",
    digest: "sha256:" + "a".repeat(64),
    dependencies: [{ id: "official/team", version: "^1.0.0" }],
  };
  installDesktopHostStub({
    SearchPluginCatalog: async () => JSON.stringify({ entries: [] }),
    DiscoverOfficialPlugins: async (source: string) => {
      discoverCalls += 1;
      ok(source === "/tmp/official-repo", "discover source");
      return JSON.stringify([descriptor]);
    },
    PlanOfficialPlugin: async (source: string, id: string, version: string, replace: boolean, disabled: boolean) => {
      planCalls += 1;
      planArgs.push([source, id, version, replace, disabled]);
      return JSON.stringify({
        planId: "plan-123",
        rootId: id,
        actions: [{
          id, name: descriptor.name, version: descriptor.version, operation: "install",
          enabled: !disabled, manifestKind: "official", permissionTier: "full_trust", descriptor,
        }],
        locks: [],
        warnings: ["review dependency"],
      });
    },
    InstallOfficialPlugin: async (source: string, id: string, planId: string, version: string, replace: boolean, disabled: boolean) => {
      installCalls += 1;
      installArgs.push([source, id, planId, version, replace, disabled]);
      return JSON.stringify({ planId, actions: [], installed: [] });
    },
  } as Partial<AppBindings> as AppBindings);

  await act(async () => {
    root.render(
      React.createElement(
        LocaleProvider,
        null,
        React.createElement(PluginMarket, {
          installed: [],
          choose: () => undefined,
          onInstalled: () => {
            installedRefresh += 1;
          },
        }),
      ),
    );
    await flush();
  });
  await waitFor("official plugin source input", () => Boolean(document.querySelector<HTMLInputElement>('input[aria-label="Index URL or offline directory"]')));
  ok(document.body.textContent?.includes("Official plugin center"), "official section visible");
  const sourceInput = document.querySelector<HTMLInputElement>('input[aria-label="Index URL or offline directory"]');
  if (!sourceInput) throw new Error("missing source input");
  await act(async () => {
    setInputValue(sourceInput, "/tmp/official-repo");
    await flush();
  });
  await waitFor("discover enabled", () => findButton("Discover")?.disabled === false);
  const discover = findButton("Discover");
  if (!discover || discover.disabled) throw new Error("discover button unavailable");
  await act(async () => {
    discover.click();
    await flush();
  });
  await waitFor("official descriptor", () => document.body.textContent?.includes("official/browser@1.0.0") ?? false);
  ok(discoverCalls === 1, "discover called once");
  ok(document.body.textContent?.includes("official/team ^1.0.0"), "dependency shown in discovery list");
  ok(document.body.textContent?.includes("Official browser module."), "description shown");
  const use = findButton("Use");
  if (!use) throw new Error("missing Use button");
  await act(async () => {
    use.click();
    await flush();
  });
  const artifactInput = document.querySelector<HTMLInputElement>('input[aria-label="Artifact ID"]');
  if (!artifactInput || artifactInput.value !== "official/browser") throw new Error("artifact id not selected");
  const preview = findButton("Preview plan");
  if (!preview || preview.disabled) throw new Error("preview button unavailable");
  await act(async () => {
    preview.click();
    await flush();
  });
  await waitFor("official plan", () => document.body.textContent?.includes("plan-123") ?? false);
  ok(planCalls === 1 && planArgs[0]?.[1] === "official/browser", "plan called with selected artifact");
  ok(document.body.textContent?.includes("review dependency"), "plan warning shown");
  ok(document.body.textContent?.includes("official/team ^1.0.0"), "plan dependency shown");
  ok(document.body.textContent?.includes("Permission tier: full_trust"), "plan permission tier shown");
  const install = findButton("Install plan");
  if (!install || install.disabled) throw new Error("install button unavailable");
  await act(async () => {
    install.click();
    await flush();
  });
  await waitFor("official installed", () => document.body.textContent?.includes("Official plugin installed") ?? false);
  ok(installCalls === 1 && installArgs[0]?.[2] === "plan-123", "install called with planId");
  ok(installedRefresh === 1, "plugin list refreshed after install");
}
