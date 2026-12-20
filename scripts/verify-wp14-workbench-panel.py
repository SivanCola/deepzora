#!/usr/bin/env python3
"""Verify shared Rust/WASM workbench extension panel bucket cycling and actions.

Serves the built Rune web bundle and a contract-shaped fake WebSocket service so
no model/provider or native plugin is needed. The fake service completes the
real ready/Version/workspace/history/runtime handshake, then emits a real
extension_surface panel event. The test drives the Rune accessibility mirror to
cycle a document bucket and invoke the declared apply/cancel actions, asserting
the exact InvokeExtensionAction command and rendered reply.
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
TOKEN = "panel-verify-token"
SOCKET_KEY = "panel-verify-socket-key"


class Server(ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True

    def __init__(self, addr, handler, dist: Path):
        super().__init__(addr, handler)
        self.dist = dist
        self.lock = threading.Lock()
        self.actions: list[dict[str, object]] = []
        self.prompt_answers: list[dict[str, object]] = []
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
        panel_sent = False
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
                if not panel_sent:
                    panel_sent = True
                    event = {
                        "kind": "extension_surface",
                        "sessionId": "s1",
                        "seq": 7,
                        "extension": {
                            "pluginId": "docs-organizer",
                            "surfaceId": "p1",
                            "sessionId": "s1",
                            "generation": 2,
                            "kind": "panel",
                            "panel": {
                                "title": "Organize documents",
                                "description": "Drag documents into buckets in the host panel, then apply or cancel.",
                                "draggable": True,
                                "buckets": [
                                    {"id": "guides", "label": "Guides"},
                                    {"id": "reference", "label": "Reference"},
                                    {"id": "archive", "label": "Archive"},
                                ],
                                "items": [
                                    {
                                        "id": "docs/intro.md",
                                        "label": "intro.md",
                                        "detail": "docs/intro.md",
                                        "bucket": "guides",
                                    },
                                    {
                                        "id": "misc/notes.md",
                                        "label": "notes.md",
                                        "detail": "misc/notes.md",
                                        "bucket": "archive",
                                    },
                                ],
                                "actions": [
                                    {"actionId": "apply", "label": "Apply"},
                                    {"actionId": "cancel", "label": "Cancel"},
                                ],
                            },
                        },
                    }
                    self.send_ws({"event": "agent:event", "args": [event]})
            elif method == "ResolvePromptForTab":
                with self.server.lock:
                    self.server.prompt_answers.append(
                        {"method": method, "args": args, "at": time.time()}
                    )
                self.send_ws({"id": req_id, "value": None})
            elif method == "InvokeExtensionAction":
                with self.server.lock:
                    self.server.actions.append(
                        {"method": method, "args": args, "at": time.time()}
                    )
                name = str(args[1]) if len(args) > 1 else ""
                if name.endswith(":cancel"):
                    message = "Cancelled; no files written."
                elif name.endswith(":refresh"):
                    message = "Card refreshed."
                else:
                    message = "Summary written: organize-summary.md"
                self.send_ws({"id": req_id, "value": message})
                if name.endswith(":apply"):
                    self.send_ws(
                        {
                            "event": "agent:event",
                            "args": [
                                {
                                    "kind": "extension_surface",
                                    "sessionId": "s1",
                                    "seq": 8,
                                    "extension": {
                                        "pluginId": "docs-organizer",
                                        "surfaceId": "organizer-card",
                                        "sessionId": "s1",
                                        "generation": 2,
                                        "kind": "card",
                                        "card": {
                                            "title": "Organizer summary",
                                            "markdown": "Summary ready for review",
                                            "actions": [
                                                {"actionId": "refresh", "label": "Refresh"}
                                            ],
                                        },
                                    },
                                }
                            ],
                        }
                    )
                elif name.endswith(":cancel"):
                    self.send_ws(
                        {
                            "event": "agent:event",
                            "args": [
                                {
                                    "kind": "extension_surface",
                                    "sessionId": "s1",
                                    "seq": 9,
                                    "extension": {
                                        "pluginId": "docs-organizer",
                                        "surfaceId": "organizer-result",
                                        "sessionId": "s1",
                                        "generation": 2,
                                        "kind": "notification",
                                        "notification": {
                                            "title": "Organisation canceled",
                                            "body": "No files were written.",
                                            "severity": "info",
                                        },
                                    },
                                }
                            ],
                        }
                    )
                    self.send_ws(
                        {
                            "event": "agent:event",
                            "args": [
                                {
                                    "kind": "extension_status",
                                    "sessionId": "s1",
                                    "seq": 10,
                                    "extension": {
                                        "pluginId": "docs-organizer",
                                        "surfaceId": "organizer-status",
                                        "sessionId": "s1",
                                        "generation": 2,
                                        "kind": "status",
                                        "status": {
                                            "label": "Organizer canceled",
                                            "detail": "No files were written.",
                                        },
                                    },
                                }
                            ],
                        }
                    )
                    self.send_ws(
                        {
                            "event": "agent:event",
                            "args": [
                                {
                                    "kind": "ask_request",
                                    "sessionId": "s1",
                                    "seq": 11,
                                    "promptId": "ask-1",
                                    "turnId": "turn-1",
                                    "runtimeEpoch": "epoch-1",
                                    "promptKind": "ask",
                                    "ask": {
                                        "id": "ask-1",
                                        "turnId": "turn-1",
                                        "questions": [
                                            {
                                                "id": "q1",
                                                "header": "Bucket",
                                                "prompt": "Where should notes go?",
                                                "options": [
                                                    {
                                                        "label": "Guides",
                                                        "description": "Guides bucket",
                                                    },
                                                    {
                                                        "label": "Archive",
                                                        "description": "Archive bucket",
                                                    },
                                                ],
                                            }
                                        ],
                                    },
                                }
                            ],
                        }
                    )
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


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dist", type=Path, default=Path("desktop-rust/target/wp-14-web-release"))
    parser.add_argument("--evidence", type=Path, default=Path("docs/plans/deepzora-refactor/wp-14/evidence/panel-action"))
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
                "() => document.body.innerText.includes('Organize documents')",
                timeout=30000,
            )
            checks["panel_rendered_after_runtime_handshake"] = True
            body_initial = page.locator("body").inner_text()
            checks["initial_bucket_visible"] = "2. notes.md [Archive]" in body_initial
            checks["cancel_action_visible"] = bool(
                page.get_by_role("button", name="Cancel").count()
            )
            page.screenshot(path=str(evidence / "panel-initial.png"))

            click_button(page, r"2\. notes\.md \[Archive\]")
            page.wait_for_function(
                "() => document.body.innerText.includes('2. notes.md [Guides]')",
                timeout=10000,
            )
            checks["item_click_cycles_bucket"] = True
            page.screenshot(path=str(evidence / "panel-cycled.png"))

            click_button(page, r"^Apply$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Summary written: organize-summary.md')",
                timeout=10000,
            )
            checks["apply_reply_rendered"] = True
            page.wait_for_function(
                "() => document.body.innerText.includes('Inbox (1)')",
                timeout=10000,
            )
            checks["extension_card_added_to_inbox"] = True
            page.screenshot(path=str(evidence / "panel-applied.png"))

            click_button(page, r"^Cancel$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Inbox (2)') && document.body.innerText.includes('Organizer canceled · No files were written.')",
                timeout=10000,
            )
            checks["extension_notification_added_to_inbox"] = True
            checks["extension_status_rendered"] = True
            click_button(page, r"^Inbox \(2\)$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Organisation canceled') && document.body.innerText.includes('Organizer summary')",
                timeout=10000,
            )
            checks["extension_surfaces_visible_in_inbox"] = True

            click_button(page, r"^Chat$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Where should notes go?')",
                timeout=10000,
            )
            checks["ask_prompt_rendered"] = True
            click_button(page, r"^Guides$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Answer submitted')",
                timeout=10000,
            )
            checks["ask_option_submits_answer"] = True
            click_button(page, r"^Refresh$")
            page.wait_for_function(
                "() => document.body.innerText.includes('Card refreshed.')",
                timeout=10000,
            )
            checks["card_action_reply_rendered"] = True

            with server.lock:
                actions = list(server.actions)
                answers = list(server.prompt_answers)
                unknown = list(server.unknown_methods)
            details["promptAnswers"] = answers
            if answers:
                answer_args = answers[0]["args"]
                checks["ask_resolve_command_shape"] = (
                    answers[0]["method"] == "ResolvePromptForTab"
                    and isinstance(answer_args, list)
                    and len(answer_args) == 6
                    and answer_args[0] == "tab-1"
                    and answer_args[1] == "ask-1"
                    and answer_args[2] == "turn-1"
                    and answer_args[3] == "epoch-1"
                    and answer_args[4] == "ask"
                    and isinstance(answer_args[5], dict)
                    and answer_args[5].get("questions")
                    == [{"questionId": "q1", "selected": ["Guides"]}]
                )
            else:
                checks["ask_resolve_command_shape"] = False
            details["actions"] = actions
            details["unknownMethods"] = unknown
            if len(actions) >= 3:
                apply_action = actions[0]
                cancel_action = actions[1]
                card_action = actions[2]
                card_args = card_action["args"]
                checks["card_action_command_shape"] = (
                    card_action["method"] == "InvokeExtensionAction"
                    and isinstance(card_args, list)
                    and len(card_args) == 3
                    and card_args[0] == "tab-1"
                    and card_args[1] == "/docs-organizer:refresh"
                    and card_args[2] == {}
                )
                apply_args = apply_action["args"]
                cancel_args = cancel_action["args"]
                checks["apply_command_shape"] = (
                    apply_action["method"] == "InvokeExtensionAction"
                    and isinstance(apply_args, list)
                    and len(apply_args) == 3
                    and apply_args[0] == "tab-1"
                    and apply_args[1] == "/docs-organizer:apply"
                    and isinstance(apply_args[2], dict)
                    and apply_args[2].get("surfaceId") == "p1"
                )
                items = []
                if len(apply_args) >= 3 and isinstance(apply_args[2], dict):
                    try:
                        items = json.loads(apply_args[2].get("items", "[]"))
                    except Exception:
                        items = []
                buckets = {item.get("id"): item.get("bucket") for item in items if isinstance(item, dict)}
                checks["apply_items_carry_cycled_assignment"] = (
                    buckets.get("misc/notes.md") == "guides"
                    and buckets.get("docs/intro.md") == "guides"
                )
                checks["cancel_command_shape"] = (
                    cancel_action["method"] == "InvokeExtensionAction"
                    and cancel_args[0] == "tab-1"
                    and cancel_args[1] == "/docs-organizer:cancel"
                    and isinstance(cancel_args[2], dict)
                    and cancel_args[2].get("surfaceId") == "p1"
                )
            else:
                checks["apply_command_shape"] = False
                checks["apply_items_carry_cycled_assignment"] = False
                checks["cancel_command_shape"] = False
                checks["card_action_command_shape"] = False
            checks["no_unknown_commands"] = not unknown
            checks["no_page_errors"] = not errors
            checks["no_failed_requests"] = not failed_requests
            browser.close()
    finally:
        server.shutdown()
        server.server_close()

    result = {
        "scenario": "WP-14-workbench-extension-panel-action",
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
