#!/usr/bin/env node
// Copy verified, already-public release bytes. Never rewrite updater URLs or
// overwrite immutable objects, including when two recovery runs overlap.
import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { createReadStream } from "node:fs";
import { mkdir, mkdtemp, readFile, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { isReleaseEntrypoint } from "./release-entrypoint.mjs";
import { desktopName, publicDesktopAssets } from "./desktop-downloads.mjs";
import { repository, publicAssets, releaseFile, verifiedDesktopFiles, hasLegacyDistributions } from "./desktop-release-files.mjs";
import { validateRelease, validatePointer } from "../website/release.mjs";

const publicBase = "https://downloads.deepzora.app";
const immutableCache = "public, max-age=31536000, immutable";
const cliNames = ["darwin-amd64.tar.gz", "darwin-arm64.tar.gz", "linux-amd64.tar.gz", "linux-arm64.tar.gz", "windows-amd64.zip", "windows-arm64.zip"].map(name => `deepzora-${name}`);

export function stableVersion(value) {
  if (typeof value !== "string" || !/^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(value)) throw new Error("A stable release version is required");
  return value.replace(/^v/, "");
}

// Historical mirror.json and index.html are immutable too. Backfills up to
// 0.0.10 must reproduce those exact bytes, including the old archive list.
function historicalArchives(version, legacy) {
  const tag = `v${version}`;
  const assets = publicAssets(legacy.release, tag);
  const sums = new Map();
  for (const line of legacy.checksums.trim().split(/\r?\n/)) {
    const match = /^([a-f0-9]{64}) {2}(deepzora-[A-Za-z0-9.-]+)$/.exec(line);
    if (!match || sums.has(match[2])) throw new Error("Invalid or duplicate CLI checksum");
    sums.set(match[2], match[1]);
  }
  if (sums.size !== cliNames.length) throw new Error("Unexpected CLI checksum matrix");
  const files = cliNames.map(name => {
    const file = releaseFile(assets, tag, name);
    if (sums.get(name) !== file.sha256) throw new Error(`CLI checksum mismatch: ${name}`);
    return file;
  });
  return [...files, releaseFile(assets, tag, "SHA256SUMS")];
}

export function buildMirrorPlan(value, desktopRelease, manifestBytes, legacy) {
  const version = stableVersion(value);
  const verified = verifiedDesktopFiles(version, desktopRelease, manifestBytes);
  if (hasLegacyDistributions(version)) verified.push(...historicalArchives(version, legacy));
  else if (legacy) throw new Error("Unexpected historical archives on a Desktop-only release");
  const files = verified.map(({ name, tag, source, size, sha256 }) => {
    const key = `${tag.startsWith("desktop-") ? "desktop" : "cli"}/${tag}/${name}`;
    return { name, tag, key, source, url: `${publicBase}/${key}`, size, sha256 };
  });
  return { schema: 1, version, repository, publicBase, files };
}

export function indexShouldAdvance(current, requested) {
  if (current == null) return true;
  const a = stableVersion(current).split(".").map(BigInt);
  const b = stableVersion(requested).split(".").map(BigInt);
  for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return b[i] > a[i];
  return true;
}

export function checkExistingObject(head, file) {
  if (head.ContentLength !== file.size || head.Metadata?.sha256 !== file.sha256) throw new Error(`R2 object conflicts with official release (will not overwrite): ${file.key}`);
}

export function renderIndex(plan) {
  const rows = publicDesktopAssets(plan.version).map(spec => {
    const name = desktopName(plan.version, spec);
    const file = plan.files.find(item => item.name === name);
    return `<tr><td>${spec.labelZh}<br><small>${spec.labelEn}</small></td><td>${spec.purposeZh}</td><td><a href="${file.url}">加速下载 / Download</a> · <a href="${file.source}">GitHub</a><br><small>${(file.size / 1024 ** 2).toFixed(1)} MiB</small></td></tr>`;
  }).join("\n");
  const archiveLinks = hasLegacyDistributions(plan.version) ? `<p>CLI: ${cliNames.map(name => `<a href="${publicBase}/cli/v${plan.version}/${name}">${name}</a>`).join(" · ")}</p>` : "";
  return `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Deepzora ${plan.version} Downloads</title>
<style>body{font:16px/1.6 system-ui,sans-serif;max-width:1040px;margin:48px auto;padding:0 24px;color:#242424;background:#faf9f6}h1{line-height:1.2}a{color:#a44612}table{width:100%;border-collapse:collapse}td,th{text-align:left;padding:16px 12px;border-bottom:1px solid #ddd}small{color:#666}footer{margin-top:32px}@media(max-width:600px){body{margin:24px auto;padding:0 12px}td,th{padding:12px 6px;font-size:14px}}</style>
<h1>Deepzora ${plan.version}</h1><p>桌面版下载 · Desktop downloads</p><p>Mac M 系列选择 Apple Silicon；常见 Intel / AMD Windows 电脑选择 x64。<br>Choose Apple Silicon for M-series Macs; x64 for most Intel / AMD Windows PCs.</p>
<table><thead><tr><th>系统 / System</th><th>用途 / Package</th><th>下载 / Download</th></tr></thead><tbody>${rows}</tbody></table>
<footer><a href="${publicBase}/desktop/desktop-v${plan.version}/SHA256SUMS">SHA-256 checksums</a> · <a href="https://github.com/${repository}/releases/tag/desktop-v${plan.version}">发布说明 / Release notes</a><p>Mac 常规安装请选择 DMG。签名状态和安装说明以正式发布说明为准。</p>${archiveLinks}</footer></html>\n`;
}

async function command(program, args) {
  return new Promise((resolve, reject) => {
    const child = spawn(program, args, { stdio: ["ignore", "pipe", "pipe"] });
    let stdout = "", stderr = "";
    child.stdout.on("data", data => { stdout += data; });
    child.stderr.on("data", data => { stderr = (stderr + data).slice(-8192); });
    child.on("error", reject);
    child.on("close", code => code === 0 ? resolve(stdout) : reject(Object.assign(new Error(`${program} failed (${code}): ${stderr}`), { code, stderr })));
  });
}

async function hashes(file) {
  const sha = createHash("sha256"), md5 = createHash("md5");
  for await (const chunk of createReadStream(file)) { sha.update(chunk); md5.update(chunk); }
  return { sha256: sha.digest("hex"), md5: md5.digest("base64"), size: (await stat(file)).size };
}

async function mapLimit(items, action, limit = 3) {
  let next = 0;
  const results = await Promise.allSettled(Array.from({ length: Math.min(limit, items.length) }, async () => {
    while (next < items.length) await action(items[next++]);
  }));
  const failed = results.find(result => result.status === "rejected");
  if (failed) throw failed.reason;
}

export async function mirrorRelease(value, env = process.env) {
  const version = stableVersion(value);
  if (env.R2_PUBLIC_BASE !== publicBase || !/^[a-f0-9]{32}$/.test(env.R2_ACCOUNT_ID || "") || env.R2_BUCKET !== "deepzora-releases") throw new Error("Configure the official R2_PUBLIC_BASE, R2_ACCOUNT_ID, and R2_BUCKET");
  if (!env.AWS_ACCESS_KEY_ID || !env.AWS_SECRET_ACCESS_KEY) throw new Error("R2 S3 credentials are required");
  if (env.GITHUB_ACTIONS === "true" && (env.GITHUB_REPOSITORY !== repository || env.GITHUB_REF !== "refs/heads/main" || env.GITHUB_REF_PROTECTED !== "true")) throw new Error("R2 publication requires protected main");
  const directory = env.R2_MIRROR_WORKDIR ? path.resolve(env.R2_MIRROR_WORKDIR) : await mkdtemp(path.join(tmpdir(), "deepzora-r2-mirror-"));
  await mkdir(directory, { recursive: true });
  const endpoint = `https://${env.R2_ACCOUNT_ID}.r2.cloudflarestorage.com`;
  const aws = (...args) => command("aws", ["--endpoint-url", endpoint, "--region", "auto", "--cli-connect-timeout", "30", "--cli-read-timeout", "900", "s3api", ...args]);
  const github = async tag => JSON.parse(await command("gh", ["api", `repos/${repository}/releases/tags/${tag}`]));
  async function download(url, destination) {
    await command("curl", ["--fail", "--silent", "--show-error", "--location", "--proto", "=https", "--proto-redir", "=https", "--retry", "3", "--retry-all-errors", "--connect-timeout", "30", "--max-time", "900", "--output", destination, url]);
  }
  async function head(key) {
    try { return JSON.parse(await aws("head-object", "--bucket", env.R2_BUCKET, "--key", key)); }
    catch (error) { if (/\(404\)|\(NoSuchKey\)|\(NotFound\)/.test(error.stderr || "")) return null; throw error; }
  }
  async function put(file, local, condition, cache) {
    const digest = await hashes(local);
    await aws("put-object", "--bucket", env.R2_BUCKET, "--key", file.key, "--body", local,
      "--content-type", file.name.endsWith(".html") ? "text/html; charset=utf-8" : file.name.endsWith(".json") ? "application/json" : "application/octet-stream",
      "--cache-control", cache, "--content-md5", digest.md5,
      "--metadata", `sha256=${digest.sha256},version=${version}`, ...condition);
  }
  async function verifyPublic(file) {
    const downloaded = path.join(directory, `${file.tag}-${file.name}.readback`);
    await download(file.url, downloaded);
    const observed = await hashes(downloaded);
    await rm(downloaded);
    if (observed.sha256 !== file.sha256 || observed.size !== file.size) throw new Error(`Public mirror integrity mismatch: ${file.key}`);
  }
  async function readRelease(tag, name) {
    const release = await github(tag);
    const ref = JSON.parse(await command("gh", ["api", `repos/${repository}/git/ref/tags/${tag}`])).object;
    if (ref.type !== "commit" || !/^[a-f0-9]{40}$/.test(ref.sha)) throw new Error(`Invalid release tag: ${tag}`);
    const file = releaseFile(publicAssets(release, tag), tag, name);
    if (file.size > 1024 * 1024) throw new Error(`Oversized ${name}`);
    const local = path.join(directory, `${tag}-${name}`);
    await download(file.source, local);
    const digest = await hashes(local);
    if (file.sha256 !== digest.sha256 || file.size !== digest.size) throw new Error(`Release metadata digest mismatch: ${name}`);
    return { release, sha: ref.sha, bytes: await readFile(local) };
  }
  try {
    const desktop = await readRelease(`desktop-v${version}`, "latest.json");
    let legacy;
    if (hasLegacyDistributions(version)) {
      const archive = await readRelease(`v${version}`, "SHA256SUMS");
      if (desktop.sha !== archive.sha) throw new Error("Historical archives differ from the Desktop source commit");
      legacy = { release: archive.release, checksums: archive.bytes.toString("utf8") };
    }
    const plan = buildMirrorPlan(version, desktop.release, desktop.bytes, legacy);
    plan.sourceSHA = desktop.sha;
    validateRelease(plan);
    console.log(`Verified release ${version}: ${plan.files.length} files, source ${plan.sourceSHA}`);
    // Verify all source files before making any R2 writes. Valid cached local
    // files allow interrupted backfills to resume without another GitHub fetch.
    await mapLimit(plan.files, async file => {
      const local = path.join(directory, `${file.tag}-${file.name}`);
      let observed;
      try { observed = await hashes(local); } catch (error) { if (error.code !== "ENOENT") throw error; }
      if (observed?.sha256 !== file.sha256 || observed?.size !== file.size) { await download(file.source, local); observed = await hashes(local); }
      if (observed.sha256 !== file.sha256 || observed.size !== file.size) throw new Error(`GitHub artifact integrity mismatch: ${file.name}`);
      console.log(`Source verified: ${file.name}`);
    });
    // Publish deterministic checksums and a versioned landing page only after
    // the complete official matrix has been verified.
    const extra = [
      ["SHA256SUMS", plan.files.filter(file => file.tag === `desktop-v${version}`).map(file => `${file.sha256}  ${file.name}\n`).join("")],
      ["mirror.json", `${JSON.stringify(plan, null, 2)}\n`],
      ["index.html", renderIndex(plan)],
    ];
    const files = [...plan.files];
    for (const [name, content] of extra) {
      const tag = `desktop-v${version}`, key = `desktop/${tag}/${name}`;
      const local = path.join(directory, `${tag}-${name}`);
      await writeFile(local, content);
      files.push({ name, tag, key, url: `${publicBase}/${key}`, ...(await hashes(local)) });
    }
    await mapLimit(files, async file => {
      const existing = await head(file.key);
      if (existing) checkExistingObject(existing, file);
      else {
        try { await put(file, path.join(directory, `${file.tag}-${file.name}`), ["--if-none-match", "*"], file.name === "latest.json" ? "no-cache" : immutableCache); }
        catch (error) {
          if (!/\(PreconditionFailed\)|\(412\)/.test(error.stderr || "")) throw error;
          checkExistingObject(await head(file.key), file);
        }
      }
      await verifyPublic(file);
      console.log(`Mirror verified: ${file.key}`);
    });
    const indexFile = files.find(file => file.name === "index.html");
    const current = await head("index.html");
    if (current && (!current.Metadata?.version || !current.ETag)) throw new Error("Cannot identify current download index; refusing to overwrite");
    if (indexShouldAdvance(current?.Metadata.version, version)) {
      const root = { ...indexFile, key: "index.html", url: `${publicBase}/index.html` };
      const local = path.join(directory, `${root.tag}-${root.name}`);
      // Conditional writes also protect the mutable index from concurrent
      // recovery of older releases. Conflicts fail and can be safely retried.
      await put(root, local, current ? ["--if-match", current.ETag] : ["--if-none-match", "*"], "public, max-age=60, must-revalidate");
      // Browser caches may retain the prior index for 60 seconds. This unique
      // verification query checks the newly committed bytes immediately.
      await verifyPublic({ ...root, url: `${root.url}?verify=${indexFile.sha256}` });
    } else console.log(`Preserved newer download index ${current.Metadata.version}`);
    // Installed clients try this unchanged, GitHub-compatible manifest first.
    // Never advertise a release until every versioned object has passed public
    // readback. CAS and the version guard also apply to recovery runs.
    const manifestFile = files.find(file => file.name === "latest.json");
    const updaterFile = { ...manifestFile, key: "desktop/latest.json", url: `${publicBase}/desktop/latest.json` };
    const currentUpdater = await head(updaterFile.key);
    if (currentUpdater && (!currentUpdater.Metadata?.version || !currentUpdater.Metadata.sha256 || !currentUpdater.ETag)) throw new Error("Cannot identify current App update pointer; refusing to overwrite");
    if (indexShouldAdvance(currentUpdater?.Metadata.version, version)) {
      if (currentUpdater?.Metadata.version === version) checkExistingObject(currentUpdater, updaterFile);
      await put(updaterFile, path.join(directory, `${manifestFile.tag}-${manifestFile.name}`), currentUpdater ? ["--if-match", currentUpdater.ETag] : ["--if-none-match", "*"], "no-store");
      await verifyPublic({ ...updaterFile, url: `${updaterFile.url}?verify=${manifestFile.sha256}` });
    } else console.log(`Preserved newer App update pointer ${currentUpdater.Metadata.version}`);
    // This pointer is the website's sole production release source. Advance it
    // only after the complete immutable mirror AND the download index pass.
    const inventory = files.find(file => file.name === "mirror.json");
    const pointer = validatePointer({ schema: 1, version, sourceSHA: plan.sourceSHA, inventory: { url: inventory.url, size: inventory.size, sha256: inventory.sha256 } });
    const pointerLocal = path.join(directory, "website-latest.json");
    await writeFile(pointerLocal, `${JSON.stringify(pointer, null, 2)}\n`);
    const pointerFile = { name: "latest.json", tag: "website", key: "website/latest.json", url: `${publicBase}/website/latest.json`, ...(await hashes(pointerLocal)) };
    const latest = await head(pointerFile.key);
    if (latest && (!latest.Metadata?.version || !latest.ETag || !latest.Metadata.sha256)) throw new Error("Cannot identify current website pointer; refusing to overwrite");
    let website;
    if (indexShouldAdvance(latest?.Metadata.version, version)) {
      if (latest?.Metadata.version === version) checkExistingObject(latest, pointerFile);
      await put(pointerFile, pointerLocal, latest ? ["--if-match", latest.ETag] : ["--if-none-match", "*"], "no-store");
      await verifyPublic({ ...pointerFile, url: `${pointerFile.url}?verify=${pointerFile.sha256}` });
      website = { version, pointerSHA256: pointerFile.sha256, deploy: true };
    } else {
      console.log(`Preserved newer website release ${latest.Metadata.version}`);
      website = { version: latest.Metadata.version, deploy: false };
    }
    const report = { schema: 1, version, sourceSHA: plan.sourceSHA, publicBase, verifiedAt: new Date().toISOString(), website, files: files.map(({ key, size, sha256, url }) => ({ key, size, sha256, url })) };
    if (env.R2_MIRROR_REPORT) await writeFile(env.R2_MIRROR_REPORT, `${JSON.stringify(report, null, 2)}\n`);
    if (env.GITHUB_STEP_SUMMARY) await writeFile(env.GITHUB_STEP_SUMMARY, `\n### R2 download mirror\n\n- Version: ${version}\n- Verified objects: ${files.length}\n- Downloads: ${publicBase}/\n- Immutable version: ${publicBase}/desktop/desktop-v${version}/index.html\n`, { flag: "a" });
    console.log(`R2 mirror complete: version=${version} objects=${files.length} downloads=${publicBase}/`);
    return report;
  } finally {
    if (!env.R2_MIRROR_WORKDIR) await rm(directory, { recursive: true, force: true });
  }
}

if (isReleaseEntrypoint(import.meta)) {
  mirrorRelease(process.argv[2]).catch(error => { console.error(error.message); process.exitCode = 1; });
}
