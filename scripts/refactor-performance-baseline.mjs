#!/usr/bin/env node
// Reproducible startup/memory baseline harness for WP-13.
// Defaults match the acceptance sizes (10 starts, 300 s idle); pass smaller
// --runs/--idle-seconds for a quick smoke only.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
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
  let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-13/evidence/performance-baseline");
  let app = resolve(repo, "desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora");
  const args = process.argv.slice(2);
  for (let i = 0; i < args.length; i += 1) {
    if (args[i] === "--runs") runs = Math.max(1, Number(args[++i]) || 1);
    else if (args[i] === "--idle-seconds") idleSeconds = Math.max(0, Number(args[++i]) || 0);
    else if (args[i] === "--evidence") evidence = resolve(args[++i]);
    else if (args[i] === "--app") app = resolve(args[++i]);
    else throw new Error("unknown argument: " + args[i]);
  }
  return { runs, idleSeconds, evidence, app };
}

const { runs, idleSeconds, evidence, app } = parseArgs();
if (!existsSync(app)) throw new Error("app executable not found: " + app);
mkdirSync(evidence, { recursive: true });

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
  writeFileSync(join(home, "config.toml"), 'default_model = "perf-fixture/test"\n[desktop]\nlanguage = "en"\ncheck_updates = false\ntelemetry = false\nmetrics = false\n[[providers]]\nname = "perf-fixture"\nkind = "openai"\nbase_url = "http://127.0.0.1:9/v1"\nmodels = ["test"]\napi_key_env = "DEEPZORA_PERF_KEY"\n');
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
      await invoke("SetActiveTab", [tab.id]);
      await composer.waitFor({ state: "visible", timeout: 60000 });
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
const result = {
  scenario: "WP-13-performance-baseline-pilot",
  commit: execFileSync("git", ["rev-parse", "--short", "HEAD"], { cwd: repo, encoding: "utf8" }).trim(),
  app,
  platform: process.platform + " " + process.arch,
  acceptanceReady: runs >= 10 && idleSeconds >= 300,
  runs,
  idleSeconds,
  samples,
  medians: {
    startupMs: median(samples.map((sample) => sample.startupMs)),
    rssMb: Number(median(samples.map((sample) => sample.rssMb)).toFixed(1)),
  },
  notes: [
    "This harness measures packaged Electron startup to composer visibility and process-tree RSS.",
    "A pilot run with fewer than 10 runs or under 300 s idle is tooling verification only, not WP-13 acceptance.",
    "A native Rune candidate measurement still requires the completed WP-11/13 native client."
  ],
};
const output = join(evidence, runs >= 10 && idleSeconds >= 300 ? "result.json" : "pilot.json");
writeFileSync(output, JSON.stringify(result, null, 2) + "\n");
console.log(JSON.stringify(result, null, 2));
