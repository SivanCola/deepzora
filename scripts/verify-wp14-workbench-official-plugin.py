#!/usr/bin/env python3
"""Verify official signed plugin discovery/plan/install in the shared WASM workbench."""
from __future__ import annotations

import argparse
import json
import os
import queue
import re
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
    parser.add_argument("--evidence", type=Path, default=Path("docs/plans/deepzora-refactor/wp-14/evidence/workbench-official-plugin"))
    parser.add_argument("--browser", choices=("chromium", "chrome", "msedge", "webkit"), default="chromium")
    parser.add_argument("--webkit-executable", type=Path, default=None)
    args = parser.parse_args()
    repo = Path(__file__).resolve().parent.parent
    binary = (args.binary if args.binary.is_absolute() else repo / args.binary).resolve()
    dist = (args.dist if args.dist.is_absolute() else repo / args.dist).resolve()
    evidence = (args.evidence if args.evidence.is_absolute() else repo / args.evidence).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    checks: dict[str, object] = {}
    logs: list[str] = []
    ok_all = True

    def record(name: str, ok: bool, detail: object = "") -> None:
        nonlocal ok_all
        checks[name] = {"ok": bool(ok), "detail": detail}
        line = f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}"
        logs.append(line)
        print(line, file=sys.stdout)
        if not ok:
            ok_all = False

    root = Path(tempfile.mkdtemp(prefix="deepzora-wp14-official-"))
    home = root / "home"
    workspace = root / "workspace"
    user = root / "user"
    repo_dir = root / "official-repo"
    for directory in (home, workspace, user, repo_dir, root / "cache", root / "state", root / "config", root / "xdg-cache"):
        directory.mkdir(parents=True, exist_ok=True)
    fixture_proc = subprocess.run(
        ["go", "run", "./scripts/official-plugin-fixture", str(repo_dir), "resource-only"],
        cwd=repo, text=True, capture_output=True, timeout=180,
    )
    fixture: dict[str, object] = {}
    try:
        fixture = json.loads(fixture_proc.stdout or "{}")
    except json.JSONDecodeError:
        fixture = {}
    record("signed-fixture-generated", fixture_proc.returncode == 0 and bool(fixture.get("publicKey")) and bool(fixture.get("id")), {"stderr": fixture_proc.stderr.strip()[-1000:]})
    (home / "config.toml").write_text(
        'default_model = "wp14-official-fixture/test"\n[desktop]\nlanguage = "en"\ncheck_updates = false\ntelemetry = false\nmetrics = false\n[[providers]]\nname = "wp14-official-fixture"\nkind = "openai"\nbase_url = "http://127.0.0.1:9/v1"\nmodels = ["test"]\napi_key_env = "WP14_OFFICIAL_KEY"\n',
        encoding="utf-8",
    )
    (home / ".env").write_text("WP14_OFFICIAL_KEY=fixture-only\n", encoding="utf-8")
    os.chmod(home / ".env", 0o600)
    env = {
        **os.environ,
        "HOME": str(user),
        "USERPROFILE": str(user),
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_STATE_HOME": str(root / "state"),
        "DEEPZORA_CACHE_HOME": str(root / "cache"),
        "XDG_CACHE_HOME": str(root / "xdg-cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "XDG_CONFIG_HOME": str(root / "config"),
        "DEEPZORA_PERF_KEY": "fixture-only",
        "WP14_OFFICIAL_KEY": "fixture-only",
        "DEEPZORA_PLUGIN_PUBLIC_KEYS": str(fixture.get("publicKey", "")),
    }
    process = subprocess.Popen(
        [str(binary), "web", "--no-open", "--dir", str(workspace), "--ui-dir", str(dist)],
        env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
    )
    lines: queue.Queue[str] = queue.Queue()
    service_log: list[str] = []

    def read_logs():
        assert process.stdout is not None
        for line in process.stdout:
            service_log.append(line)
            lines.put(line)

    threading.Thread(target=read_logs, daemon=True).start()
    deadline = time.monotonic() + 45
    access_url = None
    token = ""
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
            token = urllib.parse.parse_qs(urllib.parse.urlparse(access_url).fragment)["token"][0]
            break
    if not access_url:
        process.terminate()
        record("service-started", False, "".join(service_log)[-2000:])
        (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
        return 1
    record("service-started", True, access_url.replace(token, "<token>"))
    errors: list[str] = []
    sent_frames: list[dict[str, object]] = []
    received_frames: list[dict[str, object]] = []
    page = None
    try:
        from playwright.sync_api import sync_playwright

        with sync_playwright() as playwright:
            if args.browser == "chrome":
                browser = playwright.chromium.launch(headless=True, channel="chrome")
            elif args.browser == "msedge":
                browser = playwright.chromium.launch(headless=True, channel="msedge")
            elif args.browser == "webkit":
                if args.webkit_executable is not None:
                    browser = playwright.webkit.launch(headless=True, executable_path=str(args.webkit_executable))
                else:
                    try:
                        browser = playwright.webkit.launch(headless=True)
                    except Exception:
                        candidates = sorted(Path.home().glob("Library/Caches/ms-playwright/webkit-*/pw_run.sh"))
                        if not candidates:
                            raise
                        browser = playwright.webkit.launch(headless=True, executable_path=str(candidates[-1]))
            else:
                browser = playwright.chromium.launch(headless=True)
            context = browser.new_context(viewport={"width": 960, "height": 760}, device_scale_factor=2)
            page = context.new_page()
            page.on("pageerror", lambda error: errors.append(str(error)))

            def on_socket(socket):
                socket.on("framesent", lambda payload: sent_frames.append(json.loads(str(payload))) if str(payload).strip().startswith("{") else None)
                socket.on("framereceived", lambda payload: received_frames.append(json.loads(str(payload))) if str(payload).strip().startswith("{") else None)

            page.on("websocket", on_socket)

            def wait_text(value: str, timeout: int = 30000) -> None:
                page.wait_for_function("(text) => document.body.innerText.includes(text)", arg=value, timeout=timeout, polling=100)

            def click(name: str, exact: bool = True, timeout: int = 30000) -> None:
                locator = page.get_by_role("button", name=name, exact=exact).first
                locator.wait_for(state="visible", timeout=timeout)
                box = locator.bounding_box()
                if not box:
                    raise RuntimeError(f"button {name!r} has no bounding box")
                page.mouse.click(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
                page.wait_for_timeout(200)

            response = page.goto(access_url, wait_until="load", timeout=60000)
            wait_text("Connected · Deepzora", timeout=60000)
            record("authenticated_web_ui", response is not None and response.status == 200, {"status": response.status if response else None})
            click("Plugins")
            click("Open official plugin center")
            wait_text("Official plugin center")
            source_box = page.get_by_role("textbox", name="Official plugin source", exact=True).bounding_box()
            if not source_box:
                raise RuntimeError("Official plugin source textbox missing")
            page.mouse.click(source_box["x"] + source_box["width"] / 2, source_box["y"] + source_box["height"] / 2)
            page.wait_for_timeout(100)
            page.keyboard.type(str(repo_dir))
            page.wait_for_timeout(100)
            click("Discover official plugins")
            wait_text("Official plugins discovered: 1")
            wait_text("Plan official plugin official/demo")
            page.screenshot(path=str(evidence / "official-discovered.png"))
            discover_frames = [f for f in sent_frames if f.get("method") == "DiscoverOfficialPlugins"]
            record("official_plugins_discovered", bool(discover_frames) and discover_frames[0].get("args") == [str(repo_dir)], discover_frames)
            click("Plan official plugin official/demo")
            wait_text("Official plugin plan ready")
            page.screenshot(path=str(evidence / "official-plan.png"))
            plan_frames = [f for f in sent_frames if f.get("method") == "PlanOfficialPlugin"]
            plan_id = ""
            plan_args = plan_frames[0].get("args", []) if plan_frames else []
            record(
                "official_plan_previewed",
                bool(plan_frames)
                and plan_args[:3] == [str(repo_dir), "official/demo", ""]
                and plan_args[3:] == [False, False],
                plan_frames,
            )
            click("Install official plugin plan")
            wait_text("Official plugin installed")
            wait_text("official-demo")
            page.screenshot(path=str(evidence / "official-installed.png"))
            install_frames = [f for f in sent_frames if f.get("method") == "InstallOfficialPlugin"]
            install_args = install_frames[0].get("args", []) if install_frames else []
            if len(install_args) >= 3:
                plan_id = str(install_args[2])
            expected_name = str(fixture.get("name", "official-demo"))
            state_path = home / "plugin-packages.json"
            state = json.loads(state_path.read_text(encoding="utf-8")) if state_path.exists() else {}
            recorded = next((p for p in state.get("plugins", []) if isinstance(p, dict) and p.get("name") == expected_name), {})
            installed_root = home / "plugins" / expected_name
            record(
                "official_plugin_installed",
                bool(install_frames)
                and install_args[:4] == [str(repo_dir), "official/demo", plan_id, ""]
                and bool(plan_id)
                and install_args[4:] == [False, False]
                and recorded.get("source") == "plugincenter:official/demo"
                and recorded.get("enabled") is True
                and recorded.get("authorizedTier") == "basic"
                and (installed_root / "skills" / "demo" / "SKILL.md").exists()
                and not (installed_root / "bin" / "runner").exists(),
                {"installFrames": install_frames, "recorded": recorded, "installedRoot": str(installed_root)},
            )
            wait_text("Remove plugin official-demo")
            click("Remove plugin official-demo")
            wait_text("Confirm remove plugin official-demo")
            page.screenshot(path=str(evidence / "official-remove-confirm.png"))
            click("Confirm remove plugin official-demo")
            wait_text("Removed plugin official-demo")
            remove_frames = [f for f in sent_frames if f.get("method") == "RemovePlugin"]
            state_after_remove = json.loads(state_path.read_text(encoding="utf-8")) if state_path.exists() else {}
            lock_path = home / "plugin-center.lock.json"
            lock_after_remove = json.loads(lock_path.read_text(encoding="utf-8")) if lock_path.exists() else {}
            record(
                "official_plugin_removed_via_ui",
                bool(remove_frames)
                and isinstance(remove_frames[0].get("args"), list)
                and remove_frames[0]["args"] == [expected_name]
                and all(
                    plugin.get("name") != expected_name
                    for plugin in state_after_remove.get("plugins", [])
                    if isinstance(plugin, dict)
                )
                and "official/demo" in (lock_after_remove.get("removed") or [])
                and not installed_root.exists(),
                {
                    "removeFrames": remove_frames,
                    "stateAfterRemove": state_after_remove,
                    "removed": lock_after_remove.get("removed"),
                    "installed": installed_root.exists(),
                },
            )
            record("no_page_errors", not errors and "#token=" not in page.url, {"errors": errors, "url": page.url.replace(token, "<token>") if token else page.url})
            browser.close()
    except Exception as exc:
        body_tail = ""
        if page is not None:
            try:
                body_tail = page.locator("body").inner_text()[-800:]
            except Exception:
                body_tail = ""
        record("browser_flow", False, {"error": f"{type(exc).__name__}: {exc}", "bodyTail": body_tail, "receivedTail": received_frames[-6:]})
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
    record("service_exited", process.returncode in (0, -15, None), {"returncode": process.returncode})
    redacted = "".join(service_log).replace(token, "<token>") if token else "".join(service_log)
    (evidence / "service.log").write_text(redacted, encoding="utf-8")
    result = {
        "scenario": "WP-14-workbench-shared-web-official-plugin",
        "commit": subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
        "checks": checks,
        "passed": ok_all,
        "fixture": {"id": fixture.get("id"), "name": fixture.get("name"), "version": fixture.get("version")},
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
