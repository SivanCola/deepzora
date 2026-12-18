#!/usr/bin/env python3
"""Record the S3 baseline: a ~300-line single-file diff rendered by the Web workbench.

Usage: python3 scripts/refactor-baseline-s3.py bin/deepzora --evidence DIR
Uses only a temporary workspace and a local streaming provider fixture.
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

OLD_LINES = [f"旧内容第 {i:03d} 行：资料整理记录。" for i in range(1, 151)]
NEW_LINES = [f"新内容第 {i:03d} 行：更新后的资料整理记录。" for i in range(1, 301)]
OLD_TEXT = "\n".join(OLD_LINES) + "\n"
NEW_TEXT = "\n".join(NEW_LINES) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--evidence", type=Path)
    args = parser.parse_args()
    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s3-"))
    evidence = args.evidence or root / "evidence"
    evidence.mkdir(parents=True, exist_ok=True)
    workspace = root / "workspace"
    workspace.mkdir()
    subprocess.run(["git", "init", "-q", str(workspace)], check=True)
    target = workspace / "large-diff.txt"
    target.write_text(OLD_TEXT, encoding="utf-8")
    hooks = root / "no-hooks"
    hooks.mkdir()
    subprocess.run([
        "git", "-C", str(workspace), "-c", "user.name=Refactor Baseline",
        "-c", "user.email=refactor-baseline@example.invalid",
        "-c", f"core.hooksPath={hooks}", "-c", "commit.gpgSign=false",
        "add", "large-diff.txt",
    ], check=True)
    subprocess.run([
        "git", "-C", str(workspace), "-c", "user.name=Refactor Baseline",
        "-c", "user.email=refactor-baseline@example.invalid",
        "-c", f"core.hooksPath={hooks}", "-c", "commit.gpgSign=false",
        "commit", "-qm", "baseline large diff fixture",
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
            user_text = json.dumps(messages[user_index].get("content", "")) if user_index >= 0 else ""
            results = [m for m in messages[user_index + 1:] if m.get("role") == "tool"]
            if "S3_WARMUP" in user_text:
                emit({"content": "S3_WARMUP_DONE"}, "stop")
                self.wfile.write(b"data: [DONE]\n\n")
                self.wfile.flush()
                return
            has_read = any(m.get("name") == "read_file" for m in results)
            has_write = any(m.get("name") == "write_file" for m in results)
            if not has_read:
                emit({"tool_calls": [{"index": 0, "id": "s3-read", "type": "function", "function": {"name": "read_file", "arguments": json.dumps({"path": "large-diff.txt"})}}]}, "tool_calls")
            elif not has_write:
                emit({"tool_calls": [{"index": 0, "id": "s3-write", "type": "function", "function": {"name": "write_file", "arguments": json.dumps({"path": "large-diff.txt", "content": NEW_TEXT})}}]}, "tool_calls")
            else:
                emit({"content": "S3_DIFF_DONE"}, "stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    (home / "config.toml").write_text(f'''default_model = "s3-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[permissions]
ask = ["write_file"]
[[providers]]
name = "s3-smoke"
kind = "openai"
base_url = "http://127.0.0.1:{provider.server_port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"
''', encoding="utf-8")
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
            browser = playwright.chromium.launch(headless=True)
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
            composer.fill("S3_WARMUP establish the session baseline")
            expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
            composer.press("Enter")
            page.get_by_text("S3_WARMUP_DONE", exact=True).wait_for(timeout=60000)
            composer = page.locator("#composer-input")
            composer.fill("S3_LARGE_DIFF update the 300 line document")
            expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
            composer.press("Enter")
            approval = page.get_by_role("button", name="Confirm", exact=True)
            approval.wait_for(state="visible", timeout=60000)
            assert target.read_text(encoding="utf-8") == OLD_TEXT, "write ran before approval"
            page.screenshot(path=str(evidence / "pending.png"), full_page=True)
            page.reload()
            page.wait_for_load_state("networkidle")
            approval = page.get_by_role("button", name="Confirm", exact=True)
            approval.wait_for(state="visible", timeout=60000)
            approval.click()
            page.get_by_text("S3_DIFF_DONE", exact=True).wait_for(timeout=60000)
            assert target.read_text(encoding="utf-8") == NEW_TEXT, "approved write did not apply"
            files_button = page.locator(".turn-files__list button").filter(has_text="large-diff.txt")
            print("turn file buttons:", page.locator(".turn-files__list button").count(), flush=True)
            if files_button.count():
                files_button.first.click()
            page.wait_for_timeout(2500)
            page.screenshot(path=str(evidence / "after-file-click.png"), full_page=True)
            (evidence / "after-file-click.txt").write_text(page.locator("body").inner_text(), encoding="utf-8")
            diff = page.locator(".turn-file-diff")
            if diff.count() == 0:
                print("body excerpt:", page.locator("body").inner_text()[:1500], flush=True)
                raise AssertionError("turn-file-diff not rendered after file click")
            expect(diff).to_contain_text("旧内容第 150 行", timeout=15000)
            expect(diff).to_contain_text("新内容第 300 行", timeout=15000)
            metrics = page.evaluate("""() => {
              const el = document.querySelector('.turn-file-diff');
              if (!el) return null;
              return {scrollHeight: el.scrollHeight, clientHeight: el.clientHeight, scrollWidth: el.scrollWidth, clientWidth: el.clientWidth};
            }""")
            page.screenshot(path=str(evidence / "diff-preview.png"), full_page=True)
            (evidence / "result.json").write_text(json.dumps({
                "scenario": "S3-large-diff",
                "surface": "web",
                "old_lines": len(OLD_LINES),
                "new_lines": len(NEW_LINES),
                "requests": len(requests),
                "protocol_frames": len(frames),
                "max_frame_bytes": max((len(f.get("data", "")) for f in frames), default=0),
                "max_model_request_bytes": max((len(json.dumps(r, ensure_ascii=False)) for r in requests), default=0),
                "diff_metrics": metrics,
                "browser_errors": errors,
            }, ensure_ascii=False, indent=2), encoding="utf-8")
            print("PASS S3 large diff approval, preview bounds and evidence", flush=True)
            browser.close()
        (evidence / "protocol.json").write_text(json.dumps(frames, ensure_ascii=False))
        (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False))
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
