import { createHash } from "node:crypto";
import {
  lstatSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  statSync,
  writeFileSync,
} from "node:fs";
import path from "node:path";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";
import { targets } from "./build-release-cli-candidate.mjs";
import { hasCLIDistribution } from "./desktop-release-files.mjs";
import { platforms as desktopPlatforms, verifyBundleContents } from "./desktop-release-artifacts.mjs";
import { windowsSigningMode } from "./release-windows-policy.mjs";
import { windowsInstallerOnly, verifyWindowsCompatibilityArchive } from "./windows-distribution.mjs";

const SHA_RE = /^[0-9a-f]{40}$/;
const VERSION_RE = /^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/;
const CANDIDATE_RE = /^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-[0-9a-f]{12}-[0-9a-f]{12}$/;
export { desktopPlatforms };
const acceptanceKinds = ["windows-amd64", "windows-arm64", "macos-universal-intel"];

export function artifactNamespace(purpose = "release") {
  if (!["release", "rehearsal"].includes(purpose)) throw new Error("invalid candidate purpose");
  return purpose === "rehearsal" ? "release-candidate-rehearsal" : "release-candidate";
}

function sha256(data) {
  return createHash("sha256").update(data).digest("hex");
}

function fileEntry(root, file) {
  const absolute = path.join(root, file);
  const stat = lstatSync(absolute);
  if (!stat.isFile() || stat.isSymbolicLink() || stat.size === 0) {
    throw new Error(`candidate contains an invalid file: ${file}`);
  }
  return { path: file.split(path.sep).join("/"), size: stat.size, sha256: sha256(readFileSync(absolute)) };
}

function walk(root, directory = root) {
  const files = [];
  for (const name of readdirSync(directory).sort()) {
    const absolute = path.join(directory, name);
    const stat = lstatSync(absolute);
    if (stat.isSymbolicLink()) throw new Error(`candidate contains a symlink: ${path.relative(root, absolute)}`);
    if (stat.isDirectory()) files.push(...walk(root, absolute));
    else files.push(fileEntry(root, path.relative(root, absolute)));
  }
  return files;
}

function requireIdentity(metadata) {
  const namespace = artifactNamespace(metadata.purpose);
  if (!VERSION_RE.test(metadata.version ?? "")) throw new Error("invalid candidate version");
  for (const key of ["sourceSHA", "buildControlSHA", "acceptanceControlSHA", "notesSourceSHA"]) {
    if (!SHA_RE.test(metadata[key] ?? "")) throw new Error(`invalid ${key}`);
  }
  if (!/^[0-9a-f]{64}$/.test(metadata.catalogSha256 ?? "")) throw new Error("invalid catalogSha256");
  if (!/^[0-9a-f]{64}$/.test(metadata.renderedNotesSha256 ?? "")) throw new Error("invalid renderedNotesSha256");
  if (!/^[1-9][0-9]*$/.test(String(metadata.runId ?? ""))) throw new Error("invalid runId");
  if (!/^[1-9][0-9]*$/.test(String(metadata.runAttempt ?? ""))) throw new Error("invalid runAttempt");
  if (!/^[1-9][0-9]*$/.test(String(metadata.payloadArtifactId ?? ""))) throw new Error("invalid payloadArtifactId");
  if (!/^[1-9][0-9]*$/.test(String(metadata.evidenceArtifactId ?? ""))) throw new Error("invalid evidenceArtifactId");
  if (metadata.payloadArtifactName !== `${namespace}-payload-${metadata.candidateId ?? candidateId(metadata.version, metadata.sourceSHA, metadata.catalogSha256)}`) {
    throw new Error("invalid payloadArtifactName");
  }
  if (metadata.evidenceArtifactName !== `${namespace}-evidence-${metadata.candidateId ?? candidateId(metadata.version, metadata.sourceSHA, metadata.catalogSha256)}`) {
    throw new Error("invalid evidenceArtifactName");
  }
  if (metadata.repository !== "SivanCola/deepzora") throw new Error("untrusted candidate repository");
  if (metadata.workflow !== ".github/workflows/release-candidate.yml") throw new Error("untrusted candidate workflow");
}

export function candidateId(version, sourceSHA, catalogSha256) {
  if (!VERSION_RE.test(version) || !SHA_RE.test(sourceSHA) || !/^[0-9a-f]{64}$/.test(catalogSha256)) {
    throw new Error("cannot derive candidate id from invalid identity");
  }
  return `v${version}-${sourceSHA.slice(0, 12)}-${catalogSha256.slice(0, 12)}`;
}

export function distributionFiles(version) {
  if (!hasCLIDistribution(version)) return [];
  return [
    "cli/SHA256SUMS", "cli/deepzora.rb", `npm/sivancola-deepzora-${version}.tgz`,
    ...targets.flatMap(target => [
      `cli/deepzora-${target.key}.${target.goos === "windows" ? "zip" : "tar.gz"}`,
      `npm/sivancola-deepzora-cli-${target.npm}-${version}.tgz`,
    ]),
  ];
}

function requirePayloadLayout(files, version) {
  const distributions = new Set(distributionFiles(version));
  const evidence = new Set([sealedNotesPath, ...acceptanceKinds.map(kind => `evidence/${kind}.json`)]);
  const identities = new Set(desktopPlatforms.map(platform => `desktop/${platform}/identity.json`));
  for (const { path: name } of files) {
    if (evidence.has(name) || identities.delete(name) || distributions.delete(name)) continue;
    const bundle = /^desktop\/([^/]+)\/files\/[^/]+$/.exec(name);
    if (!bundle || !desktopPlatforms.includes(bundle[1])) throw new Error(`unexpected candidate payload: ${name}`);
  }
  if (identities.size) throw new Error(`candidate is missing Desktop bundle: ${[...identities].join(", ")}`);
  if (distributions.size) throw new Error(`candidate is missing distribution files: ${[...distributions].join(", ")}`);
}

function desktopIdentity(payloadRoot, platform) {
  const identityPath = path.join(payloadRoot, "desktop", platform, "identity.json");
  const identity = JSON.parse(readFileSync(identityPath, "utf8"));
  if (identity.schema !== 1 || identity.platform !== platform) {
    throw new Error(`candidate has an invalid Desktop identity: ${platform}`);
  }
  return identity;
}

function requireDesktopIdentities(payloadRoot, files, metadata) {
  const expected = {
    sourceSHA: metadata.sourceSHA,
    controlSHA: metadata.buildControlSHA,
    tag: `desktop-v${metadata.version}`,
    version: `v${metadata.version}`,
    channel: "stable",
    signingFingerprint: metadata.desktopFingerprint,
    prefix: metadata.desktopPrefix,
  };
  for (const platform of desktopPlatforms) {
    const prefix = `desktop/${platform}/files/`;
    const artifacts = files.filter(file => file.path.startsWith(prefix))
      .map(file => ({ name: file.path.slice(prefix.length), size: file.size, sha256: file.sha256 }));
    verifyBundleContents(desktopIdentity(payloadRoot, platform), artifacts, platform, expected, metadata.runAttempt);
  }
}

function requireAcceptanceSet(receipts) {
  if (!Array.isArray(receipts) || receipts.length !== acceptanceKinds.length) throw new Error("incomplete candidate acceptance set");
  for (const kind of acceptanceKinds) {
    if (!receipts.some(item => item.kind === kind && item.evidencePath === `evidence/${kind}.json` && item.status === "passed")) {
      throw new Error(`candidate is missing acceptance evidence: ${kind}`);
    }
  }
}

function requireAcceptanceReceipt(payloadRoot, files, metadata, item) {
  const evidence = files.find(file => file.path === item.evidencePath);
  if (item.status !== "passed" || !evidence) {
    throw new Error(`candidate acceptance evidence is missing: ${item.kind}`);
  }
  const receipt = JSON.parse(readFileSync(path.join(payloadRoot, item.evidencePath), "utf8"));
  if (![1, 2, 3].includes(receipt.schema) || receipt.kind !== item.kind || receipt.status !== "passed"
      || receipt.version !== `v${metadata.version}` || !/^[0-9a-f]{64}$/.test(receipt.sha256 ?? "")) {
    throw new Error(`candidate acceptance receipt is invalid: ${item.kind}`);
  }
  const platform = item.kind === "macos-universal-intel" ? "darwin-universal" : item.kind;
  const identity = desktopIdentity(payloadRoot, platform);
  const artifact = identity.files.find(file => file.sha256 === receipt.sha256);
  if (!artifact) throw new Error(`candidate acceptance receipt does not name a sealed file: ${item.kind}`);
  const windows = platform.startsWith("windows-");
  if (windows && windowsInstallerOnly(metadata.version)) {
    if (receipt.schema !== 3 || !artifact.name.endsWith("-Setup.exe")
        || receipt.compatibilityStatus !== "passed" || !/^[0-9a-f]{64}$/.test(receipt.compatibilitySha256 ?? "")) {
      throw new Error(`installer-only Windows acceptance requires a verified compatibility notice: ${item.kind}`);
    }
    const upgrade = receipt.legacyUpgrade;
    if (upgrade?.sourceVersion !== "v0.0.7" || upgrade.targetVersion !== receipt.version
        || upgrade.targetSHA256 !== receipt.sha256 || upgrade.installed !== "passed" || upgrade.portable !== "passed"
        || upgrade.architecture !== platform.slice("windows-".length)) {
      throw new Error(`legacy Windows automatic handoff did not qualify this installer: ${item.kind}`);
    }
    const compatibility = identity.files.find(file => file.sha256 === receipt.compatibilitySha256 && file.name.endsWith("-Portable.zip"));
    if (!compatibility) throw new Error(`candidate compatibility acceptance does not name a sealed archive: ${item.kind}`);
    verifyWindowsCompatibilityArchive(readFileSync(path.join(payloadRoot, "desktop", platform, "files", compatibility.name)),
      metadata.version, platform.slice("windows-".length));
    return { ...item, evidenceSha256: evidence.sha256, artifactSha256: receipt.sha256, compatibilityArtifactSha256: receipt.compatibilitySha256, legacyUpgradeFrom: upgrade.sourceVersion };
  }
  if (receipt.schema === 3) throw new Error("installer-only acceptance is invalid for this release");
  if (windows && windowsSigningMode(metadata.version, "stable") === "certum" && receipt.schema !== 2) {
    throw new Error(`signed Windows acceptance must cover installer and portable archive: ${item.kind}`);
  }
  if (receipt.schema === 2) {
    if (!windows || !artifact.name.endsWith("-Setup.exe") || receipt.portableStatus !== "passed"
        || !/^[0-9a-f]{64}$/.test(receipt.portableSha256 ?? "")) {
      throw new Error(`candidate Windows package acceptance receipt is invalid: ${item.kind}`);
    }
    const portable = identity.files.find(file => file.sha256 === receipt.portableSha256 && file.name.endsWith("-Portable.zip"));
    if (!portable) throw new Error(`candidate portable acceptance receipt does not name a sealed portable archive: ${item.kind}`);
    return { ...item, evidenceSha256: evidence.sha256, artifactSha256: receipt.sha256, portableArtifactSha256: receipt.portableSha256 };
  }
  return { ...item, evidenceSha256: evidence.sha256, artifactSha256: receipt.sha256 };
}

// The notes are rendered once, at seal, because rendering reads GitHub: a later
// render can differ (a renamed author, a newly linked fix) or fail outright.
export const sealedNotesPath = "evidence/release-notes.md";

function requireSealedNotes(files, renderedSha256) {
  const notes = files.find(file => file.path === sealedNotesPath);
  if (!notes) throw new Error(`candidate is missing sealed release notes: ${sealedNotesPath}`);
  if (notes.sha256 !== renderedSha256) throw new Error("sealed release notes do not match renderedSha256");
}

export function sealCandidate(payloadRoot, metadata) {
  requireIdentity(metadata);
  const files = walk(payloadRoot);
  requirePayloadLayout(files, metadata.version);
  requireDesktopIdentities(payloadRoot, files, metadata);
  const id = candidateId(metadata.version, metadata.sourceSHA, metadata.catalogSha256);
  const created = new Date(metadata.createdAt);
  const expires = new Date(metadata.expiresAt);
  if (!Number.isFinite(created.valueOf()) || !Number.isFinite(expires.valueOf()) || expires <= created) {
    throw new Error("invalid candidate validity window");
  }
  requireAcceptanceSet(metadata.acceptance);
  const acceptance = metadata.acceptance.map(item => requireAcceptanceReceipt(payloadRoot, files, metadata, item));
  requireSealedNotes(files, metadata.renderedNotesSha256);
  return {
    schema: 1,
    purpose: metadata.purpose ?? "release",
    candidateId: id,
    policyVersion: 1,
    version: metadata.version,
    sourceSHA: metadata.sourceSHA,
    control: { buildSHA: metadata.buildControlSHA, acceptanceSHA: metadata.acceptanceControlSHA },
    notes: {
      sourceSHA: metadata.notesSourceSHA,
      catalogSha256: metadata.catalogSha256,
      renderedSha256: metadata.renderedNotesSha256,
      renderedPath: sealedNotesPath,
    },
    source: {
      repository: metadata.repository,
      workflow: metadata.workflow,
      runId: String(metadata.runId),
      runAttempt: String(metadata.runAttempt),
      desktopPrefix: metadata.desktopPrefix,
      payloadArtifactId: String(metadata.payloadArtifactId),
      payloadArtifactName: metadata.payloadArtifactName,
      evidenceArtifactId: String(metadata.evidenceArtifactId),
      evidenceArtifactName: metadata.evidenceArtifactName,
    },
    signing: { desktopFingerprint: metadata.desktopFingerprint, windowsAuthenticode: windowsSigningMode(metadata.version, "stable") },
    acceptance,
    validity: { createdAt: created.toISOString(), expiresAt: expires.toISOString(), revoked: false },
    files,
  };
}

export function verifyCandidate(payloadRoot, record, now = new Date(), purpose = "release") {
  artifactNamespace(purpose);
  if ((record.purpose ?? "release") !== purpose) throw new Error("candidate purpose mismatch; rehearsal cannot be published");
  if (record.schema !== 1 || record.policyVersion !== 1) throw new Error("unsupported candidate schema");
  if ((record.signing?.windowsAuthenticode ?? "certum") !== windowsSigningMode(record.version, "stable")) {
    throw new Error("candidate Windows Authenticode mode mismatch");
  }
  requireIdentity({
    purpose: record.purpose,
    version: record.version,
    sourceSHA: record.sourceSHA,
    buildControlSHA: record.control?.buildSHA,
    acceptanceControlSHA: record.control?.acceptanceSHA,
    notesSourceSHA: record.notes?.sourceSHA,
    catalogSha256: record.notes?.catalogSha256,
    renderedNotesSha256: record.notes?.renderedSha256,
    repository: record.source?.repository,
    workflow: record.source?.workflow,
    runId: record.source?.runId,
    runAttempt: record.source?.runAttempt,
    payloadArtifactId: record.source?.payloadArtifactId,
    payloadArtifactName: record.source?.payloadArtifactName,
    evidenceArtifactId: record.source?.evidenceArtifactId,
    evidenceArtifactName: record.source?.evidenceArtifactName,
    candidateId: record.candidateId,
  });
  if (!CANDIDATE_RE.test(record.candidateId) || record.candidateId !== candidateId(record.version, record.sourceSHA, record.notes.catalogSha256)) {
    throw new Error("candidate id does not match its immutable inputs");
  }
  if (record.validity?.revoked !== false) throw new Error("candidate is revoked");
  if (new Date(record.validity?.expiresAt).valueOf() <= now.valueOf()) throw new Error("candidate has expired");
  const actual = walk(payloadRoot);
  requirePayloadLayout(actual, record.version);
  if (JSON.stringify(actual) !== JSON.stringify(record.files)) throw new Error("candidate payload digest mismatch");
  if (record.notes.renderedPath !== undefined) {
    if (record.notes.renderedPath !== sealedNotesPath) throw new Error("invalid sealed release notes path");
    requireSealedNotes(actual, record.notes.renderedSha256);
  }
  requireDesktopIdentities(payloadRoot, actual, {
    runAttempt: record.source.runAttempt,
    version: record.version,
    sourceSHA: record.sourceSHA,
    buildControlSHA: record.control.buildSHA,
    desktopFingerprint: record.signing.desktopFingerprint,
    desktopPrefix: record.source.desktopPrefix,
  });
  requireAcceptanceSet(record.acceptance);
  for (const item of record.acceptance) {
    const evidence = actual.find(file => file.path === item.evidencePath);
    if (!evidence || evidence.sha256 !== item.evidenceSha256) throw new Error(`candidate acceptance receipt mismatch: ${item.kind}`);
    const validated = requireAcceptanceReceipt(payloadRoot, actual, {
      version: record.version,
    }, item);
    if (validated.artifactSha256 !== item.artifactSha256) {
      throw new Error(`candidate acceptance artifact mismatch: ${item.kind}`);
    }
    if (validated.legacyUpgradeFrom !== item.legacyUpgradeFrom) {
      throw new Error(`candidate legacy upgrade source mismatch: ${item.kind}`);
    }
    if (validated.compatibilityArtifactSha256 !== item.compatibilityArtifactSha256) {
      throw new Error(`candidate compatibility acceptance artifact mismatch: ${item.kind}`);
    }
    if (validated.portableArtifactSha256 !== item.portableArtifactSha256) {
      throw new Error(`candidate portable acceptance artifact mismatch: ${item.kind}`);
    }
  }
  return record;
}

function parseMetadata(env) {
  const acceptance = JSON.parse(env.RELEASE_ACCEPTANCE_JSON ?? "[]");
  return {
    purpose: env.RELEASE_CANDIDATE_PURPOSE ?? "release",
    version: env.RELEASE_VERSION,
    sourceSHA: env.RELEASE_SOURCE_SHA,
    buildControlSHA: env.RELEASE_BUILD_CONTROL_SHA,
    acceptanceControlSHA: env.RELEASE_ACCEPTANCE_CONTROL_SHA,
    notesSourceSHA: env.RELEASE_NOTES_SOURCE_SHA,
    catalogSha256: env.RELEASE_CATALOG_SHA256,
    renderedNotesSha256: env.RELEASE_RENDERED_NOTES_SHA256,
    repository: env.GITHUB_REPOSITORY,
    workflow: env.RELEASE_WORKFLOW,
    runId: env.GITHUB_RUN_ID,
    runAttempt: env.GITHUB_RUN_ATTEMPT,
    payloadArtifactId: env.RELEASE_PAYLOAD_ARTIFACT_ID,
    payloadArtifactName: env.RELEASE_PAYLOAD_ARTIFACT_NAME,
    evidenceArtifactId: env.RELEASE_EVIDENCE_ARTIFACT_ID,
    evidenceArtifactName: env.RELEASE_EVIDENCE_ARTIFACT_NAME,
    desktopPrefix: env.RELEASE_DESKTOP_PREFIX,
    desktopFingerprint: env.RELEASE_DESKTOP_FINGERPRINT,
    createdAt: env.RELEASE_CREATED_AT,
    expiresAt: env.RELEASE_EXPIRES_AT,
    acceptance,
  };
}

if (isReleaseEntrypoint(import.meta)) {
  const [command, payload, recordPath, catalogSha256] = process.argv.slice(2);
  if (command === "seal") {
    mkdirSync(path.dirname(recordPath), { recursive: true });
    writeFileSync(recordPath, `${JSON.stringify(sealCandidate(payload, parseMetadata(process.env)), null, 2)}\n`);
  } else if (command === "verify" || command === "verify-rehearsal") {
    verifyCandidate(payload, JSON.parse(readFileSync(recordPath, "utf8")), new Date(), command === "verify-rehearsal" ? "rehearsal" : "release");
    process.stdout.write(`${JSON.stringify(JSON.parse(readFileSync(recordPath, "utf8")))}\n`);
  } else if (command === "id") {
    process.stdout.write(`${candidateId(payload, recordPath, catalogSha256)}\n`);
  } else {
    throw new Error("usage: release-candidate.mjs seal|verify|verify-rehearsal PAYLOAD RECORD | id VERSION SOURCE_SHA CATALOG_SHA256");
  }
}
