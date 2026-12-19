import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import test from "node:test";
import { prepareWebUI, validateWebUIDist, verifyWebUI } from "./prepare-web-ui.mjs";

function sha256(buffer) {
  return createHash("sha256").update(buffer).digest("hex");
}

function writeFile(root, name, content) {
  const target = path.join(root, ...name.split("/"));
  mkdirSync(path.dirname(target), { recursive: true });
  writeFileSync(target, content);
  return target;
}

function fixtureRoot(t) {
  const root = mkdtempSync(path.join(tmpdir(), "deepzora-web-ui-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  return root;
}

function reactFixture(dist) {
  writeFileSync(path.join(dist, "index.html"), '<!doctype html><script type="module" src="./assets/index-abc.js"></script>\n');
  writeFile(path.join(dist, "assets"), "index-abc.js", "console.log('ok');\n");
}

function sharedFixture(dist, { wasmBytes = 10 * 1024 * 1024 + 128 } = {}) {
  const wasm = Buffer.alloc(wasmBytes);
  Buffer.from("0061736d", "hex").copy(wasm, 0);
  const app = Buffer.from("loader();\n");
  const files = [
    { path: "app.js", kind: "entry", bytes: app.length, sha256: sha256(app) },
    { path: "app_bg.wasm", kind: "entry", bytes: wasm.length, sha256: sha256(wasm) },
  ];
  writeFile(dist, "index.html", '<!doctype html><script type="module" src="./app.js"></script><link rel="preload" href="./app_bg.wasm">\n');
  writeFile(dist, "app.js", app);
  writeFile(dist, "app_bg.wasm", wasm);
  writeFile(dist, "assets.json", JSON.stringify({
    schema: "rune-web-assets-v1",
    wasm_features: ["mutable-globals", "bulk-memory"],
    files,
  }));
}

test("shared Rune Web UI artifact stages into the Go embed directory with a verifiable manifest", t => {
  const root = fixtureRoot(t);
  const source = path.join(root, "target/web");
  const dist = path.join(root, "desktop/frontend/dist");
  mkdirSync(source, { recursive: true });
  mkdirSync(dist, { recursive: true });
  writeFileSync(path.join(dist, ".gitkeep"), "");
  writeFileSync(path.join(dist, "stale.txt"), "stale");
  sharedFixture(source);
  writeFile(path.join(source, "snippets"), "runtime.js", "runtime();\n");

  const manifest = prepareWebUI({
    root,
    mode: "shared-wasm",
    wasmDist: "target/web",
    dist: "desktop/frontend/dist",
    manifest: "desktop/frontend/.deepzora-web-ui-artifact.json",
    log: () => {},
  });
  assert.equal(manifest.mode, "shared-wasm");
  assert.equal(manifest.sharedWasm.largeWasmValidated, true);
  assert.equal(manifest.sharedWasm.offlineRelativeReferences, true);
  assert.equal(manifest.sharedWasm.assetsSchema, "rune-web-assets-v1");
  assert.equal(manifest.files.some(file => file.path === "stale.txt"), false);
  assert.equal(readFileSync(path.join(dist, ".gitkeep"), "utf8"), "");
  assert.ok(manifest.files.some(file => file.path === "snippets/runtime.js"));
  const verified = verifyWebUI({
    root,
    dist: "desktop/frontend/dist",
    manifest: "desktop/frontend/.deepzora-web-ui-artifact.json",
  });
  assert.equal(verified.digest, manifest.digest);

  writeFile(dist, "app.js", "tamper();\n");
  assert.throws(() => verifyWebUI({
    root,
    dist: "desktop/frontend/dist",
    manifest: "desktop/frontend/.deepzora-web-ui-artifact.json",
  }), /does not match its manifest|checksum mismatch/);
});

test("shared Rune Web UI validation rejects missing hashes, traversal, external URLs and small WASM", t => {
  const root = fixtureRoot(t);
  const base = path.join(root, "base");
  sharedFixture(base);
  assert.doesNotThrow(() => validateWebUIDist({ dist: base, mode: "shared-wasm" }));

  const external = path.join(root, "external");
  sharedFixture(external);
  writeFile(external, "index.html", '<script src="./app.js"></script><script src="https://example.invalid/x.js"></script>');
  assert.throws(() => validateWebUIDist({ dist: external, mode: "shared-wasm" }), /offline/);

  const traversal = path.join(root, "traversal");
  sharedFixture(traversal);
  const assets = JSON.parse(readFileSync(path.join(traversal, "assets.json"), "utf8"));
  assets.files[0].path = "../escape.js";
  writeFile(traversal, "assets.json", JSON.stringify(assets));
  assert.throws(() => validateWebUIDist({ dist: traversal, mode: "shared-wasm" }), /invalid Web UI asset path/);

  const small = path.join(root, "small");
  sharedFixture(small, { wasmBytes: 2048 });
  assert.throws(() => validateWebUIDist({ dist: small, mode: "shared-wasm" }), /unexpectedly small/);
});

test("default React Web UI preparation builds once, records a manifest and verifies it", t => {
  const root = fixtureRoot(t);
  const dist = path.join(root, "desktop/frontend/dist");
  mkdirSync(dist, { recursive: true });
  let builds = 0;
  const manifest = prepareWebUI({
    root,
    mode: "react",
    dist: "desktop/frontend/dist",
    manifest: "desktop/frontend/.deepzora-web-ui-artifact.json",
    build: () => {
      builds++;
      reactFixture(dist);
    },
    log: () => {},
  });
  assert.equal(builds, 1);
  assert.equal(manifest.mode, "react");
  assert.equal(manifest.sharedWasm, undefined);
  const verified = verifyWebUI({
    root,
    dist: "desktop/frontend/dist",
    manifest: "desktop/frontend/.deepzora-web-ui-artifact.json",
  });
  assert.equal(verified.digest, manifest.digest);

  const reused = prepareWebUI({
    root,
    mode: "react",
    dist: "desktop/frontend/dist",
    manifest: "desktop/frontend/.deepzora-web-ui-artifact.json",
    reuseDist: true,
    build: () => {
      builds++;
    },
    log: () => {},
  });
  assert.equal(builds, 1);
  assert.equal(reused.digest, manifest.digest);
  assert.throws(() => prepareWebUI({ root, mode: "unknown", log: () => {} }), /unknown Web UI mode/);
});
