#!/usr/bin/env python3
"""Verify docs-organizer in the shared Rust/WASM workbench against the real Go Web service.

Builds the organizer sidecar, installs it through the real CLI into a temporary
home, starts a real deepzora web service with the shared WASM bundle, then
drives the accessibility mirror to trigger /docs-organizer:organize, re-bucket
a document, apply once, repeat apply, and cancel while checking the workspace.
"""
from __future__ import annotations

import argparse
import hashlib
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

EXPECTED_SUMMARY = (
    "# Document organization summary\n\n"
    "## Guides\n- guides/intro.md\n- misc/notes.md\n\n"
    "## Reference\n- reference/api.md\n\n"
    "## Archive\n\n"
)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=Path("bin/deepzora"))
    parser.add_argument("--dist", type=Path, default=Path("desktop-rust/target/wp-14-web-release"))
    parser.add_argument("--evidence", type=Path, default=Path("docs/plans/deepzora-refactor/wp-14/evidence/workbench-organizer"))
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

    for name in ("index.html", "app.js", "app_bg.wasm", "assets.json"):
        if not (dist / name).exists():
            print(f"missing {dist / name}", file=sys.stderr)
            return 2
    if not binary.exists():
        print(f"missing CLI binary {binary}", file=sys.stderr)
        return 2

    root = Path(tempfile.mkdtemp(prefix="deepzora-wp14-organizer-"))
    home = root / "home"
    home.mkdir()
    workspace = root / "workspace"
    workspace.mkdir()
    for rel in ("guides/intro.md", "reference/api.md", "misc/notes.md"):
        target = workspace / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(f"# {rel}\n\nFixture document for the shared web organizer.\n", encoding="utf-8")

    sidecar = root / "bin" / "docs-organizer"
    sidecar.parent.mkdir()
    build = subprocess.run(
        ["go", "build", "-o", str(sidecar), "./examples/docs-organizer"],
        cwd=repo,
        text=True,
        capture_output=True,
    )
    record("build-sidecar", build.returncode == 0 and sidecar.exists(), build.stderr.strip()[-1000:])
    if build.returncode != 0:
        (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
        return 1
    stage = root / "packages" / "docs-organizer"
    shutil.copytree(repo / "examples/docs-organizer/skills", stage / "skills")
    shutil.copy2(repo / "examples/docs-organizer/deepzora-plugin.json", stage / "deepzora-plugin.json")
    (stage / "bin").mkdir()
    shutil.copy2(sidecar, stage / "bin" / "docs-organizer")
    os.chmod(stage / "bin" / "docs-organizer", 0o755)
    (root / "user").mkdir(exist_ok=True)
    installed = home / "plugins" / "docs-organizer" / "bin" / "docs-organizer"
    (home / "config.toml").write_text(
        'default_model = "wp14-organizer-fixture/test"\n'
        "[desktop]\n"
        'language = "en"\n'
        "check_updates = false\n"
        "telemetry = false\n"
        "metrics = false\n"
        'default_tool_approval_mode = "workspace-write"\n'
        "[[providers]]\n"
        'name = "wp14-organizer-fixture"\n'
        'kind = "openai"\n'
        'base_url = "http://127.0.0.1:9/v1"\n'
        'models = ["test"]\n'
        'api_key_env = "WP14_ORGANIZER_KEY"\n',
        encoding="utf-8",
    )
    (home / ".env").write_text("WP14_ORGANIZER_KEY=fixture-only\n", encoding="utf-8")
    os.chmod(home / ".env", 0o600)

    env = {
        **os.environ,
        "HOME": str(root / "user"),
        "USERPROFILE": str(root / "user"),
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_STATE_HOME": str(root / "state"),
        "DEEPZORA_CACHE_HOME": str(root / "cache"),
        "XDG_CACHE_HOME": str(root / "xdg-cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "XDG_CONFIG_HOME": str(root / "config"),
        "WP14_ORGANIZER_KEY": "fixture-only",
    }
    command = [
        str(binary),
        "web",
        "--no-open",
        "--dir",
        str(workspace),
        "--ui-dir",
        str(dist),
    ]
    process = subprocess.Popen(command, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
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
    console: list[str] = []
    sent_frames: list[dict[str, object]] = []
    received_frames: list[dict[str, object]] = []
    screenshots: list[str] = []
    summary_path = workspace / "organize-summary.md"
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
            page.on("console", lambda message: console.append(f"{message.type}: {message.text}"))

            def on_socket(socket):
                socket.on("framesent", lambda payload: sent_frames.append(json.loads(str(payload))) if str(payload).strip().startswith("{") else None)
                socket.on("framereceived", lambda payload: received_frames.append(json.loads(str(payload))) if str(payload).strip().startswith("{") else None)

            page.on("websocket", on_socket)

            def wait_text(value: str, timeout: int = 30000) -> None:
                page.wait_for_function(
                    "(text) => document.body.innerText.includes(text)",
                    arg=value,
                    timeout=timeout,
                    polling=100,
                )

            def click(name: str, exact: bool = True, timeout: int = 30000) -> None:
                locator = page.get_by_role("button", name=name, exact=exact).first
                locator.wait_for(state="visible", timeout=timeout)
                box = locator.bounding_box()
                if not box:
                    raise RuntimeError(f"button {name!r} has no bounding box")
                page.mouse.click(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
                page.wait_for_timeout(200)

            def screenshot(name: str) -> None:
                path = evidence / name
                page.screenshot(path=str(path))
                screenshots.append(name)

            response = page.goto(access_url, wait_until="load", timeout=60000)
            wait_text("Connected · Deepzora", timeout=60000)
            page.screenshot(path=str(evidence / "connected.png"))
            screenshots.append("connected.png")
            record("authenticated_web_ui", response is not None and response.status == 200, {"status": response.status if response else None})

            click("Plugins")
            click("Open plugin install form")
            source_box = page.get_by_role("textbox", name="Plugin source", exact=True).bounding_box()
            if not source_box:
                raise RuntimeError("Plugin source textbox has no bounding box")
            page.mouse.click(source_box["x"] + source_box["width"] / 2, source_box["y"] + source_box["height"] / 2)
            page.wait_for_timeout(100)
            page.keyboard.type(str(stage))
            page.wait_for_timeout(100)
            click("Preview plugin install")
            wait_text("Plugin install plan ready")
            wait_text("Plan hmac-v1:")
            screenshot("plugin-install-plan.png")
            plan_frames = [f for f in sent_frames if f.get("method") == "PlanPluginInstall"]
            record(
                "plugin_install_plan_preview",
                bool(plan_frames)
                and isinstance(plan_frames[0].get("args"), list)
                and plan_frames[0]["args"][0] == str(stage)
                and isinstance(plan_frames[0]["args"][1], dict)
                and plan_frames[0]["args"][1].get("dryRun") is True
                and not installed.exists(),
                plan_frames,
            )
            click("Install plugin plan")
            wait_text("Plugin installed")
            wait_text("Run /docs-organizer:organize")
            wait_text("Run /docs-organizer:apply")
            wait_text("Run /docs-organizer:cancel")
            screenshot("extension-actions.png")
            install_frames = [f for f in sent_frames if f.get("method") == "InstallPlugin"]
            install_plan_id = ""
            if install_frames and isinstance(install_frames[0].get("args"), list) and len(install_frames[0]["args"]) >= 2 and isinstance(install_frames[0]["args"][1], dict):
                install_plan_id = str(install_frames[0]["args"][1].get("planId", ""))
            package_state = {}
            state_path = home / "plugin-packages.json"
            if state_path.exists():
                try:
                    package_state = json.loads(state_path.read_text(encoding="utf-8"))
                except json.JSONDecodeError:
                    package_state = {}
            recorded_plugin = next(
                (
                    plugin
                    for plugin in package_state.get("plugins", [])
                    if isinstance(plugin, dict) and plugin.get("name") == "docs-organizer"
                ),
                {},
            )
            record(
                "plugin_installed_via_ui",
                bool(install_frames)
                and isinstance(install_frames[0].get("args"), list)
                and install_frames[0]["args"][0] == str(stage)
                and install_plan_id.startswith("hmac-v1:")
                and install_frames[0]["args"][1].get("dryRun") is False
                and installed.exists()
                and recorded_plugin.get("enabled") is True
                and recorded_plugin.get("authorizedTier") == "full_trust",
                {"installFrames": install_frames, "recorded": recorded_plugin, "installed": installed.exists()},
            )
            click("Close plugin install form")
            click("Disable")
            wait_text("Plugin docs-organizer updated")
            page.wait_for_function(
                "() => !document.body.innerText.includes('Run /docs-organizer:organize')",
                timeout=30000,
                polling=100,
            )
            click("Enable")
            wait_text("Run /docs-organizer:organize")
            wait_text("Run /docs-organizer:apply")
            wait_text("Run /docs-organizer:cancel")
            screenshot("extension-actions.png")
            record(
                "plugin_toggle_refreshes_extension_actions",
                True,
                "disable hid extension actions; enable restored them",
            )
            wait_text("Extension actions")
            extension_actions_requests = [f for f in sent_frames if f.get("method") == "ExtensionActions"]
            record(
                "extension_actions_listed",
                bool(extension_actions_requests)
                and any(isinstance(f.get("args"), list) and len(f["args"]) >= 1 and isinstance(f["args"][0], str) for f in extension_actions_requests),
                extension_actions_requests,
            )

            click("Run /docs-organizer:organize")
            wait_text("Organizer panel ready with 3 documents.")
            click("Chat", exact=True)
            wait_text("Organize documents")
            wait_text("1. intro.md [Guides]")
            wait_text("2. notes.md [Archive]")
            wait_text("3. api.md [Reference]")
            screenshot("organizer-panel.png")
            record(
                "organize_panel_rendered",
                "Organizer panel ready with 3 documents." in page.locator("body").inner_text(),
                True,
            )

            click("2. notes.md [Archive]")
            wait_text("2. notes.md [Guides]")
            record("panel_bucket_cycled", True, "notes.md Archive -> Guides")

            click("Apply")
            wait_text("Summary written once to organize-summary.md.")
            text_apply = summary_path.read_text(encoding="utf-8") if summary_path.exists() else ""
            sha_apply = hashlib.sha256(text_apply.encode("utf-8")).hexdigest() if summary_path.exists() else ""
            screenshot("organizer-applied.png")
            record(
                "apply_wrote_summary_once",
                summary_path.exists()
                and (summary_path.stat().st_mode & 0o777) == 0o600
                and text_apply == EXPECTED_SUMMARY,
                {"exists": summary_path.exists(), "sha256": sha_apply, "mode": oct(summary_path.stat().st_mode & 0o777) if summary_path.exists() else ""},
            )

            click("Apply")
            wait_text("Summary already exists; no duplicate write.")
            text_repeat = summary_path.read_text(encoding="utf-8") if summary_path.exists() else ""
            record(
                "repeat_apply_no_duplicate",
                text_repeat == EXPECTED_SUMMARY
                and hashlib.sha256(text_repeat.encode("utf-8")).hexdigest() == sha_apply,
                {"sha256": hashlib.sha256(text_repeat.encode("utf-8")).hexdigest() if text_repeat else ""},
            )

            click("Cancel")
            wait_text("Cancelled; no files written.")
            text_cancel = summary_path.read_text(encoding="utf-8") if summary_path.exists() else ""
            record(
                "cancel_no_write",
                text_cancel == EXPECTED_SUMMARY
                and hashlib.sha256(text_cancel.encode("utf-8")).hexdigest() == sha_apply,
                {"sha256": hashlib.sha256(text_cancel.encode("utf-8")).hexdigest() if text_cancel else ""},
            )

            click("Plugins")
            wait_text("Remove plugin docs-organizer")
            click("Remove plugin docs-organizer")
            wait_text("Confirm remove plugin docs-organizer")
            screenshot("plugin-remove-confirm.png")
            click("Confirm remove plugin docs-organizer")
            wait_text("Removed plugin docs-organizer")
            remove_frames = [f for f in sent_frames if f.get("method") == "RemovePlugin"]
            state_after_remove = {}
            if state_path.exists():
                try:
                    state_after_remove = json.loads(state_path.read_text(encoding="utf-8"))
                except json.JSONDecodeError:
                    state_after_remove = {}
            record(
                "plugin_removed_via_ui",
                bool(remove_frames)
                and isinstance(remove_frames[0].get("args"), list)
                and remove_frames[0]["args"] == ["docs-organizer"]
                and all(
                    plugin.get("name") != "docs-organizer"
                    for plugin in state_after_remove.get("plugins", [])
                    if isinstance(plugin, dict)
                )
                and not installed.exists(),
                {"removeFrames": remove_frames, "stateAfterRemove": state_after_remove, "installed": installed.exists()},
            )

            invoke_frames = [f for f in sent_frames if f.get("method") == "InvokeExtensionAction"]
            names = [str(f.get("args", [None, None])[1]) for f in invoke_frames if isinstance(f.get("args"), list) and len(f.get("args")) >= 2]
            apply_frame = next((f for f in invoke_frames if isinstance(f.get("args"), list) and len(f["args"]) >= 3 and f["args"][1] == "/docs-organizer:apply"), {})
            apply_args = apply_frame.get("args", [None, None, None])[2] if isinstance(apply_frame.get("args"), list) and len(apply_frame["args"]) >= 3 else {}
            try:
                apply_items = json.loads(apply_args.get("items", "[]")) if isinstance(apply_args, dict) else []
            except json.JSONDecodeError:
                apply_items = []
            record(
                "invoke_action_command_shapes",
                names == [
                    "/docs-organizer:organize",
                    "/docs-organizer:apply",
                    "/docs-organizer:apply",
                    "/docs-organizer:cancel",
                ]
                and isinstance(apply_args, dict)
                and apply_args.get("surfaceId") == "organizer-panel"
                and any(item.get("id") == "misc/notes.md" and item.get("bucket") == "guides" for item in apply_items if isinstance(item, dict))
                and all(isinstance(f.get("args"), list) and len(f["args"]) >= 3 and isinstance(f["args"][0], str) and f["args"][0] for f in invoke_frames),
                {"names": names, "applyArgs": apply_args, "tabs": [f["args"][0] for f in invoke_frames if isinstance(f.get("args"), list) and f.get("args")]},
            )
            record(
                "no_page_errors_or_failed_assets",
                not errors and "#token=" not in page.url,
                {"errors": errors, "url": page.url.replace(token, "<token>") if token else page.url},
            )
            browser.close()
    except Exception as exc:
        record("browser_flow", False, f"{type(exc).__name__}: {exc}")
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
    record("service_exited", process.returncode in (0, -15, None), {"returncode": process.returncode})
    redacted_log = "".join(service_log).replace(token, "<token>") if token else "".join(service_log)
    (evidence / "service.log").write_text(redacted_log, encoding="utf-8")
    (evidence / "ws-frames.json").write_text(
        json.dumps({"sent": sent_frames, "received": received_frames}, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    result = {
        "scenario": "WP-14-workbench-shared-web-organizer",
        "commit": subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
        "checks": checks,
        "passed": ok_all,
        "screenshots": screenshots,
        "summaryFile": {
            "path": "workspace/organize-summary.md",
            "sha256": hashlib.sha256(summary_path.read_bytes()).hexdigest() if summary_path.exists() else "",
            "bytes": summary_path.stat().st_size if summary_path.exists() else 0,
        },
        "consoleTail": console[-20:],
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    try:
        shutil.rmtree(root)
    except OSError:
        pass
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
