import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { spawnSync } from "node:child_process";
import test from "node:test";

const ci = readFileSync(new URL("../.github/workflows/ci-checks.yml", import.meta.url), "utf8");
const entry = readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8");
const job = name => {
  const body = ci.match(new RegExp(`\\n  ${name}:\\n([\\s\\S]*?)(?=\\n  [a-z][a-z0-9-]*:|$)`))?.[1];
  assert.ok(body, `missing job ${name}`);
  return body;
};

test("renderer motion and transcript contracts agree with the CI execution graph", () => {
  const result = spawnSync(process.execPath, ["desktop/frontend/scripts/check-motion-ci-contract.mjs"], {
    cwd: new URL("..", import.meta.url), encoding: "utf8",
  });
  assert.equal(result.status, 0, result.stdout + result.stderr);
});

test("the single gate covers real checks on each platform", () => {
  for (const name of ["lint", "root", "race", "test"]) assert.ok(job(name));
  assert.match(job("test"), /os: \[ubuntu-latest, macos-latest\]/);
  assert.match(job("desktop-go"), /os: \[ubuntu-latest, macos-latest, windows-latest\]/);
  for (const name of ["test", "desktop-go"]) assert.match(job(name), /fail-fast: false/);
  assert.match(job("windows-root"), /runs-on: windows-latest/);
  assert.match(job("windows-root"), /ci-windows-root\.mjs/);
  assert.match(job("windows-root"), /timeout-minutes: 35/);
  assert.match(job("windows-root"), /Test both Windows PowerShell runtimes/);
  assert.match(job("test"), /go test -timeout=15m \.\/\.\.\./);
  assert.match(job("desktop-go"), /DESKTOP_TEST_TIMEOUT: \$\{\{ runner\.os == 'Windows' && '35m' \|\| '15m' \}\}/);
  assert.match(job("desktop-go"), /timeout-minutes: \$\{\{ matrix\.os == 'windows-latest' && 65 \|\| 35 \}\}/);
  assert.match(job("desktop-go"), /go test "\$\{args\[@\]\}" \.\/\.\.\./);
  assert.match(job("test"), /if: \$\{\{ fromJSON\(inputs.plan\).code/);
  assert.match(job("race"), /go test -race/);
  assert.match(job("lint"), /go run \.\/tools\/repolint/);
  assert.match(job("lint"), /golangci-lint-action/);
});

test("Windows native validation configures the runner temporary volume first", () => {
  for (const name of ["windows-root", "desktop-go"]) {
    const body = job(name);
    const storage = body.indexOf("uses: ./.github/actions/windows-test-temp");
    const execution = body.indexOf(name === "windows-root" ? "name: Build and test every root package" : "name: Test desktop module");
    assert.ok(storage >= 0 && storage < execution, `${name} must configure temporary storage before native validation`);
  }
});

test("Windows root CI selects and verifies its native shell tools", () => {
  const body = job("windows-root");
  const tools = body.indexOf("uses: ./.github/actions/windows-root-tools");
  assert.ok(tools >= 0 && tools < body.indexOf("node scripts/ci-windows-root.mjs"));
  const action = readFileSync(new URL("../.github/actions/windows-root-tools/action.yml", import.meta.url), "utf8");
  assert.match(action, /GITHUB_PATH/);
  assert.match(action, /Get-Command git/);
  assert.match(action, /\['ssh',\['-V'\],15000\]/);
  assert.match(action, /\['bash',\['-c','true'\],3000\]/);
  assert.doesNotMatch(action, /continue-on-error/);
});

test("CI Gate always runs and receives all reusable job conclusions", () => {
  assert.match(entry, /name: CI Gate\n    needs: \[changes, website, codeql, checks\]\n    if: always\(\)/);
  assert.match(entry, /CI_NEEDS: \$\{\{ toJSON\(needs\) \}\}/);
  assert.match(entry, /run: node scripts\/ci-plan\.mjs/);
  assert.match(ci, /value: \$\{\{ toJSON\(jobs\) \}\}/);
  assert.doesNotMatch(ci, /continue-on-error|RUN_STEPS/);
  assert.doesNotMatch(entry, /paths-ignore:|--mode push --full/);
});

test("frontend build, tests and Go run independently; only the browser consumes the artifact", () => {
  const frontend = job("desktop-frontend"), native = job("desktop-go");
  assert.equal((ci.match(/run: pnpm --dir frontend build:electron/g) ?? []).length, 1);
  assert.match(job("desktop-tests"), /node frontend\/scripts\/run-ci-tests\.mjs/);
  assert.doesNotMatch(frontend, /run-ci-tests|test:motion-browser|test:transcript-browser/);
  assert.match(frontend, /node-version-file: \.node-version/);
  assert.match(frontend, /version: 10\.34\.5/);
  assert.match(frontend, /artifact-identity\.mjs create/);
  assert.match(frontend, /retention-days: 7/);
  assert.match(job("desktop-browser"), /artifact-identity\.mjs verify/);
  assert.match(job("desktop-browser"), /needs\.desktop-frontend\.outputs\.producer_attempt/);
  assert.doesNotMatch(native, /artifact-identity|download-artifact|producer_attempt/);
  assert.doesNotMatch(native, /pnpm|setup-node|needs\.desktop-frontend/);
  for (const body of [frontend, native]) {
    assert.doesNotMatch(body, /needs:/);
    assert.match(body, /fromJSON\(inputs.plan\)\.desktop/);
  }
});

test("desktop native PR and main jobs execute complete suites on every platform", () => {
  const native = job("desktop-go"), gate = entry.split("  gate:\n")[1].split("  timings:\n")[0];
  assert.match(native, /os: \[ubuntu-latest, macos-latest, windows-latest\]/);
  assert.match(native, /name: Test desktop module\n        env:/);
  assert.match(native, /args=\(-timeout="\$DESKTOP_TEST_TIMEOUT" -json\)/);
  assert.match(native, /go test "\$\{args\[@\]\}" \.\/\.\.\./);
  // go test compiles every package and golangci-lint runs govet, so neither is repeated.
  assert.doesNotMatch(native, /go vet|go build/);
  assert.match(native, /name: Check native build tags\n        uses: golangci/);
  assert.doesNotMatch(native + gate, /matrix\.shard|windows-shards|ci-go-shard/);
  assert.doesNotMatch(native + gate, /continue-on-error/);
});

test("release packaging and legacy acceptance do not run in ordinary CI", () => {
  assert.doesNotMatch(ci, /packaging\/package\.mjs|test-windows-installer|credential ACL identity|TestTaggedHistory|windows-isolated|desktop-browser-group/);
  assert.match(job("root"), /node --test scripts\/\*\.test\.mjs/);
  assert.match(job("root"), /bash scripts\/release-workflows\.test\.sh/);
  assert.match(job("desktop-browser"), /test:motion-browser/);
  assert.match(job("desktop-browser"), /test:transcript-browser/);
  const team=job("team-native-acceptance");
  assert.match(team, /github\.event_name == 'workflow_dispatch' && inputs\.team_acceptance/);
  assert.match(team, /os: \[ubuntu-latest, macos-latest, windows-latest\]/);
  assert.match(team, /node scripts\/team-native-acceptance\.mjs/);
  assert.doesNotMatch(team, /contents: write|gh release|release-desktop\.yml/);
});
