import assert from "node:assert/strict";
import { test } from "node:test";
import { isFirstGitHubRelease, isFirstRelease } from "./github-release-bootstrap.mjs";

test("a new repository can prepare its first stable update pointer", () => {
  assert.equal(isFirstRelease([]), true);
  assert.equal(isFirstRelease([{ tag_name: "v2.0.0", draft: true }]), true);
  assert.equal(isFirstRelease([{ tag_name: "v2.0.0-rc.1", prerelease: true }]), true);
});

test("an existing stable CLI or desktop release cannot bypass pointer checks", () => {
  for (const tag_name of ["v2.0.0", "desktop-v2.0.0"]) {
    assert.equal(isFirstRelease([{ tag_name, draft: false, prerelease: false }]), false);
  }
});

test("bootstrap projects release metadata per page and stops on the first stable release", () => {
  let page = 0;
  const first = isFirstGitHubRelease((command, args) => {
    assert.equal(command, "gh");
    assert.deepEqual(args, ["api", `repos/SivanCola/deepzora/releases?per_page=100&page=${++page}`,
      "--jq", "map({tag_name, draft, prerelease})"]);
    assert.ok(page <= 2);
    const releases = Array(100).fill({ tag_name: "v2.0.0", draft: true });
    if (page === 2) releases[0] = { tag_name: "desktop-v1.0.0", draft: false, prerelease: false };
    return JSON.stringify(releases);
  });
  assert.equal(first, false);
  assert.equal(page, 2);
});

test("bootstrap requires a complete successful scan before declaring the repository empty", () => {
  assert.equal(isFirstGitHubRelease(() => "[]"), true);
  let page = 0;
  assert.throws(() => isFirstGitHubRelease(() => {
    if (++page === 1) return JSON.stringify(Array(100).fill({ tag_name: "nightly" }));
    throw new Error("API unavailable");
  }), /API unavailable/);
});
