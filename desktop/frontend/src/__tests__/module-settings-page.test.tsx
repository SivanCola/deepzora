import React, { act } from "react";
import { createRoot } from "react-dom/client";
import { PluginsSettingsPage } from "../components/CapabilitiesPanel";
import type { AppBindings } from "../lib/bridge";
import { LocaleProvider } from "../lib/i18n";
import type { Meta, PluginView, TabMeta } from "../lib/types";
import { findButton, flush, installDom, waitFor } from "./capabilities-test-helpers";
import { installDesktopHostStub } from "./desktopHostStub";

function ok(value: unknown, message: string) {
  if (!value) throw new Error(message);
}

{
  const dom = installDom();
  const rootEl = document.getElementById("root");
  if (!rootEl) throw new Error("missing root");
  const root = createRoot(rootEl);
  const meta: Meta = { label: "test", ready: true, eventChannel: "module-channel", cwd: "/tmp/deepzora-module-test", workspaceRoot: "/tmp/deepzora-module-test" };
  const tabs: TabMeta[] = [{
    id: "tab-module",
    scope: "project",
    workspaceRoot: "/tmp/deepzora-module-test",
    workspaceName: "deepzora-module-test",
    topicId: "topic-module",
    topicTitle: "Modules",
    label: "Modules",
    ready: true,
    running: false,
    mode: "normal",
    toolApprovalMode: "workspace-write",
    active: true,
    cwd: "/tmp/deepzora-module-test",
  }];
  let moduleCalls = 0;
  const toggleCalls: Array<[string, boolean]> = [];
  const removeCalls: string[] = [];
  let moduleRows = [
    { id: "coding", installed: true, enabled: true, source: "builtin" },
    { id: "browser", installed: false, enabled: false, source: "missing" },
    { id: "team", installed: true, enabled: false, source: "legacy" },
    { id: "scheduler", installed: true, enabled: true, source: "plugincenter:official/scheduler" },
    { id: "bots", installed: false, enabled: false, source: "missing" },
  ];
  const plugins: PluginView[] = [];
  installDesktopHostStub({
    Meta: async () => meta,
    ListTabs: async () => tabs,
    Plugins: async () => plugins,
    Modules: async () => {
      moduleCalls += 1;
      return moduleRows.map((row) => ({ ...row }));
    },
    SetPluginEnabled: async (name: string, enabled: boolean) => {
      toggleCalls.push([name, enabled]);
      moduleRows = moduleRows.map((row) => row.id === name ? { ...row, enabled } : row);
    },
    RemovePlugin: async (name: string) => {
      removeCalls.push(name);
      moduleRows = moduleRows.map((row) => row.id === name ? { ...row, installed: false, enabled: false, source: "missing" } : row);
    },
  } as Partial<AppBindings> as AppBindings);

  await act(async () => {
    root.render(React.createElement(LocaleProvider, null, React.createElement(PluginsSettingsPage)));
    await flush();
  });
  const modulesTab = findButton("Modules");
  if (!modulesTab) throw new Error("missing modules tab");
  ok(moduleCalls === 0, "module capabilities load only when the Modules tab opens");
  await act(async () => {
    modulesTab.click();
    await flush();
  });
  await waitFor("module rows", () => Boolean(document.body.textContent?.includes("Source: builtin")));
  ok(moduleCalls === 1, "opening Modules invokes the capability command once");
  const rows = Array.from(document.querySelectorAll(".cap-row")).map((row) => row.textContent ?? "");
  ok(rows.length === 5, `expected five module rows, got ${rows.length}`);
  const byName = (id: string) => rows.find((row) => row.includes(id)) ?? "";
  ok(byName("coding").includes("Installed") && byName("coding").includes("Enabled") && byName("coding").includes("Source: builtin"), "coding module is installed, enabled and builtin");
  ok(byName("browser").includes("Not installed") && byName("browser").includes("Disabled") && byName("browser").includes("Source: missing"), "browser module is reported missing disabled");
  ok(byName("team").includes("Installed") && byName("team").includes("Disabled") && byName("team").includes("Source: legacy"), "narrowed legacy team module is installed but disabled");
  ok(byName("scheduler").includes("Installed") && byName("scheduler").includes("Enabled") && byName("scheduler").includes("Source: plugincenter:official/scheduler"), "installed official scheduler module is enabled");
  ok(document.body.textContent?.includes("2 of 3 installed modules enabled") ?? false, "module summary counts installed and enabled states");
  ok(!document.querySelector<HTMLInputElement>('input[aria-label="coding"]'), "preinstalled coding module has no plugin-toggle switch");
  ok(!document.querySelector<HTMLInputElement>('input[aria-label="team"]'), "legacy module without a plugin package has no plugin-toggle switch");
  const schedulerToggle = document.querySelector<HTMLInputElement>('input[aria-label="scheduler"]');
  if (!schedulerToggle) throw new Error("missing scheduler module toggle");
  await act(async () => {
    schedulerToggle.click();
    await flush();
  });
  await waitFor("scheduler disabled summary", () => document.body.textContent?.includes("1 of 3 installed modules enabled") ?? false);
  ok(toggleCalls.length === 1 && toggleCalls[0][0] === "scheduler" && toggleCalls[0][1] === false, "module toggle disables the installed official plugin package");
  const removeButton = findButton("Remove plugin");
  if (!removeButton) throw new Error("missing module remove action");
  await act(async () => {
    removeButton.click();
    await flush();
  });
  const confirmRemove = findButton("Confirm remove");
  if (!confirmRemove) throw new Error("missing module remove confirmation");
  ok(removeCalls.length === 0, "removing an official module requires inline confirmation");
  await act(async () => {
    confirmRemove.click();
    await flush();
  });
  await waitFor("scheduler removed summary", () => document.body.textContent?.includes("1 of 2 installed modules enabled") ?? false);
  ok(removeCalls.length === 1 && removeCalls[0] === "scheduler", "module remove invokes RemovePlugin for the official package");
  const afterRemove = Array.from(document.querySelectorAll(".cap-row")).map((row) => row.textContent ?? "").find((row) => row.includes("scheduler")) ?? "";
  ok(afterRemove.includes("Not installed") && afterRemove.includes("Source: missing"), "removed module is reported missing after reload");
  await act(async () => root.unmount());
  dom.window.close();
  console.log("module settings page: installed/enabled/source rows, summary, official toggle and remove passed");
}
