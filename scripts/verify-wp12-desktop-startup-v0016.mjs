#!/usr/bin/env node
// End-to-end WP-12 verification of the pre-shell desktop startup upgrade with a
// genuine legacy v0.0.16 desktop service as the old writer:
//   1. Build the released v0.0.16 desktop service from its git tag and drive
//      it over the real host RPC protocol to create a two-turn session while
//      it holds its real legacy locks.
//   2. Launch the current deepzora-desktop --host-rpc process with
//      DEEPZORA_LEGACY_HOME/new target while the legacy writer is active:
//      startup must fail closed before serving hello and create no target.
//   3. Shut the legacy service down, add synthetic module-usage markers, then
//      launch the current desktop again: startup auto-migrates, installs the
//      official modules implied by usage, and serves hello.
//   4. Read the migrated legacy session back through the current host protocol
//      and check that a repeated start keeps new data and stays idempotent.
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { dirname, join, resolve, sep } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-12/evidence/desktop-startup-v0016");
let legacyTag = "desktop-v0.0.16";
for (let i = 0; i < args.length; i += 1) {
  if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
  else if (args[i] === "--legacy-tag") legacyTag = args[i + 1];
}
mkdirSync(evidence, { recursive: true });

const root = mkdtempSync(join(tmpdir(), "deepzora-wp12-desktop-startup-"));
const oldHome = join(root, "old-home");
const newHome = join(root, "new-home");
const migWork = join(root, ".deepzora-migration");
const workspace = resolve(root, "workspace");
const userHome = join(root, "user");
for (const dir of [oldHome, workspace, userHome, join(root, "old-cache"), join(root, "new-cache"), join(root, "new-state"), join(root, "xdg-config"), join(root, "xdg-cache")]) {
  mkdirSync(dir, { recursive: true });
}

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
    for (const name of readdirSyncSafe(dir)) {
      const path = join(dir, name);
      const rel = relativePath(base, path);
      if (skip.has(rel)) continue;
      const info = statSync(path);
      if (info.isDirectory()) walk(path);
      else if (info.isFile()) out[rel] = { sha256: fileSha(path), mode: info.mode & 0o777, size: info.size };
    }
  };
  walk(base);
  return out;
}
function readdirSyncSafe(dir) {
  try { return execFileSync("ls", ["-1A", dir], { encoding: "utf8" }).split("\n").filter(Boolean).sort(); }
  catch { return []; }
}
function relativePath(base, path) {
  return path.slice(base.length + 1).split(sep).join("/");
}

class DesktopHost {
  constructor(binary, cwd, env) {
    this.child = spawn(binary, ["--host-rpc"], { cwd, env, stdio: ["pipe", "pipe", "pipe"] });
    this.pending = new Map();
    this.events = [];
    this.stderrLines = [];
    this.badLines = [];
    this.stdoutLines = [];
    this.nextId = 1;
    this.exit = null;
    this.exited = new Promise((resolveExit) => {
      this.child.on("exit", (code, signal) => {
        this.exit = { code, signal };
        for (const { reject, timer } of this.pending.values()) {
          clearTimeout(timer);
          reject(new Error("desktop service exited before answering"));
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
    this.stdoutLines.push(trimmed);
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
        reject(new Error("desktop request timed out: " + method));
      }, timeout);
      this.pending.set(id, { resolve: resolveRequest, reject, timer, method });
      this.send({ jsonrpc: "2.0", id, method, params: params ?? {} });
    });
  }
  invoke(method, invokeArgs = [], timeout = 30000) {
    return this.request("desktop/invoke", { method, args: invokeArgs }, timeout);
  }
  stderr() { return this.stderrLines.join(""); }
  async shutdown(requestId = "wp12-desktop-startup-shutdown") {
    let result = null;
    try {
      result = await this.request("desktop/shutdown", { requestId, reason: "quit" }, 20000);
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

const checks = {};
const logs = [];
let allOk = true;
function record(name, ok, detail) {
  checks[name] = { ok: Boolean(ok), detail };
  logs.push(`[${ok ? "PASS" : "FAIL"}] ${name}: ${JSON.stringify(detail)}`);
  if (!ok) allOk = false;
}

function buildLegacyDesktop(binaryPath) {
  const legacyCommit = execFileSync("git", ["rev-parse", legacyTag + "^{commit}"], { cwd: repo, encoding: "utf8" }).trim();
  const worktree = join(root, "legacy-worktree");
  execFileSync("git", ["worktree", "add", "--detach", worktree, legacyTag], { cwd: repo, stdio: "pipe" });
  const contractDir = join(root, "legacy-contract");
  mkdirSync(contractDir, { recursive: true });
  try {
    execFileSync("go", ["build", "-o", binaryPath, "./cmd/desktop"], { cwd: join(worktree, "desktop"), stdio: "pipe", timeout: 300000 });
    execFileSync(binaryPath, ["-emit-contract", contractDir], { cwd: join(worktree, "desktop"), stdio: "pipe" });
  } finally {
    execFileSync("git", ["worktree", "remove", "--force", worktree], { cwd: repo, stdio: "pipe" });
  }
  const contract = JSON.parse(readFileSync(join(contractDir, "desktopContract.generated.json"), "utf8"));
  return { legacyCommit, digest: "sha256:" + sha256(canonicalJSON(contract)), protocolVersion: contract.protocolVersion };
}

function currentContract() {
  const contract = readFileSync(join(repo, "desktop/frontend/src/generated/hostContract.generated.rs"), "utf8");
  const protocolVersion = Number(/PROTOCOL_VERSION: i64 = (\d+);/.exec(contract)?.[1] || 0);
  const digest = /CONTRACT_DIGEST: &str = "([^"]+)";/.exec(contract)?.[1] || "";
  return { protocolVersion, digest };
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
  const marker = /LEGACY_DESKTOP_[A-Z_0-9]+/.exec(user)?.[0] || null;
  requests.push({ index: requests.length, marker, messageCount: messages.length });
  const reply = marker === "LEGACY_DESKTOP_BEFORE" ? "LEGACY_DESKTOP_REPLY_1"
    : marker === "LEGACY_DESKTOP_SECOND" ? "LEGACY_DESKTOP_REPLY_2" : "LEGACY_DESKTOP_UNEXPECTED";
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  response.write("data: " + JSON.stringify({ choices: [{ index: 0, delta: { content: reply }, finish_reason: "stop" }] }) + "\n\n");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));

let legacy = null;
let current = null;
try {
  const legacyBinary = join(root, "deepzora-v0.0.16-desktop");
  const legacyInfo = buildLegacyDesktop(legacyBinary);
  record("legacy_service_built_and_contract_emitted", existsSync(legacyBinary) && legacyInfo.protocolVersion === 11 && legacyInfo.digest.startsWith("sha256:") && legacyInfo.legacyCommit.length === 40, legacyInfo);

  const currentBinary = join(root, "deepzora-desktop");
  const buildCurrent = spawnSync("go", ["build", "-o", currentBinary, "./desktop/cmd/desktop"], { cwd: repo, encoding: "utf8", timeout: 300000 });
  record("current_desktop_built", buildCurrent.status === 0 && existsSync(currentBinary), (buildCurrent.stderr || "").slice(-1000));
  if (buildCurrent.status !== 0) throw new Error("current desktop build failed");

  const repoDir = join(root, "official-repo");
  const pubPath = join(root, "module.pub");
  const buildRepo = spawnSync("go", ["run", "./cmd/build-official-modules", "--out", repoDir, "--public-key-out", pubPath], { cwd: repo, encoding: "utf8", timeout: 300000, env: { ...process.env, GOWORK: "off" } });
  record("official_repo_built", buildRepo.status === 0 && existsSync(pubPath), { stdout: (buildRepo.stdout || "").trim().split("\n").slice(-5), stderr: (buildRepo.stderr || "").slice(-1000) });
  if (buildRepo.status !== 0) throw new Error("official module repo build failed");
  const pubText = readFileSync(pubPath, "utf8").trim();
  const expectedIds = ["official/bots", "official/browser", "official/scheduler", "official/team"];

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

  const contractInfo = currentContract();
  const cleanEnv = () => {
    const env = { ...process.env };
    for (const key of Object.keys(env)) if (key.startsWith("DEEPZORA_")) delete env[key];
    return env;
  };
  const legacyEnv = {
    ...cleanEnv(),
    HOME: userHome,
    USERPROFILE: userHome,
    DEEPZORA_HOME: oldHome,
    DEEPZORA_STATE_HOME: oldHome,
    DEEPZORA_CACHE_HOME: join(root, "old-cache"),
  };
  legacy = new DesktopHost(legacyBinary, workspace, legacyEnv);
  const legacyHello = await legacy.request("desktop/hello", {
    protocolVersion: legacyInfo.protocolVersion,
    contractDigest: legacyInfo.digest,
    build: { version: "dev", channel: "stable", commit: "" },
    host: { name: "electron", version: "wp12-legacy-fixture", chrome: "", platform: process.platform, arch: process.arch },
    instance: { home: resolve(oldHome), dev: true },
  }, 15000);
  record("legacy_host_rpc_hello", legacyHello.protocolVersion === legacyInfo.protocolVersion && legacyHello.contractDigest === legacyInfo.digest, { protocol: legacyHello.protocolVersion });
  await legacy.request("desktop/start", {}, 60000);
  await legacy.request("desktop/domReady", {}, 15000);
  await legacy.invoke("SetDesktopLanguage", ["en"], 15000);
  const operationID = "wp12-legacy-desktop-startup";
  await legacy.invoke("BeginManualSessionCreation", [{ operationId: operationID, scope: "project", workspaceRoot: workspace }], 30000);
  let creation = null;
  const deadline = Date.now() + 60000;
  while (Date.now() < deadline) {
    creation = await legacy.invoke("GetManualSessionCreation", [operationID], 15000);
    if (creation?.phase === "failed") throw new Error("legacy manual creation failed: " + (creation.error || ""));
    if (creation?.phase === "ready") break;
    await sleep(250);
  }
  const legacySessionId = creation?.ref?.sessionId || "";
  const tabs = await legacy.invoke("ListTabs", [], 15000);
  const legacyTab = tabs.find((tab) => tab.sessionId === legacySessionId);
  if (!legacyTab?.id) throw new Error("legacy tab missing for session " + legacySessionId);
  await legacy.invoke("SetActiveTab", [legacyTab.id], 15000);
  const readLegacyHistory = () => legacy.invoke("ReadSessionHistory", [{ hostId: "local", sessionId: legacySessionId }, "", 32], 20000);
  async function submitLegacyTurn(prompt, reply, submissionID) {
    const before = requests.length;
    await legacy.invoke("SubmitToTabWithID", [legacyTab.id, prompt, submissionID], 20000);
    const turnDeadline = Date.now() + 60000;
    while (Date.now() < turnDeadline) {
      if (requests.length > before) {
        const history = await readLegacyHistory();
        const text = JSON.stringify(history);
        if (text.includes(prompt) && text.includes(reply)) return;
      }
      await sleep(250);
    }
    throw new Error("legacy turn timed out: " + reply);
  }
  await submitLegacyTurn("LEGACY_DESKTOP_BEFORE prompt", "LEGACY_DESKTOP_REPLY_1", "legacy-desktop-sub-1");
  await submitLegacyTurn("LEGACY_DESKTOP_SECOND prompt", "LEGACY_DESKTOP_REPLY_2", "legacy-desktop-sub-2");
  const legacyHistory = await readLegacyHistory();
  record("legacy_desktop_created_two_turn_session", requests.length === 2 && legacySessionId.startsWith("desktop-manual-") && JSON.stringify(legacyHistory).includes("LEGACY_DESKTOP_REPLY_1") && JSON.stringify(legacyHistory).includes("LEGACY_DESKTOP_REPLY_2"), { sessionId: legacySessionId, tabId: legacyTab.id, requests: requests.length });

  const newEnv = {
    ...cleanEnv(),
    HOME: userHome,
    USERPROFILE: userHome,
    DEEPZORA_HOME: newHome,
    DEEPZORA_STATE_HOME: newHome,
    DEEPZORA_CACHE_HOME: join(root, "new-cache"),
    DEEPZORA_LEGACY_HOME: oldHome,
    DEEPZORA_OFFICIAL_MODULE_REPO: repoDir,
    DEEPZORA_PLUGIN_PUBLIC_KEYS: pubText,
    DEEPZORA_OFFICIAL_ENGINE_VERSION: "0.1.0",
    XDG_CONFIG_HOME: join(root, "xdg-config"),
    XDG_CACHE_HOME: join(root, "xdg-cache"),
  };

  // While the v0.0.16 service still holds its real legacy locks, the desktop
  // startup upgrade must fail closed before serving any host frame.
  const guard = spawnSync(currentBinary, ["--host-rpc"], { cwd: workspace, env: newEnv, encoding: "utf8", input: "", timeout: 90000 });
  const guardStderr = guard.stderr || "";
  const guardRejected = guard.status !== 0
    && (guard.stdout || "").trim() === ""
    && /legacy writer is still active/.test(guardStderr)
    && /legacy data upgrade failed/.test(guardStderr)
    && !existsSync(newHome);
  record("desktop_startup_refuses_running_legacy_writer", guardRejected, { status: guard.status, stdout: (guard.stdout || "").trim().slice(0, 200), stderr: guardStderr.trim().slice(-500), targetExists: existsSync(newHome), workExists: existsSync(migWork) });
  writeFileSync(join(evidence, "running-legacy-guard.json"), JSON.stringify({ status: guard.status, rejected: guardRejected, stdout: guard.stdout || "", stderr: guardStderr, targetExists: existsSync(newHome), workExists: existsSync(migWork) }, null, 2) + "\n");

  const legacyShutdown = await legacy.shutdown();
  const legacyExit = legacy.exit;
  legacy = null;
  record("legacy_desktop_shutdown_completed", Boolean(legacyShutdown?.completed) && legacyShutdown?.outcome === "success" && legacyExit?.code === 0, { shutdown: legacyShutdown, exit: legacyExit });

  // Add synthetic legacy module-usage markers after the old writer stopped.
  for (const [rel, body, mode] of [
    ["team/roster.json", '{"agents":[{"id":"a-1"}],"groups":[]}\n', 0o644],
    ["bot-channels/connections.json", '[{"id":"bot-1","provider":"telegram"}]\n', 0o600],
    ["heartbeat-tasks.json", '{"tasks":[{"id":"t-1","enabled":true}]}\n', 0o644],
    ["browser/profile/Default/Cookies", "cookie-data", 0o644],
  ]) {
    const path = join(oldHome, rel);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, body, "utf8");
    chmodSync(path, mode);
  }
  const skip = new Set([".migration-legacy-writer.lock"]);
  const oldFiles = snapshotTree(oldHome, skip);
  writeFileSync(join(evidence, "old-home-files.json"), JSON.stringify(oldFiles, null, 2) + "\n");

  // The first current desktop start now auto-migrates before serving hello.
  current = new DesktopHost(currentBinary, workspace, newEnv);
  const currentHello = await current.request("desktop/hello", {
    protocolVersion: contractInfo.protocolVersion,
    contractDigest: contractInfo.digest,
    build: { version: "dev", channel: "stable", commit: "" },
    host: { name: "electron", version: "wp12-current-fixture", chrome: "", platform: process.platform, arch: process.arch },
    instance: { home: resolve(newHome), dev: true },
  }, 15000);
  record("current_startup_hello_after_upgrade", currentHello.protocolVersion === contractInfo.protocolVersion && currentHello.contractDigest === contractInfo.digest, { protocol: currentHello.protocolVersion, digest: currentHello.contractDigest });

  const manifestPath = join(migWork, "manifest.json");
  const receiptPath = join(migWork, "upgrade-receipt.json");
  const manifest = existsSync(manifestPath) ? JSON.parse(readFileSync(manifestPath, "utf8")) : {};
  const receipt = existsSync(receiptPath) ? JSON.parse(readFileSync(receiptPath, "utf8")) : {};
  const receiptModules = (receipt.modules || []).map((mod) => mod.id).sort();
  record("startup_migrated_and_installed_modules", manifest.stage === "completed" && receipt.outcome === "resumed" && JSON.stringify(receiptModules) === JSON.stringify(expectedIds) && receiptPath && (statSync(receiptPath).mode & 0o777) === 0o600, { stage: manifest.stage, outcome: receipt.outcome, modules: receiptModules, receiptMode: (statSync(receiptPath).mode & 0o777).toString(8) });

  const lockPath = join(newHome, "plugin-center.lock.json");
  const lockDoc = existsSync(lockPath) ? JSON.parse(readFileSync(lockPath, "utf8")) : {};
  const lockIds = (lockDoc.entries || []).map((entry) => entry.descriptor.id).sort();
  const packagesPath = join(newHome, "plugin-packages.json");
  const packages = existsSync(packagesPath) ? JSON.parse(readFileSync(packagesPath, "utf8")) : {};
  const installed = Object.fromEntries((packages.plugins || []).map((plugin) => [plugin.name, plugin]));
  const sourcesOk = ["browser", "team", "scheduler", "bots"].every((name) => installed[name]?.source === "plugincenter:official/" + name && installed[name]?.enabled === true);
  record("used_official_modules_installed", JSON.stringify(lockIds) === JSON.stringify(expectedIds) && sourcesOk && !installed.coding, { lockIds, sourcesOk, names: Object.keys(installed) });

  const sessionRel = "desktop-sessions-v5/by-id/" + legacySessionId + "/events.frames";
  const sessionManifest = "desktop-sessions-v5/by-id/" + legacySessionId + "/manifest.json";
  const copiedMismatches = [];
  for (const [rel, info] of Object.entries(oldFiles)) {
    if (rel.endsWith(".lock") || rel.startsWith("crash-fatal/")) continue;
    const path = join(newHome, rel);
    if (!existsSync(path)) { copiedMismatches.push("missing:" + rel); continue; }
    if (fileSha(path) !== info.sha256 || (statSync(path).mode & 0o777) !== info.mode) copiedMismatches.push("mismatch:" + rel);
  }
  record("migrated_files_modes_and_layout_present", copiedMismatches.length === 0 && existsSync(join(newHome, sessionRel)) && existsSync(join(newHome, sessionManifest)) && existsSync(join(newHome, "desktop/session-ui-v1.sqlite")) && existsSync(join(newHome, "desktop-tabs.json")) && (statSync(join(newHome, ".env")).mode & 0o777) === 0o600 && (statSync(join(newHome, "bot-channels/connections.json")).mode & 0o777) === 0o600, { copied: Object.keys(oldFiles).length, mismatches: copiedMismatches.slice(0, 10), sessionRel });
  record("legacy_source_untouched", JSON.stringify(snapshotTree(oldHome, skip)) === JSON.stringify(oldFiles) && existsSync(join(oldHome, ".migration-legacy-writer.lock")), { writerLock: existsSync(join(oldHome, ".migration-legacy-writer.lock")) });

  await current.request("desktop/start", {}, 60000);
  let sessions = [];
  let currentTabs = [];
  const restoreDeadline = Date.now() + 30000;
  while (Date.now() < restoreDeadline) {
    currentTabs = await current.invoke("ListTabs", [], 20000);
    sessions = await current.invoke("ListSessions", [], 20000);
    if (JSON.stringify(currentTabs).includes(legacySessionId) || JSON.stringify(sessions).includes(legacySessionId)) break;
    await sleep(300);
  }
  let currentHistory = null;
  try {
    currentHistory = await current.invoke("ReadSessionHistory", [{ hostId: "local", sessionId: legacySessionId }, "", 32], 20000);
  } catch (error) {
    currentHistory = { error: String(error) };
  }
  const historyText = JSON.stringify(currentHistory);
  record("current_host_reads_migrated_legacy_history", historyText.includes("LEGACY_DESKTOP_REPLY_1") && historyText.includes("LEGACY_DESKTOP_REPLY_2"), { sessionListed: JSON.stringify(sessions).includes(legacySessionId), tabRestored: JSON.stringify(currentTabs).includes(legacySessionId), history: currentHistory });

  const currentShutdown = await current.shutdown("wp12-desktop-startup-shutdown");
  const currentStderr = current.stderr();
  const stdoutValid = current.badLines.length === 0 && current.stdoutLines.every((line) => { try { return JSON.parse(line).jsonrpc === "2.0"; } catch { return false; } });
  record("current_host_clean_shutdown", Boolean(currentShutdown?.completed) && currentShutdown?.outcome === "success" && current.exit?.code === 0 && stdoutValid && !/ERROR|panic:/.test(currentStderr), { shutdown: currentShutdown, exit: current.exit, stdoutValid, badLines: current.badLines, stderrTail: currentStderr.trim().slice(-500) });
  current = null;
  writeFileSync(join(evidence, "stderr-first.txt"), currentStderr, "utf8");

  // Second start: completed, keeps new data, does not re-migrate.
  const marker = join(newHome, "rust-desktop", "new-state.json");
  mkdirSync(dirname(marker), { recursive: true });
  writeFileSync(marker, "new-version-only", "utf8");
  current = new DesktopHost(currentBinary, workspace, newEnv);
  const againHello = await current.request("desktop/hello", {
    protocolVersion: contractInfo.protocolVersion,
    contractDigest: contractInfo.digest,
    build: { version: "dev", channel: "stable", commit: "" },
    host: { name: "electron", version: "wp12-current-fixture", chrome: "", platform: process.platform, arch: process.arch },
    instance: { home: resolve(newHome), dev: true },
  }, 15000);
  const receiptAgain = existsSync(receiptPath) ? JSON.parse(readFileSync(receiptPath, "utf8")) : {};
  const lockAgain = existsSync(lockPath) ? JSON.parse(readFileSync(lockPath, "utf8")) : {};
  const lockIdsAgain = (lockAgain.entries || []).map((entry) => entry.descriptor.id).sort();
  const againShutdown = await current.shutdown("wp12-desktop-startup-shutdown-2");
  const againStderr = current.stderr();
  record("repeat_start_idempotent", againHello.protocolVersion === contractInfo.protocolVersion && receiptAgain.outcome === "completed" && JSON.stringify(lockIdsAgain) === JSON.stringify(expectedIds) && readFileSync(marker, "utf8") === "new-version-only" && Boolean(againShutdown?.completed) && current.exit?.code === 0 && !/legacy data upgrade/.test(againStderr), { outcome: receiptAgain.outcome, lockIds: lockIdsAgain, marker: readFileSync(marker, "utf8"), exit: current.exit });
  current = null;
  writeFileSync(join(evidence, "stderr-second.txt"), againStderr, "utf8");

  if (existsSync(manifestPath)) writeFileSync(join(evidence, "manifest.json"), JSON.stringify(manifest, null, 2) + "\n", "utf8");
  if (existsSync(receiptPath)) writeFileSync(join(evidence, "upgrade-receipt.json"), JSON.stringify(receipt, null, 2) + "\n", "utf8");
  if (existsSync(lockPath)) writeFileSync(join(evidence, "plugin-center.lock.json"), JSON.stringify(lockDoc, null, 2) + "\n", "utf8");
} catch (error) {
  record("harness_completed", false, String(error?.stack || error));
} finally {
  try { if (legacy) await legacy.shutdown(); } catch {}
  try { if (current) await current.shutdown(); } catch {}
  try { server.close(); } catch {}
  try { rmSync(root, { recursive: true, force: true }); } catch {}
}

const result = {
  scenario: "WP-12-desktop-startup-upgrade-v0016",
  checks,
  passed: allOk,
  note: "Real v0.0.16 desktop service creates a two-turn legacy home and holds its locks; current deepzora-desktop --host-rpc pre-shell startup refuses to start while the legacy writer is active, then after shutdown auto-migrates, installs official modules from a temporary signed repository, restores the legacy session via host RPC, and repeats idempotently.",
};
writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n", "utf8");
writeFileSync(join(evidence, "verify.log"), logs.join("\n") + "\n", "utf8");
console.log(JSON.stringify(result, null, 2));
process.exit(allOk ? 0 : 1);
