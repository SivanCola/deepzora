import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import test from "node:test";
import { checkPackages, packageNames, verifyTrustedPublishers } from "./trusted-publishing.mjs";

const version = "1.2.3";
const sha = "a".repeat(40);
const wrapper = JSON.parse(readFileSync(new URL("./deepzora/package.json", import.meta.url), "utf8"));
const github = {
  ACTIONS_ID_TOKEN_REQUEST_URL: "https://runner.example/oidc?request=fixture",
  ACTIONS_ID_TOKEN_REQUEST_TOKEN: "runner-fixture",
};

function packages() {
  return packageNames.map(name => ({
    manifest: {
      name, version, gitHead: sha, deepzoraCandidateSha: sha, repository: wrapper.repository,
      ...(name === wrapper.name ? {
        optionalDependencies: Object.fromEntries(packageNames.slice(1).map(dep => [dep, version])),
      } : {}),
    },
  }));
}

test("a release contains exactly the reviewed wrapper and six platform packages", () => {
  assert.equal(packageNames.length, 7);
  checkPackages(packages().reverse(), version, sha);
  for (const mutate of [
    p => p.pop(),
    p => p.push(p[0]),
    p => { p[0].manifest.name = "@other/deepzora"; },
    p => { p[2].manifest.version = "1.2.1"; },
    p => { p[3].manifest.deepzoraCandidateSha = "b".repeat(40); },
    p => { p[6].manifest.gitHead = undefined; },
    p => { p[4].manifest.publishConfig = { registry: "https://example.com" }; },
    p => { p[5].manifest.repository = { url: "git+https://example.com/other/repo.git" }; },
    p => { p[0].manifest.optionalDependencies[packageNames[1]] = "1.2.1"; },
  ]) {
    const found = packages();
    mutate(found);
    assert.throws(() => checkPackages(found, version, sha));
  }
  for (const historical of ["0.0.11", "0.0.12"]) {
    assert.throws(() => checkPackages(packages(), historical, sha), /invalid npm release identity/);
  }
});

test("the tag gate checks every scoped OIDC exchange without publishing or moving aliases", async () => {
  const checked = [];
  let issued = 0;
  await verifyTrustedPublishers(github, async (url, options) => {
    assert.equal(options.redirect, "error");
    if (options.method === "GET") {
      assert.equal(url.origin, "https://runner.example");
      assert.equal(url.searchParams.get("audience"), "npm:registry.npmjs.org");
      assert.equal(url.searchParams.get("request"), "fixture");
      assert.equal(options.headers.authorization, "Bearer runner-fixture");
      return Response.json({ value: `assertion-${++issued}` });
    }
    assert.equal(options.method, "POST");
    assert.equal(options.headers.authorization, `Bearer assertion-${issued}`);
    const base = "https://registry.npmjs.org/-/npm/v1/oidc/token/exchange/package/";
    assert.ok(url.startsWith(base));
    const segment = url.slice(base.length);
    assert.match(segment, /^@sivancola%2fdeepzora[-a-z0-9]*$/);
    assert.equal(decodeURIComponent(segment), packageNames[checked.length]);
    checked.push(url);
    return Response.json({ token: "short-lived-fixture" });
  });
  assert.equal(issued, 7);
  assert.equal(new Set(checked).size, 7);
});

test("missing OIDC, static credentials and invalid issuers fail before any request", async () => {
  let requests = 0;
  for (const env of [
    {}, { ...github, ACTIONS_ID_TOKEN_REQUEST_URL: "http://example.invalid" },
    ...["NPM_TOKEN", "NODE_AUTH_TOKEN", "NPM_ID_TOKEN"].map(key => ({ ...github, [key]: "fixture" })),
  ]) {
    await assert.rejects(verifyTrustedPublishers(env, () => { requests++; }));
  }
  assert.equal(requests, 0);
});

test("errors identify the affected package and never print credentials or registry responses", async () => {
  for (const code of [401, 403, 404, 500]) {
    let exchanges = 0;
    await assert.rejects(verifyTrustedPublishers(github, async (_url, opts) => {
      if (opts.method === "GET") return Response.json({ value: "private-assertion" });
      if (++exchanges === 3) return Response.json({ error: "private-response" }, { status: code });
      return Response.json({ token: "private-token" });
    }), error => error.message.includes(packageNames[2]) && error.message.includes(String(code)) &&
      !/private-|runner-fixture/.test(error.message));
    assert.equal(exchanges, 3);
  }
  await assert.rejects(verifyTrustedPublishers(github, async () => { throw new Error("private-response"); }),
    error => !error.message.includes("private-response"));
  await assert.rejects(verifyTrustedPublishers(github, async () => Response.json({})), /identity unavailable/);
  await assert.rejects(verifyTrustedPublishers(github, async () => Response.json({ value: "assertion" })), /empty response/);
});

test("candidate publication never defaults to a write without an explicit mode", () => {
  const result = spawnSync(process.execPath, ["npm/publish-candidate.mjs", ".", version, sha], {
    encoding: "utf8", cwd: new URL("..", import.meta.url),
  });
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /--preflight\|--publish/);
});
