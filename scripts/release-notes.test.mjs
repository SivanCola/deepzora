import assert from "node:assert/strict";
import test from "node:test";
import { loadCatalog, releaseForVersion, renderGitHubRelease, validateCatalog } from "./release-notes.mjs";
import { validateReleaseEvent } from "./release-event.mjs";

test("releases are reviewed baselines chained to the first release, resolved across tag namespaces", async () => {
  const catalog = await loadCatalog();
  const first = catalog.releases.at(-1);
  assert.equal(first.version, "0.0.1");
  assert.equal(first.previousRelease, undefined);
  catalog.releases.slice(0, -1).forEach((release, index) =>
    assert.equal(release.previousRelease, catalog.releases[index + 1].version));
  for (const release of catalog.releases) {
    for (const prefix of release.builds.npm ? ["v", "desktop-v", "npm-v"] : ["v", "desktop-v"]) {
      assert.equal(releaseForVersion(catalog, `${prefix}${release.version}`).status, "reviewed");
    }
    for (const lang of ["en", "zh"]) {
      const text = renderGitHubRelease(release, lang);
      assert.match(text, /Deepzora/);
      assert.doesNotMatch(text, /github\.com\/esengine/);
      assert.match(text, /Authenticode/);
      const suffix = lang === "zh" ? ".zh-CN" : "";
      assert.ok(text.includes(`https://github.com/SivanCola/deepzora/blob/main/CODE_SIGNING_POLICY${suffix}.md`));
      assert.ok(text.includes(`https://github.com/SivanCola/deepzora/blob/main/PRIVACY${suffix}.md`));
      assert.match(text, /Code signing policy/);
      assert.doesNotMatch(text, /Free code signing provided by SignPath/);
    }
  }
});

test("release notes link to the tagged license without relabeling pre-MIT versions", async () => {
  const release = (await loadCatalog()).releases[0];
  for (const [lang, label] of [["en", "License"], ["zh", "许可证"]]) {
    for (const version of ["0.0.1", "0.0.9", "0.0.10"]) {
      const text = renderGitHubRelease({ ...release, version }, lang);
      const prefix = version === "0.0.10" ? "MIT " : "";
      assert.ok(text.includes(`[${prefix}${label}](https://github.com/SivanCola/deepzora/blob/v${version}/LICENSE)`));
    }
  }
});

test("validation enforces bilingual notes, targets and current build identities", async () => {
  const catalog = await loadCatalog();
  for (const [change, expected] of [
    [r => { r.title.zh = ""; }, /title.zh/],
    [r => { delete r.targetingVersion; }, /targetingVersion/],
    [r => { r.highlights[0].targets = ["cli", "desktop"]; }, /canonical order/],
    [r => { r.builds.desktop = "v0.0.0"; }, /builds.desktop/],
    [r => { r.channel = "prerelease"; }, /channel/],
  ]) {
    const next = structuredClone(catalog); change(next.releases[0]);
    assert.throws(() => validateCatalog(next), expected);
  }
});

for (const version of ["0.0.11", "0.0.12"]) {
  test(`${version} requires only the Desktop build and publishes notes and an event under the Desktop tag`, async () => {
    const catalog = await loadCatalog();
    const next = structuredClone(releaseForVersion(catalog, "0.0.7"));
    Object.assign(next, { version, releaseId: version, baseVersion: version, builds: { desktop: `v${version}` } });
    next.links.github = `https://github.com/SivanCola/deepzora/releases/tag/desktop-v${version}`;
    delete next.previousRelease;
    const history = catalog.releases.filter(r => r.version.match(/^0\.0\.(?:[1-9]|10)$/));
    const validate = release => validateCatalog({ schemaVersion: 1, releases: [release, ...history] });
    assert.throws(() => validate(next), /previousRelease/);
    next.previousRelease = "0.0.10";
    const checked = validate(next);
    assert.equal(releaseForVersion(checked, `desktop-v${version}`), next);
    assert.throws(() => releaseForVersion(checked, `npm-v${version}`), /no npm/);
    for (const lang of ["en", "zh"]) {
      const text = renderGitHubRelease(next, lang);
      assert.ok(text.includes(`desktop-v${version}/LICENSE`));
      assert.doesNotMatch(text, /CLI updates|CLI 端更新|CLI 用户| · CLI \d/);
    }
    for (const change of [
      entry => { entry.builds.npm = version; }, entry => { entry.builds.cli = `v${version}`; },
      entry => { entry.builds.desktop = "v0.0.10"; }, entry => { entry.highlights[0].targets = ["desktop", "cli"]; },
      entry => { entry.links.github = entry.links.github.replace("desktop-v", "v"); },
    ]) {
      const copy = structuredClone(next);
      change(copy);
      assert.throws(() => validate(copy));
    }
    const event = {
      schemaVersion: 1, releaseId: version, channel: "stable", candidateSha: "a".repeat(40),
      publishedAt: "2026-12-12T00:00:00Z", releaseNotesUrl: next.links.github + "/", builds: next.builds,
    };
    assert.doesNotThrow(() => validateReleaseEvent(event, next));
    assert.throws(() => validateReleaseEvent({ ...event, builds: { ...next.builds, npm: version } }, next), /build set/);
    assert.throws(() => validateReleaseEvent({ ...event, releaseNotesUrl: event.releaseNotesUrl.replace("desktop-v", "v") }, next), /URL/);
  });
}

test("publication evidence binds the reviewed version and candidate", async () => {
  const release = { ...releaseForVersion(await loadCatalog(), "0.0.1"), candidateSha: "a".repeat(40) };
  const event = {schemaVersion:1,releaseId:"0.0.1",channel:"stable",candidateSha:release.candidateSha,publishedAt:"2026-10-14T00:00:00Z",releaseNotesUrl:"https://github.com/SivanCola/deepzora/releases/tag/v0.0.1/",builds:release.builds};
  assert.doesNotThrow(() => validateReleaseEvent(event, release));
  assert.throws(() => validateReleaseEvent({...event,candidateSha:"b".repeat(40)},release), /candidateSha/);
});

test("after the Desktop-only releases, CLI and npm must ship with Desktop again", async () => {
  const catalog = await loadCatalog();
  const next = structuredClone(releaseForVersion(catalog, "0.0.10"));
  const version = "0.0.13";
  Object.assign(next, { version, releaseId: version, baseVersion: version, previousRelease: "0.0.12",
    builds: { desktop: `v${version}`, cli: `v${version}`, npm: version } });
  next.links.github = `https://github.com/SivanCola/deepzora/releases/tag/v${version}`;
  const releases = [next, ...catalog.releases.filter(r => /^0\.0\.(?:[1-9]|1[012])$/.test(r.version))];
  const validate = () => validateCatalog({ schemaVersion: 1, releases });
  assert.equal(releaseForVersion(validate(), "npm-v0.0.13"), next);
  assert.match(renderGitHubRelease(next, "en"), /CLI updates/);
  delete next.builds.npm;
  assert.throws(validate, /builds/);
});
