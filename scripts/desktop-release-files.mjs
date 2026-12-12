import { createHash } from "node:crypto";
import { desktopAssets, desktopName, verifyNamedDownloads } from "./desktop-downloads.mjs";

export const repository = "SivanCola/deepzora";

// These immutable releases predate the Desktop-only distribution. Keep their
// historical metadata readable without allowing it on a new release.
export function hasLegacyDistributions(version) {
  return /^0\.0\.(?:[1-9]|10)$/.test(version);
}

export function publicAssets(release, tag) {
  if (release.tag_name !== tag || release.draft !== false || release.prerelease !== false || !Array.isArray(release.assets)) {
    throw new Error(`Not a public stable release: ${tag}`);
  }
  const assets = new Map();
  for (const asset of release.assets) {
    if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(asset.name) || assets.has(asset.name)) {
      throw new Error(`Unsafe or duplicate asset in ${tag}`);
    }
    assets.set(asset.name, asset);
  }
  return assets;
}

export function releaseFile(assets, tag, name) {
  const asset = assets.get(name);
  if (!asset || !/^sha256:[a-f0-9]{64}$/.test(asset.digest) || !Number.isSafeInteger(asset.size)
      || asset.size <= 0 || asset.size > 5 * 1024 ** 3) {
    throw new Error(`Missing asset, digest, or supported size: ${name}`);
  }
  const source = `https://github.com/${repository}/releases/download/${tag}/${name}`;
  if (asset.browser_download_url !== source) throw new Error(`Unexpected source URL: ${name}`);
  return { name, tag, source, size: asset.size, sha256: asset.digest.slice(7) };
}

// Promotion, postflight and the mirror must all agree on the exact same
// signed files. Metadata attached later never becomes an installable artifact.
export function verifiedDesktopFiles(version, release, manifestBytes) {
  const tag = `desktop-v${version}`;
  const assets = publicAssets(release, tag);
  const pointer = releaseFile(assets, tag, "latest.json");
  if (pointer.size > 1024 * 1024 || pointer.size !== manifestBytes.length ||
      pointer.sha256 !== createHash("sha256").update(manifestBytes).digest("hex")) {
    throw new Error("Desktop manifest digest or size mismatch");
  }
  const manifest = JSON.parse(manifestBytes);
  if (manifest.version !== `v${version}`) throw new Error("Desktop manifest version mismatch");
  const releasesURL = `https://github.com/${repository}/releases`;
  // Installed clients validate this exact compatibility URL before updating.
  if (manifest.download_page !== releasesURL || manifest.release_notes_url !== `${releasesURL}/tag/v${version}/`) {
    throw new Error("Desktop manifest release links mismatch");
  }
  verifyNamedDownloads(manifest);
  for (const channel of ["platforms", "native_packages"]) {
    const count = desktopAssets.filter(spec => spec.channel === channel).length;
    if (Object.keys(manifest[channel]).length !== count) throw new Error(`Unexpected ${channel} matrix`);
  }
  const files = [];
  for (const spec of desktopAssets) {
    const name = desktopName(version, spec);
    const file = releaseFile(assets, tag, name);
    const sig = releaseFile(assets, tag, `${name}.minisig`);
    const expected = manifest.downloads[name];
    if (expected.sha256 !== file.sha256 || expected.size !== file.size || expected.url !== file.source || expected.sig !== sig.source) {
      throw new Error(`Manifest integrity mismatch: ${name}`);
    }
    files.push(file, sig);
  }
  files.push(pointer);
  const allowed = new Set(files.map(file => file.name));
  allowed.add("release-event.json");
  if (hasLegacyDistributions(version)) allowed.add("cli-latest.json");
  for (const name of assets.keys()) {
    if (!allowed.has(name)) throw new Error(`Unexpected Desktop release asset: ${name}`);
  }
  return files;
}
