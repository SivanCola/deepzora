#!/usr/bin/env node
// Record WP-01 S1 module-disabled baseline over the real Electron desktop shell.
// Mirrors scripts/refactor-baseline-web-module-disabled.py: the same no-Git
// meeting-notes task, local SSE model fixture, coding module disabled, and a
// write_file approval, driven through the Electron renderer and Go desktop
// service so the summary SHA-256 can be compared with CLI/ACP/Web evidence.
import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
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

const SUMMARY = "# 会议摘要\n\n- 会议 A：确定资料整理范围，保留源文件。\n- 会议 B：摘要写入前不修改原始记录。\n";
const SUMMARY_SHA = "92a32c0e81649e70f36abcc5e8b6c703e37e7b800382a7375406b9022ebb8359";
const NOTE_A = "# 会议记录 A\n\n讨论了资料整理范围：只读会议记录，输出摘要文件，不修改源文件。\n";
const NOTE_B = "# 会议记录 B\n\n确认摘要写入单独的 summary.md，源记录保持原样。\n";

function parseArgs() {
  const args = process.argv.slice(2);
  let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-01/evidence/electron-s1-module-disabled");
  for (let i = 0; i < args.length; i += 1) {
    if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
    else if (args[i] === "--packaged-app") packagedApp = resolve(args[i + 1]);
    else if (args[i] === "--shell-dir") throw new Error("--shell-dir is not supported; the shell is resolved from the repository");
  }
  return { evidence };
}

const { evidence } = parseArgs();
const packaged = Boolean(packagedApp);
if (packaged) {
  executablePath = packagedApp;
  if (!existsSync(packagedApp)) throw new Error("packaged app executable not found: " + packagedApp);
} else {
  if (!existsSync(service)) throw new Error("desktop service binary not found: " + service);
  if (!existsSync(resolve(shellRoot, "dist/main.cjs"))) throw new Error("shell not built: " + shellRoot);
}
mkdirSync(evidence, { recursive: true });

const sha = (data) => createHash("sha256").update(data).digest("hex");
const root = mkdtempSync(join(tmpdir(), "deepzora-refactor-s1-electron-"));
const workspace = join(root, "docs-workspace");
mkdirSync(workspace);
const home = join(root, "home");
mkdirSync(home);
const noteA = join(workspace, "会议记录-A.md");
const noteB = join(workspace, "会议记录-2.md");
const summary = join(workspace, "summary.md");
writeFileSync(noteA, NOTE_A, "utf8");
writeFileSync(noteB, NOTE_B, "utf8");
const before = { [noteA]: sha(readFileSync(noteA)), [noteB]: sha(readFileSync(noteB)) };

const requests = [];
const calledTools = [];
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
  const toolMessages = messages.slice(userIndex + 1).filter((message) => message?.role === "tool");
  const step = toolMessages.length;
  const tools = [];
  for (const item of payload.tools || []) {
    const name = item?.function?.name;
    if (name) tools.push(name);
  }
  const system = messages.filter((message) => message?.role === "system").map((message) => String(message.content || "")).join("\n");
  requests.push({ index: requests.length, tools, system, step, message_count: messages.length });
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  const emit = (delta, finish = null) => {
    response.write("data: " + JSON.stringify({ choices: [{ index: 0, delta, finish_reason: finish }] }) + "\n\n");
  };
  const toolCall = (name, args, id) => {
    calledTools.push(name);
    emit({ tool_calls: [{ index: 0, id, type: "function", function: { name, arguments: JSON.stringify(args) } }] }, "tool_calls");
  };
  if (step === 0) toolCall("read_file", { path: noteA }, "electron-s1-read-a");
  else if (step === 1) toolCall("read_file", { path: noteB }, "electron-s1-read-b");
  else if (step === 2) toolCall("write_file", { path: summary, content: SUMMARY }, "electron-s1-write");
  else emit({ content: "SUMMARY_DONE" }, "stop");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => server.listen(0, "127.0.0.1", done));
writeFileSync(join(home, "config.toml"), `default_model = "s1-electron-fixture/test"
[modules]
coding = false
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[permissions]
ask = ["write_file"]
[[providers]]
name = "s1-electron-fixture"
kind = "openai"
base_url = "http://127.0.0.1:${server.address().port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"
`, "utf8");

const errors = [];
const consoleMessages = [];
const checks = {};
let shell;
let page;
let shellInfo = {};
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
      DEEPZORA_REFACTOR_SMOKE_KEY: "fixture-only",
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
  const version = await invoke("Version");
  const platform = await invoke("Platform");

  await invoke("SetDesktopLanguage", ["en"]);
  const operationId = "s1-electron-module-disabled";
  await invoke("BeginManualSessionCreation", [{ operationId, scope: "project", workspaceRoot: workspace }]);
  await until(async () => {
    const creation = await invoke("GetManualSessionCreation", [operationId]);
    if (creation.phase === "failed") throw new Error(creation.error || "session creation failed");
    return creation.phase === "ready";
  }, "manual session creation");
  const creation = await invoke("GetManualSessionCreation", [operationId]);
  let tab = (await invoke("ListTabs")).find((item) => item.sessionId === creation.ref.sessionId);
  if (!tab) throw new Error("created session tab missing");
  await invoke("SetActiveTab", [tab.id]);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await page.locator("#composer-input").waitFor({ state: "visible", timeout: 60000 });

  await page.locator("#composer-input").fill("请阅读并整理这两份会议记录，写出摘要文件 summary.md");
  await page.locator(".composer__btn--send").click();
  const approval = page.getByRole("button", { name: "Confirm", exact: true });
  await approval.waitFor({ state: "visible", timeout: 60000 });
  const pendingSummaryAbsent = !existsSync(summary);
  await page.screenshot({ path: join(evidence, "pending.png") });
  await approval.click();
  await page.getByText("SUMMARY_DONE", { exact: true }).waitFor({ timeout: 60000 });
  await until(async () => !(await invoke("ListTabs")).find((item) => item.id === tab.id)?.running, "turn finished");
  await page.screenshot({ path: join(evidence, "done.png") });

  const after = { [noteA]: sha(readFileSync(noteA)), [noteB]: sha(readFileSync(noteB)) };
  const summaryExists = existsSync(summary);
  const first = requests[0] || { tools: [], system: "" };
  checks["pending_write_absent"] = pendingSummaryAbsent;
  checks["summary_written"] = summaryExists && readFileSync(summary, "utf8") === SUMMARY;
  checks["summary_sha256_matches_cli"] = summaryExists && sha(readFileSync(summary)) === SUMMARY_SHA;
  checks["sources_unchanged"] = JSON.stringify(before) === JSON.stringify(after);
  checks["no_git_created"] = !existsSync(join(workspace, ".git"));
  checks["general_prompt_used"] = first.system.includes("general-purpose AI agent") && !first.system.includes("You are Deepzora, a coding agent");
  checks["coding_tools_disabled"] = !first.tools.some((name) => ["code_index", "delete_symbol", "review", "security_review", "init"].includes(name) || name.startsWith("lsp_"));
  checks["used_tools_expected"] = JSON.stringify(calledTools) === JSON.stringify(["read_file", "read_file", "write_file"]);
  checks["requests_expected"] = requests.length === 4;
  checks["no_page_errors"] = errors.length === 0;

  const shellPid = shell.process().pid;
  const childrenBefore = processTree(shellPid);
  const childPids = childrenBefore.map((child) => child.pid);
  await shell.close();
  shell = null;
  await new Promise((wait) => setTimeout(wait, 300));
  serviceGone = childPids.length > 0 && childPids.every((pid) => !alive(pid));
  checks["desktop_service_child_exits_with_shell"] = serviceGone;

  const result = {
    scenario: "S1-no-git-docs-module-disabled-electron",
    surface: "desktop-electron (real Electron shell + Go desktop service + local SSE fixture)",
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    checks,
    exposed_tools: first.tools,
    tool_names: calledTools,
    requests: requests.length,
    summary_sha256: summaryExists ? sha(readFileSync(summary)) : null,
    shell: { ...shellInfo, version, platform, childProcesses: childrenBefore.length },
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  writeFileSync(join(evidence, "model-requests.json"), JSON.stringify(requests, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = Object.values(checks).every(Boolean) ? 0 : 1;
} catch (error) {
  const failure = { scenario: "S1-no-git-docs-module-disabled-electron", error: String(error?.stack || error), checks, requests: requests.length, tool_names: calledTools };
  writeFileSync(join(evidence, "failure.json"), JSON.stringify(failure, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(failure, null, 2));
  process.exitCode = 1;
} finally {
  if (shell) { try { await shell.close(); } catch {} }
  server.close();
}
