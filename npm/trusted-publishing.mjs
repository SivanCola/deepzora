import { readFileSync } from "node:fs";

// The reviewed wrapper, never the submitted tarballs, defines the publish set.
const manifest = JSON.parse(readFileSync(new URL("./deepzora/package.json", import.meta.url), "utf8"));
export const packageNames = Object.freeze([manifest.name, ...Object.keys(manifest.optionalDependencies)]);

export function checkPackages(packages, version, sha) {
  if (!/^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(version) ||
      !/^[a-f0-9]{40}$/.test(sha) || ["0.0.11", "0.0.12"].includes(version)) {
    throw new Error("invalid npm release identity");
  }
  const expected = new Set(packageNames);
  for (const { manifest: pkg } of packages) {
    if (!expected.delete(pkg.name)) throw new Error("unexpected or duplicate npm package");
    if (pkg.version !== version || pkg.gitHead !== sha || pkg.deepzoraCandidateSha !== sha) {
      throw new Error(`npm candidate identity mismatch for ${pkg.name}`);
    }
    if (pkg.repository?.url !== manifest.repository.url || pkg.publishConfig) {
      throw new Error(`unexpected npm publication target for ${pkg.name}`);
    }
    if (pkg.name === manifest.name) {
      const deps = pkg.optionalDependencies ?? {};
      if (Object.keys(deps).length !== packageNames.length - 1 ||
          packageNames.slice(1).some(name => deps[name] !== version)) {
        throw new Error("npm wrapper does not reference every platform at this version");
      }
    }
  }
  if (expected.size) throw new Error(`missing npm packages: ${[...expected].join(", ")}`);
}

// npm whoami uses a user credential. A public metadata read or a publish dry run
// can also succeed with no trusted publisher. Check each package's OIDC exchange
// before creating any Git tags, discard the results and let npm get fresh tokens
// for publish and dist-tag. The exchange cannot prove both write permissions.
export async function verifyTrustedPublishers(env = process.env, request = fetch) {
  if (env.NPM_TOKEN || env.NODE_AUTH_TOKEN || env.NPM_ID_TOKEN) {
    throw new Error("npm publication must use GitHub Actions OIDC without static credentials");
  }
  if (!env.ACTIONS_ID_TOKEN_REQUEST_URL || !env.ACTIONS_ID_TOKEN_REQUEST_TOKEN) {
    throw new Error("GitHub OIDC unavailable: grant id-token: write on the protected publishing job");
  }
  const url = new URL(env.ACTIONS_ID_TOKEN_REQUEST_URL);
  if (url.protocol !== "https:") throw new Error("GitHub OIDC requires HTTPS");
  url.searchParams.set("audience", "npm:registry.npmjs.org");

  // Do not log URLs, response bodies, tokens, or errors from the HTTP client.
  async function exchange(endpoint, method, bearer, label) {
    try {
      const response = await request(endpoint, {
        method, redirect: "error", signal: AbortSignal.timeout(15_000),
        headers: { authorization: `Bearer ${bearer}`, accept: "application/json" },
      });
      if (!response.ok) return { status: response.status };
      return { data: await response.json() };
    } catch {
      throw new Error(`${label} failed: check connectivity and GitHub OIDC configuration`);
    }
  }
  for (const name of packageNames) {
    const identity = await exchange(url, "GET", env.ACTIONS_ID_TOKEN_REQUEST_TOKEN, "GitHub identity request");
    if (!identity.data?.value) throw new Error(`GitHub OIDC identity unavailable (${identity.status ?? "empty response"})`);
    const endpoint = `https://registry.npmjs.org/-/npm/v1/oidc/token/exchange/package/${name.replaceAll("/", "%2f")}`;
    const result = await exchange(endpoint, "POST", identity.data.value, `npm OIDC for ${name}`);
    if (!result.data?.token) {
      throw new Error(`npm OIDC refused ${name} (${result.status ?? "empty response"}). Check release-promote.yml, environment release and publisher expiry in npm settings.`);
    }
  }
}
