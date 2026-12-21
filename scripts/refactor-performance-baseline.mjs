#!/usr/bin/env node
// Reproducible startup/memory/input-replay baseline harness for WP-13.
// Defaults match the acceptance sizes (10 starts, 300 s idle, 200 replay
// events); pass smaller --runs/--idle-seconds for a quick smoke only.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const requireElectron = createRequire(resolve(repo, "desktop/electron/package.json"));
const { _electron: electron } = requireElectron("playwright");

function parseArgs() {
  let runs = 10;
  let idleSeconds = 300;
  let replayEvents = 200;
  let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-13/evidence/performance-baseline");
  let app = resolve(repo, "desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora");
  const args = process.argv.slice(2);
  for (let i = 0; i < args.length; i += 1) {
    if (args[i] === "--runs") runs = Math.max(1, Number(args[++i]) || 1);
    else if (args[i] === "--idle-seconds") idleSeconds = Math.max(0, Number(args[++i]) || 0);
    else if (args[i] === "--replay-events") replayEvents = Math.max(0, Number(args[++i]) || 0);
    else if (args[i] === "--evidence") evidence = resolve(args[++i]);
    else if (args[i] === "--app") app = resolve(args[++i]);
    else throw new Error("unknown argument: " + args[i]);
  }
  return { runs, idleSeconds, replayEvents, evidence, app };
}

const { runs, idleSeconds, replayEvents, evidence, app } = parseArgs();
if (!existsSync(app)) throw new Error("app executable not found: " + app);
mkdirSync(evidence, { recursive: true });

function treeStats(root) {
  let bytes = 0;
  let files = 0;
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name);
      if (entry.isDirectory()) walk(full);
      else if (entry.isFile()) {
        bytes += statSync(full).size;
        files += 1;
      }
    }
  };
  walk(root);
  return { bytes, files };
}
const bundleRoot = app.endsWith(join("Contents", "MacOS", "Deepzora")) ? resolve(app, "../../..") : app;
const appBundleStats = existsSync(bundleRoot) ? treeStats(bundleRoot) : null;

// Local OpenAI-compatible SSE fixture used only after the startup/idle sample
// to seed a long, scrollable transcript and to measure first-chunk UI turnaround.
const replayIntro = "PERF_REPLAY_SENTINEL\n\n";
const replayBody = Array.from({ length: 120 }, (_, i) => `Paragraph ${i + 1}: fixed replay transcript content for scroll latency measurement.`).join("\n\n");
const providerServer = createServer(async (request, response) => {
  if (request.method !== "POST") {
    response.writeHead(200, { "Content-Type": "application/json" });
    response.end(JSON.stringify({ data: [{ id: "perf-fixture", object: "model" }] }));
    return;
  }
  for await (const _chunk of request) { /* drain request body */ }
  response.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-cache", "Connection": "close" });
  response.write("data: " + JSON.stringify({ id: "perf-replay", object: "chat.completion.chunk", choices: [{ index: 0, delta: { role: "assistant", content: replayIntro }, finish_reason: null }] }) + "\n\n");
  await new Promise((done) => setTimeout(done, 25));
  response.write("data: " + JSON.stringify({ id: "perf-replay", object: "chat.completion.chunk", choices: [{ index: 0, delta: { content: replayBody }, finish_reason: "stop" }] }) + "\n\n");
  response.write("data: " + JSON.stringify({ id: "perf-replay", object: "chat.completion.chunk", choices: [], usage: { prompt_tokens: 8, completion_tokens: 120, total_tokens: 128 } }) + "\n\n");
  response.end("data: [DONE]\n\n");
});
await new Promise((done) => providerServer.listen(0, "127.0.0.1", done));
const providerBaseUrl = `http://127.0.0.1:${providerServer.address().port}/v1`;

function processRows() {
  if (process.platform === "win32") return [];
  return execFileSync("ps", ["-axo", "pid=,ppid=,rss=,comm="], { encoding: "utf8" })
    .split("\n")
    .map((row) => row.trim().split(/\s+/, 4))
    .filter((cols) => cols.length >= 3)
    .map(([pid, ppid, rss, ...comm]) => ({ pid: Number(pid), ppid: Number(ppid), rssKb: Number(rss) || 0, comm: comm.join(" ") }));
}

function processTree(pid) {
  const rows = processRows();
  const children = new Map();
  for (const row of rows) {
    const list = children.get(row.ppid) ?? [];
    list.push(row);
    children.set(row.ppid, list);
  }
  const out = [];
  const walk = (parent) => {
    for (const child of children.get(parent) ?? []) {
      out.push(child);
      walk(child.pid);
    }
  };
  walk(pid);
  return out;
}

function alive(pid) { try { process.kill(pid, 0); return true; } catch { return false; } }
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
async function until(predicate, timeout = 60000, interval = 100) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await sleep(interval);
  }
  throw new Error("condition timed out");
}

async function runOnce(index) {
  const root = mkdtempSync(join(tmpdir(), "deepzora-wp13-perf-"));
  const home = join(root, "home");
  const workspace = join(root, "workspace");
  const user = join(root, "user");
  for (const dir of [home, workspace, user, join(root, "cache"), join(root, "state"), join(root, "config"), join(root, "xdg-cache")]) mkdirSync(dir, { recursive: true });
  const optionalComponentDir = join(root, "optional-component");
  mkdirSync(join(optionalComponentDir, "skills", "demo"), { recursive: true });
  writeFileSync(join(optionalComponentDir, "deepzora-plugin.json"), JSON.stringify({
    apiVersion: "deepzora.com/plugin/v2",
    name: "wp13-optional-component",
    version: "0.1.0",
    description: "WP-13 optional component size fixture",
    contributes: { skills: ["skills"] },
  }, null, 2) + "\n");
  writeFileSync(join(optionalComponentDir, "skills", "demo", "SKILL.md"), "---\nname: demo\ndescription: WP-13 optional component fixture\n---\nUse the optional component fixture.\n");
  writeFileSync(
    join(home, "config.toml"),
    'default_model = "perf-fixture/test"\n[desktop]\nlanguage = "en"\ncheck_updates = false\ntelemetry = false\nmetrics = false\n[[providers]]\nname = "perf-fixture"\nkind = "openai"\nbase_url = "' + providerBaseUrl + '"\nmodels = ["test"]\napi_key_env = "DEEPZORA_PERF_KEY"\n',
  );
  writeFileSync(join(home, ".env"), "DEEPZORA_PERF_KEY=fixture-only\n");
  const env = {
    ...process.env,
    HOME: user,
    USERPROFILE: user,
    DEEPZORA_HOME: home,
    DEEPZORA_STATE_HOME: join(root, "state"),
    DEEPZORA_CACHE_HOME: join(root, "cache"),
    XDG_CONFIG_HOME: join(root, "config"),
    XDG_CACHE_HOME: join(root, "xdg-cache"),
    DEEPZORA_PERF_KEY: "fixture-only",
  };
  let shell;
  try {
    const started = performance.now();
    shell = await electron.launch({
      executablePath: app,
      args: [`--user-data-dir=${join(root, "electron")}`],
      env,
      timeout: 90000,
    });
    const page = await shell.firstWindow();
    await page.waitForURL("deepzora://app/index.html", { waitUntil: "domcontentloaded", timeout: 90000 });
    await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 90000 });
    const invoke = (name, args = []) => page.evaluate(({ name, args }) => window.deepzoraDesktop.invoke(name, args), { name, args });
    await until(async () => { try { return typeof (await invoke("Version")) === "string"; } catch { return false; } }, 90000);
    const composer = page.locator("#composer-input");
    let createdSession = false;
    let activeTabId = "";
    try {
      await composer.waitFor({ state: "visible", timeout: 5000 });
    } catch {
      createdSession = true;
      const operationId = `wp13-perf-${process.pid}-${index}`;
      await invoke("BeginManualSessionCreation", [{ operationId, scope: "project", workspaceRoot: workspace }]);
      let creation = null;
      await until(async () => {
        creation = await invoke("GetManualSessionCreation", [operationId]);
        if (creation?.phase === "failed") throw new Error("session creation failed: " + creation.error);
        return creation?.phase === "ready";
      }, 60000);
      const tab = (await invoke("ListTabs")).find((item) => item.sessionId === creation.ref.sessionId);
      if (!tab) throw new Error("created session tab missing");
      activeTabId = tab.id;
      await invoke("SetActiveTab", [tab.id]);
      await composer.waitFor({ state: "visible", timeout: 60000 });
    }
    if (!activeTabId) {
      const tabs = await invoke("ListTabs");
      activeTabId = (tabs.find((item) => item.active) ?? tabs[0])?.id ?? "";
    }
    const startupMs = Math.round(performance.now() - started);
    if (idleSeconds > 0) await sleep(idleSeconds * 1000);
    const shellPid = shell.process().pid;
    const tree = processTree(shellPid);
    const rows = processRows();
    const self = rows.find((row) => row.pid === shellPid);
    const rssKb = (self?.rssKb ?? 0) + tree.reduce((sum, child) => sum + child.rssKb, 0);
    const sample = {
      index,
      startupMs,
      idleSeconds,
      createdSession,
      rssMb: Number((rssKb / 1024).toFixed(1)),
      processCount: 1 + tree.length,
      shellPid,
      children: tree.map((child) => ({ pid: child.pid, comm: child.comm })),
    };
    let replay = null;
    if (replayEvents > 0) {
      await composer.fill("PERF_REPLAY_PROMPT");
      const seedStarted = performance.now();
      await page.locator(".composer__btn--send").click();
      await page.waitForFunction(() => (document.querySelector(".chat-flow-scroll")?.innerText || "").includes("PERF_REPLAY_SENTINEL"), null, { timeout: 90000 });
      sample.firstReplyMs = Math.round(performance.now() - seedStarted);
      if (activeTabId) {
        await until(async () => !(await invoke("ListTabs")).find((item) => item.id === activeTabId)?.running, 90000);
      }
      const inputEvents = Math.floor(replayEvents / 2);
      const scrollEvents = replayEvents - inputEvents;
      replay = await page.evaluate(async ({ inputEvents, scrollEvents }) => {
        const composerEl = document.querySelector("#composer-input");
        const scroller = document.querySelector(".chat-flow-scroll");
        if (!composerEl || !scroller) return { error: "missing replay elements" };
        const setValue = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, "value")?.set;
        const inputLatencies = [];
        composerEl.focus();
        for (let i = 0; i < inputEvents; i += 1) {
          const t0 = performance.now();
          if (setValue) setValue.call(composerEl, composerEl.value + "a");
          else composerEl.value += "a";
          composerEl.dispatchEvent(new Event("input", { bubbles: true }));
          await Promise.resolve();
          composerEl.getBoundingClientRect();
          inputLatencies.push(performance.now() - t0);
        }
        const maxScroll = Math.max(0, scroller.scrollHeight - scroller.clientHeight);
        const scrollLatencies = [];
        for (let i = 0; i < scrollEvents; i += 1) {
          const t0 = performance.now();
          scroller.scrollTop = maxScroll > 0 ? Math.floor(((i % 11) / 10) * maxScroll) : i;
          scroller.dispatchEvent(new Event("scroll"));
          await Promise.resolve();
          void scroller.scrollTop;
          scrollLatencies.push(performance.now() - t0);
        }
        const rounded = (value) => Number(value.toFixed(3));
        const p95 = (values) => {
          if (!values.length) return 0;
          const ordered = [...values].sort((a, b) => a - b);
          return ordered[Math.max(0, Math.ceil(0.95 * ordered.length) - 1)];
        };
        return {
          inputEvents,
          scrollEvents,
          scrollHeight: scroller.scrollHeight,
          clientHeight: scroller.clientHeight,
          maxScroll,
          inputP95Ms: rounded(p95(inputLatencies)),
          scrollP95Ms: rounded(p95(scrollLatencies)),
          inputMaxMs: rounded(Math.max(...inputLatencies)),
          scrollMaxMs: rounded(Math.max(...scrollLatencies)),
          inputTotalMs: rounded(inputLatencies.reduce((sum, value) => sum + value, 0)),
          scrollTotalMs: rounded(scrollLatencies.reduce((sum, value) => sum + value, 0)),
        };
      }, { inputEvents, scrollEvents });
      sample.replay = replay;
      let optionalComponent = null;
      try {
        const planRaw = await invoke("PlanPluginInstall", [optionalComponentDir, { dryRun: true }]);
        const plan = JSON.parse(String(planRaw));
        const planId = String(plan?.planId || "");
        if (planId) {
          const installRaw = await invoke("InstallPlugin", [optionalComponentDir, { dryRun: false, planId }]);
          const installedDir = join(home, "plugins", "wp13-optional-component");
          if (existsSync(installedDir)) {
            const stats = treeStats(installedDir);
            optionalComponent = { planId, bytes: stats.bytes, files: stats.files, installResult: String(installRaw).slice(0, 200) };
          } else {
            optionalComponent = { planId, error: "installed directory missing" };
          }
        } else {
          optionalComponent = { error: "plan missing planId" };
        }
      } catch (error) {
        optionalComponent = { error: String(error) };
      }
      sample.optionalComponent = optionalComponent;
    }
    const childPids = tree.map((child) => child.pid);
    await shell.close();
    shell = null;
    await sleep(300);
    sample.childrenExited = childPids.every((pid) => !alive(pid));
    return sample;
  } finally {
    if (shell) { try { await shell.close(); } catch {} }
  }
}

const samples = [];
for (let index = 0; index < runs; index += 1) {
  samples.push(await runOnce(index));
}
const sorted = (values) => [...values].sort((a, b) => a - b);
const median = (values) => {
  const values2 = sorted(values);
  const mid = Math.floor(values2.length / 2);
  return values2.length % 2 ? values2[mid] : (values2[mid - 1] + values2[mid]) / 2;
};
await new Promise((done) => providerServer.close(done));
const replaySamples = samples.map((sample) => sample.replay).filter((replay) => replay && !replay.error);
const firstReplySamples = samples.map((sample) => sample.firstReplyMs).filter((value) => Number.isFinite(value));
const replayMedian = (key) => replaySamples.length === samples.length ? Number(median(replaySamples.map((replay) => replay[key])).toFixed(3)) : null;
const componentSamples = samples.map((sample) => sample.optionalComponent).filter((component) => component && Number.isFinite(component.bytes) && component.bytes > 0);
const acceptanceReady = runs >= 10 && idleSeconds >= 300 && replayEvents >= 200
  && replaySamples.length === samples.length && replaySamples.every((replay) => replay.maxScroll > 0)
  && firstReplySamples.length === samples.length && componentSamples.length === samples.length;
const result = {
  scenario: "WP-13-performance-baseline-pilot",
  commit: execFileSync("git", ["rev-parse", "--short", "HEAD"], { cwd: repo, encoding: "utf8" }).trim(),
  app,
  appBundle: appBundleStats ? { root: bundleRoot, bytes: appBundleStats.bytes, files: appBundleStats.files } : null,
  platform: process.platform + " " + process.arch,
  acceptanceReady,
  runs,
  idleSeconds,
  replayEvents,
  samples,
  medians: {
    startupMs: median(samples.map((sample) => sample.startupMs)),
    rssMb: Number(median(samples.map((sample) => sample.rssMb)).toFixed(1)),
    inputP95Ms: replayMedian("inputP95Ms"),
    scrollP95Ms: replayMedian("scrollP95Ms"),
    firstReplyMs: firstReplySamples.length ? median(firstReplySamples) : null,
    optionalComponentBytes: componentSamples.length === samples.length ? median(componentSamples.map((component) => component.bytes)) : null,
  },
  notes: [
    "This harness measures packaged Electron bundle size, startup to composer visibility, idle process-tree RSS, first-chunk UI turnaround, a fixed DOM replay of 100 input + 100 scroll events, and the installed size of a minimal resource-only optional plugin installed through PlanPluginInstall/InstallPlugin in the isolated home.",
    "The replay transcript is seeded after the idle sample with a local mock OpenAI-compatible SSE response that sends the first chunk immediately and the remaining body after 25 ms; the local fixture latency is included only in firstReplyMs, while DOM replay timings cover dispatch through synchronous React update and layout read.",
    "A pilot run with fewer than 10 runs, under 300 s idle, or fewer than 200 replay events is tooling verification only, not WP-13 acceptance.",
    "A native Rune candidate measurement still requires the completed WP-11/13 native client."
  ],
};
const output = join(evidence, acceptanceReady ? "result.json" : "pilot.json");
writeFileSync(output, JSON.stringify(result, null, 2) + "\n");
console.log(JSON.stringify(result, null, 2));
