import assert from "node:assert/strict";
import { addAsset, desktopFixture, hash } from "./fixtures/desktop-release.mjs";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import test from "node:test";
import { desktopAssets, desktopName } from "./desktop-downloads.mjs";
import { buildMirrorPlan, checkExistingObject, indexShouldAdvance, stableVersion, renderIndex } from "./release-r2-mirror.mjs";

function combinedFixture(version) {
  const f = desktopFixture(version);
  const cli = { tag_name: `v${version}`, draft: false, prerelease: false, assets: [] };
  const cliNames = ["darwin-amd64.tar.gz", "darwin-arm64.tar.gz", "linux-amd64.tar.gz", "linux-arm64.tar.gz", "windows-amd64.zip", "windows-arm64.zip"].map(name => `deepzora-${name}`);
  const checksums = cliNames.map(name => { const content = `cli bytes: ${name}`; addAsset(cli, f.payloads, name, content); return `${hash(content)}  ${name}\n`; }).join("");
  addAsset(cli, f.payloads, "SHA256SUMS", checksums);
  return { ...f, archives: { release: cli, checksums } };
}

function planFor(f) {
  return buildMirrorPlan(f.version, f.desktop, Buffer.from(JSON.stringify(f.manifest)), f.archives);
}

test("valid file hashes cannot hide an incompatible updater manifest", () => {
  for (const mutate of [
    manifest => { manifest.release_notes_url = manifest.release_notes_url.replace("/tag/v", "/tag/desktop-v"); },
    manifest => { manifest.download_page = "https://example.com/download"; },
    manifest => { manifest.platforms.extra = manifest.platforms["darwin-amd64"]; },
  ]) {
    const f = desktopFixture("0.0.11");
    mutate(f.manifest);
    const raw = JSON.stringify(f.manifest);
    Object.assign(f.desktop.assets.find(item => item.name === "latest.json"), { digest: `sha256:${hash(raw)}`, size: Buffer.byteLength(raw) });
    assert.throws(() => planFor(f), /release links mismatch|Unexpected platforms/);
  }
});

test("only complete public stable releases with matching official URLs and checksums can be mirrored", () => {
  const f = desktopFixture("0.0.11");
  const plan = planFor(f);
  assert.equal(plan.files.length, desktopAssets.length * 2 + 1);
  assert.match(plan.files[0].key, /^desktop\/desktop-v0\.0\.11\//);
  assert.ok(plan.files.every(file => file.url.startsWith("https://downloads.deepzora.app/")));
  for (const mutate of [
    value => { value.desktop.draft = true; },
    value => { value.desktop.prerelease = true; },
    value => { value.desktop.assets.pop(); },
    value => { value.desktop.assets[0].digest = ""; },
    value => { value.desktop.assets[0].browser_download_url = "https://example.com/evil"; },
    value => { value.desktop.assets.push(value.desktop.assets[0]); },
    value => { value.desktop.assets[0].name = "../outside"; },
    value => { value.manifest.version = "v0.0.3"; },
    value => { value.manifest.downloads[value.desktop.assets[0].name].sha256 = "a".repeat(64); },
    value => { value.archives = combinedFixture("0.0.10").archives; },
  ]) {
    const copy = structuredClone(f); mutate(copy);
    assert.throws(() => planFor(copy));
  }
  for (const bad of [undefined, "0.0.2-rc.1", "../../bad", "01.0.0"]) assert.throws(() => stableVersion(bad));
});

test("only 0.0.11 and 0.0.12 omit CLI archives and all other versions require verified checksums", () => {
  const restored = planFor(combinedFixture("0.0.13"));
  assert.equal(restored.files.filter(file => file.tag === "v0.0.13").length, 7);
  assert.match(renderIndex(restored), /cli\/v0\.0\.13\/deepzora-windows-arm64.zip/);
  assert.throws(() => planFor(desktopFixture("0.0.13")), /Missing CLI/);
  for (const version of ["0.0.11", "0.0.12"]) {
    const current = planFor(desktopFixture(version));
    assert.ok(current.files.every(file => file.tag === `desktop-v${version}`));
    assert.doesNotMatch(renderIndex(current), /CLI:|\/cli\/|Portable\.zip/);
  }
  const old = combinedFixture("0.0.10");
  assert.equal(planFor(old).files.length, 30);
  assert.match(renderIndex(planFor(old)), /CLI:/);
  old.archives.checksums = old.archives.checksums.replace(/^[a-f0-9]{64}/, "a".repeat(64));
  assert.throws(() => planFor(old), /checksum mismatch/);
  const invalid = combinedFixture("0.0.10");
  invalid.archives.release.prerelease = true;
  assert.throws(() => planFor(invalid), /Not a public stable release/);
});

test("historical immutable indexes keep their exact bytes; new indexes offer Windows installers only", () => {
  // Golden output from the pre-retirement renderer at main 943bdd50a.
  for (const [version, digest] of [
    ["0.0.2", "9c2b4667f09f5a46963475383757e65504b36f916248b8dcda8b29838e9393fc"],
    ["0.0.7", "282012ed93489db19a5460b1b734e00d71784bfc5835ed625d3dcace51a39ab9"],
  ]) {
    const f = combinedFixture(version);
    assert.equal(hash(renderIndex(planFor(f))), digest);
  }
  const f = combinedFixture("0.0.8");
  const html = renderIndex(planFor(f));
  assert.doesNotMatch(html, /-Portable\.zip|免安装压缩包/);
  assert.equal([...html.matchAll(/-Setup\.exe/g)].length, 4, "both architectures retain R2 and GitHub installer links");
});

test("immutable conflicts fail and an older recovery cannot roll back the download index", () => {
  const file = { key: "desktop/test", size: 10, sha256: "a".repeat(64) };
  checkExistingObject({ ContentLength: 10, Metadata: { sha256: file.sha256 } }, file);
  assert.throws(() => checkExistingObject({ ContentLength: 9, Metadata: { sha256: file.sha256 } }, file), /will not overwrite/);
  assert.throws(() => checkExistingObject({ ContentLength: 10, Metadata: {} }, file), /will not overwrite/);
  assert.equal(indexShouldAdvance("0.0.10", "0.0.2"), false);
  assert.equal(indexShouldAdvance("0.0.2", "0.0.10"), true);
  assert.equal(indexShouldAdvance("0.0.2", "0.0.2"), true);
});

test("automation mirrors only after public postflight, with no signing or GitHub publication credentials", () => {
  const promote = readFileSync(new URL("../.github/workflows/release-promote.yml", import.meta.url), "utf8");
  const mirror = readFileSync(new URL("../.github/workflows/release-mirror.yml", import.meta.url), "utf8");
  const job = promote.split("\n  mirror:\n")[1].split("\n  metrics:")[0];
  assert.match(job, /needs: \[preflight, postflight\]/);
  assert.match(job, /uses: \.\/\.github\/workflows\/release-mirror.yml/);
  assert.doesNotMatch(job, /secrets: inherit/);
  assert.match(mirror, /github.ref == 'refs\/heads\/main' && github.ref_protected/);
  assert.match(mirror, /contents: read/);
  assert.doesNotMatch(mirror, /contents: write|pull_request|RELEASE_TAG_TOKEN|MINISIGN_PRIVATE_KEY|HOMEBREW_TAP_TOKEN/);
  assert.match(mirror, /node scripts\/release-r2-mirror.mjs "\$RELEASE_VERSION"/);
  assert.match(job, /CLOUDFLARE_PAGES_DEPLOY_HOOK: \$\{\{ secrets.CLOUDFLARE_PAGES_DEPLOY_HOOK \}\}/);
  assert(mirror.indexOf('node scripts/release-website-deploy.mjs') > mirror.indexOf('Save verified mirror inventory'));
  assert.doesNotMatch(mirror, /if:.*always\(\)/, 'website deploy must require successful preceding steps');
});

// External-process fixtures exercise the real entry point, filesystem hashes,
// conditional S3 writes and public readback, without uploading test packages.
const fakeClient = `#!/usr/bin/env node
const fs = require('node:fs'), path = require('node:path');
const f = JSON.parse(fs.readFileSync(process.env.MIRROR_FIXTURE));
const args = process.argv.slice(2), tool = path.basename(process.argv[1]);
const stateFile = process.env.MIRROR_STATE;
const readState = () => JSON.parse(fs.readFileSync(stateFile));
const option = name => args[args.indexOf(name) + 1];
function fail(message) { console.error(message); process.exit(1); }
if (tool === 'gh') {
  const route = args.at(-1);
  const release = [f.desktop, f.archives?.release].find(r => r && route.endsWith('/' + r.tag_name));
  if (!release) fail('unexpected release request: ' + route);
  const mismatched = process.env.MIRROR_CORRUPT === 'cli-ref' && release !== f.desktop;
  if (route.includes('/git/ref/')) console.log(JSON.stringify({object:{type:'commit',sha:(mismatched ? 'b' : 'a').repeat(40)}}));
  else console.log(JSON.stringify(release));
} else if (tool === 'curl') {
  const url = new URL(args.at(-1));
  let content;
  if (url.hostname === 'github.com') content = f.payloads[url.pathname.split('/releases/download/')[1]];
  else content = readState().objects[url.pathname.slice(1)]?.body;
  if (content == null) fail('curl: missing fixture');
  if (process.env.MIRROR_CORRUPT === 'source' && url.hostname === 'github.com' && url.pathname.endsWith('.dmg')) content += 'bad';
  if (process.env.MIRROR_CORRUPT === 'public' && url.hostname !== 'github.com') content += 'bad';
  if (process.env.MIRROR_CORRUPT === 'pointer' && url.pathname === '/website/latest.json') content += 'bad';
  if (process.env.MIRROR_CORRUPT === 'updater' && url.pathname === '/desktop/latest.json') content += 'bad';
  fs.writeFileSync(option('--output'), content);
} else if (tool === 'aws') {
  for (;;) {
    try { fs.mkdirSync(stateFile + '.lock'); break; }
    catch (error) { if (error.code !== 'EEXIST') throw error; Atomics.wait(new Int32Array(new SharedArrayBuffer(4)),0,0,5); }
  }
  process.on('exit', () => fs.rmdirSync(stateFile + '.lock'));
  const state = readState(), key = option('--key'), existing = state.objects[key];
  if (args.includes('head-object')) {
    if (!existing) fail('An error occurred (404) when calling HeadObject');
    console.log(JSON.stringify({ContentLength:Buffer.byteLength(existing.body),Metadata:existing.metadata,ETag:existing.etag}));
  } else {
    if (process.env.MIRROR_CAS_FAIL === 'pointer' && key === 'website/latest.json') fail('An error occurred (PreconditionFailed)');
    if (process.env.MIRROR_CAS_FAIL === 'updater' && key === 'desktop/latest.json') fail('An error occurred (PreconditionFailed)');
    if (args.includes('--if-none-match') && existing) fail('An error occurred (PreconditionFailed)');
    if (args.includes('--if-match') && option('--if-match') !== existing?.etag) fail('An error occurred (PreconditionFailed)');
    const metadata = Object.fromEntries(option('--metadata').split(',').map(value => value.split('=')));
    state.objects[key] = {body:fs.readFileSync(option('--body'),'utf8'),metadata,etag:'"' + metadata.sha256 + '"'};
    state.writes.push(key);
    fs.writeFileSync(stateFile + '.next',JSON.stringify(state));
    fs.renameSync(stateFile + '.next',stateFile);
    console.log('{}');
  }
}
`;

test("sync verifies every object, retries without immutable overwrites, and preserves a newer index", () => {
  const work = mkdtempSync(path.join(tmpdir(), "deepzora-r2-test-"));
  try {
    const bin = path.join(work, "bin"); mkdirSync(bin);
    for (const name of ["aws", "gh", "curl"]) { const file = path.join(bin, name); writeFileSync(file, fakeClient); chmodSync(file, 0o755); }
    let f = desktopFixture("0.0.11");
    writeFileSync(path.join(work, "fixture.json"), JSON.stringify(f));
    const stateFile = path.join(work, "state.json");
    const reportFile = path.join(work, 'report.json');
    const reset = () => { writeFileSync(stateFile, JSON.stringify({ objects: {}, writes: [] })); rmSync(reportFile, { force: true }); }; reset();
    const run = (extra = {}) => spawnSync(process.execPath, ["scripts/release-r2-mirror.mjs", f.version], {
      encoding: "utf8", env: { ...process.env, PATH: `${bin}:${process.env.PATH}`, GITHUB_ACTIONS: "false", AWS_ACCESS_KEY_ID: "test", AWS_SECRET_ACCESS_KEY: "test", R2_ACCOUNT_ID: "a".repeat(32), R2_BUCKET: "deepzora-releases", R2_PUBLIC_BASE: "https://downloads.deepzora.app", R2_MIRROR_WORKDIR: path.join(work, "downloads"), R2_MIRROR_REPORT: reportFile, MIRROR_FIXTURE: path.join(work, "fixture.json"), MIRROR_STATE: stateFile, ...extra },
    });
    let result = run(); assert.equal(result.status, 0, result.stderr);
    let state = JSON.parse(readFileSync(stateFile));
    const count = desktopAssets.length * 2 + 1 + 3;
    assert.equal(count, 26);
    assert.equal(Object.keys(state.objects).length, count + 3);
    assert.equal(JSON.parse(readFileSync(reportFile)).files.length, 26);
    assert.ok(state.writes.every(key => !key.startsWith("cli/")));
    assert.match(state.objects["index.html"].body, /Deepzora 0.0.11/);
    assert.equal(JSON.parse(readFileSync(reportFile)).website.deploy, true);
    const pointer = JSON.parse(state.objects['website/latest.json'].body);
    assert.equal(pointer.inventory.sha256, hash(state.objects['desktop/desktop-v0.0.11/mirror.json'].body));
    assert.equal(state.writes.at(-1), 'website/latest.json', 'website promotion happens after all other objects');
    assert.equal(state.writes.at(-2), 'desktop/latest.json', 'App update pointer is promoted after full mirror readback');
    assert.equal(state.objects['desktop/latest.json'].body, f.payloads['desktop-v0.0.11/latest.json'], 'App pointer preserves the official GitHub manifest byte for byte');
    result = run(); assert.equal(result.status, 0, result.stderr);
    state = JSON.parse(readFileSync(stateFile));
    assert.equal(state.writes.length, count + 6, "only the mutable index, App pointer and website pointer are written again");
    state.objects["index.html"].metadata.version = "0.0.12";
    state.objects['website/latest.json'].metadata.version = '0.0.12';
    state.objects['desktop/latest.json'].metadata.version = '0.0.12';
    writeFileSync(stateFile, JSON.stringify(state));
    result = run(); assert.equal(result.status, 0, result.stderr);
    assert.match(result.stdout, /Preserved newer/);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects["index.html"].metadata.version, "0.0.12");
    assert.equal(JSON.parse(readFileSync(reportFile)).website.deploy, false);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects['desktop/latest.json'].metadata.version, '0.0.12');
    const firstKey = `desktop/desktop-v${f.version}/${desktopName(f.version, desktopAssets[0])}`;
    state.objects[firstKey].metadata.sha256 = "f".repeat(64);
    writeFileSync(stateFile, JSON.stringify(state));
    result = run(); assert.notEqual(result.status, 0); assert.match(result.stderr, /will not overwrite/);
    reset();
    result = run({ MIRROR_CORRUPT: "public" }); assert.notEqual(result.status, 0); assert.match(result.stderr, /Public mirror integrity mismatch/);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects["index.html"], undefined);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects['website/latest.json'], undefined);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects['desktop/latest.json'], undefined);
    assert.throws(() => readFileSync(reportFile), /ENOENT/);
    reset();
    result = run({ MIRROR_CAS_FAIL: 'pointer' }); assert.notEqual(result.status, 0); assert.match(result.stderr, /PreconditionFailed/);
    assert.throws(() => readFileSync(reportFile), /ENOENT/);
    result = run(); assert.equal(result.status, 0, result.stderr);
    assert.equal(JSON.parse(readFileSync(reportFile)).website.deploy, true, 'retry completes a conflicted website promotion');
    reset();
    result = run({ MIRROR_CORRUPT: 'pointer' }); assert.notEqual(result.status, 0); assert.match(result.stderr, /Public mirror integrity mismatch/);
    assert.throws(() => readFileSync(reportFile), /ENOENT/);
    reset();
    result = run({ MIRROR_CAS_FAIL: 'updater' }); assert.notEqual(result.status, 0); assert.match(result.stderr, /PreconditionFailed/);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects['website/latest.json'], undefined);
    assert.throws(() => readFileSync(reportFile), /ENOENT/);
    result = run(); assert.equal(result.status, 0, result.stderr);
    state = JSON.parse(readFileSync(stateFile));
    state.objects['desktop/latest.json'].metadata.sha256 = 'f'.repeat(64);
    writeFileSync(stateFile, JSON.stringify(state));
    result = run(); assert.notEqual(result.status, 0); assert.match(result.stderr, /will not overwrite/);
    reset();
    result = run({ MIRROR_CORRUPT: 'updater' }); assert.notEqual(result.status, 0); assert.match(result.stderr, /Public mirror integrity mismatch/);
    assert.equal(JSON.parse(readFileSync(stateFile)).objects['website/latest.json'], undefined);
    assert.throws(() => readFileSync(reportFile), /ENOENT/);
    reset(); rmSync(path.join(work, "downloads"), { recursive: true });
    result = run({ MIRROR_CORRUPT: "source" }); assert.notEqual(result.status, 0); assert.match(result.stderr, /GitHub artifact integrity mismatch/);
    assert.deepEqual(JSON.parse(readFileSync(stateFile)).writes, [], "invalid sources cause no R2 writes");
    reset();
    f = combinedFixture("0.0.13");
    writeFileSync(path.join(work, "fixture.json"), JSON.stringify(f));
    result = run({ MIRROR_CORRUPT: "cli-ref" });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /differ from the Desktop source commit/);
    assert.deepEqual(JSON.parse(readFileSync(stateFile)).writes, []);
    result = run();
    assert.equal(result.status, 0, result.stderr);
    state = JSON.parse(readFileSync(stateFile));
    assert.equal(state.writes.filter(key => key.startsWith("cli/v0.0.13/")).length, 7);
    assert.equal(state.objects["cli/v0.0.13/SHA256SUMS"].body, f.archives.checksums);
    assert.equal(state.writes.at(-1), "website/latest.json");
  } finally { rmSync(work, { recursive: true, force: true }); }
});
