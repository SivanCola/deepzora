import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import test from "node:test";
import { desktopFixture } from "./fixtures/desktop-release.mjs";

test("the complete Desktop manifest preserves the old updater contract and rejects corrupt routes", t => {
  const directory = mkdtempSync(path.join(tmpdir(), "deepzora-manifest-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const file = path.join(directory, "manifest.json");
  const base = "https://github.com/SivanCola/deepzora/releases/download/desktop-v1.0.0/";
  function validate(manifest, channel = "stable", notesVersion = "v1.0.0") {
    writeFileSync(file, JSON.stringify(manifest));
    const result = spawnSync("bash", ["scripts/validate-desktop-release-manifest.sh", channel, "v1.0.0", base, file, notesVersion], { encoding: "utf8" });
    assert.ifError(result.error);
    return result;
  }
  const { manifest } = desktopFixture("1.0.0");
  const accepted = validate(manifest);
  assert.equal(accepted.status, 0, accepted.stderr);
  for (const channel of ["preview", "canary", "any"]) assert.notEqual(validate(manifest, channel).status, 0);
  assert.notEqual(validate(manifest, "stable", "v1.0.0-preview.1").status, 0);
  for (const url of ["https://example.invalid/notes", manifest.release_notes_url.replace("/tag/v", "/tag/desktop-v")]) {
    assert.notEqual(validate({ ...manifest, release_notes_url: url }).status, 0);
  }
  const corrupt = structuredClone(manifest);
  corrupt.platforms["windows-arm64"].sha256 = "unverified";
  assert.notEqual(validate(corrupt).status, 0);
});
