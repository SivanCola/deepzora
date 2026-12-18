#!/usr/bin/env python3
"""Verify the shared Rune workbench UI web bundle in headless Chromium."""
from __future__ import annotations

import argparse
import functools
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
    args = ap.parse_args()
    repo = Path(__file__).resolve().parent.parent
    dist = (repo / args.dist).resolve() if not Path(args.dist).is_absolute() else Path(args.dist).resolve()
    evidence = (repo / args.evidence).resolve() if not Path(args.evidence).is_absolute() else Path(args.evidence).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    if not (dist / "index.html").exists() or not (dist / "app_bg.wasm").exists():
        raise SystemExit(f"missing web build in {dist}")
    from playwright.sync_api import sync_playwright

    class Quiet(http.server.SimpleHTTPRequestHandler):
        def log_message(self, *_args):
            pass

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Quiet, directory=str(dist)))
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
            browser.close()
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
    }
    result = {"scenario": "WP-14-workbench-web-smoke", "checks": checks, "passed": all(checks.values()), "data": data}
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
