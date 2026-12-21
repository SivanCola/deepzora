#!/usr/bin/env node
// Verify the desktop Modules page direct install action in the real Electron
// shell against a signed official module repository generated for this run.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const shellRoot = resolve(repo, "desktop/electron");
const requireElectron = createRequire(resolve(shellRoot, "package.json"));
const { _electron: electron } = requireElectron("playwright");
let packagedApp = process.env.DEEPZORA_PACKAGED_APP ? resolve(process.env.DEEPZORA_PACKAGED_APP) : "";
let executablePath = process.env.DEEPZORA_TEST_ELECTRON || requireElectron("electron");
const service = process.env.DEEPZORA_DESKTOP_SERVICE
  || resolve(repo, "desktop/build/bin", process.platform === "win32" ? "deepzora-desktop-service.exe" : "deepzora-desktop-service");

const args = process.argv.slice(2);
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-09/evidence/electron-modules");
for (let i = 0; i < args.length; i += 1) {
  if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
  else if (args[i] === "--packaged-app") packagedApp = resolve(args[i + 1]);
}
const packaged = Boolean(packagedApp);
if (packaged) {
  executablePath = packagedApp;
  if (!existsSync(packagedApp)) throw new Error("packaged app executable not found: " + packagedApp);
} else if (!existsSync(service)) {
  throw new Error("desktop service binary not found: " + service);
}
mkdirSync(evidence, { recursive: true });

const root = mkdtempSync(join(tmpdir(), "deepzora-wp09-electron-modules-"));
const home = join(root, "home");
mkdirSync(home);
const repoDir = join(root, "module-repo");
const pubPath = join(root, "module.pub");
const indexPath = join(repoDir, "official-index.json");
execFileSync("go", ["run", "./cmd/build-official-modules", "--out", repoDir, "--public-key-out", pubPath, "--index-out", indexPath], {
  cwd: repo,
  env: { ...process.env, GOWORK: "off" },
  stdio: "pipe",
});
const publicKey = readFileSync(pubPath, "utf8").trim();
writeFileSync(join(home, "config.toml"), `[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
`, "utf8");

const errors = [];
const consoleMessages = [];
const checks = {};
let shell;
let page;
let shellInfo = {};
let planId = "";
const invoke = (name, args = []) => page.evaluate(({ name, args }) => window.deepzoraDesktop.invoke(name, args), { name, args });
async function until(predicate, label, timeout = 60000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise((wait) => setTimeout(wait, 100));
  }
  throw new Error("condition timed out: " + label);
}
function processTree(pid) {
  if (process.platform === "win32") return [];
  const rows = execFileSync("ps", ["-axo", "pid=,ppid=,comm="], { encoding: "utf8" }).split("\n");
  const children = new Map();
  for (const row of rows) {
    const [p, pp, ...comm] = row.trim().split(/\s+/);
    if (!p) continue;
    const list = children.get(Number(pp)) ?? [];
    list.push({ pid: Number(p), comm: comm.join(" ") });
    children.set(Number(pp), list);
  }
  const out = [];
  const walk = (parent) => { for (const child of children.get(parent) ?? []) { out.push(child); walk(child.pid); } };
  walk(pid);
  return out;
}
function alive(pid) { try { process.kill(pid, 0); return true; } catch { return false; } }

let started = Date.now();
try {
  started = Date.now();
  shell = await electron.launch({
    executablePath,
    args: packaged ? [`--user-data-dir=${join(root, "electron")}`] : [shellRoot, `--user-data-dir=${join(root, "electron")}`],
    env: {
      ...process.env,
      DEEPZORA_HOME: home,
      DEEPZORA_STATE_HOME: home,
      DEEPZORA_CACHE_HOME: join(root, "cache"),
      DEEPZORA_PLUGIN_PUBLIC_KEYS: publicKey,
      ...(packaged ? {} : { DEEPZORA_DEV: "1", DEEPZORA_DESKTOP_SERVICE: service }),
    },
    timeout: 60000,
  });
  page = await shell.firstWindow();
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => consoleMessages.push(message.type() + ": " + message.text()));
  await page.waitForURL("deepzora://app/index.html", { waitUntil: "domcontentloaded", timeout: 60000 });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await until(async () => { try { return typeof (await invoke("Version")) === "string"; } catch { return false; } }, "desktop service ready");
  shellInfo = await page.evaluate(() => ({
    url: location.href,
    version: window.deepzoraDesktop.contract ? undefined : undefined,
    contractDigest: window.deepzoraDesktop.contract.digest,
    commands: window.deepzoraDesktop.contract.commands.length,
    protocolVersion: window.deepzoraDesktop.contract.protocolVersion,
    hasNodeGlobals: typeof window.require !== "undefined" || typeof window.process !== "undefined",
  }));
  shellInfo = { ...shellInfo, packaged, serviceVersion: await invoke("Version") };
  checks["electron_shell_window"] = shellInfo.url.startsWith("deepzora://app/index.html")
    && shellInfo.contractDigest.startsWith("sha256:") && shellInfo.commands > 500;
  checks["no_renderer_node_globals"] = shellInfo.hasNodeGlobals === false;

  await invoke("SetDesktopLanguage", ["en"]);
  await page.locator("button:has(svg.lucide-settings)").last().click();
  const nav = page.getByRole("navigation", { name: "Settings", exact: true });
  await nav.waitFor({ state: "visible", timeout: 30000 });
  await nav.getByRole("button", { name: "Plugins", exact: true }).click();
  await page.locator(".cap-tabs").getByRole("button", { name: "Modules", exact: true }).click();
  await page.getByText("Source: builtin", { exact: true }).waitFor({ state: "visible", timeout: 30000 });
  const moduleSection = page.locator(".cap-plugin-section").filter({ has: page.locator('input[aria-label="Official module repository"]') }).first();
  const schedulerRow = moduleSection.locator(".cap-row").filter({ has: page.locator(".cap-row__name", { hasText: /^scheduler$/ }) });
  await schedulerRow.waitFor({ state: "visible", timeout: 30000 });
  const initialText = await schedulerRow.innerText();
  checks["modules_page_lists_missing_scheduler"] = initialText.includes("Not installed") && initialText.includes("Source: missing");
  await page.screenshot({ path: join(evidence, "modules-missing.png") });

  const source = page.locator('input[aria-label="Official module repository"]');
  await source.waitFor({ state: "visible", timeout: 30000 });
  checks["preview_disabled_without_source"] = await schedulerRow.getByRole("button", { name: "Preview plan", exact: true }).isDisabled();
  await source.fill(repoDir);
  const preview = schedulerRow.getByRole("button", { name: "Preview plan", exact: true });
  await until(async () => !(await preview.isDisabled()), "module preview enabled");
  await preview.click();
  const planSummary = page.locator(".cap-plugin-installer .drawer__summary").filter({ hasText: "Plan ID:" }).first();
  await planSummary.waitFor({ state: "visible", timeout: 30000 });
  const planText = await planSummary.innerText();
  const planMatch = /Plan ID:\s*(\S+)/.exec(planText);
  planId = planMatch ? planMatch[1] : "";
  checks["module_preview_shows_plan_without_install"] = planText.includes("official/scheduler")
    && planId.length > 0
    && !existsSync(join(home, "plugins", "scheduler"));
  await page.screenshot({ path: join(evidence, "modules-plan.png") });

  const install = schedulerRow.getByRole("button", { name: "Install plan", exact: true });
  await install.waitFor({ state: "visible", timeout: 30000 });
  await install.click();
  await page.getByText("Official plugin installed", { exact: true }).waitFor({ state: "visible", timeout: 30000 });
  await until(() => existsSync(join(home, "plugins", "scheduler", "deepzora-plugin.json")), "scheduler module manifest", 30000);
  await until(async () => (await schedulerRow.innerText()).includes("Source: plugincenter:official/scheduler"), "module row refreshed", 30000);
  const installedText = await schedulerRow.innerText();
  checks["module_row_reports_installed_enabled"] = installedText.includes("Installed")
    && installedText.includes("Enabled")
    && installedText.includes("Source: plugincenter:official/scheduler");
  const state = JSON.parse(readFileSync(join(home, "plugin-packages.json"), "utf8"));
  const entry = (state.plugins ?? []).find((item) => item.name === "scheduler");
  checks["plugin_state_records_server_authorization"] = Boolean(entry)
    && entry.source === "plugincenter:official/scheduler"
    && entry.enabled === true
    && typeof entry.authorizedTier === "string"
    && entry.authorizedTier.length > 0;
  const modulesRaw = await invoke("Modules");
  const modules = Array.isArray(modulesRaw) ? modulesRaw : JSON.parse(String(modulesRaw));
  const schedulerModule = modules.find((item) => item.id === "scheduler");
  checks["modules_command_reports_installed"] = schedulerModule?.installed === true
    && schedulerModule?.enabled === true
    && schedulerModule?.source === "plugincenter:official/scheduler";
  const pluginsRaw = await invoke("Plugins");
  const pluginsText = typeof pluginsRaw === "string" ? pluginsRaw : JSON.stringify(pluginsRaw);
  checks["plugins_command_lists_scheduler"] = pluginsText.includes("\"scheduler\"") || pluginsText.includes("scheduler");
  checks["install_reports_success"] = await page.getByText("Official plugin installed", { exact: true }).isVisible();
  checks["module_summary_counts_installed"] = (await page.locator(".drawer__summary").filter({ hasText: "installed modules enabled" }).last().innerText()).includes("2 of 2");
  await page.screenshot({ path: join(evidence, "modules-installed.png") });

  writeFileSync(join(evidence, "plugin-state.json"), JSON.stringify(state, null, 2) + "\n");
  writeFileSync(join(evidence, "modules.json"), JSON.stringify(modules, null, 2) + "\n");
  const shellPid = shell.process().pid;
  const childPids = processTree(shellPid).map((child) => child.pid);
  checks["no_page_errors"] = errors.length === 0;
  await shell.close();
  shell = null;
  await new Promise((wait) => setTimeout(wait, 300));
  checks["desktop_service_child_exits_with_shell"] = childPids.length > 0 && childPids.every((pid) => !alive(pid));

  const passed = Object.values(checks).every(Boolean);
  const result = {
    scenario: "WP-09-electron-modules-direct-install",
    surface: "desktop-electron (real Electron shell + Go desktop service + signed official module offline repo)",
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    planId,
    checks,
    passed,
    artifacts: ["official/scheduler"],
    shell: { ...shellInfo, publicKey: "<ephemeral test key>", childProcesses: childPids.length },
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  writeFileSync(join(evidence, "scheduler-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = { scenario: "WP-09-electron-modules-direct-install", error: String(error?.stack || error), checks, planId, errors };
  writeFileSync(join(evidence, "failure.json"), JSON.stringify(failure, null, 2) + "\n");
  if (page) {
    try {
      await page.screenshot({ path: join(evidence, "failure.png") });
      writeFileSync(join(evidence, "failure-page.txt"), await page.locator("body").innerText());
    } catch {}
  }
  writeFileSync(join(evidence, "scheduler-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(failure, null, 2));
  process.exitCode = 1;
} finally {
  if (shell) { try { await shell.close(); } catch {} }
}
