#!/usr/bin/env node

import { readFile, writeFile } from "node:fs/promises";
import { resolve } from "node:path";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";
import { hasLegacyDistributions, repository } from "./desktop-release-files.mjs";
import { loadCatalog, releaseForVersion } from "./release-notes.mjs";

function invariant(condition, message) {
  if (!condition) throw new Error(message);
}

function parseArgs(argv) {
  const [command = "validate", ...rest] = argv;
  const values = { command };
  for (let index = 0; index < rest.length; index += 1) {
    const arg = rest[index];
    if (!arg.startsWith("--")) throw new Error(`unexpected argument ${arg}`);
    values[arg.slice(2)] = rest[++index];
  }
  return values;
}

function releaseURL(version) {
  const tag = hasLegacyDistributions(version) ? `v${version}` : `desktop-v${version}`;
  return `https://github.com/${repository}/releases/tag/${tag}/`;
}

export function validateReleaseEvent(event, release) {
  invariant(event && typeof event === "object" && !Array.isArray(event), "release event must be an object");
  invariant(event.schemaVersion === 1, "release event schemaVersion must be 1");
  invariant(event.releaseId === release.version, "release event releaseId does not match reviewed notes");
  invariant(
    event.channel === "stable",
    "release event channel does not match reviewed notes",
  );
  invariant(/^[0-9a-f]{40}$/.test(event.candidateSha), "release event candidateSha must be a full commit SHA");
  if (release.candidateSha) {
    invariant(event.candidateSha === release.candidateSha, "release event candidateSha does not match reviewed notes");
  }
  invariant(/^\d{4}-\d{2}-\d{2}T/.test(event.publishedAt), "release event publishedAt must be an ISO timestamp");
  invariant(event.releaseNotesUrl === releaseURL(release.version), "release event URL is invalid");
  invariant(event.builds && typeof event.builds === "object", "release event builds are required");
  const surfaces = hasLegacyDistributions(release.version) ? ["cli", "desktop", "npm"] : ["desktop"];
  invariant(Object.keys(event.builds).length === surfaces.length, "release event build set does not match reviewed notes");
  for (const surface of surfaces) {
    invariant(typeof event.builds[surface] === "string" && event.builds[surface] && event.builds[surface] === release.builds?.[surface],
      `release event builds.${surface} does not match reviewed notes`);
  }
  return event;
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  invariant(args.version, "--version is required");
  const catalog = await loadCatalog(args.catalog ? resolve(args.catalog) : undefined);
  const release = releaseForVersion(catalog, args.version);

  if (args.command === "generate") {
    invariant(args.sha, "generate requires --sha");
    invariant(args.output, "generate requires --output");
    const event = validateReleaseEvent({
      schemaVersion: 1,
      releaseId: release.version,
      channel: "stable",
      candidateSha: args.sha,
      publishedAt: args["published-at"] || new Date().toISOString(),
      releaseNotesUrl: releaseURL(release.version),
      builds: release.builds,
    }, release);
    await writeFile(resolve(args.output), `${JSON.stringify(event, null, 2)}\n`);
    return;
  }

  invariant(args.command === "validate", `unknown command ${args.command}`);
  invariant(args.input, "validate requires --input");
  const event = JSON.parse(await readFile(resolve(args.input), "utf8"));
  validateReleaseEvent(event, release);
}

if (isReleaseEntrypoint(import.meta)) {
  main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
