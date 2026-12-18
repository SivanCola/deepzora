#!/usr/bin/env python3
"""Record baseline Web denial and cancellation scenarios with a local streaming fixture.

Usage: python3 scripts/refactor-baseline-web.py bin/deepzora --evidence DIR

No real credentials or provider calls: the fixture server runs on 127.0.0.1 and only
serves deterministic streams for DENY_WRITE, CANCEL_STREAM and AFTER_CANCEL prompts.
"""
import argparse
import json
import os
import queue
import re
import subprocess
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--evidence", type=Path)
    parser.add_argument("--browser-executable")
    args = parser.parse_args()

    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-deny-"))
    evidence = args.evidence or root / "evidence"
    evidence.mkdir(parents=True, exist_ok=True)
    workspace = root / "workspace"
    workspace.mkdir()
    subprocess.run(["git", "init", "-q", str(workspace)], check=True)
    target = workspace / "deny-proof.txt"
    before = "Original content that must survive a denied write.\n"
    target.write_text(before)
    hooks = root / "no-hooks"
    hooks.mkdir()
    subprocess.run([
        "git", "-C", str(workspace), "-c", "user.name=Refactor Baseline",
        "-c", "user.email=refactor-baseline@example.invalid",
        "-c", f"core.hooksPath={hooks}", "-c", "commit.gpgSign=false",
        "commit", "-qam", "baseline fixture", "--allow-empty",
    ], check=True)

    home = root / "home"
    home.mkdir()
    requests = []

    class Provider(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"data": [{"id": "test", "object": "model"}]}).encode())

        def do_POST(self):
            payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            requests.append(payload)
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def emit(delta, finish=None):
                self.wfile.write(("data: " + json.dumps({"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}) + "\n\n").encode())
                self.wfile.flush()

            messages = payload.get("messages", [])
            user_index = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
            user = json.dumps(messages[user_index].get("content", "")) if user_index >= 0 else ""
            results = [m for m in messages[user_index + 1:] if m.get("role") == "tool"]
            has_read = any(m.get("name") == "read_file" for m in results)
            has_write = any(m.get("name") == "write_file" for m in results)

            if "DENY_WRITE" in user and not has_read:
                emit({"tool_calls": [{"index": 0, "id": "deny-read-1", "type": "function", "function": {"name": "read_file", "arguments": json.dumps({"path": str(target)})}}]}, "tool_calls")
            elif "DENY_WRITE" in user and not has_write:
                emit({"tool_calls": [{"index": 0, "id": "deny-write-1", "type": "function", "function": {"name": "write_file", "arguments": json.dumps({"path": str(target), "content": "SHOULD NOT BE WRITTEN\n"})}}]}, "tool_calls")
            elif "DENY_WRITE" in user:
                emit({"content": "DENY_DONE"}, "stop")
            elif "CANCEL_STREAM" in user:
                emit({"content": "CANCEL_CHUNK_"})
                time.sleep(2.0)
                emit({"content": "AFTER_CANCEL_LEAK"})
                emit({"content": "DONE"}, "stop")
            elif "AFTER_CANCEL" in user:
                emit({"content": "AFTER_CANCEL_DONE"}, "stop")
            else:
                emit({"content": "UNEXPECTED"}, "stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    (home / "config.toml").write_text(f'''default_model = "deny-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[permissions]
ask = ["write_file"]
[[providers]]
name = "deny-smoke"
kind = "openai"
base_url = "http://127.0.0.1:{provider.server_port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"
''')
    env = {**os.environ, "DEEPZORA_HOME": str(home), "DEEPZORA_REFACTOR_SMOKE_KEY": "fixture-only",
           "XDG_CACHE_HOME": str(root / "cache"), "XDG_STATE_HOME": str(root / "state"),
           "XDG_CONFIG_HOME": str(root / "config")}
    process = subprocess.Popen([str(args.binary.resolve()), "web", "--no-open", "--dir", str(workspace)],
                               env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    lines = queue.Queue()
    logs = []

    def read_log(stream):
        for line in stream:
            logs.append(line)
            lines.put(line)

    threading.Thread(target=read_log, args=(process.stdout,), daemon=True).start()

    frames, errors, console = [], [], []
    try:
        access_url = None
        deadline = time.monotonic() + 90
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError("CLI exited before startup: " + "".join(logs))
            try:
                line = lines.get(timeout=1)
            except queue.Empty:
                continue
            match = re.search(r"Deepzora Web: (http://127\.0\.0\.1:\d+/#token=[a-f0-9]+)", line)
            if match:
                access_url = match.group(1)
                break
        assert access_url, "CLI did not print a local authenticated URL"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(headless=True, executable_path=args.browser_executable)
            page = browser.new_context(viewport={"width": 1440, "height": 1000}).new_page()
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on("console", lambda message: console.append(f"{message.type}: {message.text}"))
            page.on("websocket", lambda socket: (
                socket.on("framesent", lambda data: frames.append({"direction": "sent", "data": data})),
                socket.on("framereceived", lambda data: frames.append({"direction": "received", "data": data})),
            ))
            page.goto(access_url)
            page.wait_for_load_state("networkidle")
            composer = page.locator("#composer-input")
            composer.wait_for(state="visible", timeout=60000)

            composer.fill("DENY_WRITE refuse the write request")
            expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
            composer.press("Enter")
            deny_option = page.get_by_text("Deny", exact=True)
            deny_option.wait_for(state="visible", timeout=60000)
            page.screenshot(path=str(evidence / "deny-pending.png"), full_page=True)
            assert target.read_text() == before, "write ran before approval"
            deny_option.click()
            confirm = page.get_by_role("button", name="Confirm", exact=True)
            confirm.click()
            page.get_by_text("DENY_DONE", exact=True).wait_for(timeout=60000)
            assert target.read_text() == before, "denied write changed the file"
            expect(page.get_by_text("Deny", exact=True)).to_have_count(0, timeout=15000)
            page.screenshot(path=str(evidence / "denied.png"), full_page=True)
            print("PASS deny approval keeps file unchanged and turn completes", flush=True)

            composer = page.locator("#composer-input")
            composer.fill("CANCEL_STREAM start a long response")
            expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
            composer.press("Enter")
            page.get_by_text("CANCEL_CHUNK_", exact=True).wait_for(timeout=60000)
            page.locator(".composer__btn--stop").click()
            page.wait_for_timeout(4000)
            body = page.locator("body").inner_text()
            assert "AFTER_CANCEL_LEAK" not in body, "cancelled turn rendered a late chunk"
            page.screenshot(path=str(evidence / "cancelled.png"), full_page=True)
            print("PASS cancellation suppresses late provider output", flush=True)

            composer = page.locator("#composer-input")
            composer.fill("AFTER_CANCEL confirm the session still works")
            expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
            composer.press("Enter")
            page.get_by_text("AFTER_CANCEL_DONE", exact=True).wait_for(timeout=60000)
            page.screenshot(path=str(evidence / "after-cancel.png"), full_page=True)
            print("PASS session accepts a new turn after cancellation", flush=True)
            browser.close()
        (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False, indent=2))
        (evidence / "protocol.json").write_text(json.dumps(frames, ensure_ascii=False))
        (evidence / "browser-errors.json").write_text(json.dumps(errors))
        (evidence / "console.txt").write_text("\n".join(console))
        (evidence / "service.log").write_text("".join(logs))
        print("Evidence:", evidence)
        return 0
    finally:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
        provider.shutdown()


if __name__ == "__main__":
    raise SystemExit(main())
