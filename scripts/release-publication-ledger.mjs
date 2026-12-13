import { readFileSync, writeFileSync } from "node:fs";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";
import { verifiedDesktopFiles } from "./desktop-release-files.mjs";

const VERSION_RE = /^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/;
const SHA_RE = /^[0-9a-f]{40}$/;

export const npmPackageNames = [
  "@sivancola/deepzora",
  "@sivancola/deepzora-cli-darwin-arm64",
  "@sivancola/deepzora-cli-darwin-x64",
  "@sivancola/deepzora-cli-linux-arm64",
  "@sivancola/deepzora-cli-linux-x64",
  "@sivancola/deepzora-cli-win32-arm64",
  "@sivancola/deepzora-cli-win32-x64",
];

function compareStable(a, b) {
  if (!VERSION_RE.test(a) || !VERSION_RE.test(b)) throw new Error("invalid stable version in publication observation");
  const aa = a.split(".").map(BigInt);
  const bb = b.split(".").map(BigInt);
  for (let index = 0; index < aa.length; index += 1) {
    if (aa[index] !== bb[index]) return aa[index] > bb[index] ? 1 : -1;
  }
  return 0;
}

export function ownsStablePointer(version, operation, manifest) {
  if (!["publish", "recover"].includes(operation)) throw new Error("invalid publication operation");
  const current = manifest?.version;
  if (typeof current !== "string" || !current.startsWith("v")) throw new Error("missing or invalid Stable manifest version");
  const comparison = compareStable(current.slice(1), version);
  if (comparison === 0) return true;
  if (comparison > 0 && operation === "recover") return false;
  throw new Error(`Stable manifest serves ${current}, want v${version}`);
}

export function createDesktopLedger({ version, sourceSHA, operation, release, manifestBytes, publicBytes }) {
  if (!/^[0-9a-f]{40}$/.test(sourceSHA)) throw new Error("invalid publication ledger source SHA");
  const publicManifest = JSON.parse(publicBytes);
  const current = ownsStablePointer(version, operation, publicManifest);
  const files = verifiedDesktopFiles(version, release, manifestBytes);
  if (current && !manifestBytes.equals(publicBytes)) throw new Error("public updater bytes differ from the Desktop release");
  const surfaces = {
    tags: {
      state: "identity-verified",
      items: [`desktop-v${version}`, `v${version}`].map(name => ({ name, sha: sourceSHA })),
    },
    desktop: {
      state: "identity-verified",
      assets: files.map(({ name, size, sha256 }) => ({ name, size, digest: `sha256:${sha256}`, state: "identity-verified" })),
    },
  };
  if (current) surfaces.stableManifest = { state: "public-entry-updated", version: publicManifest.version };
  return { schema: 1, version, sourceSHA, operation, observedAt: new Date().toISOString(), surfaces };
}

function requireIdentity(version, sourceSHA, operation) {
  if (!VERSION_RE.test(version)) throw new Error("invalid publication ledger version");
  if (!SHA_RE.test(sourceSHA)) throw new Error("invalid publication ledger source SHA");
  if (!["publish", "recover"].includes(operation)) throw new Error("invalid publication operation");
}

function releaseAssets(release, surface) {
  if (release?.isDraft !== false || release?.isPrerelease !== false || !Array.isArray(release.assets)) {
    throw new Error(`${surface} release is not a public final release`);
  }
  return release.assets.map(asset => ({
    name: asset.name,
    size: asset.size,
    digest: asset.digest || null,
    state: "identity-verified",
  })).sort((a, b) => a.name.localeCompare(b.name));
}

export function createCoreLedger({ version, sourceSHA, operation, cliRelease, desktopLedger, npmPackages, observedAt = new Date().toISOString() }) {
  requireIdentity(version, sourceSHA, operation);
  if (desktopLedger.version !== version || desktopLedger.sourceSHA !== sourceSHA || desktopLedger.operation !== operation ||
      desktopLedger.surfaces?.desktop?.state !== "identity-verified") {
    throw new Error("desktop ledger does not describe the same candidate");
  }
  if (!Array.isArray(npmPackages) || npmPackages.length !== npmPackageNames.length) {
    throw new Error("publication ledger requires all npm packages");
  }
  const packages = npmPackages.map(item => {
    if (!npmPackageNames.includes(item.name) || item.version !== version || !item.integrity) {
      throw new Error(`invalid npm publication observation: ${item.name ?? "<unknown>"}`);
    }
    if (item.deepzoraCandidateSha !== sourceSHA || (item.gitHead && item.gitHead !== sourceSHA)) {
      throw new Error(`npm package does not match the candidate: ${item.name}`);
    }
    if (item.distTag !== undefined || item.distTagVersion !== undefined) throw new Error(`retired npm dist-tag observation: ${item.name}`);
    const observed = item.latest;
    const pointerComparison = compareStable(observed, version);
    if (pointerComparison < 0 || (operation === "publish" && pointerComparison !== 0)) {
      throw new Error(`npm latest is inconsistent for ${item.name}: ${observed}`);
    }
    return {
      name: item.name,
      version: item.version,
      integrity: item.integrity,
      latest: observed,
      state: "identity-verified",
      pointerState: pointerComparison === 0 ? "public-entry-updated" : "newer-entry-preserved",
    };
  }).sort((a, b) => a.name.localeCompare(b.name));
  if (new Set(packages.map(item => item.name)).size !== npmPackageNames.length) {
    throw new Error("publication ledger contains duplicate npm packages");
  }
  for (const name of npmPackageNames) {
    if (!packages.some(item => item.name === name)) throw new Error(`publication ledger is missing npm package: ${name}`);
  }
  return {
    schema: 1,
    version,
    sourceSHA,
    operation,
    observedAt,
    surfaces: {
      ...desktopLedger.surfaces,
      tags: {
        state: "identity-verified",
        items: [`v${version}`, `npm-v${version}`, `desktop-v${version}`].map(name => ({ name, sha: sourceSHA })),
      },
      cli: { state: "identity-verified", assets: releaseAssets(cliRelease, "CLI") },
      npm: { state: "identity-verified", packages },
    },
  };
}

function read(file) {
  return JSON.parse(readFileSync(file, "utf8"));
}

if (isReleaseEntrypoint(import.meta)) {
  const [command, ...args] = process.argv.slice(2);
  if (command === "desktop" && args.length === 7) {
    const [version, sourceSHA, operation, release, manifest, pointer, output] = args;
    const ledger = createDesktopLedger({
      version, sourceSHA, operation, release: read(release),
      manifestBytes: readFileSync(manifest), publicBytes: readFileSync(pointer),
    });
    writeFileSync(output, `${JSON.stringify(ledger, null, 2)}\n`);
  } else if (command === "core" && args.length === 7) {
    const [version, sourceSHA, operation, cliPath, desktopPath, npmPath, output] = args;
    const ledger = createCoreLedger({
      version, sourceSHA, operation, cliRelease: read(cliPath),
      desktopLedger: read(desktopPath), npmPackages: read(npmPath),
    });
    writeFileSync(output, `${JSON.stringify(ledger, null, 2)}\n`);
  } else {
    throw new Error("expected desktop or core ledger inputs");
  }
}
