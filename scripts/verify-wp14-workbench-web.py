#!/usr/bin/env python3
"""Verify the shared Rune workbench UI web bundle in headless Chromium."""
from __future__ import annotations

import argparse
import functools
import hashlib
import http.server
import json
import subprocess
import threading
import time
from pathlib import Path


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--dist", default="desktop-rust/target/wp-14-web-release")
    ap.add_argument("--evidence", default="docs/plans/deepzora-refactor/wp-14/evidence/web-smoke")
    ap.add_argument("--screenshot", default="")
    ap.add_argument(
        "--manifest",
        default="docs/plans/deepzora-refactor/wp-14/evidence/web-build.json",
    )
    args = ap.parse_args()
    repo = Path(__file__).resolve().parent.parent
    dist = (repo / args.dist).resolve() if not Path(args.dist).is_absolute() else Path(args.dist).resolve()
    evidence = (repo / args.evidence).resolve() if not Path(args.evidence).is_absolute() else Path(args.evidence).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    if not (dist / "index.html").exists() or not (dist / "app_bg.wasm").exists():
        raise SystemExit(f"missing web build in {dist}")
    assets = json.loads((dist / "assets.json").read_text(encoding="utf-8"))
    bad_assets: list[str] = []
    for entry in assets.get("files", []):
        path = dist / entry["path"]
        if not path.exists():
            bad_assets.append(f"missing:{entry['path']}")
            continue
        raw = path.read_bytes()
        if entry.get("bytes") is not None and len(raw) != entry["bytes"]:
            bad_assets.append(f"size:{entry['path']}")
        if entry.get("sha256") and hashlib.sha256(raw).hexdigest() != entry["sha256"]:
            bad_assets.append(f"sha256:{entry['path']}")
    manifest_path = Path(args.manifest)
    manifest_path = (
        (repo / manifest_path).resolve() if not manifest_path.is_absolute() else manifest_path.resolve()
    )
    manifest_mismatches: list[str] = []
    manifest_entries = 0
    if not manifest_path.exists():
        manifest_mismatches.append(f"missing:{manifest_path}")
    else:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        for name, entry in manifest.get("artifacts", {}).items():
            if name == "screenshot" or not isinstance(entry, dict):
                continue
            manifest_entries += 1
            path = dist / name
            if not path.exists():
                manifest_mismatches.append(f"missing:{name}")
                continue
            raw = path.read_bytes()
            if entry.get("bytes") is not None and len(raw) != entry["bytes"]:
                manifest_mismatches.append(f"bytes:{name}")
            if entry.get("sha256") and hashlib.sha256(raw).hexdigest() != entry["sha256"]:
                manifest_mismatches.append(f"sha256:{name}")
    index_text = (dist / "index.html").read_text(encoding="utf-8")
    offline_refs_ok = (
        "./app.js" in index_text
        and "./app_bg.wasm" in index_text
        and "http://" not in index_text
        and "https://" not in index_text
    )
    from playwright.sync_api import sync_playwright

    class Quiet(http.server.SimpleHTTPRequestHandler):
        def log_message(self, *_args):
            pass

    class Server(http.server.ThreadingHTTPServer):
        # The module loader opens more parallel connections than the stdlib's
        # default backlog of 5; a reset leaves the Rune canvas unmounted.
        request_queue_size = 128

    server = Server(("127.0.0.1", 0), functools.partial(Quiet, directory=str(dist)))
    port = server.server_address[1]
    threading.Thread(target=server.serve_forever, daemon=True).start()
    errors: list[str] = []
    logs: list[str] = []
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch(headless=True)
            page = browser.new_page(viewport={"width": 960, "height": 760}, device_scale_factor=2)
            page.on("pageerror", lambda e: errors.append(str(e)))
            page.on("console", lambda m: logs.append(f"{m.type}: {m.text}"))
            page_requests: list[str] = []
            page_failed_requests: list[str] = []
            page.on("request", lambda request: page_requests.append(request.url))
            page.on("requestfailed", lambda request: page_failed_requests.append(request.url))
            response = page.goto(f"http://127.0.0.1:{port}/", wait_until="load", timeout=120000)
            page.wait_for_selector("canvas[data-rune-canvas]", timeout=120000)
            time.sleep(1.0)
            body = page.locator("body").inner_text()
            data = {
                "httpStatus": response.status if response else None,
                "title": page.title(),
                "canvasCount": page.locator("canvas[data-rune-canvas]").count(),
                "pageErrors": errors,
                "consoleWarnings": [line for line in logs if line.startswith(("warning", "error"))][:12],
                "bodyText": body[:1500],
            }
            if args.screenshot:
                shot = Path(args.screenshot)
                shot = (repo / shot).resolve() if not shot.is_absolute() else shot.resolve()
                shot.parent.mkdir(parents=True, exist_ok=True)
                page.screenshot(path=str(shot))
                data["screenshot"] = str(shot)
            asset_headers = {}
            for name in ("index.html", "app.js", "app_bg.wasm"):
                res = page.request.get(f"http://127.0.0.1:{port}/{name}")
                body = res.body()
                asset_headers[name] = {
                    "status": res.status,
                    "contentType": res.headers.get("content-type", ""),
                    "bytes": len(body),
                    "contentLength": res.headers.get("content-length", ""),
                    "expectedBytes": (dist / name).stat().st_size,
                }
            data["assetHeaders"] = asset_headers
            wasm_resources = page.evaluate(
                """() => performance.getEntriesByType('resource')
                    .filter(entry => entry.name.includes('app_bg.wasm'))
                    .map(entry => ({
                        name: entry.name,
                        transferSize: entry.transferSize,
                        decodedBodySize: entry.decodedBodySize
                    }))"""
            )
            data["wasmResources"] = wasm_resources
            origin_prefix = f"http://127.0.0.1:{port}/"
            data["offlineResources"] = {
                "files": len(assets.get("files", [])),
                "bad": bad_assets,
                "relativeRefsOk": offline_refs_ok,
                "requestCount": len(page_requests),
                "externalRequests": [url for url in page_requests if not url.startswith(origin_prefix)],
                "failedRequests": page_failed_requests,
            }
            browser.close()
            fallback_errors: list[str] = []
            fallback_requests: list[str] = []
            fallback_failed_requests: list[str] = []
            fallback_browser = p.chromium.launch(headless=True, args=["--disable-webgl", "--disable-gpu"])
            fallback_page = fallback_browser.new_page(viewport={"width": 960, "height": 760}, device_scale_factor=2)
            fallback_page.on("pageerror", lambda e: fallback_errors.append(str(e)))
            fallback_page.on("request", lambda request: fallback_requests.append(request.url))
            fallback_page.on("requestfailed", lambda request: fallback_failed_requests.append(request.url))
            fallback_response = fallback_page.goto(f"http://127.0.0.1:{port}/", wait_until="load", timeout=120000)
            fallback_page.wait_for_selector("canvas[data-rune-canvas]", timeout=120000)
            time.sleep(0.5)
            data["softwareFallback"] = {
                "httpStatus": fallback_response.status if fallback_response else None,
                "canvasCount": fallback_page.locator("canvas[data-rune-canvas]").count(),
                "pageErrors": fallback_errors,
                "requestCount": len(fallback_requests),
                "externalRequests": [
                    url for url in fallback_requests if not url.startswith(origin_prefix)
                ],
                "failedRequests": fallback_failed_requests,
            }
            fallback_browser.close()
    finally:
        server.shutdown()
    def deps(pkg: str) -> list[str]:
        proc = subprocess.run(
            ["go", "list", "-deps", pkg], cwd=repo, text=True, capture_output=True, timeout=120,
        )
        if proc.returncode != 0:
            raise RuntimeError(proc.stderr.strip())
        return [line.strip() for line in proc.stdout.splitlines() if line.strip()]

    isolation = {
        "engine": deps("./engine"),
        "slim_engine": deps("./cmd/deepzora-engine"),
        "desktop_service": deps("./desktop/cmd/desktop"),
        "cli": deps("./cmd/deepzora"),
    }
    frontend_pkg = "github.com/SivanCola/deepzora/desktop/frontend"
    isolation_checks = {
        name: frontend_pkg not in deps_list
        for name, deps_list in isolation.items()
        if name != "cli"
    }
    data["frontendDependencyIsolation"] = {
        name: frontend_pkg in deps_list for name, deps_list in isolation.items()
    }
    data["buildManifest"] = {
        "path": str(manifest_path),
        "artifactsChecked": manifest_entries,
        "mismatches": manifest_mismatches,
    }
    checks = {
        "http_200": data["httpStatus"] == 200,
        "rune_canvas_visible": data["canvasCount"] == 1,
        "no_page_errors": not data["pageErrors"],
        "title_deepzora": data["title"] == "Deepzora Workbench",
        "ui_accessible_text": all(
            part in data["bodyText"]
            for part in ("Deepzora Workbench", "Chat", "Diff", "Terminal", "Settings", "Plugins")
        ),
        "sdk_and_desktop_do_not_embed_frontend": all(isolation_checks.values()),
        "slim_engine_has_no_frontend": isolation_checks["slim_engine"],
        "desktop_service_has_no_frontend": isolation_checks["desktop_service"],
        "offline_assets_intact": not bad_assets and offline_refs_ok,
        "build_manifest_matches_artifacts": manifest_entries > 0 and not manifest_mismatches,
        "offline_no_external_requests": (
            data["offlineResources"]["requestCount"] > 0
            and not data["offlineResources"]["externalRequests"]
            and not data["offlineResources"]["failedRequests"]
            and data["softwareFallback"]["requestCount"] > 0
            and not data["softwareFallback"]["externalRequests"]
            and not data["softwareFallback"]["failedRequests"]
        ),
        "mime_types_correct": (
            data["assetHeaders"]["index.html"]["status"] == 200
            and "text/html" in data["assetHeaders"]["index.html"]["contentType"]
            and "javascript" in data["assetHeaders"]["app.js"]["contentType"]
            and "application/wasm" in data["assetHeaders"]["app_bg.wasm"]["contentType"]
        ),
        "large_wasm_served_and_decoded": (
            data["assetHeaders"]["app_bg.wasm"]["status"] == 200
            and data["assetHeaders"]["app_bg.wasm"]["bytes"]
            == data["assetHeaders"]["app_bg.wasm"]["expectedBytes"]
            and data["assetHeaders"]["app_bg.wasm"]["bytes"] > 10 * 1024 * 1024
            and data["assetHeaders"]["app_bg.wasm"]["contentLength"]
            == str(data["assetHeaders"]["app_bg.wasm"]["expectedBytes"])
            and data["assetHeaders"]["app.js"]["bytes"]
            == data["assetHeaders"]["app.js"]["expectedBytes"]
            and data["assetHeaders"]["index.html"]["bytes"]
            == data["assetHeaders"]["index.html"]["expectedBytes"]
            and any(
                entry.get("decodedBodySize", 0)
                >= data["assetHeaders"]["app_bg.wasm"]["expectedBytes"]
                for entry in data["wasmResources"]
            )
        ),
        "software_fallback_canvas_visible": (
            data["softwareFallback"]["httpStatus"] == 200
            and data["softwareFallback"]["canvasCount"] == 1
            and not data["softwareFallback"]["pageErrors"]
        ),
    }
    result = {"scenario": "WP-14-workbench-web-smoke", "checks": checks, "passed": all(checks.values()), "data": data}
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
