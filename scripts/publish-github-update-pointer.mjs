import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";

import { repository, verifiedDesktopFiles } from "./desktop-release-files.mjs";

export { repository };
const stable = /^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/;

export function shouldAdvance(version, currentTag) {
  assert.match(version, stable);
  if (currentTag == null) return true;
  assert.match(currentTag, /^(desktop-)?v/, "GitHub latest must have a release tag");
  const current = currentTag.replace(/^(desktop-)?v/, "");
  assert.match(current, stable, "GitHub latest must identify a stable Deepzora release");
  const wanted = version.split(".").map(BigInt);
  const actual = current.split(".").map(BigInt);
  for (let index = 0; index < 3; index++) {
    if (wanted[index] !== actual[index]) return wanted[index] > actual[index];
  }
  return true;
}

function gh(...args) {
  return execFileSync("gh", args, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
}

function api(endpoint) {
  return JSON.parse(gh("api", `repos/${repository}/${endpoint}`));
}

function latestRelease() {
  try {
    return api("releases/latest");
  } catch (error) {
    const body = String(error.stdout ?? "");
    let status;
    try { status = Number(JSON.parse(body).status); } catch { throw error; }
    if (status !== 404) throw error;
    return null;
  }
}

export function publish(version, sourceSHA) {
  assert.match(version, stable);
  assert.match(sourceSHA, /^[0-9a-f]{40}$/);
  const desktopTag = `desktop-v${version}`;
  const ref = api(`git/ref/tags/${desktopTag}`);
  assert.equal(ref.object.type, "commit", "desktop release tag must be a lightweight commit ref");
  assert.equal(ref.object.sha, sourceSHA);
  const release = api(`releases/tags/${desktopTag}`);
  const directory = mkdtempSync(path.join(tmpdir(), "deepzora-update-pointer-"));
  try {
    const manifestPath = path.join(directory, "latest.json");
    gh("release", "download", desktopTag, "--repo", repository, "--pattern", "latest.json", "--output", manifestPath);
    verifiedDesktopFiles(version, release, readFileSync(manifestPath));
    execFileSync("bash", ["scripts/validate-desktop-release-manifest.sh", "stable", `v${version}`, `https://github.com/${repository}/releases/download/${desktopTag}/`, manifestPath, `v${version}`], { stdio: "inherit" });
    const current = latestRelease();
    if (current !== null) assert.equal(typeof current.tag_name, "string", "GitHub latest has no release tag");
    if (current?.tag_name !== desktopTag && shouldAdvance(version, current?.tag_name)) {
      gh("release", "edit", desktopTag, "--repo", repository, "--latest");
      assert.equal(latestRelease().tag_name, desktopTag);
    }
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
}

if (isReleaseEntrypoint(import.meta)) {
  publish(process.env.RELEASE_VERSION, process.env.RELEASE_EXPECTED_SHA);
}
