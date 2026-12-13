import assert from "node:assert/strict";
import test from "node:test";
import { mkdtempSync, mkdirSync, writeFileSync, readFileSync, rmSync, symlinkSync, realpathSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { desktopAssets } from "./desktop-downloads.mjs";
import { desktopFixture } from "./fixtures/desktop-release.mjs";
import { renderHomebrewCask } from "./build-release-cli-candidate.mjs";

test("a symlinked checkout executes release commands and keeps module imports inert", t => {
  const root = mkdtempSync(path.join(tmpdir(), "deepzora-release-entry-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const scripts = path.join(root, "release scripts");
  symlinkSync(path.resolve("scripts"), scripts, "junction");
  const names = spawnSync(process.execPath, [path.join(scripts, "desktop-downloads.mjs"), "names", "v0.0.11"], { encoding: "utf8" });
  assert.equal(names.status, 0, names.stderr);
  assert.equal(JSON.parse(names.stdout).length, 11);
  const cask = path.join(root, "deepzora.rb");
  const checksums = path.join(root, "SHA256SUMS");
  writeFileSync(cask, 'version "0.0.10"\n');
  writeFileSync(checksums, "");
  const verify = spawnSync(process.execPath, [
    path.join(scripts, "publish-homebrew-cask.mjs"), "verify", cask, "0.0.12", checksums,
  ], { encoding: "utf8" });
  assert.notEqual(verify.status, 0, "a symlink must not skip Homebrew verification");
  assert.match(verify.stderr, /Homebrew version mismatch/);
  const imported = spawnSync(process.execPath, ["--input-type=module", "-"], {
    input: 'import "./scripts/release-event.mjs"; import "./scripts/publish-github-update-pointer.mjs";',
    encoding: "utf8",
  });
  assert.equal(imported.status, 0, imported.stderr);
  assert.equal(imported.stdout, "");
});

const workflow = name => readFileSync(`.github/workflows/${name}`, "utf8");
test("one sealed build publishes the desktop, CLI, Homebrew and npm before promotion", () => {
  const candidate = workflow("release-candidate.yml");
  assert.match(candidate, /needs: \[resolve, notes, cli-npm, desktop\]/);
  assert.match(candidate, /node scripts\/build-release-cli-candidate.mjs/);
  const promote = workflow("release-promote.yml");
  assert.match(promote, /environment: release/);
  assert.match(promote, /needs: \[preflight, activate, cli, desktop\]/);
  assert.match(promote, /NPM_RESULT: \$\{\{ needs\.activate\.result \}\}/);
  assert.match(promote, /needs: \[preflight, postflight\]/);
  const activate = promote.split("\n  activate:")[1].split("\n  cli:")[0];
  assert.match(activate, /needs\.preflight\.outputs\.approved_artifact/);
  assert.match(activate, /environment: release[\s\S]*npm\/release\.sh prepare[\s\S]*release-candidate-tags\.sh activate[\s\S]*npm\/release\.sh publish/);
  for (const name of ["release.yml", "release-desktop.yml"]) {
    assert(promote.includes(`uses: ./.github/workflows/${name}`));
  }
  const npm = readFileSync("npm/release.sh", "utf8");
  assert.match(npm, /verify-release-tag\.sh[\s\S]*publish-candidate\.mjs .*--publish[\s\S]*finalize-npm-official-release\.mjs/);
  assert.match(workflow("release.yml"), /Publish prepared Homebrew cask/);
  assert.doesNotMatch(workflow("release.yml"), /ENABLE_R2_MIRROR|npm view deepzora |--clobber/);
});

const REQUIRED_CLI = ["SHA256SUMS", "deepzora-darwin-amd64.tar.gz", "deepzora-darwin-arm64.tar.gz", "deepzora-linux-amd64.tar.gz", "deepzora-linux-arm64.tar.gz", "deepzora-windows-amd64.zip", "deepzora-windows-arm64.zip"];
const sha = "a".repeat(40);

function verifier(t, { latest = "1.2.3", missingNamed = false, badCask = false, withAlias = false } = {}) {
  const root = realpathSync(mkdtempSync(path.join(tmpdir(), "cli-freeze-")));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const bin = path.join(root, "bin");
  mkdirSync(bin);
  const asset = name => ({ name, size: 1 });
  const cli = { isDraft: false, isPrerelease: false, assets: REQUIRED_CLI.map(asset) };
  const { desktop, manifest } = desktopFixture();
  if (missingNamed) desktop.assets.shift();
  if (withAlias) desktop.assets.push(asset(desktopAssets[0].buildName));
  writeFileSync(path.join(root, "manifest.json"), JSON.stringify(manifest));
  const sums = Object.fromEntries(REQUIRED_CLI.filter(name => name.endsWith(".tar.gz")).map(name => [name, "b".repeat(64)]));
  const checksums = Object.entries(sums).map(([name, hash]) => `${hash}  ${name}`).join("\n");
  let cask = renderHomebrewCask("1.2.3", sums);
  if (badCask) cask = cask.replace("download/v#{version}", "download/desktop-v#{version}");
  writeFileSync(path.join(root, "state.json"), JSON.stringify({ cli, desktop, latest, cask, checksums }));
  writeFileSync(path.join(bin, "git"), `#!/usr/bin/env node\nfor(const tag of ['v1.2.3','desktop-v1.2.3','npm-v1.2.3']) console.log('${sha} refs/tags/'+tag);`, { mode: 0o755 });
  writeFileSync(path.join(bin, "gh"), `#!/usr/bin/env node
const fs=require('node:fs'), path=require('node:path');
const args=process.argv.slice(2), root=process.env.FIXTURE, state=JSON.parse(fs.readFileSync(path.join(root,'state.json'),'utf8'));
fs.appendFileSync(path.join(root,'calls'),JSON.stringify(['gh',...args])+'\\n');
if(args[0]==='release'&&args[1]==='view') console.log(JSON.stringify(args[2].startsWith('desktop-')?state.desktop:state.cli));
else if(args[0]==='api'&&args[1].endsWith('/desktop-v1.2.3')) console.log(JSON.stringify(state.desktop));
else if(args[0]==='release'&&args[1]==='download'&&args.includes('latest.json')) fs.copyFileSync(path.join(root,'manifest.json'),args.at(-1));
else if(args[0]==='api'&&args.join(' ').includes('homebrew-deepzora')) console.log(state.cask);
else if(args[0]==='release'&&args[1]==='download'&&args.includes('SHA256SUMS')) fs.writeFileSync(args[args.indexOf('--output')+1],state.checksums);
else process.exit(4);
`, { mode: 0o755 });
  writeFileSync(path.join(bin, "npm"), `#!/usr/bin/env node
const fs=require('node:fs'), path=require('node:path');
const args=process.argv.slice(2), root=process.env.FIXTURE, state=JSON.parse(fs.readFileSync(path.join(root,'state.json'),'utf8'));
fs.appendFileSync(path.join(root,'calls'),JSON.stringify(['npm',...args])+'\\n');
const [spec]=args.slice(1); const name=spec.slice(0,spec.lastIndexOf('@'));
const out={name,version:'1.2.3',deepzoraCandidateSha:'${sha}',gitHead:'${sha}','dist.integrity':'sha512-x'};
for (const field of args) if (field.startsWith('dist-tags.')) { const tag=field.slice(10); const value=tag==='latest'?state.latest:undefined; if(value) out[field]=value; }
console.log(JSON.stringify(out));
`, { mode: 0o755 });
  writeFileSync(path.join(bin, "go"), `#!/usr/bin/env node
const args=process.argv.slice(2);
require('node:fs').copyFileSync(process.env.FIXTURE+'/manifest.json',args[3]);
`, { mode: 0o755 });
  const env = { ...process.env, FIXTURE: root, PATH: `${bin}:${process.env.PATH}`, RELEASE_REPOSITORY: "SivanCola/deepzora", RELEASE_VERSION: "1.2.3", CLI_TAG: "v1.2.3", DESKTOP_TAG: "desktop-v1.2.3", RELEASE_EXPECTED_SHA: sha, RELEASE_OPERATION: "publish", VERIFY_PUBLIC_POINTERS: "true", VERIFY_ATTEMPTS: "1", VERIFY_DELAY_SECONDS: "0", RELEASE_LEDGER_OUTPUT: path.join(root, "ledger.json") };
  return {
    run: extra => spawnSync("bash", ["scripts/verify-stable-release-artifacts.sh"], { env: { ...env, ...extra }, encoding: "utf8" }),
    calls: () => { try { return readFileSync(path.join(root, "calls"), "utf8"); } catch { return ""; } },
    ledger: () => JSON.parse(readFileSync(env.RELEASE_LEDGER_OUTPUT, "utf8")),
  };
}

test("postflight with the variable unset still requires npm latest and the Homebrew cask", t => {
  const f = verifier(t), result = f.run({});
  assert.equal(result.status, 0, result.stderr);
  assert.match(f.calls(), /dist-tags\.latest/);
  assert.doesNotMatch(f.calls(), /legacy-v1/);
  assert.match(f.calls(), /homebrew-deepzora/);
  const ledger = f.ledger();
  assert.ok(ledger.surfaces.homebrew);
  assert.ok(ledger.surfaces.npm.packages.every(item => item.latest === "1.2.3" && item.distTag === undefined));
  const stale = verifier(t, { latest: "1.2.2" }).run({});
  assert.notEqual(stale.status, 0);
});

test("postflight rejects missing versioned downloads and incorrect Homebrew release references", t => {
  assert.notEqual(verifier(t, { missingNamed: true }).run({}).status, 0);
  assert.notEqual(verifier(t, { withAlias: true }).run({}).status, 0);
  const bad = verifier(t, { badCask: true }).run({});
  assert.notEqual(bad.status, 0);
  assert.match(bad.stderr, /invalid Homebrew CLI reference/);
});

function desktopOnlyVerifier(t, { version = "0.0.11", current = version, mutate, notes = sha } = {}) {
  const root = realpathSync(mkdtempSync(path.join(tmpdir(), "desktop-postflight-")));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const { desktop, manifest } = desktopFixture(version);
  const publicManifest = desktopFixture(current).manifest;
  mutate?.(desktop, publicManifest);
  const write = (name, value) => writeFileSync(path.join(root, name), JSON.stringify(value));
  write("release.json", desktop);
  write("manifest.json", manifest);
  write("public.json", publicManifest);
  const tool = (file, body) => writeFileSync(path.join(root, file), "#!/bin/sh\nset -eu\n" + body, { mode: 0o755 });
  tool("git", `printf '%s\\n' '${sha} refs/tags/desktop-v${version}' '${"f".repeat(40)} refs/tags/v${version}' '${notes} refs/tags/v${version}^{}'`);
  tool("gh", `case "$*" in
    "api repos/SivanCola/deepzora/releases/tags/desktop-v${version}") cat "$FIXTURE/release.json" ;;
    "release download desktop-v${version} --repo SivanCola/deepzora --pattern latest.json --output "*) cp "$FIXTURE/manifest.json" "$9" ;;
    *) exit 97 ;;
  esac`);
  tool("npm", "exit 98");
  tool("go", 'test "$1" = run && cp "$FIXTURE/public.json" "$4"');
  const env = {
    ...process.env, FIXTURE: root, PATH: `${root}:${process.env.PATH}`, RELEASE_REPOSITORY: "SivanCola/deepzora",
    RELEASE_VERSION: version, DESKTOP_TAG: `desktop-v${version}`, RELEASE_EXPECTED_SHA: sha,
    RELEASE_LEDGER_OUTPUT: path.join(root, "ledger.json"),
  };
  return {
    run: (operation = "publish") => spawnSync("bash", ["scripts/verify-stable-release-artifacts.sh"], {
      env: { ...env, RELEASE_OPERATION: operation }, encoding: "utf8",
    }),
    ledger: () => JSON.parse(readFileSync(env.RELEASE_LEDGER_OUTPUT, "utf8")),
  };
}

test("Desktop-only postflight skips the registry and tap and preserves newer pointers", t => {
  for (const version of ["0.0.11", "0.0.12"]) {
    const f = desktopOnlyVerifier(t, { version });
    const result = f.run();
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual(Object.keys(f.ledger().surfaces).sort(), ["desktop", "stableManifest", "tags"]);
  }
  const newer = desktopOnlyVerifier(t, { current: "0.0.12" });
  assert.notEqual(newer.run().status, 0);
  assert.equal(newer.run("recover").status, 0);
  assert.equal(newer.ledger().surfaces.stableManifest, undefined);
});

test("postflight rejects partial files, wrong tags, aliases and stale or malformed update data", t => {
  for (const options of [
    { notes: "b".repeat(40) }, { current: "0.0.10" },
    { mutate: r => { r.assets.shift(); } },
    { mutate: r => { r.assets.push({ name: "Deepzora-darwin-arm64.dmg" }); } },
    { mutate: (_, m) => { delete m.platforms["windows-arm64"]; } },
    { mutate: (_, m) => { m.version = "v9.9.9"; } },
    { mutate: (_, m) => { m.extra = "same version, different bytes"; } },
  ]) assert.notEqual(desktopOnlyVerifier(t, options).run("recover").status, 0);
});
