#!/usr/bin/env node
// End-to-end WP-12 verification through the genuine legacy v0.0.16 Electron
// GUI: build the released v0.0.16 Electron shell/frontend/service from the git
// tag, create a two-turn session in the real old GUI through Playwright, then
// migrate that real old home with the current copy-only migrator, launch the
// current Electron shell on the migrated home, verify the old history restores
// and a new turn succeeds.
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const shellRoot = resolve(repo, "desktop/electron");
const requireElectron = createRequire(resolve(shellRoot, "package.json"));
const { _electron: electron } = requireElectron("playwright");
let packagedApp = process.env.DEEPZORA_PACKAGED_APP ? resolve(process.env.DEEPZORA_PACKAGED_APP) : "";
let executablePath = process.env.DEEPZORA_TEST_ELECTRON || requireElectron("electron");
const legacyElectronExecutable = process.env.DEEPZORA_LEGACY_ELECTRON || requireElectron("electron");

const args = process.argv.slice(2);
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-12/evidence/legacy-electron-gui-v0016");
let legacyTag = "desktop-v0.0.16";
let officialModules = false;
for (let i = 0; i < args.length; i += 1) {
  if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
  else if (args[i] === "--packaged-app") packagedApp = resolve(args[i + 1]);
  else if (args[i] === "--legacy-tag") legacyTag = args[i + 1];
  else if (args[i] === "--official-modules") officialModules = true;
}
const packaged = Boolean(packagedApp);
if (packaged) {
  executablePath = packagedApp;
  if (!existsSync(packagedApp)) throw new Error("packaged app executable not found: " + packagedApp);
}
mkdirSync(evidence, { recursive: true });

const root = mkdtempSync(join(tmpdir(), "deepzora-wp12-legacy-gui-"));
const oldHome = join(root, "old-home");
const newHome = join(root, "new-home");
const migWork = join(root, "migration-work");
const workspace = resolve(root, "workspace");
const oldWorktree = join(root, "legacy-worktree");
mkdirSync(oldHome, { recursive: true });
mkdirSync(workspace, { recursive: true });

const sleep = (ms) => new Promise((wait) => setTimeout(wait, ms));
const sha256 = (data) => createHash("sha256").update(data).digest("hex");
const fileSha = (path) => sha256(readFileSync(path));
function canonicalJSON(value) {
  if (Array.isArray(value)) return "[" + value.map(canonicalJSON).join(",") + "]";
  if (value && typeof value === "object") {
    return "{" + Object.keys(value).sort().map((key) => JSON.stringify(key) + ":" + canonicalJSON(value[key])).join(",") + "}";
  }
  return JSON.stringify(value);
}
function snapshotTree(base, skip = new Set()) {
  const out = {};
  const walk = (dir) => {
    for (const name of readdirSync(dir).sort()) {
      const path = join(dir, name);
      const rel = relative(base, path).split(sep).join("/");
      if (skip.has(rel)) continue;
      const info = statSync(path);
      if (info.isDirectory()) walk(path);
      else if (info.isFile()) out[rel] = { sha256: fileSha(path), mode: info.mode & 0o777, size: info.size };
    }
  };
  walk(base);
  return out;
}
async function until(predicate, label, timeout = 60000, interval = 150) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await sleep(interval);
  }
  throw new Error("condition timed out: " + label);
}
function processTable(pid) {
  if (process.platform === "win32") return [];
  const rows = execFileSync("ps", ["-axo", "pid=,ppid=,command="], { encoding: "utf8" }).split(String.fromCharCode(10));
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

function buildLegacyArtifacts() {
  const legacyCommit = execFileSync("git", ["rev-parse", legacyTag + "^{commit}"], { cwd: repo, encoding: "utf8" }).trim();
  execFileSync("git", ["worktree", "add", "--detach", oldWorktree, legacyTag], { cwd: repo, stdio: "pipe" });
  const desktopDir = join(oldWorktree, "desktop");
  execFileSync("pnpm", ["install", "--offline", "--frozen-lockfile"], {
    cwd: desktopDir, env: { ...process.env, ELECTRON_SKIP_BINARY_DOWNLOAD: "1" }, stdio: "pipe", timeout: 180000,
  });
  execFileSync("pnpm", ["--filter", "deepzora-desktop-shell", "build"], { cwd: desktopDir, stdio: "pipe", timeout: 180000 });
  execFileSync("pnpm", ["--filter", "deepzora-desktop-frontend", "build:electron"], { cwd: desktopDir, stdio: "pipe", timeout: 240000 });
  const service = join(root, "deepzora-v0.0.16-desktop-service");
  execFileSync("go", ["build", "-o", service, "./cmd/desktop"], { cwd: desktopDir, stdio: "pipe", timeout: 300000 });
  const contractRaw = JSON.parse(readFileSync(join(desktopDir, "electron", "dist", "desktopContract.json"), "utf8"));
  const storedDigest = contractRaw.digest;
  delete contractRaw.digest;
  const digest = "sha256:" + sha256(canonicalJSON(contractRaw));
  return { legacyCommit, service, shellRoot: join(desktopDir, "electron"), digest, storedDigest, protocolVersion: contractRaw.protocolVersion, commands: Array.isArray(contractRaw.commands) ? contractRaw.commands.length : 0 };
}

function buildCurrentService(out) {
  execFileSync("go", ["build", "-o", out, "./cmd/desktop"], { cwd: join(repo, "desktop"), stdio: "pipe", timeout: 300000 });
}

const requests = [];
const server = createServer(async (request, response) => {
  if (request.method !== "POST") {
    response.writeHead(200, { "Content-Type": "application/json" });
    response.end(JSON.stringify({ data: [{ id: "test", object: "model" }] }));
    return;
  }
  const chunks = [];
  for await (const chunk of request) chunks.push(chunk);
  const payload = JSON.parse(Buffer.concat(chunks).toString("utf8"));
  const messages = Array.isArray(payload.messages) ? payload.messages : [];
  let userIndex = -1;
  for (let i = 0; i < messages.length; i += 1) if (messages[i]?.role === "user") userIndex = i;
  const user = userIndex >= 0 ? String(messages[userIndex].content || "") : "";
  const marker = /LEGACY_GUI_[A-Z_0-9]+|MIGRATED_AFTER/.exec(user)?.[0] || null;
  requests.push({ index: requests.length, marker, messageCount: messages.length });
  const reply = marker === "LEGACY_GUI_BEFORE" ? "LEGACY_GUI_REPLY_1"
    : marker === "LEGACY_GUI_SECOND" ? "LEGACY_GUI_REPLY_2"
    : marker === "MIGRATED_AFTER" ? "LEGACY_GUI_AFTER_REPLY" : "LEGACY_GUI_UNEXPECTED";
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  response.write("data: " + JSON.stringify({ choices: [{ index: 0, delta: { content: reply }, finish_reason: "stop" }] }) + "\n\n");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));

const errors = [];
const oldErrors = [];
const consoleMessages = [];
const checks = {};
let shell;
let page;
let oldShell;
let oldPage;
let legacy = {};
let oldHomeFiles = {};
let oldHomeSnapshot = {};
let migrationStdout = "";
let migrationStderr = "";
let oldShellInfo = {};
let currentShellInfo = {};
let legacySessionId = "";
let legacyTabId = "";
let createdOperation = "";
let oldChildPids = [];
const invoke = (name, invokeArgs = []) => page.evaluate(({ name, invokeArgs }) => window.deepzoraDesktop.invoke(name, invokeArgs), { name, invokeArgs });
const oldInvoke = (name, invokeArgs = []) => oldPage.evaluate(({ name, invokeArgs }) => window.deepzoraDesktop.invoke(name, invokeArgs), { name, invokeArgs });

async function launchShell({ executable, sourceRoot, env, onPage, errorBucket, timeout = 60000 }) {
  const launchArgs = sourceRoot
    ? [sourceRoot, `--user-data-dir=${env.DEEPZORA_USER_DATA_FIXTURE}`]
    : [`--user-data-dir=${env.DEEPZORA_USER_DATA_FIXTURE}`];
  const launched = await electron.launch({
    executablePath: executable,
    args: launchArgs,
    env,
    timeout,
  });
  const launchedPage = await launched.firstWindow();
  launchedPage.on("pageerror", (error) => errorBucket.push(error.message));
  launchedPage.on("console", (message) => consoleMessages.push(message.type() + ": " + message.text()));
  await launchedPage.waitForURL("deepzora://app/index.html", { waitUntil: "domcontentloaded", timeout: 60000 });
  await launchedPage.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await launchedPage.keyboard.press("Escape");
  await launchedPage.waitForFunction(() => {
    const splash = document.querySelector(".startup-splash");
    if (!splash || !splash.getClientRects().length) return true;
    const style = getComputedStyle(splash);
    return style.visibility === "hidden" || Number(style.opacity) === 0;
  }, null, { timeout: 30000 });
  await sleep(250);
  const info = await launchedPage.evaluate(() => ({
    url: location.href,
    contractDigest: window.deepzoraDesktop.contract.digest,
    commands: window.deepzoraDesktop.contract.commands?.length ?? window.deepzoraDesktop.contract.commands,
    protocolVersion: window.deepzoraDesktop.contract.protocolVersion,
    hasNodeGlobals: typeof window.require !== "undefined" || typeof window.process !== "undefined",
  }));
  return { launched, launchedPage, info };
}

let started = Date.now();
try {
  started = Date.now();
  // 1. Build the real v0.0.16 Electron shell, frontend and desktop service.
  legacy = buildLegacyArtifacts();
  checks["legacy_electron_built"] = existsSync(join(legacy.shellRoot, "dist", "main.cjs"))
    && existsSync(join(oldWorktree, "desktop", "frontend", "dist", "index.html"))
    && existsSync(legacy.service)
    && legacy.digest === legacy.storedDigest && legacy.protocolVersion === 11 && legacy.commands === 563;

  writeFileSync(join(oldHome, "config.toml"), `default_model = "legacy-gui/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "legacy-gui"
kind = "openai"
base_url = "http://127.0.0.1:${server.address().port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_LEGACY_GUI_KEY"
`, "utf8");
writeFileSync(join(oldHome, ".env"), "DEEPZORA_LEGACY_GUI_KEY=fixture-only\n", "utf8");
chmodSync(join(oldHome, ".env"), 0o600);

  // 2. Launch the genuine old Electron GUI and drive a two-turn session.
  const oldEnv = {
    ...process.env,
    DEEPZORA_HOME: oldHome,
    DEEPZORA_STATE_HOME: oldHome,
    DEEPZORA_CACHE_HOME: join(root, "old-cache"),
    DEEPZORA_DEV: "1",
    DEEPZORA_DESKTOP_SERVICE: legacy.service,
    DEEPZORA_USER_DATA_FIXTURE: join(root, "old-electron-user-data"),
  };
  const oldLaunched = await launchShell({ executable: legacyElectronExecutable, sourceRoot: legacy.shellRoot, env: oldEnv, errorBucket: oldErrors });
  oldShell = oldLaunched.launched;
  oldPage = oldLaunched.launchedPage;
  oldShellInfo = oldLaunched.info;
  checks["legacy_electron_gui_launched"] = oldShellInfo.url.startsWith("deepzora://app/index.html")
    && oldShellInfo.contractDigest === legacy.digest && oldShellInfo.commands === 563 && oldShellInfo.hasNodeGlobals === false;
  await until(async () => { try { return typeof (await oldInvoke("Version")) === "string"; } catch { return false; } }, "legacy desktop service ready");
  await oldInvoke("SetDesktopLanguage", ["en"]);
  createdOperation = "wp12-legacy-gui";
  await oldInvoke("BeginManualSessionCreation", [{ operationId: createdOperation, scope: "project", workspaceRoot: workspace }], 30000);
  await until(async () => {
    const creation = await oldInvoke("GetManualSessionCreation", [createdOperation]);
    if (creation.phase === "failed") throw new Error("legacy GUI session creation failed: " + (creation.error || ""));
    return creation.phase === "ready";
  }, "legacy GUI manual session creation", 60000, 250);
  const creation = await oldInvoke("GetManualSessionCreation", [createdOperation]);
  legacySessionId = creation.ref?.sessionId || "";
  const oldTabs = await oldInvoke("ListTabs");
  const oldTab = oldTabs.find((tab) => tab.sessionId === legacySessionId);
  if (!oldTab?.id) throw new Error("legacy GUI tab missing for " + legacySessionId);
  legacyTabId = oldTab.id;
  await oldInvoke("SetActiveTab", [legacyTabId]);
  await oldPage.reload({ waitUntil: "domcontentloaded" });
  await oldPage.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await oldPage.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  for (const [prompt, reply] of [["LEGACY_GUI_BEFORE prompt", "LEGACY_GUI_REPLY_1"], ["LEGACY_GUI_SECOND prompt", "LEGACY_GUI_REPLY_2"]]) {
    const before = requests.length;
    await oldPage.locator("#composer-input").fill(prompt);
    await oldPage.locator(".composer__btn--send").click();
    await oldPage.getByText(reply, { exact: true }).waitFor({ timeout: 60000 });
    await until(async () => requests.length > before && !(await oldInvoke("ListTabs")).find((tab) => tab.id === legacyTabId)?.running, "legacy GUI turn finished " + reply);
  }
  checks["legacy_gui_created_two_turn_session"] = requests.length === 2
    && await oldPage.getByText("LEGACY_GUI_REPLY_1", { exact: true }).isVisible()
    && await oldPage.getByText("LEGACY_GUI_REPLY_2", { exact: true }).isVisible();
  await sleep(500);
  await oldPage.screenshot({ path: join(evidence, "old-session.png") });
  const oldPid = oldShell.process().pid;
  oldChildPids = processTable(oldPid).map((child) => child.pid);
  await oldShell.close();
  oldShell = null;
  await sleep(500);
  checks["legacy_shell_children_exit"] = oldChildPids.length > 0 && oldChildPids.every((pid) => !alive(pid));

  const legacyLayoutFiles = [
    `desktop-sessions-v5/by-id/${legacySessionId}/events.frames`,
    `desktop-sessions-v5/by-id/${legacySessionId}/manifest.json`,
    "desktop/session-ui-v1.sqlite",
    "desktop/workspace-state-v1.json",
    "desktop-tabs.json",
    ".env",
    "config.toml",
  ];
  checks["legacy_gui_wrote_real_v016_layout"] = legacyLayoutFiles.every((rel) => existsSync(join(oldHome, rel)));

  // Synthetic durable usage markers make the migration exercise automatic
  // official-module installation on top of the genuine legacy GUI home.
  if (officialModules) {
    const marker = (rel, body, mode = 0o644) => {
      const path = join(oldHome, rel);
      mkdirSync(dirname(path), { recursive: true });
      writeFileSync(path, body);
      chmodSync(path, mode);
    };
    marker("team/roster.json", '{"agents":[{"id":"a-1","name":"Chief"}],"groups":[]}\n');
    marker("bot-channels/connections.json", '[{"id":"bot-1","name":"Bot","provider":"telegram"}]\n', 0o600);
    marker("heartbeat-tasks.json", '{"tasks":[{"id":"task-1","enabled":true}]}\n');
    marker("browser/profile/Default/Cookies", "cookie-data");
  }

  // 3. Migrate the genuine old home with the current migrator.
  oldHomeSnapshot = snapshotTree(oldHome);
  oldHomeFiles = oldHomeSnapshot;
  const oldLockFiles = Object.keys(oldHomeFiles).filter((rel) => rel.endsWith(".lock"));
  const copiedFiles = Object.keys(oldHomeFiles).filter((rel) => !rel.endsWith(".lock"));
  const migrateBin = join(root, "deepzora-migrate");
  execFileSync("go", ["build", "-o", migrateBin, "./cmd/deepzora-migrate"], { cwd: repo, stdio: "pipe" });
  const baseArgs = [migrateBin, "-source", oldHome, "-target", newHome, "-work", migWork];
  const planProc = spawnSync(baseArgs[0], [...baseArgs.slice(1), "-action", "plan"], { encoding: "utf8" });
  let planDoc = {};
  try { planDoc = JSON.parse(planProc.stdout || "{}"); } catch {}
  const planKinds = Object.fromEntries((planDoc.items || []).map((item) => [item.path, item.kind]));
  const expectedKinds = {
    [`desktop-sessions-v5/by-id/${legacySessionId}/events.frames`]: "sessions",
    [`desktop-sessions-v5/by-id/${legacySessionId}/manifest.json`]: "sessions",
    "desktop/session-ui-v1.sqlite": "sessions",
    "desktop/workspace-state-v1.json": "sessions",
    "desktop-tabs.json": "sessions",
  };
  const usage = planDoc.usage || {};
  const optionalUsage = ["teamRoster", "botChannels", "heartbeatTasks", "browserProfile", "plugins", "pendingApprovals"];
  const realLegacyUsage = Object.fromEntries(optionalUsage.map((key) => [key, Boolean(usage[key])]));
  checks["migration_plan_classifies_real_gui_layout"] = planProc.status === 0 && !existsSync(migWork)
    && Object.entries(expectedKinds).every(([rel, kind]) => planKinds[rel] === kind);
  const usedModuleKeys = ["teamRoster", "botChannels", "heartbeatTasks", "browserProfile"];
  if (officialModules) {
    checks["migration_plan_flags_used_modules"] = usedModuleKeys.every((key) => realLegacyUsage[key])
      && !realLegacyUsage.plugins && !realLegacyUsage.pendingApprovals;
  } else {
    checks["migration_plan_unused_modules_not_flagged"] = optionalUsage.every((key) => !realLegacyUsage[key]);
  }
  writeFileSync(join(evidence, "legacy-plan.json"), JSON.stringify(planDoc, null, 2) + "\n");
  writeFileSync(join(evidence, "old-home-files.json"), JSON.stringify(oldHomeFiles, null, 2) + "\n");

  let officialRepo = "";
  let officialPublicKey = "";
  const officialResultPath = join(root, "official-result.json");
  const migrationArgs = [...baseArgs.slice(1), "-action", "run"];
  if (officialModules) {
    officialRepo = join(root, "official-repo");
    officialPublicKey = join(root, "official.pub");
    execFileSync("go", ["run", "./cmd/build-official-modules", "--out", officialRepo, "--public-key-out", officialPublicKey, "--index-out", join(officialRepo, "official-index.json")], {
      cwd: repo, stdio: "pipe", env: { ...process.env, GOWORK: "off" }, timeout: 180000,
    });
    migrationArgs.push("-official-repo", officialRepo, "-official-public-keys", officialPublicKey, "-official-engine-version", "0.1.0", "-official-result", officialResultPath);
  }
  const migration = spawnSync(baseArgs[0], migrationArgs, { encoding: "utf8" });
  migrationStdout = migration.stdout || "";
  migrationStderr = migration.stderr || "";
  let migrationDoc = {};
  try { migrationDoc = JSON.parse(migrationStdout); } catch {}
  const manifestPath = join(migWork, "manifest.json");
  const manifest = existsSync(manifestPath) ? JSON.parse(readFileSync(manifestPath, "utf8")) : {};
  checks["migration_completed"] = migration.status === 0 && manifest.stage === "completed"
    && migrationDoc.stage === "completed";
  const copyMismatches = [];
  for (const rel of copiedFiles) {
    const target = join(newHome, rel);
    if (!existsSync(target)) { copyMismatches.push("missing:" + rel); continue; }
    const sourceInfo = oldHomeFiles[rel];
    const targetMode = statSync(target).mode & 0o777;
    if (fileSha(target) !== sourceInfo.sha256 || targetMode !== sourceInfo.mode) {
      copyMismatches.push(`mismatch:${rel}:${targetMode.toString(8)}/${sourceInfo.mode.toString(8)}`);
    }
  }
  const lockCopied = oldLockFiles.filter((rel) => existsSync(join(newHome, rel)));
  checks["copy_preserves_bytes_modes_skips_locks"] = copiedFiles.length > 10 && copyMismatches.length === 0 && lockCopied.length === 0;
  const afterSource = snapshotTree(oldHome, new Set([".migration-legacy-writer.lock"]));
  checks["legacy_source_untouched_except_expected_writer_lock"] = JSON.stringify(afterSource) === JSON.stringify(oldHomeSnapshot)
    && existsSync(join(oldHome, ".migration-legacy-writer.lock"));
  let installedOfficial = [];
  if (officialModules) {
    const officialEntries = existsSync(officialResultPath) ? JSON.parse(readFileSync(officialResultPath, "utf8")) : [];
    installedOfficial = officialEntries.map((entry) => entry.descriptor?.id).filter(Boolean).sort();
    const expected = ["official/bots", "official/browser", "official/scheduler", "official/team"];
    const lockPath = join(newHome, "plugin-center.lock.json");
    const packagesPath = join(newHome, "plugin-packages.json");
    const lock = existsSync(lockPath) ? JSON.parse(readFileSync(lockPath, "utf8")) : {};
    const lockIds = (lock.entries || []).map((entry) => entry.descriptor?.id).filter(Boolean).sort();
    const packages = existsSync(packagesPath) ? JSON.parse(readFileSync(packagesPath, "utf8")) : {};
    const plugins = Object.fromEntries((packages.plugins || []).map((plugin) => [plugin.name, plugin]));
    const sources = ["browser", "team", "scheduler", "bots"].every((name) => plugins[name]?.source === `plugincenter:official/${name}` && plugins[name]?.enabled === true);
    const resources = ["browser", "team", "scheduler", "bots"].every((name) => existsSync(join(newHome, "plugins", name, "skills", `${name}-guide`, "SKILL.md")));
    checks["official_modules_installed_after_migration"] = migration.status === 0
      && JSON.stringify(installedOfficial) === JSON.stringify(expected)
      && JSON.stringify(lockIds) === JSON.stringify(expected)
      && officialEntries.every((entry) => entry.enabled === true)
      && sources && resources
      && !("coding" in plugins) && !existsSync(join(newHome, "plugins", "coding"));
  }

  // 4. Launch the current Electron shell on the migrated home and verify restore + new turn.
  let currentService = "";
  if (!packaged) {
    currentService = join(root, "deepzora-desktop-service");
    buildCurrentService(currentService);
  }
  const newEnv = {
    ...process.env,
    DEEPZORA_HOME: newHome,
    DEEPZORA_STATE_HOME: newHome,
    DEEPZORA_CACHE_HOME: join(root, "new-cache"),
    DEEPZORA_USER_DATA_FIXTURE: join(root, "new-electron-user-data"),
    ...(packaged ? {} : { DEEPZORA_DEV: "1", DEEPZORA_DESKTOP_SERVICE: currentService }),
  };
  const newLaunched = await launchShell({
    executable: packaged ? packagedApp : executablePath,
    sourceRoot: packaged ? undefined : shellRoot,
    env: {
      ...newEnv,
      ...(packaged ? {} : { DEEPZORA_DESKTOP_SERVICE: currentService }),
    },
    errorBucket: errors,
  });
  shell = newLaunched.launched;
  page = newLaunched.launchedPage;
  currentShellInfo = newLaunched.info;
  checks["current_electron_launched"] = currentShellInfo.url.startsWith("deepzora://app/index.html")
    && currentShellInfo.contractDigest.startsWith("sha256:") && currentShellInfo.hasNodeGlobals === false;
  let restoredTabId = "";
  await until(async () => {
    const tabs = await invoke("ListTabs");
    const restored = tabs.find((tab) => tab.sessionId === legacySessionId);
    if (restored) restoredTabId = restored.id;
    return Boolean(restored);
  }, "migrated legacy GUI session tab restored", 30000);
  await invoke("SetActiveTab", [restoredTabId]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  await page.getByText("LEGACY_GUI_REPLY_1", { exact: true }).waitFor({ timeout: 30000 });
  await page.getByText("LEGACY_GUI_REPLY_2", { exact: true }).waitFor({ timeout: 30000 });
  checks["migrated_legacy_gui_history_visible"] = await page.getByText("LEGACY_GUI_REPLY_1", { exact: true }).isVisible()
    && await page.getByText("LEGACY_GUI_REPLY_2", { exact: true }).isVisible();
  await sleep(500);
  await page.screenshot({ path: join(evidence, "migrated-history.png") });
  await page.locator("#composer-input").fill("MIGRATED_AFTER prompt");
  await page.locator(".composer__btn--send").click();
  await page.getByText("LEGACY_GUI_AFTER_REPLY", { exact: true }).waitFor({ timeout: 60000 });
  await until(async () => !(await invoke("ListTabs")).find((tab) => tab.id === restoredTabId)?.running, "post-migration turn finished");
  checks["migrated_legacy_gui_session_accepts_new_turn"] = await page.getByText("LEGACY_GUI_AFTER_REPLY", { exact: true }).isVisible();
  if (officialModules) {
    const modules = await invoke("Modules");
    const byId = Object.fromEntries(modules.map((module) => [module.id, module]));
    checks["current_shell_reports_official_modules"] = ["browser", "team", "scheduler", "bots"].every((id) =>
      byId[id]?.installed === true && byId[id]?.enabled === true && byId[id]?.source === `plugincenter:official/${id}`)
      && byId.coding?.installed === true && byId.coding?.enabled === true && byId.coding?.source === "builtin";
    writeFileSync(join(evidence, "modules.json"), JSON.stringify(modules, null, 2) + "\n");
  }
  checks["requests_expected"] = requests.length === 3;
  checks["no_page_errors"] = errors.length === 0 && oldErrors.length === 0;
  await sleep(300);
  await page.screenshot({ path: join(evidence, "migrated-new-turn.png") });

  const shellPid = shell.process().pid;
  const currentChildren = processTable(shellPid).map((child) => child.pid);
  await shell.close();
  shell = null;
  await sleep(300);
  checks["current_service_child_exits_with_shell"] = currentChildren.length > 0 && currentChildren.every((pid) => !alive(pid));

  const passed = Object.values(checks).every(Boolean);
  const result = {
    scenario: "WP-12-legacy-v016-electron-gui-migration",
    surface: "legacy v0.0.16 Electron shell + legacy desktop service + current deepzora-migrate CLI + current Electron shell + local SSE fixture",
    packaged,
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    checks,
    passed,
    legacy: {
      tag: legacyTag, commit: legacy.legacyCommit, protocolVersion: legacy.protocolVersion,
      contractDigest: legacy.digest, commands: legacy.commands, sessionId: legacySessionId,
      tabId: legacyTabId, layoutFiles: legacyLayoutFiles, shell: oldShellInfo,
    },
    migration: {
      stage: manifest.stage || migrationDoc.stage || "", copiedFiles: copiedFiles.length,
      skippedLocks: oldLockFiles, sourceFiles: Object.keys(oldHomeFiles).length, planUsage: realLegacyUsage,
      officialModules, installedOfficial,
    },
    requests: requests.length,
    shell: currentShellInfo,
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  if (migrationStdout) writeFileSync(join(evidence, "migration-stdout.json"), migrationStdout);
  writeFileSync(join(evidence, "migration-stderr.txt"), migrationStderr);
  if (existsSync(manifestPath)) cpSync(manifestPath, join(evidence, "manifest.json"));
  writeFileSync(join(evidence, "model-requests.json"), JSON.stringify(requests, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify({ old: oldErrors, current: errors }, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = {
    scenario: "WP-12-legacy-v016-electron-gui-migration",
    error: String(error?.stack || error),
    checks,
    errors,
    oldErrors,
    requests: requests.length,
    legacy,
  };
  writeFileSync(join(evidence, "failure.json"), JSON.stringify(failure, null, 2) + "\n");
  for (const [label, currentPage] of [["old", oldPage], ["current", page]]) {
    if (!currentPage) continue;
    try {
      await currentPage.screenshot({ path: join(evidence, `failure-${label}.png`) });
      writeFileSync(join(evidence, `failure-${label}-page.txt`), await currentPage.locator("body").innerText());
    } catch {}
  }
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify({ old: oldErrors, current: errors }, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(failure, null, 2));
  process.exitCode = 1;
} finally {
  if (oldShell) { try { await oldShell.close(); } catch {} }
  if (shell) { try { await shell.close(); } catch {} }
  try { execFileSync("git", ["worktree", "remove", "--force", oldWorktree], { cwd: repo, stdio: "pipe" }); } catch {}
  server.close();
}
