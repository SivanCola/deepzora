#!/usr/bin/env python3
"""Record S1 module-disabled baseline over ACP with the real engine process."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

SUMMARY = "# 会议摘要\n\n- 会议 A：确定资料整理范围，保留源文件。\n- 会议 B：摘要写入前不修改原始记录。\n"
NOTE_A = "# 会议记录 A\n\n讨论了资料整理范围：只读会议记录，输出摘要文件，不修改源文件。\n"
NOTE_B = "# 会议记录 B\n\n确认摘要写入单独的 summary.md，源记录保持原样。\n"


def sha(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


class TaskProvider:
    def __init__(self, note_a: Path, note_b: Path, summary: Path) -> None:
        self.requests: list[dict] = []
        self.called_tools: list[str] = []
        self.lock = threading.Lock()
        self.stop = threading.Event()
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, fmt, *args):
                return

            def do_GET(self):
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(json.dumps({"data": [{"id": "test", "object": "model"}]}).encode())

            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                payload = json.loads(self.rfile.read(length) or b"{}")
                messages = payload.get("messages") or []
                user_index = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
                tool_messages = [m for m in messages[user_index + 1 :] if m.get("role") == "tool"]
                step = len(tool_messages)
                tools = []
                for item in payload.get("tools") or []:
                    fn = (item or {}).get("function") or {}
                    if fn.get("name"):
                        tools.append(fn["name"])
                system_text = "\n".join(str(m.get("content") or "") for m in messages if m.get("role") == "system")
                with outer.lock:
                    outer.requests.append({
                        "tools": tools,
                        "system": system_text,
                        "step": step,
                        "message_count": len(messages),
                    })
                    seq = len(outer.requests)
                    call_id = f"acp-s1-call-{seq}"
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()

                def emit(delta: dict, finish: str | None = None) -> None:
                    self.wfile.write(("data: " + json.dumps({"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}) + "\n\n").encode())
                    self.wfile.flush()

                if step == 0:
                    outer.record_tool("read_file")
                    emit({"tool_calls": [{"index": 0, "id": call_id, "type": "function", "function": {"name": "read_file", "arguments": json.dumps({"path": str(note_a)}, ensure_ascii=False)}}]}, "tool_calls")
                elif step == 1:
                    outer.record_tool("read_file")
                    emit({"tool_calls": [{"index": 0, "id": call_id, "type": "function", "function": {"name": "read_file", "arguments": json.dumps({"path": str(note_b)}, ensure_ascii=False)}}]}, "tool_calls")
                elif step == 2:
                    outer.record_tool("write_file")
                    emit({"tool_calls": [{"index": 0, "id": call_id, "type": "function", "function": {"name": "write_file", "arguments": json.dumps({"path": str(summary), "content": SUMMARY}, ensure_ascii=False)}}]}, "tool_calls")
                else:
                    emit({"content": "SUMMARY_DONE"}, "stop")
                self.wfile.write(b"data: [DONE]\n\n")
                self.wfile.flush()

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def record_tool(self, name: str) -> None:
        with self.lock:
            self.called_tools.append(name)

    @property
    def url(self) -> str:
        host, port = self.server.server_address[:2]
        return f"http://{host}:{port}"

    def snapshot(self) -> list[dict]:
        with self.lock:
            return list(self.requests)

    def close(self) -> None:
        self.stop.set()
        self.server.shutdown()
        self.server.server_close()


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("binary", type=Path)
    ap.add_argument("--evidence", type=Path, required=True)
    args = ap.parse_args()
    repo = Path(__file__).resolve().parent.parent
    sys.path.insert(0, str(repo / "docs/plans/deepzora-refactor/wp-07/host_example"))
    import acp_host  # noqa: E402

    evidence = args.evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s1acp-"))
    home = root / "home"
    workspace = root / "docs-workspace"
    home.mkdir()
    workspace.mkdir()
    note_a, note_b = workspace / "会议记录-A.md", workspace / "会议记录-2.md"
    note_a.write_text(NOTE_A, encoding="utf-8")
    note_b.write_text(NOTE_B, encoding="utf-8")
    before = {note_a.name: sha(note_a), note_b.name: sha(note_b)}
    summary = workspace / "summary.md"
    provider = TaskProvider(note_a, note_b, summary)
    (home / ".env").write_text("DEEPZORA_REFACTOR_SMOKE_KEY=fixture-only\n", encoding="utf-8")
    (home / "config.toml").write_text(f'''default_model = "s1-acp-fixture/test"
[modules]
coding = false
[desktop]
language = "zh"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[environment]
enabled = false
[permissions]
ask = ["write_file"]
[[providers]]
name = "s1-acp-fixture"
kind = "openai"
base_url = "{provider.url}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"
''', encoding="utf-8")
    env = acp_host.child_env(home)
    env["DEEPZORA_REFACTOR_SMOKE_KEY"] = "fixture-only"
    env_before = dict(env)
    client = None
    started = time.time()
    try:
        client = acp_host.ACPHost(args.binary.resolve(), env, workspace, evidence / "engine.stderr.log")
        init = client.call("initialize", {
            "protocolVersion": 1,
            "clientInfo": {"name": "python-wp01-acp-baseline", "version": "1.0"},
            "clientCapabilities": {},
        })
        new_result = client.call("session/new", {
            "cwd": str(workspace),
            "_meta": {"deepzora.com": {"applicationConfig": {"schemaVersion": 1, "permissionMode": "workspace-write"}}},
        })
        session_id = new_result.get("sessionId") or ""
        client.set_permission_allow(True)
        start = client.notification_count()
        prompt_result = client.call("session/prompt", {
            "sessionId": session_id,
            "prompt": [{"type": "text", "text": "请阅读并整理这两份会议记录，写出摘要文件 summary.md"}],
        }, timeout=60.0)
        chunks = acp_host.collect_chunks(client.notifications[start:], session_id)
    finally:
        if client is not None:
            client.close()
        provider.close()
    after = {note_a.name: sha(note_a), note_b.name: sha(note_b)}
    requests = provider.snapshot()
    exposed = []
    if requests:
        for name in requests[0]["tools"]:
            if name not in exposed:
                exposed.append(name)
    coding_tools = {"code_index", "delete_symbol", "review", "security_review"}
    first_system = requests[0]["system"] if requests else ""
    permission_writes = 1 if provider.called_tools and "write_file" in provider.called_tools else 0
    checks = {
        "initialized": bool(init.get("protocolVersion")),
        "session_created": bool(session_id),
        "prompt_end_turn": prompt_result.get("stopReason") == "end_turn",
        "streamed_done": "SUMMARY_DONE" in chunks,
        "summary_written": summary.exists() and summary.read_text(encoding="utf-8") == SUMMARY,
        "sources_unchanged": before == after,
        "no_git_created": not (workspace / ".git").exists(),
        "coding_tools_disabled": bool(exposed) and not any(t in coding_tools or t.startswith("lsp_") for t in exposed),
        "general_tools_exposed": {"read_file", "write_file", "bash", "use_capability"} <= set(exposed),
        "general_prompt_used": "general-purpose AI agent" in first_system and "You are Deepzora, a coding agent" not in first_system,
        "used_tools_expected": provider.called_tools == ["read_file", "read_file", "write_file"],
        "request_count": len(requests) == 4,
        "permission_requested_for_write": len([p for p in client.permission_requests if "write_file" in json.dumps(p)]) >= permission_writes if client is not None else False,
        "environment_unchanged": env == env_before,
    }
    result = {
        "scenario": "S1-no-git-docs-module-disabled-acp",
        "surface": "acp-module-disabled",
        "duration_s": round(time.time() - started, 2),
        "checks": checks,
        "exposed_tools": exposed,
        "tool_names": provider.called_tools,
        "requests": len(requests),
        "summary_sha256": sha(summary) if summary.exists() else None,
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
    (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False, indent=2), encoding="utf-8")
    if client is not None:
        (evidence / "permission-requests.json").write_text(json.dumps(client.permission_requests, ensure_ascii=False, indent=2), encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
