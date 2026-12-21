#!/usr/bin/env python3
"""Non-Go ACP host example and WP-07 verification script.

It launches the slim Deepzora engine executable, speaks ACP JSON-RPC over
stdio, drives a local OpenAI-compatible mock provider, and verifies that a
restricted application session enforces its limits across approvals, cancel,
repeat requests, session reopen, and legacy editor compatibility.
"""
from __future__ import annotations

import argparse
import concurrent.futures
import hashlib
import json
import os
import platform
import shutil
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


class MockProvider:
    def __init__(self) -> None:
        self.requests: list[dict] = []
        self.call_counter = 0
        self.lock = threading.Lock()
        self.stop = threading.Event()
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, fmt, *args):
                return

            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                body = json.loads(self.rfile.read(length) or b"{}")
                messages = body.get("messages") or []
                tools = []
                for item in body.get("tools") or []:
                    fn = (item or {}).get("function") or {}
                    if fn.get("name"):
                        tools.append(fn["name"])
                system_text = "\n".join(
                    str(m.get("content") or "")
                    for m in messages
                    if isinstance(m, dict) and m.get("role") == "system"
                )
                recorded = {
                    "authorization": self.headers.get("Authorization", ""),
                    "model": body.get("model", ""),
                    "tools": tools,
                    "system": system_text,
                    "user": "",
                    "message_count": len(messages),
                }
                last_user = ""
                last_user_index = -1
                for i, msg in enumerate(messages):
                    if isinstance(msg, dict) and msg.get("role") == "user":
                        last_user = str(msg.get("content") or "")
                        last_user_index = i
                recorded["user"] = last_user
                tool_results = 0
                for msg in messages[last_user_index + 1 :]:
                    if isinstance(msg, dict) and msg.get("role") == "tool":
                        tool_results += 1
                with outer.lock:
                    outer.requests.append(recorded)
                    outer.call_counter += 1
                    call_id = f"call_host_mock_{outer.call_counter}"

                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.send_header("Cache-Control", "no-cache")
                self.send_header("Connection", "close")
                self.end_headers()
                model = recorded["model"]

                def send(payload: str) -> None:
                    try:
                        self.wfile.write(("data: " + payload + "\n\n").encode())
                        self.wfile.flush()
                    except (BrokenPipeError, ConnectionResetError):
                        pass

                def text_response(text: str) -> None:
                    chunk = {
                        "id": "chatcmpl-host-mock",
                        "object": "chat.completion.chunk",
                        "model": model,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {"role": "assistant", "content": text},
                                "finish_reason": "stop",
                            }
                        ],
                    }
                    send(json.dumps(chunk))
                    send(json.dumps({
                        "id": "chatcmpl-host-mock",
                        "object": "chat.completion.chunk",
                        "model": model,
                        "choices": [],
                        "usage": {"prompt_tokens": 10, "completion_tokens": 4, "total_tokens": 14},
                    }))
                    send("[DONE]")

                def tool_call(name: str, args: dict) -> None:
                    chunk = {
                        "id": "chatcmpl-host-mock",
                        "object": "chat.completion.chunk",
                        "model": model,
                        "choices": [
                            {
                                "index": 0,
                                "delta": {
                                    "role": "assistant",
                                    "tool_calls": [
                                        {
                                            "index": 0,
                                            "id": call_id,
                                            "type": "function",
                                            "function": {
                                                "name": name,
                                                "arguments": json.dumps(args),
                                            },
                                        }
                                    ],
                                },
                                "finish_reason": "tool_calls",
                            }
                        ],
                    }
                    send(json.dumps(chunk))
                    send(json.dumps({
                        "id": "chatcmpl-host-mock",
                        "object": "chat.completion.chunk",
                        "model": model,
                        "choices": [],
                        "usage": {"prompt_tokens": 10, "completion_tokens": 4, "total_tokens": 14},
                    }))
                    send("[DONE]")

                if "SLOW" in last_user:
                    send(json.dumps({
                        "id": "chatcmpl-host-mock",
                        "object": "chat.completion.chunk",
                        "model": model,
                        "choices": [{
                            "index": 0,
                            "delta": {"role": "assistant", "content": "working"},
                            "finish_reason": "",
                        }],
                    }))
                    deadline = time.time() + 20
                    while time.time() < deadline and not outer.stop.is_set():
                        time.sleep(0.1)
                    send("[DONE]")
                elif "WRITE_SUMMARY" in last_user and tool_results == 0:
                    tool_call("write_file", {
                        "path": "summary.md",
                        "content": "# Summary\n\nOrganized docs.\n",
                    })
                elif "WRITE_SUMMARY" in last_user:
                    text_response("Summary written.")
                elif "DENY_WRITE" in last_user and tool_results == 0:
                    tool_call("write_file", {
                        "path": "denied.md",
                        "content": "SHOULD NOT BE WRITTEN\n",
                    })
                elif "DENY_WRITE" in last_user:
                    text_response("Write declined.")
                elif "READ_DOCS" in last_user and tool_results == 0:
                    tool_call("read_file", {"path": "docs/guide.md"})
                elif "READ_DOCS" in last_user:
                    text_response("Read the guide.")
                else:
                    text_response("Hello from host mock: " + last_user)

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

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


class RPCError(Exception):
    def __init__(self, code: int, message: str):
        super().__init__(f"ACP error {code}: {message}")
        self.code = code
        self.message = message


class ACPHost:
    """Small non-Go ACP host client over stdio JSON-RPC."""

    def __init__(self, binary: Path, env: dict[str, str], cwd: Path, stderr_path: Path):
        args = [str(binary)] if binary.name.startswith("deepzora-engine") else [str(binary), "acp"]
        self.stderr_file = open(stderr_path, "wb")
        self.proc = subprocess.Popen(
            args, cwd=str(cwd), env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=self.stderr_file, bufsize=0,
        )
        self.write_lock = threading.Lock()
        self.cond = threading.Condition()
        self.next_id = 0
        self.pending: dict[int, concurrent.futures.Future] = {}
        self.notifications: list[dict] = []
        self.server_requests: list[dict] = []
        self.permission_requests: list[dict] = []
        self.decider = lambda params: "allow_once"
        self.closed = False
        self.reader = threading.Thread(target=self._read_loop, daemon=True)
        self.reader.start()

    def _write(self, payload: dict) -> None:
        line = json.dumps(payload, separators=(",", ":"))
        with self.write_lock:
            self.proc.stdin.write((line + "\n").encode())
            self.proc.stdin.flush()

    def _read_loop(self) -> None:
        try:
            while True:
                raw = self.proc.stdout.readline()
                if not raw:
                    break
                try:
                    msg = json.loads(raw.decode("utf-8"))
                except Exception:
                    continue
                if "method" in msg and "id" in msg:
                    self._handle_server_request(msg)
                elif "method" in msg:
                    with self.cond:
                        self.notifications.append(msg)
                        self.cond.notify_all()
                elif "id" in msg:
                    with self.cond:
                        fut = self.pending.pop(msg["id"], None)
                        if fut and not fut.done():
                            fut.set_result(msg)
                        self.cond.notify_all()
        finally:
            with self.cond:
                self.closed = True
                for fut in self.pending.values():
                    if not fut.done():
                        fut.set_exception(RuntimeError("engine process closed"))
                self.pending.clear()
                self.cond.notify_all()

    def _handle_server_request(self, msg: dict) -> None:
        method = msg.get("method")
        params = msg.get("params") or {}
        record = {"method": method, "params": params}
        with self.cond:
            self.server_requests.append(record)
        if method == "session/request_permission":
            with self.cond:
                self.permission_requests.append(params)
            option_id = self.decider(params)
            self._write({
                "jsonrpc": "2.0",
                "id": msg["id"],
                "result": {"outcome": {"outcome": "selected", "optionId": option_id}},
            })
        else:
            self._write({
                "jsonrpc": "2.0",
                "id": msg["id"],
                "error": {"code": -32601, "message": f"unsupported client method {method}"},
            })

    def call_async(self, method: str, params: dict) -> concurrent.futures.Future:
        with self.cond:
            self.next_id += 1
            rid = self.next_id
            fut = concurrent.futures.Future()
            self.pending[rid] = fut
        self._write({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
        return fut

    def call(self, method: str, params: dict, timeout: float = 30.0) -> dict:
        fut = self.call_async(method, params)
        msg = fut.result(timeout=timeout)
        if "error" in msg:
            err = msg["error"]
            raise RPCError(int(err.get("code", 0)), str(err.get("message", "")))
        return msg.get("result") or {}

    def notify(self, method: str, params: dict) -> None:
        self._write({"jsonrpc": "2.0", "method": method, "params": params})

    def wait_notification(self, predicate, start: int, timeout: float = 15.0) -> tuple[int, dict]:
        deadline = time.time() + timeout
        with self.cond:
            while True:
                for i in range(start, len(self.notifications)):
                    msg = self.notifications[i]
                    if predicate(msg):
                        return i, msg
                remaining = deadline - time.time()
                if remaining <= 0:
                    raise TimeoutError("timed out waiting for ACP notification")
                self.cond.wait(remaining)

    def notification_count(self) -> int:
        with self.cond:
            return len(self.notifications)

    def select_option(self, params: dict, allow: bool) -> str:
        options = params.get("options") or []
        want_kind = "allow_once" if allow else "reject_once"
        if not allow:
            for opt in options:
                if opt.get("kind") == "reject_once" or opt.get("optionId") in ("reject_once", "deepzora_write_deny"):
                    return opt.get("optionId")
        for opt in options:
            if opt.get("kind") == want_kind:
                return opt.get("optionId")
            if allow and opt.get("optionId") in ("allow_once", "deepzora_write_once"):
                return opt.get("optionId")
        raise RuntimeError(f"permission options lack {want_kind}: {options}")

    def set_permission_allow(self, allow: bool) -> None:
        def decide(params: dict) -> str:
            return self.select_option(params, allow)
        self.decider = decide

    def close(self, timeout: float = 10.0) -> None:
        try:
            self.proc.stdin.close()
        except Exception:
            pass
        try:
            self.proc.wait(timeout=timeout)
        except Exception:
            self.proc.terminate()
            try:
                self.proc.wait(timeout=5)
            except Exception:
                self.proc.kill()
        try:
            self.stderr_file.close()
        except Exception:
            pass


def sha256_file(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def write_host_fixture(home: Path, workspace: Path, provider_url: str) -> None:
    (home / ".env").write_text("DEEPZORA_TEST_KEY=host-example-key\n")
    (home / "config.toml").write_text(f'''default_model = "mock/mock-model"

[agent]
system_prompt = "Base documentation prompt."

[environment]
enabled = false

[permissions]
ask = ["write_file"]

[[providers]]
name = "mock"
kind = "openai"
base_url = "{provider_url}"
models = ["mock-model"]
api_key_env = "DEEPZORA_TEST_KEY"
''')
    (home / "presets").mkdir(parents=True, exist_ok=True)
    (home / "presets" / "docs-assistant.md").write_text('''---
name: Docs Assistant
tools: [read_file, write_file]
---
You organize project documents into concise summaries.
''')
    (workspace / "docs").mkdir(parents=True, exist_ok=True)
    (workspace / "docs" / "guide.md").write_text("# Guide\n\nAlpha beta documentation.\n")
    for rel in ("guides/intro.md", "reference/api.md", "misc/notes.md"):
        target = workspace / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text("# " + target.stem.title() + "\n\nOrganizer fixture.\n")


def install_organizer_fixture(repo: Path, home: Path) -> None:
    root = home / "plugins" / "docs-organizer"
    (root / "bin").mkdir(parents=True, exist_ok=True)
    build = subprocess.run(
        ["go", "build", "-o", str(root / "bin" / "docs-organizer"), "./examples/docs-organizer"],
        cwd=str(repo), text=True, capture_output=True, timeout=180,
    )
    if build.returncode != 0:
        raise RuntimeError("docs-organizer sidecar build failed: " + build.stderr.strip()[-1000:])
    shutil.copytree(repo / "examples" / "docs-organizer" / "skills", root / "skills", dirs_exist_ok=True)
    shutil.copy2(repo / "examples" / "docs-organizer" / "deepzora-plugin.json", root / "deepzora-plugin.json")
    (home / "plugin-packages.json").write_text(
        json.dumps(
            {
                "version": 1,
                "plugins": [
                    {
                        "name": "docs-organizer",
                        "source": str(repo / "examples" / "docs-organizer"),
                        "root": "plugins/docs-organizer",
                        "version": "0.1.0",
                        "description": "Portable document organizer example",
                        "manifestKind": "deepzora",
                        "enabled": True,
                        "authorizedTier": "full_trust",
                    }
                ],
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )


def child_env(home: Path) -> dict[str, str]:
    env = os.environ.copy()
    for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
        env.pop(key, None)
    env.update({
        "HOME": str(home),
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_STATE_HOME": str(home),
        "DEEPZORA_CACHE_HOME": str(home / "cache"),
        "DEEPZORA_CREDENTIALS_STORE": "file",
        "USERPROFILE": str(home),
        "XDG_CONFIG_HOME": str(home / ".config"),
        "AppData": str(home / "AppData"),
        "DEEPZORA_LANG": "en",
    })
    return env


def prompt_text(client: ACPHost, session_id: str, text: str, timeout: float = 30.0) -> tuple[dict, int]:
    start = client.notification_count()
    result = client.call("session/prompt", {
        "sessionId": session_id,
        "prompt": [{"type": "text", "text": text}],
    }, timeout=timeout)
    return result, start


def wait_for_extension_command(client: ACPHost, session_id: str, command_name: str, timeout: float = 20.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        with client.cond:
            for note in client.notifications:
                if note.get("method") != "session/update":
                    continue
                params = note.get("params") or {}
                if params.get("sessionId") != session_id:
                    continue
                update = params.get("update") or {}
                if update.get("sessionUpdate") != "available_commands_update":
                    continue
                for cmd in update.get("availableCommands") or []:
                    if cmd.get("name") == command_name:
                        return True
        time.sleep(0.1)
    return False


def collect_chunks(notifications: list[dict], session_id: str) -> str:
    out = []
    for msg in notifications:
        if msg.get("method") != "session/update":
            continue
        params = msg.get("params") or {}
        if params.get("sessionId") != session_id:
            continue
        update = params.get("update") or {}
        if update.get("sessionUpdate") == "agent_message_chunk":
            content = update.get("content") or {}
            if content.get("type") == "text":
                out.append(str(content.get("text") or ""))
    return "".join(out)


def tool_approval_option(result: dict) -> dict | None:
    for option in result.get("configOptions") or []:
        if option.get("id") == "tool_approval":
            return option
    return None


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", required=True)
    parser.add_argument("--evidence", default="")
    parser.add_argument("--repo", default="")
    args = parser.parse_args()
    binary = Path(args.binary).resolve()
    if not binary.exists():
        print(f"engine binary not found: {binary}", file=sys.stderr)
        return 2
    repo = Path(args.repo).resolve() if args.repo else Path.cwd()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-07/evidence/acp-host"
    evidence.mkdir(parents=True, exist_ok=True)
    checks: dict[str, bool] = {}
    details: dict[str, object] = {}
    provider = MockProvider()
    tmp = Path(tempfile.mkdtemp(prefix="deepzora-acp-host-"))
    home = tmp / "home"
    workspace = tmp / "workspace"
    home.mkdir()
    workspace.mkdir()
    write_host_fixture(home, workspace, provider.url)
    install_organizer_fixture(repo, home)
    env = child_env(home)
    summary_path = workspace / "summary.md"
    denied_path = workspace / "denied.md"
    session_id = ""
    try:
        # Engine A: new host with required capability negotiation.
        client = ACPHost(binary, env, workspace, evidence / "engine-a.stderr.log")
        init = client.call("initialize", {
            "protocolVersion": 1,
            "clientInfo": {"name": "python-acp-host", "version": "1.0"},
            "clientCapabilities": {
                "_meta": {
                    "deepzora.com": {
                        "applicationConfig": {"supported": True, "schemaVersion": 1, "required": True},
                        "presets": {"supported": True, "schemaVersion": 1, "required": True},
                        "modules": {"supported": True, "schemaVersion": 1, "required": True},
                        "ui": {"supported": True, "schemaVersion": 1, "required": True, "surfaces": ["text", "tool_cards", "extension_surface"]},
                        "extensionSurface": {"supported": True, "schemaVersion": 1},
                    }
                }
            },
        })
        caps = ((init.get("agentCapabilities") or {}).get("_meta") or {}).get("deepzora.com") or {}
        checks["initialize_advertises_new_capabilities"] = all(
            (caps.get(name) or {}).get("supported") is True
            for name in ("applicationConfig", "presets", "modules", "ui")
        )
        surface_capability = caps.get("extensionSurface") or {}
        checks["initialize_advertises_extension_surface"] = (
            surface_capability.get("supported") is True
            and surface_capability.get("schemaVersion") == 1
        )
        details["agentCapabilities"] = caps

        # New host opens a restricted session with preset/modules/UI/permission cap.
        new_result = client.call("session/new", {
            "cwd": str(workspace),
            "_meta": {
                "deepzora.com": {
                    "applicationConfig": {
                        "schemaVersion": 1,
                        "preset": "docs-assistant",
                        "toolCeiling": ["read_file", "write_file"],
                        "builtinTools": ["read_file", "write_file"],
                        "modules": {"browser": False, "team": False},
                        "permissionMode": "workspace-write",
                    },
                    "ui": {"surfaces": ["text", "tool_cards", "extension_surface"]},
                }
            },
        })
        session_id = new_result.get("sessionId") or ""
        checks["restricted_session_created"] = bool(session_id)
        applied = (((new_result.get("_meta") or {}).get("deepzora.com") or {}).get("applicationConfig") or {})
        details["sessionNewMeta"] = new_result.get("_meta")
        checks["session_new_reports_applied_restrictions"] = (
            applied.get("applied") is True
            and applied.get("preset") == "docs-assistant"
            and applied.get("permissionMode") == "workspace-write"
        )
        approval_option = tool_approval_option(new_result)
        checks["permission_selector_capped"] = (
            approval_option is not None
            and [opt.get("value") for opt in approval_option.get("options") or []]
            == ["read-only", "workspace-write"]
        )

        # Extension command discovery and structured panel output for the
        # portable docs-organizer sidecar through the same restricted session.
        organizer_advertised = wait_for_extension_command(client, session_id, "docs-organizer:organize")
        checks["extension_action_command_advertised"] = organizer_advertised
        organizer_start = client.notification_count()
        organizer_result, _ = prompt_text(client, session_id, "/docs-organizer:organize")
        organizer_panel = None
        organizer_text = ""
        for note in client.notifications[organizer_start:]:
            if note.get("method") != "session/update":
                continue
            params = note.get("params") or {}
            if params.get("sessionId") != session_id:
                continue
            update = params.get("update") or {}
            if update.get("sessionUpdate") == "_deepzora.com/extension_surface":
                surface = ((update.get("_meta") or {}).get("deepzora.com") or {}).get("extensionSurface") or {}
                if surface.get("pluginId") == "docs-organizer" and surface.get("surfaceId") == "organizer-panel" and surface.get("kind") == "panel":
                    organizer_panel = surface
            if update.get("sessionUpdate") == "agent_message_chunk":
                content = update.get("content") or {}
                if content.get("type") == "text":
                    organizer_text += str(content.get("text") or "")
        panel_items = (organizer_panel or {}).get("panel", {}).get("items") or []
        panel_actions = [a.get("actionId") for a in ((organizer_panel or {}).get("panel", {}).get("actions") or []) if isinstance(a, dict)]
        checks["extension_action_prompt_end_turn"] = organizer_result.get("stopReason") == "end_turn"
        checks["extension_panel_structured_notification"] = (
            organizer_panel is not None
            and len(panel_items) == 4
            and sorted(item.get("id") for item in panel_items if isinstance(item, dict))
            == ["docs/guide.md", "guides/intro.md", "misc/notes.md", "reference/api.md"]
            and panel_actions == ["apply", "cancel"]
            and (organizer_panel or {}).get("panel", {}).get("title") == "Organize documents"
            and (organizer_panel or {}).get("panel", {}).get("draggable") is True
        )
        checks["extension_panel_text_fallback"] = "Organize documents" in organizer_text
        details["organizerPanel"] = organizer_panel

        # The same portable sidecar also serves cancel/apply through ACP
        # slash commands; cancel writes nothing and repeated apply is idempotent.
        organized_path = workspace / "organize-summary.md"
        cancel_result, cancel_start = prompt_text(client, session_id, "/docs-organizer:cancel")
        cancel_text = collect_chunks(client.notifications[cancel_start:], session_id)
        checks["extension_action_cancel_no_write"] = (
            cancel_result.get("stopReason") == "end_turn"
            and not organized_path.exists()
            and "Cancelled; no files written." in cancel_text
        )
        apply_result, apply_start = prompt_text(client, session_id, "/docs-organizer:apply")
        apply_text = collect_chunks(client.notifications[apply_start:], session_id)
        expected_organized = (
            b"# Document organization summary\n\n"
            b"## Guides\n- docs/guide.md\n- guides/intro.md\n\n"
            b"## Reference\n- reference/api.md\n\n"
            b"## Archive\n- misc/notes.md\n\n"
        )
        organized_bytes = organized_path.read_bytes() if organized_path.exists() else b""
        organized_mode = (organized_path.stat().st_mode & 0o777) if organized_path.exists() else 0
        organized_sha = hashlib.sha256(organized_bytes).hexdigest() if organized_bytes else ""
        repeat_apply_result, repeat_apply_start = prompt_text(client, session_id, "/docs-organizer:apply")
        repeat_apply_text = collect_chunks(client.notifications[repeat_apply_start:], session_id)
        repeat_organized = organized_path.read_bytes() if organized_path.exists() else b""
        checks["extension_action_apply_writes_summary_once"] = (
            apply_result.get("stopReason") == "end_turn"
            and organized_bytes == expected_organized
            and organized_mode == 0o600
            and "Summary written once to organize-summary.md." in apply_text
        )
        checks["extension_action_repeat_apply_is_idempotent"] = (
            repeat_apply_result.get("stopReason") == "end_turn"
            and repeat_organized == organized_bytes
            and "Summary already exists; no duplicate write." in repeat_apply_text
        )
        details["organizedSummary"] = {
            "sha256": organized_sha,
            "bytes": len(organized_bytes),
            "mode": oct(organized_mode),
        }

        # 1) Same docs task as WP-06: read the doc, then write summary after approval.
        client.set_permission_allow(True)
        read_result, read_start = prompt_text(client, session_id, "READ_DOCS summarize the guide")
        checks["read_task_end_turn"] = read_result.get("stopReason") == "end_turn"
        read_text = collect_chunks(client.notifications, session_id)
        checks["read_task_streamed_answer"] = "Read the guide." in read_text

        result, write_start = prompt_text(client, session_id, "WRITE_SUMMARY create summary")
        checks["write_task_end_turn"] = result.get("stopReason") == "end_turn"
        summary_bytes = summary_path.read_bytes() if summary_path.exists() else b""
        checks["summary_written_once"] = summary_bytes == b"# Summary\n\nOrganized docs.\n"
        details["summaryContent"] = summary_bytes.decode("utf-8", "replace")
        details["summarySha256"] = hashlib.sha256(summary_bytes).hexdigest() if summary_bytes else ""
        approval_writes = [p for p in client.permission_requests if "write_file" in json.dumps(p)]
        checks["write_required_approval"] = len(approval_writes) >= 1

        # 2) Deny keeps the file untouched.
        client.set_permission_allow(False)
        result, deny_start = prompt_text(client, session_id, "DENY_WRITE refuse this write")
        checks["deny_task_end_turn"] = result.get("stopReason") == "end_turn"
        checks["denied_file_absent"] = not denied_path.exists()
        deny_notices = client.notifications[deny_start:]
        checks["deny_reported_declined"] = "Write declined." in collect_chunks(deny_notices, session_id)

        # 3) Repeat the same write request: result identical, file still one summary.
        client.set_permission_allow(True)
        before_repeat = summary_path.read_bytes()
        result, repeat_start = prompt_text(client, session_id, "WRITE_SUMMARY repeat same request")
        checks["repeat_task_end_turn"] = result.get("stopReason") == "end_turn"
        checks["repeat_file_unchanged"] = summary_path.read_bytes() == before_repeat == b"# Summary\n\nOrganized docs.\n"
        repeat_chunks = collect_chunks(client.notifications[repeat_start:], session_id)
        checks["repeat_text_stable"] = "Summary written." in repeat_chunks

        # 4) Cancel an active turn and confirm the host keeps working.
        slow_future = client.call_async("session/prompt", {
            "sessionId": session_id,
            "prompt": [{"type": "text", "text": "SLOW wait forever"}],
        })
        wait_start = client.notification_count()
        deadline = time.time() + 15
        saw_working = False
        while time.time() < deadline:
            count = client.notification_count()
            if "working" in collect_chunks(client.notifications, session_id):
                saw_working = True
                break
            time.sleep(0.05)
        checks["cancel_saw_streamed_text"] = saw_working
        client.notify("session/cancel", {"sessionId": session_id})
        cancelled_msg = slow_future.result(timeout=15)
        cancelled_result = cancelled_msg.get("result") or {}
        checks["cancel_stop_reason_cancelled"] = cancelled_result.get("stopReason") == "cancelled"

        client.set_permission_allow(True)
        after_cancel, after_start = prompt_text(client, session_id, "hello after cancel")
        checks["session_usable_after_cancel"] = (
            after_cancel.get("stopReason") == "end_turn"
            and "Hello from host mock" in collect_chunks(client.notifications[after_start:], session_id)
        )

        # 5) Trying to widen the capped permission mode fails.
        try:
            client.call("session/set_config_option", {
                "sessionId": session_id, "configId": "tool_approval", "value": "danger-full-access",
            })
            checks["cannot_widen_permission_cap"] = False
        except RPCError:
            checks["cannot_widen_permission_cap"] = True
        try:
            client.call("_deepzora.com/session/reloadExtensions", {"sessionId": session_id})
            checks["restricted_session_reload_ok"] = True
        except RPCError as exc:
            checks["restricted_session_reload_ok"] = False
            details["reloadError"] = str(exc)
        try:
            client.call("session/set_config_option", {
                "sessionId": session_id, "configId": "tool_approval", "value": "danger-full-access",
            })
            checks["reload_preserves_permission_cap"] = False
        except RPCError:
            checks["reload_preserves_permission_cap"] = True
        # Unknown module/malformed meta fails before a session exists.
        try:
            client.call("session/new", {
                "cwd": str(workspace),
                "_meta": {"deepzora.com": {"applicationConfig": {"modules": {"mystery-module": False}}}},
            })
            checks["unknown_module_rejected"] = False
        except RPCError:
            checks["unknown_module_rejected"] = True
        try:
            client.call("session/new", {
                "cwd": str(workspace),
                "_meta": {"deepzora.com": "not-an-object"},
            })
            checks["malformed_meta_rejected"] = False
        except RPCError:
            checks["malformed_meta_rejected"] = True

        # Verify preset/modules/tool ceiling reached the provider request and credentials were isolated.
        requests = provider.snapshot()
        checks["provider_auth_from_isolated_home"] = bool(requests) and all(
            r["authorization"] == "Bearer host-example-key" for r in requests
        )
        tools_seen = sorted({tool for r in requests for tool in r["tools"]})
        details["providerToolsSeen"] = tools_seen
        checks["provider_tools_restricted"] = (
            "read_file" in tools_seen
            and "write_file" in tools_seen
            and "bash" not in tools_seen
            and not any(tool.startswith("browser_") for tool in tools_seen)
        )
        system_prompts = "\n".join(r["system"] for r in requests)
        checks["preset_applied"] = "You organize project documents into concise summaries." in system_prompts
        details["providerRequestCount"] = len(requests)
        details["permissionRequestCount"] = len(client.permission_requests)
        details["permissionRequests"] = [
            {
                "title": ((p.get("toolCall") or {}).get("title") or ""),
                "kind": ((p.get("toolCall") or {}).get("kind") or ""),
                "options": [opt.get("kind") for opt in p.get("options") or []],
            }
            for p in client.permission_requests
        ]
        client.close()

        # Engine B: old editor without new fields opens unrestricted legacy session.
        legacy_client = ACPHost(binary, env, workspace, evidence / "engine-b.stderr.log")
        legacy_init = legacy_client.call("initialize", {"protocolVersion": 1})
        checks["old_editor_initialize"] = (
            (legacy_init.get("agentCapabilities") or {}).get("loadSession") is True
        )
        legacy_new = legacy_client.call("session/new", {"cwd": str(workspace)})
        legacy_id = legacy_new.get("sessionId") or ""
        legacy_options = tool_approval_option(legacy_new)
        checks["old_editor_new_session_defaults"] = (
            bool(legacy_id)
            and legacy_new.get("_meta") is None
            and legacy_options is not None
            and [opt.get("value") for opt in legacy_options.get("options") or []]
            == ["read-only", "workspace-write", "danger-full-access"]
        )
        legacy_client.set_permission_allow(True)
        legacy_res, legacy_start = prompt_text(legacy_client, legacy_id, "hello old editor")
        checks["old_editor_prompt_works"] = (
            legacy_res.get("stopReason") == "end_turn"
            and "Hello from host mock" in collect_chunks(legacy_client.notifications[legacy_start:], legacy_id)
        )
        checks["old_editor_extension_command_advertised"] = wait_for_extension_command(
            legacy_client, legacy_id, "docs-organizer:organize"
        )
        legacy_organizer_start = legacy_client.notification_count()
        legacy_organizer_result, _ = prompt_text(legacy_client, legacy_id, "/docs-organizer:organize")
        legacy_organizer_notes = legacy_client.notifications[legacy_organizer_start:]
        legacy_organizer_text = collect_chunks(legacy_organizer_notes, legacy_id)
        legacy_structured = any(
            ((note.get("params") or {}).get("update") or {}).get("sessionUpdate") == "_deepzora.com/extension_surface"
            for note in legacy_organizer_notes
            if note.get("method") == "session/update"
        )
        checks["old_editor_extension_panel_text_fallback"] = (
            legacy_organizer_result.get("stopReason") == "end_turn"
            and "Organize documents" in legacy_organizer_text
            and not legacy_structured
        )
        legacy_client.close()

        # Engine C: old editor resumes the restricted session without new fields.
        reopen_client = ACPHost(binary, env, workspace, evidence / "engine-c.stderr.log")
        reopen_client.call("initialize", {"protocolVersion": 1})
        loaded = reopen_client.call("session/load", {"sessionId": session_id, "cwd": str(workspace)})
        loaded_meta = (((loaded.get("_meta") or {}).get("deepzora.com") or {}).get("applicationConfig") or {})
        loaded_option = tool_approval_option(loaded)
        checks["restricted_session_reopen_preserves_meta"] = (
            loaded_meta.get("applied") is True and loaded_meta.get("preset") == "docs-assistant"
        )
        checks["restricted_session_reopen_keeps_cap"] = (
            loaded_option is not None
            and [opt.get("value") for opt in loaded_option.get("options") or []]
            == ["read-only", "workspace-write"]
        )
        try:
            reopen_client.call("session/set_config_option", {
                "sessionId": session_id, "configId": "tool_approval", "value": "danger-full-access",
            })
            checks["reopened_session_cannot_widen"] = False
        except RPCError:
            checks["reopened_session_cannot_widen"] = True
        try:
            reopen_client.call("session/load", {
                "sessionId": session_id,
                "cwd": str(workspace),
                "_meta": {"deepzora.com": {"applicationConfig": {"schemaVersion": 1, "permissionMode": "read-only"}}},
            })
            checks["reopen_conflicting_restrictions_rejected"] = False
        except RPCError:
            checks["reopen_conflicting_restrictions_rejected"] = True
        reopen_client.set_permission_allow(True)
        reopen_res, reopen_start = prompt_text(reopen_client, session_id, "hello reopened")
        checks["reopened_session_still_works"] = (
            reopen_res.get("stopReason") == "end_turn"
            and "Hello from host mock" in collect_chunks(reopen_client.notifications[reopen_start:], session_id)
        )
        # History replayed on load includes the earlier restricted conversation.
        replay_text = collect_chunks(reopen_client.notifications, session_id)
        checks["reopened_session_replayed_history"] = "Read the guide." in replay_text or "Summary written." in replay_text
        reopen_client.close()

        # Engine D: a new host requiring an unsupported capability schema must fail initialization.
        bad_client = ACPHost(binary, env, workspace, evidence / "engine-d.stderr.log")
        try:
            bad_client.call("initialize", {
                "protocolVersion": 1,
                "clientCapabilities": {
                    "_meta": {
                        "deepzora.com": {
                            "applicationConfig": {"supported": True, "schemaVersion": 2, "required": True},
                        }
                    }
                },
            })
            checks["unsupported_required_capability_rejected"] = False
        except RPCError:
            checks["unsupported_required_capability_failed_before_session"] = True
            checks["unsupported_required_capability_rejected"] = True
        bad_client.close()

        # Final filesystem comparison with the WP-06 task.
        checks["final_summary_matches_wp06"] = summary_path.exists() and summary_path.read_bytes() == b"# Summary\n\nOrganized docs.\n"
        checks["final_denied_absent"] = not denied_path.exists()

        passed = all(checks.values())
        evidence_data = {
            "commit": subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
            "platform": {
                "system": platform.system(),
                "release": platform.release(),
                "machine": platform.machine(),
            },
            "python": sys.version.split()[0],
            "engine_binary": {
                "path": str(binary),
                "sha256": sha256_file(binary),
                "bytes": binary.stat().st_size,
            },
            "checks": checks,
            "details": details,
            "permission_requests": details.get("permissionRequests", []),
            "passed": passed,
            "known_limits": [
                "Linux and Windows ACP host runs are not exercised by this macOS evidence.",
                "The mock provider replays fixed SSE responses; no live vendor model endpoint is called.",
            ],
        }
        (evidence / "evidence.json").write_text(json.dumps(evidence_data, indent=2, ensure_ascii=False) + "\n")
        print(json.dumps(evidence_data, indent=2, ensure_ascii=False))
        return 0 if passed else 1
    finally:
        provider.close()
        shutil.rmtree(tmp, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
