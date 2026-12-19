import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync, mkdirSync } from "node:fs";
import { spawnSync } from "node:child_process";
import os from "node:os";
import path from "node:path";
import vm from "node:vm";
import test from "node:test";
import { classifyEvent } from "./ci-paths.mjs";

const workflow = name => readFileSync(new URL(`../.github/workflows/${name}.yml`, import.meta.url), "utf8");
function job(source, name) {
  const body = source.match(new RegExp(`\\n  ${name}:\\n([\\s\\S]*?)(?=\\n  [a-z][a-z0-9-]*:|$)`))?.[1];
  assert.ok(body, name);
  return body;
}
function condition(body, context) {
  const expression = body.match(/^    if: (.+)$/m)[1].replace(/^\$\{\{\s*|\s*\}\}$/g, "")
    .replace(/needs\.([a-z][a-z0-9-]*)/g, 'needs["$1"]');
  return vm.runInNewContext(expression, { always: () => true, cancelled: () => false, ...context });
}
function shellStep(body, name) {
  return body.split(`      - name: ${name}\n`)[1].match(/        run: \|\n((?:          .*\n|\n)+)/)[1]
    .replace(/^          /gm, "");
}
const entry = workflow("ci");
const ci = workflow("ci-checks");
const release = workflow("release-desktop");
const promote = workflow("release-promote");
const appMemory = workflow("app-memory");
const goCache = readFileSync(new URL("../.github/actions/go-build-cache/action.yml", import.meta.url), "utf8");

test("Windows root validation remains a single complete native job", () => {
  const worker = job(ci, "windows-root");
  assert.doesNotMatch(worker, /matrix|PARTITION_COUNT/);
  assert.match(worker, /node scripts\/ci-windows-root\.mjs "\$RUNNER_TEMP\/windows-root"/);
  assert.match(worker, /@\('pwsh', 'powershell.exe'\)/);
  assert.match(worker, /go test -count=1 -timeout=2m -run '\^TestPowerShell'/);
  assert.ok(worker.indexOf("name: Test both Windows PowerShell runtimes") < worker.indexOf("ci-windows-root.mjs"));
  assert.doesNotMatch(worker, /continue-on-error/);
});

test("desktop disables only Windows test-result caching and retains complete suites and deadlines", () => {
  const script = shellStep(job(ci, "desktop-go"), "Test desktop module");
  for (const [RUNNER_OS, DESKTOP_TEST_TIMEOUT] of [["Windows", "35m"], ["Linux", "15m"], ["macOS", "15m"]]) {
    const result = spawnSync("bash", ["-c", `set -e\ngo() { printf '%s\\n' "$@"; }\n${script}`], {
      env: { ...process.env, RUNNER_OS, DESKTOP_TEST_TIMEOUT }, encoding: "utf8",
    });
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual(result.stdout.trim().split("\n"), ["test", `-timeout=${DESKTOP_TEST_TIMEOUT}`, "-json",
      ...(RUNNER_OS === "Windows" ? ["-count=1"] : []), "./..."]);
  }
});

test("actual workflow jobs follow the shared PR and main plan without starting empty runners", () => {
  for (const mode of ["pull_request", "push"]) {
    for (const [file, code, contracts, lint, frontend, native, website] of [
      ["README.md", false, false, false, false, false, false],
      ["website/src/page.mjs", false, false, false, false, false, true],
      ["scripts/release-candidate.mjs", false, true, false, false, false, false],
      ["desktop/frontend/src/components/Button.tsx", false, false, false, true, false, false],
      ["desktop/frontend/src/lib/bridge.ts", false, false, true, true, true, false],
      ["desktop/electron/src/main.ts", false, false, true, true, true, false],
      ["desktop/app.go", true, true, true, true, true, false],
      ["internal/agent/agent.go", true, true, true, true, true, false],
      [".github/actions/go-build-cache/action.yml", true, true, true, true, true, false],
      ["unknown/input", true, true, true, true, true, true],
    ]) {
      const { validation } = classifyEvent([file], { mode });
      const plan = JSON.stringify(validation);
      const context = { fromJSON: JSON.parse, inputs: { plan }, needs: { changes: { outputs: { plan } } } };
      assert.equal(condition(job(entry, "checks"), context), contracts || frontend, file);
      assert.equal(condition(job(entry, "website"), context), website, file);
      assert.equal(condition(job(entry, "codeql"), context), !!validation.languages.length, file);
      const expected = {
        test: code, "windows-root": code, race: code, root: contracts, lint,
        "desktop-frontend": frontend, "workbench-web": frontend, "desktop-tests": frontend, "desktop-browser": frontend, "desktop-go": native,
      };
      for (const [name, selected] of Object.entries(expected)) {
        assert.equal(condition(job(ci, name), context), selected, `${mode}: ${file}: ${name}`);
      }
    }
  }
  assert.equal(condition(job(entry, "gate"), { cancelled: () => true }), true);
  for (const result of ["success", "failure", "skipped", "cancelled"]) {
    assert.equal(condition(job(entry, "timings"), { needs: { checks: { result } } }), ["success", "failure"].includes(result));
  }
});
const cacheSteps = source => source.split(/\n    - /).filter(step => step.includes("uses: actions/cache/"));
const cacheGate = (step, context) => vm.runInNewContext(step.match(/if: ([^\n]+)/)[1], {
  always: () => true, success: () => false, ...context,
});

test("workflows pin setup-go to the retrievable Node 24 release", () => {
  const expectedPin = "d8cbb8045d7f43706b9177cceb36c1f91a6644d5";
  const workflowDirectory = new URL("../.github/workflows/", import.meta.url);
  const pins = readdirSync(workflowDirectory)
    .filter(name => name.endsWith(".yml"))
    .flatMap(name => [...workflow(name.slice(0, -".yml".length)).matchAll(/actions\/setup-go@([a-f0-9]{40})/g)]
      .map(match => match[1]));
  assert.ok(pins.length > 0, "workflows must set up Go");
  assert.deepEqual(new Set(pins), new Set([expectedPin]));
});

test("module archives share a portable version while build archives stay per-platform", () => {
  const steps = cacheSteps(goCache);
  assert.equal(steps.length, 4);
  for (const step of steps) {
    if (step.includes("outputs.mod_paths")) assert.match(step, /enableCrossOsArchive: true/);
    else assert.doesNotMatch(step, /enableCrossOsArchive: true/);
  }
  const moduleSave = steps.find(step => step.includes("cache/save@") && step.includes("outputs.mod_paths"));
  const buildSave = steps.find(step => step.includes("cache/save@") && step.includes("outputs.build_paths"));
  for (const event_name of ["push", "pull_request", "workflow_dispatch"]) {
    for (const runnerOs of ["Linux", "macOS", "Windows"]) {
      for (const save_mod_os of ["Linux", ""]) {
        const context = { inputs: { mode: "save", save_mod_os }, github: { event_name }, runner: { os: runnerOs } };
        assert.equal(cacheGate(moduleSave, context), event_name === "push" && runnerOs === save_mod_os);
        assert.equal(cacheGate(buildSave, context), event_name === "push");
        assert.equal(cacheGate(moduleSave, { ...context, inputs: { ...context.inputs, mode: "restore" } }), false);
      }
    }
  }
});

test("cache keys and Go consumers use the same module directory from nested jobs", t => {
  const root = mkdtempSync(path.join(os.tmpdir(), "deepzora-go-cache-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  mkdirSync(path.join(root, "desktop"));
  mkdirSync(path.join(root, "sdk/go"), { recursive: true });
  mkdirSync(path.join(root, "bin"));
  writeFileSync(path.join(root, "desktop/go.sum"), "fixture dependency identity\n");
  writeFileSync(path.join(root, "sdk/go/go.mod"), "module example.com/cache-consumer\n\ngo 1.26\n");
  const nativeRoot = root.replaceAll("\\", "/");
  writeFileSync(path.join(root, "bin/cygpath"), '#!/usr/bin/env bash\n[ "$1" = -am ] || exit 1\nprintf "%s\\n" "$2" >> "$CYGPATH_LOG"\nprintf "%s\\n" "${CYGPATH_RESULT:-$2}"\n', { mode: 0o755 });
  const script = goCache.match(/      run: \|\n([\s\S]*?)(?=\n    - )/)[1].replace(/^        /gm, "");
  let identity;
  for (const runnerOs of ["Linux", "macOS", "Windows"]) {
    for (const directory of ["desktop", "sdk/go"]) {
      const output = path.join(root, `output-${runnerOs}-${directory.replaceAll("/", "-")}`);
      const environment = `${output}-env`;
      const values = { "inputs.dependency": "desktop/go.sum", "inputs.module": "desktop", "inputs.build_module": "desktop-contract", "github.run_id": "123", "github.run_attempt": "1", "runner.os": runnerOs, "runner.arch": "X64" };
      const run = () => spawnSync("bash", ["-c", script.replace(/\$\{\{ ([^}]+) \}\}/g, (_, key) => {
        assert.ok(key in values, key);
        return values[key];
      })], { cwd: path.join(root, directory), encoding: "utf8", env: {
        ...process.env, PATH: `${path.join(root, "bin")}${path.delimiter}${process.env.PATH}`,
        GITHUB_WORKSPACE: root, GITHUB_OUTPUT: output, GITHUB_ENV: environment,
        GOCACHE: path.join(root, "build"), CYGPATH_LOG: `${output}-cygpath`,
      } });
      for (const mode of ["restore", "save"]) {
        const result = run();
        assert.equal(result.status, 0, `${runnerOs} ${directory} ${mode}: ${result.stderr}`);
      }
      const outputs = Object.fromEntries(readFileSync(output, "utf8").trim().split("\n").map(line => line.split("=")));
      assert.equal(outputs.mod_paths, ".go-mod-cache");
      assert.equal(outputs.build_paths, `${nativeRoot}/build`);
      assert.match(outputs.build_key, new RegExp(`^go-desktop-contract-[a-f0-9]{16}-build-${runnerOs}-X64-123-1$`));
      identity ??= [outputs.mod_key, outputs.mod_restore, outputs.mod_paths];
      assert.deepEqual([outputs.mod_key, outputs.mod_restore, outputs.mod_paths], identity);
      const gomodcache = readFileSync(environment, "utf8").trim().split("\n").at(-1).slice("GOMODCACHE=".length);
      assert.equal(gomodcache, `${nativeRoot}/.go-mod-cache`);
      if (runnerOs === "Windows") assert.deepEqual(readFileSync(`${output}-cygpath`, "utf8").trim().split("\n"), [gomodcache, gomodcache]);
      const consumed = spawnSync("go", ["env", "GOMODCACHE"], { cwd: path.join(root, directory), encoding: "utf8", env: { ...process.env, GOMODCACHE: gomodcache } });
      assert.equal(consumed.status, 0, consumed.stderr);
      assert.equal(consumed.stdout.trim().replaceAll("\\", "/"), gomodcache);
    }
  }
  const windowsWorkspace = "D:\\a\\deepzora\\deepzora";
  const windowsCache = "D:/a/deepzora/deepzora/.go-mod-cache";
  const windowsOutput = path.join(root, "windows-output");
  const windowsScript = script.replace(/\$\{\{ ([^}]+) \}\}/g, (_, key) => ({
    "inputs.dependency": "desktop/go.sum", "inputs.module": "desktop", "inputs.build_module": "desktop-contract",
    "github.run_id": "123", "github.run_attempt": "1", "runner.os": "Windows", "runner.arch": "X64",
  })[key]).replace('cd "$GITHUB_WORKSPACE"', 'cd "$FIXTURE_WORKSPACE"');
  const windowsRun = spawnSync("bash", ["-c", windowsScript], { cwd: root, encoding: "utf8", env: {
    ...process.env, PATH: `${path.join(root, "bin")}${path.delimiter}${process.env.PATH}`, FIXTURE_WORKSPACE: root,
    GITHUB_WORKSPACE: windowsWorkspace, GITHUB_OUTPUT: windowsOutput, GITHUB_ENV: `${windowsOutput}-env`,
    GOCACHE: path.join(root, "build"), CYGPATH_LOG: `${windowsOutput}-cygpath`, CYGPATH_RESULT: windowsCache,
  } });
  assert.equal(windowsRun.status, 0, windowsRun.stderr);
  assert.equal(readFileSync(`${windowsOutput}-env`, "utf8").trim(), `GOMODCACHE=${windowsCache}`);
  assert.equal(readFileSync(`${windowsOutput}-cygpath`, "utf8").trim(), windowsCache);
  assert.match(readFileSync(windowsOutput, "utf8"), /^mod_paths=\.go-mod-cache$/m);
  const ignored = spawnSync("git", ["check-ignore", ".go-mod-cache/example/go.mod"], {
    cwd: new URL("..", import.meta.url), encoding: "utf8",
  });
  assert.equal(ignored.status, 0, ignored.stderr);
  const download = spawnSync("go", ["mod", "download"], { cwd: path.join(root, "sdk/go"), encoding: "utf8", env: {
    ...process.env, GOMODCACHE: `${nativeRoot}/.go-mod-cache`, GOPROXY: "off", GOSUMDB: "off",
  } });
  assert.equal(download.status, 0, download.stderr);
});

test("each CI module namespace has one writer and skipped checks never save", () => {
  const moduleSave = cacheSteps(goCache).find(step => step.includes("cache/save@") && step.includes("outputs.mod_paths"));
  const owners = new Map();
  for (const name of ["test", "root", "race", "desktop-frontend", "desktop-go", "lint"]) {
    const body = job(ci, name);
    const steps = body.split(/\n      - /).filter(step => step.includes("uses: ./.github/actions/go-build-cache"));
    assert.equal(steps.length, 2, name);
    assert.ok(body.indexOf("uses: actions/setup-go@") < body.indexOf("uses: ./.github/actions/go-build-cache"), name);
    const parsed = steps.map(step => Object.fromEntries([...step.matchAll(/^          ([a-z_]+): (.+)$/gm)].map(([, key, value]) => [key, value.replace(/^['"]|['"]$/g, "")])));
    assert.equal(parsed[0].module, parsed[1].module, name);
    assert.equal(parsed[0].dependency, parsed[1].dependency, name);
    assert.equal(parsed[0].build_module ?? parsed[0].module, parsed[1].build_module ?? parsed[1].module, name);
    for (const runnerOs of name === "test" || name === "desktop-go" ? ["Linux", "macOS", "Windows"] : ["Linux"]) {
      const inputs = { save_mod_os: "Linux", ...parsed[1] };
      if (cacheGate(moduleSave, { inputs, github: { event_name: "push" }, runner: { os: runnerOs } })) {
        const namespace = `${inputs.module}:${inputs.dependency}`;
        assert.equal(owners.has(namespace), false, `${namespace} has more than one writer`);
        owners.set(namespace, name);
      }
    }
    assert.match(steps[1], /^if: always\(\)/);
    assert.match(body, /^    if: \$\{\{ fromJSON\(inputs\.plan\)\./m);
    if (name === "desktop-frontend") {
      for (const step of steps) assert.match(step, /if: .*fromJSON\(inputs\.plan\)\.desktop\.native/);
    }
    if (["test", "race", "desktop-frontend", "desktop-go"].includes(name)) assert.match(body, /run: go mod download/);
  }
  assert.deepEqual(Object.fromEntries(owners), {
    "root:go.sum": "test", "root-race:go.sum": "race", "desktop:desktop/go.sum": "desktop-go", "root-tools:go.sum": "lint",
  });
});

test("App memory artifacts support rerunning only failed shards", () => {
  const prepare = job(appMemory, "prepare");
  const shard = job(appMemory, "shard");
  const aggregate = job(appMemory, "app-memory");
  const upload = body => body.match(/uses: actions\/upload-artifact@[^\n]+\n        (?:if: [^\n]+\n        )?with:\n          name: ([^\n]+)([\s\S]*?)(?=\n      - |$)/);
  const download = body => [...body.matchAll(/uses: actions\/download-artifact@[^\n]+\n        (?:if: [^\n]+\n        )?with:\n          (name|pattern): ([^\n]+)/g)];
  const render = (name, attempt, shardId = 1) => name
    .replaceAll("${{ github.run_id }}", "123")
    .replaceAll("${{ github.run_attempt }}", String(attempt))
    .replaceAll("${{ matrix.shard }}", String(shardId));
  const build = upload(prepare);
  const shardReport = upload(shard);
  const shardBuild = download(shard)[0][2];
  const [reports, aggregateBuild] = download(aggregate).map(match => match[2]);
  assert.ok(build && shardReport && shardBuild && reports && aggregateBuild);
  assert.match(build[2], /\n          overwrite: true\n/);
  assert.match(shardReport[2], /\n          overwrite: true\n/);
  assert.equal(render(build[1], 1), render(shardBuild, 2));
  assert.equal(render(build[1], 1), render(aggregateBuild, 2));
  for (const shardId of [1, 2, 3]) {
    assert.equal(render(shardReport[1], shardId === 1 ? 2 : 1, shardId),
      render(reports, 2).replaceAll("*", String(shardId)));
  }
});
test("frontend workflows share one exact Node runtime", () => {
  const version = readFileSync(new URL("../.node-version", import.meta.url), "utf8").trim();
  assert.match(version, /^\d+\.\d+\.\d+$/);
  for (const [name, source] of [["ci", ci], ["app-memory", appMemory], ["release-desktop", release]]) {
    assert.doesNotMatch(source, /node-version: ["']?24(?:["']|\s)/, name);
    assert.match(source, /node-version-file: \.node-version/, name);
  }
  for (const name of ["prepare", "shard", "app-memory"]) {
    const body = job(appMemory, name);
    assert.match(body, /node-version-file: \.node-version/, name);
    assert.doesNotMatch(body, /node-version:/, name);
  }
});

test("release tag mutation follows approval with an explicit identity and read-only default token", () => {
  assert.match(job(promote, "preflight"), /permissions:\n      actions: read\n      attestations: read\n      contents: read/);
  const activation = job(promote, "activate");
  assert.match(activation, /needs: preflight[\s\S]*environment: release/);
  assert.match(activation, /permissions:\n      contents: read\n      id-token: write/);
  assert.match(activation, /npm\/release\.sh prepare[\s\S]*release-candidate-tags\.sh activate[\s\S]*npm\/release\.sh publish/);
  assert.match(activation, /persist-credentials: false/);
  assert.match(activation, /GH_TOKEN: \$\{\{ secrets.RELEASE_TAG_TOKEN \}\}/);
  assert.match(activation, /RELEASE_TAG_ACTOR_ID: \$\{\{ needs.preflight.outputs.tag_actor_id \}\}/);
  assert.doesNotMatch(job(promote, "preflight"), /release-candidate-tags.sh activate|git push/);
});

test("npm recovery runs only on protected main and shares no jobs with other publishers", () => {
  const github = { repository: "SivanCola/deepzora", ref: "refs/heads/main", ref_protected: true };
  const prepare = job(promote, "prepare-npm-recovery");
  const publish = job(promote, "recover-npm");
  const normal = job(promote, "preflight");
  for (const operation of ["recover-npm", "publish", "recover"]) {
    const inputs = { operation };
    const standalone = operation === "recover-npm";
    assert.equal(condition(prepare, { github, inputs }), standalone);
    assert.equal(condition(normal, { github, inputs }), !standalone);
    assert.equal(condition(job(promote, "postflight"), { inputs }), !standalone);
    for (const other of [{ repository: "another/repo" }, { ref: "refs/heads/feature" }, { ref_protected: false }]) {
      for (const step of [normal, prepare]) {
        assert.equal(condition(step, { github: { ...github, ...other }, inputs }), false);
      }
    }
  }
  assert.match(prepare, /resolve-npm-release\.sh[\s\S]*merge-base --is-ancestor[\s\S]*verify-release-tag\.sh[\s\S]*git checkout --detach/);
  assert.match(prepare, /cache-guard\.sh[\s\S]*verify-embedded-docs\.sh[\s\S]*build-release-cli-candidate\.mjs/);
  assert.doesNotMatch(prepare, /id-token: write|secrets\.|--publish/);
  assert.match(publish, /needs: prepare-npm-recovery[\s\S]*environment: release[\s\S]*id-token: write/);
  assert.match(publish, /npm\/release\.sh prepare[\s\S]*npm\/release\.sh publish/);
  assert.doesNotMatch(publish, /RELEASE_TAG_TOKEN|release-candidate-tags\.sh|git push/);
  assert.equal(promote.match(/id-token: write/g).length, 2);
  assert.doesNotMatch(promote, /NPM_TOKEN|NODE_AUTH_TOKEN|npm whoami/);
  const request = workflow("release-npm");
  assert.match(request, /resolve-npm-release\.sh[\s\S]*gh workflow run release-promote\.yml[\s\S]*operation=recover-npm/);
  assert.doesNotMatch(request, /id-token: write|NPM_TOKEN|NODE_AUTH_TOKEN|npm publish/);
});



test("manual App memory screening retains full protocol and rejects missing evidence", () => {
  assert.match(appMemory, /workflow_dispatch:/);
  assert.doesNotMatch(appMemory, /schedule:|pull_request:|push:/);
  assert.match(appMemory, /echo 'profile=full'/);
  assert.match(appMemory, /echo 'shards=\[1,2,3\]'/);
  assert.match(appMemory, /if-no-files-found: error/);
  assert.doesNotMatch(appMemory, /continue-on-error/);
});

test("macOS signing diagnostics require protected main and cannot publish", () => {
  const source = workflow("macos-signing-check");
  const verify = job(source, "verify");
  const github = { repository: "SivanCola/deepzora", ref: "refs/heads/main", ref_protected: true };
  assert.equal(condition(verify, { github }), true);
  for (const changed of [{ repository: "fork/Deepzora" }, { ref: "refs/tags/v1.0.0" }, { ref_protected: false }]) {
    assert.equal(condition(verify, { github: { ...github, ...changed } }), false);
  }
  assert.match(verify, /environment: release/);
  assert.match(verify, /ref: \$\{\{ github.sha \}\}/);
  assert.match(source, /permissions:\n  contents: read\n/);
  assert.doesNotMatch(source, /: write|secrets\.(R2_|SIGNPATH_|MINISIGN_|NPM_)/);
  assert.match(verify, /HAS_APPLE_CERT: "true"/);
  assert.match(verify, /scripts\/desktop-build.sh darwin\/universal v0.0.0 stable/);
  assert.match(verify, /path: \$\{\{ runner.temp \}\}\/apple-notarization\/\*\.json/);
  assert.match(verify, /if: always\(\)/);
});

test("one required gate covers every workflow branch except telemetry", () => {
  const names = source => [...source.split("\njobs:\n")[1].matchAll(/^  ([a-z][a-z0-9-]*):$/gm)].map(match => match[1]);
  const dependencies = job(entry, "gate").match(/needs: \[([^\]]+)\]/)[1].split(", ");
  assert.deepEqual(names(entry).filter(name => !["gate", "timings"].includes(name)).sort(), dependencies.sort());
  assert.match(job(entry, "timings"), /continue-on-error: true/);
  assert.match(job(entry, "timings"), /actions: read/);
  assert.match(job(entry, "checks"), /uses: \.\/\.github\/workflows\/ci-checks\.yml/);
  assert.deepEqual(names(ci).sort(), [
    "team-native-acceptance", "test", "windows-root", "race", "root", "lint",
    "desktop-frontend", "workbench-web", "desktop-tests", "desktop-browser", "desktop-go",
  ].sort());
  assert.match(job(ci, "team-native-acceptance"), /github\.event_name == 'workflow_dispatch' && inputs\.team_acceptance/);
  assert.doesNotMatch(ci, /continue-on-error|env.RUN_STEPS/);
});

test("shared WASM workbench CI builds the pinned Rune bundle and validates shared staging", () => {
  const body = job(ci, "workbench-web");
  assert.match(body, /if: \$\{\{ fromJSON\(inputs\.plan\)\.desktop\.build \}\}/);
  assert.match(body, /repository: anomalyco\/rune/);
  assert.match(body, /ref: 1a448ef30f12dd184af88e7b753473687bc35b0e/);
  assert.match(body, /rustup toolchain install 1\.99\.1[^\n]*wasm32-unknown-unknown/);
  assert.match(body, /cargo \+1\.99\.1 install wasm-bindgen-cli --version "\$version" --locked/);
  assert.match(body, /RUNE_SOURCE="\$GITHUB_WORKSPACE\/\.rune-source" \.\/scripts\/build-workbench-web\.sh/);
  assert.match(body, /node scripts\/prepare-web-ui\.mjs --mode shared-wasm/);
  assert.match(body, /node --test scripts\/prepare-web-ui\.test\.mjs/);
  assert.match(body, /node-version-file: \.node-version/);
  assert.doesNotMatch(body, /setup-go|go-build-cache|run: go /);
  assert.match(body, /name: workbench-web-\$\{\{ github\.run_id \}\}/);
});

test("Windows package evidence excludes running payloads and cache files on every publisher", () => {
  for (const body of [job(release, "windows-runtime-acceptance")]) {
    // The artifact identity is the contract; the step's display name may cover
    // more than installer evidence as additional package formats are tested.
    const upload = body.split(/\n(?= {4,6}- )/).find(step =>
      /uses: actions\/upload-artifact@/.test(step) && /name: windows-installer-acceptance-/.test(step));
    assert.ok(upload);
    for (const [directory, payload] of [["deepzora-installer-acceptance", "installed"], ["deepzora-portable-acceptance", "install"]]) {
      for (const extension of ["json", "png", "log"])
        assert.ok(upload.includes(`${directory}/**/*.${extension}`));
      for (const excluded of [`${payload}/**`, "**/cache/**"])
        assert.ok(upload.includes(`!\${{ runner.temp }}/${directory}/${excluded}`));
    }
  }
});

test("plain UI changes keep frontend checks but skip native tooling, Electron and the packaged CLI", () => {
  const nativeSteps = [];
  for (const name of ["desktop-frontend", "desktop-tests", "desktop-browser"]) {
    const steps = job(ci, name).split("\n      - ").slice(1);
    for (const step of steps) {
      if (/actions\/setup-go|actions\/go-build-cache|run: go mod download|Verify generated host contract|Test and build Electron|Check the packaged CLI|name: web-workspace-/.test(step)) {
        assert.match(step, /if: (?:always\(\) && )?fromJSON\(inputs.plan\)\.desktop\.native/, step);
        nativeSteps.push(step);
      }
      if (/run: pnpm --dir frontend build:electron|run: node frontend\/scripts\/run-ci-tests|Check transcript and approval behavior/.test(step)) {
        assert.doesNotMatch(step, /if:.*native/, step);
      }
    }
  }
  assert.equal(nativeSteps.length, 9);
});

test("website and security checks are called once, with weekly full language coverage", () => {
  const codeql = workflow("codeql"), site = workflow("website");
  const bases = entry.match(/pull_request:\n    branches: (.+)/)[1];
  assert.ok(workflow("release-notes").includes(`branches-ignore: ${bases}`));
  for (const source of [site, codeql]) {
    assert.match(source, /^  workflow_call:/m);
    assert.doesNotMatch(source, /^  (push|pull_request):/m);
  }
  assert.match(codeql, /cron: "27 3 \* \* 1"/);
  assert.match(codeql, /inputs\.languages \|\| '\["go","javascript-typescript","actions"\]'/);
  assert.match(codeql, /matrix.language == 'go' && 'autobuild' \|\| 'none'/);
  assert.match(job(entry, "codeql"), /security-events: write/);
  assert.doesNotMatch(job(entry, "checks") + job(entry, "changes") + job(entry, "gate"), /security-events: write/);
  assert.match(site, /node --test website\/\*\.test\.mjs/);
  assert.match(site, /npm --prefix website run check/);
  assert.doesNotMatch(site, /cancel-in-progress/);
  assert.match(site, /release-website-deploy\.test\.mjs scripts\/release-r2-mirror\.test\.mjs/);
  assert.match(job(entry, "changes"), /node scripts\/release-notes\.mjs validate/);
});

test("benchmark smoke runs once on Linux and detects missing or failing benchmarks", () => {
  const body = job(ci, "desktop-go");
  assert.match(body, /- name: Smoke test desktop benchmarks\n        if: runner.os == 'Linux' && fromJSON\(inputs.plan\).benchmarks/);
  const script = shellStep(body, "Smoke test desktop benchmarks");
  const dir = mkdtempSync(path.join(os.tmpdir(), "benchmark-smoke-"));
  try {
    for (const [output, status, ok] of [
      ["BenchmarkDesktopListSessionsScoped-2 1\nBenchmarkRegistryRead/cold-2 1\nBenchmarkDesktopSettingsPayloads/DesktopStartupSettings-2 1", 0, true],
      ["BenchmarkDesktopListSessionsScoped-2 1\nBenchmarkRegistryRead/cold-2 1", 0, false],
      ["PASS", 0, false],
      ["BenchmarkDesktopListSessionsScoped-2 1\nBenchmarkRegistryRead/cold-2 1\nBenchmarkDesktopSettingsPayloads/DesktopStartupSettings-2 1", 1, false],
    ]) {
      const result = spawnSync("bash", ["-eo", "pipefail", "-c",
        `go() { printf '%s\\n' "$OUTPUT"; return "$STATUS"; }\n${script}`],
      { env: { ...process.env, RUNNER_TEMP: dir, OUTPUT: output, STATUS: String(status) }, encoding: "utf8" });
      assert.equal(result.status === 0, ok, result.stderr);
    }
  } finally {
    rmSync(dir, { force: true, recursive: true });
  }
});
