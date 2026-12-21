#!/usr/bin/env node
// Record a real Electron GUI flow for the official plugin center (WP-08):
// generate an ephemeral signed offline repository, open Settings > Plugins in
// the Electron shell, discover the verified descriptor, preview the install
// plan without writing home state, install by planId, and verify the installed
// tree plus pluginpkg state and Plugins command output.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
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
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-08/evidence/electron-official-plugin-center");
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

const root = mkdtempSync(join(tmpdir(), "deepzora-refactor-wp08-electron-"));
const workspace = join(root, "workspace");
mkdirSync(workspace);
const home = join(root, "home");
mkdirSync(home);
const repoDir = join(root, "official-repo");
const fixture = JSON.parse(execFileSync("go", ["run", "./scripts/official-plugin-fixture", repoDir], { cwd: repo, encoding: "utf8" }));
const installedRoot = join(home, "plugins", fixture.name);
const statePath = join(home, "plugin-packages.json");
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
let stateAfterDiscover = "";
const invoke = (name, args = []) => page.evaluate(({ name, args }) => window.deepzoraDesktop.invoke(name, args), { name, args });
async function until(predicate, label, timeout = 60000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise((wait) => setTimeout(wait, 100));
  }
  throw new Error("condition timed out: " + label);
}
const sleep = (ms) => new Promise((wait) => setTimeout(wait, ms));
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
  const walk = (parent) => {
    for (const child of children.get(parent) ?? []) { out.push(child); walk(child.pid); }
  };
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
      DEEPZORA_PLUGIN_PUBLIC_KEYS: fixture.publicKey,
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
    contractDigest: window.deepzoraDesktop.contract.digest,
    commands: window.deepzoraDesktop.contract.commands.length,
    protocolVersion: window.deepzoraDesktop.contract.protocolVersion,
    hasNodeGlobals: typeof window.require !== "undefined" || typeof window.process !== "undefined",
  }));
  shellInfo = { ...shellInfo, packaged };
  checks["electron_shell_window"] = shellInfo.url.startsWith("deepzora://app/index.html")
    && shellInfo.contractDigest.startsWith("sha256:") && shellInfo.commands > 500;
  checks["no_renderer_node_globals"] = shellInfo.hasNodeGlobals === false;

  await invoke("SetDesktopLanguage", ["en"]);
  await page.locator("button:has(svg.lucide-settings)").last().click();
  const nav = page.getByRole("navigation", { name: "Settings", exact: true });
  await nav.waitFor({ state: "visible", timeout: 30000 });
  await nav.getByRole("button", { name: "Plugins", exact: true }).click();
  await page.locator(".cap-tabs").getByRole("button", { name: "Discover", exact: true }).click();
  const official = page.locator('section[aria-label="Official plugin center"]');
  await official.waitFor({ state: "visible", timeout: 30000 });
  checks["settings_plugins_page_visible"] = await official.getByText("Official plugin center", { exact: true }).isVisible();
  await page.screenshot({ path: join(evidence, "plugins-empty.png") });

  const source = official.locator('input[aria-label="Index URL or offline directory"]');
  await source.fill(repoDir);
  await official.getByRole("button", { name: "Discover", exact: true }).click();
  const entry = official.locator("article").filter({ hasText: fixture.id + "@" + fixture.version });
  await entry.waitFor({ state: "visible", timeout: 30000 });
  const entryText = await entry.innerText();
  checks["discover_lists_signed_descriptor"] = entryText.includes(fixture.id + "@" + fixture.version)
    && entryText.includes("Electron official plugin center fixture")
    && entryText.includes(fixture.platform + "/" + fixture.arch);
  stateAfterDiscover = existsSync(statePath) ? readFileSync(statePath, "utf8") : "";
  checks["discover_did_not_install"] = !existsSync(installedRoot) && !stateAfterDiscover.includes(fixture.id);
  await page.screenshot({ path: join(evidence, "plugins-discovered.png") });

  await entry.getByRole("button", { name: "Use", exact: true }).click();
  checks["use_selects_artifact_id"] = await official.locator('input[aria-label="Artifact ID"]').inputValue() === fixture.id;
  await official.getByRole("button", { name: "Preview plan", exact: true }).click();
  const planCard = official.locator(".cap-plugin-installer").filter({ hasText: "Plan ID" }).first();
  await planCard.waitFor({ state: "visible", timeout: 30000 });
  const planText = await planCard.innerText();
  const planMatch = /Plan ID:\s*(\S+)/.exec(planText);
  planId = planMatch ? planMatch[1] : "";
  checks["preview_shows_plan_and_does_not_install"] = planId.length > 0 && planText.includes(fixture.id)
    && !existsSync(installedRoot);
  await page.screenshot({ path: join(evidence, "plugins-plan-preview.png") });

  await official.getByRole("button", { name: "Install plan", exact: true }).click();
  await official.getByText("Official plugin installed", { exact: true }).waitFor({ state: "visible", timeout: 30000 });
  await until(() => existsSync(join(installedRoot, "deepzora-plugin.json")), "installed manifest", 30000);
  await until(() => existsSync(statePath) && readFileSync(statePath, "utf8").includes("plugincenter:" + fixture.id), "plugin state", 30000);
  const stateText = readFileSync(statePath, "utf8");
  const state = JSON.parse(stateText);
  const statePlugins = Array.isArray(state.plugins) ? state.plugins : [];
  const officialState = statePlugins.find((plugin) => plugin.name === fixture.name);
  const manifestText = readFileSync(join(installedRoot, "deepzora-plugin.json"), "utf8");
  const skillText = readFileSync(join(installedRoot, "skills/demo/SKILL.md"), "utf8");
  const runnerStat = statSync(join(installedRoot, "bin/runner"));
  checks["install_reports_success"] = await official.getByText("Official plugin installed", { exact: true }).isVisible()
    && planText.includes(planId);
  checks["installed_tree_matches_bundle"] = manifestText.includes(fixture.name) && manifestText.includes(fixture.version)
    && skillText.includes("Use demo.") && (runnerStat.mode & 0o111) !== 0;
  checks["plugin_state_records_official_source"] = Boolean(officialState)
    && officialState.source === "plugincenter:" + fixture.id
    && officialState.enabled === true;
  const pluginsRaw = await invoke("Plugins");
  const pluginsText = typeof pluginsRaw === "string" ? pluginsRaw : JSON.stringify(pluginsRaw);
  checks["plugins_command_lists_installed_official"] = pluginsText.includes(fixture.name);
  await page.screenshot({ path: join(evidence, "plugins-installed.png") });
  writeFileSync(join(evidence, "plugin-state.json"), JSON.stringify(state, null, 2) + "\n");

  const shellPid = shell.process().pid;
  const children = processTree(shellPid);
  const childPids = children.map((child) => child.pid);
  checks["no_page_errors"] = errors.length === 0;
  await shell.close();
  shell = null;
  await sleep(300);
  checks["desktop_service_child_exits_with_shell"] = childPids.length > 0 && childPids.every((pid) => !alive(pid));

  const passed = Object.values(checks).every(Boolean);
  const result = {
    scenario: "WP-08-electron-official-plugin-center",
    surface: "desktop-electron (real Electron shell + Go desktop service + signed offline fixture repo)",
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    planId,
    checks,
    passed,
    fixture: { ...fixture, publicKey: "<ephemeral test key>" },
    installedRoot,
    shell: { ...shellInfo, childProcesses: children.length },
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  writeFileSync(join(evidence, "fixture.json"), JSON.stringify(fixture, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = { scenario: "WP-08-electron-official-plugin-center", error: String(error?.stack || error), checks, planId, errors };
  writeFileSync(join(evidence, "failure.json"), JSON.stringify(failure, null, 2) + "\n");
  if (page) {
    try {
      await page.screenshot({ path: join(evidence, "failure.png") });
      writeFileSync(join(evidence, "failure-page.txt"), await page.locator("body").innerText());
    } catch {}
  }
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(failure, null, 2));
  process.exitCode = 1;
} finally {
  if (shell) { try { await shell.close(); } catch {} }
}
