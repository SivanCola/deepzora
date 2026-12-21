#!/usr/bin/env python3
"""Verify the WP-11 browser prototype host/browser.* reverse interface.

Two layers:
  * browser_host --self-test: drives BrowserHost directly against the sidecar
    engine and checks grants, tabs, snapshot/act, downloads, screenshots,
    capabilities, viewport, pointer, navigation and error codes.
  * browser_host --bridge: starts the real Go desktop --host-rpc service with a
    deterministic loopback SSE provider and drives browser tools through a full
    turn; every host/browser.* reverse request is answered by BrowserHost.
"""
from __future__ import annotations

import argparse
import base64
import json
import os
import re
import shutil
import struct
import subprocess
import tempfile
import threading
import zlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
CHECKS: dict[str, dict[str, object]] = {}
LOGS: list[str] = []

APP_NAME = "Deepzora Browser Engine"
BUNDLE_ID = "com.deepzora.browser-engine"
HELPER_SUFFIXES = [
    ("", "helper"),
    (" (GPU)", "helper.gpu"),
    (" (Renderer)", "helper.renderer"),
    (" (Plugin)", "helper.plugin"),
    (" (Alerts)", "helper.alerts"),
]
REPLY = "WP11_BROWSER_HOST_DONE"
PROMPT = "BROWSER_HOST_FIXTURE: exercise browser host reverse calls"


def record(name: str, ok: bool, detail: object = "") -> bool:
    CHECKS[name] = {"ok": bool(ok), "detail": detail}
    line = f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}"
    LOGS.append(line)
    print(line, flush=True)
    return bool(ok)


def parse_last_json(stdout: str) -> dict[str, object]:
    for line in reversed(stdout.splitlines()):
        line = line.strip()
        if not line:
            continue
        try:
            parsed = json.loads(line)
        except Exception:
            continue
        if isinstance(parsed, dict):
            return parsed
    return {}


def process_exists(pattern: str) -> list[str]:
    proc = subprocess.run(["pgrep", "-fl", pattern], text=True, capture_output=True)
    return [line for line in proc.stdout.splitlines() if line.strip()]


def plist(title: str, identifier: str, executable: str) -> str:
    return f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>{title}</string>
<key>CFBundleDisplayName</key><string>{title}</string>
<key>CFBundleIdentifier</key><string>{identifier}</string>
<key>CFBundleExecutable</key><string>{executable}</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>0.0.0</string>
<key>CFBundleShortVersionString</key><string>0.0.0</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>LSUIElement</key><string>1</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
"""


def assemble_cef_bundle(repo: Path, dest: Path, evidence: Path) -> Path:
    engine_dir = repo / "desktop-rust/browser-engine"
    main_bin = engine_dir / "target/debug/deepzora-browser-engine"
    helper_bin = engine_dir / "target/debug/deepzora-browser-engine-helper"
    frameworks = sorted(engine_dir.glob("target/debug/build/cef-dll-sys-*/out/cef_macos_aarch64/Chromium Embedded Framework.framework"))
    if not main_bin.is_file() or not helper_bin.is_file() or not frameworks:
        raise RuntimeError(
            f"CEF build artifacts missing: main={main_bin.is_file()} helper={helper_bin.is_file()} frameworks={len(frameworks)}"
        )
    framework = frameworks[-1]
    app = dest / f"{APP_NAME}.app"
    contents = app / "Contents"
    for sub in ("MacOS", "Frameworks", "Resources"):
        (contents / sub).mkdir(parents=True, exist_ok=True)
    shutil.copy2(main_bin, contents / "MacOS" / APP_NAME)
    (contents / "Info.plist").write_text(plist(APP_NAME, BUNDLE_ID, APP_NAME), encoding="utf-8")
    # Keep the assembled prototype bundle self-contained: external symlinks
    # make macOS code-signature validation fail for CEF helper processes.
    framework_dest = contents / "Frameworks" / "Chromium Embedded Framework.framework"
    clone = subprocess.run(["cp", "-cR", str(framework), str(framework_dest)], text=True, capture_output=True)
    if clone.returncode != 0:
        if framework_dest.exists() or framework_dest.is_symlink():
            shutil.rmtree(framework_dest) if framework_dest.is_dir() and not framework_dest.is_symlink() else framework_dest.unlink()
        shutil.copytree(framework, framework_dest, symlinks=True)
    resources = framework / "Resources"
    for name in (
        "icudtl.dat",
        "chrome_100_percent.pak",
        "chrome_200_percent.pak",
        "resources.pak",
        "v8_context_snapshot.arm64.bin",
        "gpu_shader_cache.bin",
    ):
        src = resources / name
        if src.exists():
            shutil.copy2(src, contents / "Resources" / name)
    for suffix, ident_suffix in HELPER_SUFFIXES:
        helper_name = f"{APP_NAME} Helper{suffix}"
        helper_app = contents / "Frameworks" / f"{helper_name}.app"
        (helper_app / "Contents" / "MacOS").mkdir(parents=True, exist_ok=True)
        shutil.copy2(helper_bin, helper_app / "Contents" / "MacOS" / helper_name)
        (helper_app / "Contents" / "Info.plist").write_text(
            plist(helper_name, f"{BUNDLE_ID}.{ident_suffix}", helper_name), encoding="utf-8"
        )
        subprocess.run(["/usr/bin/codesign", "--force", "--sign", "-", str(helper_app)], text=True, capture_output=True)
    subprocess.run(["/usr/bin/codesign", "--force", "--deep", "--sign", "-", str(app)], text=True, capture_output=True)
    (evidence / "cef-bundle.txt").write_text(
        f"app={app}\nmain={contents / 'MacOS' / APP_NAME}\nframework={framework}\nhelpers={len(HELPER_SUFFIXES)}\n",
        encoding="utf-8",
    )
    return contents / "MacOS" / APP_NAME


def png_info(data: bytes) -> dict[str, object]:
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG")
    width, height = struct.unpack(">II", data[16:24])
    offset = 8
    idat = bytearray()
    while offset + 8 <= len(data):
        length = struct.unpack(">I", data[offset:offset + 4])[0]
        kind = data[offset + 4:offset + 8]
        payload = data[offset + 8:offset + 8 + length]
        if kind == b"IDAT":
            idat.extend(payload)
        offset += 12 + length
        if kind == b"IEND":
            break
    raw = zlib.decompress(bytes(idat))
    row_bytes = width * 4
    if len(raw) < (row_bytes + 1) * height:
        raise ValueError("truncated PNG pixels")
    colors = set()
    for y in range(height):
        start = y * (row_bytes + 1)
        if raw[start] != 0:
            raise ValueError("unexpected PNG filter type")
        row = raw[start + 1:start + 1 + row_bytes]
        for x in range(0, row_bytes, 4):
            colors.add(row[x:x + 4])
    return {"width": width, "height": height, "colors": len(colors), "bytes": len(data)}


def text_of(message: dict[str, object]) -> str:
    content = message.get("content")
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(
            str(part.get("text", ""))
            for part in content
            if isinstance(part, dict) and part.get("type") == "text"
        )
    return ""


def find_images(value: object, found: list[str] | None = None) -> list[str]:
    if found is None:
        found = []
    if isinstance(value, dict):
        if value.get("type") == "image_url":
            url = value.get("image_url")
            if isinstance(url, dict) and isinstance(url.get("url"), str):
                found.append(url["url"])
            elif isinstance(url, str):
                found.append(url)
        for child in value.values():
            find_images(child, found)
    elif isinstance(value, list):
        for child in value:
            find_images(child, found)
    return found


class Fixture:
    def __init__(self, workspace: Path, evidence: Path) -> None:
        self.workspace = workspace
        self.evidence = evidence
        self.upload_file = workspace / "upload-fixture.txt"
        self.requests: list[dict[str, object]] = []
        self.capabilities: list[str] = []
        self.tool_results: list[dict[str, object]] = []
        self.screenshot_bytes: bytes | None = None
        self.screenshot_path = ""
        self.download_path = ""
        self.download_content = ""
        self.upload_verified = False
        self.navigation_verified = False
        self.failed = ""
        self.step = 0
        self.lock = threading.Lock()


def parse_refs(tree: str) -> dict[str, str]:
    patterns = {
        "click": r'button "Click me"[^\n]*ref=(e\d+)',
        "textbox": r'textbox "Search"[^\n]*ref=(e\d+)',
        "select": r'combobox "Mode"[^\n]*ref=(e\d+)',
        "upload": r'button "Upload"[^\n]*ref=(e\d+)',
        "download": r'link "Download report"[^\n]*ref=(e\d+)',
    }
    refs: dict[str, str] = {}
    for key, pattern in patterns.items():
        match = re.search(pattern, tree)
        if match:
            refs[key] = match.group(1)
    return refs


def parse_token(text: str) -> str:
    match = re.search(r"documentToken:\s*(\S+)", text)
    if not match:
        raise AssertionError(f"snapshot result has no documentToken: {text!r}")
    return match.group(1)


def make_handler(fixture: Fixture):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: object) -> None:
            return

        def do_GET(self) -> None:
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"data": [{"id": "test", "object": "model"}]}).encode())

        def do_POST(self) -> None:
            length = int(self.headers.get("Content-Length", "0"))
            payload = json.loads(self.rfile.read(length).decode("utf-8"))
            messages = payload.get("messages") if isinstance(payload, dict) else []
            if not isinstance(messages, list):
                messages = []
            user_text = ""
            for message in messages:
                if not isinstance(message, dict) or message.get("role") != "user":
                    continue
                text = text_of(message)
                if text and PROMPT in text:
                    user_text = text
                    break
            tool_messages = [message for message in messages if isinstance(message, dict) and message.get("role") == "tool"]
            last_result = text_of(tool_messages[-1]) if tool_messages else ""
            tool_names = []
            for item in payload.get("tools", []) if isinstance(payload, dict) else []:
                name = (item or {}).get("function", {}).get("name")
                if name:
                    tool_names.append(name)

            capability = ""
            args: dict[str, object] = {}
            final_text = ""
            try:
                with fixture.lock:
                    step = fixture.step
                    fixture.step += 1
                    fixture.requests.append(
                        {
                            "index": len(fixture.requests),
                            "step": step,
                            "useCapabilityTool": "use_capability" in tool_names,
                            "browserTools": [name for name in tool_names if "browser" in name],
                            "userText": user_text,
                        }
                    )
                    if "use_capability" not in tool_names:
                        raise AssertionError("provider request has no use_capability tool")
                    if step == 0:
                        capability = "browser_open"
                        args = {"operationId": "open-fixture", "url": "https://deepzora.test/docs", "temporary": True}
                    elif step == 1:
                        match = re.search(r"opened tab ([^: ]+):", last_result)
                        if not match:
                            raise AssertionError(f"open result: {last_result!r}")
                        tab_id = match.group(1)
                        fixture.tab_id = tab_id
                        capability = "browser_snapshot"
                        args = {"tabId": tab_id}
                    elif step == 2:
                        token = parse_token(last_result)
                        refs = parse_refs(last_result)
                        if set(refs) != {"click", "textbox", "select", "upload", "download"}:
                            raise AssertionError(f"initial snapshot refs: {refs!r}\n{last_result}")
                        if "heading \"Deepzora Browser\"" not in last_result:
                            raise AssertionError(f"initial snapshot missing heading: {last_result!r}")
                        fixture.refs = refs
                        capability = "browser_click"
                        args = {"operationId": "click-1", "tabId": fixture.tab_id, "documentToken": token, "ref": refs["click"]}
                    elif step == 3:
                        if not last_result.startswith("executed:"):
                            raise AssertionError(f"click result: {last_result!r}")
                        capability = "browser_snapshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 4:
                        if "[pressed]" not in last_result:
                            raise AssertionError(f"snapshot after click missing pressed: {last_result!r}")
                        token = parse_token(last_result)
                        capability = "browser_type"
                        args = {"operationId": "type-1", "tabId": fixture.tab_id, "documentToken": token,
                                "ref": fixture.refs["textbox"], "text": "hello", "submit": True}
                    elif step == 5:
                        if not last_result.startswith("executed:"):
                            raise AssertionError(f"type result: {last_result!r}")
                        capability = "browser_snapshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 6:
                        if '[value="hello"]' not in last_result or "[submitted]" not in last_result:
                            raise AssertionError(f"snapshot after type: {last_result!r}")
                        token = parse_token(last_result)
                        capability = "browser_select"
                        args = {"operationId": "select-1", "tabId": fixture.tab_id, "documentToken": token,
                                "ref": fixture.refs["select"], "options": ["Beta"]}
                    elif step == 7:
                        if not last_result.startswith("executed:"):
                            raise AssertionError(f"select result: {last_result!r}")
                        capability = "browser_snapshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 8:
                        if '[value="Beta"]' not in last_result:
                            raise AssertionError(f"snapshot after select: {last_result!r}")
                        token = parse_token(last_result)
                        capability = "browser_upload"
                        args = {"operationId": "upload-1", "tabId": fixture.tab_id, "documentToken": token,
                                "ref": fixture.refs["upload"], "files": [str(fixture.upload_file)]}
                    elif step == 9:
                        if not last_result.startswith("executed:") or "upload 1 file" not in last_result:
                            raise AssertionError(f"upload result: {last_result!r}")
                        capability = "browser_snapshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 10:
                        if "[files=1]" not in last_result:
                            raise AssertionError(f"snapshot after upload: {last_result!r}")
                        fixture.upload_verified = True
                        token = parse_token(last_result)
                        capability = "browser_click"
                        args = {"operationId": "download-1", "tabId": fixture.tab_id, "documentToken": token,
                                "ref": fixture.refs["download"]}
                    elif step == 11:
                        if not last_result.startswith("executed:"):
                            raise AssertionError(f"download-link click result: {last_result!r}")
                        capability = "browser_download"
                        args = {"tabId": fixture.tab_id, "waitSeconds": 2}
                    elif step == 12:
                        match = re.search(r"download (dl-\d+): (completed) (\S+) -> (.*?) \((\d+) bytes\)", last_result)
                        if not match:
                            raise AssertionError(f"download result: {last_result!r}")
                        download_id, state, url, path, size = match.groups()
                        if download_id != "dl-1" or state != "completed" or not url.endswith("/download/deepzora-report-1.txt"):
                            raise AssertionError(f"download fields: {match.groups()!r}")
                        content = Path(path).read_text(encoding="utf-8")
                        expected = "WP11 browser download 1 from https://deepzora.test/docs\n"
                        if content != expected or int(size) != len(expected.encode()):
                            raise AssertionError(f"download file mismatch: {path} bytes={size} content={content!r}")
                        fixture.download_path = path
                        fixture.download_content = content
                        capability = "browser_screenshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 13:
                        if "image/png" not in last_result or "observationToken:" not in last_result:
                            raise AssertionError(f"screenshot result: {last_result!r}")
                        saved = re.search(r"saved at (\S+)", last_result)
                        if not saved:
                            raise AssertionError(f"screenshot result has no path: {last_result!r}")
                        fixture.screenshot_path = saved.group(1)
                        data_urls = [url for url in find_images(payload) if url.startswith("data:image/png;base64,")]
                        if not data_urls:
                            raise AssertionError("provider received no structured screenshot image")
                        data = base64.b64decode(data_urls[0].split(",", 1)[1])
                        info = png_info(data)
                        if info["width"] != 480 or info["height"] != 320 or info["colors"] < 3:
                            raise AssertionError(f"provider screenshot PNG: {info!r}")
                        if Path(fixture.screenshot_path).read_bytes() != data:
                            raise AssertionError("provider PNG differs from host screenshot file")
                        fixture.screenshot_bytes = data
                        capability = "browser_navigate"
                        args = {"operationId": "nav-url", "tabId": fixture.tab_id, "action": "url",
                                "url": "https://deepzora.test/second"}
                    elif step == 14:
                        if "navigated (url)" not in last_result or "https://deepzora.test/second" not in last_result:
                            raise AssertionError(f"navigate url result: {last_result!r}")
                        capability = "browser_snapshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 15:
                        if "url: https://deepzora.test/second" not in last_result:
                            raise AssertionError(f"snapshot second: {last_result!r}")
                        capability = "browser_navigate"
                        args = {"operationId": "nav-back", "tabId": fixture.tab_id, "action": "back"}
                    elif step == 16:
                        if "navigated (back)" not in last_result or "https://deepzora.test/docs" not in last_result:
                            raise AssertionError(f"navigate back result: {last_result!r}")
                        capability = "browser_snapshot"
                        args = {"tabId": fixture.tab_id}
                    elif step == 17:
                        if "url: https://deepzora.test/docs" not in last_result:
                            raise AssertionError(f"snapshot back: {last_result!r}")
                        capability = "browser_navigate"
                        args = {"operationId": "nav-forward", "tabId": fixture.tab_id, "action": "forward"}
                    elif step == 18:
                        if "navigated (forward)" not in last_result or "https://deepzora.test/second" not in last_result:
                            raise AssertionError(f"navigate forward result: {last_result!r}")
                        capability = "browser_navigate"
                        args = {"operationId": "nav-reload", "tabId": fixture.tab_id, "action": "reload"}
                    elif step == 19:
                        if "navigated (reload)" not in last_result or "https://deepzora.test/second" not in last_result:
                            raise AssertionError(f"navigate reload result: {last_result!r}")
                        fixture.navigation_verified = True
                        final_text = REPLY
                    else:
                        raise AssertionError(f"unexpected provider step {step}: {last_result!r}")
                    if capability:
                        fixture.capabilities.append(capability)
                        fixture.tool_results.append({"step": step, "capability": capability, "result": last_result})
            except Exception as error:  # noqa: BLE001
                fixture.failed = f"step {step}: {error}"
                self.send_response(500)
                self.send_header("Content-Type", "text/plain")
                self.end_headers()
                self.wfile.write(str(error).encode("utf-8"))
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def emit(delta: object, finish: str | None = None) -> None:
                chunk = json.dumps({"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]})
                self.wfile.write(("data: " + chunk + "\n\n").encode("utf-8"))
                self.wfile.flush()

            if final_text:
                emit({"content": final_text}, "stop")
            else:
                emit(
                    {
                        "tool_calls": [
                            {
                                "index": 0,
                                "id": f"browser-host-fixture-{step}",
                                "type": "function",
                                "function": {
                                    "name": "use_capability",
                                    "arguments": json.dumps(
                                        {
                                            "action": "call",
                                            "capability_id": f"tool:{capability}",
                                            "arguments": args,
                                        }
                                    ),
                                },
                            }
                        ]
                    },
                    "tool_calls",
                )
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    return Handler


def write_plugin_fixture(home: Path) -> None:
    browser_root = home / "plugins" / "browser"
    (browser_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
    (browser_root / "skills").mkdir(parents=True, exist_ok=True)
    (browser_root / ".codex-plugin" / "plugin.json").write_text(
        json.dumps(
            {
                "name": "browser",
                "version": "0.1.0",
                "description": "WP-11 browser host module fixture",
                "skills": "./skills/",
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    (home / "plugin-packages.json").write_text(
        json.dumps(
            {
                "version": 1,
                "plugins": [
                    {
                        "name": "browser",
                        "source": "plugincenter:official/browser",
                        "root": "plugins/browser",
                        "version": "0.1.0",
                        "description": "WP-11 browser host module fixture",
                        "manifestKind": "codex",
                        "enabled": True,
                    }
                ],
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    (home / "plugin-center.lock.json").write_text(
        json.dumps(
            {
                "version": 1,
                "entries": [
                    {
                        "descriptor": {
                            "schemaVersion": 1,
                            "id": "official/browser",
                            "name": "browser",
                            "version": "0.1.0",
                            "description": "WP-11 browser host module fixture",
                            "platform": "darwin",
                            "arch": "arm64",
                            "engineVersion": ">=0.0.0",
                            "hostProtocol": "2",
                            "digest": "sha256:" + "0" * 64,
                            "signature": "fixture",
                        },
                        "enabled": True,
                    }
                ],
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(REPO))
    parser.add_argument("--evidence", default="")
    parser.add_argument("--backend", choices=("synthetic", "cef"), default="synthetic")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    backend_name = "synthetic-windowless" if args.backend == "synthetic" else "cef-windowless"
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-11/evidence/browser-host" / args.backend
    )
    evidence.mkdir(parents=True, exist_ok=True)
    cargo_env = {**os.environ, "CARGO_NET_OFFLINE": "true", "CMAKE_BUILD_PARALLEL_LEVEL": "8"}
    engine_dir = repo / "desktop-rust/browser-engine"

    engine_args = ["cargo", "build", "--offline", "--manifest-path", "Cargo.toml"]
    if args.backend == "cef":
        engine_args += ["--features", "cef", "--bins"]
    engine_build = subprocess.run(engine_args, cwd=engine_dir, env=cargo_env, text=True, capture_output=True)
    (evidence / "engine-build.log").write_text(engine_build.stdout + engine_build.stderr, encoding="utf-8")
    engine_bin = engine_dir / "target/debug/deepzora-browser-engine"
    record("build-browser-engine", engine_build.returncode == 0 and engine_bin.is_file(), engine_build.stderr.strip()[-1500:])

    example_build = subprocess.run(
        ["cargo", "build", "--offline", "-p", "browser-pane", "--example", "browser_host"],
        cwd=repo / "desktop-rust",
        env=cargo_env,
        text=True,
        capture_output=True,
    )
    (evidence / "example-build.log").write_text(example_build.stdout + example_build.stderr, encoding="utf-8")
    record("build-browser-host-example", example_build.returncode == 0, example_build.stderr.strip()[-1500:])
    example = repo / "desktop-rust/target/debug/examples/browser_host"
    if not all(entry["ok"] for entry in CHECKS.values()):
        (evidence / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
        (evidence / "result.json").write_text(json.dumps({"ok": False, "checks": CHECKS}, indent=2) + "\n", encoding="utf-8")
        return 1

    with tempfile.TemporaryDirectory(prefix="wp11h-", dir="/tmp") as tmp_name:
        tmp = Path(tmp_name)
        if args.backend == "cef":
            try:
                engine_exec = assemble_cef_bundle(repo, tmp / "bundle", evidence)
                record("assemble-cef-bundle", engine_exec.is_file(), str(engine_exec))
            except Exception as error:  # noqa: BLE001
                record("assemble-cef-bundle", False, str(error))
                engine_exec = engine_bin
        else:
            engine_exec = engine_bin
        run_env = {**os.environ, "DEEPZORA_BROWSER_BACKEND": args.backend}
        socket = tmp / "engine.sock"
        self_proc = subprocess.run(
            [str(example), "--self-test", str(engine_exec), str(socket)],
            cwd=repo,
            env=run_env,
            text=True,
            capture_output=True,
            timeout=180,
        )
        (evidence / "self-test-stdout.txt").write_text(self_proc.stdout, encoding="utf-8")
        (evidence / "self-test-stderr.txt").write_text(self_proc.stderr, encoding="utf-8")
        summary = parse_last_json(self_proc.stdout)
        (evidence / "self-test-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        checks = summary.get("checks") or {}
        failed = summary.get("failed") or []
        record(
            "self-test-exit-zero",
            self_proc.returncode == 0 and summary.get("ok") is True and not failed and bool(checks),
            {"exit": self_proc.returncode, "failed": failed, "error": summary.get("error"), "checks": len(checks)},
        )
        record(
            "self-test-backend-and-process",
            summary.get("backend") == backend_name
            and summary.get("protocolVersion") == 1
            and isinstance(summary.get("enginePid"), int)
            and summary.get("enginePid") not in (0, summary.get("clientPid")),
            {"backend": summary.get("backend"), "enginePid": summary.get("enginePid"), "clientPid": summary.get("clientPid")},
        )
        failed_checks = [name for name, entry in checks.items() if not entry.get("ok")]
        record("self-test-all-checks", bool(checks) and not failed_checks, {"count": len(checks), "failed": failed_checks})
        artifacts = summary.get("artifacts") or {}
        viewport_shot = artifacts.get("screenshotViewport") or {}
        viewport_shot_path = Path(str(viewport_shot.get("path", "")))
        viewport_png = None
        if viewport_shot_path.is_file():
            try:
                viewport_png = png_info(viewport_shot_path.read_bytes())
            except Exception as error:  # noqa: BLE001
                viewport_png = {"error": str(error)}
        record(
            "self-test-screenshot-png",
            isinstance(viewport_png, dict)
            and viewport_png.get("width") == 480
            and viewport_png.get("height") == 320
            and int(viewport_png.get("colors", 0)) >= 3,
            {"screenshot": viewport_shot, "png": viewport_png},
        )
        if args.backend == "synthetic":
            element_shot = artifacts.get("screenshotElement") or {}
            element_path = Path(str(element_shot.get("path", "")))
            element_png = None
            if element_path.is_file():
                try:
                    element_png = png_info(element_path.read_bytes())
                except Exception as error:  # noqa: BLE001
                    element_png = {"error": str(error)}
            record(
                "self-test-element-screenshot",
                isinstance(element_png, dict) and element_png.get("width") == 176 and element_png.get("height") == 44,
                {"screenshot": element_shot, "png": element_png},
            )
            download = artifacts.get("download") or {}
            download_path = Path(str(download.get("path", "")))
            download_text = download_path.read_text(encoding="utf-8") if download_path.is_file() else ""
            expected_download = "WP11 browser download 1 from https://deepzora.test/docs\n"
            record(
                "self-test-download-artifact",
                download.get("state") == "completed"
                and download.get("bytes") == len(expected_download.encode())
                and download_text == expected_download,
                {"download": download, "content": download_text},
            )
            if download_path.is_file():
                (evidence / "download-report.txt").write_text(download_text, encoding="utf-8")
        shutdown = summary.get("shutdown") or {}
        record(
            "self-test-shutdown-clean",
            shutdown.get("completed") is True
            and shutdown.get("exitCode") == 0
            and shutdown.get("killed") is False
            and "panic" not in str(shutdown.get("stderr", "")).lower(),
            shutdown,
        )
        leftovers = process_exists(str(socket))
        record("self-test-engine-exited", not leftovers, leftovers)
        if args.backend == "cef":
            helper_leftovers = process_exists(f"{APP_NAME} Helper")
            record("self-test-cef-helpers-exited", not helper_leftovers, helper_leftovers)

        if args.backend == "synthetic":
            host_bin = tmp / "deepzora-desktop"
            go_build = subprocess.run(
                ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
                cwd=repo,
                text=True,
                capture_output=True,
            )
            (evidence / "go-build.log").write_text(go_build.stderr, encoding="utf-8")
            record("build-go-host", go_build.returncode == 0 and host_bin.is_file(), go_build.stderr.strip()[-1500:])
            if go_build.returncode != 0:
                record("bridge-skipped", False, "go host build failed")
            else:
                home = tmp / "home"
                state = tmp / "state"
                cache = tmp / "cache"
                user = tmp / "user"
                workspace = tmp / "workspace"
                xdg_config = tmp / "xdg-config"
                xdg_cache = tmp / "xdg-cache"
                for directory in (home, state, cache, user, workspace, xdg_config, xdg_cache):
                    directory.mkdir(parents=True, exist_ok=True)
                write_plugin_fixture(home)
                fixture = Fixture(workspace, evidence)
                fixture.upload_file.write_text("wp11 browser upload fixture\n", encoding="utf-8")
                server = ThreadingHTTPServer(("127.0.0.1", 0), make_handler(fixture))
                thread = threading.Thread(target=server.serve_forever, daemon=True)
                thread.start()
                (home / "config.toml").write_text(
                    'default_model = "wp11-browser-fixture/test"\n'
                    "[desktop]\n"
                    'language = "en"\n'
                    "check_updates = false\n"
                    "telemetry = false\n"
                    "metrics = false\n"
                    'default_tool_approval_mode = "workspace-write"\n'
                    "[[providers]]\n"
                    'name = "wp11-browser-fixture"\n'
                    'kind = "openai"\n'
                    f'base_url = "http://127.0.0.1:{server.server_address[1]}/v1"\n'
                    'models = ["test"]\n'
                    'api_key_env = "WP11_BROWSER_KEY"\n'
                    "[providers.model_overrides.test]\n"
                    "vision = true\n",
                    encoding="utf-8",
                )
                (home / ".env").write_text("WP11_BROWSER_KEY=fixture-only\n", encoding="utf-8")
                os.chmod(home / ".env", 0o600)
                env = {key: value for key, value in os.environ.items() if not key.startswith("DEEPZORA_")}
                env.update(
                    {
                        "HOME": str(user),
                        "USERPROFILE": str(user),
                        "DEEPZORA_HOME": str(home),
                        "DEEPZORA_STATE_HOME": str(state),
                        "DEEPZORA_CACHE_HOME": str(cache),
                        "XDG_CONFIG_HOME": str(xdg_config),
                        "XDG_CACHE_HOME": str(xdg_cache),
                        "WP11_BROWSER_KEY": "fixture-only",
                    }
                )
                bridge_socket = tmp / "bridge.sock"
                try:
                    proc = subprocess.run(
                        [
                            str(example),
                            "--bridge",
                            str(host_bin),
                            str(home),
                            str(workspace),
                            str(engine_exec),
                            str(bridge_socket),
                            PROMPT,
                            REPLY,
                        ],
                        cwd=repo,
                        env=env,
                        text=True,
                        capture_output=True,
                        timeout=240,
                    )
                finally:
                    server.shutdown()
                    server.server_close()
                (evidence / "bridge-stdout.txt").write_text(proc.stdout, encoding="utf-8")
                (evidence / "bridge-stderr.txt").write_text(proc.stderr, encoding="utf-8")
                native_build = subprocess.run(
                    ["cargo", "build", "--offline", "-p", "deepzora-desktop-app"],
                    cwd=repo / "desktop-rust",
                    env=cargo_env,
                    text=True,
                    capture_output=True,
                )
                record("build-native-app", native_build.returncode == 0, native_build.stderr.strip()[-1500:])
                native_bin = repo / "desktop-rust/target/debug/deepzora-native"
                if native_build.returncode == 0 and native_bin.is_file():
                    native_proc = subprocess.run(
                        [
                            str(native_bin),
                            "--host",
                            str(host_bin),
                            "--home",
                            str(home),
                            "--smoke",
                            "--smoke-timeout",
                            "25",
                            "--browser-engine",
                            str(engine_exec),
                        ],
                        cwd=repo,
                        env=env,
                        text=True,
                        capture_output=True,
                        timeout=90,
                    )
                    (evidence / "native-smoke-stdout.txt").write_text(native_proc.stdout, encoding="utf-8")
                    (evidence / "native-smoke-stderr.txt").write_text(native_proc.stderr, encoding="utf-8")
                    native_summary = parse_last_json(native_proc.stdout)
                    calls = native_summary.get("reverseCalls") or []
                    leftover = process_exists("deepzora-browser-engine")
                    record(
                        "native-app-browser-smoke",
                        native_proc.returncode == 0
                        and native_summary.get("ok") is True
                        and native_summary.get("mode") == "smoke"
                        and all(call.get("ok") is True for call in calls if isinstance(call, dict))
                        and not leftover,
                        {"exit": native_proc.returncode, "summary": native_summary, "leftover": leftover},
                    )
                else:
                    record("native-app-browser-smoke", False, "native app build failed")
                bridge = parse_last_json(proc.stdout)
                (evidence / "bridge-summary.json").write_text(
                    json.dumps(bridge, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
                )
                (evidence / "provider-requests.json").write_text(
                    json.dumps(
                        {"requests": fixture.requests, "capabilities": fixture.capabilities, "tools": fixture.tool_results},
                        ensure_ascii=False,
                        indent=2,
                    )
                    + "\n",
                    encoding="utf-8",
                )
                record(
                    "bridge-exit-zero",
                    proc.returncode == 0 and bridge.get("ok") is True and not fixture.failed,
                    {"exit": proc.returncode, "fixtureFailed": fixture.failed, "bridgeError": bridge.get("error"), "stderrTail": proc.stderr.strip()[-1200:]},
                )
                contract = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
                protocol = int(re.search(r"PROTOCOL_VERSION: i64 = (\d+);", contract).group(1))
                digest = re.search(r'CONTRACT_DIGEST: &str = "([^"]+)";', contract).group(1)
                hello = bridge.get("hello") or {}
                record(
                    "bridge-hello",
                    hello.get("protocolVersion") == protocol
                    and hello.get("contractDigest") == digest
                    and str(hello.get("runtimeGeneration", "")).startswith("g-"),
                    hello,
                )
                modules = bridge.get("modules") or []
                browser_module = next((m for m in modules if isinstance(m, dict) and m.get("id") == "browser"), {})
                record(
                    "bridge-browser-module-enabled",
                    browser_module.get("installed") is True
                    and browser_module.get("enabled") is True
                    and browser_module.get("source") == "plugincenter:official/browser",
                    browser_module or modules,
                )
                turn = bridge.get("turn") or {}
                record(
                    "bridge-turn-replied",
                    turn.get("replySeen") is True
                    and turn.get("runningSeen") is True
                    and turn.get("historyBytes", 0) > 0,
                    {"turn": turn},
                )
                reverse_calls = bridge.get("reverseCalls") or []
                browser_reverse = [call for call in reverse_calls if isinstance(call, dict) and str(call.get("method", "")).startswith("host/browser.")]
                browser_methods = sorted({call.get("method") for call in browser_reverse})
                counts = bridge.get("browserCallCounts") or {}
                record(
                    "bridge-browser-reverse-calls",
                    all(call.get("ok") is True for call in browser_reverse)
                    and {
                        "host/browser.grant",
                        "host/browser.tabs.open",
                        "host/browser.snapshot",
                        "host/browser.act",
                        "host/browser.screenshot",
                        "host/browser.downloads",
                        "host/browser.tabs.navigate",
                    }.issubset(set(browser_methods))
                    and counts.get("host/browser.grant", 0) >= 1
                    and counts.get("host/browser.tabs.open", 0) >= 1
                    and counts.get("host/browser.snapshot", 0) >= 7
                    and counts.get("host/browser.act", 0) >= 5
                    and counts.get("host/browser.screenshot", 0) >= 1
                    and counts.get("host/browser.downloads", 0) >= 1
                    and counts.get("host/browser.tabs.navigate", 0) >= 4,
                    {"methods": browser_methods, "counts": counts, "browserCalls": bridge.get("browserCalls")},
                )
                expected_caps = [
                    "browser_open", "browser_snapshot", "browser_click", "browser_snapshot",
                    "browser_type", "browser_snapshot", "browser_select", "browser_snapshot",
                    "browser_upload", "browser_snapshot", "browser_click", "browser_download",
                    "browser_screenshot", "browser_navigate", "browser_snapshot",
                    "browser_navigate", "browser_snapshot", "browser_navigate", "browser_navigate",
                ]
                record(
                    "bridge-provider-sequence",
                    fixture.capabilities == expected_caps and not fixture.failed,
                    {"capabilities": fixture.capabilities, "expected": expected_caps, "failed": fixture.failed, "requests": len(fixture.requests)},
                )
                shot_bytes = fixture.screenshot_bytes or b""
                shot_info = None
                if shot_bytes:
                    try:
                        shot_info = png_info(shot_bytes)
                    except Exception as error:  # noqa: BLE001
                        shot_info = {"error": str(error)}
                record(
                    "bridge-provider-screenshot",
                    isinstance(shot_info, dict)
                    and shot_info.get("width") == 480
                    and shot_info.get("height") == 320
                    and int(shot_info.get("colors", 0)) >= 3
                    and bool(fixture.screenshot_path)
                    and Path(fixture.screenshot_path).is_file(),
                    {"png": shot_info, "path": fixture.screenshot_path},
                )
                if shot_bytes:
                    (evidence / "provider-browser.png").write_bytes(shot_bytes)
                expected_download = "WP11 browser download 1 from https://deepzora.test/docs\n"
                record(
                    "bridge-download",
                    bool(fixture.download_path)
                    and Path(fixture.download_path).is_file()
                    and fixture.download_content == expected_download,
                    {"path": fixture.download_path, "content": fixture.download_content},
                )
                if fixture.download_path and Path(fixture.download_path).is_file():
                    (evidence / "download-report.txt").write_text(fixture.download_content, encoding="utf-8")
                record(
                    "bridge-upload-and-navigation",
                    fixture.upload_verified is True and fixture.navigation_verified is True,
                    {"uploadVerified": fixture.upload_verified, "navigationVerified": fixture.navigation_verified},
                )
                host_shutdown = bridge.get("hostShutdown") or {}
                result = host_shutdown.get("result") or {}
                record(
                    "bridge-host-shutdown",
                    result.get("completed") is True
                    and result.get("phase") == "completed"
                    and result.get("outcome") == "success"
                    and host_shutdown.get("exitCode") == 0
                    and "panic" not in str(host_shutdown.get("stderr", "")).lower(),
                    host_shutdown,
                )
                surface = bridge.get("surface") or {}
                record(
                    "bridge-surface-frames",
                    surface.get("frames", 0) >= 1
                    and surface.get("lastError") is None
                    and bool(surface.get("lastFrameHash")),
                    surface,
                )
                leftovers = process_exists(str(bridge_socket))
                record("bridge-engine-exited", not leftovers, leftovers)
        else:
            record("bridge-skipped-cef-limitation", True, "CEF prototype backend has no DOM snapshot/actions; bridge is exercised on the synthetic backend")

    ok = all(entry["ok"] for entry in CHECKS.values())
    result = {
        "ok": ok,
        "backend": backend_name,
        "passed": sum(1 for entry in CHECKS.values() if entry["ok"]),
        "total": len(CHECKS),
        "checks": CHECKS,
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
    print(f"{'PASS' if ok else 'FAIL'}: {result['passed']}/{result['total']} checks ({backend_name})")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
