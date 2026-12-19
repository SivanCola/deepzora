#!/usr/bin/env node
// Record an end-to-end WP-12 migration handoff into the real Electron shell:
// build an old home with a real Electron session and synthetic legacy module
// state files, run the staged deepzora-migrate CLI (copy-only) into a new home,
// then launch Electron on the migrated home, verify the old history is visible
// and a new turn can be sent. The old home is produced by this same shell
// version (not a real 0.0.16 installation); the module state files are synthetic.
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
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
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-12/evidence/electron-migration");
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

const root = mkdtempSync(join(tmpdir(), "deepzora-refactor-wp12-electron-"));
const workspace = join(root, "workspace");
mkdirSync(workspace);
const oldHome = join(root, "old-home");
mkdirSync(oldHome);
const newHome = join(root, "new-home");
const migWork = join(root, "migration-work");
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
  requests.push({ index: requests.length, marker: /MIGRATE_[A-Z_]+/.exec(user)?.[0] || null, messageCount: messages.length });
  const reply = user.includes("MIGRATE_BEFORE_SECOND") ? "MIGRATE_BEFORE_SECOND_REPLY"
    : user.includes("MIGRATE_BEFORE") ? "MIGRATE_BEFORE_REPLY"
    : user.includes("MIGRATE_AFTER") ? "MIGRATE_AFTER_REPLY" : "MIGRATE_UNEXPECTED";
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  response.write("data: " + JSON.stringify({ choices: [{ index: 0, delta: { content: reply }, finish_reason: "stop" }] }) + "\n\n");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));
writeFileSync(join(oldHome, "config.toml"), `default_model = "migrate-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "migrate-smoke"
kind = "openai"
base_url = "http://127.0.0.1:${server.address().port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_MIGRATE_KEY"
`, "utf8");
writeFileSync(join(oldHome, ".env"), "DEEPZORA_MIGRATE_KEY=fixture-only\n", "utf8");
chmodSync(join(oldHome, ".env"), 0o600);

const errors = [];
const consoleMessages = [];
const checks = {};
let shell;
let page;
let shellInfoOld = {};
let shellInfoNew = {};
let sessionId = "";
let tabId = "";
let migrationStdout = "";
let migrationStderr = "";
let sourceSnapshot = {};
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
const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");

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

async function launch(home, cacheRoot, userDataRoot) {
  shell = await electron.launch({
    executablePath,
    args: packaged ? [`--user-data-dir=${userDataRoot}`] : [shellRoot, `--user-data-dir=${userDataRoot}`],
    env: {
      ...process.env,
      DEEPZORA_HOME: home,
      DEEPZORA_STATE_HOME: home,
      DEEPZORA_CACHE_HOME: cacheRoot,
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
  // Dismiss the startup splash (same as a user pressing Esc) and wait for the
  // workspace to replace it before asserting against the UI.
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => {
    const splash = document.querySelector(".startup-splash");
    if (!splash || !splash.getClientRects().length) return true;
    const style = getComputedStyle(splash);
    return style.visibility === "hidden" || Number(style.opacity) === 0;
  }, null, { timeout: 30000 });
  await sleep(250);
  const info = await page.evaluate(() => ({
    url: location.href,
    contractDigest: window.deepzoraDesktop.contract.digest,
    commands: window.deepzoraDesktop.contract.commands.length,
    protocolVersion: window.deepzoraDesktop.contract.protocolVersion,
    hasNodeGlobals: typeof window.require !== "undefined" || typeof window.process !== "undefined",
  }));
  return { ...info, packaged };
}

let started = Date.now();
try {
  started = Date.now();
  // 1. Real Electron session in the old home.
  shellInfoOld = await launch(oldHome, join(root, "cache-old"), join(root, "electron-old"));
  checks["electron_shell_window_old_home"] = shellInfoOld.url.startsWith("deepzora://app/index.html")
    && shellInfoOld.contractDigest.startsWith("sha256:") && shellInfoOld.hasNodeGlobals === false;
  await invoke("SetDesktopLanguage", ["en"]);
  const operationId = "wp12-electron-migration";
  await invoke("BeginManualSessionCreation", [{ operationId, scope: "project", workspaceRoot: workspace }]);
  await until(async () => {
    const creation = await invoke("GetManualSessionCreation", [operationId]);
    if (creation.phase === "failed") throw new Error(creation.error || "session creation failed");
    return creation.phase === "ready";
  }, "manual session creation");
  const creation = await invoke("GetManualSessionCreation", [operationId]);
  sessionId = creation.ref.sessionId;
  const tab = (await invoke("ListTabs")).find((item) => item.sessionId === sessionId);
  if (!tab) throw new Error("old session tab missing");
  tabId = tab.id;
  await invoke("SetActiveTab", [tabId]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  const composer = page.locator("#composer-input");
  for (const [prompt, reply] of [["MIGRATE_BEFORE prompt", "MIGRATE_BEFORE_REPLY"], ["MIGRATE_BEFORE_SECOND prompt", "MIGRATE_BEFORE_SECOND_REPLY"]]) {
    await composer.fill(prompt);
    await page.locator(".composer__btn--send").click();
    await page.getByText(reply, { exact: true }).waitFor({ timeout: 60000 });
    await until(async () => !(await invoke("ListTabs")).find((item) => item.id === tabId)?.running, "turn finished " + prompt);
  }
  checks["old_session_seeded_in_electron"] = await page.getByText("MIGRATE_BEFORE_SECOND_REPLY", { exact: true }).isVisible();
  await page.screenshot({ path: join(evidence, "old-session.png") });
  await shell.close();
  shell = null;
  await sleep(300);

  // 2. Add synthetic legacy module state files to the old home.
  const legacyFiles = {
    "team/roster.json": { body: JSON.stringify({ schemaVersion: 1, revision: 0, agents: [], groups: [] }) + "\n", mode: 0o644 },
    "team/secrets.enc": { body: "ENCRYPTED_TEAM_KEY_V1", mode: 0o600 },
    "bot-channels/connections.json": { body: "[]\n", mode: 0o600 },
    "heartbeat-tasks.json": { body: JSON.stringify({ tasks: [] }) + "\n", mode: 0o644 },
    "browser/profile/Default/Cookies": { body: "cookie-data", mode: 0o644 },
    "plugins/legacy/deepzora-plugin.json": { body: JSON.stringify({ name: "legacy" }), mode: 0o644 },
  };
  mkdirSync(join(oldHome, "browser/profile/Default"), { recursive: true });
  for (const [rel, file] of Object.entries(legacyFiles)) {
    const path = join(oldHome, rel);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, file.body, "utf8");
    chmodSync(path, file.mode);
  }
  sourceSnapshot = {
    ".env": { sha: sha(join(oldHome, ".env")), mode: statSync(join(oldHome, ".env")).mode & 0o777 },
    ...Object.fromEntries(Object.keys(legacyFiles).map((rel) => [rel, { sha: sha(join(oldHome, rel)), mode: statSync(join(oldHome, rel)).mode & 0o777 }])),
  };

  // 3. Run the staged migration CLI copy-only into the new home.
  const migrateBin = join(root, "deepzora-migrate");
  execFileSync("go", ["build", "-o", migrateBin, "./cmd/deepzora-migrate"], { cwd: repo, stdio: "pipe" });
  const migration = spawnSync(migrateBin, ["-source", oldHome, "-target", newHome, "-work", migWork, "-action", "run"], { encoding: "utf8" });
  migrationStdout = migration.stdout || "";
  migrationStderr = migration.stderr || "";
  let migrationDoc = {};
  try { migrationDoc = JSON.parse(migrationStdout); } catch {}
  const manifestPath = join(migWork, "manifest.json");
  const manifest = existsSync(manifestPath) ? JSON.parse(readFileSync(manifestPath, "utf8")) : {};
  checks["migration_cli_completed"] = migration.status === 0 && existsSync(newHome)
    && (migrationDoc.stage === "completed" || manifest.stage === "completed");
  const preserved = Object.entries(legacyFiles).every(([rel, file]) => {
    const target = join(newHome, rel);
    return existsSync(target) && readFileSync(target, "utf8") === file.body && (statSync(target).mode & 0o777) === file.mode;
  }) && existsSync(join(newHome, ".env")) && readFileSync(join(newHome, ".env"), "utf8") === "DEEPZORA_MIGRATE_KEY=fixture-only\n"
    && (statSync(join(newHome, ".env")).mode & 0o777) === 0o600;
  checks["migrated_credentials_and_state_preserved"] = preserved;
  const sourceUntouched = Object.entries(sourceSnapshot).every(([rel, snapshot]) => {
    const path = join(oldHome, rel);
    return existsSync(path) && sha(path) === snapshot.sha && (statSync(path).mode & 0o777) === snapshot.mode;
  });
  checks["legacy_source_untouched"] = sourceUntouched;

  // 4. Launch Electron on the migrated home and verify history plus a new turn.
  shellInfoNew = await launch(newHome, join(root, "cache-new"), join(root, "electron-new"));
  checks["electron_shell_window_new_home"] = shellInfoNew.url.startsWith("deepzora://app/index.html")
    && shellInfoNew.contractDigest === shellInfoOld.contractDigest && shellInfoNew.hasNodeGlobals === false;
  await until(async () => {
    const tabs = await invoke("ListTabs");
    const restored = tabs.find((item) => item.sessionId === sessionId);
    if (restored) tabId = restored.id;
    return Boolean(restored);
  }, "migrated session tab restored", 20000);
  await invoke("SetActiveTab", [tabId]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  await page.getByText("MIGRATE_BEFORE_REPLY", { exact: true }).waitFor({ timeout: 30000 });
  await page.getByText("MIGRATE_BEFORE_SECOND_REPLY", { exact: true }).waitFor({ timeout: 30000 });
  checks["migrated_history_visible"] = await page.getByText("MIGRATE_BEFORE_REPLY", { exact: true }).isVisible()
    && await page.getByText("MIGRATE_BEFORE_SECOND_REPLY", { exact: true }).isVisible();
  await sleep(600);
  await page.screenshot({ path: join(evidence, "migrated-history.png") });
  const composerNew = page.locator("#composer-input");
  await composerNew.fill("MIGRATE_AFTER prompt");
  await page.locator(".composer__btn--send").click();
  await page.getByText("MIGRATE_AFTER_REPLY", { exact: true }).waitFor({ timeout: 60000 });
  await until(async () => !(await invoke("ListTabs")).find((item) => item.id === tabId)?.running, "post-migration turn finished");
  checks["migrated_session_accepts_new_turn"] = await page.getByText("MIGRATE_AFTER_REPLY", { exact: true }).isVisible();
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
    scenario: "WP-12-electron-migrated-home",
    surface: "desktop-electron (real Electron shell + Go desktop service + deepzora-migrate CLI + local SSE fixture)",
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    checks,
    passed,
    sessionId,
    requests: requests.length,
    migration: { stage: migrationDoc.stage || manifest.stage || "", manifestPath: "manifest.json" },
    shell: { old: shellInfoOld, new: shellInfoNew, childProcesses: children.length },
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
  const failure = { scenario: "WP-12-electron-migrated-home", error: String(error?.stack || error), checks, errors, requests: requests.length };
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
  server.close();
}
