#!/usr/bin/env node
// Record a real Electron GUI flow for the docs-organizer extension (WP-10):
// install the portable example plugin through Settings > Plugins using the
// native folder picker (stubbed to the staged package), start a project
// session, invoke /docs-organizer:organize from the command palette, drag a
// document into another bucket in the host-drawn panel, apply once (writes
// organize-summary.md), re-apply (no duplicate write), cancel (no changes),
// and verify the sidecar exits with the shell.
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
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
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-10/evidence/electron-organizer");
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

const root = mkdtempSync(join(tmpdir(), "deepzora-refactor-wp10-electron-"));
const workspace = join(root, "workspace");
mkdirSync(join(workspace, "guides"), { recursive: true });
mkdirSync(join(workspace, "reference"), { recursive: true });
mkdirSync(join(workspace, "misc"), { recursive: true });
writeFileSync(join(workspace, "guides/intro.md"), "# Intro\n\nGuide document.\n");
writeFileSync(join(workspace, "reference/api.md"), "# API\n\nReference document.\n");
writeFileSync(join(workspace, "misc/notes.md"), "# Notes\n\nArchive document.\n");
const home = join(root, "home");
mkdirSync(home);
writeFileSync(join(home, "config.toml"), `default_model = "organizer-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "organizer-smoke"
kind = "openai"
base_url = "http://127.0.0.1:1/v1"
models = ["test"]
api_key_env = "DEEPZORA_ORGANIZER_SMOKE_KEY"
`, "utf8");

// Stage the portable organizer package with its sidecar binary.
const stage = join(root, "packages/docs-organizer");
mkdirSync(join(stage, "bin"), { recursive: true });
cpSync(join(repo, "examples/docs-organizer/skills"), join(stage, "skills"), { recursive: true });
cpSync(join(repo, "examples/docs-organizer/deepzora-plugin.json"), join(stage, "deepzora-plugin.json"));
execFileSync("go", ["build", "-o", join(stage, "bin/docs-organizer"), "./examples/docs-organizer"], { cwd: repo, stdio: "pipe" });
const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");

const errors = [];
const consoleMessages = [];
const checks = {};
let shell;
let page;
let shellInfo = {};
let tabId = "";
let summaryHash = "";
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
function processTable(pid) {
  if (process.platform === "win32") return [];
  const rows = execFileSync("ps", ["-axo", "pid=,ppid=,command="], { encoding: "utf8" }).split("\n");
  const children = new Map();
  for (const row of rows) {
    const match = /^\s*(\d+)\s+(\d+)\s+(.*)$/.exec(row);
    if (!match) continue;
    const list = children.get(Number(match[2])) ?? [];
    list.push({ pid: Number(match[1]), command: match[3] });
    children.set(Number(match[2]), list);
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
      DEEPZORA_ORGANIZER_SMOKE_KEY: "fixture-only",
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

  // Install the staged local plugin through Settings > Plugins.
  await page.locator("button:has(svg.lucide-settings)").last().click();
  const nav = page.getByRole("navigation", { name: "Settings", exact: true });
  await nav.waitFor({ state: "visible", timeout: 30000 });
  await nav.getByRole("button", { name: "Plugins", exact: true }).click();
  await page.getByRole("button", { name: "Install plugin", exact: true }).click();
  const drawer = page.locator("#settings-plugin-install");
  await drawer.waitFor({ state: "visible", timeout: 30000 });
  await shell.evaluate(({ dialog }, folder) => {
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [folder] });
  }, stage);
  await drawer.getByRole("button", { name: "Choose plugin folder", exact: true }).click();
  await until(async () => (await drawer.locator(".cap-plugin-path").innerText()).includes("docs-organizer"), "plugin folder selected");
  await drawer.getByRole("button", { name: "Preview", exact: true }).click();
  await drawer.locator(".cap-plugin-plan").waitFor({ state: "visible", timeout: 30000 });
  const planText = await drawer.locator(".cap-plugin-plan").innerText();
  await drawer.getByRole("button", { name: "Install plugin", exact: true }).click();
  const installedRoot = join(home, "plugins", "docs-organizer");
  await until(() => existsSync(join(installedRoot, "bin/docs-organizer")), "installed sidecar binary", 30000);
  await until(() => existsSync(join(home, "plugin-packages.json")) && readFileSync(join(home, "plugin-packages.json"), "utf8").includes("docs-organizer"), "plugin state", 30000);
  const state = JSON.parse(readFileSync(join(home, "plugin-packages.json"), "utf8"));
  const recorded = (state.plugins || []).find((plugin) => plugin.name === "docs-organizer");
  checks["plugin_installed_via_gui"] = Boolean(recorded) && recorded.enabled === true
    && planText.includes("docs-organizer") && existsSync(join(installedRoot, "skills/docs-organizer-guide/SKILL.md"));
  await page.screenshot({ path: join(evidence, "plugin-installed.png") });

  // Start a project session bound to the fixture workspace, then reload the
  // renderer so the new active tab and installed extension are loaded.
  const operationId = "wp10-electron-organizer";
  await invoke("BeginManualSessionCreation", [{ operationId, scope: "project", workspaceRoot: workspace }]);
  await until(async () => {
    const creation = await invoke("GetManualSessionCreation", [operationId]);
    if (creation.phase === "failed") throw new Error(creation.error || "session creation failed");
    return creation.phase === "ready";
  }, "manual session creation");
  const creation = await invoke("GetManualSessionCreation", [operationId]);
  const tab = (await invoke("ListTabs")).find((item) => item.sessionId === creation.ref.sessionId);
  if (!tab) throw new Error("created session tab missing");
  tabId = tab.id;
  await invoke("SetActiveTab", [tabId]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  await until(async () => {
    const actions = await invoke("ExtensionActions", [tabId]);
    return Array.isArray(actions) && actions.some((action) => String(action.slash || "").includes("docs-organizer:organize"));
  }, "extension action registered", 30000);

  // Trigger the organizer action from the real command palette.
  await page.keyboard.press("Meta+K");
  const paletteInput = page.locator(".palette__input");
  await paletteInput.waitFor({ state: "visible", timeout: 30000 });
  await paletteInput.fill("docs-organizer");
  const actionItem = page.locator(".palette__item").filter({ hasText: "/docs-organizer:organize" });
  await actionItem.waitFor({ state: "visible", timeout: 30000 });
  await actionItem.click();
  const panel = page.locator(".extension-panel");
  await panel.waitFor({ state: "visible", timeout: 30000 });
  const panelText = await panel.innerText();
  const items = panel.locator(".extension-panel__item");
  const draggable = await items.evaluateAll((nodes) => nodes.every((node) => node.getAttribute("draggable") === "true"));
  checks["extension_panel_published"] = panelText.includes("Organize documents")
    && (await panel.locator(".extension-panel__bucket").count()) === 3
    && (await items.count()) === 3 && draggable
    && panelText.includes("notes.md [Archive]") && panelText.includes("intro.md [Guides]") && panelText.includes("api.md [Reference]");
  await page.screenshot({ path: join(evidence, "organizer-panel.png") });

  // Drag misc/notes.md from Archive into Guides in the host-drawn panel.
  const sourceItem = panel.locator(".extension-panel__item").filter({ hasText: "notes.md" });
  const guidesBucket = panel.locator('.extension-panel__bucket[data-bucket="guides"]');
  await sourceItem.dragTo(guidesBucket);
  await until(async () => (await panel.innerText()).includes("notes.md [Guides]"), "drag moved notes.md to guides", 10000);
  checks["drag_moved_item_bucket"] = (await guidesBucket.innerText()).includes("notes.md")
    && !(await panel.locator('.extension-panel__bucket[data-bucket="archive"]').innerText()).includes("notes.md");
  await page.screenshot({ path: join(evidence, "organizer-dragged.png") });

  const summaryPath = join(workspace, "organize-summary.md");
  const applyButton = panel.getByRole("button", { name: "Apply", exact: true });
  await applyButton.click();
  await until(async () => (await panel.locator(".extension-card__result").innerText()).includes("Summary written once to organize-summary.md."), "apply result", 30000);
  await until(() => existsSync(summaryPath), "summary file", 10000);
  const summaryText = readFileSync(summaryPath, "utf8");
  summaryHash = sha(summaryPath);
  const guidesSection = summaryText.split("## Guides")[1]?.split("## Reference")[0] || "";
  const referenceSection = summaryText.split("## Reference")[1]?.split("## Archive")[0] || "";
  checks["apply_wrote_summary"] = guidesSection.includes("- guides/intro.md") && guidesSection.includes("- misc/notes.md")
    && referenceSection.includes("- reference/api.md")
    && (statSync(summaryPath).mode & 0o777) === 0o600;
  await page.screenshot({ path: join(evidence, "organizer-applied.png") });
  writeFileSync(join(evidence, "organize-summary.md"), summaryText);

  await applyButton.click();
  await until(async () => (await panel.locator(".extension-card__result").innerText()).includes("Summary already exists; no duplicate write."), "second apply result", 30000);
  checks["repeated_apply_no_duplicate_write"] = sha(summaryPath) === summaryHash;
  const cancelButton = panel.getByRole("button", { name: "Cancel", exact: true });
  await cancelButton.click();
  await until(async () => (await panel.locator(".extension-card__result").innerText()).includes("Cancelled; no files written."), "cancel result", 30000);
  const workspaceRootEntries = readdirSync(workspace);
  checks["cancel_leaves_summary_unchanged"] = sha(summaryPath) === summaryHash
    && workspaceRootEntries.filter((name) => name === "organize-summary.md").length === 1
    && !workspaceRootEntries.some((name) => name.toLowerCase().includes("organize") && name !== "organize-summary.md");
  checks["no_page_errors"] = errors.length === 0;

  const shellPid = shell.process().pid;
  const children = processTable(shellPid);
  const sidecars = children.filter((child) => child.command.includes("docs-organizer"));
  const childPids = children.map((child) => child.pid);
  await shell.close();
  shell = null;
  await sleep(300);
  checks["extension_sidecar_exits_with_shell"] = sidecars.length > 0 && childPids.every((pid) => !alive(pid));

  const passed = Object.values(checks).every(Boolean);
  const result = {
    scenario: "WP-10-electron-docs-organizer",
    surface: "desktop-electron (real Electron shell + Go desktop service + organizer sidecar)",
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    checks,
    passed,
    summaryHash,
    planText,
    sidecarProcesses: sidecars.length,
    shell: { ...shellInfo, childProcesses: children.length },
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = { scenario: "WP-10-electron-docs-organizer", error: String(error?.stack || error), checks, errors };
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
