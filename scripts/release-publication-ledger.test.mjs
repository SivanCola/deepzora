import assert from "node:assert/strict";
import test from "node:test";
import { createCoreLedger, createDesktopLedger, npmPackageNames, ownsStablePointer } from "./release-publication-ledger.mjs";
import { desktopFixture } from "./fixtures/desktop-release.mjs";

function desktopLedger(operation) {
  const { desktop, manifest } = desktopFixture();
  const bytes = Buffer.from(JSON.stringify(manifest));
  return createDesktopLedger({ version: "1.2.3", sourceSHA: sha, operation, release: desktop, manifestBytes: bytes, publicBytes: bytes });
}

const sha = "a".repeat(40);
const release = { isDraft: false, isPrerelease: false, assets: [{ name: "asset.zip", size: 42, digest: "sha256:abc" }] };
const packages = latest => npmPackageNames.map(name => ({
  name,
  version: "1.2.3",
  deepzoraCandidateSha: sha,
  gitHead: sha,
  integrity: "sha512-example",
  latest,
}));

test("records immutable files and exact current pointers", () => {
  const core = createCoreLedger({
    version: "1.2.3", sourceSHA: sha, operation: "publish",
    cliRelease: release, desktopLedger: desktopLedger("publish"), npmPackages: packages("1.2.3"),
  });
  assert.equal(core.surfaces.tags.items.length, 3);
  assert.ok(core.surfaces.npm.packages.every(item => item.pointerState === "public-entry-updated"));
  assert.equal(core.surfaces.cli.assets[0].digest, "sha256:abc");
});

test("recovery preserves newer public pointers", () => {
  const core = createCoreLedger({
    version: "1.2.3", sourceSHA: sha, operation: "recover",
    cliRelease: release, desktopLedger: desktopLedger("recover"), npmPackages: packages("1.3.0"),
  });
  assert.ok(core.surfaces.npm.packages.every(item => item.pointerState === "newer-entry-preserved"));
  assert.throws(() => createCoreLedger({
    version: "1.2.3", sourceSHA: sha, operation: "publish",
    cliRelease: release, desktopLedger: desktopLedger("publish"), npmPackages: packages("1.3.0"),
  }), /npm latest is inconsistent/);
});

test("publication rejects a mismatched Desktop ledger", () => {
  assert.throws(() => createCoreLedger({
    version: "1.2.3", sourceSHA: sha, operation: "publish", cliRelease: release,
    desktopLedger: desktopLedger("recover"), npmPackages: packages("1.2.3"),
  }), /same candidate/);
});

test("pointer ownership requires an exact release or a proven newer recovery pointer", () => {
  for (const operation of ["publish", "recover"]) {
    assert.equal(ownsStablePointer("1.2.3", operation, { version: "v1.2.3" }), true);
    for (const version of [undefined, "", "v1.2.2", "1.2.3", "v1.2.3-beta.1"]) {
      assert.throws(() => ownsStablePointer("1.2.3", operation, { version }));
    }
  }
  assert.equal(ownsStablePointer("1.2.3", "recover", { version: "v1.10.0" }), false);
  assert.throws(() => ownsStablePointer("1.2.3", "publish", { version: "v1.10.0" }));
  assert.throws(() => ownsStablePointer("1.2.3", "unknown", { version: "v1.2.3" }));
});

test("retired publication observations cannot bypass current public pointers", () => {
 const args = {version:"1.2.3", sourceSHA:sha, operation:"publish", cliRelease:release, desktopLedger:desktopLedger("publish")};
 assert.throws(() => createCoreLedger({...args,npmPackages:packages("1.2.3").map(p => ({...p,distTag:"legacy-v1"}))}), /retired/);
 assert.throws(() => createCoreLedger({...args,npmPackages:packages("1.2.3").map(p => ({...p,deepzoraCandidateSha:undefined}))}), /candidate/);
});

const { desktop, manifest, version } = desktopFixture();
const bytes = Buffer.from(JSON.stringify(manifest));
const input = { version, sourceSHA: "a".repeat(40), operation: "publish", release: desktop, manifestBytes: bytes, publicBytes: bytes };

test("ledger binds both Git refs and the complete Desktop download set to one release", () => {
  const { surfaces } = createDesktopLedger(input);
  assert.deepEqual(Object.keys(surfaces).sort(), ["desktop", "stableManifest", "tags"]);
  assert.deepEqual(surfaces.tags.items.map(item => item.name), ["desktop-v1.2.3", "v1.2.3"]);
  assert.equal(surfaces.desktop.assets.length, 23);
  assert.equal(surfaces.desktop.assets[0].digest, desktop.assets[0].digest);
  assert.equal(surfaces.stableManifest.version, "v1.2.3");
});

test("a different same-version public pointer or mismatched immutable content fails verification", () => {
  const different = Buffer.from(JSON.stringify(manifest, null, 2));
  assert.throws(() => createDesktopLedger({ ...input, publicBytes: different }), /public updater bytes/);
  assert.throws(() => createDesktopLedger({ ...input, manifestBytes: different }), /digest/);
  assert.throws(() => createDesktopLedger({ ...input, sourceSHA: "unknown" }), /source SHA/);
  for (const change of [
    r => { r.draft = true; }, r => { r.prerelease = true; }, r => { r.tag_name = "v1.2.3"; },
    r => { r.assets[0].digest = "sha256:" + "0".repeat(64); }, r => { r.assets.splice(1, 1); },
    r => { r.assets.push({ name: "unknown.json" }); }, r => { r.assets.push(r.assets[0]); },
  ]) {
    const release = structuredClone(desktop);
    change(release);
    assert.throws(() => createDesktopLedger({ ...input, release }));
  }
});
