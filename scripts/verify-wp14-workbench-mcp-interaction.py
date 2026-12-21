#!/usr/bin/env python3
"""Verify shared Rust/WASM workbench MCP interaction (elicitation) handling.

Serves the built Rune web bundle and a contract-shaped fake WebSocket service.
The fake service completes the real ready/Version/workspace/history/runtime
handshake, then emits real mcp_interaction events: a bounded form (required
text, oneOf select, boolean), a URL-mode elicitation, and an unsupported enum
schema. The test drives the Rune accessibility mirror, submits accept/decline/
cancel decisions, and asserts the exact ResolvePromptForTab commands.
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import json
import re
import struct
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
PROTOCOL = 11
DIGEST = "sha256:fafeb86298f17ff57db417e8d68e5a57f087f5da938817e7fbc575aba08f3e82"
TOKEN = "mcp-verify-token"
SOCKET_KEY = "mcp-verify-socket-key"


class Server(ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True

    def __init__(self, addr, handler, dist: Path):
        super().__init__(addr, handler)
        self.dist = dist
        self.lock = threading.Lock()
        self.answers: list[dict[str, object]] = []
        self.unknown_methods: list[str] = []


def ws_frame(payload: bytes, opcode: int = 1) -> bytes:
    header = bytes([0x80 | opcode])
    length = len(payload)
    if length < 126:
        header += bytes([length])
    elif length < (1 << 16):
        header += bytes([126]) + struct.pack("!H", length)
    else:
        header += bytes([127]) + struct.pack("!Q", length)
    return header + payload


class Handler(BaseHTTPRequestHandler):
    server: Server

    def log_message(self, *_args):
        pass

    def do_POST(self):
        if self.path != "/web/auth":
            self.send_error(404)
            return
        if self.headers.get("Authorization") != f"Bearer {TOKEN}":
            self.send_response(401)
            self.end_headers()
            return
        body = json.dumps({"socketKey": SOCKET_KEY}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == "/web/socket":
            self.handle_socket()
            return
        rel = self.path.split("?", 1)[0]
        if rel == "/":
            rel = "/index.html"
        target = (self.server.dist / rel.lstrip("/")).resolve()
        if not str(target).startswith(str(self.server.dist.resolve())) or not target.is_file():
            self.send_error(404)
            return
        data = target.read_bytes()
        mime = {
            ".html": "text/html; charset=utf-8",
            ".js": "text/javascript; charset=utf-8",
            ".wasm": "application/wasm",
            ".json": "application/json",
            ".ttf": "font/ttf",
            ".css": "text/css",
        }.get(target.suffix, "application/octet-stream")
        self.send_response(200)
        self.send_header("Content-Type", mime)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def send_ws(self, value: object) -> None:
        payload = json.dumps(value).encode()
        self.connection.sendall(ws_frame(payload))

    def recv_ws(self) -> str | None:
        head = self.rfile.read(2)
        if len(head) < 2:
            return None
        opcode = head[0] & 0x0F
        masked = bool(head[1] & 0x80)
        length = head[1] & 0x7F
        if length == 126:
            length = struct.unpack("!H", self.rfile.read(2))[0]
        elif length == 127:
            length = struct.unpack("!Q", self.rfile.read(8))[0]
        mask = self.rfile.read(4) if masked else b""
        data = bytearray(self.rfile.read(length))
        if masked:
            for index in range(len(data)):
                data[index] ^= mask[index % 4]
        if opcode == 8:
            return None
        if opcode == 9:
            self.connection.sendall(ws_frame(bytes(data), opcode=10))
            return ""
        if opcode != 1:
            return ""
        return data.decode()

    def send_agent_event(self, event: dict[str, object]) -> None:
        self.send_ws({"event": "agent:event", "args": [event]})

    def send_form_interaction(self) -> None:
        self.send_agent_event(
            {
                "kind": "mcp_interaction",
                "sessionId": "s1",
                "seq": 7,
                "promptId": "mcp-1",
                "turnId": "turn-1",
                "runtimeEpoch": "epoch-1",
                "promptKind": "mcp",
                "mcpInteraction": {
                    "id": "mcp-1",
                    "server": "docs",
                    "mode": "form",
                    "message": "Save metadata?",
                    "requestedSchema": {
                        "type": "object",
                        "properties": {
                            "title": {"type": "string", "title": "Title"},
                            "bucket": {
                                "type": "string",
                                "title": "Bucket",
                                "oneOf": [
                                    {"const": "guides", "title": "Guides"},
                                    {"const": "archive", "title": "Archive"},
                                ],
                            },
                            "archived": {
                                "type": "boolean",
                                "title": "Archived",
                                "default": False,
                            },
                        },
                        "required": ["title", "bucket"],
                    },
                },
            }
        )

    def send_url_interaction(self) -> None:
        self.send_agent_event(
            {
                "kind": "mcp_interaction",
                "sessionId": "s1",
                "seq": 9,
                "promptId": "mcp-url",
                "turnId": "turn-2",
                "runtimeEpoch": "epoch-1",
                "promptKind": "mcp",
                "mcpInteraction": {
                    "id": "mcp-url",
                    "server": "github",
                    "mode": "url",
                    "message": "Authorize the app",
                    "url": "https://example.com/authorize?state=1",
                },
            }
        )

    def send_unsupported_interaction(self) -> None:
        self.send_agent_event(
            {
                "kind": "mcp_interaction",
                "sessionId": "s1",
                "seq": 11,
                "promptId": "mcp-bad",
                "turnId": "turn-3",
                "runtimeEpoch": "epoch-1",
                "promptKind": "mcp",
                "mcpInteraction": {
                    "id": "mcp-bad",
                    "server": "docs",
                    "mode": "form",
                    "message": "Legacy enum form",
                    "requestedSchema": {
                        "type": "object",
                        "properties": {
                            "kind": {"type": "string", "enum": ["a", "b"]},
                        },
                    },
                },
            }
        )

    def send_prompt_answered(self, prompt_id: str, seq: int, state: str) -> None:
        self.send_agent_event(
            {
                "kind": "prompt_answered",
                "sessionId": "s1",
                "seq": seq,
                "promptId": prompt_id,
                "interactionState": state,
            }
        )

    def handle_socket(self):
        key = self.headers.get("Sec-WebSocket-Key", "")
        if not key or "Upgrade" not in self.headers.get("Connection", ""):
            self.send_error(400)
            return
        accept = base64.b64encode(hashlib.sha1((key + GUID).encode()).digest()).decode()
        offered = self.headers.get("Sec-WebSocket-Protocol", "")
        if f"deepzora-web-key.{SOCKET_KEY}" not in offered:
            self.send_error(403)
            return
        self.connection.sendall(
            (
                "HTTP/1.1 101 Switching Protocols\r\n"
                "Upgrade: websocket\r\n"
                "Connection: Upgrade\r\n"
                f"Sec-WebSocket-Accept: {accept}\r\n"
                "Sec-WebSocket-Protocol: deepzora-web\r\n\r\n"
            ).encode()
        )
        self.send_ws({"ready": True, "protocolVersion": PROTOCOL, "digest": DIGEST})
        interaction_sent = False
        while True:
            try:
                raw = self.recv_ws()
            except (EOFError, OSError):
                break
            if raw is None:
                break
            if not raw:
                continue
            try:
                request = json.loads(raw)
            except Exception:
                continue
            req_id = request.get("id")
            method = request.get("method", "")
            args = request.get("args", [])
            if method == "Version":
                self.send_ws({"id": req_id, "value": "0.1.0"})
            elif method == "GetWorkspaceSnapshot":
                self.send_ws(
                    {
                        "id": req_id,
                        "value": {"workspaces": [{"title": "Fake", "sessionIds": ["s1"]}]},
                    }
                )
            elif method == "ListSessions":
                self.send_ws(
                    {"id": req_id, "value": [{"sessionId": "s1", "title": "Fake Session"}]}
                )
            elif method == "ReadSessionHistory":
                self.send_ws(
                    {
                        "id": req_id,
                        "value": {
                            "messages": [],
                            "startTurn": 0,
                            "endTurn": 0,
                            "totalTurns": 0,
                            "hasOlder": False,
                        },
                    }
                )
            elif method == "GetRuntimeStateSnapshot":
                self.send_ws(
                    {
                        "id": req_id,
                        "value": {
                            "sessions": [
                                {"open": True, "tabId": "tab-1", "sessionId": "s1"}
                            ]
                        },
                    }
                )
                if not interaction_sent:
                    interaction_sent = True
                    self.send_form_interaction()
            elif method == "ResolvePromptForTab":
                with self.server.lock:
                    self.server.answers.append(
                        {"method": method, "args": args, "at": time.time()}
                    )
                self.send_ws({"id": req_id, "value": None})
                prompt_id = str(args[1]) if len(args) > 1 else ""
                if prompt_id == "mcp-1":
                    self.send_prompt_answered("mcp-1", 8, "answered")
                    self.send_url_interaction()
                elif prompt_id == "mcp-url":
                    self.send_prompt_answered("mcp-url", 10, "rejected")
                    self.send_unsupported_interaction()
                elif prompt_id == "mcp-bad":
                    self.send_prompt_answered("mcp-bad", 12, "cancelled")
            else:
                with self.server.lock:
                    self.server.unknown_methods.append(str(method))
                self.send_ws({"id": req_id, "value": None})


def click_button(page, pattern: str) -> None:
    button = page.get_by_role("button", name=re.compile(pattern))
    button.wait_for(state="visible", timeout=20000)
    box = button.bounding_box()
    if not box:
        raise AssertionError(f"button {pattern!r} has no bounding box")
    page.mouse.click(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)


def type_into(page, role: str, name: str, text: str) -> None:
    field = page.get_by_role(role, name=name, exact=True)
    field.wait_for(state="visible", timeout=20000)
    box = field.bounding_box()
    if not box:
        raise AssertionError(f"{role} {name!r} has no bounding box")
    page.mouse.click(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
    page.wait_for_timeout(100)
    page.keyboard.type(text)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=Path, default=Path("desktop-rust/target/wp-14-web-release"))
    parser.add_argument("--evidence", type=Path, default=Path("docs/plans/deepzora-refactor/wp-14/evidence/mcp-interaction"))
    args = parser.parse_args()
    repo = Path(__file__).resolve().parent.parent
    dist = (repo / args.dist).resolve() if not args.dist.is_absolute() else args.dist.resolve()
    evidence = (repo / args.evidence).resolve() if not args.evidence.is_absolute() else args.evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    for name in ("index.html", "app.js", "app_bg.wasm", "assets.json"):
        if not (dist / name).exists():
            raise SystemExit(f"missing web build artifact {dist / name}")

    server = Server(("127.0.0.1", 0), Handler, dist)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    errors: list[str] = []
    failed_requests: list[str] = []
    checks: dict[str, bool] = {}
    details: dict[str, object] = {}
    try:
        from playwright.sync_api import sync_playwright

        with sync_playwright() as p:
            browser = p.chromium.launch(headless=True)
            page = browser.new_page(viewport={"width": 1000, "height": 820})
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on(
                "requestfailed",
                lambda request: failed_requests.append(request.url),
            )
            page.goto(
                f"http://127.0.0.1:{port}/#token={TOKEN}",
                wait_until="load",
                timeout=60000,
            )
            page.wait_for_function(
                "() => document.body.innerText.includes('Save metadata?')",
                timeout=30000,
            )
            body_form = page.locator("body").inner_text()
            checks["form_interaction_rendered"] = (
                "MCP interaction" in body_form
                and "docs · Form" in body_form
                and "Title *" in body_form
                and "Bucket *" in body_form
            )
            checks["form_actions_visible"] = all(
                page.get_by_role("button", name=name).count() > 0
                for name in ("Submit", "Decline", "Cancel")
            )
            checks["mcp_interaction_added_to_inbox"] = "Inbox (1)" in body_form
            page.screenshot(path=str(evidence / "form-initial.png"))

            click_button(page, r"^Submit$")
            page.wait_for_function(
                "() => document.body.innerText.includes('required')",
                timeout=10000,
            )
            checks["empty_required_form_blocks_submit"] = True
            page.screenshot(path=str(evidence / "form-required.png"))

            type_into(page, "textbox", "Title", "Notes")
            click_button(page, r"^Bucket: Archive$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Bucket: Archive (selected)')",
                timeout=10000,
            )
            click_button(page, r"^Archived: No$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Archived: Yes')",
                timeout=10000,
            )
            checks["form_controls_update_values"] = True
            page.screenshot(path=str(evidence / "form-filled.png"))

            click_button(page, r"^Submit$")
            page.wait_for_function(
                "() => document.body.innerText.includes('MCP interaction accepted')",
                timeout=10000,
            )
            checks["form_accept_submits"] = True
            page.wait_for_function(
                "() => document.body.innerText.includes('Authorize the app')",
                timeout=10000,
            )
            body_url = page.locator("body").inner_text()
            checks["url_interaction_rendered"] = (
                "github · URL" in body_url
                and "github → example.com" in body_url
                and "https://example.com/authorize?state=1" in body_url
            )
            page.screenshot(path=str(evidence / "url-mode.png"))

            click_button(page, r"^Decline$")
            page.wait_for_function(
                "() => document.body.innerText.includes('MCP interaction declined')",
                timeout=10000,
            )
            checks["url_decline_submits"] = True

            page.wait_for_function(
                "() => document.body.innerText.includes('Legacy enum form')",
                timeout=10000,
            )
            body_unsupported = page.locator("body").inner_text()
            checks["unsupported_schema_rendered"] = (
                "Unsupported MCP form schema" in body_unsupported
            )
            page.screenshot(path=str(evidence / "unsupported.png"))

            click_button(page, r"^Submit$")
            page.wait_for_function(
                "() => document.body.innerText.includes('MCP form schema is unsupported')",
                timeout=10000,
            )
            with server.lock:
                answers_after_unsupported = len(server.answers)
            checks["unsupported_schema_blocks_submit"] = answers_after_unsupported == 2
            click_button(page, r"^Cancel$")
            page.wait_for_function(
                "() => document.body.innerText.includes('MCP interaction cancelled')",
                timeout=10000,
            )
            checks["unsupported_form_cancel_submits"] = True
            page.screenshot(path=str(evidence / "cancelled.png"))

            with server.lock:
                answers = list(server.answers)
                unknown = list(server.unknown_methods)
            details["answers"] = answers
            details["unknownMethods"] = unknown
            if len(answers) == 3:
                accept_args = answers[0]["args"]
                url_args = answers[1]["args"]
                cancel_args = answers[2]["args"]
                checks["accept_resolve_command_shape"] = (
                    answers[0]["method"] == "ResolvePromptForTab"
                    and isinstance(accept_args, list)
                    and len(accept_args) == 6
                    and accept_args[0] == "tab-1"
                    and accept_args[1] == "mcp-1"
                    and accept_args[2] == "turn-1"
                    and accept_args[3] == "epoch-1"
                    and accept_args[4] == "mcp"
                    and isinstance(accept_args[5], dict)
                    and accept_args[5].get("action") == "accept"
                    and accept_args[5].get("content")
                    == {"title": "Notes", "bucket": "archive", "archived": True}
                )
                checks["decline_resolve_command_shape"] = (
                    answers[1]["method"] == "ResolvePromptForTab"
                    and isinstance(url_args, list)
                    and len(url_args) == 6
                    and url_args[1] == "mcp-url"
                    and url_args[2] == "turn-2"
                    and url_args[4] == "mcp"
                    and isinstance(url_args[5], dict)
                    and url_args[5].get("action") == "decline"
                    and url_args[5].get("content") is None
                )
                checks["cancel_resolve_command_shape"] = (
                    answers[2]["method"] == "ResolvePromptForTab"
                    and isinstance(cancel_args, list)
                    and len(cancel_args) == 6
                    and cancel_args[1] == "mcp-bad"
                    and cancel_args[2] == "turn-3"
                    and cancel_args[4] == "mcp"
                    and isinstance(cancel_args[5], dict)
                    and cancel_args[5].get("action") == "cancel"
                    and cancel_args[5].get("content") is None
                )
            else:
                checks["accept_resolve_command_shape"] = False
                checks["decline_resolve_command_shape"] = False
                checks["cancel_resolve_command_shape"] = False
            checks["no_unknown_commands"] = not unknown
            checks["no_page_errors"] = not errors
            checks["no_failed_requests"] = not failed_requests
            browser.close()
    finally:
        server.shutdown()
        server.server_close()

    result = {
        "scenario": "WP-14-workbench-mcp-interaction",
        "passed": all(checks.values()),
        "checks": checks,
        "checkCount": len(checks),
        "passedCount": sum(1 for value in checks.values() if value),
        "errors": errors,
        "failedRequests": failed_requests,
        **details,
    }
    (evidence / "result.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    for key, value in checks.items():
        print(f"{'PASS' if value else 'FAIL'} {key}")
    print(f"{result['passedCount']}/{result['checkCount']} checks passed")
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
