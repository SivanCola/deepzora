import { createHash } from "node:crypto";
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { buildWebUI as buildReactWebUI } from "./build-web-ui.mjs";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
export const WEB_UI_MODES = Object.freeze(["react", "shared-wasm"]);
export const WEB_UI_ARTIFACT_SCHEMA = 1;
export const SHARED_WASM_DIST = "desktop-rust/target/wp-14-web-release";
export const WEB_UI_DIST = "desktop/frontend/dist";
export const WEB_UI_MANIFEST = "desktop/frontend/.deepzora-web-ui-artifact.json";
const MIN_LARGE_WASM_BYTES = 10 * 1024 * 1024;
const WASM_MAGIC = "0061736d";
const IGNORED_FILES = new Set([".DS_Store", ".gitkeep", ".rune-web-build-manifest"]);

function resolvePath(root, value) {
  const text = String(value ?? "").trim();
  if (!text) throw new Error("path is required");
  return path.isAbsolute(text) ? path.resolve(text) : path.resolve(root, text);
}

function normalizeMode(mode) {
  const value = String(mode ?? "react").trim();
  if (!WEB_UI_MODES.includes(value)) {
    throw new Error(`unknown Web UI mode ${JSON.stringify(value)} (want ${WEB_UI_MODES.join(" or ")})`);
  }
  return value;
}

function sha256(data) {
  return createHash("sha256").update(data).digest("hex");
}

function sha256File(file) {
  return sha256(readFileSync(file));
}

function posixName(relative) {
  return relative.split(path.sep).join("/");
}

function listArtifactFiles(directory) {
  if (!existsSync(directory) || !statSync(directory).isDirectory()) return [];
  const files = [];
  const walk = (current, prefix = "") => {
    for (const entry of readdirSync(current, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      if (IGNORED_FILES.has(entry.name)) continue;
      const relative = path.posix.join(prefix, entry.name);
      const absolute = path.join(current, entry.name);
      if (entry.isDirectory()) walk(absolute, relative);
      else if (entry.isFile()) files.push(relative);
      else throw new Error(`Web UI artifact contains unsupported entry: ${relative}`);
    }
  };
  walk(directory);
  return files;
}

function artifactIdentity(directory) {
  const files = listArtifactFiles(directory).map(name => {
    const raw = readFileSync(path.join(directory, ...name.split("/")));
    return { path: name, bytes: raw.length, sha256: sha256(raw) };
  });
  const digest = sha256(files.map(file => `${file.path}\0${file.sha256}\0`).join(""));
  return { digest, files };
}

function safeRelativeAssetPath(name) {
  const value = String(name ?? "").trim().replaceAll("\\", "/");
  if (!value || value.startsWith("/") || /^[A-Za-z]:\//.test(value)) {
    throw new Error(`invalid Web UI asset path: ${JSON.stringify(name)}`);
  }
  const parts = value.split("/");
  if (parts.some(part => part === "" || part === "." || part === "..")) {
    throw new Error(`invalid Web UI asset path: ${JSON.stringify(name)}`);
  }
  return value;
}

function validateIndexReferences(dist, indexText, mode) {
  if (!indexText.trim()) throw new Error(`Web UI artifact is missing index.html content: ${dist}`);
  if (/https?:\/\//i.test(indexText)) {
    throw new Error("Web UI index.html must reference only offline relative resources");
  }
  if (mode === "shared-wasm") {
    if (!indexText.includes("./app.js") || !indexText.includes("./app_bg.wasm")) {
      throw new Error("shared Rune Web UI index.html must reference ./app.js and ./app_bg.wasm");
    }
  }
  const references = [...new Set([
    ...[...indexText.matchAll(/(?:src|href)=["'](\.\/[^"'#?]+)(?:\?[^"']*)?["']/g)].map(match => match[1]),
    ...[...indexText.matchAll(/["'](\.\/[^"'#?]+)(?:\?[^"']*)?["']/g)].map(match => match[1]),
  ])];
  if (references.length === 0) throw new Error("Web UI index.html has no local relative assets");
  for (const reference of references) {
    const relative = safeRelativeAssetPath(reference.slice(2));
    const target = path.join(dist, ...relative.split("/"));
    if (!existsSync(target) || !statSync(target).isFile()) {
      throw new Error(`Web UI index.html references missing asset: ${reference}`);
    }
  }
}

function validateSharedWasm(dist) {
  const assetsPath = path.join(dist, "assets.json");
  if (!existsSync(assetsPath)) throw new Error(`shared Rune Web UI bundle is missing assets.json: ${dist}`);
  let assets;
  try {
    assets = JSON.parse(readFileSync(assetsPath, "utf8"));
  } catch (error) {
    throw new Error(`invalid shared Rune Web UI assets.json: ${error.message}`);
  }
  if (assets.schema !== "rune-web-assets-v1") {
    throw new Error(`unsupported shared Rune Web UI assets schema: ${JSON.stringify(assets.schema)}`);
  }
  if (!Array.isArray(assets.wasm_features) || assets.wasm_features.length === 0) {
    throw new Error("shared Rune Web UI manifest must declare wasm_features for capability checks");
  }
  if (!Array.isArray(assets.files) || assets.files.length === 0) {
    throw new Error("shared Rune Web UI manifest has no asset files");
  }
  for (const entry of assets.files) {
    if (!entry || typeof entry !== "object") throw new Error("shared Rune Web UI manifest contains an invalid file entry");
    const relative = safeRelativeAssetPath(entry.path);
    const target = path.join(dist, ...relative.split("/"));
    if (!existsSync(target) || !statSync(target).isFile()) {
      throw new Error(`shared Rune Web UI asset is missing: ${relative}`);
    }
    const raw = readFileSync(target);
    if (entry.bytes != null && raw.length !== entry.bytes) {
      throw new Error(`shared Rune Web UI asset size mismatch: ${relative}`);
    }
    if (!entry.sha256 || sha256(raw) !== entry.sha256) {
      throw new Error(`shared Rune Web UI asset checksum mismatch: ${relative}`);
    }
  }
  const wasmPath = path.join(dist, "app_bg.wasm");
  if (!existsSync(wasmPath) || !statSync(wasmPath).isFile()) {
    throw new Error("shared Rune Web UI bundle is missing app_bg.wasm");
  }
  const wasm = readFileSync(wasmPath);
  if (wasm.length <= MIN_LARGE_WASM_BYTES) {
    throw new Error(`shared Rune Web UI app_bg.wasm is unexpectedly small for large-file validation: ${wasm.length} bytes`);
  }
  if (wasm.subarray(0, 4).toString("hex") !== WASM_MAGIC) {
    throw new Error("shared Rune Web UI app_bg.wasm has an invalid WASM magic header");
  }
  const appJs = path.join(dist, "app.js");
  if (!existsSync(appJs) || !statSync(appJs).isFile() || statSync(appJs).size === 0) {
    throw new Error("shared Rune Web UI bundle is missing app.js loader");
  }
  return {
    assetsSchema: assets.schema,
    assetFiles: assets.files.length,
    wasmFeatures: [...assets.wasm_features],
    wasmBytes: wasm.length,
    largeWasmValidated: true,
    offlineRelativeReferences: true,
  };
}

export function validateWebUIDist({ dist, mode = "react" }) {
  const resolvedMode = normalizeMode(mode);
  const directory = path.resolve(dist);
  if (!existsSync(directory) || !statSync(directory).isDirectory()) {
    throw new Error(`Web UI artifact directory is missing: ${directory}`);
  }
  const indexPath = path.join(directory, "index.html");
  if (!existsSync(indexPath) || !statSync(indexPath).isFile()) {
    throw new Error(`Web UI artifact is missing index.html: ${directory}`);
  }
  validateIndexReferences(directory, readFileSync(indexPath, "utf8"), resolvedMode);
  const files = listArtifactFiles(directory);
  if (files.length === 0) throw new Error(`Web UI artifact is empty: ${directory}`);
  if (resolvedMode === "shared-wasm") {
    return { mode: resolvedMode, sharedWasm: validateSharedWasm(directory) };
  }
  if (!files.some(file => file.endsWith(".js"))) {
    throw new Error(`React Web UI artifact has no JavaScript assets: ${directory}`);
  }
  return { mode: resolvedMode };
}

function clearDirectoryExceptKeep(directory) {
  mkdirSync(directory, { recursive: true });
  for (const entry of readdirSync(directory)) {
    if (entry === ".gitkeep") continue;
    rmSync(path.join(directory, entry), { recursive: true, force: true });
  }
}

function copyArtifactTree(source, destination, prefix = "") {
  for (const entry of readdirSync(source, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
    if (IGNORED_FILES.has(entry.name)) continue;
    const from = path.join(source, entry.name);
    const to = path.join(destination, entry.name);
    if (entry.isDirectory()) {
      mkdirSync(to, { recursive: true });
      copyArtifactTree(from, to, path.posix.join(prefix, entry.name));
    } else if (entry.isFile()) {
      mkdirSync(path.dirname(to), { recursive: true });
      copyFileSync(from, to);
    } else {
      throw new Error(`Web UI artifact contains unsupported entry: ${path.posix.join(prefix, entry.name)}`);
    }
  }
}

function writeManifest(manifestPath, manifest) {
  mkdirSync(path.dirname(manifestPath), { recursive: true });
  writeFileSync(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`);
}

function compareIdentity(expected, actual) {
  if (expected?.digest === actual.digest && JSON.stringify(expected?.files) === JSON.stringify(actual.files)) {
    return;
  }
  const expectedByPath = new Map((expected?.files ?? []).map(file => [file.path, file]));
  const actualByPath = new Map(actual.files.map(file => [file.path, file]));
  const changed = [];
  for (const [name, file] of actualByPath) {
    const before = expectedByPath.get(name);
    if (!before) changed.push(`extra:${name}`);
    else if (before.bytes !== file.bytes || before.sha256 !== file.sha256) changed.push(`changed:${name}`);
  }
  for (const name of expectedByPath.keys()) {
    if (!actualByPath.has(name)) changed.push(`missing:${name}`);
  }
  throw new Error(`Web UI artifact does not match its manifest: ${changed.slice(0, 6).join(", ") || "digest mismatch"}`);
}

export function verifyWebUI({
  root = ROOT,
  dist = WEB_UI_DIST,
  manifest = WEB_UI_MANIFEST,
  mode,
} = {}) {
  const distDir = resolvePath(root, dist);
  const manifestPath = resolvePath(root, manifest);
  let body;
  try {
    body = JSON.parse(readFileSync(manifestPath, "utf8"));
  } catch (error) {
    throw new Error(`Web UI artifact manifest is unavailable or invalid: ${error.message}`);
  }
  if (body.schema !== WEB_UI_ARTIFACT_SCHEMA) {
    throw new Error(`unsupported Web UI artifact manifest schema: ${JSON.stringify(body.schema)}`);
  }
  const expectedMode = normalizeMode(body.mode);
  if (mode !== undefined && normalizeMode(mode) !== expectedMode) {
    throw new Error(`Web UI artifact mode mismatch: manifest is ${expectedMode}, expected ${mode}`);
  }
  const validation = validateWebUIDist({ dist: distDir, mode: expectedMode });
  if (expectedMode === "shared-wasm") {
    if (JSON.stringify(body.sharedWasm ?? null) !== JSON.stringify(validation.sharedWasm)) {
      throw new Error("shared Rune Web UI metadata does not match its manifest");
    }
  }
  compareIdentity(body, artifactIdentity(distDir));
  return body;
}

export function prepareWebUI({
  root = ROOT,
  mode,
  env = process.env,
  dist = WEB_UI_DIST,
  manifest = WEB_UI_MANIFEST,
  wasmDist,
  reuseDist = false,
  build = buildReactWebUI,
  log = console.log,
} = {}) {
  const resolvedMode = normalizeMode(mode ?? env?.DEEPZORA_WEB_UI ?? "react");
  const distDir = resolvePath(root, dist);
  const manifestPath = resolvePath(root, manifest);
  if (resolvedMode === "react") {
    if (!reuseDist) build();
  } else {
    if (!reuseDist) {
      const source = resolvePath(root, wasmDist ?? env?.DEEPZORA_SHARED_WEB_DIST ?? SHARED_WASM_DIST);
      if (path.resolve(source) === path.resolve(distDir)) {
        throw new Error("shared Rune Web UI source and dist directory must differ");
      }
      if (!existsSync(source) || !statSync(source).isDirectory()) {
        throw new Error(
          `shared Rune Web UI bundle is missing at ${source}; build it with scripts/build-workbench-web.sh or set DEEPZORA_SHARED_WEB_DIST`,
        );
      }
      validateWebUIDist({ dist: source, mode: resolvedMode });
      clearDirectoryExceptKeep(distDir);
      copyArtifactTree(source, distDir);
    }
  }
  const validation = validateWebUIDist({ dist: distDir, mode: resolvedMode });
  const identity = artifactIdentity(distDir);
  const body = {
    schema: WEB_UI_ARTIFACT_SCHEMA,
    mode: resolvedMode,
    entry: "index.html",
    digest: identity.digest,
    files: identity.files,
    ...(validation.sharedWasm ? { sharedWasm: validation.sharedWasm } : {}),
  };
  writeManifest(manifestPath, body);
  log(`Web UI artifact prepared: ${resolvedMode} ${identity.digest} (${identity.files.length} files) -> ${manifestPath}`);
  return body;
}

function parseArgs(argv) {
  const args = { command: argv[0] === "verify" ? "verify" : "prepare" };
  const rest = args.command === "verify" ? argv.slice(1) : argv;
  for (let i = 0; i < rest.length; i++) {
    const token = rest[i];
    if (token === "--reuse-dist") {
      args.reuse_dist = true;
      continue;
    }
    if (!token.startsWith("--") || rest[i + 1] === undefined) throw new Error(`invalid argument ${token}`);
    args[token.slice(2).replaceAll("-", "_")] = rest[++i];
  }
  return args;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  try {
    const args = parseArgs(process.argv.slice(2));
    const options = {
      root: ROOT,
      dist: args.dist ?? WEB_UI_DIST,
      manifest: args.manifest ?? WEB_UI_MANIFEST,
      ...(args.mode !== undefined ? { mode: args.mode } : {}),
      ...(args.wasm_dist !== undefined ? { wasmDist: args.wasm_dist } : {}),
    };
    const result = args.command === "verify"
      ? verifyWebUI(options)
      : prepareWebUI({ ...options, reuseDist: Boolean(args.reuse_dist) });
    if (args.command === "verify") {
      console.log(`Web UI artifact verified: ${result.mode} ${result.digest} (${result.files.length} files)`);
    }
  } catch (error) {
    console.error(`prepare-web-ui: ${error.message}`);
    process.exitCode = 1;
  }
}
