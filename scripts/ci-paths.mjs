#!/usr/bin/env node

import { execFileSync } from "node:child_process";
import { appendFileSync, readFileSync, realpathSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { desktopPlan, validationPlan } from "./ci-plan.mjs";

const ZERO_SHA = /^0{40}$/;
const ROOT_DOC = /^(?:\.github\/(?:ISSUE_TEMPLATE\/)?)?[^/]+\.md$/;
// Other Markdown under these trees can be bundled assets, skills or policy.
const MODULE_DOCS = new Set([
  "desktop/AGENTS.md", "desktop/README.md", "desktop/electron/README.md",
  "desktop/frontend/src/components/harness-chat/README.md",
  "internal/shellrun/README.md", "tools/pathidentityprobe/README.md", "website/README.md",
]);
// These surfaces do not own Go or Desktop jobs.
const OWN_WORKFLOW_SURFACE = String.raw`website\/|supabase\/|scripts\/configure-report-ingest-token\.mjs$|\.github\/workflows\/(?:website|supabase-reports)\.yml$`;
const ROOT_UNRELATED = new RegExp(String.raw`^(?:desktop\/|workers\/|${OWN_WORKFLOW_SURFACE})`);
const KNOWN_INDEPENDENT = new RegExp(String.raw`^(?:workers\/|tools\/|${OWN_WORKFLOW_SURFACE})`);
const DOC_ASSET = /^docs\/(?:.*\.(?:md|png|svg|jpe?g|webp|ico|html)|desktop-(?:migration|contract)\/inventory\.json|\.nojekyll)$/;
const NOTES = /^release-notes\/(?:releases\.json|.*\.md)$/;
const CODEQL = /^\.github\/(?:codeql\/|workflows\/codeql\.yml$)/;
const DESKTOP_BENCHMARKS = /^(?:internal\/(?:(?:session|config|tool\/sessiontool)\/|fileops\/native_windows\.go$)|desktop\/(?:internal\/workspacestate\/|(?:app|settings_app|app_settings|app_session|sessions?|session_[^/]+|history_(?:catalog|current_sources|read_snapshots|session_snapshot|snapshot)|read_snapshot_store|meta_config_readonly)(?:_test)?\.go$))/;
const ROUTER = /^(?:\.github\/workflows\/ci(?:-checks)?\.yml|scripts\/ci-(?:paths|plan)\.mjs)$/;
let embeddedDocs;

function isEmbeddedDoc(path) {
  if (!path.startsWith("docs/")) return false;
  embeddedDocs ??= readFileSync(new URL("../docs/embed.go", import.meta.url), "utf8")
    .split("\n").filter(line => line.startsWith("//go:embed "))
    .flatMap(line => line.trim().split(/\s+/).slice(1));
  // The current manifest uses plain file names. Broader embed patterns must
  // never silently exclude a shipped file from product checks.
  return !embeddedDocs.length || embeddedDocs.some(name => /[^\w.-]/.test(name) || path === `docs/${name}`);
}

const ROOT_TOOLING = /^(?:Makefile|\.golangci[^/]*)$/;
const GO_INPUT = /(?:\.go|(?:^|\/)go\.(?:mod|sum|work|work\.sum))$/;
const SHARED_SERVICE_GO = /^desktop\/(?:[^/]+\.go|go\.(?:mod|sum)$|internal\/)/;
const WEB_SURFACE = /^(?:scripts\/(?:build-web-ui\.mjs|prepare-web-ui(?:\.test)?\.mjs|build-workbench-web\.sh|test-web-workspace\.py)|desktop\/(?:web[^/]*\.go|service(?:_test)?\.go)|internal\/(?:weboptions\/|cli\/web\.go))/;
const FRONTEND = /^desktop\/frontend\//;
const DESKTOP_MANIFEST = /^(?:desktop\/(?:package\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml|\.npmrc)|desktop\/frontend\/(?:package\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml|\.npmrc|\.node-version|vite\.config\.[cm]?[jt]s|tsconfig[^/]*\.json))$/;
const ELECTRON = /^(?:desktop\/electron\/|desktop\/(?:package\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml)$)/;
const PACKAGING = /^(?:desktop\/(?:packaging\/|build\/|internal\/upgradefixture\/|cmd\/windows-upgrade-fixture\/)|scripts\/(?:desktop-build|package-windows-desktop|install-nsis|check-windows-uninstaller|finalize-windows-signed-candidate|test-windows-(?:installer-startup|startup-recovery|upgrade-startup|legacy-update)|windows-(?:upgrade-ui-evidence|acceptance-environment))\b)/;
const RELEASE_CONTROL = [
  /^(?:npm\/|\.goreleaser\.yaml$)/,
  /^scripts\/(?:build-release-cli-candidate|prepare-web-ui(?:\.test)?\.mjs|publish-homebrew-cask|finalize-npm-official-release|decide-cli-release-publication|resolve-(?:cli|npm)-release|validate-cli-release-manifest)/,
  /^\.github\/(?:release-signing|workflows\/(?:release[^/]*|certum-signing-smoke|macos-signing-check|apple-notary-log))\.yml$/,
  /^scripts\/(?:fixtures\/desktop-release|release-|resolve-release-candidate|validate-release-|verify-release-|reconcile-release-publication|fetch-stable-release-manifest|check-release-public-access|test-release-control-contracts)/,
  /^scripts\/(?:publish-github-update-pointer|publish-desktop-github-release|desktop-release-(?:artifacts|files)|desktop-downloads|finalize-windows-signed-candidate|verify-stable-release-artifacts)/,
  /^scripts\/(?:certum[-/]|sign-certum|validate-certum-configuration|verify-candidate-signing-repair|verify-windows-authenticode)/,
  /^scripts\/(?:compare-desktop-release-(?:manifests|versions)|decide-desktop-pointer-update|check-candidate-desktop-prefix|resolve-desktop-(?:candidate|release))\.sh$/,
  /^scripts\/(?:github-release-bootstrap|check-single-release-public-contract|validate-desktop-release-manifest|validate-stable-(?:candidate|release-record)|verify-desktop-release-(?:directory|manifest-assets))\./,
  /^website\/release\.mjs$/,
];
const DESKTOP_GO = /^(?:desktop\/(?:[^/]+\.go|go\.(?:mod|sum)|cmd\/|internal\/)|internal\/|cmd\/|go\.(?:mod|sum)$)/;
const SDK = /^internal\/extension\//;
const WINDOWS_BUILTIN = /^(?:internal\/(?:tool\/builtin\/|tool\/tool\.go$|sandbox\/|permission\/|permissionpreset\/)|scripts\/windows-pr-contract-tests(?:\.test)?\.mjs$)/;
const CI_CONTROL = /^(?:\.github\/workflows\/ci(?:-[^/]*)?\.yml|\.github\/actions\/|scripts\/(?:ci-[^/]+|desktop-test-[^/]+|check-desktop-build-contract)\.(?:mjs|py)|\.node-version$|\.go-version$)/;
const HOST_BRIDGE = /^desktop\/frontend\/src\/(?:generated\/|lib\/(?:\w+Bridge|browserHost|desktopHost|webTransport)\.ts$|app-runtime\/desktopBridgeAdapter\.ts$|(?:.*\/)?(?:bridge[^/]*|hostEvents|hostRecoverySteer)\.ts$|.*\.bridge\.ts$)/;
const FRONTEND_EXECUTION = /^desktop\/frontend\/scripts\//;
const MEMORY_CONTROL = /^(?:\.github\/workflows\/app-memory\.yml|scripts\/ci-paths(?:\.test)?\.mjs|\.node-version)$/;
const MEMORY_FULL = /^(?:desktop\/frontend\/(?:bench\/app-(?:memory|browser|page-actions)[^/]*|src\/(?:App(?:Runtime)?\.tsx|app-runtime\/.*|app-shell\/.*|components\/Transcript(?:Cards)?\.tsx|lib\/(?:useController[^/]*|subscriptionScope|useNavigationSurface|navigationSurfaceTransition|keyedResource|fileResource|useWorkspaceChangesResource|mcpServerLifecycle|fileNavigationLifetime|bridge(?:BenchFixtures|HistoryFixtures)?)\.[^/]+))|\.github\/workflows\/app-memory\.yml|scripts\/ci-paths(?:\.test)?\.mjs)$/;

const FLAG_NAMES = ["code", "desktop", "desktop_go", "frontend", "browser", "memory", "memory_full", "electron", "native", "packaging", "sdk", "windows_builtin", "release_control", "notes_only"];

function normalized(path) {
  return path.replaceAll("\\", "/").replace(/^\.\//, "");
}

function setReason(reasons, flag, path, reason) {
  if (!reasons[flag]) reasons[flag] = [];
  reasons[flag].push(`${path} (${reason})`);
}

export function classifyPaths(input, { full = false } = {}) {
  const files = [...new Set(input.map(normalized).filter(Boolean))].sort();
  const flags = Object.fromEntries(FLAG_NAMES.map(name => [name, false]));
  const reasons = {};
  const notesOnly = files.length > 0 && files.every(path => NOTES.test(path));
  if (full) {
    for (const name of FLAG_NAMES) flags[name] = name !== "notes_only";
    for (const name of FLAG_NAMES.filter(name => name !== "notes_only")) setReason(reasons, name, "event", "full validation");
    return { files, flags, reasons, unknown: [], plan: desktopPlan(flags) };
  }
  flags.notes_only = notesOnly;
  const unknown = [];
  for (const path of files) {
    // The CLI now imports this module. Its source and dependency changes must
    // exercise root consumers as well as the native/Desktop module.
    if (SHARED_SERVICE_GO.test(path)) {
      flags.code = true;
      setReason(reasons, "code", path, "shared application service imported by CLI");
    }
    if (WEB_SURFACE.test(path)) {
      for (const flag of ["code", "desktop", "desktop_go", "frontend", "browser"]) {
        flags[flag] = true;
        setReason(reasons, flag, path, "shared Web service and CLI packaging");
      }
    }
    if (isEmbeddedDoc(path) || path === "docs/embed.go" || path === "release-notes/embed.go") {
      for (const name of ["code", "desktop_go"]) {
        flags[name] = true;
        setReason(reasons, name, path, "embedded application input");
      }
      continue;
    }
    if (ROOT_DOC.test(path) || MODULE_DOCS.has(path) || DOC_ASSET.test(path) || NOTES.test(path) || CODEQL.test(path)) continue;
    const releaseControl = RELEASE_CONTROL.some(pattern => pattern.test(path));
    if (releaseControl) {
      flags.release_control = true;
      setReason(reasons, "release_control", path, "release control plane");
    }
    if (SDK.test(path)) {
      flags.sdk = true;
      setReason(reasons, "sdk", path, "generated extension protocol source");
    }
    if (WINDOWS_BUILTIN.test(path)) {
      flags.windows_builtin = true;
      setReason(reasons, "windows_builtin", path, "Windows shell, workspace or sandbox contract");
    }
    // Route changes exercise product and protocol contracts together.
    if (CI_CONTROL.test(path)) {
      for (const flag of FLAG_NAMES.filter(name => !["notes_only", "memory", "memory_full"].includes(name))) {
        flags[flag] = true;
        setReason(reasons, flag, path, "CI routing contract");
      }
    }
    if (MEMORY_CONTROL.test(path)) {
      for (const flag of ["memory", "memory_full"]) {
        flags[flag] = true;
        setReason(reasons, flag, path, "memory workflow or shared routing contract");
      }
    }
    // Release tooling can itself be a Go package in the root module.
    if ((!releaseControl && !ROOT_UNRELATED.test(path)) || (GO_INPUT.test(path) && !path.startsWith("desktop/"))) {
      flags.code = true;
      setReason(reasons, "code", path, "root module input");
    }
    // A focused Windows check is additional coverage for shared Go inputs,
    // not an exemption from their desktop/native ownership.
    const ownedInfrastructure = releaseControl || CI_CONTROL.test(path) || MEMORY_CONTROL.test(path) || WEB_SURFACE.test(path) || (path.startsWith("scripts/") && WINDOWS_BUILTIN.test(path));
    if (ROOT_TOOLING.test(path) || ((KNOWN_INDEPENDENT.test(path) || ownedInfrastructure) && !PACKAGING.test(path))) continue;

    const frontend = FRONTEND.test(path) || DESKTOP_MANIFEST.test(path);
    const electron = ELECTRON.test(path);
    const packaging = PACKAGING.test(path);
    const desktopGo = DESKTOP_GO.test(path) || (path.startsWith("desktop/") && GO_INPUT.test(path));
    if (HOST_BRIDGE.test(path) || DESKTOP_MANIFEST.test(path) || FRONTEND_EXECUTION.test(path)) {
      flags.native = true;
      setReason(reasons, "native", path, "host bridge or desktop toolchain input");
    }
    if (frontend) {
      for (const flag of ["frontend", "browser", "memory"]) {
        flags[flag] = true;
        setReason(reasons, flag, path, "frontend build input");
      }
      if (MEMORY_FULL.test(path)) {
        flags.memory_full = true;
        setReason(reasons, "memory_full", path, "App lifecycle or memory screening input");
      }
    }
    if (electron) {
      flags.electron = true;
      setReason(reasons, "electron", path, "Electron shell input");
    }
    if (packaging) {
      flags.packaging = true;
      setReason(reasons, "packaging", path, "packaging input");
    }
    if (desktopGo) {
      flags.desktop_go = true;
      setReason(reasons, "desktop_go", path, "Desktop or shared Go input");
    }
    if (!(frontend || electron || packaging || desktopGo)) unknown.push(path);
  }
  if (unknown.length > 0) {
    for (const flag of FLAG_NAMES.filter(name => name !== "notes_only")) {
      flags[flag] = true;
      for (const path of unknown) setReason(reasons, flag, path, "unknown path; fail closed");
    }
  }
  flags.native ||= flags.desktop_go || flags.electron || flags.packaging;
  if (flags.native && !reasons.native) setReason(reasons, "native", "derived", "Desktop integration input");
  flags.desktop = flags.native || flags.frontend || flags.browser;
  if (flags.desktop) setReason(reasons, "desktop", "derived", "one or more Desktop surfaces changed");
  return { files, flags, reasons, unknown, plan: desktopPlan(flags) };
}

// A reviewed catalog push also starts release-candidate.yml on this exact SHA.
// Manual qualification and missing/empty diffs use the same complete plan.
export function classifyEvent(files, { full = false, mode = "pull_request" } = {}) {
  const complete = full || !files.length || (mode === "push" && files.some(path => normalized(path) === "release-notes/releases.json"));
  const result = classifyPaths(files, { full: complete });
  const affects = pattern => result.files.some(path => pattern.test(path));
  const all = complete || result.unknown.length > 0 || affects(ROUTER);
  const scanAll = all || affects(CODEQL);
  const languages = [];
  if (scanAll || affects(GO_INPUT)) languages.push("go");
  if (scanAll || affects(/\.(?:[cm]?[jt]sx?|html?|vue)$/i) ||
    affects(/(?:^|\/)(?:package(?:-lock)?\.json|pnpm-(?:lock|workspace)\.yaml|tsconfig[^/]*\.json)$/)) {
    languages.push("javascript-typescript");
  }
  if (scanAll || affects(/^\.github\/(?:actions|workflows)\//)) languages.push("actions");
  const website = all || result.files.some(path => path.startsWith("website/") && !MODULE_DOCS.has(path)) ||
    affects(/^\.github\/workflows\/website\.yml$/) ||
    affects(/^internal\/releaseassets\/desktop\.json$|^scripts\/release-(?:website-deploy|r2-mirror)/);
  const notes = all || affects(/^release-notes\/|^scripts\/(?:release-(?:notes|credits|event|entrypoint)|desktop-(?:release-files|downloads))/);
  const benchmarks = all || affects(DESKTOP_BENCHMARKS);
  return { ...result, validation: validationPlan(result.flags, { website, notes, languages, benchmarks }) };
}

export function changedFiles({ base, head = "HEAD", mode = "pull_request", cwd = process.cwd() }) {
  if (!base || ZERO_SHA.test(base) || !head || ZERO_SHA.test(head)) throw new Error("a non-zero base and head SHA are required");
  for (const sha of [base, head]) execFileSync("git", ["cat-file", "-e", `${sha}^{commit}`], { cwd, stdio: "ignore" });
  const range = mode === "pull_request" ? `${base}...${head}` : `${base}..${head}`;
  return execFileSync("git", ["diff", "--no-renames", "--name-only", "-z", range], { cwd, encoding: "utf8" }).split("\0").filter(Boolean);
}

function parseArgs(argv) {
  const args = {};
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--full") args.full = true;
    else if (argv[i] === "--ci") args.ci = true;
    else if (argv[i].startsWith("--")) args[argv[i].slice(2).replaceAll("-", "_")] = argv[++i];
    else throw new Error(`unexpected argument ${argv[i]}`);
  }
  return args;
}

function summary(result) {
  if (result.validation) {
    const { code, contracts, lint, desktop, website, notes, languages } = result.validation;
    const selected = [
      "Documentation and local links",
      notes && "Release notes and credits",
      website && "Website and download inventory",
      contracts && "Workflow, signing and release contracts",
      code && "Root tests on Linux, macOS and Windows, plus race checks",
      lint && "Go lint and repository checks",
      desktop.build && "Frontend build, type checks, unit tests and Chromium regressions",
      desktop.native && "Electron, packaging and three-platform Desktop tests",
      languages.length > 0 && `CodeQL (${languages.join(", ")})`,
    ].filter(Boolean);
    const reason = result.unknown.length ? "Unknown inputs require full validation."
      : !result.files.length ? "Full validation requested or no usable diff."
      : `${result.files.length} changed files.`;
    return ["## CI plan", "", reason, "", ...selected.map(name => `- ${name}`), ""].join("\n");
  }
  const lines = ["## CI path decision", "", "| Surface | Run | Trigger |", "| --- | --- | --- |"];
  for (const name of FLAG_NAMES) lines.push(`| ${name} | ${result.flags[name]} | ${(result.reasons[name] ?? ["none"]).join("<br>")} |`);
  lines.push("", `Changed files: ${result.files.length}`, "", ...result.files.map(path => `- \`${path}\``));
  return lines.join("\n") + "\n";
}

function isMainModule() {
  // stdin/eval hosts can provide a sentinel or a nonexistent argv[1]. Importing
  // this module must not require that host argument to name a filesystem entry.
  if (!process.argv[1] || process.argv[1] === "-") return false;
  try {
    return import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href;
  } catch {
    return false;
  }
}

if (isMainModule()) {
  try {
    const args = parseArgs(process.argv.slice(2));
    let files;
    if (args.files) files = readFileSync(args.files, "utf8").split("\0").filter(Boolean);
    else if (args.full && !args.base) files = [];
    else {
      try {
        files = changedFiles({ base: args.base, head: args.head, mode: args.mode });
      } catch (error) {
        if (!args.ci) throw error;
        console.warn(`Cannot identify changed paths. Running full validation. ${error.message}`);
        files = [];
      }
    }
    const result = args.ci ? classifyEvent(files, args) : classifyPaths(files, { full: args.full });
    let output = Object.entries(result.flags).map(([key, value]) => `${key}=${value}\n`).join("") + `desktop_plan=${JSON.stringify(result.plan)}\n`;
    if (args.ci) output += `plan=${JSON.stringify(result.validation)}\n`;
    if (args.github_output) appendFileSync(args.github_output, output);
    else process.stdout.write(output);
    if (args.summary) appendFileSync(args.summary, summary(result));
  } catch (error) {
    console.error(`ci-paths: ${error.message}`);
    process.exitCode = 1;
  }
}
