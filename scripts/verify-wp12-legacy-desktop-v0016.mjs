#!/usr/bin/env node
// End-to-end WP-12 verification with a genuine legacy v0.0.16 desktop data
// directory: build the released v0.0.16 desktop service from its git tag, drive
// it over the real host RPC protocol to create a two-turn session, migrate that
// real home with the current copy-only migrator, then launch the current
// Electron shell on the migrated home and verify the legacy history restores
// and a new turn succeeds.
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve, sep } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const shellRoot = resolve(repo, "desktop/electron");
const requireElectron = createRequire(resolve(shellRoot, "package.json"));
const { _electron: electron } = requireElectron("playwright");
let packagedApp = process.env.DEEPZORA_PACKAGED_APP ? resolve(process.env.DEEPZORA_PACKAGED_APP) : "";
let executablePath = process.env.DEEPZORA_TEST_ELECTRON || requireElectron("electron");

const args = process.argv.slice(2);
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-12/evidence/legacy-desktop-v0016");
let legacyTag = "desktop-v0.0.16";
for (let i = 0; i < args.length; i += 1) {
  if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
  else if (args[i] === "--packaged-app") packagedApp = resolve(args[i + 1]);
  else if (args[i] === "--legacy-tag") legacyTag = args[i + 1];
}
const packaged = Boolean(packagedApp);
if (packaged) {
  executablePath = packagedApp;
  if (!existsSync(packagedApp)) throw new Error("packaged app executable not found: " + packagedApp);
}
mkdirSync(evidence, { recursive: true });

const root = mkdtempSync(join(tmpdir(), "deepzora-wp12-legacy-desktop-"));
const oldHome = join(root, "old-home");
const newHome = join(root, "new-home");
const migWork = join(root, "migration-work");
const workspace = resolve(root, "workspace");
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

class LegacyDesktopHost {
  constructor(binary, cwd, env) {
    this.child = spawn(binary, ["--host-rpc"], { cwd, env, stdio: ["pipe", "pipe", "pipe"] });
    this.pending = new Map();
    this.events = [];
    this.stderrLines = [];
    this.badLines = [];
    this.nextId = 1;
    this.exit = null;
    this.exited = new Promise((resolveExit) => {
      this.child.on("exit", (code, signal) => {
        this.exit = { code, signal };
        for (const { reject, timer } of this.pending.values()) {
          clearTimeout(timer);
          reject(new Error("legacy desktop service exited before answering"));
        }
        this.pending.clear();
        resolveExit(this.exit);
      });
    });
    this.child.stderr.on("data", (chunk) => this.stderrLines.push(chunk.toString("utf8")));
    const lines = createInterface({ input: this.child.stdout });
    lines.on("line", (line) => this.onLine(line));
  }
  send(message) {
    this.child.stdin.write(JSON.stringify(message) + "\n");
  }
  onLine(line) {
    const trimmed = line.trim();
    if (!trimmed) return;
    let message;
    try { message = JSON.parse(trimmed); } catch { this.badLines.push(trimmed); return; }
    if (message.method && message.id !== undefined && message.id !== null) {
      this.respondHost(message);
      return;
    }
    if (message.method) { this.events.push(message); return; }
    if (message.id === undefined || !this.pending.has(message.id)) return;
    const pending = this.pending.get(message.id);
    this.pending.delete(message.id);
    clearTimeout(pending.timer);
    if (message.error) pending.reject(new Error(pending.method + ": " + JSON.stringify(message.error)));
    else pending.resolve(message.result);
  }
  respondHost(message) {
    const method = String(message.method || "");
    let result = {};
    if (method === "host/window.isMaximised" || method === "host/window.isMinimised") result = { value: false };
    else if (method === "host/screen.list") result = { screens: [{ x: 0, y: 0, width: 1440, height: 900, scale: 2, primary: true }] };
    else if (method === "host/tray.ensure") result = { ready: false, reason: "verification fixture" };
    else if (method.startsWith("host/dialog.")) result = { path: "", paths: [], button: "" };
    this.send({ jsonrpc: "2.0", id: message.id, result });
  }
  request(method, params, timeout = 30000) {
    const id = this.nextId;
    this.nextId += 1;
    return new Promise((resolveRequest, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error("legacy desktop request timed out: " + method));
      }, timeout);
      this.pending.set(id, { resolve: resolveRequest, reject, timer, method });
      this.send({ jsonrpc: "2.0", id, method, params: params ?? {} });
    });
  }
  invoke(method, invokeArgs = [], timeout = 30000) {
    return this.request("desktop/invoke", { method, args: invokeArgs }, timeout);
  }
  async shutdown() {
    let result = null;
    try {
      result = await this.request("desktop/shutdown", { requestId: "wp12-legacy-desktop-shutdown", reason: "quit" }, 20000);
    } catch (error) {
      this.shutdownError = String(error);
    }
    try { this.child.stdin.end(); } catch {}
    await Promise.race([this.exited, sleep(15000)]);
    if (!this.exit) {
      try { this.child.kill("SIGTERM"); } catch {}
      await Promise.race([this.exited, sleep(5000)]);
    }
    return result;
  }
}

function buildLegacyDesktop(binaryPath, contractDir) {
  const legacyCommit = execFileSync("git", ["rev-parse", legacyTag + "^{commit}"], { cwd: repo, encoding: "utf8" }).trim();
  const worktree = join(root, "legacy-worktree");
  execFileSync("git", ["worktree", "add", "--detach", worktree, legacyTag], { cwd: repo, stdio: "pipe" });
  try {
    execFileSync("go", ["build", "-o", binaryPath, "./cmd/desktop"], { cwd: join(worktree, "desktop"), stdio: "pipe" });
    execFileSync(binaryPath, ["-emit-contract", contractDir], { cwd: join(worktree, "desktop"), stdio: "pipe" });
  } finally {
    execFileSync("git", ["worktree", "remove", "--force", worktree], { cwd: repo, stdio: "pipe" });
  }
  const contract = JSON.parse(readFileSync(join(contractDir, "desktopContract.generated.json"), "utf8"));
  return { legacyCommit, digest: "sha256:" + sha256(canonicalJSON(contract)), protocolVersion: contract.protocolVersion };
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
  const marker = /LEGACY_DESKTOP_[A-Z_0-9]+|MIGRATED_AFTER/.exec(user)?.[0] || null;
  requests.push({ index: requests.length, marker, messageCount: messages.length });
  const reply = marker === "LEGACY_DESKTOP_BEFORE" ? "LEGACY_DESKTOP_REPLY_1"
    : marker === "LEGACY_DESKTOP_SECOND" ? "LEGACY_DESKTOP_REPLY_2"
    : marker === "MIGRATED_AFTER" ? "LEGACY_DESKTOP_AFTER_REPLY" : "LEGACY_DESKTOP_UNEXPECTED";
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  response.write("data: " + JSON.stringify({ choices: [{ index: 0, delta: { content: reply }, finish_reason: "stop" }] }) + "\n\n");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));

const errors = [];
const consoleMessages = [];
const checks = {};
let shell;
let page;
let legacy;
let legacyInfo = {};
let oldHomeFiles = {};
let migrationStdout = "";
let migrationStderr = "";
let legacyHistory = null;
let legacyShutdownResult = null;
let shellInfoNew = {};
let legacySessionId = "";
let legacyTabId = "";
const invoke = (name, invokeArgs = []) => page.evaluate(({ name, invokeArgs }) => window.deepzoraDesktop.invoke(name, invokeArgs), { name, invokeArgs });

async function launchCurrent(home, cacheRoot, userDataRoot) {
  shell = await electron.launch({
    executablePath,
    args: packaged ? [`--user-data-dir=${userDataRoot}`] : [shellRoot, `--user-data-dir=${userDataRoot}`],
    env: {
      ...process.env,
      DEEPZORA_HOME: home,
      DEEPZORA_STATE_HOME: home,
      DEEPZORA_CACHE_HOME: cacheRoot,
      ...(packaged ? {} : { DEEPZORA_DEV: "1", DEEPZORA_DESKTOP_SERVICE: legacyInfo.currentService }),
    },
    timeout: 60000,
  });
  page = await shell.firstWindow();
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => consoleMessages.push(message.type() + ": " + message.text()));
  await page.waitForURL("deepzora://app/index.html", { waitUntil: "domcontentloaded", timeout: 60000 });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await until(async () => { try { return typeof (await invoke("Version")) === "string"; } catch { return false; } }, "desktop service ready");
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => {
    const splash = document.querySelector(".startup-splash");
    if (!splash || !splash.getClientRects().length) return true;
    const style = getComputedStyle(splash);
    return style.visibility === "hidden" || Number(style.opacity) === 0;
  }, null, { timeout: 30000 });
  await sleep(250);
  return page.evaluate(() => ({
    url: location.href,
    contractDigest: window.deepzoraDesktop.contract.digest,
    commands: window.deepzoraDesktop.contract.commands.length,
    protocolVersion: window.deepzoraDesktop.contract.protocolVersion,
    hasNodeGlobals: typeof window.require !== "undefined" || typeof window.process !== "undefined",
  }));
}

let started = Date.now();
try {
  started = Date.now();
  // 1. Build the released v0.0.16 desktop service and emit its contract.
  const legacyBinary = join(root, "deepzora-v0.0.16-desktop");
  const contractDir = join(root, "legacy-contract");
  mkdirSync(contractDir, { recursive: true });
  const built = buildLegacyDesktop(legacyBinary, contractDir);
  legacyInfo = { ...built, binary: legacyBinary };
  checks["legacy_service_built_and_contract_emitted"] = existsSync(legacyBinary)
    && built.protocolVersion === 11 && built.digest.startsWith("sha256:") && built.legacyCommit.length === 40;

  // 2. Write old-home config with the local SSE fixture provider.
  writeFileSync(join(oldHome, "config.toml"), `default_model = "legacy-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "legacy-smoke"
kind = "openai"
base_url = "http://127.0.0.1:${server.address().port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_LEGACY_DESKTOP_KEY"
`, "utf8");
writeFileSync(join(oldHome, ".env"), "DEEPZORA_LEGACY_DESKTOP_KEY=fixture-only\n", "utf8");
chmodSync(join(oldHome, ".env"), 0o600);

  legacy = new LegacyDesktopHost(legacyBinary, workspace, {
    ...process.env,
    DEEPZORA_HOME: oldHome,
    DEEPZORA_STATE_HOME: oldHome,
    DEEPZORA_CACHE_HOME: join(root, "old-cache"),
  });
  const hello = await legacy.request("desktop/hello", {
    protocolVersion: built.protocolVersion,
    contractDigest: built.digest,
    build: { version: "dev", channel: "stable", commit: "" },
    host: { name: "electron", version: "wp12-legacy-fixture", chrome: "", platform: process.platform, arch: process.arch },
    instance: { home: resolve(oldHome), dev: true },
  }, 15000);
  checks["legacy_host_rpc_hello"] = hello.protocolVersion === built.protocolVersion && hello.contractDigest === built.digest;
  await legacy.request("desktop/start", {}, 60000);
  await legacy.request("desktop/domReady", {}, 15000);
  await legacy.invoke("SetDesktopLanguage", ["en"], 15000);
  const operationID = "wp12-legacy-desktop";
  await legacy.invoke("BeginManualSessionCreation", [{ operationId: operationID, scope: "project", workspaceRoot: workspace }], 30000);
  let creation = null;
  await until(async () => {
    creation = await legacy.invoke("GetManualSessionCreation", [operationID], 15000);
    if (creation?.phase === "failed") throw new Error("legacy manual creation failed: " + (creation.error || ""));
    return creation?.phase === "ready";
  }, "legacy manual session creation", 60000, 250);
  legacySessionId = creation.ref?.sessionId || "";
  const tabs = await legacy.invoke("ListTabs", [], 15000);
  const legacyTab = tabs.find((tab) => tab.sessionId === legacySessionId);
  if (!legacyTab?.id) throw new Error("legacy tab missing for session " + legacySessionId);
  legacyTabId = legacyTab.id;
  await legacy.invoke("SetActiveTab", [legacyTabId], 15000);

  const readLegacyHistory = () => legacy.invoke("ReadSessionHistory", [{ hostId: "local", sessionId: legacySessionId }, "", 32], 20000);
  async function submitLegacyTurn(prompt, reply, submissionID) {
    const before = requests.length;
    await legacy.invoke("SubmitToTabWithID", [legacyTabId, prompt, submissionID], 20000);
    await until(async () => {
      if (requests.length <= before) return false;
      const history = await readLegacyHistory();
      const text = JSON.stringify(history);
      return text.includes(prompt) && text.includes(reply);
    }, "legacy desktop turn " + reply, 60000, 250);
  }
  await submitLegacyTurn("LEGACY_DESKTOP_BEFORE prompt", "LEGACY_DESKTOP_REPLY_1", "legacy-desktop-sub-1");
  await submitLegacyTurn("LEGACY_DESKTOP_SECOND prompt", "LEGACY_DESKTOP_REPLY_2", "legacy-desktop-sub-2");
  legacyHistory = await readLegacyHistory();
  const legacyHistoryText = JSON.stringify(legacyHistory);
  checks["legacy_desktop_created_two_turn_session"] = requests.length === 2 && legacySessionId.startsWith("desktop-manual-")
    && legacyHistoryText.includes("LEGACY_DESKTOP_REPLY_1") && legacyHistoryText.includes("LEGACY_DESKTOP_REPLY_2");

  const migrateBin = join(root, "deepzora-migrate");
  execFileSync("go", ["build", "-o", migrateBin, "./cmd/deepzora-migrate"], { cwd: repo, stdio: "pipe" });
  const baseArgs = [migrateBin, "-source", oldHome, "-target", newHome, "-work", migWork];
  const runningGuardWork = join(root, "mig-work-running-guard");
  const runningGuard = spawnSync(
    migrateBin,
    ["-source", oldHome, "-target", newHome, "-work", runningGuardWork, "-action", "run"],
    { encoding: "utf8" },
  );
  const runningGuardOutput = `${runningGuard.stdout || ""}\n${runningGuard.stderr || ""}`;
  const runningGuardRejected = runningGuard.status !== 0
    && /legacy writer is still active|legacy lock held/.test(runningGuardOutput)
    && !existsSync(newHome)
    && existsSync(oldHome);
  checks["migration_refuses_running_legacy_desktop_lock"] = runningGuardRejected;
  writeFileSync(
    join(evidence, "running-legacy-guard.json"),
    JSON.stringify({
      status: runningGuard.status,
      rejected: runningGuardRejected,
      stdout: runningGuard.stdout || "",
      stderr: runningGuard.stderr || "",
      targetCreated: existsSync(newHome),
    }, null, 2) + "\n",
  );

  legacyShutdownResult = await legacy.shutdown();
  legacyInfo.legacyExit = legacy.exit;
  legacyInfo.legacyStderr = legacy.stderrLines.slice();
  legacy = null;
  checks["legacy_desktop_shutdown_completed"] = Boolean(legacyShutdownResult?.completed)
    && legacyShutdownResult?.outcome === "success";
  checks["legacy_service_exited"] = Boolean(legacyInfo.legacyExit) && legacyInfo.legacyExit.code === 0;
  const legacySessionRel = `desktop-sessions-v5/by-id/${legacySessionId}/events.frames`;
  const legacyLayoutFiles = [
    legacySessionRel,
    `desktop-sessions-v5/by-id/${legacySessionId}/manifest.json`,
    "desktop/session-ui-v1.sqlite",
    "desktop/workspace-state-v1.json",
    "desktop-tabs.json",
    ".env",
    "config.toml",
  ];
  checks["legacy_desktop_wrote_real_v016_layout"] = legacyLayoutFiles.every((rel) => existsSync(join(oldHome, rel)));

  // 3. Snapshot the genuine old home before migration.
  oldHomeFiles = snapshotTree(oldHome, new Set([".migration-legacy-writer.lock"]));
  const oldLockFiles = Object.keys(oldHomeFiles).filter((rel) => rel.endsWith(".lock"));
  const copiedFiles = Object.keys(oldHomeFiles).filter((rel) => !rel.endsWith(".lock"));

  if (!packaged) {
    legacyInfo.currentService = join(root, "deepzora-desktop-service");
    execFileSync("go", ["build", "-o", legacyInfo.currentService, "./cmd/desktop"], { cwd: join(repo, "desktop"), stdio: "pipe" });
  }
  const planProc = spawnSync(baseArgs[0], [...baseArgs.slice(1), "-action", "plan"], { encoding: "utf8" });
  let planDoc = {};
  try { planDoc = JSON.parse(planProc.stdout || "{}"); } catch {}
  const planKinds = Object.fromEntries((planDoc.items || []).map((item) => [item.path, item.kind]));
  const expectedKinds = {
    [legacySessionRel]: "sessions",
    [`desktop-sessions-v5/by-id/${legacySessionId}/manifest.json`]: "sessions",
    "desktop/session-ui-v1.sqlite": "sessions",
    "desktop/workspace-state-v1.json": "sessions",
    "desktop-tabs.json": "sessions",
  };
  const usage = planDoc.usage || {};
  const optionalUsage = ["teamRoster", "botChannels", "heartbeatTasks", "browserProfile", "plugins", "pendingApprovals"];
  const realLegacyUsage = Object.fromEntries(optionalUsage.map((key) => [key, Boolean(usage[key])]));
  checks["migration_plan_classifies_real_desktop_layout"] = planProc.status === 0 && !existsSync(migWork)
    && Object.entries(expectedKinds).every(([rel, kind]) => planKinds[rel] === kind);
  checks["migration_plan_unused_modules_not_flagged"] = optionalUsage.every((key) => !realLegacyUsage[key]);
  writeFileSync(join(evidence, "legacy-plan.json"), JSON.stringify(planDoc, null, 2) + "\n");
  writeFileSync(join(evidence, "old-home-files.json"), JSON.stringify(oldHomeFiles, null, 2) + "\n");

  const migration = spawnSync(baseArgs[0], [...baseArgs.slice(1), "-action", "run"], { encoding: "utf8" });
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
    const source = join(oldHome, rel);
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
  checks["legacy_source_untouched_except_expected_writer_lock"] = JSON.stringify(afterSource) === JSON.stringify(oldHomeFiles)
    && existsSync(join(oldHome, ".migration-legacy-writer.lock"));

  // 4. Launch current Electron on the migrated home and verify old history plus a new turn.
  shellInfoNew = await launchCurrent(newHome, join(root, "new-cache"), join(root, "electron-new"));
  checks["electron_new_home_launched"] = shellInfoNew.url.startsWith("deepzora://app/index.html")
    && shellInfoNew.contractDigest.startsWith("sha256:") && shellInfoNew.hasNodeGlobals === false;
  let restoredTabId = "";
  await until(async () => {
    const currentTabs = await invoke("ListTabs");
    const restored = currentTabs.find((tab) => tab.sessionId === legacySessionId);
    if (restored) restoredTabId = restored.id;
    return Boolean(restored);
  }, "migrated legacy desktop session tab restored", 30000);
  await invoke("SetActiveTab", [restoredTabId]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  await page.getByText("LEGACY_DESKTOP_REPLY_1", { exact: true }).waitFor({ timeout: 30000 });
  await page.getByText("LEGACY_DESKTOP_REPLY_2", { exact: true }).waitFor({ timeout: 30000 });
  checks["migrated_legacy_history_visible"] = await page.getByText("LEGACY_DESKTOP_REPLY_1", { exact: true }).isVisible()
    && await page.getByText("LEGACY_DESKTOP_REPLY_2", { exact: true }).isVisible();
  await sleep(600);
  await page.screenshot({ path: join(evidence, "migrated-history.png") });
  const composer = page.locator("#composer-input");
  await composer.fill("MIGRATED_AFTER prompt");
  await page.locator(".composer__btn--send").click();
  await page.getByText("LEGACY_DESKTOP_AFTER_REPLY", { exact: true }).waitFor({ timeout: 60000 });
  await until(async () => !(await invoke("ListTabs")).find((tab) => tab.id === restoredTabId)?.running, "post-migration turn finished");
  checks["migrated_legacy_session_accepts_new_turn"] = await page.getByText("LEGACY_DESKTOP_AFTER_REPLY", { exact: true }).isVisible();
  checks["requests_expected"] = requests.length === 3;
  checks["no_page_errors"] = errors.length === 0;
  await sleep(300);
  await page.screenshot({ path: join(evidence, "migrated-new-turn.png") });

  const shellPid = shell.process().pid;
  const children = processTable(shellPid);
  const childPids = children.map((child) => child.pid);
  await shell.close();
  shell = null;
  await sleep(300);
  checks["desktop_service_child_exits_with_shell"] = childPids.length > 0 && childPids.every((pid) => !alive(pid));

  const passed = Object.values(checks).every(Boolean);
  const result = {
    scenario: "WP-12-legacy-v016-desktop-migration",
    surface: "legacy v0.0.16 desktop service (host RPC) + current deepzora-migrate CLI + current Electron shell + local SSE fixture",
    packaged,
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    checks,
    passed,
    legacy: { tag: legacyTag, commit: legacyInfo.legacyCommit, protocolVersion: legacyInfo.protocolVersion, contractDigest: legacyInfo.digest, sessionId: legacySessionId, tabId: legacyTabId, layoutFiles: legacyLayoutFiles, shutdown: legacyShutdownResult, exit: legacyInfo.legacyExit, stderrTail: legacyInfo.legacyStderr.slice(-5) },
    migration: { stage: manifest.stage || migrationDoc.stage || "", copiedFiles: copiedFiles.length, skippedLocks: oldLockFiles, sourceFiles: Object.keys(oldHomeFiles).length, planUsage: realLegacyUsage },
    requests: requests.length,
    shell: shellInfoNew,
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  if (migrationStdout) writeFileSync(join(evidence, "migration-stdout.json"), migrationStdout);
  if (migrationStderr) writeFileSync(join(evidence, "migration-stderr.txt"), migrationStderr);
  if (existsSync(manifestPath)) cpSync(manifestPath, join(evidence, "manifest.json"));
  writeFileSync(join(evidence, "model-requests.json"), JSON.stringify(requests, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = {
    scenario: "WP-12-legacy-v016-desktop-migration",
    error: String(error?.stack || error),
    checks,
    errors,
    requests: requests.length,
    legacy: { ...legacyInfo, stderrTail: (legacy?.stderrLines || []).slice(-20) },
  };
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
  if (legacy) { try { await legacy.shutdown(); } catch {} }
  if (shell) { try { await shell.close(); } catch {} }
  server.close();
}
