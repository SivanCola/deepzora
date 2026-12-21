#!/usr/bin/env python3
"""Record the S1 baseline: a no-Git docs workspace with a files-only preset over CLI.

Usage: python3 scripts/refactor-baseline-cli.py bin/deepzora --evidence DIR
Runs entirely against a temporary workspace, temporary Deepzora home, and a local
streaming provider fixture; no real credentials or production access are used.
"""
import argparse
import hashlib
import json
import os
import shutil
import subprocess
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


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--evidence", type=Path)
    args = parser.parse_args()

    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s1-"))
    evidence = args.evidence or root / "evidence"
    evidence.mkdir(parents=True, exist_ok=True)
    workspace = root / "docs-workspace"
    workspace.mkdir()
    note_a = workspace / "会议记录-A.md"
    note_b = workspace / "会议记录-2.md"
    note_a.write_text(NOTE_A, encoding="utf-8")
    note_b.write_text(NOTE_B, encoding="utf-8")
    before = {note_a.name: sha(note_a), note_b.name: sha(note_b)}
    summary = workspace / "summary.md"

    home = root / "home"
    (home / "presets").mkdir(parents=True)
    (home / "presets" / "docs-organizer.md").write_text("""---
name: 资料整理助手
description: 只使用文件工具阅读并整理资料
keep-coding-instructions: false
complete: true
tools: [ls, glob, grep, read_file, write_file]
---
你是资料整理助手。使用文件工具阅读会议记录并写出摘要；不要运行命令或操作 Git。输出简洁的中文摘要。
""", encoding="utf-8")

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
            results = [m for m in messages[user_index + 1:] if m.get("role") == "tool"]
            if len(results) == 0:
                emit({"tool_calls": [{"index": 0, "id": "s1-read-a", "type": "function", "function": {"name": "read_file", "arguments": json.dumps({"path": str(note_a)})}}]}, "tool_calls")
            elif len(results) == 1:
                emit({"tool_calls": [{"index": 0, "id": "s1-read-b", "type": "function", "function": {"name": "read_file", "arguments": json.dumps({"path": str(note_b)})}}]}, "tool_calls")
            elif len(results) == 2:
                emit({"tool_calls": [{"index": 0, "id": "s1-write", "type": "function", "function": {"name": "write_file", "arguments": json.dumps({"path": str(summary), "content": SUMMARY})}}]}, "tool_calls")
            else:
                emit({"content": "SUMMARY_DONE"}, "stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    (home / "config.toml").write_text(f'''default_model = "s1-fixture/test"
[desktop]
language = "zh"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "s1-fixture"
kind = "openai"
base_url = "http://127.0.0.1:{provider.server_port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"
''', encoding="utf-8")
    env = {**os.environ, "DEEPZORA_HOME": str(home), "DEEPZORA_REFACTOR_SMOKE_KEY": "fixture-only",
           "XDG_CACHE_HOME": str(root / "cache"), "XDG_STATE_HOME": str(root / "state"),
           "XDG_CONFIG_HOME": str(root / "config")}
    env_before = dict(env)
    cmd = [str(args.binary.resolve()), "run", "--preset", "docs-organizer", "--events-jsonl", "请阅读并整理这两份会议记录，写出摘要文件 summary.md"]
    started = time.time()
    proc = subprocess.run(cmd, cwd=workspace, env=env, capture_output=True, text=True, timeout=180)
    duration = round(time.time() - started, 2)
    (evidence / "stdout.txt").write_text(proc.stdout, encoding="utf-8")
    (evidence / "stderr.txt").write_text(proc.stderr, encoding="utf-8")
    (evidence / "events.jsonl").write_text(proc.stdout, encoding="utf-8")
    (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False, indent=2), encoding="utf-8")

    used_tools = [m.get("name") for m in (requests[-1].get("messages", []) if requests else []) if m.get("role") == "tool"]
    exposed = []
    if requests:
        for tool in requests[0].get("tools", []):
            name = tool.get("function", {}).get("name") or tool.get("name")
            if name:
                exposed.append(name)
    allowed = {"ls", "glob", "grep", "read_file", "write_file"}
    after = {note_a.name: sha(note_a), note_b.name: sha(note_b)}
    events = []
    for line in proc.stdout.splitlines():
        try:
            events.append(json.loads(line))
        except Exception:
            pass
    run_done = [e for e in events if e.get("kind") == "run_done"]
    tool_results = [e for e in events if e.get("kind") == "tool_result"]
    checks = {
        "exit_zero": proc.returncode == 0,
        "summary_written": summary.exists() and summary.read_text(encoding="utf-8") == SUMMARY,
        "sources_unchanged": before == after,
        "no_git_created": not (workspace / ".git").exists(),
        "preset_limited_exposed_tools": bool(exposed) and set(exposed) <= allowed | {"use_capability"},
        "no_shell_or_git_exposed": not any(t in {"bash", "pwsh", "run_shell", "terminal", "ls_git"} for t in exposed),
        "used_tools_expected": used_tools == ["read_file", "read_file", "write_file"],
        "tool_result_count": len(tool_results) == 3,
        "request_count": len(requests) == 4,
        "run_completed_ok": len(run_done) == 1 and run_done[0].get("ok") is True,
        "environment_unchanged": env == env_before,
    }
    result = {
        "scenario": "S1-no-git-docs",
        "surface": "cli-run-preset",
        "duration_s": duration,
        "exit_code": proc.returncode,
        "checks": checks,
        "exposed_tools": exposed,
        "tool_names": used_tools,
        "requests": len(requests),
        "events": len(events),
        "summary_sha256": sha(summary) if summary.exists() else None,
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
    if summary.exists():
        shutil.copyfile(summary, evidence / "summary.md")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    provider.shutdown()
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
