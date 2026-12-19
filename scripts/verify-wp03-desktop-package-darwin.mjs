#!/usr/bin/env node
// Verify the locally packaged macOS Electron app produced by
// scripts/desktop-build.sh: artifact hashes/sizes, build metadata, launching the
// packaged Deepzora.app with a disposable home, contract handshake, Version /
// Platform commands, no renderer Node globals, no page errors, and child service
// exit on shell close. This is an unsigned local dev build, not a signed or
// notarized release.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repo = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const shellRoot = resolve(repo, "desktop/electron");
const requireElectron = createRequire(resolve(shellRoot, "package.json"));
const { _electron: electron } = requireElectron("playwright");
const args = process.argv.slice(2);
let evidence = resolve(repo, "docs/plans/deepzora-refactor/wp-03/evidence/desktop-package-darwin");
let candidate = resolve(repo, "desktop/build/candidate/darwin-arm64/Deepzora.app");
let version = "v0.0.0";
for (let i = 0; i < args.length; i += 1) {
  if (args[i] === "--evidence") evidence = resolve(args[i + 1]);
  else if (args[i] === "--candidate") candidate = resolve(args[i + 1]);
  else if (args[i] === "--version") version = args[i + 1];
}
if (process.platform !== "darwin") throw new Error("this verification requires macOS");
mkdirSync(evidence, { recursive: true });
const executable = join(candidate, "Contents/MacOS/Deepzora");
const buildInfoPath = join(candidate, "Contents/Resources/build.json");
if (!existsSync(executable)) throw new Error("packaged app executable missing: " + executable);
if (!existsSync(buildInfoPath)) throw new Error("packaged build.json missing: " + buildInfoPath);
const build = JSON.parse(readFileSync(buildInfoPath, "utf8"));
const normalized = version.replace(/^v/, "");
const artifacts = {
  dmg: resolve(repo, `dist/Deepzora-${normalized}-macOS-arm64.dmg`),
  zip: resolve(repo, `dist/Deepzora-${normalized}-macOS-arm64.zip`),
};
const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");
const artifactInfo = Object.fromEntries(Object.entries(artifacts).map(([kind, path]) => [kind, {
  path: path.startsWith(repo) ? path.slice(repo.length + 1) : path,
  exists: existsSync(path),
  bytes: existsSync(path) ? statSync(path).size : 0,
  sha256: existsSync(path) ? sha(path) : null,
}]));

const errors = [];
const consoleMessages = [];
const checks = {};
const root = mkdtempSync(join(tmpdir(), "deepzora-wp03-packaged-"));
const home = join(root, "home");
mkdirSync(home);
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
const sleep = (ms) => new Promise((wait) => setTimeout(wait, ms));
const invoke = (name, args = []) => page.evaluate(({ name, args }) => window.deepzoraDesktop.invoke(name, args), { name, args });
async function until(predicate, label, timeout = 60000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise((wait) => setTimeout(wait, 100));
  }
  throw new Error("condition timed out: " + label);
}

let shell;
let page;
let started = Date.now();
try {
  started = Date.now();
  checks["build_metadata_matches"] = build.schemaVersion === 1 && build.version === version
    && build.platform === "darwin/arm64" && build.electron === "45.6.2" && typeof build.commit === "string" && build.commit.length === 40;
  checks["release_artifacts_exist"] = Object.values(artifactInfo).every((info) => info.exists && info.bytes > 50 * 1024 * 1024 && info.sha256?.length === 64);

  shell = await electron.launch({
    executablePath: executable,
    args: [`--user-data-dir=${join(root, "electron")}`],
    env: {
      ...process.env,
      DEEPZORA_HOME: home,
      DEEPZORA_STATE_HOME: home,
      DEEPZORA_CACHE_HOME: join(root, "cache"),
    },
    timeout: 60000,
  });
  page = await shell.firstWindow();
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => consoleMessages.push(message.type() + ": " + message.text()));
  await page.waitForURL("deepzora://app/index.html", { waitUntil: "domcontentloaded", timeout: 60000 });
  await page.waitForFunction(() => Boolean(window.deepzoraDesktop) && !document.querySelector(".boot-shell"), null, { timeout: 60000 });
  await until(async () => { try { return typeof (await invoke("Version")) === "string"; } catch { return false; } }, "packaged service ready");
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
  const versionResult = await invoke("Version");
  const platformResult = await invoke("Platform");
  checks["packaged_window_loaded"] = info.url.startsWith("deepzora://app/index.html")
    && info.contractDigest.startsWith("sha256:") && info.commands > 500 && info.protocolVersion === 11;
  checks["packaged_service_commands"] = versionResult === version && platformResult === "darwin";
  checks["no_renderer_node_globals"] = info.hasNodeGlobals === false;
  checks["no_page_errors"] = errors.length === 0;
  await page.screenshot({ path: join(evidence, "packaged-app.png") });

  const shellPid = shell.process().pid;
  const children = processTable(shellPid);
  const childPids = children.map((child) => child.pid);
  await shell.close();
  shell = null;
  await sleep(300);
  checks["packaged_service_child_exits_with_shell"] = childPids.length > 0 && childPids.every((pid) => !alive(pid));

  const passed = Object.values(checks).every(Boolean);
  const result = {
    scenario: "WP-03-local-darwin-package",
    surface: "packaged macOS Deepzora.app (unsigned local dev build)",
    duration_s: Number(((Date.now() - started) / 1000).toFixed(2)),
    checks,
    passed,
    build,
    artifacts: artifactInfo,
    app: {
      candidatePath: candidate.startsWith(repo) ? candidate.slice(repo.length + 1) : candidate,
      version: versionResult,
      platform: platformResult,
      ...info,
      childProcesses: children.length,
    },
    notes: [
      "Unsigned local dev package from scripts/desktop-build.sh darwin/arm64 " + version + "; no Developer ID signing, notarization, stapling or Gatekeeper quarantine test.",
      "The version argument must be numeric X.Y.Z; v0.0.0-dev is rejected by scripts/desktop-downloads.mjs.",
    ],
  };
  writeFileSync(join(evidence, "result.json"), JSON.stringify(result, null, 2) + "\n");
  writeFileSync(join(evidence, "build.json"), JSON.stringify(build, null, 2) + "\n");
  writeFileSync(join(evidence, "browser-errors.json"), JSON.stringify(errors, null, 2) + "\n");
  writeFileSync(join(evidence, "console.txt"), consoleMessages.join("\n"));
  console.log(JSON.stringify(result, null, 2));
  process.exitCode = passed ? 0 : 1;
} catch (error) {
  const failure = { scenario: "WP-03-local-darwin-package", error: String(error?.stack || error), checks, artifacts: artifactInfo, build };
  writeFileSync(join(evidence, "failure.json"), JSON.stringify(failure, null, 2) + "\n");
  console.log(JSON.stringify(failure, null, 2));
  process.exitCode = 1;
} finally {
  if (shell) { try { await shell.close(); } catch {} }
}
