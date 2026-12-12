import assert from "node:assert/strict";
import test from "node:test";
import { existsSync, mkdtempSync, writeFileSync, readFileSync, rmSync, realpathSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { desktopFixture } from "./fixtures/desktop-release.mjs";

test("a symlinked checkout executes release commands and keeps module imports inert", t => {
  const root = mkdtempSync(path.join(tmpdir(), "deepzora-release-entry-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const scripts = path.join(root, "release scripts");
  symlinkSync(path.resolve("scripts"), scripts, "junction");
  const names = spawnSync(process.execPath, [path.join(scripts, "desktop-downloads.mjs"), "names", "v0.0.11"], { encoding: "utf8" });
  assert.equal(names.status, 0, names.stderr);
  assert.equal(JSON.parse(names.stdout).length, 11);
  const imported = spawnSync(process.execPath, ["--input-type=module", "-"], {
    input: 'import "./scripts/release-event.mjs"; import "./scripts/publish-github-update-pointer.mjs";',
    encoding: "utf8",
  });
  assert.equal(imported.status, 0, imported.stderr);
  assert.equal(imported.stdout, "");
});

test("the release graph only builds and publishes Desktop", () => {
  for (const file of ["release.yml", "release-npm.yml"]) assert.equal(existsSync(`.github/workflows/${file}`), false);
  for (const job of ["candidate", "promote", "desktop", "verify"]) {
    const workflow = readFileSync(`.github/workflows/release-${job}.yml`, "utf8");
    assert.doesNotMatch(workflow, /npm-v|cli-npm|candidate-cli|approved_cli_tag|NPM_TOKEN|HOMEBREW_TAP_TOKEN|needs\.(?:cli|npm)\b/);
    if (["candidate", "promote"].includes(job)) assert.match(workflow, /uses: \.\/\.github\/workflows\/release-desktop.yml/);
    if (job === "candidate") assert.match(workflow, /needs: \[resolve, notes, desktop\]/);
    if (job === "promote") {
      assert.match(workflow, /needs: \[preflight, desktop\]/);
      assert.match(workflow, /needs: \[preflight, postflight\]/);
      assert.match(workflow, /environment: release/);
    }
  }
});

const sha = "a".repeat(40);

function verifier(t, { current = "1.2.3", mutate, notes = sha } = {}) {
  const root = realpathSync(mkdtempSync(path.join(tmpdir(), "desktop-postflight-")));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const { desktop, manifest } = desktopFixture();
  const publicManifest = desktopFixture(current).manifest;
  mutate?.(desktop, publicManifest);
  const write = (name, value) => writeFileSync(path.join(root, name), JSON.stringify(value));
  write("release.json", desktop);
  write("manifest.json", manifest);
  write("public.json", publicManifest);
  const tool = (file, body) => writeFileSync(path.join(root, file), "#!/bin/sh\nset -eu\n" + body, { mode: 0o755 });
  tool("git", `printf '%s\\n' '${sha} refs/tags/desktop-v1.2.3' '${"f".repeat(40)} refs/tags/v1.2.3' '${notes} refs/tags/v1.2.3^{}'`);
  tool("gh", `case "$*" in
    "api repos/SivanCola/deepzora/releases/tags/desktop-v1.2.3") cat "$FIXTURE/release.json" ;;
    "release download desktop-v1.2.3 --repo SivanCola/deepzora --pattern latest.json --output "*) cp "$FIXTURE/manifest.json" "$9" ;;
    *) exit 97 ;;
  esac`);
  tool("npm", "exit 98");
  tool("go", 'test "$1" = run && cp "$FIXTURE/public.json" "$4"');
  const env = {
    ...process.env, FIXTURE: root, PATH: `${root}:${process.env.PATH}`, RELEASE_REPOSITORY: "SivanCola/deepzora",
    RELEASE_VERSION: "1.2.3", DESKTOP_TAG: "desktop-v1.2.3", RELEASE_EXPECTED_SHA: sha,
    RELEASE_LEDGER_OUTPUT: path.join(root, "ledger.json"),
  };
  return {
    run: (operation = "publish") => spawnSync("bash", ["scripts/verify-stable-release-artifacts.sh"], {
      env: { ...env, RELEASE_OPERATION: operation }, encoding: "utf8",
    }),
    ledger: () => JSON.parse(readFileSync(env.RELEASE_LEDGER_OUTPUT, "utf8")),
  };
}

test("postflight needs no registry, tap or CLI release and preserves newer Desktop pointers", t => {
  const f = verifier(t);
  const result = f.run();
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(Object.keys(f.ledger().surfaces).sort(), ["desktop", "stableManifest", "tags"]);
  const newer = verifier(t, { current: "1.2.4" });
  assert.notEqual(newer.run().status, 0);
  assert.equal(newer.run("recover").status, 0);
  assert.equal(newer.ledger().surfaces.stableManifest, undefined);
});

test("postflight rejects partial files, wrong tags, aliases and stale or malformed update data", t => {
  for (const options of [
    { notes: "b".repeat(40) }, { current: "1.2.2" },
    { mutate: r => { r.assets.shift(); } },
    { mutate: r => { r.assets.push({ name: "Deepzora-darwin-arm64.dmg" }); } },
    { mutate: (_, m) => { delete m.platforms["windows-arm64"]; } },
    { mutate: (_, m) => { m.version = "v9.9.9"; } },
    { mutate: (_, m) => { m.extra = "same version, different bytes"; } },
  ]) assert.notEqual(verifier(t, options).run("recover").status, 0);
});
