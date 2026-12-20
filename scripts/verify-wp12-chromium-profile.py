#!/usr/bin/env python3
"""Verify WP-12 migration of a real Chromium profile and automatic browser module install."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import socket
import stat
import subprocess
import tempfile
from pathlib import Path

NODE_PROFILE_SCRIPT = r"""
const { createRequire } = require("node:module");
const { resolve } = require("node:path");
const http = require("node:http");
const requireShell = createRequire(resolve(process.env.DEEPZORA_ELECTRON_ROOT, "package.json"));
const { chromium } = requireShell("playwright");
const port = Number(process.env.DEEPZORA_PROFILE_PORT);
const mode = process.env.DEEPZORA_PROFILE_MODE || "create";
(async () => {
  const server = http.createServer((request, response) => {
    response.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    response.end("<!doctype html><html><head><title>Deepzora profile fixture</title></head><body>profile</body></html>");
  });
  await new Promise((done) => server.listen(port, "127.0.0.1", done));
  const context = await chromium.launchPersistentContext(process.env.DEEPZORA_PROFILE_DIR, {
    executablePath: process.env.DEEPZORA_CHROME_BIN,
    headless: true,
    args: ["--no-first-run", "--no-default-browser-check"],
  });
  try {
    const page = context.pages()[0] ?? await context.newPage();
    await page.goto("http://127.0.0.1:" + port + "/");
    if (mode === "create") {
      await page.evaluate(() => new Promise((resolve, reject) => {
        localStorage.setItem("deepzora.profile.marker", "chromium-local-storage-v1");
        document.cookie = "deepzora_profile=chromium-cookie-v1; path=/; max-age=86400";
        const request = indexedDB.open("deepzora-profile", 1);
        request.onupgradeneeded = () => request.result.createObjectStore("items");
        request.onsuccess = () => {
          const db = request.result;
          const tx = db.transaction("items", "readwrite");
          tx.objectStore("items").put({ note: "chromium-indexeddb-v1" }, "marker");
          tx.oncomplete = () => { db.close(); resolve(true); };
          tx.onerror = () => reject(tx.error);
        };
        request.onerror = () => reject(request.error);
      }));
      console.log(JSON.stringify({ ok: true, mode }));
    } else {
      const state = await page.evaluate(() => new Promise((resolve, reject) => {
        const request = indexedDB.open("deepzora-profile", 1);
        request.onupgradeneeded = () => request.result.createObjectStore("items");
        request.onsuccess = () => {
          const db = request.result;
          const tx = db.transaction("items", "readonly");
          const get = tx.objectStore("items").get("marker");
          get.onsuccess = () => {
            const indexed = get.result && get.result.note ? get.result.note : "";
            db.close();
            resolve({ localStorage: localStorage.getItem("deepzora.profile.marker") || "", cookie: document.cookie, indexedDb: indexed });
          };
          get.onerror = () => reject(get.error);
        };
        request.onerror = () => reject(request.error);
      }));
      console.log(JSON.stringify({ ok: true, mode, ...state }));
    }
  } finally {
    await context.close();
    server.close();
  }
})().catch((error) => { console.error(String(error && error.stack || error)); process.exit(1); });
"""


def run(cmd: list[str], cwd: Path, env: dict[str, str] | None = None, timeout: int = 180) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=str(cwd), env=env, text=True, capture_output=True, timeout=timeout)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def snapshot(root: Path) -> dict[str, dict[str, object]]:
    out: dict[str, dict[str, object]] = {}
    for path in sorted(root.rglob("*")):
        if not path.is_file() or path.is_symlink():
            continue
        rel = path.relative_to(root).as_posix()
        if rel.endswith(".lock") or rel.startswith("Singleton"):
            continue
        out[rel] = {"sha256": sha256_file(path), "mode": stat.S_IMODE(path.stat().st_mode), "size": path.stat().st_size}
    return out


def last_json_line(text: str) -> dict[str, object]:
    for line in reversed(text.splitlines()):
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            value = json.loads(line)
        except Exception:
            continue
        if isinstance(value, dict):
            return value
    return {}


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--chrome-bin", default="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-12/evidence/chromium-profile"
    evidence.mkdir(parents=True, exist_ok=True)
    chrome = Path(args.chrome_bin)
    checks: dict[str, dict[str, object]] = {}
    logs: list[str] = []
    all_ok = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal all_ok
        checks[name] = {"ok": bool(ok), "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            all_ok = False

    if not chrome.exists():
        record("chrome-available", False, f"Chrome binary not found: {chrome}")
        (evidence / "result.json").write_text(json.dumps({"passed": False, "checks": checks}, indent=2) + "\n")
        return 1

    with tempfile.TemporaryDirectory(prefix="deepzora-wp12-chromium-") as tmp:
        tmp_path = Path(tmp)
        migrate = tmp_path / "deepzora-migrate"
        built = run(["go", "build", "-o", str(migrate), "./cmd/deepzora-migrate"], repo)
        record("build-migrate", built.returncode == 0 and migrate.exists(), built.stderr.strip()[-500:])
        if built.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n")
            return 1
        repo_dir = tmp_path / "official-repo"
        pub_path = tmp_path / "module.pub"
        modules = run(
            ["go", "run", "./cmd/build-official-modules", "--out", str(repo_dir), "--public-key-out", str(pub_path)],
            repo,
            {**os.environ, "GOWORK": "off"},
        )
        (evidence / "official-modules.txt").write_text(modules.stdout + modules.stderr)
        record("build-official-modules", modules.returncode == 0 and pub_path.exists(), modules.stdout.strip().splitlines()[-3:])
        if modules.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n")
            return 1

        old_home = tmp_path / "old-home"
        profile_dir = old_home / "browser" / "profile"
        profile_dir.mkdir(parents=True)
        (old_home / "config.toml").write_text('default_model = "m"\n', encoding="utf-8")
        (old_home / ".env").write_text("DEEPSEEK_API_KEY=secret\n", encoding="utf-8")
        os.chmod(old_home / "config.toml", 0o644)
        os.chmod(old_home / ".env", 0o600)

        node_script = tmp_path / "profile-driver.cjs"
        node_script.write_text(NODE_PROFILE_SCRIPT, encoding="utf-8")
        port = free_port()
        base_env = {
            **os.environ,
            "DEEPZORA_ELECTRON_ROOT": str(repo / "desktop" / "electron"),
            "DEEPZORA_PROFILE_PORT": str(port),
            "DEEPZORA_CHROME_BIN": str(chrome),
        }
        create = run(
            ["node", str(node_script)],
            repo,
            {**base_env, "DEEPZORA_PROFILE_DIR": str(profile_dir), "DEEPZORA_PROFILE_MODE": "create"},
            timeout=180,
        )
        (evidence / "chrome-profile-create.log").write_text(create.stdout + create.stderr)
        profile_files = snapshot(profile_dir)
        cookie_files = [rel for rel in profile_files if rel.rsplit("/", 1)[-1] == "Cookies"]
        cookie_name_present = any(
            b"deepzora_profile" in (profile_dir / rel).read_bytes() for rel in cookie_files
        )
        local_storage = list((profile_dir / "Default" / "Local Storage").rglob("*")) if (profile_dir / "Default" / "Local Storage").exists() else []
        indexed = list((profile_dir / "Default" / "IndexedDB").rglob("*")) if (profile_dir / "Default" / "IndexedDB").exists() else []
        record(
            "real-chromium-profile-created",
            create.returncode == 0
            and bool(cookie_files)
            and cookie_name_present
            and len(profile_files) >= 5
            and any(path.is_file() for path in local_storage)
            and any(path.is_file() for path in indexed),
            {
                "returncode": create.returncode,
                "stderr": create.stderr.strip()[-500:],
                "profileFiles": len(profile_files),
                "cookieFiles": cookie_files,
                "cookieNamePresent": cookie_name_present,
                "localStorageFiles": sum(1 for p in local_storage if p.is_file()),
                "indexedDbFiles": sum(1 for p in indexed if p.is_file()),
            },
        )

        source_profile = snapshot(profile_dir)
        target = tmp_path / "new-home"
        work = tmp_path / "migration-work"
        official_result = tmp_path / "official-result.json"
        clean_env = {k: v for k, v in os.environ.items() if k != "DEEPZORA_PLUGIN_PUBLIC_KEYS"}
        migrated = run(
            [
                str(migrate),
                "-source", str(old_home),
                "-target", str(target),
                "-work", str(work),
                "-action", "run",
                "-official-repo", str(repo_dir),
                "-official-engine-version", "0.1.0",
                "-official-public-keys", str(pub_path),
                "-official-result", str(official_result),
            ],
            repo,
            clean_env,
        )
        (evidence / "migration-stdout.json").write_text(migrated.stdout)
        (evidence / "migration-stderr.txt").write_text(migrated.stderr)
        migration_doc = json.loads(migrated.stdout) if migrated.returncode == 0 else {}
        official_entries = json.loads(official_result.read_text()) if official_result.exists() else []
        official_ids = sorted(entry["descriptor"]["id"] for entry in official_entries)
        record(
            "migration-completes-with-browser-module",
            migrated.returncode == 0
            and migration_doc.get("stage") == "completed"
            and official_ids == ["official/browser"]
            and migration_doc.get("usage", {}).get("browserProfile") is True,
            {"returncode": migrated.returncode, "stage": migration_doc.get("stage"), "usage": migration_doc.get("usage"), "installed": official_ids, "stderr": migrated.stderr.strip()[-500:]},
        )

        target_profile = target / "browser" / "profile"
        target_snapshot = snapshot(target_profile) if target_profile.exists() else {}
        missing = sorted(set(source_profile) - set(target_snapshot))
        changed = sorted(rel for rel in source_profile if rel in target_snapshot and source_profile[rel] != target_snapshot[rel])
        record(
            "chromium-profile-copied-byte-identical",
            bool(source_profile)
            and not missing
            and not changed
            and snapshot(profile_dir) == source_profile,
            {"sourceFiles": len(source_profile), "targetFiles": len(target_snapshot), "missing": missing[:20], "changed": changed[:20], "sourceUnchanged": snapshot(profile_dir) == source_profile},
        )

        verify = run(
            ["node", str(node_script)],
            repo,
            {**base_env, "DEEPZORA_PROFILE_DIR": str(target_profile), "DEEPZORA_PROFILE_MODE": "verify"},
            timeout=180,
        )
        (evidence / "chrome-profile-verify.log").write_text(verify.stdout + verify.stderr)
        verify_state = last_json_line(verify.stdout)
        record(
            "migrated-chromium-profile-readable-by-chrome",
            verify.returncode == 0
            and verify_state.get("localStorage") == "chromium-local-storage-v1"
            and "chromium-cookie-v1" in str(verify_state.get("cookie", ""))
            and verify_state.get("indexedDb") == "chromium-indexeddb-v1",
            {"returncode": verify.returncode, "state": verify_state, "stderr": verify.stderr.strip()[-500:]},
        )

        lock_path = target / "plugin-center.lock.json"
        packages_path = target / "plugin-packages.json"
        lock = json.loads(lock_path.read_text()) if lock_path.exists() else {}
        packages = json.loads(packages_path.read_text()) if packages_path.exists() else {}
        browser_plugin = next((p for p in packages.get("plugins", []) if p.get("name") == "browser"), None)
        record(
            "browser-module-installed-enabled-and-authorized",
            sorted(e["descriptor"]["id"] for e in lock.get("entries", [])) == ["official/browser"]
            and browser_plugin is not None
            and browser_plugin.get("source") == "plugincenter:official/browser"
            and browser_plugin.get("enabled") is True
            and browser_plugin.get("authorizedTier") == "basic",
            {"lockIds": sorted(e["descriptor"]["id"] for e in lock.get("entries", [])), "browserPlugin": browser_plugin},
        )

        (evidence / "profile-files.json").write_text(json.dumps({"source": source_profile, "target": target_snapshot}, indent=2, sort_keys=True) + "\n")
        result = {
            "scenario": "WP-12-real-chromium-profile-migration",
            "platform": {"system": platform.system(), "release": platform.release(), "machine": platform.machine()},
            "checks": checks,
            "passed": all_ok,
            "note": "Real Google Chrome persistent profile with cookie, localStorage and IndexedDB migrated with automatic official/browser installation; Chrome relaunched on the migrated copy and read all three state markers back.",
        }
        (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n")
        (evidence / "verify.log").write_text("\n".join(logs) + "\n")
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
