import { execFileSync } from "node:child_process";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";

// A fresh repository has no update pointer. Once a stable product release exists,
// a missing/broken pointer is a failure and must never be treated as bootstrap.
export function isFirstRelease(releases) {
  return !releases.some(release => !release.draft && !release.prerelease
    && /^(desktop-)?v\d+\.\d+\.\d+$/.test(release.tag_name));
}

// Release assets and notes alone can exceed Node's child-process buffer.
// Project before buffering and stop once a stable release requires a pointer.
export function isFirstGitHubRelease(run = execFileSync) {
  const pageSize = 100;
  for (let page = 1; ; page++) {
    const releases = JSON.parse(run("gh", ["api",
      `repos/SivanCola/deepzora/releases?per_page=${pageSize}&page=${page}`,
      "--jq", "map({tag_name, draft, prerelease})"], { encoding: "utf8" }));
    if (!isFirstRelease(releases)) return false;
    if (releases.length < pageSize) return true;
  }
}

if (isReleaseEntrypoint(import.meta)) {
  console.log(isFirstGitHubRelease() ? "empty" : "ready");
}
