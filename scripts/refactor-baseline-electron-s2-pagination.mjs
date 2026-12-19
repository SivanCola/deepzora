#!/usr/bin/env node
// Record WP-01 S2 desktop history pagination over the real Electron shell.
// Mirrors scripts/refactor-baseline-web-s2-pagination.py: seeds 100 turns
// through the real React workbench and local SSE fixture, restarts the Electron
// app to prove durable recovery, then verifies 32-entry pages, the 3-page
// retained-window cap with newest-page eviction, older exhaustion, one newer
// page step, and reload restoration. React pages by entries (32 messages per
// page; simple user+assistant turns give about 16 turns per page).
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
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

const PAGE_ENTRIES = 32;
const WINDOW_PAGES = 3;
const MAX_RETAINED_TURNS = (PAGE_ENTRIES * WINDOW_PAGES) / 2;
const RANGE_PATTERN = /Turns (\d+)–(\d+) of (\d+)/;

function parseArgs() {
  const args = process.argv.slice(2);
  let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-01/evidence/electron-s2-pagination");
  let turns = 100;
  for (let i = 0; i < args.length; i += 1) {
    if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
    else if (args[i] === "--turns") turns = Number(args[i + 1]);
    else if (args[i] === "--packaged-app") packagedApp = resolve(args[i + 1]);
  }
  return { evidence, turns };
}
function parseRange(label) {
  const match = RANGE_PATTERN.exec(label || "");
  if (!match) throw new Error("unexpected history range label: " + JSON.stringify(label));
  return { start: Number(match[1]), end: Number(match[2]), total: Number(match[3]) };
}
const sleep = (ms) => new Promise((wait) => setTimeout(wait, ms));

const { evidence, turns } = parseArgs();
if (turns < 97) throw new Error("--turns must be >= 97 to exercise more than 3 pages of 32 entries");
const packaged = Boolean(packagedApp);
if (packaged) {
  executablePath = packagedApp;
  if (!existsSync(packagedApp)) throw new Error("packaged app executable not found: " + packagedApp);
} else {
  if (!existsSync(service)) throw new Error("desktop service binary not found: " + service);
  if (!existsSync(resolve(shellRoot, "dist/main.cjs"))) throw new Error("shell not built: " + shellRoot);
}
mkdirSync(evidence, { recursive: true });

const root = mkdtempSync(join(tmpdir(), "deepzora-refactor-s2-electron-"));
const workspace = join(root, "workspace");
mkdirSync(workspace);
const home = join(root, "home");
mkdirSync(home);
const requests = [];
let unexpectedReplies = 0;
const server = createServer(async (request, response) => {
  if (request.method !== "POST") {
    response.writeHead(200, { "Content-Type": "application/json" });
    response.end(JSON.stringify({ data: [{ id: "test", object: "model" }] }));
    return;
  }
  const chunks = [];
  for await (const chunk of request) chunks.push(chunk);
  const raw = Buffer.concat(chunks);
  const payload = JSON.parse(raw.toString("utf8"));
  const messages = Array.isArray(payload.messages) ? payload.messages : [];
  let userIndex = -1;
  for (let i = 0; i < messages.length; i += 1) if (messages[i]?.role === "user") userIndex = i;
  const user = userIndex >= 0 ? JSON.stringify(messages[userIndex].content ?? "") : "";
  const match = /PAGE_SEED_(\d{3})/.exec(user);
  const marker = match ? match[0] : null;
  if (!marker) unexpectedReplies += 1;
  const reply = match ? "PAGE_REPLY_" + match[1] : "PAGE_UNEXPECTED";
  requests.push({ index: requests.length, marker, messageCount: messages.length, userMessageIndex: userIndex, payloadBytes: raw.length });
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  response.write("data: " + JSON.stringify({ choices: [{ index: 0, delta: { content: reply }, finish_reason: "stop" }] }) + "\n\n");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));
writeFileSync(join(home, "config.toml"), `default_model = "electron-pagination-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "electron-pagination-smoke"
kind = "openai"
base_url = "http://127.0.0.1:${server.address().port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_S2_KEY"
`, "utf8");

const errors = [];
const consoleMessages = [];
const checks = {};
const ranges = [];
const steps = [];
let shell;
let page;
let sessionId;
let tabId;
let shellInfo = {};
const invoke = (name, args = []) => page.evaluate(({ name, args }) => window.deepzoraDesktop.invoke(name, args), { name, args });
async function until(predicate, label, timeout = 60000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await sleep(100);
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
  const walk = (parent) => {
    for (const child of children.get(parent) ?? []) { out.push(child); walk(child.pid); }
  };
  walk(pid);
  return out;
}
function alive(pid) { try { process.kill(pid, 0); return true; } catch { return false; } }

async function launch() {
  shell = await electron.launch({
    executablePath,
    args: packaged ? [`--user-data-dir=${join(root, "electron")}`] : [shellRoot, `--user-data-dir=${join(root, "electron")}`],
    env: {
      ...process.env,
      DEEPZORA_HOME: home,
      DEEPZORA_STATE_HOME: home,
      DEEPZORA_CACHE_HOME: join(root, "cache"),
      DEEPZORA_REFACTOR_S2_KEY: "fixture-only",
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
}
async function activateSession() {
  await until(async () => {
    const tabs = await invoke("ListTabs");
    const tab = tabs.find((item) => item.sessionId === sessionId);
    if (!tab) return false;
    tabId = tab.id;
    return true;
  }, "session tab restored");
  await invoke("SetActiveTab", [tabId]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
}
async function readRange() {
  const label = page.locator(".chat-history-window");
  if (await label.count() === 0) return null;
  return (await label.innerText()).trim();
}
async function waitSettled(previous, timeout = 30000) {
  const deadline = Date.now() + timeout;
  let last = null;
  let stableSince = 0;
  const firstSeen = Date.now();
  while (Date.now() < deadline) {
    const current = await readRange();
    const older = page.locator(".chat-older");
    const olderCount = await older.count();
    const olderIdle = olderCount === 0 || ((await older.isEnabled()) && (await older.innerText()).trim() !== "Loading…");
    const newer = page.locator(".chat-history-newer button");
    const newerCount = await newer.count();
    const newerIdle = newerCount === 0 || ((await newer.first().isEnabled()) && (await newer.first().innerText()).trim() !== "Loading…");
    if (current !== last) { last = current; stableSince = Date.now(); }
    const changed = current && current !== previous;
    const settled = Date.now() - stableSince >= 350;
    if (current && olderIdle && newerIdle && settled && (changed || Date.now() - firstSeen > 800)) return current;
    await sleep(50);
  }
  throw new Error("history range did not settle after " + JSON.stringify(previous) + "; last=" + JSON.stringify(last));
}

let passed = false;
let serviceGone = false;
let started = Date.now();
try {
  started = Date.now();
  await launch();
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
  const operationId = "s2-electron-pagination";
  await invoke("BeginManualSessionCreation", [{ operationId, scope: "project", workspaceRoot: workspace }]);
  await until(async () => {
    const creation = await invoke("GetManualSessionCreation", [operationId]);
    if (creation.phase === "failed") throw new Error(creation.error || "session creation failed");
    return creation.phase === "ready";
  }, "manual session creation");
  const creation = await invoke("GetManualSessionCreation", [operationId]);
  sessionId = creation.ref.sessionId;
  await activateSession();

  const composer = page.locator("#composer-input");
  for (let index = 0; index < turns; index += 1) {
    const marker = "PAGE_SEED_" + String(index).padStart(3, "0");
    await composer.fill(marker);
    const send = page.locator(".composer__btn--send");
    await until(async () => await send.isEnabled(), "send button enabled for " + marker);
    await send.click();
    await page.getByText("PAGE_REPLY_" + String(index).padStart(3, "0"), { exact: true }).waitFor({ timeout: 60000 });
    if ((index + 1) % 25 === 0) console.log("seeded " + (index + 1) + "/" + turns + " turns");
  }
  await page.getByText("PAGE_REPLY_" + String(turns - 1).padStart(3, "0"), { exact: true }).waitFor({ timeout: 60000 });
  await page.screenshot({ path: join(evidence, "seeded-latest.png") });

  // Restart the whole Electron app (shell + Go desktop service) to prove the
  // seeded history comes back from durable storage, not renderer memory.
  const seededRequests = requests.length;
  await shell.close();
  shell = null;
  await sleep(300);
  await launch();
  await activateSession();
  await page.getByText("PAGE_REPLY_" + String(turns - 1).padStart(3, "0"), { exact: true }).waitFor({ timeout: 60000 });
  const rangeLabel = page.locator(".chat-history-window");
  await rangeLabel.waitFor({ state: "visible", timeout: 30000 });
  const initialRange = (await rangeLabel.innerText()).trim();
  const initial = parseRange(initialRange);
  ranges.push(initialRange);
  steps.push({ step: "after-app-restart", range: initialRange });
  checks["app_restart_restores_session_and_latest"] = seededRequests === turns && requests.length === turns
    && initial.total === turns && initial.end === turns;
  checks["initial_page_is_entry_bounded_newest"] = initial.end === turns
    && initial.start > 1 && (initial.end - initial.start + 1) <= PAGE_ENTRIES / 2;
  checks["older_button_visible"] = await page.locator(".chat-older").isVisible();
  checks["no_newer_controls_initially"] = await page.locator(".chat-history-newer").count() === 0;
  await page.screenshot({ path: join(evidence, "page-1.png") });

  const scroller = page.locator(".chat-flow-scroll");
  await scroller.focus();
  await page.keyboard.press("PageUp");
  await page.waitForFunction(() => document.querySelector(".chat-flow-scroll")?.getAttribute("data-scroll-mode") === "reader", null, { timeout: 15000 });
  checks["transcript_in_reader_mode"] = await scroller.getAttribute("data-scroll-mode") === "reader";

  const clickRanges = [];
  let current = initialRange;
  for (let index = 1; index <= 3; index += 1) {
    const older = page.locator(".chat-older");
    await until(async () => await older.isEnabled(), "older button enabled before click " + index);
    await older.click();
    current = await waitSettled(current);
    ranges.push(current);
    clickRanges.push(current);
    steps.push({ step: "older-click-" + index, range: current });
    await page.screenshot({ path: join(evidence, "older-click-" + index + ".png") });
  }
  const r1 = parseRange(clickRanges[0]);
  const r2 = parseRange(clickRanges[1]);
  const r3 = parseRange(clickRanges[2]);
  checks["first_older_page_extends_window"] = r1.start < initial.start && r1.end === turns && r1.total === turns;
  checks["second_older_page_extends_window"] = r2.start < r1.start && r2.end === turns && r2.total === turns;
  checks["third_page_retains_3_page_cap"] = r3.start < r2.start && r3.end < turns
    && (r3.end - r3.start + 1) <= MAX_RETAINED_TURNS && await page.locator(".chat-history-newer").isVisible();
  checks["newest_page_evicted_from_window"] = r3.end < turns && r3.start >= 1;

  let clickCount = 3;
  while (await page.locator(".chat-older").count() > 0 && clickCount < 12) {
    const older = page.locator(".chat-older");
    if (!(await older.isVisible())) break;
    await until(async () => await older.isEnabled(), "older button enabled before click " + (clickCount + 1));
    await older.click();
    clickCount += 1;
    current = await waitSettled(current);
    ranges.push(current);
    steps.push({ step: "older-click-" + clickCount, range: current });
    if (await page.locator(".chat-older").count() === 0) break;
    if (parseRange(current).start <= 2) break;
  }
  const exhausted = parseRange(current);
  checks["older_exhaustion_reaches_turn_one"] = exhausted.start <= 2 && exhausted.total === turns
    && await page.locator(".chat-older").count() === 0
    && await page.getByText("PAGE_REPLY_000", { exact: true }).count() >= 1;
  checks["older_paging_keeps_3_page_cap"] = (exhausted.end - exhausted.start + 1) <= MAX_RETAINED_TURNS
    && await page.locator(".chat-history-newer").isVisible();
  await page.screenshot({ path: join(evidence, "older-exhausted.png") });

  const newerButton = page.locator(".chat-history-newer button").first();
  await newerButton.waitFor({ state: "visible", timeout: 30000 });
  await newerButton.click();
  const newerRange = await waitSettled(current);
  ranges.push(newerRange);
  steps.push({ step: "newer-click-1", range: newerRange });
  current = newerRange;
  const newer = parseRange(newerRange);
  checks["newer_page_moves_toward_latest"] = newer.end > exhausted.end && newer.total === turns
    && (newer.end - newer.start + 1) <= MAX_RETAINED_TURNS;
  await page.screenshot({ path: join(evidence, "newer-step.png") });

  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });
  await page.getByText("PAGE_REPLY_" + String(turns - 1).padStart(3, "0"), { exact: true }).waitFor({ timeout: 60000 });
  const reloadLabel = page.locator(".chat-history-window");
  await reloadLabel.waitFor({ state: "visible", timeout: 30000 });
  const reloadRange = (await reloadLabel.innerText()).trim();
  ranges.push(reloadRange);
  steps.push({ step: "reload", range: reloadRange });
  checks["reload_restores_newest_page"] = reloadRange === initialRange;
  checks["no_duplicate_provider_requests"] = requests.length === turns && unexpectedReplies === 0;
  checks["no_page_errors"] = errors.length === 0;
  checks["history_has_no_older_after_reload_latest"] = reloadRange === initialRange;
  await page.screenshot({ path: join(evidence, "reload-restored.png") });

  const shellPid = shell.process().pid;
  const children = processTree(shellPid);
  const childPids = children.map((child) => child.pid);
  await shell.close();
  shell = null;
  await sleep(300);
  serviceGone = childPids.length > 0 && childPids.every((pid) => !alive(pid));
  checks["desktop_service_child_exits_with_shell"] = serviceGone;
  passed = Object.values(checks).every(Boolean);

  const result = {
    scenario: "S2-electron-history-pagination",
    surface: "desktop-electron (real Electron shell + Go desktop service + local SSE fixture)",
    turns,
    pageEntries: PAGE_ENTRIES,
    windowMaxPages: WINDOW_PAGES,
    maxRetainedTurns: MAX_RETAINED_TURNS,
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    ranges,
    steps,
    providerRequestCount: requests.length,
    olderClicks: clickCount,
    checks,
    passed,
    shell: { ...shellInfo, childProcesses: children.length },
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  writeFileSync(join(evidence, "model-requests.json"), JSON.stringify(requests, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = {
    scenario: "S2-electron-history-pagination", error: String(error?.stack || error),
    ranges, steps, checks, providerRequestCount: requests.length, evidence,
  };
  writeFileSync(join(evidence, "failure.json"), JSON.stringify(failure, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(failure, null, 2));
  process.exitCode = 1;
} finally {
  if (shell) { try { await shell.close(); } catch {} }
  server.close();
}
