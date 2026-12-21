import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";

test("shared Web changes exercise CLI, service, frontend and real browser checks", () => {
  for (const path of ["scripts/build-web-ui.mjs", "scripts/prepare-web-ui.mjs", "scripts/build-workbench-web.sh", "scripts/test-web-workspace.py", "desktop/service.go", "desktop/web_http.go", "internal/cli/web.go", "internal/weboptions/options.go"]) {
    const result = classifyPaths([path]);
    assert.deepEqual(result.unknown, [], path);
    for (const flag of ["code", "desktop_go", "frontend", "browser"]) assert.equal(result.flags[flag], true, `${path}: ${flag}`);
  }
});
import { pathToFileURL } from "node:url";
import { changedFiles, classifyEvent, classifyPaths } from "./ci-paths.mjs";

test("shared application service inputs also validate root CLI consumers", () => {
  for (const path of ["desktop/app.go", "desktop/go.mod", "desktop/go.sum", "desktop/internal/hostrpc/server.go"]) {
    const { flags, unknown } = classifyPaths([path]);
    assert.deepEqual(unknown, [], path);
    assert.equal(flags.code, true, path);
    assert.equal(flags.native, true, path);
  }
});

test("explicit documentation skips build surfaces", () => {
  for (const path of ["README.md", "docs/guide.md", "desktop/AGENTS.md", "desktop/README.md", "desktop/electron/README.md",
    "desktop/frontend/src/components/harness-chat/README.md", "internal/shellrun/README.md", "tools/pathidentityprobe/README.md", "website/README.md"]) {
    const { flags, unknown, validation } = classifyEvent([path]);
    assert.equal(flags.desktop, false, path);
    assert.equal(flags.memory, false, path);
    assert.equal(validation.checks || validation.website, false, path);
    assert.deepEqual(unknown, [], path);
  }
  assert.equal(classifyEvent(["website/README.md", "website/build.mjs"]).validation.website, true);
  for (const path of ["internal/guardian/guardian_policy.md", "internal/skill/builtincontent/deepzora-guide/SKILL.md",
    "desktop/frontend/public/provider-icons/SOURCE.md"]) {
    assert.equal(classifyEvent([path]).validation.checks, true, path);
  }
});

test("website and report-ingest inputs stay with their own workflows", () => {
  for (const path of ["website/src/index.html", "website/.node-version", "supabase/functions/ingest/index.ts",
    "scripts/configure-report-ingest-token.mjs", ".github/workflows/website.yml", ".github/workflows/supabase-reports.yml"]) {
    const { flags, unknown } = classifyPaths([path]);
    assert.deepEqual(Object.keys(flags).filter(name => flags[name]), [], path);
    assert.deepEqual(unknown, [], path);
  }
  assert.equal(classifyPaths(["websites/index.html"]).unknown.length, 1);
});

test("frontend inputs select frontend checks and shared manifests also select native validation", () => {
  for (const path of ["desktop/frontend/src/components/Button.tsx", "desktop/frontend/public/help.md", "desktop/frontend/vite.config.ts", "desktop/pnpm-lock.yaml"]) {
    const { flags } = classifyPaths([path]);
    for (const name of ["desktop", "frontend", "browser", "memory"]) assert.equal(flags[name], true, `${path}: ${name}`);
    assert.equal(flags.native, path.includes("vite.config") || path.includes("pnpm-lock"), path);
    assert.equal(flags.memory_full, false, path);
  }
});

test("App lifecycle and memory protocol inputs select the full memory screen", () => {
  for (const path of [
    "desktop/frontend/src/App.tsx",
    "desktop/frontend/src/AppRuntime.tsx",
    "desktop/frontend/src/app-runtime/AppRuntime.tsx",
    "desktop/frontend/src/app-shell/AppShell.tsx",
    "desktop/frontend/src/components/Transcript.tsx",
    "desktop/frontend/src/components/TranscriptCards.tsx",
    "desktop/frontend/src/lib/useController.ts",
    "desktop/frontend/src/lib/useControllerProfileCommands.ts",
    "desktop/frontend/src/lib/subscriptionScope.ts",
    "desktop/frontend/src/lib/useNavigationSurface.ts",
    "desktop/frontend/src/lib/navigationSurfaceTransition.ts",
    "desktop/frontend/src/lib/keyedResource.ts",
    "desktop/frontend/src/lib/fileResource.ts",
    "desktop/frontend/src/lib/useWorkspaceChangesResource.ts",
    "desktop/frontend/src/lib/mcpServerLifecycle.ts",
    "desktop/frontend/src/lib/fileNavigationLifetime.ts",
    "desktop/frontend/src/lib/bridge.ts",
    "desktop/frontend/src/lib/bridgeBenchFixtures.ts",
    "desktop/frontend/src/lib/bridgeHistoryFixtures.ts",
    "desktop/frontend/bench/app-memory.mjs",
    "desktop/frontend/bench/app-browser.mjs",
    "desktop/frontend/bench/app-page-actions.mjs",
  ]) {
    const { flags } = classifyPaths([path]);
    assert.equal(flags.memory, true, path);
    assert.equal(flags.memory_full, true, path);
  }
});

test("Go, Electron and packaging inputs stay on their owning surfaces", () => {
	const uninstaller = classifyPaths(["scripts/check-windows-uninstaller.mjs"]).flags;
	assert.equal(uninstaller.packaging, true);
	assert.equal(uninstaller.native, true);
	assert.equal(uninstaller.memory, false);
  let flags = classifyPaths(["internal/control/controller.go"]).flags;
  assert.equal(flags.code, true);
  assert.equal(flags.desktop_go, true);
  assert.equal(flags.frontend, false);
  assert.equal(flags.memory, false);
  flags = classifyPaths(["desktop/electron/src/main/window.ts"]).flags;
  assert.equal(flags.electron, true);
  assert.equal(flags.frontend, false);
  flags = classifyPaths(["desktop/packaging/package.mjs"]).flags;
  assert.equal(flags.packaging, true);
  assert.equal(flags.browser, false);
  for (const path of ["scripts/test-windows-upgrade-startup.ps1", "scripts/windows-upgrade-ui-evidence.ps1", "desktop/internal/upgradefixture/fixture.go", "desktop/cmd/windows-upgrade-fixture/main.go"]) {
    assert.equal(classifyPaths([path]).flags.packaging, true, path);
  }
});

test("Windows shell ownership paths select the full builtin package", () => {
  for (const path of ["internal/tool/builtin/workspace.go", "internal/tool/tool.go", "internal/sandbox/sandbox.go", "internal/permission/permission.go", "internal/permissionpreset/preset.go"]) {
    for (const files of [[path], ["README.md", path]]) {
      const { flags, plan } = classifyPaths(files);
      assert.equal(flags.windows_builtin, true, path);
      assert.equal(flags.code, true, path);
      assert.equal(flags.desktop_go, true, path);
      assert.deepEqual(plan, { schemaVersion: 1, build: true, tests: true, browser: true, native: true }, path);
    }
  }
  const script = classifyPaths(["scripts/windows-pr-contract-tests.mjs"]);
  assert.equal(script.flags.windows_builtin, true);
  assert.equal(script.plan.native, false, "standalone contract executor retains its existing owner");
  assert.equal(classifyPaths(["internal/acp/e2e_test.go"]).flags.windows_builtin, false);
});

test("mixed changes cannot hide affected work and unknown paths fail closed", () => {
  let result = classifyPaths(["README.md", "desktop/frontend/src/App.tsx"]);
  assert.equal(result.flags.memory, true);
  result = classifyPaths(["shared/new-loader.js"]);
  assert.deepEqual(result.unknown, ["shared/new-loader.js"]);
  for (const name of ["code", "desktop", "frontend", "browser", "memory", "memory_full", "electron", "native", "packaging"])
    assert.equal(result.flags[name], true, name);
});

test("unowned scripts and workflows cannot bypass full validation", () => {
  for (const file of ["scripts/new-build-input.mjs", ".github/workflows/new-validation.yml"]) {
    const result = classifyPaths([file]);
    assert.deepEqual(result.unknown, [file]);
    assert.equal(result.plan.native, true);
    assert.equal(result.flags.sdk, true);
  }
  for (const file of ["desktop/frontend/scripts/run-ci-tests.mjs", "desktop/frontend/scripts/artifact-identity.mjs", "desktop/frontend/src/features/bridgeHost.ts"]) {
    assert.equal(classifyPaths([file]).plan.native, true, file);
  }
});

test("shared Node runtime changes validate every frontend artifact surface", () => {
  const { flags } = classifyPaths([".node-version"]);
  for (const name of ["code", "desktop", "frontend", "browser", "memory", "memory_full", "electron", "native", "packaging"])
    assert.equal(flags[name], true, name);
  for (const file of ["desktop/frontend/.npmrc", "desktop/frontend/pnpm-workspace.yaml", "desktop/frontend/.node-version"]) {
    assert.equal(classifyPaths([file]).plan.native, true, file);
  }
});

test("release notes and full events are deterministic", () => {
  assert.equal(classifyPaths(["release-notes/v1.md"]).flags.notes_only, true);
  const notesPush = classifyPaths(["release-notes/v1.md"], { full: true }).flags;
  assert.equal(notesPush.notes_only, false);
  assert.equal(notesPush.desktop, true);
  assert.equal(classifyPaths([]).flags.desktop, false);
  const full = classifyPaths([], { full: true }).flags;
  assert.equal(full.notes_only, false);
  for (const name of ["code", "desktop", "frontend", "browser", "memory", "memory_full", "electron", "native", "packaging", "sdk", "windows_builtin"])
    assert.equal(full[name], true, name);
});

test("push and merge-base diffs retain deletions and renames", t => {
  const root = mkdtempSync(path.join(os.tmpdir(), "deepzora-ci-paths-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  mkdirSync(path.join(root, "desktop/frontend/src"), { recursive: true });
  writeFileSync(path.join(root, "desktop/frontend/src/old.ts"), "old");
  writeFileSync(path.join(root, "desktop/frontend/src/delete.ts"), "delete");
  execFileSync("git", ["init"], { cwd: root });
  execFileSync("git", ["add", "."], { cwd: root });
  execFileSync("git", ["-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "base"], { cwd: root });
  const base = execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
  execFileSync("git", ["mv", "desktop/frontend/src/old.ts", "desktop/frontend/src/new.ts"], { cwd: root });
  execFileSync("git", ["rm", "desktop/frontend/src/delete.ts"], { cwd: root });
  execFileSync("git", ["-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-am", "change"], { cwd: root });
  const head = execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
  const push = changedFiles({ base, head, mode: "push", cwd: root });
  const pull = changedFiles({ base, head, mode: "pull_request", cwd: root });
  for (const files of [push, pull]) {
    assert.ok(files.includes("desktop/frontend/src/old.ts"), "renames retain the old classification");
    assert.ok(files.includes("desktop/frontend/src/delete.ts"));
    assert.ok(files.includes("desktop/frontend/src/new.ts"));
    assert.equal(classifyPaths(files).flags.memory, true);
  }
  assert.deepEqual(changedFiles({ base: head, head, mode: "push", cwd: root }), []);
});

test("moving a host bridge into a component cannot shed native validation", t => {
  const root = mkdtempSync(path.join(os.tmpdir(), "deepzora-ci-rename-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  mkdirSync(path.join(root, "desktop/frontend/src/lib"), { recursive: true });
  mkdirSync(path.join(root, "desktop/frontend/src/components"), { recursive: true });
  writeFileSync(path.join(root, "desktop/frontend/src/lib/bridge.ts"), "export {};\n");
  const git = args => execFileSync("git", args, { cwd: root, encoding: "utf8" }).trim();
  git(["init"]); git(["add", "."]);
  git(["-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "base"]);
  const base = git(["rev-parse", "HEAD"]);
  git(["mv", "desktop/frontend/src/lib/bridge.ts", "desktop/frontend/src/components/Bridge.ts"]);
  git(["-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "move"]);
  const files = changedFiles({ base, cwd: root });
  assert.equal(classifyPaths(files).plan.native, true);
});

test("invalid diff identities fail instead of producing a skip", () => {
  assert.throws(() => changedFiles({ base: "0".repeat(40), head: "HEAD" }), /non-zero/);
  assert.throws(() => changedFiles({ base: "f".repeat(40), head: "HEAD" }));
});

test("CLI entry runs from paths with URL-significant characters", t => {
  const root = mkdtempSync(path.join(os.tmpdir(), "deepzora-ci-entry-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const expectedNames = ["code", "desktop", "desktop_go", "frontend", "browser", "memory", "memory_full", "electron", "native", "packaging", "sdk", "windows_builtin", "release_control", "notes_only"];
  for (const directory of ["ordinary", "with space", "中文", "hash#directory", "literal%20directory"]) {
    const target = path.join(root, directory, "ci-paths.mjs");
    mkdirSync(path.dirname(target), { recursive: true });
    copyFileSync(new URL("./ci-paths.mjs", import.meta.url), target);
    copyFileSync(new URL("./ci-plan.mjs", import.meta.url), path.join(path.dirname(target), "ci-plan.mjs"));
    const output = execFileSync(process.execPath, [target, "--full"], { encoding: "utf8" });
    const values = Object.fromEntries(output.trim().split("\n").map(line => line.split("=")));
    assert.deepEqual(Object.keys(values).sort(), [...expectedNames, "desktop_plan"].sort(), directory);
    assert.equal(JSON.parse(values.desktop_plan).native, true);
    for (const name of expectedNames) assert.equal(values[name], name === "notes_only" ? "false" : "true", `${directory}: ${name}`);
  }
});

test("CLI writes GitHub output and module import stays side-effect free", t => {
  const root = mkdtempSync(path.join(os.tmpdir(), "deepzora-ci-output-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const target = path.join(root, "hash#literal%20", "ci-paths.mjs");
  const outputPath = path.join(root, "GitHub output.txt");
  mkdirSync(path.dirname(target), { recursive: true });
  copyFileSync(new URL("./ci-paths.mjs", import.meta.url), target);
  copyFileSync(new URL("./ci-plan.mjs", import.meta.url), path.join(path.dirname(target), "ci-plan.mjs"));
  const stdout = execFileSync(process.execPath, [target, "--full", "--github-output", outputPath], { encoding: "utf8" });
  assert.equal(stdout, "");
  const output = readFileSync(outputPath, "utf8");
  assert.equal(output.trim().split("\n").length, 15);
  assert.match(output, /^desktop=true$/m);
  assert.match(output, /^notes_only=false$/m);

  const imported = execFileSync(process.execPath, ["--input-type=module", "--eval", `import(${JSON.stringify(pathToFileURL(target).href)})`], { encoding: "utf8" });
  assert.equal(imported, "");

  const stdinImported = execFileSync(process.execPath, ["--input-type=module", "-"], {
    input: `await import(${JSON.stringify(pathToFileURL(target).href)});`, encoding: "utf8",
  });
  assert.equal(stdinImported, "");
});

test("host bridges and CI execution infrastructure require native validation", () => {
  for (const source of ["lib/webTransport.ts", "lib/desktopHost.ts", "lib/browserHost.ts",
    "lib/sessionReaderBridge.ts", "app-runtime/desktopBridgeAdapter.ts"]) {
    const { validation } = classifyEvent(["desktop/frontend/src/" + source]);
    assert.ok(validation.desktop.browser && validation.desktop.native, source);
  }
  for (const file of ["desktop/frontend/src/generated/desktopContract.generated.ts", "desktop/frontend/src/lib/bridge.ts", "desktop/frontend/src/lib/bridgeBenchFixtures.ts", "desktop/frontend/src/lib/hostEvents.ts", "desktop/frontend/src/lib/hostRecoverySteer.ts", "desktop/frontend/src/custom/features/heartbeat/heartbeat.bridge.ts", ".github/actions/go-build-cache/action.yml", "scripts/ci-collect.mjs", "scripts/ci-plan.mjs", "scripts/ci-windows-root.mjs"]) {
    const { plan } = classifyPaths([file]);
    assert.equal(plan.native, true, file);
    assert.equal(plan.build, true, file);
  }
  const { plan } = classifyPaths(["desktop/frontend/src/components/Button.tsx"]);
  assert.deepEqual(plan, { schemaVersion: 1, build: true, tests: true, browser: true, native: false });
});

// Routing changes must exercise the protocol contracts instead of accepting its no-op context.
test("CI routing changes exercise their owning workflow surfaces", () => {
  for (const path of [".github/workflows/ci.yml", "scripts/ci-paths.mjs"]) {
    const flags = classifyPaths([path]).flags;
    for (const name of ["desktop", "desktop_go", "frontend", "browser", "electron", "native", "packaging", "sdk"])
      assert.equal(flags[name], true, `${path}: ${name}`);
  }
  assert.equal(classifyPaths([".github/workflows/ci.yml"]).flags.memory, false);
  for (const path of [".github/workflows/app-memory.yml", "scripts/ci-paths.mjs", "scripts/ci-paths.test.mjs"]) {
    const flags = classifyPaths([path]).flags;
    assert.equal(flags.memory, true, path);
    assert.equal(flags.memory_full, true, path);
  }
  const memoryOnly = classifyPaths([".github/workflows/app-memory.yml"]).flags;
  assert.equal(memoryOnly.packaging, false);
  assert.equal(memoryOnly.sdk, false);
});

test("release control changes run focused contracts without selecting product suites", () => {
  for (const path of [
    ".github/workflows/release.yml",
    ".github/workflows/release-npm.yml",
    ".goreleaser.yaml",
    "npm/deepzora/bin/deepzora.js",
    "npm/publish-candidate.mjs",
    "scripts/build-release-cli-candidate.mjs",
    "scripts/publish-homebrew-cask.mjs",
    "scripts/finalize-npm-official-release.mjs",
    "scripts/resolve-cli-release.sh",
    ".github/workflows/release-candidate.yml",
    ".github/workflows/release-candidate-verify.yml",
    ".github/workflows/release-promote.yml",
    "scripts/release-candidate.mjs",
    "scripts/fixtures/desktop-release.mjs",
    "scripts/reconcile-release-publication.sh",
    "scripts/reconcile-release-publication.test.mjs",
    "scripts/check-release-public-access.sh",
    "scripts/validate-release-control-plane.sh",
    "scripts/verify-release-artifact-archive.mjs",
    "scripts/desktop-release-artifacts.test.mjs",
    "scripts/resolve-desktop-release.sh",
    "scripts/validate-stable-candidate.sh",
    "scripts/github-release-bootstrap.mjs",
    "scripts/verify-release-push-ci.sh",
    "scripts/verify-desktop-release-manifest-assets.sh",
    "scripts/compare-desktop-release-versions.sh",
    "scripts/sign-certum.ps1",
    ".github/release-signing.yml",
    ".github/workflows/apple-notary-log.yml",
    "scripts/publish-github-update-pointer.mjs",
    "scripts/publish-desktop-github-release.sh",
  ]) {
    const flags = classifyPaths([path]).flags;
    assert.equal(flags.release_control, true, path);
    assert.equal(flags.code, false, path);
    assert.equal(flags.desktop, false, path);
  }
});

test("CodeQL selects only relevant languages, and retains all for ambiguous changes", () => {
  const all = ["go", "javascript-typescript", "actions"];
  const routes = [
    [["website/public/app.js", "website/src/page.mjs", "website/public/styles.css"], ["javascript-typescript"]],
    [["website/public/styles.css"], []],
    [["README.md", "docs/CI_BASELINE.md"], []],
    [["desktop/frontend/src/styles.css"], []],
    [["desktop/frontend/src/components/Panel.tsx"], ["javascript-typescript"]],
    [["desktop/electron/src/preload.ts"], ["javascript-typescript"]],
    [["internal/team/main.go", "go.sum"], ["go"]],
    [["desktop/go.mod"], ["go"]],
    [[".github/workflows/release-desktop.yml"], ["actions"]],
    [["website/public/app.js", ".github/workflows/website.yml"], ["javascript-typescript", "actions"]],
    [["internal/agent/loop.go", "desktop/frontend/src/App.tsx"], ["go", "javascript-typescript"]],
    [["desktop/frontend/src/styles.css", "unexpected/other"], all],
    [[".github/workflows/codeql.yml"], all],
    [["scripts/ci-paths.mjs"], all],
    [[], all],
  ];
  for (const mode of ["push", "pull_request"]) {
    for (const [paths, expected] of routes) {
      assert.deepEqual(classifyEvent(paths, { mode }).validation.languages, expected, String(paths));
    }
  }
});

test("lightweight changes cannot suppress embedded docs, release qualification or mixed ownership", () => {
  for (const file of ["docs/embed.go", "docs/GUIDE.md", "docs/CLI.zh-CN.md", "release-notes/embed.go"]) {
    const { validation } = classifyEvent([file]);
    assert.equal(validation.code && validation.desktop.native, true, file);
  }
  for (const file of ["docs/CI_BASELINE.md", "README.md", "website/public/app.js"]) {
    assert.equal(classifyEvent([file], { mode: "push" }).validation.checks, false);
  }
  const release = classifyEvent(["website/release.mjs"]).validation;
  assert.equal(release.website && release.contracts, true);
  const mixed = classifyEvent(["website/public/app.js", "internal/agent/main.go"]).validation;
  assert.equal(mixed.website && mixed.code && mixed.desktop.native, true);
  const notes = ["release-notes/releases.json"];
  assert.equal(classifyEvent(notes).validation.checks, false);
  assert.equal(classifyEvent(notes).validation.notes, true);
  for (const plan of [
    classifyEvent(notes, { mode: "push" }), classifyEvent(notes, { full: true }),
    classifyEvent([], { mode: "push" }), classifyEvent(["unknown/input"]),
  ]) {
    const { code, contracts, lint, desktop, languages, website, notes } = plan.validation;
    assert.ok(code && contracts && lint && desktop.native && website && notes);
    assert.equal(languages.length, 3);
  }
});

test("an unavailable diff falls back to complete checks in CI, including all CodeQL languages", () => {
  const output = execFileSync(process.execPath, ["scripts/ci-paths.mjs", "--ci", "--mode", "push", "--base", "0".repeat(40)],
    { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
  const plan = JSON.parse(output.split("\n").find(line => line.startsWith("plan=")).slice(5));
  assert.equal(plan.code && plan.checks && plan.desktop.native && plan.website, true);
  assert.equal(plan.languages.length, 3);
});

test("every tracked Go, JS/TS and workflow source has an owner and a matching security scan", () => {
  const paths = execFileSync("git", ["ls-files", "-z"], { encoding: "utf8", maxBuffer: 16 * 1024 ** 2 }).split("\0");
  for (const file of paths.filter(Boolean)) {
    const go = /(?:\.go|(?:^|\/)go\.(?:mod|sum))$/.test(file);
    const js = /\.[cm]?[jt]sx?$/i.test(file);
    const actions = /^\.github\/(?:actions|workflows)\/.*\.ya?ml$/.test(file);
    if (!go && !js && !actions) continue;
    const { validation: plan } = classifyEvent([file], { mode: "push" });
    if (go) {
      assert.ok(file.startsWith("desktop/") ? plan.desktop.native : plan.code, file);
      assert.ok(plan.languages.includes("go"), file);
    }
    if (js) assert.ok(plan.languages.includes("javascript-typescript"), file);
    if (actions) assert.ok(plan.languages.includes("actions"), file);
  }
});

test("desktop benchmark smoke covers session, registry and startup changes without adding a job", () => {
  for (const path of [
    "desktop/session_workspace_api.go", "desktop/app_session_test.go", "desktop/session_catalog_benchmark_test.go",
    "desktop/history_session_snapshot.go", "desktop/history_snapshot_test.go", "desktop/read_snapshot_store.go",
    "desktop/internal/workspacestate/read_benchmark_test.go", "internal/session/query.go", "internal/config/load.go", "internal/tool/sessiontool/sessiontool.go", "internal/fileops/native_windows.go",
    "desktop/settings_app.go", "desktop/app_settings_test.go", "desktop/app.go", "scripts/ci-plan.mjs",
    ".github/workflows/ci-checks.yml",
  ]) {
    const { validation } = classifyEvent([path]);
    assert.equal(validation.benchmarks, true, path);
    assert.equal(validation.desktop.native, true, path);
  }
  for (const path of ["desktop/frontend/src/App.tsx", "website/public/app.js", "internal/agent/main.go",
    "desktop/terminal.go", "desktop/electron/src/main.ts", "README.md", "release-notes/releases.json"]) {
    assert.equal(classifyEvent([path]).validation.benchmarks, false, path);
  }
  assert.equal(classifyEvent([], { full: true }).validation.benchmarks, true);
  assert.equal(classifyEvent(["release-notes/releases.json"], { mode: "push" }).validation.benchmarks, true);
});
