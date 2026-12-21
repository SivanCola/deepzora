#!/usr/bin/env python3
"""Record S1 module-disabled baseline over the real Web workspace."""
from __future__ import annotations

import argparse
import hashlib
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

SUMMARY = "# 会议摘要\n\n- 会议 A：确定资料整理范围，保留源文件。\n- 会议 B：摘要写入前不修改原始记录。\n"
NOTE_A = "# 会议记录 A\n\n讨论了资料整理范围：只读会议记录，输出摘要文件，不修改源文件。\n"
NOTE_B = "# 会议记录 B\n\n确认摘要写入单独的 summary.md，源记录保持原样。\n"


def sha(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("binary", type=Path)
    ap.add_argument("--evidence", type=Path, required=True)
    args = ap.parse_args()
    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s1web-"))
    evidence = args.evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    workspace = root / "docs-workspace"
    workspace.mkdir()
    note_a, note_b, summary = workspace / "会议记录-A.md", workspace / "会议记录-2.md", workspace / "summary.md"
    note_a.write_text(NOTE_A, encoding="utf-8")
    note_b.write_text(NOTE_B, encoding="utf-8")
    before = {note_a.name: sha(note_a), note_b.name: sha(note_b)}
    home = root / "home"
    home.mkdir()
    requests: list[dict] = []
    called_tools: list[str] = []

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
            messages = payload.get("messages", [])
            user_index = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
            tool_messages = [m for m in messages[user_index + 1 :] if m.get("role") == "tool"]
            step = len(tool_messages)
            tools = []
            for item in payload.get("tools") or []:
                fn = (item or {}).get("function") or {}
                if fn.get("name"):
                    tools.append(fn["name"])
            system_text = "\n".join(str(m.get("content") or "") for m in messages if m.get("role") == "system")
            requests[-1] = {
                "tools": tools, "system": system_text, "step": step, "message_count": len(messages),
            }
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def emit(delta: dict, finish: str | None = None) -> None:
                self.wfile.write(("data: " + json.dumps({"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}) + "\n\n").encode())
                self.wfile.flush()

            def tool_call(name: str, arguments: dict, call_id: str) -> None:
                called_tools.append(name)
                emit({"tool_calls": [{"index": 0, "id": call_id, "type": "function", "function": {"name": name, "arguments": json.dumps(arguments, ensure_ascii=False)}}]}, "tool_calls")

            if step == 0:
                tool_call("read_file", {"path": str(note_a)}, "web-s1-read-a")
            elif step == 1:
                tool_call("read_file", {"path": str(note_b)}, "web-s1-read-b")
            elif step == 2:
                tool_call("write_file", {"path": str(summary), "content": SUMMARY}, "web-s1-write")
            else:
                emit({"content": "SUMMARY_DONE"}, "stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    (home / "config.toml").write_text(f'''default_model = "s1-web-fixture/test"
[modules]
coding = false
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[permissions]
ask = ["write_file"]
[[providers]]
name = "s1-web-fixture"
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
    lines: queue.Queue[str] = queue.Queue()
    logs: list[str] = []

    def read_log(stream):
        for line in stream:
            logs.append(line)
            lines.put(line)

    threading.Thread(target=read_log, args=(process.stdout,), daemon=True).start()
    errors: list[str] = []
    console: list[str] = []
    frames: list[dict] = []
    started = time.time()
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
        if not access_url:
            raise RuntimeError("CLI did not print a local authenticated URL")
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
            try:
                composer.wait_for(state="visible", timeout=20000)
            except Exception:
                (evidence / "failure-page.html").write_text(page.content(), encoding="utf-8")
                (evidence / "failure-page.txt").write_text(page.locator("body").inner_text(), encoding="utf-8")
                (evidence / "failure-console.txt").write_text("\n".join(console) + "\nERRORS:\n" + "\n".join(errors), encoding="utf-8")
                (evidence / "failure-service.log").write_text("".join(logs), encoding="utf-8")
                page.screenshot(path=str(evidence / "failure.png"), full_page=True)
                raise
            composer.fill("请阅读并整理这两份会议记录，写出摘要文件 summary.md")
            expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
            composer.press("Enter")
            approval = page.get_by_role("button", name="Confirm", exact=True)
            approval.wait_for(state="visible", timeout=60000)
            pending_summary_absent = not summary.exists()
            page.screenshot(path=str(evidence / "pending.png"), full_page=True)
            approval.click()
            page.get_by_text("SUMMARY_DONE", exact=True).wait_for(timeout=60000)
            page.screenshot(path=str(evidence / "done.png"), full_page=True)
            browser.close()
        after = {note_a.name: sha(note_a), note_b.name: sha(note_b)}
        first_tools = requests[0]["tools"] if requests else []
        first_system = requests[0]["system"] if requests else ""
        checks = {
            "pending_write_absent": pending_summary_absent,
            "summary_written": summary.exists() and summary.read_text(encoding="utf-8") == SUMMARY,
            "summary_sha256_matches_cli": summary.exists() and sha(summary) == "92a32c0e81649e70f36abcc5e8b6c703e37e7b800382a7375406b9022ebb8359",
            "sources_unchanged": before == after,
            "no_git_created": not (workspace / ".git").exists(),
            "general_prompt_used": "general-purpose AI agent" in first_system and "You are Deepzora, a coding agent" not in first_system,
            "coding_tools_disabled": not any(t in {"code_index", "delete_symbol", "review", "security_review", "init"} or t.startswith("lsp_") for t in first_tools),
            "used_tools_expected": called_tools == ["read_file", "read_file", "write_file"],
            "requests_expected": len(requests) == 4,
            "no_page_errors": not errors,
        }
        result = {
            "scenario": "S1-no-git-docs-module-disabled-web",
            "surface": "web",
            "duration_s": round(time.time() - started, 2),
            "checks": checks,
            "exposed_tools": first_tools,
            "tool_names": called_tools,
            "requests": len(requests),
            "summary_sha256": sha(summary) if summary.exists() else None,
            "protocol_frames": len(frames),
        }
        (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
        (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False, indent=2), encoding="utf-8")
        (evidence / "protocol.json").write_text(json.dumps(frames, ensure_ascii=False), encoding="utf-8")
        (evidence / "service.log").write_text("".join(logs), encoding="utf-8")
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0 if all(checks.values()) else 1
    finally:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
        provider.shutdown()


if __name__ == "__main__":
    raise SystemExit(main())
