import assert from "node:assert/strict";
import test from "node:test";
import { createPublicationLedger, ownsStablePointer } from "./release-publication-ledger.mjs";
import { desktopFixture } from "./fixtures/desktop-release.mjs";

const { desktop, manifest, version } = desktopFixture();
const bytes = Buffer.from(JSON.stringify(manifest));
const input = { version, sourceSHA: "a".repeat(40), operation: "publish", release: desktop, manifestBytes: bytes, publicBytes: bytes };

test("ledger binds both Git refs and the complete Desktop download set to one release", () => {
  const { surfaces } = createPublicationLedger(input);
  assert.deepEqual(Object.keys(surfaces).sort(), ["desktop", "stableManifest", "tags"]);
  assert.deepEqual(surfaces.tags.items.map(item => item.name), ["desktop-v1.2.3", "v1.2.3"]);
  assert.equal(surfaces.desktop.assets.length, 23);
  assert.equal(surfaces.desktop.assets[0].digest, desktop.assets[0].digest);
  assert.equal(surfaces.stableManifest.version, "v1.2.3");
});

test("a different same-version public pointer or mismatched immutable content fails verification", () => {
  const different = Buffer.from(JSON.stringify(manifest, null, 2));
  assert.throws(() => createPublicationLedger({ ...input, publicBytes: different }), /public updater bytes/);
  assert.throws(() => createPublicationLedger({ ...input, manifestBytes: different }), /digest/);
  assert.throws(() => createPublicationLedger({ ...input, sourceSHA: "unknown" }), /source SHA/);
  for (const change of [
    r => { r.draft = true; }, r => { r.prerelease = true; }, r => { r.tag_name = "v1.2.3"; },
    r => { r.assets[0].digest = "sha256:" + "0".repeat(64); }, r => { r.assets.splice(1, 1); },
    r => { r.assets.push({ name: "cli-latest.json" }); }, r => { r.assets.push(r.assets[0]); },
  ]) {
    const release = structuredClone(desktop);
    change(release);
    assert.throws(() => createPublicationLedger({ ...input, release }));
  }
});

test("recovery preserves a proven newer public pointer, publication requires an exact match", () => {
  const publicBytes = Buffer.from(JSON.stringify(desktopFixture("1.10.0").manifest));
  const recovered = createPublicationLedger({ ...input, operation: "recover", publicBytes });
  assert.equal(recovered.surfaces.stableManifest, undefined);
  assert.throws(() => createPublicationLedger({ ...input, publicBytes }));
  for (const operation of ["publish", "recover"]) {
    assert.equal(ownsStablePointer(version, operation, manifest), true);
    for (const bad of [undefined, "", "v1.2.2", "1.2.3", "v1.2.3-beta.1"]) {
      assert.throws(() => ownsStablePointer(version, operation, { version: bad }));
    }
  }
  assert.throws(() => ownsStablePointer(version, "unknown", manifest));
});
