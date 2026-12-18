#!/usr/bin/env python3
"""Verify the local CLI Web service runs without Node or Electron on PATH.

This is partial WP-15 evidence: it uses a locally built Go binary and the
shared Rune WASM bundle, not a signed release package. The service process
runs with an empty PATH directory that contains neither node nor electron,
while a real browser loads the authenticated WASM workbench.
"""
from __future__ import annotations

import argparse
import json
import os
import queue
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=Path("bin/deepzora"))
    parser.add_argument("--dist", type=Path, default=Path("desktop-rust/target/wp-14-web-release"))
    parser.add_argument(
        "--evidence",
        type=Path,
        default=Path("docs/plans/deepzora-refactor/wp-15/evidence/no-node-runtime"),
    )
    parser.add_argument("--browser", choices=("chromium", "chrome", "msedge", "webkit"), default="chromium")
    args = parser.parse_args()

    repo = Path(__file__).resolve().parent.parent
    binary = args.binary if args.binary.is_absolute() else (repo / args.binary)
    binary = binary.resolve()
    dist = args.dist if args.dist.is_absolute() else (repo / args.dist)
    dist = dist.resolve()
    evidence = args.evidence if args.evidence.is_absolute() else (repo / args.evidence)
    evidence = evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    if not binary.exists():
        print(f"missing CLI binary {binary}", file=sys.stderr)
        return 2
    for name in ("index.html", "app.js", "app_bg.wasm", "assets.json"):
        if not (dist / name).exists():
            print(f"missing web asset {dist / name}", file=sys.stderr)
            return 2

    root = Path(tempfile.mkdtemp(prefix="deepzora-wp15-node-free-"))
    home = root / "home"
    home.mkdir()
    workspace = root / "workspace"
    workspace.mkdir()
    empty_bin = root / "empty-bin"
    empty_bin.mkdir()
    (home / "config.toml").write_text(
        'default_model = "local/model"\n'
        "[desktop]\n"
        'language = "en"\n'
        "check_updates = false\n"
        "telemetry = false\n"
        "metrics = false\n"
        "[[providers]]\n"
        'name = "local"\n'
        'kind = "openai"\n'
        'base_url = "http://127.0.0.1:9/v1"\n'
        'models = ["model"]\n'
        'api_key_env = "WP15_NO_NODE_KEY"\n',
        encoding="utf-8",
    )
    node_absent = shutil.which("node", path=str(empty_bin)) is None
    electron_absent = shutil.which("electron", path=str(empty_bin)) is None
    env = {
        **os.environ,
        "DEEPZORA_HOME": str(home),
        "XDG_CACHE_HOME": str(root / "cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "XDG_CONFIG_HOME": str(root / "config"),
        "PATH": str(empty_bin),
        "WP15_NO_NODE_KEY": "wp15-local-test-key",
    }
    env.pop("NODE_OPTIONS", None)
    command = [
        str(binary),
        "web",
        "--no-open",
        "--dir",
        str(workspace),
        "--ui-dir",
        str(dist),
    ]
    process = subprocess.Popen(
        command,
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )
    lines: queue.Queue[str] = queue.Queue()
    logs: list[str] = []

    def read_logs() -> None:
        assert process.stdout is not None
        for line in process.stdout:
            logs.append(line)
            lines.put(line)

    threading.Thread(target=read_logs, daemon=True).start()
    access_url = None
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        if process.poll() is not None:
            break
        try:
            line = lines.get(timeout=0.5)
        except queue.Empty:
            continue
        match = re.search(r"Deepzora Web: (http://127\.0\.0\.1:\d+/#token=[a-f0-9]+)", line)
        if match:
            access_url = match.group(1)
            break

    errors: list[str] = []
    page_errors: list[str] = []
    old_assets: list[str] = []
    requests_seen: list[str] = []
    console_warnings: list[str] = []
    connected = False
    canvas_visible = False
    token_stripped = False
    browser_error = ""
    token = ""
    try:
        if not access_url:
            raise RuntimeError("CLI did not print an authenticated access URL: " + "".join(logs))
        token = urllib.parse.parse_qs(urllib.parse.urlparse(access_url).fragment)["token"][0]
        from playwright.sync_api import sync_playwright

        with sync_playwright() as playwright:
            if args.browser == "chromium":
                browser = playwright.chromium.launch(headless=True)
            elif args.browser == "chrome":
                browser = playwright.chromium.launch(headless=True, channel="chrome")
            elif args.browser == "msedge":
                browser = playwright.chromium.launch(headless=True, channel="msedge")
            else:
                try:
                    browser = playwright.webkit.launch(headless=True)
                except Exception:
                    candidates = sorted(
                        Path.home().glob("Library/Caches/ms-playwright/webkit-*/pw_run.sh")
                    )
                    if not candidates:
                        raise
                    browser = playwright.webkit.launch(
                        headless=True, executable_path=str(candidates[-1])
                    )
            context = browser.new_context(viewport={"width": 960, "height": 760})
            page = context.new_page()
            page.on("pageerror", lambda error: page_errors.append(str(error)))
            page.on("console", lambda message: console_warnings.append(f"{message.type}: {message.text}"))

            def on_request(request) -> None:
                requests_seen.append(request.url)
                if urllib.parse.urlparse(request.url).path.startswith("/assets/"):
                    old_assets.append(request.url)

            page.on("request", on_request)
            response = page.goto(access_url, wait_until="load", timeout=60000)
            if response is not None and response.status != 200:
                errors.append(f"page HTTP {response.status}")
            page.wait_for_function(
                "() => document.body.innerText.includes('Connected · Deepzora')",
                timeout=30000,
                polling=100,
            )
            connected = True
            canvas_visible = page.locator("canvas[data-rune-canvas]").count() == 1
            token_stripped = "#token=" not in page.url
            page.wait_for_timeout(300)
            page.screenshot(path=str(evidence / "connected.png"))
            browser.close()
    except Exception as error:
        browser_error = str(error)
    finally:
        try:
            process.terminate()
            process.wait(timeout=20)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait(timeout=5)
        except Exception as error:
            errors.append(f"stop service: {error}")
    exit_code = process.returncode
    all_logs = "".join(logs)
    for secret in (token, "wp15-local-test-key"):
        if secret:
            all_logs = all_logs.replace(secret, "[redacted]")
    (evidence / "service.log").write_text(all_logs, encoding="utf-8")
    # Sanitize the URL in case a future log line prints it before redaction.
    external_requests = [
        url
        for url in requests_seen
        if not url.startswith((access_url or "").split("/#", 1)[0] + "/")
    ]
    checks = {
        "node_and_electron_absent_from_service_path": node_absent and electron_absent,
        "service_starts_without_node_or_electron": bool(access_url) and not browser_error,
        "wasm_workbench_loads_and_connects_without_node": connected
        and canvas_visible
        and token_stripped
        and not page_errors
        and not old_assets
        and not external_requests,
        "service_stops_cleanly": exit_code == 0,
        "no_uncaught_driver_error": not errors and not browser_error,
    }
    result = {
        "scenario": "WP-15-local-cli-without-node-or-electron",
        "browser": args.browser,
        "checks": checks,
        "passed": all(checks.values()),
        "data": {
            "binarySha256": __import__("hashlib").sha256(binary.read_bytes()).hexdigest(),
            "wasmSha256": __import__("hashlib").sha256((dist / "app_bg.wasm").read_bytes()).hexdigest(),
            "servicePath": str(empty_bin),
            "nodeOnServicePath": not node_absent,
            "electronOnServicePath": not electron_absent,
            "connected": connected,
            "canvasVisible": canvas_visible,
            "tokenStripped": token_stripped,
            "pageErrors": page_errors,
            "externalRequests": external_requests,
            "oldReactAssets": old_assets,
            "consoleWarnings": [
                line for line in console_warnings if line.startswith(("warning", "error"))
            ][:12],
            "screenshot": str(evidence / "connected.png"),
            "browserError": browser_error,
            "errors": errors,
            "exitCode": exit_code,
            "releasePackageVerified": False,
            "note": "Local go build binary; signed release packages remain pending.",
        },
    }
    (evidence / "result.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
