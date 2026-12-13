import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { desktopAssets, desktopName } from "./desktop-downloads.mjs";
import { pack } from "./desktop-release-artifacts.mjs";
import { windowsSigningMode } from "./release-windows-policy.mjs";
import { windowsInstallerOnly, windowsCompatibilityArchive } from "./windows-distribution.mjs";
const compatibility = (version, platform) => windowsCompatibilityArchive(version, platform.slice("windows-".length));
import {
  artifactNamespace,
  candidateId,
  desktopPlatforms,
  distributionFiles,
  sealCandidate,
  sealedNotesPath,
  verifyCandidate,
} from "./release-candidate.mjs";

function fixture(t, version = "1.2.3") {
  const root = mkdtempSync(path.join(tmpdir(), "deepzora-candidate-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  mkdirSync(path.join(root, "desktop"));
  for (const file of distributionFiles(version)) {
    mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    writeFileSync(path.join(root, file), file);
  }
  for (const platform of desktopPlatforms) {
    const source = path.join(root, "staging");
    mkdirSync(source);
    for (const spec of desktopAssets.filter(item => item.platform === platform)) {
      const name = desktopName(version, spec);
      const content = name.endsWith("-Setup.exe") ? `${platform}:installer`
        : name.endsWith("-Portable.zip") ? (windowsInstallerOnly(version) ? compatibility(version, platform) : `${platform}:portable`)
        : platform;
      writeFileSync(path.join(source, name), content);
      writeFileSync(path.join(source, `${name}.minisig`), `signature: ${name}`);
    }
    pack(source, path.join(root, "desktop", platform), platform, {
      sourceSHA: "a".repeat(40), controlSHA: "b".repeat(40),
      tag: `desktop-v${version}`, version: `v${version}`, channel: "stable",
      signingFingerprint: "v1:fingerprint", prefix: "desktop-123-1-preflight",
    });
    rmSync(source, { recursive: true });
  }
  const evidence = path.join(root, "evidence");
  mkdirSync(evidence);
  for (const kind of ["windows-amd64", "windows-arm64", "macos-universal-intel"]) {
    const platform = kind === "macos-universal-intel" ? "darwin-universal" : kind;
    const windows = platform.startsWith("windows-");
    const signed = windows && windowsSigningMode(version, 'stable') === 'certum';
    writeFileSync(path.join(evidence, `${kind}.json`), JSON.stringify({
      schema: signed ? (windowsInstallerOnly(version) ? 3 : 2) : 1,
      kind,
      status: "passed",
      version: `v${version}`,
      sha256: createHash("sha256").update(windows ? `${platform}:installer` : platform).digest("hex"),
      ...(signed ? (windowsInstallerOnly(version)
        ? { compatibilityStatus: 'passed', compatibilitySha256: createHash('sha256').update(compatibility(version, platform)).digest('hex'),
          legacyUpgrade: { sourceVersion: 'v0.0.7', targetVersion: `v${version}`, targetSHA256: createHash('sha256').update(`${platform}:installer`).digest('hex'), architecture: platform.slice('windows-'.length), installed: 'passed', portable: 'passed' } }
        : { portableStatus: 'passed', portableSha256: createHash('sha256').update(`${platform}:portable`).digest('hex') }) : {}),
    }));
  }
  writeFileSync(path.join(evidence, "release-notes.md"), sealedNotes);
  return root;
}

const sealedNotes = "notes by @alice\n";

const metadata = {
  version: "1.2.3", sourceSHA: "a".repeat(40), buildControlSHA: "b".repeat(40),
  acceptanceControlSHA: "c".repeat(40), notesSourceSHA: "a".repeat(40),
  catalogSha256: "d".repeat(64), renderedNotesSha256: createHash("sha256").update("notes by @alice\n").digest("hex"),
  repository: "SivanCola/deepzora", workflow: ".github/workflows/release-candidate.yml",
  runId: "123", runAttempt: "1", desktopPrefix: "desktop-123-1-preflight",
  payloadArtifactId: "456", payloadArtifactName: `release-candidate-payload-${candidateId("1.2.3", "a".repeat(40), "d".repeat(64))}`,
  evidenceArtifactId: "457", evidenceArtifactName: `release-candidate-evidence-${candidateId("1.2.3", "a".repeat(40), "d".repeat(64))}`,
  desktopFingerprint: "v1:fingerprint", createdAt: "2026-01-01T00:00:00.000Z",
  expiresAt: "2026-02-01T00:00:00.000Z",
  acceptance: ["windows-amd64", "windows-arm64", "macos-universal-intel"].map(kind => ({ kind, status: "passed", evidencePath: `evidence/${kind}.json` })),
};

test("seals and verifies a complete immutable candidate", t => {
  const root = fixture(t);
  const record = sealCandidate(root, metadata);
  assert.equal(record.candidateId, candidateId("1.2.3", "a".repeat(40), "d".repeat(64)));
  assert.doesNotThrow(() => verifyCandidate(root, record, new Date("2026-01-02T00:00:00Z")));
});

test("sealing requires the complete CLI, Homebrew and versioned npm matrix", t => {
  assert.equal(distributionFiles("0.0.13").length, 15);
  assert.deepEqual(distributionFiles("0.0.12"), []);
  assert.deepEqual(distributionFiles("0.0.11"), []);
  for (const file of ["cli/SHA256SUMS", "cli/deepzora.rb", "cli/deepzora-linux-arm64.tar.gz",
    "npm/sivancola-deepzora-1.2.3.tgz", "npm/sivancola-deepzora-cli-win32-x64-1.2.3.tgz"]) {
    const root = fixture(t);
    rmSync(path.join(root, file));
    assert.throws(() => sealCandidate(root, metadata), /missing distribution files/);
  }
});

test("sealing rejects unapproved files on all surfaces", t => {
  for (const group of ["npm", "cli", "desktop/unknown"]) {
    const root = fixture(t);
    mkdirSync(path.join(root, group), { recursive: true });
    writeFileSync(path.join(root, group, "extra"), "unapproved");
    assert.throws(() => sealCandidate(root, metadata), /unexpected candidate payload/);
  }
});

test("sealing requires exactly the three native acceptance receipts", t => {
  const root = fixture(t);
  const [x64, arm] = metadata.acceptance;
  for (const acceptance of [[], [x64, arm, arm], [...metadata.acceptance, x64]]) {
    assert.throws(() => sealCandidate(root, { ...metadata, acceptance }), /acceptance/);
  }
});

test("only the signed Desktop matrix can reach approval", t => {
  for (const change of ["missing signature", "extra archive", "unapproved evidence", "corrupt installer"]) {
    const root = fixture(t);
    const files = path.join(root, "desktop/windows-amd64/files");
    const installer = path.join(files, "Deepzora-1.2.3-Windows-x64-Setup.exe");
    if (change === "missing signature") rmSync(`${installer}.minisig`);
    if (change === "extra archive") writeFileSync(path.join(files, "deepzora-windows-amd64.zip"), "standalone");
    if (change === "unapproved evidence") writeFileSync(path.join(root, "evidence/package.tgz"), "extra");
    if (change === "corrupt installer") writeFileSync(installer, "bad");
    assert.throws(() => sealCandidate(root, metadata), /artifact digest mismatch|unexpected candidate payload/);
  }
});

test('the unsigned exception is exact-version and channel scoped', () => {
  for (const version of ['v0.0.1', '0.0.2', '0.0.3', '0.0.4', '0.0.5', '0.0.6']) assert.equal(windowsSigningMode(version, 'stable'), 'unsigned');
  for (const version of ['0.0.7', '1.0.0', '0.0.1-preview.1', '0.0.2-preview.1', '0.0.3-preview.1', '0.0.4-preview.1', '0.0.5-preview.1', '0.0.6-preview.1']) assert.equal(windowsSigningMode(version, 'stable'), 'certum');
  for (const version of ['0.0.1', '0.0.2', '0.0.3', '0.0.4', '0.0.5', '0.0.6']) assert.equal(windowsSigningMode(version, 'prerelease'), 'certum');
  assert.throws(() => windowsSigningMode('latest', 'stable'), /invalid Windows release version/);
});

test('unsigned v0.0.1 candidates must declare the actual Windows mode', t => {
  const root = fixture(t, '0.0.1');
  const id = candidateId('0.0.1', metadata.sourceSHA, metadata.catalogSha256);
  const first = { ...metadata, version: '0.0.1', payloadArtifactName: `release-candidate-payload-${id}`, evidenceArtifactName: `release-candidate-evidence-${id}` };
  const record = sealCandidate(root, first);
  assert.equal(record.signing.windowsAuthenticode, 'unsigned');
  assert.doesNotThrow(() => verifyCandidate(root, record, new Date('2026-01-02T00:00:00Z')));
  assert.throws(() => verifyCandidate(root, { ...record, signing: { ...record.signing, windowsAuthenticode: 'certum' } }), /Authenticode mode mismatch/);
  const file = path.join(root, 'desktop/windows-amd64/identity.json');
  const identity = JSON.parse(readFileSync(file, 'utf8'));
  delete identity.windowsAuthenticode;
  writeFileSync(file, JSON.stringify(identity));
  assert.throws(() => sealCandidate(root, first), /Authenticode mode does not match/);
});

test("the rendered notes are sealed into the payload and bound to their hash", t => {
  const root = fixture(t);
  const record = sealCandidate(root, metadata);
  assert.equal(record.notes.renderedPath, sealedNotesPath);
  assert.equal(readFileSync(path.join(root, record.notes.renderedPath), "utf8"), sealedNotes);
  assert.throws(() => sealCandidate(root, { ...metadata, renderedNotesSha256: "e".repeat(64) }), /do not match renderedSha256/);
  writeFileSync(path.join(root, sealedNotesPath), "notes by @mallory\n");
  assert.throws(() => verifyCandidate(root, record, new Date("2026-01-02T00:00:00Z")), /digest mismatch/);
  rmSync(path.join(root, sealedNotesPath));
  assert.throws(() => sealCandidate(root, metadata), /missing sealed release notes/);
});

test("a candidate sealed before notes were sealed still verifies", t => {
  const root = fixture(t);
  const record = sealCandidate(root, metadata);
  rmSync(path.join(root, sealedNotesPath));
  const legacy = structuredClone(record);
  delete legacy.notes.renderedPath;
  legacy.files = legacy.files.filter(file => file.path !== sealedNotesPath);
  assert.doesNotThrow(() => verifyCandidate(root, legacy, new Date("2026-01-02T00:00:00Z")));
  const forged = { ...legacy, notes: { ...legacy.notes, renderedPath: "evidence/other.md" } };
  assert.throws(() => verifyCandidate(root, forged, new Date("2026-01-02T00:00:00Z")), /sealed release notes path/);
});

test("rehearsal bytes remain isolated from the publication identity", t => {
  const root = fixture(t);
  const id = candidateId(metadata.version, metadata.sourceSHA, metadata.catalogSha256);
  const record = sealCandidate(root, {
    ...metadata, purpose: "rehearsal",
    payloadArtifactName: `${artifactNamespace("rehearsal")}-payload-${id}`,
    evidenceArtifactName: `${artifactNamespace("rehearsal")}-evidence-${id}`,
  });
  assert.equal(record.purpose, "rehearsal");
  assert.doesNotThrow(() => verifyCandidate(root, record, new Date("2026-01-02T00:00:00Z"), "rehearsal"));
  assert.throws(() => verifyCandidate(root, record, new Date("2026-01-02T00:00:00Z")), /purpose mismatch/);
  assert.throws(() => sealCandidate(root, { ...metadata, purpose: "rehearsal" }), /payloadArtifactName/);
  assert.throws(() => sealCandidate(root, { ...metadata, purpose: "unknown" }), /purpose/);
});

for (const mutation of ["payload", "expired", "revoked", "wrong-source", "missing-acceptance"]) {
  test(`rejects ${mutation} candidate reuse`, t => {
    const root = fixture(t);
    const record = sealCandidate(root, metadata);
    if (mutation === "payload") writeFileSync(path.join(root, "desktop", "darwin-arm64", "files", "Deepzora-1.2.3-macOS-arm64.zip"), "changed");
    if (mutation === "expired") record.validity.expiresAt = "2025-01-01T00:00:00.000Z";
    if (mutation === "revoked") record.validity.revoked = true;
    if (mutation === "wrong-source") record.source.repository = "fork/Deepzora";
    if (mutation === "missing-acceptance") record.acceptance.pop();
    assert.throws(() => verifyCandidate(root, record, new Date("2026-01-02T00:00:00Z")));
  });
}

test("rejects a candidate missing a platform before sealing", t => {
  const root = fixture(t);
  rmSync(path.join(root, "desktop", desktopPlatforms[0]), { recursive: true });
  assert.throws(() => sealCandidate(root, metadata), /missing Desktop bundle/);
});

test("rejects acceptance evidence that names bytes outside the sealed platform bundle", t => {
  const root = fixture(t);
  const receipt = path.join(root, "evidence", "windows-amd64.json");
  const value = JSON.parse(readFileSync(receipt, "utf8"));
  value.sha256 = "f".repeat(64);
  writeFileSync(receipt, JSON.stringify(value));
  assert.throws(() => sealCandidate(root, metadata), /does not name a sealed file/);
});

for (const mutation of ['missing', 'failed', 'foreign', 'installer-as-archive', 'legacy-schema']) {
  test(`installer-only Windows candidates reject ${mutation} compatibility acceptance`, t => {
    const root = fixture(t);
    const receipt = path.join(root, 'evidence', 'windows-amd64.json');
    const value = JSON.parse(readFileSync(receipt, 'utf8'));
    if (mutation === 'missing') delete value.compatibilitySha256;
    if (mutation === 'failed') value.compatibilityStatus = 'failed';
    if (mutation === 'foreign') value.compatibilitySha256 = createHash('sha256').update(compatibility(metadata.version, 'windows-arm64')).digest('hex');
    if (mutation === 'installer-as-archive') value.compatibilitySha256 = value.sha256;
    if (mutation === 'legacy-schema') value.schema = 2;
    writeFileSync(receipt, JSON.stringify(value));
    assert.throws(() => sealCandidate(root, metadata), /compatibility|installer-only/);
  });
}

for (const mutation of ['missing', 'wrong-target', 'installed-failed', 'portable-failed']) {
  test(`installer-only receipt rejects ${mutation} old updater qualification`, t => {
    const root = fixture(t);
    const file = path.join(root, 'evidence/windows-amd64.json');
    const value = JSON.parse(readFileSync(file, 'utf8'));
    if (mutation === 'missing') delete value.legacyUpgrade;
    if (mutation === 'wrong-target') value.legacyUpgrade.targetSHA256 = 'f'.repeat(64);
    if (mutation === 'installed-failed') value.legacyUpgrade.installed = 'failed';
    if (mutation === 'portable-failed') value.legacyUpgrade.portable = 'failed';
    writeFileSync(file, JSON.stringify(value));
    assert.throws(() => sealCandidate(root, metadata), /automatic handoff/);
  });
}

test('sealed Windows acceptance binds installer and exact text-only compatibility hashes', t => {
  const root = fixture(t);
  const record = sealCandidate(root, metadata);
  const item = record.acceptance.find(item => item.kind === 'windows-amd64');
  assert.equal(item.artifactSha256, createHash('sha256').update('windows-amd64:installer').digest('hex'));
  assert.equal(item.legacyUpgradeFrom, 'v0.0.7');
  item.legacyUpgradeFrom = 'v0.0.6';
  assert.throws(() => verifyCandidate(root, record, new Date('2026-01-02T00:00:00Z')), /legacy upgrade source mismatch/);
  item.legacyUpgradeFrom = 'v0.0.7';
  assert.equal(item.compatibilityArtifactSha256, createHash('sha256').update(compatibility(metadata.version, 'windows-amd64')).digest('hex'));
  item.compatibilityArtifactSha256 = 'f'.repeat(64);
  assert.throws(() => verifyCandidate(root, record, new Date('2026-01-02T00:00:00Z')), /compatibility acceptance artifact mismatch/);
});

test('historical signed v0.0.7 still requires both native installer and portable acceptance', t => {
  const root = fixture(t, '0.0.7');
  const id = candidateId('0.0.7', metadata.sourceSHA, metadata.catalogSha256);
  const previous = { ...metadata, version: '0.0.7', payloadArtifactName: `release-candidate-payload-${id}`, evidenceArtifactName: `release-candidate-evidence-${id}` };
  const record = sealCandidate(root, previous);
  assert.ok(record.acceptance[0].portableArtifactSha256);
  assert.doesNotThrow(() => verifyCandidate(root, record, new Date('2026-01-02T00:00:00Z')));
  const receipt = path.join(root, 'evidence', 'windows-amd64.json');
  const value = JSON.parse(readFileSync(receipt, 'utf8'));
  delete value.portableSha256;
  writeFileSync(receipt, JSON.stringify(value));
  assert.throws(() => sealCandidate(root, previous), /Windows package acceptance/);
});

test("candidate id command accepts the catalog digest as its third argument", () => {
  const output = execFileSync(process.execPath, [
    fileURLToPath(new URL("./release-candidate.mjs", import.meta.url)),
    "id", "1.2.3", "a".repeat(40), "d".repeat(64),
  ], { encoding: "utf8" }).trim();
  assert.equal(output, candidateId("1.2.3", "a".repeat(40), "d".repeat(64)));
});
