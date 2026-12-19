import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const workflow = readFileSync(new URL("../.github/workflows/release-desktop.yml", import.meta.url), "utf8");
const jobsBody = workflow.slice(workflow.indexOf("\njobs:\n") + "\njobs:\n".length);
const jobs = [...jobsBody.matchAll(/^  ([a-z][a-z0-9-]*):\s*$/gm)].map(match => match[1]);
const jobsSection = jobsBody.split(/\n(?=  [a-z][a-z0-9-]*:\s*$)/m);
const body = name => {
  const entry = jobsSection.find(section => section.startsWith("  " + name + ":"));
  assert.ok(entry, "missing job " + name);
  return entry.slice(entry.indexOf("\n") + 1);
};
const needsOf = name => {
  const job = body(name);
  const inline = job.match(/^    needs: \[([^\]]+)\]$/m);
  if (inline) return inline[1].split(",").map(item => item.trim());
  const single = job.match(/^    needs: ([a-z][a-z0-9-]*)$/m);
  if (single) return [single[1]];
  const block = job.match(/^    needs:\n((?:    - [a-z][a-z0-9-]*\n)+)/m);
  return block ? [...block[1].matchAll(/    - ([a-z][a-z0-9-]*)/g)].map(match => match[1]) : [];
};

test("release desktop jobs cover the full control plane, signing, build and attestation set", () => {
  assert.deepEqual(
    [...jobs].sort(),
    [
      "attest-signing-contract",
      "build",
      "mac-universal-intel",
      "orchestration-guard",
      "publish",
      "release-gate",
      "resolve",
      "signing-contract",
      "windows-build",
      "windows-legacy-upgrade",
      "windows-runtime-acceptance",
      "windows-sign",
    ],
    "unexpected release-desktop job set",
  );
});

test("resolve gates orchestrated and standalone release approval without overlapping paths", () => {
  assert.deepEqual(needsOf("resolve"), []);
  assert.match(body("resolve"), /windows_signing: \$\{\{ steps\.windows\.outputs\.mode \}\}/);
  assert.match(body("resolve"), /artifact_prefix:/);
  assert.deepEqual(needsOf("orchestration-guard"), ["resolve"]);
  assert.match(body("orchestration-guard"), /^    if: \$\{\{ inputs\.orchestrated \}\}$/m);
  assert.deepEqual(needsOf("release-gate"), ["resolve"]);
  assert.match(body("release-gate"), /^    if: \$\{\{ !inputs\.orchestrated \}\}$/m);
  assert.match(body("release-gate"), /^    environment: release$/m);
});

test("signing-contract validates both orchestrator paths and exposes the policy fingerprint", () => {
  assert.deepEqual(needsOf("signing-contract"), ["resolve", "orchestration-guard", "release-gate"]);
  const signing = body("signing-contract");
  assert.match(signing, /needs\.orchestration-guard\.result == 'success'/);
  assert.match(signing, /needs\.release-gate\.result == 'success'/);
  assert.match(signing, /^      fingerprint: \$\{\{ steps\.contract\.outputs\.fingerprint \}\}$/m);
});

test("windows-build, windows-sign and windows-legacy-upgrade keep matrix, signing and handoff gates", () => {
  assert.deepEqual(needsOf("windows-build"), ["resolve", "signing-contract"]);
  const build = body("windows-build");
  assert.match(build, /runner: windows-latest/);
  assert.match(build, /runner: windows-11-arm/);
  assert.match(build, /fail-fast: false/);
  assert.deepEqual(needsOf("windows-sign"), ["resolve", "windows-build", "signing-contract"]);
  const sign = body("windows-sign");
  assert.match(sign, /^      group: certum-signing$/m);
  assert.match(sign, /^    runs-on: windows-2022$/m);
  assert.deepEqual(needsOf("windows-legacy-upgrade"), ["resolve", "windows-sign"]);
  const legacy = body("windows-legacy-upgrade");
  assert.match(legacy, /^    timeout-minutes: 25$/m);
  assert.match(legacy, /arch: amd64/);
  assert.match(legacy, /arch: arm64/);
});

test("intel universal verification and standalone signing attestation depend on completed candidates", () => {
  assert.deepEqual(needsOf("mac-universal-intel"), ["resolve", "build", "signing-contract"]);
  const intel = body("mac-universal-intel");
  assert.match(intel, /^    runs-on: macos-15-intel$/m);
  assert.match(intel, /inputs\.preflight_artifact_prefix == ''/);
  assert.deepEqual(needsOf("attest-signing-contract"), [
    "signing-contract",
    "build",
    "windows-build",
    "windows-sign",
    "windows-runtime-acceptance",
  ]);
  const attest = body("attest-signing-contract");
  assert.match(attest, /VARIABLE_NAME: RELEASE_SIGNING_ATTESTATION/);
  assert.match(attest, /VARIABLE_VALUE: \$\{\{ needs\.signing-contract\.outputs\.fingerprint \}\}/);
});
