#!/usr/bin/env python3
"""Record S2 long programming session baseline over the real CLI."""
import argparse, hashlib, json, os, re, shutil, subprocess, tempfile, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

TURNS = 5
CALLS_PER_TURN = 5


def sha(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def parse_events(text: str) -> list[dict]:
    out = []
    for line in text.splitlines():
        try:
            out.append(json.loads(line))
        except Exception:
            pass
    return out


def find_session(home: Path):
    for manifest in sorted(home.glob("projects/@*/sessions-v4/*/manifest.json")):
        try:
            data = json.loads(manifest.read_text(encoding="utf-8"))
        except Exception:
            continue
        if data.get("sessionId"):
            return manifest.parent, data
    return None, None


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("binary", type=Path)
    ap.add_argument("--evidence", type=Path, required=True)
    ap.add_argument("--turns", type=int, default=TURNS)
    args = ap.parse_args()
    turns = args.turns
    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s2-"))
    evidence = args.evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    workspace = root / "repo"
    workspace.mkdir()
    (workspace / "src.txt").write_text("# 编程会话基线\n\n- 文件读取与摘要写入。\n", encoding="utf-8")
    subprocess.run(["git", "init", "-q"], cwd=workspace, check=True)
    subprocess.run(["git", "config", "user.email", "fixture@example.invalid"], cwd=workspace, check=True)
    subprocess.run(["git", "config", "user.name", "Fixture"], cwd=workspace, check=True)
    subprocess.run(["git", "add", "src.txt"], cwd=workspace, check=True)
    subprocess.run(["git", "commit", "-q", "-m", "fixture baseline"], cwd=workspace, check=True)
    notes = workspace / "notes"
    notes.mkdir()
    home = root / "home"
    home.mkdir()
    requests = []
    turn_re = re.compile(r"TURN\s+(\d+)")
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
            user_text = messages[user_index].get("content") if user_index >= 0 else ""
            if isinstance(user_text, list):
                user_text = " ".join(str(x.get("text", "")) for x in user_text if isinstance(x, dict))
            match = turn_re.search(user_text or "")
            turn = int(match.group(1)) if match else 0
            tool_messages = [m for m in messages[user_index + 1:] if m.get("role") == "tool"]
            step = len(tool_messages)
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            def emit(delta, finish=None):
                self.wfile.write(("data: " + json.dumps({"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}) + "\n\n").encode())
                self.wfile.flush()
            if step < CALLS_PER_TURN:
                if step == 2:
                    call = {"name": "write_file", "arguments": {"path": str(notes / f"turn-{turn}.md"), "content": f"# Turn {turn}\n\n- 已完成第 {turn} 轮。\n"}}
                else:
                    call = {"name": "read_file", "arguments": {"path": str(workspace / "src.txt")}}
                emit({"tool_calls": [{"index": 0, "id": f"call-{turn}-{step}", "type": "function", "function": {"name": call["name"], "arguments": json.dumps(call["arguments"], ensure_ascii=False)}}]}, "tool_calls")
            else:
                emit({"content": f"TURN {turn} DONE"}, "stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    (home / "config.toml").write_text(f'''default_model = "s2-fixture/test"
[desktop]
language = "zh"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "s2-fixture"
kind = "openai"
base_url = "http://127.0.0.1:{provider.server_port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"
''', encoding="utf-8")
    env = {**os.environ, "DEEPZORA_HOME": str(home), "DEEPZORA_REFACTOR_SMOKE_KEY": "fixture-only",
           "XDG_CACHE_HOME": str(root / "cache"), "XDG_STATE_HOME": str(root / "state"), "XDG_CONFIG_HOME": str(root / "config")}
    runs = []
    per_run_checks = []
    session_id = None
    before_resume = None
    notes_before_resume = {}
    started = time.time()
    for turn in range(1, turns + 1):
        cmd = [str(args.binary.resolve()), "run", "--dir", str(workspace), "--events-jsonl"]
        if turn > 1:
            cmd += ["--resume", session_id]
        cmd.append(f"TURN {turn}: 继续编程会话并写入第 {turn} 轮摘要")
        proc = subprocess.run(cmd, cwd=workspace, env=env, capture_output=True, text=True, timeout=180)
        events = parse_events(proc.stdout)
        (evidence / f"events-turn-{turn}.jsonl").write_text(proc.stdout, encoding="utf-8")
        (evidence / f"stderr-turn-{turn}.txt").write_text(proc.stderr, encoding="utf-8")
        run_done = [e for e in events if e.get("kind") == "run_done"]
        tool_results = [e for e in events if e.get("kind") == "tool_result"]
        tool_dispatches = [e for e in events if e.get("kind") == "tool_dispatch"]
        dispatched_ids = {e.get("tool_id") for e in tool_dispatches if e.get("tool_id")}
        seqs = [e.get("sequence") for e in events if isinstance(e.get("sequence"), int)]
        checks = {
            "exit_zero": proc.returncode == 0,
            "run_done_ok": len(run_done) == 1 and run_done[0].get("ok") is True,
            "tool_results": len(tool_results) == CALLS_PER_TURN,
            "tool_dispatches": len(dispatched_ids) == CALLS_PER_TURN,
            "sequence_starts_one": bool(seqs) and seqs[0] == 1,
            "sequence_monotonic": seqs == sorted(seqs) and len(seqs) == len(set(seqs)),
            "note_written": (notes / f"turn-{turn}.md").exists(),
        }
        per_run_checks.append({"turn": turn, **checks})
        if turn == 1:
            sdir, manifest = find_session(home)
            session_id = manifest.get("sessionId") if manifest else None
        runs.append({"turn": turn, "returncode": proc.returncode, "events": len(events),
                     "tool_results": len(tool_results), "tool_dispatches": len(tool_dispatches),
                     "stdout_bytes": len(proc.stdout.encode()), "stderr_bytes": len(proc.stderr.encode())})
        if turn == turns - 1:
            sdir, manifest = find_session(home)
            if sdir:
                index_path = sdir / "events.offset-index.json"
                before_resume = json.loads(index_path.read_text(encoding="utf-8")) if index_path.exists() else None
                if before_resume:
                    (evidence / "offset-index-before.json").write_text(json.dumps(before_resume, indent=2), encoding="utf-8")
                if manifest:
                    (evidence / "manifest-before.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
            for i in range(1, turns):
                p = notes / f"turn-{i}.md"
                if p.exists():
                    notes_before_resume[p.name] = {"sha256": sha(p), "mtime_ns": p.stat().st_mtime_ns}
    sdir, manifest = find_session(home)
    after_index = None
    if sdir:
        index_path = sdir / "events.offset-index.json"
        if index_path.exists():
            after_index = json.loads(index_path.read_text(encoding="utf-8"))
            (evidence / "offset-index-after.json").write_text(json.dumps(after_index, indent=2), encoding="utf-8")
    notes_after = {}
    for i in range(1, turns):
        p = notes / f"turn-{i}.md"
        if p.exists():
            notes_after[p.name] = {"sha256": sha(p), "mtime_ns": p.stat().st_mtime_ns}
    old_notes_untouched = all(notes_after.get(name) == value for name, value in notes_before_resume.items())
    # Check the resume turn (last turn) provider request contains all prior user turns.
    resume_requests = []
    seen_user = False
    for req in requests:
        messages = req.get("messages", [])
        users = [m for m in messages if m.get("role") == "user"]
        if users:
            last_text = users[-1].get("content") or ""
            if isinstance(last_text, list):
                last_text = " ".join(str(x.get("text", "")) for x in last_text if isinstance(x, dict))
            if f"TURN {turns}" in last_text:
                resume_requests.append(req)
    history_complete = False
    if resume_requests:
        first = resume_requests[0]
        history_text = json.dumps(first.get("messages", []), ensure_ascii=False)
        history_complete = all(f"TURN {i}" in history_text for i in range(1, turns))
    notes_ok = all((notes / f"turn-{i}.md").exists() for i in range(1, turns + 1))
    expected_requests = turns * (CALLS_PER_TURN + 1)
    checks = {
        "all_runs_exit_zero": all(r["returncode"] == 0 for r in runs),
        "all_run_checks_pass": all(all(v for k, v in c.items() if isinstance(v, bool)) for c in per_run_checks),
        "session_persisted": bool(session_id),
        "session_over_three_pages": bool(before_resume and before_resume.get("commitCount", 0) >= 3 * 32 and before_resume.get("lastSequence", 0) >= 3 * 32),
        "resume_sequence_advanced_without_reset": bool(before_resume and after_index and after_index.get("lastSequence", 0) > before_resume.get("lastSequence", 0) and after_index.get("commitCount", 0) > before_resume.get("commitCount", 0)),
        "history_contains_prior_turns": history_complete,
        "old_notes_not_rewritten_on_resume": old_notes_untouched,
        "all_notes_present": notes_ok,
        "provider_requests_expected": len(requests) == expected_requests,
    }
    result = {
        "scenario": "S2-long-programming-session",
        "surface": "cli-headless-resume",
        "duration_s": round(time.time() - started, 2),
        "turns": turns,
        "calls_per_turn": CALLS_PER_TURN,
        "session_id": session_id,
        "commit_count_before_resume": before_resume.get("commitCount") if before_resume else None,
        "last_sequence_before_resume": before_resume.get("lastSequence") if before_resume else None,
        "commit_count_after_resume": after_index.get("commitCount") if after_index else None,
        "last_sequence_after_resume": after_index.get("lastSequence") if after_index else None,
        "provider_requests": len(requests),
        "runs": runs,
        "per_run_checks": per_run_checks,
        "checks": checks,
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
    (evidence / "provider-request-counts.json").write_text(json.dumps({"total": len(requests), "expected": expected_requests}, indent=2), encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    provider.shutdown()
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
