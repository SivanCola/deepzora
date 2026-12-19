#!/usr/bin/env python3
"""Verify the native Rune workbench drives real Go host turns with approval writeback."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import struct
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

SUMMARY = "# WP-11 summary\n\nApproved write from the Rust workbench host turn.\n"
DENIED_CONTENT = "this denied write must never reach disk\n"
REPLY = "WP11_TURN_DONE"


def png_size(path: Path) -> tuple[int, int]:
    data = path.read_bytes()
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG")
    return struct.unpack(">II", data[16:24])


class Fixture:
    def __init__(self, summary_path: Path, denied_path: Path) -> None:
        self.summary_path = str(summary_path)
        self.denied_path = str(denied_path)
        self.requests: list[dict[str, object]] = []
        self.tools: list[str] = []
        self.lock = threading.Lock()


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
            user_index = -1
            for index, message in enumerate(messages):
                if isinstance(message, dict) and message.get("role") == "user":
                    user_index = index
            user_text = ""
            if user_index >= 0:
                content = messages[user_index].get("content", "")
                user_text = content if isinstance(content, str) else json.dumps(content)
            tool_messages = [
                message
                for message in messages[user_index + 1 :]
                if isinstance(message, dict) and message.get("role") == "tool"
            ]
            step = len(tool_messages)
            tool_names = []
            for item in payload.get("tools", []) if isinstance(payload, dict) else []:
                name = (item or {}).get("function", {}).get("name")
                if name:
                    tool_names.append(name)
            with fixture.lock:
                fixture.requests.append(
                    {
                        "index": len(fixture.requests),
                        "step": step,
                        "tools": tool_names,
                        "userText": user_text,
                    }
                )
                if step == 0:
                    fixture.tools.append("write_file")
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()

            def emit(delta: object, finish: str | None = None) -> None:
                chunk = json.dumps(
                    {"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}
                )
                self.wfile.write(("data: " + chunk + "\n\n").encode("utf-8"))
                self.wfile.flush()

            if step == 0:
                denied = "DENY" in user_text
                path = fixture.denied_path if denied else fixture.summary_path
                content = DENIED_CONTENT if denied else SUMMARY
                arguments = json.dumps({"path": path, "content": content})
                emit(
                    {
                        "tool_calls": [
                            {
                                "index": 0,
                                "id": "wp11-turn-write-" + ("deny" if denied else "allow"),
                                "type": "function",
                                "function": {"name": "write_file", "arguments": arguments},
                            }
                        ]
                    },
                    "tool_calls",
                )
            else:
                emit({"content": REPLY}, "stop")
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    return Handler


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-11/evidence/workbench-turn"
    )
    evidence.mkdir(parents=True, exist_ok=True)
    contract = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(
        encoding="utf-8"
    )
    protocol = int(re.search(r"PROTOCOL_VERSION: i64 = (\d+);", contract).group(1))
    digest = re.search(r'CONTRACT_DIGEST: &str = "([^"]+)";', contract).group(1)
    checks: dict[str, object] = {}
    logs: list[str] = []
    ok_all = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal ok_all
        checks[name] = {"ok": ok, "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            ok_all = False

    with tempfile.TemporaryDirectory(prefix="deepzora-wp11-workbench-turn-") as tmp:
        tmp_path = Path(tmp)
        host_bin = tmp_path / "deepzora-desktop"
        go_build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
            cwd=repo,
            text=True,
            capture_output=True,
        )
        record(
            "build-go-host",
            go_build.returncode == 0 and host_bin.exists(),
            go_build.stderr.strip()[-2000:],
        )
        if go_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        cargo_env = {**os.environ, "CARGO_NET_OFFLINE": "true"}
        rust_build = subprocess.run(
            [
                "cargo",
                "build",
                "--offline",
                "-p",
                "deepzora-workbench-ui",
                "--example",
                "workbench_turn",
            ],
            cwd=repo / "desktop-rust",
            env=cargo_env,
            text=True,
            capture_output=True,
        )
        record(
            "build-rust-workbench-example",
            rust_build.returncode == 0,
            rust_build.stderr.strip()[-2000:],
        )
        if rust_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        example = repo / "desktop-rust/target/debug/examples/workbench_turn"
        home = tmp_path / "home"
        state = tmp_path / "state"
        cache = tmp_path / "cache"
        user = tmp_path / "user"
        workspace = tmp_path / "workspace"
        xdg_config = tmp_path / "xdg-config"
        xdg_cache = tmp_path / "xdg-cache"
        for directory in (home, state, cache, user, workspace, xdg_config, xdg_cache):
            directory.mkdir(parents=True, exist_ok=True)
        summary_path = workspace / "summary.md"
        denied_path = workspace / "denied.md"
        fixture = Fixture(summary_path, denied_path)
        server = ThreadingHTTPServer(("127.0.0.1", 0), make_handler(fixture))
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        (home / "config.toml").write_text(
            'default_model = "wp11-turn-fixture/test"\n'
            "[desktop]\n"
            'language = "en"\n'
            "check_updates = false\n"
            "telemetry = false\n"
            "metrics = false\n"
            'default_tool_approval_mode = "workspace-write"\n'
            "[permissions]\n"
            'ask = ["write_file"]\n'
            "[[providers]]\n"
            'name = "wp11-turn-fixture"\n'
            'kind = "openai"\n'
            f'base_url = "http://127.0.0.1:{server.server_address[1]}/v1"\n'
            'models = ["test"]\n'
            'api_key_env = "WP11_TURN_KEY"\n',
            encoding="utf-8",
        )
        (home / ".env").write_text("WP11_TURN_KEY=fixture-only\n", encoding="utf-8")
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
                "WP11_TURN_KEY": "fixture-only",
            }
        )
        env_before = dict(env)
        shot = evidence / "workbench-turn.png"
        if shot.exists():
            shot.unlink()
        try:
            proc = subprocess.run(
                [
                    str(example),
                    str(host_bin),
                    str(home),
                    str(workspace),
                    str(summary_path),
                    str(denied_path),
                    "--snap",
                    str(shot),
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
        (evidence / "rust-example-stdout.txt").write_text(proc.stdout, encoding="utf-8")
        (evidence / "rust-example-stderr.txt").write_text(proc.stderr, encoding="utf-8")
        (evidence / "model-requests.json").write_text(
            json.dumps(fixture.requests, ensure_ascii=False, indent=2) + "\n",
            encoding="utf-8",
        )
        summary: dict[str, object] = {}
        for line in reversed(proc.stdout.splitlines()):
            line = line.strip()
            if not line:
                continue
            try:
                parsed = json.loads(line)
            except Exception:
                continue
            if isinstance(parsed, dict):
                summary = parsed
                break
        (evidence / "workbench-turn-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        hello = summary.get("hello") or {}
        shutdown = summary.get("shutdown") or {}
        ui = summary.get("ui") or {}
        workbench = summary.get("workbench") or {}
        stderr = str(summary.get("stderr", ""))
        width, height = (0, 0)
        if shot.exists():
            width, height = png_size(shot)
        log = proc.stderr
        record(
            "example-exit-zero",
            proc.returncode == 0 and not proc.stderr.lower().startswith("error"),
            {"returncode": proc.returncode, "stderrTail": proc.stderr.strip()[-1500:]},
        )
        record(
            "hello-protocol-digest",
            hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
            {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello},
        )
        record(
            "hello-runtime-generation",
            str(hello.get("runtimeGeneration", "")).startswith("g-")
            and len(str(hello.get("runtimeGeneration", ""))) == 18,
            hello.get("runtimeGeneration"),
        )
        module_rows = summary.get("modulesInvoke") or []
        modules_by_id = {
            row.get("id"): row
            for row in module_rows
            if isinstance(row, dict)
        }
        record(
            "module-capability-negotiation",
            [row.get("id") for row in module_rows if isinstance(row, dict)]
            == ["coding", "browser", "team", "scheduler", "bots"]
            and modules_by_id.get("coding")
            == {"id": "coding", "installed": True, "enabled": True, "source": "builtin"}
            and all(
                modules_by_id.get(module_id)
                == {"id": module_id, "installed": False, "enabled": False, "source": "missing"}
                for module_id in ("browser", "team", "scheduler", "bots")
            ),
            module_rows,
        )
        record(
            "session-created",
            str(summary.get("sessionId", "")).startswith("desktop-manual-")
            and bool(summary.get("tabId")),
            {"sessionId": summary.get("sessionId"), "tabId": summary.get("tabId")},
        )
        requests = fixture.requests
        record(
            "model-requests-and-tools",
            len(requests) == 4
            and [request.get("step") for request in requests] == [0, 1, 0, 1]
            and fixture.tools == ["write_file", "write_file"]
            and "WP11_ALLOW_TURN" in str(requests[0].get("userText", ""))
            and "WP11_DENY_TURN" in str(requests[2].get("userText", "")),
            requests,
        )
        prompt_records = summary.get("promptRecords") or []
        answers = [record.get("answer", {}).get("allow") for record in prompt_records]
        record(
            "approval-prompts-resolved",
            len(prompt_records) == 2
            and answers == [True, False]
            and all(
                record.get("kind") == "approval"
                and str(record.get("promptId", ""))
                and str(record.get("turnId", ""))
                for record in prompt_records
            ),
            prompt_records,
        )
        record(
            "approved-write-and-denied-write",
            summary_path.exists()
            and summary_path.read_text(encoding="utf-8") == SUMMARY
            and not denied_path.exists(),
            {
                "summaryExists": summary_path.exists(),
                "summaryMatches": summary_path.exists()
                and summary_path.read_text(encoding="utf-8") == SUMMARY,
                "deniedExists": denied_path.exists(),
            },
        )
        turn_records = summary.get("turnRecords") or []
        record(
            "two-turns-replied",
            len(turn_records) == 2
            and all(record.get("replySeen") is True for record in turn_records)
            and turn_records[0].get("allowed") is True
            and turn_records[1].get("deniedWrite") is True,
            turn_records,
        )
        kinds = summary.get("eventKinds") or {}
        record(
            "real-host-event-kinds",
            all(
                int(kinds.get(name, 0)) >= 1
                for name in (
                    "turn_started",
                    "user_message",
                    "approval_request",
                    "prompt_answered",
                    "tool_dispatch",
                    "tool_result",
                    "turn_done",
                )
            )
            and int(kinds.get("text", 0)) >= 2
            and int(kinds.get("user_message", 0)) >= 2,
            kinds,
        )
        record("event-projection-no-parse-errors", not summary.get("parseErrors"), summary.get("parseErrors"))
        messages = workbench.get("messages") or []
        message_text = " ".join(str(message.get("text", "")) for message in messages)
        tool_cards = [
            message.get("tool")
            for message in messages
            if isinstance(message, dict) and isinstance(message.get("tool"), dict)
        ]
        record(
            "workbench-projects-real-events",
            workbench.get("running") is False
            and workbench.get("pendingApproval") is None
            and int(workbench.get("lastSequence", 0)) > 0
            and "WP11_ALLOW_TURN" in message_text
            and "WP11_DENY_TURN" in message_text
            and REPLY in message_text
            and any(
                card.get("name") == "write_file" and card.get("status") == "completed"
                for card in tool_cards
            ),
            {
                "messageCount": len(messages),
                "toolCards": tool_cards,
                "running": workbench.get("running"),
                "pendingApproval": workbench.get("pendingApproval"),
                "lastSequence": workbench.get("lastSequence"),
            },
        )
        host_events = summary.get("hostEvents") or []
        sequences = [event.get("seq") for event in host_events if isinstance(event, dict)]
        names = {event.get("name") for event in host_events if isinstance(event, dict)}
        record(
            "host-event-stream",
            len(host_events) >= 5
            and sequences == sorted(set(sequences))
            and all(
                event.get("generation") == hello.get("runtimeGeneration")
                for event in host_events
                if isinstance(event, dict)
            )
            and "agent:event" in names,
            {"count": len(host_events), "names": sorted(str(name) for name in names)},
        )
        reverse_responses = summary.get("reverseResponses") or []
        reverse_methods = [
            entry.get("method")
            for entry in reverse_responses
            if isinstance(entry, dict)
        ]
        record(
            "host-reverse-calls-dispatched",
            bool(reverse_responses)
            and all(
                entry.get("ok") is True
                for entry in reverse_responses
                if isinstance(entry, dict)
            )
            and "host/window.show" in reverse_methods
            and "host/window.unminimise" in reverse_methods
            and all(
                entry.get("response") == {}
                for entry in reverse_responses
                if isinstance(entry, dict)
                and entry.get("method") in ("host/window.show", "host/window.unminimise")
            ),
            reverse_responses,
        )
        record(
            "ui-uses-live-host-state",
            ui.get("serviceStatus") == f"Connected · Deepzora {summary.get('versionInvoke', '')}"
            and ui.get("surface") == "Chat"
            and ui.get("activeTabId") == summary.get("tabId"),
            ui,
        )
        record(
            "shutdown-completed",
            shutdown.get("requestId") == "wb-turn-1"
            and shutdown.get("reason") == "user_quit"
            and shutdown.get("phase") == "completed"
            and shutdown.get("outcome") == "success"
            and shutdown.get("completed") is True,
            shutdown,
        )
        record(
            "host-exit-zero",
            summary.get("hostExitCode") == 0 and proc.returncode == 0,
            {"hostExitCode": summary.get("hostExitCode"), "exampleExit": proc.returncode},
        )
        record(
            "host-no-error-or-panic",
            "ERROR" not in stderr and "panic:" not in stderr,
            stderr.count("\n"),
        )
        record(
            "snapshot-created",
            shot.exists() and shot.stat().st_size > 10_000,
            shot.stat().st_size if shot.exists() else 0,
        )
        record("png-2x-workbench-size", width == 1920 and height == 1520, {"width": width, "height": height})
        record("rune-logged-frame", "1 frames" in log and "gpu init" in log, log.strip().splitlines()[-3:])
        record("environment-unchanged", env == env_before, True)
        result = {
            "scenario": "WP-11-workbench-native-real-turn-approval",
            "commit": subprocess.run(
                ["git", "rev-parse", "--short", "HEAD"],
                cwd=repo,
                text=True,
                capture_output=True,
            ).stdout.strip(),
            "checks": checks,
            "passed": ok_all,
            "snapshot": {
                "path": str(shot.relative_to(repo)),
                "bytes": shot.stat().st_size if shot.exists() else 0,
                "sha256": hashlib.sha256(shot.read_bytes()).hexdigest() if shot.exists() else "",
                "width": width,
                "height": height,
            },
            "summary": summary,
        }
    (evidence / "result.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
