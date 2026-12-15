import { createHash } from "node:crypto";
import { desktopAssets, desktopName } from "../desktop-downloads.mjs";

export const hash = content => createHash("sha256").update(content).digest("hex");

export function addAsset(release, payloads, name, content) {
  const route = `${release.tag_name}/${name}`;
  payloads[route] = content;
  const asset = {
    name, size: Buffer.byteLength(content), digest: `sha256:${hash(content)}`,
    browser_download_url: `https://github.com/SivanCola/deepzora/releases/download/${route}`,
  };
  release.assets.push(asset);
  return asset;
}

export function desktopFixture(version = "1.2.3") {
  const tag = `desktop-v${version}`;
  const desktop = { tag_name: tag, draft: false, prerelease: false, assets: [] };
  const manifest = {
    version: `v${version}`, artifact_naming: "versioned-v1",
    download_page: "https://github.com/SivanCola/deepzora/releases",
    release_notes_url: `https://github.com/SivanCola/deepzora/releases/tag/v${version}/`,
    platforms: {}, native_packages: {}, downloads: {},
  };
  const payloads = {};
  for (const spec of desktopAssets) {
    const name = desktopName(version, spec), content = `signed installer bytes: ${name}`;
    const item = addAsset(desktop, payloads, name, content);
    addAsset(desktop, payloads, `${name}.minisig`, `signature: ${name}`);
    const value = { url: item.browser_download_url, sig: `${item.browser_download_url}.minisig`, size: item.size, sha256: hash(content) };
    manifest.downloads[name] = value;
    if (spec.channel) manifest[spec.channel][spec.platform] = value;
  }
  addAsset(desktop, payloads, "latest.json", JSON.stringify(manifest));
  return { version, desktop, manifest, payloads };
}
