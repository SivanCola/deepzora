import { readFileSync, writeFileSync } from "node:fs";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";
import { verifiedDesktopFiles } from "./desktop-release-files.mjs";

const stable = /^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/;

export function ownsStablePointer(version, operation, manifest) {
  if (!["publish", "recover"].includes(operation)) throw new Error("invalid publication operation");
  const current = manifest?.version;
  if (!stable.test(version) || typeof current !== "string" || !current.startsWith("v") || !stable.test(current.slice(1))) {
    throw new Error("missing or invalid Stable version");
  }
  const actual = current.slice(1).split(".").map(BigInt);
  const expected = version.split(".").map(BigInt);
  for (let index = 0; index < 3; index++) {
    if (actual[index] === expected[index]) continue;
    if (actual[index] > expected[index] && operation === "recover") return false;
    throw new Error(`Stable manifest serves ${current}, want v${version}`);
  }
  return true;
}

export function createPublicationLedger({ version, sourceSHA, operation, release, manifestBytes, publicBytes }) {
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

if (isReleaseEntrypoint(import.meta)) {
  const [version, sourceSHA, operation, release, manifest, pointer, output] = process.argv.slice(2);
  const ledger = createPublicationLedger({
    version, sourceSHA, operation, release: JSON.parse(readFileSync(release)),
    manifestBytes: readFileSync(manifest), publicBytes: readFileSync(pointer),
  });
  writeFileSync(output, `${JSON.stringify(ledger, null, 2)}\n`);
}
