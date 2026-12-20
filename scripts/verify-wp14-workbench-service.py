#!/usr/bin/env python3
"""Verify the shared Rust/WASM workbench against the real Go Web service.

Uses a real deepzora web process with --ui-dir pointing at the shared Rune
bundle, a local fixture config and an ephemeral API key that must never reach
the browser. A local mock OpenAI-compatible endpoint seeds one real session
turn through the existing Web UI first; the Rust/WASM workbench then loads
the real workspace, session list and non-empty session history through the
authenticated WebSocket while Go retains all execution authority.
"""
from __future__ import annotations

import argparse
import base64
import hashlib
from http.server import BaseHTTPRequestHandler, SimpleHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import queue
import re
import struct
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
from pathlib import Path


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=Path("bin/deepzora"))
    parser.add_argument("--dist", type=Path, default=Path("desktop-rust/target/wp-14-web-release"))
    parser.add_argument("--evidence", type=Path, default=Path("docs/plans/deepzora-refactor/wp-14/evidence/service-web"))
    parser.add_argument("--browser", choices=("chromium", "chrome", "msedge", "webkit"), default="chromium")
    parser.add_argument("--webkit-executable", type=Path, default=None)
    args = parser.parse_args()

    repo = Path(__file__).resolve().parent.parent
    binary = args.binary if args.binary.is_absolute() else (repo / args.binary)
    binary = binary.resolve()
    dist = args.dist if args.dist.is_absolute() else (repo / args.dist)
    dist = dist.resolve()
    evidence = args.evidence if args.evidence.is_absolute() else (repo / args.evidence)
    evidence = evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    if not binary.exists():
        print(f"missing CLI binary {binary}; build it first, for example: go build -o bin/deepzora ./cmd/deepzora", file=sys.stderr)
        return 2
    for name in ("index.html", "app.js", "app_bg.wasm", "assets.json"):
        if not (dist / name).exists():
            print(f"missing Rust Web UI asset {dist / name}; run make workbench-web-build", file=sys.stderr)
            return 2

    root = Path(tempfile.mkdtemp(prefix="deepzora-wp14-service-"))
    home = root / "home"
    home.mkdir()
    workspace = root / "workspace"
    workspace.mkdir()
    model_secret = "wp14-secret-must-not-reach-browser"
    mcp_server_path = root / "wp14_elicit_mcp.py"
    mcp_server_path.write_text(
        r'''#!/usr/bin/env python3
import json
import sys


def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()


SCHEMA = {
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
        "archived": {"type": "boolean", "title": "Archived", "default": False},
    },
    "required": ["title", "bucket"],
}
LEGACY_SCHEMA = {
    "type": "object",
    "properties": {"kind": {"type": "string", "title": "Kind", "enum": ["a", "b"]}},
}

for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    try:
        request = json.loads(line)
    except Exception:
        continue
    request_id = request.get("id")
    method = request.get("method", "")
    params = request.get("params") or {}
    if request_id is None:
        continue
    if method == "initialize":
        send(
            {
                "jsonrpc": "2.0",
                "id": request_id,
                "result": {
                    "protocolVersion": "2026-07-28",
                    "serverInfo": {"name": "wp14elicit", "version": "1"},
                    "capabilities": {"tools": {}},
                },
            }
        )
    elif method == "server/discover":
        send(
            {
                "jsonrpc": "2.0",
                "id": request_id,
                "error": {"code": -32601, "message": "Method not found"},
            }
        )
    elif method == "tools/list":
        send(
            {
                "jsonrpc": "2.0",
                "id": request_id,
                "result": {
                    "tools": [
                        {
                            "name": "ask_metadata",
                            "description": "Ask the user for document metadata",
                            "inputSchema": {"type": "object", "properties": {}},
                        },
                        {
                            "name": "ask_url",
                            "description": "Ask the user to authorize a URL",
                            "inputSchema": {"type": "object", "properties": {}},
                        },
                        {
                            "name": "ask_legacy",
                            "description": "Ask with a legacy enum schema",
                            "inputSchema": {"type": "object", "properties": {}},
                        },
                    ]
                },
            }
        )
    elif method == "tools/call":
        tool_name = str(params.get("name", ""))
        request_key = (
            "url" if tool_name == "ask_url" else "legacy" if tool_name == "ask_legacy" else "metadata"
        )
        responses = params.get("inputResponses")
        if isinstance(responses, dict) and isinstance(responses.get(request_key), dict):
            response = responses[request_key]
            action = str(response.get("action", ""))
            content = response.get("content") or {}
            if request_key == "metadata":
                text = "elicitation:" + action + ":" + json.dumps(content, sort_keys=True)
            elif request_key == "url":
                text = "url-elicitation:" + action
            else:
                text = "legacy-elicitation:" + action
            send(
                {
                    "jsonrpc": "2.0",
                    "id": request_id,
                    "result": {"content": [{"type": "text", "text": text}]},
                }
            )
        elif request_key == "url":
            send(
                {
                    "jsonrpc": "2.0",
                    "id": request_id,
                    "result": {
                        "resultType": "input_required",
                        "requestState": "wp14-url-v1",
                        "inputRequests": {
                            "url": {
                                "method": "elicitation/create",
                                "params": {
                                    "mode": "url",
                                    "message": "Authorize the app",
                                    "url": "https://example.com/authorize?state=1",
                                    "elicitationId": "elicit-1",
                                },
                            }
                        },
                    },
                }
            )
        elif request_key == "legacy":
            send(
                {
                    "jsonrpc": "2.0",
                    "id": request_id,
                    "result": {
                        "resultType": "input_required",
                        "requestState": "wp14-legacy-v1",
                        "inputRequests": {
                            "legacy": {
                                "method": "elicitation/create",
                                "params": {
                                    "mode": "form",
                                    "message": "Legacy enum form",
                                    "requestedSchema": LEGACY_SCHEMA,
                                },
                            }
                        },
                    },
                }
            )
        else:
            send(
                {
                    "jsonrpc": "2.0",
                    "id": request_id,
                    "result": {
                        "resultType": "input_required",
                        "requestState": "wp14-meta-v1",
                        "inputRequests": {
                            "metadata": {
                                "method": "elicitation/create",
                                "params": {
                                    "mode": "form",
                                    "message": "Save metadata?",
                                    "requestedSchema": SCHEMA,
                                },
                            }
                        },
                    },
                }
            )
    elif method == "ping":
        send({"jsonrpc": "2.0", "id": request_id, "result": {}})
    else:
        send(
            {
                "jsonrpc": "2.0",
                "id": request_id,
                "error": {"code": -32601, "message": "Method not found"},
            }
        )
''',
        encoding="utf-8",
    )
    seed_requests: list[dict[str, object]] = []
    aborted_streams: list[str] = []

    class Provider(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            body = json.dumps({"data": [{"id": "model", "object": "model"}]}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            length = int(self.headers.get("Content-Length", "0"))
            raw = self.rfile.read(length)
            try:
                payload = json.loads(raw or b"{}")
            except Exception:
                payload = {}
            prompt = ""
            tool_results = 0
            tool_text = ""
            messages = payload.get("messages") if isinstance(payload, dict) else None
            if isinstance(messages, list):
                last_user = -1
                for index, message in enumerate(messages):
                    if isinstance(message, dict) and message.get("role") == "user":
                        last_user = index
                if last_user >= 0:
                    turn_messages = messages[last_user:]
                    content = turn_messages[0].get("content")
                    prompt = content if isinstance(content, str) else json.dumps(content)
                    for message in turn_messages[1:]:
                        if isinstance(message, dict) and message.get("role") == "tool":
                            tool_results += 1
                            tool_content = message.get("content")
                            tool_text = (
                                tool_content
                                if isinstance(tool_content, str)
                                else json.dumps(tool_content, sort_keys=True)
                            )
            tool_call = None
            custom_tool_call = None
            tool_names: list[str] = []
            tool_entries = payload.get("tools") if isinstance(payload, dict) else None
            if isinstance(tool_entries, list):
                for entry in tool_entries:
                    if not isinstance(entry, dict):
                        continue
                    function = entry.get("function") if isinstance(entry.get("function"), dict) else {}
                    name = str(function.get("name") or entry.get("name") or "")
                    if name:
                        tool_names.append(name)
            if "APPROVAL_PROMPT" in prompt:
                if tool_results == 0:
                    kind = "approval_call"
                    tool_call = (
                        "rust-approval-write",
                        workspace / "rust-approval.txt",
                        "APPROVED_WRITE\n",
                    )
                else:
                    kind = "approval_done"
            elif "DENY_PROMPT" in prompt:
                if tool_results == 0:
                    kind = "deny_call"
                    tool_call = (
                        "rust-deny-write",
                        workspace / "rust-deny.txt",
                        "DENIED_WRITE\n",
                    )
                else:
                    kind = "deny_done"
            elif "NEWSESSION_PROMPT" in prompt:
                kind = "newsession"
            elif "SESSION_PROMPT" in prompt:
                if tool_results == 0:
                    kind = "session_call_one"
                    tool_call = (
                        "rust-session-one",
                        workspace / "session-one.txt",
                        "SESSION_ONE\n",
                    )
                elif tool_results == 1:
                    kind = "session_call_two"
                    tool_call = (
                        "rust-session-two",
                        workspace / "session-two.txt",
                        "SESSION_TWO\n",
                    )
                else:
                    kind = "session_done"
            elif "SLOW_PROMPT" in prompt:
                kind = "slow"
            elif "FAIL_PROMPT" in prompt:
                kind = "fail"
            elif "RECOVER_PROMPT" in prompt:
                kind = "recover"
            elif "RETRY_PROMPT" in prompt:
                kind = "retry"
            elif "KEYBOARD_PROMPT" in prompt:
                kind = "keyboard"
            elif "MCP_URL_PROMPT" in prompt:
                if tool_results == 0:
                    if "use_capability" in tool_names:
                        kind = "mcp_url_call"
                        custom_tool_call = (
                            f"rust-mcp-url-{len(seed_requests)}",
                            "use_capability",
                            {
                                "action": "call",
                                "capability_id": "mcp-tool:wp14elicit/ask_url",
                                "arguments": {},
                            },
                        )
                    else:
                        kind = "mcp_url_missing"
                else:
                    kind = "mcp_url_done"
            elif "MCP_CANCEL_PROMPT" in prompt:
                if tool_results == 0:
                    if "use_capability" in tool_names:
                        kind = "mcp_cancel_call"
                        custom_tool_call = (
                            f"rust-mcp-cancel-{len(seed_requests)}",
                            "use_capability",
                            {
                                "action": "call",
                                "capability_id": "mcp-tool:wp14elicit/ask_legacy",
                                "arguments": {},
                            },
                        )
                    else:
                        kind = "mcp_cancel_missing"
                else:
                    kind = "mcp_cancel_done"
            elif "MCP_PROMPT" in prompt:
                if tool_results == 0:
                    if "use_capability" in tool_names:
                        kind = "mcp_call"
                        custom_tool_call = (
                            f"rust-mcp-{len(seed_requests)}",
                            "use_capability",
                            {
                                "action": "call",
                                "capability_id": "mcp-tool:wp14elicit/ask_metadata",
                                "arguments": {},
                            },
                        )
                    else:
                        kind = "mcp_missing"
                else:
                    kind = "mcp_done"
            elif "LIVE_PROMPT" in prompt:
                kind = "live"
            else:
                kind = "seed"
            request_record = {
                "path": self.path,
                "authorized": self.headers.get("Authorization") == f"Bearer {model_secret}",
                "model": payload.get("model", "") if isinstance(payload, dict) else "",
                "kind": kind,
                "toolResults": tool_results,
            }
            if str(kind).startswith("mcp_"):
                request_record["toolNames"] = tool_names[:40]
            seed_requests.append(request_record)
            if kind == "fail":
                body = json.dumps(
                    {
                        "error": {
                            "message": "mock provider failure",
                            "type": "invalid_request_error",
                            "code": "mock_failure",
                        }
                    }
                ).encode()
                self.send_response(400)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                self.wfile.flush()
                return
            if kind == "slow":
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.end_headers()
                try:
                    for index in range(60):
                        chunk = json.dumps(
                            {
                                "choices": [
                                    {
                                        "index": 0,
                                        "delta": {"content": f"SLOW_CHUNK_{index:02d} "},
                                        "finish_reason": None,
                                    }
                                ]
                            }
                        )
                        self.wfile.write(("data: " + chunk + "\n\n").encode())
                        self.wfile.flush()
                        time.sleep(0.2)
                    done = json.dumps(
                        {
                            "choices": [
                                {
                                    "index": 0,
                                    "delta": {"content": "SLOW_DONE"},
                                    "finish_reason": "stop",
                                }
                            ]
                        }
                    )
                    self.wfile.write(("data: " + done + "\n\n").encode())
                    self.wfile.write(b"data: [DONE]\n\n")
                    self.wfile.flush()
                except (BrokenPipeError, ConnectionResetError, OSError):
                    aborted_streams.append("slow")
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            if tool_call is not None:
                call_id, path, content = tool_call
                delta_payload = {
                    "tool_calls": [{
                        "index": 0,
                        "id": call_id,
                        "type": "function",
                        "function": {
                            "name": "write_file",
                            "arguments": json.dumps({"path": str(path), "content": content}),
                        },
                    }]
                }
                finish = "tool_calls"
            elif custom_tool_call is not None:
                call_id, tool_name, arguments = custom_tool_call
                delta_payload = {
                    "tool_calls": [{
                        "index": 0,
                        "id": call_id,
                        "type": "function",
                        "function": {
                            "name": tool_name,
                            "arguments": json.dumps(arguments),
                        },
                    }]
                }
                finish = "tool_calls"
            else:
                content = {
                    "live": "LIVE_REPLY",
                    "approval_done": "APPROVAL_DONE",
                    "deny_done": "DENY_DONE",
                    "session_done": "SESSION_DONE",
                    "recover": "RECOVER_REPLY",
                    "retry": "RETRY_REPLY",
                    "keyboard": "KEYBOARD_REPLY",
                    "newsession": "NEWSESSION_REPLY",
                    "mcp_done": "MCP_DONE " + tool_text,
                    "mcp_missing": "MCP_TOOL_MISSING",
                    "mcp_url_done": "MCP_URL_DONE " + tool_text,
                    "mcp_url_missing": "MCP_URL_TOOL_MISSING",
                    "mcp_cancel_done": "MCP_CANCEL_DONE " + tool_text,
                    "mcp_cancel_missing": "MCP_CANCEL_TOOL_MISSING",
                }.get(kind, "SEEDED_REPLY")
                delta_payload = {"content": content}
                finish = "stop"
            delta = json.dumps({"choices": [{"index": 0, "delta": delta_payload, "finish_reason": None}]})
            done = json.dumps({"choices": [{"index": 0, "delta": {}, "finish_reason": finish}]})
            self.wfile.write(("data: " + delta + "\n\n").encode())
            self.wfile.write(("data: " + done + "\n\n").encode())
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    provider_port = provider.server_address[1]
    threading.Thread(target=provider.serve_forever, daemon=True).start()

    class MarketMCPHandler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *_args):
            return

        def do_POST(self):
            length = int(self.headers.get("Content-Length", "0") or 0)
            raw = self.rfile.read(length)
            try:
                request = json.loads(raw.decode("utf-8"))
            except Exception:
                self.send_response(400)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            if request.get("id") is None:
                self.send_response(202)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            method = request.get("method")
            if method == "initialize":
                result = {
                    "protocolVersion": "2026-07-28",
                    "serverInfo": {"name": "wp14market", "version": "1"},
                    "capabilities": {"tools": {}},
                }
            elif method == "tools/list":
                result = {
                    "tools": [
                        {
                            "name": "market_tool",
                            "description": "Marketplace fixture tool",
                            "inputSchema": {"type": "object", "properties": {}},
                        }
                    ]
                }
            elif method == "tools/call":
                result = {"content": [{"type": "text", "text": "market ok"}]}
            else:
                result = {}
            body = json.dumps({"jsonrpc": "2.0", "id": request["id"], "result": result}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    market_mcp = ThreadingHTTPServer(("127.0.0.1", 0), MarketMCPHandler)
    market_mcp_port = market_mcp.server_address[1]
    threading.Thread(target=market_mcp.serve_forever, daemon=True).start()
    market_mcp_url = f"http://127.0.0.1:{market_mcp_port}/mcp"

    class MarketRegistryHandler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *_args):
            return

        def do_GET(self):
            parsed = urllib.parse.urlparse(self.path)
            params = urllib.parse.parse_qs(parsed.query)
            search = params.get("search", [""])[0].strip().lower()
            if parsed.path != "/v0.1/servers":
                self.send_response(404)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            if search in {"wp14", "io.example/wp14market"}:
                payload = {
                    "servers": [
                        {
                            "server": {
                                "name": "io.example/wp14market",
                                "title": "WP14 Market",
                                "description": "Fixture marketplace server",
                                "version": "1.0.0",
                                "remotes": [{"type": "streamable-http", "url": market_mcp_url}],
                            }
                        }
                    ]
                }
                body = json.dumps(payload).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            if search in {"cached", "io.example/cached"}:
                body = b"registry unavailable"
                self.send_response(503)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            body = json.dumps({"servers": []}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    market_registry = ThreadingHTTPServer(("127.0.0.1", 0), MarketRegistryHandler)
    market_registry_port = market_registry.server_address[1]
    threading.Thread(target=market_registry.serve_forever, daemon=True).start()

    oauth_state = {
        "codeChallenge": "",
        "registeredRedirect": "",
        "tokenRequests": 0,
        "authorizedRequests": 0,
    }
    oauth_lock = threading.Lock()
    oauth_mcp_url = ""
    oauth_resource_metadata_url = ""
    oauth_issuer_url = ""

    class OAuthMCPHandler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *_args):
            return

        def write_json(self, payload, status=200, headers=None):
            body = json.dumps(payload).encode("utf-8")
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            for key, value in (headers or {}).items():
                self.send_header(key, value)
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            parsed = urllib.parse.urlparse(self.path)
            if parsed.path == "/.well-known/oauth-protected-resource":
                self.write_json(
                    {
                        "resource": oauth_mcp_url,
                        "authorization_servers": [oauth_issuer_url],
                        "scopes_supported": ["mcp:connect"],
                    }
                )
                return
            if parsed.path == "/.well-known/oauth-authorization-server":
                self.write_json(
                    {
                        "issuer": oauth_issuer_url,
                        "authorization_endpoint": oauth_issuer_url + "/authorize",
                        "token_endpoint": oauth_issuer_url + "/token",
                        "registration_endpoint": oauth_issuer_url + "/register",
                        "code_challenge_methods_supported": ["S256"],
                        "token_endpoint_auth_methods_supported": ["client_secret_basic"],
                    }
                )
                return
            if parsed.path == "/authorize":
                body = b"authorize page"
                self.send_response(200)
                self.send_header("Content-Type", "text/plain")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()

        def do_DELETE(self):
            self.send_response(200)
            self.send_header("Content-Length", "0")
            self.end_headers()

        def do_POST(self):
            parsed = urllib.parse.urlparse(self.path)
            length = int(self.headers.get("Content-Length", "0") or 0)
            raw = self.rfile.read(length)
            if parsed.path == "/register":
                try:
                    registration = json.loads(raw.decode("utf-8"))
                except Exception:
                    self.write_json({"error": "invalid_client_metadata"}, status=400)
                    return
                redirects = registration.get("redirect_uris") or []
                if len(redirects) == 1 and isinstance(redirects[0], str):
                    with oauth_lock:
                        oauth_state["registeredRedirect"] = redirects[0]
                self.write_json(
                    {
                        "client_id": "deepzora-test",
                        "client_secret": "client-secret",
                        "token_endpoint_auth_method": "client_secret_basic",
                    }
                )
                return
            if parsed.path == "/token":
                header = self.headers.get("Authorization", "")
                valid_client = False
                if header.startswith("Basic "):
                    try:
                        decoded = base64.b64decode(header[6:]).decode("utf-8")
                        user, password = decoded.split(":", 1)
                        valid_client = (user, password) == ("deepzora-test", "client-secret")
                    except Exception:
                        valid_client = False
                if not valid_client:
                    self.write_json({"error": "invalid_client"}, status=401)
                    return
                try:
                    form = urllib.parse.parse_qs(raw.decode("utf-8"))
                except Exception:
                    self.write_json({"error": "invalid_request"}, status=400)
                    return
                verifier = (form.get("code_verifier") or [""])[0]
                challenge = base64.urlsafe_b64encode(
                    hashlib.sha256(verifier.encode("utf-8")).digest()
                ).decode("ascii").rstrip("=")
                with oauth_lock:
                    expected_challenge = oauth_state["codeChallenge"]
                if not expected_challenge and oauth_launch_log.exists():
                    try:
                        launch_lines = [
                            line for line in oauth_launch_log.read_text(encoding="utf-8").splitlines()
                            if line.strip()
                        ]
                        if launch_lines:
                            expected_challenge = str(json.loads(launch_lines[-1]).get("challenge", ""))
                            with oauth_lock:
                                oauth_state["codeChallenge"] = expected_challenge
                    except Exception:
                        expected_challenge = ""
                if not verifier or challenge != expected_challenge:
                    self.write_json({"error": "invalid_grant"}, status=400)
                    return
                if (form.get("resource") or [""])[0] != oauth_mcp_url:
                    self.write_json({"error": "invalid_target"}, status=400)
                    return
                with oauth_lock:
                    oauth_state["tokenRequests"] += 1
                self.write_json(
                    {
                        "access_token": "fixture-oauth-token",
                        "refresh_token": "fixture-refresh-token",
                        "token_type": "Bearer",
                        "expires_in": 3600,
                        "scope": "mcp:connect",
                    }
                )
                return
            if parsed.path == "/mcp":
                if self.headers.get("Authorization") != "Bearer fixture-oauth-token":
                    self.send_response(401)
                    self.send_header(
                        "WWW-Authenticate",
                        f'Bearer resource_metadata="{oauth_resource_metadata_url}", scope="mcp:connect"',
                    )
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                    return
                with oauth_lock:
                    oauth_state["authorizedRequests"] += 1
                try:
                    request = json.loads(raw.decode("utf-8"))
                except Exception:
                    self.write_json({"error": "invalid_request"}, status=400)
                    return
                if request.get("id") is None:
                    self.send_response(202)
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                    return
                method = request.get("method")
                if method == "initialize":
                    result = {
                        "protocolVersion": "2026-07-28",
                        "serverInfo": {"name": "wp14oauth", "version": "1"},
                        "capabilities": {"tools": {}},
                    }
                elif method == "tools/list":
                    result = {
                        "tools": [
                            {
                                "name": "oauth_tool",
                                "description": "OAuth fixture tool",
                                "inputSchema": {"type": "object", "properties": {}},
                            }
                        ]
                    }
                elif method == "tools/call":
                    result = {"content": [{"type": "text", "text": "oauth ok"}]}
                else:
                    result = {}
                self.write_json({"jsonrpc": "2.0", "id": request["id"], "result": result})
                return
            self.write_json({"error": "not_found"}, status=404)

    oauth_mcp = ThreadingHTTPServer(("127.0.0.1", 0), OAuthMCPHandler)
    oauth_mcp_port = oauth_mcp.server_address[1]
    threading.Thread(target=oauth_mcp.serve_forever, daemon=True).start()
    oauth_issuer_url = f"http://127.0.0.1:{oauth_mcp_port}"
    oauth_mcp_url = oauth_issuer_url + "/mcp"
    oauth_resource_metadata_url = oauth_issuer_url + "/.well-known/oauth-protected-resource"
    (home / "config.toml").write_text(
        'default_model = "wp14/model"\n'
        "[desktop]\n"
        'language = "en"\n'
        "check_updates = false\n"
        "telemetry = false\n"
        "metrics = false\n"
        'default_tool_approval_mode = "workspace-write"\n'
        "[permissions]\n"
        'ask = ["write_file"]\n'
        "[[providers]]\n"
        'name = "wp14"\n'
        'kind = "openai"\n'
        f'base_url = "http://127.0.0.1:{provider_port}/v1"\n'
        'models = ["model", "model2"]\n'
        'api_key_env = "DEEPZORA_WP14_KEY"\n'
        "[[plugins]]\n"
        'name = "wp14elicit"\n'
        f"command = {json.dumps(sys.executable)}\n"
        f"args = [{json.dumps(str(mcp_server_path))}]\n"
        "auto_start = true\n"
        "[[plugins]]\n"
        'name = "wp14auth"\n'
        'type = "http"\n'
        'url = "http://127.0.0.1:1/mcp?access_token=fixture-token"\n'
        "auto_start = false\n"
        "[[plugins]]\n"
        'name = "wp14oauth"\n'
        'type = "http"\n'
        f"url = {json.dumps(oauth_mcp_url)}\n"
        "auto_start = true\n",
        encoding="utf-8",
    )
    (home / ".env").write_text(f"DEEPZORA_WP14_KEY={model_secret}\n", encoding="utf-8")
    os.chmod(home / ".env", 0o600)
    cache_root = root / "deepzora-cache"
    cache_root.mkdir(parents=True, exist_ok=True)
    cache_key = "cached\x0050"
    cache_file = cache_root / "mcp-registry-v0.1.json"
    cache_file.write_text(
        json.dumps(
            {
                "queryFetchedAt": {cache_key: time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())},
                "queries": {
                    cache_key: [
                        {
                            "name": "io.example/cached",
                            "suggestedName": "wp14cached",
                            "title": "Cached Server",
                            "description": "Cached fixture server",
                            "version": "1.0.0",
                            "installable": True,
                            "transport": "stdio",
                            "command": sys.executable,
                            "args": [str(mcp_server_path)],
                        }
                    ]
                },
            },
            indent=2,
        ),
        encoding="utf-8",
    )
    os.chmod(cache_file, 0o600)
    plugin_root = home / "plugins" / "wp14-demo"
    (plugin_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
    (plugin_root / "skills" / "plan").mkdir(parents=True, exist_ok=True)
    (plugin_root / "skills" / "plan" / "SKILL.md").write_text(
        "---\ndescription: WP-14 plugin toggle fixture\n---\nbody\n",
        encoding="utf-8",
    )
    (plugin_root / ".codex-plugin" / "plugin.json").write_text(
        json.dumps(
            {
                "name": "wp14-demo",
                "version": "1.2.0",
                "description": "WP-14 plugin toggle fixture",
                "skills": "./skills/",
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    module_plugin_root = home / "plugins" / "browser"
    (module_plugin_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
    (module_plugin_root / "skills").mkdir(parents=True, exist_ok=True)
    (module_plugin_root / ".codex-plugin" / "plugin.json").write_text(
        json.dumps(
            {
                "name": "browser",
                "version": "0.1.0",
                "description": "WP-14 official module fixture",
                "skills": "./skills/",
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    plugin_state_path = home / "plugin-packages.json"
    plugin_state_path.write_text(
        json.dumps(
            {
                "version": 1,
                "plugins": [
                    {
                        "name": "wp14-demo",
                        "root": "plugins/wp14-demo",
                        "version": "1.2.0",
                        "description": "WP-14 plugin toggle fixture",
                        "manifestKind": "codex",
                        "enabled": True,
                    },
                    {
                        "name": "browser",
                        "source": "plugincenter:official/browser",
                        "root": "plugins/browser",
                        "version": "0.1.0",
                        "description": "WP-14 official module fixture",
                        "manifestKind": "codex",
                        "enabled": True,
                    },
                ],
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    center_lock_path = home / "plugin-center.lock.json"
    center_lock_path.write_text(
        json.dumps(
            {
                "version": 1,
                "entries": [
                    {
                        "descriptor": {
                            "schemaVersion": 1,
                            "id": "official/browser",
                            "name": "browser",
                            "version": "0.1.0",
                            "description": "WP-14 official module fixture",
                            "platform": "darwin",
                            "arch": "arm64",
                            "engineVersion": ">=0.0.0",
                            "hostProtocol": "2",
                            "digest": "sha256:" + "0" * 64,
                            "signature": "fixture",
                        },
                        "enabled": True,
                    }
                ],
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )

    def plugin_fixture_enabled():
        try:
            state = json.loads(plugin_state_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            return None
        for plugin in state.get("plugins", []):
            if plugin.get("name") == "wp14-demo":
                return bool(plugin.get("enabled"))
        return None

    contract_text = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(
        encoding="utf-8"
    )
    protocol_version = int(
        re.search(r"pub const PROTOCOL_VERSION:\s*i64\s*=\s*(\d+);", contract_text).group(1)
    )
    contract_digest = re.search(
        r'pub const CONTRACT_DIGEST:\s*&str\s*=\s*"([^"]+)";', contract_text
    ).group(1)

    def start_handshake_mock(mode):
        records = {
            "auth": 0,
            "socket": 0,
            "protocolVersion": None,
            "digest": None,
            "protocols": [],
        }

        class Handler(SimpleHTTPRequestHandler):
            def __init__(self, *handler_args, **handler_kwargs):
                super().__init__(*handler_args, directory=str(dist), **handler_kwargs)

            def log_message(self, *_args):
                pass

            def do_POST(self):
                if urllib.parse.urlparse(self.path).path != "/web/auth":
                    self.send_error(404)
                    return
                length = int(self.headers.get("Content-Length", "0") or 0)
                if length > 0:
                    self.rfile.read(length)
                records["auth"] += 1
                body = b'{"socketKey":"handshake-mock-key"}'
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def do_GET(self):
                if urllib.parse.urlparse(self.path).path != "/web/socket":
                    super().do_GET()
                    return
                records["socket"] += 1
                key = self.headers.get("Sec-WebSocket-Key", "")
                records["protocols"].append(self.headers.get("Sec-WebSocket-Protocol", ""))
                accept = base64.b64encode(
                    hashlib.sha1(
                        (key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode("ascii")
                    ).digest()
                ).decode("ascii")
                self.wfile.write(
                    (
                        "HTTP/1.1 101 Switching Protocols\r\n"
                        "Upgrade: websocket\r\n"
                        "Connection: Upgrade\r\n"
                        f"Sec-WebSocket-Accept: {accept}\r\n"
                        "Sec-WebSocket-Protocol: deepzora-web\r\n"
                        "\r\n"
                    ).encode("ascii")
                )
                ready = {
                    "ready": True,
                    "protocolVersion": (
                        protocol_version + 1 if mode == "version" else protocol_version
                    ),
                    "digest": contract_digest if mode == "version" else "sha256:" + "0" * 64,
                }
                records["protocolVersion"] = ready["protocolVersion"]
                records["digest"] = ready["digest"]
                payload = json.dumps(ready).encode("utf-8")
                if len(payload) < 126:
                    frame = bytes([0x81, len(payload)]) + payload
                else:
                    frame = bytes([0x81, 126]) + struct.pack(">H", len(payload)) + payload
                self.wfile.write(frame)
                self.wfile.flush()
                time.sleep(0.4)
                self.close_connection = True

        class Server(ThreadingHTTPServer):
            request_queue_size = 128

        mock = Server(("127.0.0.1", 0), Handler)
        threading.Thread(target=mock.serve_forever, daemon=True).start()
        return mock, mock.server_address[1], records
    oauth_browser_dir = root / "oauth-browser-bin"
    oauth_browser_dir.mkdir(parents=True, exist_ok=True)
    oauth_launch_log = root / "oauth-browser-launch.jsonl"
    oauth_launcher = oauth_browser_dir / ("open" if sys.platform == "darwin" else "xdg-open")
    oauth_launcher.write_text(
        f"""#!{sys.executable}
import json, sys, urllib.parse, urllib.request
url = sys.argv[1] if len(sys.argv) > 1 else ""
parsed = urllib.parse.urlsplit(url)
query = urllib.parse.parse_qs(parsed.query)
record = {{
    "path": parsed.path,
    "method": (query.get("code_challenge_method") or [""])[0],
    "challenge": (query.get("code_challenge") or [""])[0],
    "resource": (query.get("resource") or [""])[0],
    "redirectUri": (query.get("redirect_uri") or [""])[0],
}}
with open({str(oauth_launch_log)!r}, "a", encoding="utf-8") as handle:
    handle.write(json.dumps(record) + "\\n")
redirect = urllib.parse.urlsplit(record["redirectUri"])
values = urllib.parse.parse_qs(redirect.query)
values["code"] = ["fixture-authorization-code"]
values["state"] = [(query.get("state") or [""])[0]]
callback = urllib.parse.urlunsplit(
    (redirect.scheme, redirect.netloc, redirect.path, urllib.parse.urlencode(values, doseq=True), "")
)
urllib.request.urlopen(callback, timeout=8).read()
""",
        encoding="utf-8",
    )
    os.chmod(oauth_launcher, 0o755)
    env = {
        **os.environ,
        "PATH": f"{oauth_browser_dir}{os.pathsep}{os.environ.get('PATH', '')}",
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_CACHE_HOME": str(cache_root),
        "DEEPZORA_WP14_KEY": model_secret,
        "DEEPZORA_MCP_REGISTRY_URL": f"http://127.0.0.1:{market_registry_port}",
        "XDG_CACHE_HOME": str(root / "cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "XDG_CONFIG_HOME": str(root / "config"),
    }
    command = [
        str(binary),
        "web",
        "--no-open",
        "--dir",
        str(workspace),
        "--ui-dir",
        str(dist),
    ]

    active: dict[str, object] = {}

    def launch_ui_browser(playwright):
        if args.browser == "chromium":
            return playwright.chromium.launch(headless=True)
        if args.browser == "chrome":
            return playwright.chromium.launch(headless=True, channel="chrome")
        if args.browser == "msedge":
            return playwright.chromium.launch(headless=True, channel="msedge")
        if args.webkit_executable is not None:
            return playwright.webkit.launch(
                headless=True, executable_path=str(args.webkit_executable)
            )
        try:
            return playwright.webkit.launch(headless=True)
        except Exception:
            candidates = sorted(
                Path.home().glob("Library/Caches/ms-playwright/webkit-*/pw_run.sh")
            )
            if not candidates:
                raise
            return playwright.webkit.launch(
                headless=True, executable_path=str(candidates[-1])
            )

    def start_service(cmd=None):
        process = subprocess.Popen(
            cmd or command,
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
        lines: queue.Queue[str] = queue.Queue()
        logs: list[str] = []

        def read_logs():
            assert process.stdout is not None
            for line in process.stdout:
                logs.append(line)
                lines.put(line)

        threading.Thread(target=read_logs, daemon=True).start()
        deadline = time.monotonic() + 45
        access_url = None
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError("CLI exited before startup: " + "".join(logs))
            try:
                line = lines.get(timeout=0.5)
            except queue.Empty:
                continue
            match = re.search(r"Deepzora Web: (http://127\.0\.0\.1:\d+/#token=[a-f0-9]+)", line)
            if match:
                access_url = match.group(1)
                break
        if not access_url:
            process.terminate()
            raise RuntimeError("CLI did not print an authenticated access URL: " + "".join(logs))
        token = urllib.parse.parse_qs(urllib.parse.urlparse(access_url).fragment)["token"][0]
        active.update(process=process, logs=logs, url=access_url, token=token)
        return access_url, token, process, logs

    def stop_service():
        process = active.get("process")
        if isinstance(process, subprocess.Popen) and process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=20)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
        return process.returncode if isinstance(process, subprocess.Popen) else None

    errors: list[str] = []
    console: list[str] = []
    ws_frames: list[dict[str, object]] = []
    requests_seen: list[str] = []
    checks: dict[str, bool] = {}
    data: dict[str, object] = {}
    screenshot_dir = evidence
    old_assets: list[str] = []
    provider_requests: list[str] = []

    try:
        from playwright.sync_api import sync_playwright
        seed_turn_ok = False
        seed_exit = None
        seed_request_count = 0
        seed_url, _, _, _ = start_service(
            [str(binary), "web", "--no-open", "--dir", str(workspace)]
        )
        with sync_playwright() as seed_playwright:
            seed_browser = seed_playwright.chromium.launch(headless=True)
            seed_context = seed_browser.new_context(viewport={"width": 1440, "height": 1000})
            seed_page = seed_context.new_page()
            seed_errors: list[str] = []
            seed_page.on("pageerror", lambda error: seed_errors.append(str(error)))
            seed_page.goto(seed_url, wait_until="load", timeout=60000)
            seed_composer = seed_page.locator("#composer-input")
            seed_composer.wait_for(state="visible", timeout=60000)
            # Seed 34 turns so the 32-turn shared history page leaves two older
            # turns behind a real hasOlder cursor.
            seed_prompts = [
                "SEEDED_PROMPT older one",
                "SEEDED_PROMPT older two",
            ] + [f"SEEDED_PROMPT filler {index:02d}" for index in range(32)]
            for index, prompt in enumerate(seed_prompts):
                seed_composer.fill(prompt)
                seed_page.wait_for_function(
                    "() => { const b = document.querySelector('.composer__btn--send'); return b && !b.disabled; }",
                    timeout=30000,
                )
                seed_composer.press("Enter")
                seed_page.wait_for_function(
                    """(expected) => {
                        const text = document.body.innerText;
                        let count = 0;
                        let at = 0;
                        while ((at = text.indexOf('SEEDED_REPLY', at)) !== -1) {
                            count += 1;
                            at += 'SEEDED_REPLY'.length;
                        }
                        return count >= expected;
                    }""",
                    arg=index + 1,
                    timeout=30000,
                )
            seed_body = seed_page.locator("body").inner_text()
            seed_turn_ok = (
                "SEEDED_PROMPT older one" in seed_body
                and "SEEDED_PROMPT older two" in seed_body
                and "SEEDED_PROMPT filler 31" in seed_body
                and "SEEDED_REPLY" in seed_body
                and not seed_errors
            )
            seed_browser.close()
        seed_exit = stop_service()
        seed_request_count = len(seed_requests)
        access_url, token, process, logs = start_service()
        base_origin = access_url.split("/#", 1)[0]

        with sync_playwright() as playwright:
            browser = launch_ui_browser(playwright)
            context = browser.new_context(viewport={"width": 960, "height": 760}, device_scale_factor=2)
            page = context.new_page()

            def wire(page_obj, label):
                page_obj.on("pageerror", lambda error: errors.append(f"{label}: {error}"))
                page_obj.on("console", lambda message: console.append(f"{label} {message.type}: {message.text}"))

                def on_request(request):
                    requests_seen.append(request.url)
                    parsed = urllib.parse.urlparse(request.url)
                    if parsed.path.startswith("/assets/"):
                        old_assets.append(request.url)
                    if parsed.port == provider_port:
                        provider_requests.append(request.url)

                page_obj.on("request", on_request)

                def on_socket(socket):
                    socket.on("framesent", lambda payload, s=label: ws_frames.append({"page": s, "direction": "sent", "data": str(payload)}))
                    socket.on("framereceived", lambda payload, s=label: ws_frames.append({"page": s, "direction": "received", "data": str(payload)}))

                page_obj.on("websocket", on_socket)

            def wait_text(page_obj, text, timeout=30000):
                page_obj.wait_for_function(
                    "(value) => document.body.innerText.includes(value)",
                    arg=text,
                    timeout=timeout,
                    polling=100,
                )

            wire(page, "primary")
            response = page.goto(access_url, wait_until="load", timeout=60000)
            wait_text(page, "Connected · Deepzora")
            wait_text(page, "SEEDED_REPLY", timeout=30000)
            page.wait_for_timeout(300)
            page.screenshot(path=str(screenshot_dir / "connected.png"))
            body = page.locator("body").inner_text()
            html = page.content()
            storage = page.evaluate(
                "() => ({session: {...sessionStorage}, local: {...localStorage}, cookie: document.cookie})"
            )
            cookies = context.cookies(base_origin)
            auth_cookie = next((cookie for cookie in cookies if cookie["name"] == "deepzora_web"), None)
            socket_key = storage["session"].get("deepzora-web-socket-key", "")

            def parse_frames(selected):
                parsed_frames = []
                for frame in selected:
                    try:
                        parsed_frames.append(json.loads(frame["data"]))
                    except Exception:
                        parsed_frames.append(frame["data"])
                return parsed_frames

            ready_frames = [
                frame for frame in parse_frames(ws_frames)
                if isinstance(frame, dict) and frame.get("ready") is True
            ]
            sent_commands = [
                frame for frame in parse_frames(ws_frames)
                if isinstance(frame, dict) and "method" in frame and frame.get("id") not in (None, 0)
            ]
            version_replies = [
                frame for frame in parse_frames(ws_frames)
                if isinstance(frame, dict) and frame.get("id") == 1 and isinstance(frame.get("value"), str)
            ]
            history_replies = [
                frame for frame in parse_frames(ws_frames)
                if isinstance(frame, dict)
                and frame.get("id") == 4
                and isinstance(frame.get("value"), dict)
                and isinstance(frame["value"].get("messages"), list)
            ]
            history_requests = [
                frame for frame in sent_commands
                if frame.get("method") == "ReadSessionHistory"
                and isinstance(frame.get("args"), list)
                and len(frame["args"]) >= 3
                and isinstance(frame["args"][0], dict)
                and frame["args"][0].get("hostId") == "local"
                and isinstance(frame["args"][0].get("sessionId"), str)
                and bool(frame["args"][0]["sessionId"])
            ]
            version_value = version_replies[0]["value"] if version_replies else ""
            if version_value:
                wait_text(page, f"Connected · Deepzora {version_value}")

            sent_methods = [frame.get("method") for frame in sent_commands]
            data.update(
                {
                    "httpStatus": response.status if response else None,
                    "canvasCount": page.locator("canvas[data-rune-canvas]").count(),
                    "connectedText": f"Connected · Deepzora {version_value}".strip(),
                    "readyFrames": ready_frames[:2],
                    "sentCommands": sent_commands[:4],
                    "versionReplies": version_replies[:2],
                    "historyReplies": history_replies[:2],
                    "historyRequests": history_requests[:2],
                    "oldReactAssetsRequested": old_assets,
                    "providerRequests": provider_requests,
                    "urlAfterAuth": urllib.parse.urlparse(page.url)._replace(fragment="").geturl(),
                    "sessionStorageKeys": sorted(storage["session"].keys()),
                    "localStorageKeys": sorted(storage["local"].keys()),
                    "documentCookieVisibleToScript": bool(storage["cookie"]),
                    "authCookie": {
                        "present": auth_cookie is not None,
                        "httpOnly": bool(auth_cookie and auth_cookie.get("httpOnly")),
                        "sameSite": auth_cookie.get("sameSite") if auth_cookie else None,
                        "distinctFromToken": bool(auth_cookie and auth_cookie["value"] != token),
                        "distinctFromSocketKey": bool(auth_cookie and auth_cookie["value"] != socket_key),
                        "distinctFromModelSecret": bool(auth_cookie and auth_cookie["value"] != model_secret),
                    },
                    "tokenInUrl": "#token=" in page.url,
                    "tokenInHtml": token in html or token in body,
                    "tokenInStorage": token in json.dumps(storage),
                    "modelSecretInHtml": model_secret in html or model_secret in body,
                    "modelSecretInStorage": model_secret in json.dumps(storage),
                    "socketKeyPresent": bool(socket_key),
                    "socketKeyDistinctFromToken": bool(socket_key and socket_key != token),
                    "socketKeyDistinctFromModelSecret": bool(socket_key and socket_key != model_secret),
                    "pageUrlRedacted": page.url,
                    "workspaceSummaryVisible": "Workspace · workspace" in body and "1 session(s)" in body,
                    "sessionEntryVisible": "SEEDED_PROMPT" in body or "Session 1" in body,
                    "localDemoBannerVisible": "Recovered unsent draft for session s-a" in body,
                    "initialInboxEmptyVisible": "Inbox (0)" in body,
                    "sentMethods": sent_methods,
                    "seedTurn": {
                        "created": seed_turn_ok,
                        "serviceExit": seed_exit,
                        "providerRequestCount": seed_request_count,
                        "providerRequests": seed_requests[:seed_request_count][:4],
                    },
                    "historyMessageCount": (
                        len(history_replies[0]["value"].get("messages", []))
                        if history_replies else 0
                    ),
                }
            )
            checks.update(
                {
                    "real_cli_serves_rust_web_bundle": response is not None and response.status == 200 and "./app.js" in html and "./app_bg.wasm" in html and not old_assets,
                    "rune_canvas_visible": data["canvasCount"] == 1,
                    "no_page_errors": not errors,
                    "token_removed_from_url": "#token=" not in page.url,
                    "token_not_leaked_to_page_or_storage": not data["tokenInHtml"] and not data["tokenInStorage"],
                    "model_credentials_stay_on_server": not data["modelSecretInHtml"] and not data["modelSecretInStorage"] and not provider_requests,
                    "auth_cookie_is_httponly_and_distinct": data["authCookie"]["present"] and data["authCookie"]["httpOnly"] and data["authCookie"]["distinctFromToken"] and data["authCookie"]["distinctFromSocketKey"] and data["authCookie"]["distinctFromModelSecret"],
                    "socket_key_scoped_to_session_storage": data["socketKeyPresent"] and data["socketKeyDistinctFromToken"] and data["socketKeyDistinctFromModelSecret"] and not storage["local"] and not data["documentCookieVisibleToScript"],
                    "ready_frame_validated": bool(ready_frames) and all(frame.get("protocolVersion") == 11 and str(frame.get("digest", "")).startswith("sha256:") for frame in ready_frames),
                    "authenticated_version_rpc_replied": any(frame.get("method") == "Version" and frame.get("args") == [] for frame in sent_commands) and bool(version_value),
                    "real_workspace_and_session_loaded": (
                        "GetWorkspaceSnapshot" in sent_methods
                        and "ListSessions" in sent_methods
                        and data["workspaceSummaryVisible"]
                        and data["sessionEntryVisible"]
                    ),
                    "seed_turn_created": (
                        seed_turn_ok
                        and seed_exit == 0
                        and any(
                            request.get("authorized")
                            and str(request.get("path", "")).endswith("/chat/completions")
                            for request in seed_requests
                        )
                    ),
                    "real_session_history_loaded": (
                        bool(history_requests)
                        and bool(history_replies)
                        and any(history_reply["value"].get("messages") for history_reply in history_replies)
                        and "SEEDED_PROMPT" in body
                        and "SEEDED_REPLY" in body
                    ),
                    "service_hides_local_demo_state": (
                        not data["localDemoBannerVisible"] and data["initialInboxEmptyVisible"]
                    ),
                }
            )

            initial_history = history_replies[0]["value"] if history_replies else {}
            initial_history_messages = initial_history.get("messages", [])
            initial_history_text = "\n".join(
                str(message.get("content", "")) for message in initial_history_messages
            )
            older_absent_before = (
                "SEEDED_PROMPT older one" not in initial_history_text
                and "SEEDED_PROMPT older two" not in initial_history_text
                and "SEEDED_PROMPT older two" not in body
            )
            initial_session_id = ""
            if history_requests and isinstance(history_requests[0].get("args"), list) and history_requests[0]["args"]:
                first_ref = history_requests[0]["args"][0]
                if isinstance(first_ref, dict):
                    initial_session_id = str(first_ref.get("sessionId", ""))
            session_button_box = None
            for candidate in page.get_by_role("button").all():
                label = (candidate.get_attribute("aria-label") or candidate.inner_text() or "").strip()
                if "Session 1" in label or "SEEDED_PROMPT" in label:
                    box = candidate.bounding_box()
                    if box:
                        session_button_box = box
                        break
            session_clicked = False
            history_ids_before: set[object] = set()
            runtime_ids_before: set[object] = set()
            if session_button_box:
                sent_before = parse_frames([entry for entry in ws_frames if entry.get("direction") == "sent"])
                history_ids_before = {
                    frame.get("id")
                    for frame in sent_before
                    if isinstance(frame, dict) and frame.get("method") == "ReadSessionHistory"
                }
                runtime_ids_before = {
                    frame.get("id")
                    for frame in sent_before
                    if isinstance(frame, dict) and frame.get("method") == "GetRuntimeStateSnapshot"
                }
                page.mouse.click(
                    session_button_box["x"] + session_button_box["width"] / 2,
                    session_button_box["y"] + session_button_box["height"] / 2,
                )
                session_clicked = True
            new_history_requests: list[dict] = []
            new_history_replies: list[dict] = []
            new_runtime_requests: list[dict] = []
            new_runtime_replies: list[dict] = []
            if session_clicked:
                for _ in range(120):
                    page.wait_for_timeout(100)
                    sent_now = parse_frames([entry for entry in ws_frames if entry.get("direction") == "sent"])
                    recv_now = parse_frames([entry for entry in ws_frames if entry.get("direction") == "received"])
                    new_history_requests = [
                        frame
                        for frame in sent_now
                        if isinstance(frame, dict)
                        and frame.get("method") == "ReadSessionHistory"
                        and frame.get("id") not in history_ids_before
                    ]
                    history_ids = {frame.get("id") for frame in new_history_requests}
                    new_runtime_requests = [
                        frame
                        for frame in sent_now
                        if isinstance(frame, dict)
                        and frame.get("method") == "GetRuntimeStateSnapshot"
                        and frame.get("id") not in runtime_ids_before
                    ]
                    runtime_ids = {frame.get("id") for frame in new_runtime_requests}
                    new_history_replies = [
                        frame
                        for frame in recv_now
                        if isinstance(frame, dict)
                        and frame.get("id") in history_ids
                        and isinstance(frame.get("value"), dict)
                    ]
                    new_runtime_replies = [
                        frame
                        for frame in recv_now
                        if isinstance(frame, dict)
                        and frame.get("id") in runtime_ids
                        and isinstance(frame.get("value"), dict)
                    ]
                    if new_history_replies and new_runtime_replies:
                        break
            reload_reply = new_history_replies[0]["value"] if new_history_replies else {}
            runtime_reply = new_runtime_replies[0]["value"] if new_runtime_replies else {}
            session_reload_ok = (
                session_clicked
                and bool(initial_session_id)
                and len(new_history_requests) == 1
                and isinstance(new_history_requests[0].get("args"), list)
                and len(new_history_requests[0]["args"]) >= 3
                and isinstance(new_history_requests[0]["args"][0], dict)
                and new_history_requests[0]["args"][0].get("sessionId") == initial_session_id
                and new_history_requests[0]["args"][1] == ""
                and new_history_requests[0]["args"][2] == 32
                and reload_reply.get("startTurn") == 2
                and reload_reply.get("hasOlder") is True
            )
            session_runtime_ok = (
                len(new_runtime_requests) == 1
                and new_runtime_requests[0].get("args") == []
                and any(
                    isinstance(session, dict)
                    and session.get("open") is True
                    and session.get("sessionId") == initial_session_id
                    and bool(session.get("tabId"))
                    for session in runtime_reply.get("sessions", [])
                )
            )
            checks["session_selection_reloads_history_and_rebinds_tab"] = session_reload_ok and session_runtime_ok
            data["sessionSelection"] = {
                "initialSessionId": initial_session_id,
                "clicked": session_clicked,
                "historyRequests": new_history_requests[:2],
                "historyReply": {
                    "startTurn": reload_reply.get("startTurn"),
                    "hasOlder": reload_reply.get("hasOlder"),
                } if reload_reply else {},
                "runtimeRequests": new_runtime_requests[:2],
                "runtimeSessions": runtime_reply.get("sessions", [])[:4],
            }
            older_clicked = False
            older_loaded = False
            older_button_box = page.get_by_role("button", name="Load older history").bounding_box()
            if older_button_box:
                page.mouse.click(
                    older_button_box["x"] + older_button_box["width"] / 2,
                    older_button_box["y"] + older_button_box["height"] / 2,
                )
                older_clicked = True
                try:
                    wait_text(page, "SEEDED_PROMPT older two", timeout=30000)
                    older_loaded = True
                except Exception:
                    older_loaded = False
            body_after_history = page.locator("body").inner_text()
            sent_after_pagination = [
                frame
                for frame in parse_frames(
                    [entry for entry in ws_frames if entry.get("direction") == "sent"]
                )
                if isinstance(frame, dict)
                and frame.get("method") == "ReadSessionHistory"
                and frame.get("id") not in (None, 0, 4)
            ]
            replies_after_pagination = [
                frame
                for frame in parse_frames(
                    [entry for entry in ws_frames if entry.get("direction") == "received"]
                )
                if isinstance(frame, dict)
                and frame.get("id") not in (None, 0, 4)
                and isinstance(frame.get("value"), dict)
                and isinstance(frame["value"].get("messages"), list)
            ]
            older_requests = [
                frame
                for frame in sent_after_pagination
                if isinstance(frame.get("args"), list)
                and len(frame["args"]) >= 3
                and isinstance(frame["args"][0], dict)
                and frame["args"][0].get("hostId") == "local"
                and isinstance(frame["args"][0].get("sessionId"), str)
                and bool(frame["args"][0]["sessionId"])
                and frame["args"][1] == "2"
                and frame["args"][2] == 32
            ]
            older_replies = [
                frame
                for frame in replies_after_pagination
                if frame["value"].get("startTurn") == 0
                and frame["value"].get("hasOlder") is False
                and isinstance(frame["value"].get("messages"), list)
            ]
            older_button_gone = False
            try:
                page.wait_for_function(
                    "() => [...document.querySelectorAll('button')].every(e => e.innerText.trim() !== 'Load older history' && e.innerText.trim() !== 'Loading older history')",
                    timeout=10000,
                )
                older_button_gone = True
            except Exception:
                older_button_gone = False
            older_reply_messages = (
                older_replies[0]["value"].get("messages", []) if older_replies else []
            )
            older_displayable = [
                message
                for message in older_reply_messages
                if message.get("role") in ("user", "assistant")
                and str(message.get("content", "")).strip()
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "history.png"))
            checks["real_session_history_paginates_older_page"] = (
                initial_history.get("startTurn") == 2
                and initial_history.get("endTurn") == 34
                and initial_history.get("totalTurns") == 34
                and initial_history.get("hasOlder") is True
                and len(initial_history_messages) == 64
                and older_absent_before
                and older_clicked
                and older_loaded
                and older_button_gone
                and "SEEDED_PROMPT older one" in body_after_history
                and "SEEDED_PROMPT older two" in body_after_history
                and "Older history loaded" in body_after_history
                and "You are Deepzora" not in body_after_history
                and len(older_requests) == 1
                and bool(older_replies)
                and len(older_displayable) == 4
            )
            data["historyPagination"] = {
                "initialPage": {
                    "startTurn": initial_history.get("startTurn"),
                    "endTurn": initial_history.get("endTurn"),
                    "totalTurns": initial_history.get("totalTurns"),
                    "hasOlder": initial_history.get("hasOlder"),
                    "messageCount": len(initial_history_messages),
                },
                "olderAbsentBeforeClick": older_absent_before,
                "buttonVisible": older_button_box is not None,
                "clicked": older_clicked,
                "olderMessagesVisible": older_loaded,
                "buttonGoneAfterLoad": older_button_gone,
                "olderRequests": older_requests[:2],
                "olderReply": {
                    "startTurn": older_replies[0]["value"].get("startTurn") if older_replies else None,
                    "endTurn": older_replies[0]["value"].get("endTurn") if older_replies else None,
                    "totalTurns": older_replies[0]["value"].get("totalTurns") if older_replies else None,
                    "hasOlder": older_replies[0]["value"].get("hasOlder") if older_replies else None,
                    "messageCount": len(older_reply_messages),
                    "displayableCount": len(older_displayable),
                },
                "statusVisible": "Older history loaded" in body_after_history,
                "systemPromptHidden": "You are Deepzora" not in body_after_history,
            }

            # Drive the real Rune composer through its accessibility mirror:
            # submit a new turn and wait for the streamed agent:event reply.
            live_box = page.get_by_role("textbox", name="Message").bounding_box()
            live_submitted = False
            live_reply_visible = False
            if live_box:
                page.mouse.click(
                    live_box["x"] + live_box["width"] / 2,
                    live_box["y"] + live_box["height"] / 2,
                )
                page.keyboard.type("LIVE_PROMPT hello live streaming")
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                send_box = page.get_by_role("button", name="Send").bounding_box()
                if send_box:
                    page.mouse.click(
                        send_box["x"] + send_box["width"] / 2,
                        send_box["y"] + send_box["height"] / 2,
                    )
                    live_submitted = True
                    try:
                        wait_text(page, "LIVE_REPLY", timeout=30000)
                        live_reply_visible = True
                    except Exception:
                        live_reply_visible = False
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "live-turn.png"))
            body_after_live = page.locator("body").inner_text()
            live_requests = seed_requests[seed_request_count:]
            checks["real_message_submit_streams_reply"] = (
                live_submitted
                and live_reply_visible
                and any(
                    request.get("kind") == "live" and request.get("authorized")
                    for request in live_requests
                )
                and "LIVE_REPLY" in body_after_live
            )
            data["liveTurn"] = {
                "submitted": live_submitted,
                "replyVisible": live_reply_visible,
                "providerRequests": live_requests[:4],
            }

            # Trigger a real write_file approval request, click Allow once in the
            # Rune UI, and wait for the approved tool roundtrip to finish.
            approval_path = workspace / "rust-approval.txt"
            approval_absent_before_click = not approval_path.exists()
            approval_submitted = False
            approval_clicked = False
            approval_done_visible = False
            approval_box = page.get_by_role("textbox", name="Message").bounding_box()
            if approval_box:
                page.mouse.click(
                    approval_box["x"] + approval_box["width"] / 2,
                    approval_box["y"] + approval_box["height"] / 2,
                )
                page.keyboard.type("APPROVAL_PROMPT write approval file")
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                send_box = page.get_by_role("button", name="Send").bounding_box()
                if send_box:
                    page.mouse.click(
                        send_box["x"] + send_box["width"] / 2,
                        send_box["y"] + send_box["height"] / 2,
                    )
                    approval_submitted = True
                    try:
                        wait_text(page, "Approval required", timeout=30000)
                        approval_absent_before_click = not approval_path.exists()
                        allow_button = page.get_by_role("button", name="Allow once")
                        allow_box = allow_button.bounding_box()
                        if allow_box:
                            page.mouse.click(
                                allow_box["x"] + allow_box["width"] / 2,
                                allow_box["y"] + allow_box["height"] / 2,
                            )
                            approval_clicked = True
                        wait_text(page, "APPROVAL_DONE", timeout=30000)
                        approval_done_visible = True
                    except Exception:
                        approval_done_visible = False
            approval_requests = [
                request
                for request in seed_requests[seed_request_count:]
                if request.get("kind") in ("approval_call", "approval_done")
            ]
            checks["real_tool_approval_roundtrip"] = (
                approval_submitted
                and approval_clicked
                and approval_done_visible
                and approval_absent_before_click
                and approval_path.exists()
                and approval_path.read_text(encoding="utf-8") == "APPROVED_WRITE\n"
                and any(
                    request.get("kind") == "approval_call" and request.get("authorized")
                    for request in approval_requests
                )
                and any(
                    request.get("kind") == "approval_done" and request.get("authorized")
                    for request in approval_requests
                )
            )
            data["approvalTurn"] = {
                "submitted": approval_submitted,
                "allowOnceClicked": approval_clicked,
                "doneVisible": approval_done_visible,
                "absentBeforeClick": approval_absent_before_click,
                "fileWritten": approval_path.exists()
                and approval_path.read_text(encoding="utf-8") == "APPROVED_WRITE\n",
                "providerRequests": approval_requests[:4],
            }
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "approval.png"))
            body_after_approval = page.locator("body").inner_text()

            def sent_resolve_commands():
                sent = [
                    entry for entry in ws_frames
                    if entry.get("direction") == "sent"
                ]
                return [
                    frame for frame in parse_frames(sent)
                    if isinstance(frame, dict)
                    and frame.get("method") == "ResolvePromptForTab"
                    and frame.get("id") not in (None, 0)
                ]

            # Deny a real write_file request: the tool must not run, and the
            # engine should continue the turn after receiving the denial.
            deny_path = workspace / "rust-deny.txt"
            deny_absent_before = not deny_path.exists()
            deny_submitted = False
            deny_clicked = False
            deny_done_visible = False
            deny_box = page.get_by_role("textbox", name="Message").bounding_box()
            if deny_box:
                page.mouse.click(
                    deny_box["x"] + deny_box["width"] / 2,
                    deny_box["y"] + deny_box["height"] / 2,
                )
                page.keyboard.type("DENY_PROMPT deny approval file")
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                deny_send_box = page.get_by_role("button", name="Send").bounding_box()
                if deny_send_box:
                    page.mouse.click(
                        deny_send_box["x"] + deny_send_box["width"] / 2,
                        deny_send_box["y"] + deny_send_box["height"] / 2,
                    )
                    deny_submitted = True
                    try:
                        wait_text(page, "Approval required", timeout=30000)
                        deny_absent_before = not deny_path.exists()
                        deny_button = page.get_by_role("button", name="Deny")
                        deny_button_box = deny_button.bounding_box()
                        if deny_button_box:
                            page.mouse.click(
                                deny_button_box["x"] + deny_button_box["width"] / 2,
                                deny_button_box["y"] + deny_button_box["height"] / 2,
                            )
                            deny_clicked = True
                        wait_text(page, "DENY_DONE", timeout=30000)
                        deny_done_visible = True
                    except Exception:
                        deny_done_visible = False
            deny_requests = [
                request
                for request in seed_requests[seed_request_count:]
                if request.get("kind") in ("deny_call", "deny_done")
            ]
            checks["real_tool_approval_deny_blocks_write"] = (
                deny_submitted
                and deny_clicked
                and deny_done_visible
                and deny_absent_before
                and not deny_path.exists()
                and any(
                    request.get("kind") == "deny_call" and request.get("authorized")
                    for request in deny_requests
                )
                and any(
                    request.get("kind") == "deny_done" and request.get("authorized")
                    for request in deny_requests
                )
            )
            data["denyTurn"] = {
                "submitted": deny_submitted,
                "denyClicked": deny_clicked,
                "doneVisible": deny_done_visible,
                "absentBeforeClick": deny_absent_before,
                "fileWritten": deny_path.exists(),
                "providerRequests": deny_requests[:4],
            }
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "deny.png"))
            body_after_deny = page.locator("body").inner_text()

            # Allow-session grants the shared Edit scope: the second write_file
            # in the same turn must run without another approval prompt.
            session_one = workspace / "session-one.txt"
            session_two = workspace / "session-two.txt"
            session_one_absent = not session_one.exists()
            session_two_absent = not session_two.exists()
            session_submitted = False
            session_clicked = False
            session_done_visible = False
            resolves_before_session = len(sent_resolve_commands())
            session_box = page.get_by_role("textbox", name="Message").bounding_box()
            if session_box:
                page.mouse.click(
                    session_box["x"] + session_box["width"] / 2,
                    session_box["y"] + session_box["height"] / 2,
                )
                page.keyboard.type("SESSION_PROMPT write two session files")
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                session_send_box = page.get_by_role("button", name="Send").bounding_box()
                if session_send_box:
                    page.mouse.click(
                        session_send_box["x"] + session_send_box["width"] / 2,
                        session_send_box["y"] + session_send_box["height"] / 2,
                    )
                    session_submitted = True
                    try:
                        wait_text(page, "Approval required", timeout=30000)
                        session_one_absent = not session_one.exists()
                        session_two_absent = not session_two.exists()
                        session_button = page.get_by_role("button", name="Allow session")
                        session_button_box = session_button.bounding_box()
                        if session_button_box:
                            page.mouse.click(
                                session_button_box["x"] + session_button_box["width"] / 2,
                                session_button_box["y"] + session_button_box["height"] / 2,
                            )
                            session_clicked = True
                        wait_text(page, "SESSION_DONE", timeout=30000)
                        session_done_visible = True
                    except Exception:
                        session_done_visible = False
            session_resolves = sent_resolve_commands()[resolves_before_session:]
            session_requests = [
                request
                for request in seed_requests[seed_request_count:]
                if request.get("kind") in ("session_call_one", "session_call_two", "session_done")
            ]
            checks["real_tool_approval_allow_session_runs_next_write"] = (
                session_submitted
                and session_clicked
                and session_done_visible
                and session_one_absent
                and session_two_absent
                and session_one.exists()
                and session_one.read_text(encoding="utf-8") == "SESSION_ONE\n"
                and session_two.exists()
                and session_two.read_text(encoding="utf-8") == "SESSION_TWO\n"
                and len(session_resolves) == 1
                and isinstance(session_resolves[0].get("args"), list)
                and session_resolves[0]["args"][-1] == {"allow": True, "session": True}
                and any(
                    request.get("kind") == "session_call_one" and request.get("authorized")
                    for request in session_requests
                )
                and any(
                    request.get("kind") == "session_call_two" and request.get("authorized")
                    for request in session_requests
                )
                and any(
                    request.get("kind") == "session_done" and request.get("authorized")
                    for request in session_requests
                )
            )
            data["sessionTurn"] = {
                "submitted": session_submitted,
                "allowSessionClicked": session_clicked,
                "doneVisible": session_done_visible,
                "absentBeforeClick": session_one_absent and session_two_absent,
                "firstFileWritten": session_one.exists()
                and session_one.read_text(encoding="utf-8") == "SESSION_ONE\n",
                "secondFileWritten": session_two.exists()
                and session_two.read_text(encoding="utf-8") == "SESSION_TWO\n",
                "resolveCommands": session_resolves[:3],
                "providerRequests": session_requests[:5],
            }
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "session-approval.png"))
            body_after_session = page.locator("body").inner_text()
            approval_tool_cards = body_after_approval.count("Tool write_file · completed")
            deny_blocked_cards = body_after_deny.count("Tool write_file · blocked")
            session_tool_cards = body_after_session.count("Tool write_file · completed")
            checks["real_tool_cards_render_arguments_results_and_blocked_state"] = (
                approval_tool_cards == 1
                and "Args:" in body_after_approval
                and "rust-approval.txt" in body_after_approval
                and "wrote " in body_after_approval
                and deny_blocked_cards == 1
                and "Error: blocked by permission policy" in body_after_deny
                and "the user declined" in body_after_deny
                and session_tool_cards == 3
                and "session-one.txt" in body_after_session
                and "session-two.txt" in body_after_session
            )
            data["toolCards"] = {
                "approvalCompletedCards": approval_tool_cards,
                "approvalHasArgs": "Args:" in body_after_approval,
                "approvalHasOutput": "wrote " in body_after_approval,
                "denyBlockedCards": deny_blocked_cards,
                "denyHasError": "Error: blocked by permission policy" in body_after_deny,
                "denyHasBlockedOutput": "the user declined" in body_after_deny,
                "sessionCompletedCards": session_tool_cards,
                "sessionHasOne": "session-one.txt" in body_after_session,
                "sessionHasTwo": "session-two.txt" in body_after_session,
            }

            def sent_commands_now():
                sent = [
                    entry for entry in ws_frames
                    if entry.get("direction") == "sent"
                ]
                return [
                    frame for frame in parse_frames(sent)
                    if isinstance(frame, dict)
                    and frame.get("method")
                    and frame.get("id") not in (None, 0)
                ]

            def received_frames_now():
                return [
                    frame
                    for frame in parse_frames(
                        [entry for entry in ws_frames if entry.get("direction") == "received"]
                    )
                    if isinstance(frame, dict) and frame.get("id") not in (None, 0)
                ]

            def wait_until(predicate, timeout=30):
                deadline = time.monotonic() + timeout
                while time.monotonic() < deadline:
                    if predicate():
                        return True
                    page.wait_for_timeout(100)
                return False

            def wait_for_turn_idle(timeout=20):
                wait_until(
                    lambda: page.get_by_role("button", name="Stop", exact=True).count() == 0,
                    timeout=timeout,
                )
                page.wait_for_timeout(100)

            def received_agent_events():
                events = []
                for entry in ws_frames:
                    if entry.get("direction") != "received":
                        continue
                    try:
                        frame = json.loads(entry["data"])
                    except Exception:
                        continue
                    if (
                        isinstance(frame, dict)
                        and frame.get("event") == "agent:event"
                        and isinstance(frame.get("args"), list)
                        and frame["args"]
                        and isinstance(frame["args"][0], dict)
                    ):
                        events.append(frame["args"][0])
                return events

            def submit_prompt(prompt_text, expect_text, timeout=30000):
                wait_for_turn_idle()
                prompt_box = page.get_by_role("textbox", name="Message").bounding_box()
                if not prompt_box:
                    return False, False
                page.mouse.click(
                    prompt_box["x"] + prompt_box["width"] / 2,
                    prompt_box["y"] + prompt_box["height"] / 2,
                )
                page.keyboard.type(prompt_text)
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                prompt_send_box = page.get_by_role("button", name="Send").bounding_box()
                if not prompt_send_box:
                    return False, False
                page.mouse.click(
                    prompt_send_box["x"] + prompt_send_box["width"] / 2,
                    prompt_send_box["y"] + prompt_send_box["height"] / 2,
                )
                try:
                    wait_text(page, expect_text, timeout=timeout)
                    return True, True
                except Exception:
                    return True, False

            def send_prompt_only(prompt_text):
                prompt_box = page.get_by_role("textbox", name="Message").bounding_box()
                if not prompt_box:
                    return False
                page.mouse.click(
                    prompt_box["x"] + prompt_box["width"] / 2,
                    prompt_box["y"] + prompt_box["height"] / 2,
                )
                page.wait_for_timeout(100)
                page.keyboard.type(prompt_text)
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                prompt_send_box = page.get_by_role("button", name="Send").bounding_box()
                if not prompt_send_box:
                    return False
                page.mouse.click(
                    prompt_send_box["x"] + prompt_send_box["width"] / 2,
                    prompt_send_box["y"] + prompt_send_box["height"] / 2,
                )
                return True

            # Stop a real streaming turn and continue with a fresh turn.
            cancel_commands_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "CancelSessionForTab"]
            )
            slow_submitted = False
            stop_visible = False
            stop_clicked = False
            stop_settled = False
            stop_hidden = False
            slow_box = page.get_by_role("textbox", name="Message").bounding_box()
            if slow_box:
                page.mouse.click(
                    slow_box["x"] + slow_box["width"] / 2,
                    slow_box["y"] + slow_box["height"] / 2,
                )
                page.keyboard.type("SLOW_PROMPT stream until stopped")
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                    timeout=10000,
                )
                slow_send_box = page.get_by_role("button", name="Send").bounding_box()
                if slow_send_box:
                    page.mouse.click(
                        slow_send_box["x"] + slow_send_box["width"] / 2,
                        slow_send_box["y"] + slow_send_box["height"] / 2,
                    )
                    slow_submitted = True
                    try:
                        wait_text(page, "SLOW_CHUNK_00", timeout=30000)
                        stop_button = page.get_by_role("button", name="Stop")
                        stop_box = stop_button.bounding_box()
                        stop_visible = stop_box is not None
                        if stop_box:
                            page.mouse.click(
                                stop_box["x"] + stop_box["width"] / 2,
                                stop_box["y"] + stop_box["height"] / 2,
                            )
                            stop_clicked = True
                        wait_text(page, "Turn stopped", timeout=30000)
                        stop_settled = True
                    except Exception:
                        stop_settled = False
            try:
                page.wait_for_function(
                    "() => [...document.querySelectorAll('button')].every(e => e.innerText.trim() !== 'Stop')",
                    timeout=20000,
                )
                stop_hidden = True
            except Exception:
                stop_hidden = False
            body_after_stop = page.locator("body").inner_text()
            cancel_commands = [
                frame
                for frame in sent_commands_now()
                if frame.get("method") == "CancelSessionForTab"
            ][cancel_commands_before:]
            interrupted_done = any(
                event.get("kind") == "turn_done"
                and event.get("status") == "interrupted"
                for event in received_agent_events()
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "stop.png"))
            recover_submitted, recover_reply_visible = submit_prompt(
                "RECOVER_PROMPT continue after stop", "RECOVER_REPLY"
            )
            body_after_recover = page.locator("body").inner_text()
            stop_provider_requests = [
                request
                for request in seed_requests[seed_request_count:]
                if request.get("kind") in ("slow", "recover")
            ]
            checks["real_cancel_stops_streaming_turn_and_recovers"] = (
                slow_submitted
                and stop_visible
                and stop_clicked
                and stop_settled
                and stop_hidden
                and "SLOW_CHUNK_00" in body_after_stop
                and "Turn stopped" in body_after_stop
                and "SLOW_DONE" not in body_after_stop
                and interrupted_done
                and len(cancel_commands) == 1
                and isinstance(cancel_commands[0].get("args"), list)
                and len(cancel_commands[0]["args"]) == 1
                and isinstance(cancel_commands[0]["args"][0], str)
                and bool(cancel_commands[0]["args"][0])
                and recover_submitted
                and recover_reply_visible
                and "RECOVER_REPLY" in body_after_recover
                and any(
                    request.get("kind") == "slow" and request.get("authorized")
                    for request in stop_provider_requests
                )
                and any(
                    request.get("kind") == "recover" and request.get("authorized")
                    for request in stop_provider_requests
                )
            )
            data["cancelTurn"] = {
                "submitted": slow_submitted,
                "stopVisible": stop_visible,
                "stopClicked": stop_clicked,
                "stoppedNoticeVisible": stop_settled,
                "stopHiddenAfterDone": stop_hidden,
                "interruptedTurnDone": interrupted_done,
                "cancelCommands": cancel_commands[:2],
                "partialChunkVisible": "SLOW_CHUNK_00" in body_after_stop,
                "completedChunkUnexpected": "SLOW_DONE" in body_after_stop,
                "recoveryReplyVisible": recover_reply_visible,
                "providerRequests": stop_provider_requests[:5],
                "abortedStreams": list(aborted_streams),
            }

            # A provider failure must surface on the turn and leave the next
            # turn deliverable on the same session.
            fail_submitted, fail_notice_visible = submit_prompt(
                "FAIL_PROMPT trigger provider failure", "Turn failed"
            )
            fail_stop_hidden = False
            try:
                page.wait_for_function(
                    "() => [...document.querySelectorAll('button')].every(e => e.innerText.trim() !== 'Stop')",
                    timeout=20000,
                )
                fail_stop_hidden = True
            except Exception:
                fail_stop_hidden = False
            body_after_failure = page.locator("body").inner_text()
            failure_done = any(
                event.get("kind") == "turn_done" and bool(event.get("err"))
                for event in received_agent_events()
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "failure.png"))
            retry_submitted, retry_reply_visible = submit_prompt(
                "RETRY_PROMPT retry after failure", "RETRY_REPLY"
            )
            body_after_retry = page.locator("body").inner_text()
            failure_provider_requests = [
                request
                for request in seed_requests[seed_request_count:]
                if request.get("kind") in ("fail", "retry")
            ]
            checks["real_provider_failure_surfaces_and_recovers"] = (
                fail_submitted
                and fail_notice_visible
                and fail_stop_hidden
                and "Turn failed" in body_after_failure
                and "mock provider failure" in body_after_failure
                and failure_done
                and any(
                    request.get("kind") == "fail" and request.get("authorized")
                    for request in failure_provider_requests
                )
                and retry_submitted
                and retry_reply_visible
                and "RETRY_REPLY" in body_after_retry
                and any(
                    request.get("kind") == "retry" and request.get("authorized")
                    for request in failure_provider_requests
                )
            )
            data["failureTurn"] = {
                "submitted": fail_submitted,
                "failureNoticeVisible": fail_notice_visible,
                "stopHiddenAfterFailure": fail_stop_hidden,
                "failureTurnDoneEvent": failure_done,
                "providerErrorMessageVisible": "mock provider failure" in body_after_failure,
                "retryReplyVisible": retry_reply_visible,
                "providerRequests": failure_provider_requests[:6],
            }

            wait_for_turn_idle()
            keyboard_prompt = "KEYBOARD_PROMPT submit with enter"
            keyboard_box = page.get_by_role("textbox", name="Message").bounding_box()
            keyboard_typed = False
            keyboard_submitted = False
            keyboard_reply_visible = False
            if keyboard_box:
                page.mouse.click(
                    keyboard_box["x"] + keyboard_box["width"] / 2,
                    keyboard_box["y"] + keyboard_box["height"] / 2,
                )
                page.keyboard.type(keyboard_prompt)
                try:
                    page.wait_for_function(
                        "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                        timeout=10000,
                        polling=100,
                    )
                    keyboard_typed = True
                    page.keyboard.press("Enter")
                    keyboard_submitted = True
                    try:
                        wait_text(page, "KEYBOARD_REPLY", timeout=15000)
                        keyboard_reply_visible = True
                    except Exception:
                        page.keyboard.press("Enter")
                        wait_text(page, "KEYBOARD_REPLY", timeout=15000)
                        keyboard_reply_visible = True
                except Exception:
                    keyboard_reply_visible = False
            body_after_keyboard = page.locator("body").inner_text()
            keyboard_provider_requests = [
                request
                for request in seed_requests[seed_request_count:]
                if request.get("kind") == "keyboard"
            ]
            keyboard_submit_commands = [
                frame
                for frame in sent_commands_now()
                if frame.get("method") == "SubmitToTabWithID"
                and isinstance(frame.get("args"), list)
                and len(frame["args"]) >= 2
                and keyboard_prompt in str(frame["args"][1])
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "keyboard-submit.png"))
            checks["keyboard_enter_submits_message"] = (
                keyboard_box is not None
                and keyboard_typed
                and keyboard_submitted
                and keyboard_reply_visible
                and keyboard_prompt in body_after_keyboard
                and "KEYBOARD_REPLY" in body_after_keyboard
                and any(
                    request.get("authorized") and request.get("kind") == "keyboard"
                    for request in keyboard_provider_requests
                )
                and bool(keyboard_submit_commands)
            )
            data["keyboardSubmit"] = {
                "typed": keyboard_typed,
                "submitted": keyboard_submitted,
                "replyVisible": keyboard_reply_visible,
                "promptVisible": keyboard_prompt in body_after_keyboard,
                "submitCommands": keyboard_submit_commands[:2],
                "providerRequests": keyboard_provider_requests[:2],
            }

            notification_events = received_agent_events()
            approval_notification_events = [
                event for event in notification_events if event.get("kind") == "approval_request"
            ]
            interrupted_notification_events = [
                event
                for event in notification_events
                if event.get("kind") == "turn_done" and event.get("status") == "interrupted"
            ]
            failed_notification_events = [
                event
                for event in notification_events
                if event.get("kind") == "turn_done"
                and isinstance(event.get("err"), str)
                and bool(event.get("err").strip())
            ]
            expected_unread_notifications = (
                len(approval_notification_events)
                + len(interrupted_notification_events)
                + len(failed_notification_events)
            )
            notifications_button_box = page.get_by_role(
                "button", name=f"Inbox ({expected_unread_notifications})"
            ).bounding_box()
            notifications_clicked = False
            notifications_surface_loaded = False
            if notifications_button_box:
                page.mouse.click(
                    notifications_button_box["x"] + notifications_button_box["width"] / 2,
                    notifications_button_box["y"] + notifications_button_box["height"] / 2,
                )
                notifications_clicked = True
                try:
                    wait_text(page, "Approval required — write_file", timeout=20000)
                    wait_text(page, "Turn stopped — Turn stopped", timeout=20000)
                    wait_text(page, "Turn failed — ", timeout=20000)
                    notifications_surface_loaded = True
                except Exception:
                    notifications_surface_loaded = False
            body_after_notifications = page.locator("body").inner_text()
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "notifications.png"))
            dismiss_clicked = False
            dismissed_count_visible = False
            for _attempt in range(3):
                dismiss_box = page.locator("button").filter(has_text="Dismiss").first.bounding_box()
                if not dismiss_box:
                    break
                page.mouse.click(
                    dismiss_box["x"] + dismiss_box["width"] / 2,
                    dismiss_box["y"] + dismiss_box["height"] / 2,
                )
                dismiss_clicked = True
                if wait_until(
                    lambda: f"Inbox ({expected_unread_notifications - 1})"
                    in page.locator("body").inner_text(),
                    timeout=3,
                ):
                    dismissed_count_visible = True
                    break
                page.wait_for_timeout(300)
            clear_notifications_clicked = False
            notifications_cleared = False
            for _attempt in range(3):
                clear_notifications_box = page.locator("button").filter(
                    has_text="Mark all read"
                ).first.bounding_box()
                if not clear_notifications_box:
                    break
                page.mouse.click(
                    clear_notifications_box["x"] + clear_notifications_box["width"] / 2,
                    clear_notifications_box["y"] + clear_notifications_box["height"] / 2,
                )
                clear_notifications_clicked = True
                if wait_until(
                    lambda: "Inbox (0)" in page.locator("body").inner_text()
                    and "All notifications read" in page.locator("body").inner_text(),
                    timeout=3,
                ):
                    notifications_cleared = True
                    break
                page.wait_for_timeout(300)
            body_after_notifications_cleared = page.locator("body").inner_text()
            checks["real_event_notifications_update_inbox"] = (
                len(approval_notification_events) == 3
                and len(interrupted_notification_events) == 1
                and len(failed_notification_events) == 1
                and expected_unread_notifications == 5
                and notifications_clicked
                and notifications_surface_loaded
                and "Inbox (5)" in body_after_notifications
                and "Approval required — write_file · " in body_after_notifications
                and "Turn stopped — Turn stopped" in body_after_notifications
                and "Turn failed — " in body_after_notifications
                and "mock provider failure" in body_after_notifications
                and "Update available — v0.0.17" not in body_after_notifications
                and dismiss_clicked
                and dismissed_count_visible
                and clear_notifications_clicked
                and notifications_cleared
                and "Inbox (0)" in body_after_notifications_cleared
                and "All notifications read" in body_after_notifications_cleared
            )
            data["notifications"] = {
                "approvalEvents": len(approval_notification_events),
                "interruptedEvents": len(interrupted_notification_events),
                "failedEvents": len(failed_notification_events),
                "expectedUnread": expected_unread_notifications,
                "clicked": notifications_clicked,
                "surfaceLoaded": notifications_surface_loaded,
                "dismissClicked": dismiss_clicked,
                "dismissedCountVisible": dismissed_count_visible,
                "cleared": notifications_cleared,
                "fakeUpdateRemoved": "Update available — v0.0.17" not in body_after_notifications,
            }

            def mirror_button_visible(label):
                try:
                    page.wait_for_function(
                        "(label) => [...document.querySelectorAll('button')].some(e => e.innerText.trim() === label)",
                        arg=label,
                        timeout=30000,
                    )
                    return True
                except Exception:
                    return False

            def received_replies_now():
                return [
                    frame
                    for frame in parse_frames(
                        [entry for entry in ws_frames if entry.get("direction") == "received"]
                    )
                    if isinstance(frame, dict)
                    and isinstance(frame.get("value"), dict)
                    and frame.get("id") not in (None, 0)
                ]

            expected_tab = session_resolves[0]["args"][0] if session_resolves else ""
            diff_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "WorkspaceChanges"]
            )
            detail_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "WorkspaceChangeDetail"]
            )
            diff_button_box = page.get_by_role("button", name="Diff").bounding_box()
            diff_clicked = False
            diff_files_visible = False
            diff_detail_loaded = False
            if diff_button_box:
                page.mouse.click(
                    diff_button_box["x"] + diff_button_box["width"] / 2,
                    diff_button_box["y"] + diff_button_box["height"] / 2,
                )
                diff_clicked = True
                diff_files_visible = (
                    mirror_button_visible("rust-approval.txt")
                    and mirror_button_visible("session-one.txt")
                )
                file_button_box = page.get_by_role("button", name="rust-approval.txt").bounding_box()
                if file_button_box:
                    page.mouse.click(
                        file_button_box["x"] + file_button_box["width"] / 2,
                        file_button_box["y"] + file_button_box["height"] / 2,
                    )
                    try:
                        wait_text(page, "+APPROVED_WRITE", timeout=30000)
                        diff_detail_loaded = True
                    except Exception:
                        diff_detail_loaded = False
            body_after_diff = page.locator("body").inner_text()
            session_two_button_box = page.get_by_role("button", name="session-two.txt").bounding_box()
            diff_switched_clicked = False
            diff_switched_loaded = False
            if session_two_button_box:
                page.mouse.click(
                    session_two_button_box["x"] + session_two_button_box["width"] / 2,
                    session_two_button_box["y"] + session_two_button_box["height"] / 2,
                )
                diff_switched_clicked = True
                try:
                    wait_text(page, "+SESSION_TWO", timeout=30000)
                    diff_switched_loaded = True
                except Exception:
                    diff_switched_loaded = False
            body_after_diff_switched = page.locator("body").inner_text()
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "diff-session-two.png"))
            workspace_changes_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "WorkspaceChanges"
            ][diff_requests_before:]
            detail_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "WorkspaceChangeDetail"
            ][detail_requests_before:]
            workspace_changes_replies = [
                frame for frame in received_replies_now()
                if isinstance(frame["value"].get("files"), list)
                and any(
                    isinstance(file, dict) and file.get("path") == "rust-approval.txt"
                    for file in frame["value"]["files"]
                )
            ]
            detail_replies = [
                frame for frame in received_replies_now()
                if isinstance(frame["value"].get("diff"), str)
                and "APPROVED_WRITE" in frame["value"]["diff"]
            ]
            session_two_replies = [
                frame for frame in received_replies_now()
                if isinstance(frame["value"].get("diff"), str)
                and "SESSION_TWO" in frame["value"]["diff"]
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "diff.png"))
            latest_change_paths = set()
            if workspace_changes_replies:
                latest_change_paths = {
                    file.get("path")
                    for file in workspace_changes_replies[-1]["value"]["files"]
                    if isinstance(file, dict)
                }
            checks["real_workspace_diff_loaded_from_service"] = (
                diff_clicked
                and diff_files_visible
                and diff_detail_loaded
                and "+APPROVED_WRITE" in body_after_diff
                and "docs/summary.md" not in body_after_diff
                and any(
                    isinstance(frame.get("args"), list) and frame["args"] == [expected_tab]
                    for frame in workspace_changes_requests
                )
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == [expected_tab, "rust-approval.txt"]
                    for frame in detail_requests
                )
                and bool(workspace_changes_replies)
                and {"rust-approval.txt", "session-one.txt", "session-two.txt"} <= latest_change_paths
                and bool(detail_replies)
                and detail_replies[-1]["value"].get("source") == "session"
            )
            checks["real_diff_file_switching"] = (
                diff_switched_clicked
                and diff_switched_loaded
                and "+SESSION_TWO" in body_after_diff_switched
                and "+APPROVED_WRITE" not in body_after_diff_switched
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == [expected_tab, "session-two.txt"]
                    for frame in detail_requests
                )
                and bool(session_two_replies)
                and session_two_replies[-1]["value"].get("source") == "session"
            )
            data["workspaceDiff"] = {
                "clicked": diff_clicked,
                "filesVisible": diff_files_visible,
                "detailLoaded": diff_detail_loaded,
                "approvedWriteVisible": "+APPROVED_WRITE" in body_after_diff,
                "staticDemoHidden": "docs/summary.md" not in body_after_diff,
                "changeRequests": workspace_changes_requests[:3],
                "detailRequests": detail_requests[:4],
                "filesReply": workspace_changes_replies[-1]["value"].get("files") if workspace_changes_replies else [],
                "detailReply": {
                    "source": detail_replies[-1]["value"].get("source") if detail_replies else None,
                    "diffHasApprovedWrite": bool(detail_replies),
                },
                "switching": {
                    "clicked": diff_switched_clicked,
                    "loaded": diff_switched_loaded,
                    "sessionTwoVisible": "+SESSION_TWO" in body_after_diff_switched,
                    "approvedWriteRemoved": "+APPROVED_WRITE" not in body_after_diff_switched,
                    "requests": detail_requests[:4],
                    "replyHasSessionTwo": bool(session_two_replies),
                },
            }

            settings_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "Settings"]
            )
            settings_button_box = page.get_by_role("button", name="Settings").bounding_box()
            settings_clicked = False
            settings_loaded = False
            if settings_button_box:
                page.mouse.click(
                    settings_button_box["x"] + settings_button_box["width"] / 2,
                    settings_button_box["y"] + settings_button_box["height"] / 2,
                )
                settings_clicked = True
                try:
                    wait_text(page, "Settings loaded from service", timeout=30000)
                    settings_loaded = True
                except Exception:
                    settings_loaded = False
            body_after_settings = page.locator("body").inner_text()
            settings_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "Settings"
            ][settings_requests_before:]
            settings_replies = [
                frame for frame in received_replies_now()
                if frame["value"].get("defaultModel") == "wp14/model"
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "settings.png"))
            checks["real_settings_loaded_from_service"] = (
                settings_clicked
                and settings_loaded
                and "Model: wp14/model" in body_after_settings
                and "Approval mode: workspace-write" in body_after_settings
                and "Source: service" in body_after_settings
                and any(frame.get("args") == [] for frame in settings_requests)
                and bool(settings_replies)
            )
            data["settings"] = {
                "clicked": settings_clicked,
                "loaded": settings_loaded,
                "modelVisible": "Model: wp14/model" in body_after_settings,
                "approvalModeVisible": "Approval mode: workspace-write" in body_after_settings,
                "sourceVisible": "Source: service" in body_after_settings,
                "requests": settings_requests[:2],
                "reply": {
                    "defaultModel": settings_replies[-1]["value"].get("defaultModel") if settings_replies else None,
                    "defaultToolApprovalMode": settings_replies[-1]["value"].get("defaultToolApprovalMode") if settings_replies else None,
                },
            }

            theme_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "SetDesktopAppearance"]
            )
            cycle_theme_box = page.get_by_role("button", name="Cycle theme").bounding_box()
            theme_clicked = False
            theme_saved = False
            if cycle_theme_box:
                page.mouse.click(
                    cycle_theme_box["x"] + cycle_theme_box["width"] / 2,
                    cycle_theme_box["y"] + cycle_theme_box["height"] / 2,
                )
                theme_clicked = True
                try:
                    wait_text(page, "Theme setting saved", timeout=30000)
                    theme_saved = True
                except Exception:
                    theme_saved = False
            body_after_theme = page.locator("body").inner_text()
            theme_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "SetDesktopAppearance"
            ][theme_requests_before:]
            theme_request_ids = {frame.get("id") for frame in theme_requests}
            theme_replies = [
                frame for frame in received_frames_now() if frame.get("id") in theme_request_ids
            ]
            theme_error_replies = [frame for frame in theme_replies if "error" in frame]
            config_path = home / "config.toml"
            config_text = config_path.read_text(encoding="utf-8") if config_path.exists() else ""
            theme_persisted = bool(re.search(r'(?m)^\s*theme\s*=\s*"light"\s*(?:#.*)?$', config_text))
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "settings-theme.png"))
            checks["real_settings_theme_write_persists"] = (
                theme_clicked
                and theme_saved
                and "Theme: light" in body_after_theme
                and "Source: service" in body_after_theme
                and len(theme_requests) == 1
                and isinstance(theme_requests[0].get("args"), list)
                and theme_requests[0]["args"] == ["light", ""]
                and bool(theme_replies)
                and not theme_error_replies
                and theme_persisted
            )
            data["settingsWrite"] = {
                "clicked": theme_clicked,
                "saved": theme_saved,
                "themeVisible": "Theme: light" in body_after_theme,
                "sourceVisible": "Source: service" in body_after_theme,
                "requests": theme_requests[:2],
                "replyCount": len(theme_replies),
                "errorReplies": theme_error_replies[:1],
                "configPersisted": theme_persisted,
            }

            approval_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "SetDefaultToolApprovalMode"]
            )
            cycle_approval_box = page.get_by_role("button", name="Cycle approval").bounding_box()
            approval_clicked = False
            approval_saved = False
            if cycle_approval_box:
                page.mouse.click(
                    cycle_approval_box["x"] + cycle_approval_box["width"] / 2,
                    cycle_approval_box["y"] + cycle_approval_box["height"] / 2,
                )
                approval_clicked = True
                try:
                    wait_text(page, "Approval mode setting saved", timeout=30000)
                    approval_saved = True
                except Exception:
                    approval_saved = False
            body_after_approval_mode = page.locator("body").inner_text()
            approval_mode_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "SetDefaultToolApprovalMode"
            ][approval_requests_before:]
            approval_request_ids = {frame.get("id") for frame in approval_mode_requests}
            approval_mode_replies = [
                frame for frame in received_frames_now() if frame.get("id") in approval_request_ids
            ]
            approval_mode_error_replies = [
                frame for frame in approval_mode_replies if "error" in frame
            ]
            config_text = config_path.read_text(encoding="utf-8") if config_path.exists() else ""
            approval_persisted = bool(
                re.search(
                    r'(?m)^\s*default_tool_approval_mode\s*=\s*"danger-full-access"\s*(?:#.*)?$',
                    config_text,
                )
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "settings-approval.png"))
            checks["real_settings_approval_mode_write_persists"] = (
                approval_clicked
                and approval_saved
                and "Approval mode: danger-full-access" in body_after_approval_mode
                and "Source: service" in body_after_approval_mode
                and len(approval_mode_requests) == 1
                and isinstance(approval_mode_requests[0].get("args"), list)
                and approval_mode_requests[0]["args"] == ["danger-full-access"]
                and bool(approval_mode_replies)
                and not approval_mode_error_replies
                and approval_persisted
            )
            data["settingsApprovalWrite"] = {
                "clicked": approval_clicked,
                "saved": approval_saved,
                "modeVisible": "Approval mode: danger-full-access" in body_after_approval_mode,
                "sourceVisible": "Source: service" in body_after_approval_mode,
                "requests": approval_mode_requests[:2],
                "replyCount": len(approval_mode_replies),
                "errorReplies": approval_mode_error_replies[:1],
                "configPersisted": approval_persisted,
            }

            model_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "ApplyModelSettings"]
            )
            cycle_model_box = page.locator("button").filter(has_text="Next model").first.bounding_box()
            model_clicked = False
            model_saved = False
            if cycle_model_box:
                page.mouse.click(
                    cycle_model_box["x"] + cycle_model_box["width"] / 2,
                    cycle_model_box["y"] + cycle_model_box["height"] / 2,
                )
                model_clicked = True
                try:
                    wait_text(page, "Model setting saved", timeout=30000)
                    model_saved = True
                except Exception:
                    model_saved = False
            body_after_model = page.locator("body").inner_text()
            model_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "ApplyModelSettings"
            ][model_requests_before:]
            model_request_ids = {frame.get("id") for frame in model_requests}
            model_replies = [
                frame for frame in received_frames_now() if frame.get("id") in model_request_ids
            ]
            model_error_replies = [frame for frame in model_replies if "error" in frame]
            model_reply_value = (
                model_replies[-1].get("value")
                if model_replies and isinstance(model_replies[-1].get("value"), dict)
                else {}
            )
            config_text = config_path.read_text(encoding="utf-8") if config_path.exists() else ""
            model_persisted = bool(
                re.search(r'(?m)^\s*default_model\s*=\s*"wp14/model2"\s*(?:#.*)?$', config_text)
            )
            model_change = (
                model_requests[0]["args"][0]
                if model_requests and isinstance(model_requests[0].get("args"), list)
                and len(model_requests[0]["args"]) >= 1
                and isinstance(model_requests[0]["args"][0], dict)
                else {}
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "settings-model.png"))
            checks["real_settings_model_write_persists"] = (
                model_clicked
                and model_saved
                and "Model: wp14/model2" in body_after_model
                and "Revision: 3" in body_after_model
                and "Source: service" in body_after_model
                and len(model_requests) == 1
                and model_change.get("kind") == "preference"
                and model_change.get("field") == "default"
                and model_change.get("ref") == "wp14/model2"
                and isinstance(model_change.get("expectedFingerprint"), str)
                and bool(model_change.get("expectedFingerprint"))
                and isinstance(model_change.get("requestId"), str)
                and model_change["requestId"].startswith("rust-web-model-")
                and bool(model_replies)
                and not model_error_replies
                and model_reply_value.get("persisted") is True
                and model_reply_value.get("issues") == []
                and model_persisted
            )
            data["settingsModelWrite"] = {
                "clicked": model_clicked,
                "saved": model_saved,
                "modelVisible": "Model: wp14/model2" in body_after_model,
                "revisionVisible": "Revision: 3" in body_after_model,
                "requests": model_requests[:2],
                "reply": {
                    "persisted": model_reply_value.get("persisted"),
                    "issues": model_reply_value.get("issues"),
                },
                "errorReplies": model_error_replies[:1],
                "configPersisted": model_persisted,
            }

            first_model_fingerprint = model_change.get("expectedFingerprint", "")
            cycle_model2_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "ApplyModelSettings"]
            )
            cycle_model2_box = page.locator("button").filter(has_text="Next model").first.bounding_box()
            model2_clicked = False
            model2_done = False
            if cycle_model2_box:
                page.mouse.click(
                    cycle_model2_box["x"] + cycle_model2_box["width"] / 2,
                    cycle_model2_box["y"] + cycle_model2_box["height"] / 2,
                )
                model2_clicked = True

            def model2_state():
                requests_now = [
                    frame for frame in sent_commands_now() if frame.get("method") == "ApplyModelSettings"
                ][cycle_model2_before:]
                ids = {frame.get("id") for frame in requests_now}
                replies_now = [
                    frame for frame in received_frames_now() if frame.get("id") in ids
                ]
                done = any(
                    not isinstance(frame.get("error"), dict)
                    and isinstance(frame.get("value"), dict)
                    and frame["value"].get("persisted") is True
                    for frame in replies_now
                )
                return requests_now, replies_now, done

            if model2_clicked:
                model2_done = wait_until(lambda: model2_state()[2], timeout=30)
            model2_requests, model2_replies, _ = model2_state()
            model2_change = (
                model2_requests[0]["args"][0]
                if model2_requests
                and isinstance(model2_requests[0].get("args"), list)
                and len(model2_requests[0]["args"]) >= 1
                and isinstance(model2_requests[0]["args"][0], dict)
                else {}
            )
            model2_reply_value = (
                model2_replies[-1].get("value")
                if model2_replies and isinstance(model2_replies[-1].get("value"), dict)
                else {}
            )
            model2_ui_updated = wait_until(
                lambda: any(
                    line.strip() == "Model: wp14/model"
                    for line in page.locator("body").inner_text().splitlines()
                ),
                timeout=30,
            )
            body_after_model_cycle = page.locator("body").inner_text()
            config_text = config_path.read_text(encoding="utf-8") if config_path.exists() else ""
            model2_persisted = bool(
                re.search(r'(?m)^\s*default_model\s*=\s*"wp14/model"\s*(?:#.*)?$', config_text)
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "settings-model-cycle.png"))
            checks["real_settings_model_reloads_fingerprint_across_saves"] = (
                model2_clicked
                and model2_done
                and model2_ui_updated
                and len(model2_requests) == 1
                and model2_change.get("ref") == "wp14/model"
                and isinstance(model2_change.get("expectedFingerprint"), str)
                and bool(model2_change.get("expectedFingerprint"))
                and model2_change.get("expectedFingerprint") != first_model_fingerprint
                and bool(model2_replies)
                and not any("error" in frame for frame in model2_replies)
                and model2_reply_value.get("persisted") is True
                and model2_reply_value.get("issues") == []
                and "Revision: 4" in body_after_model_cycle
                and "Source: service" in body_after_model_cycle
                and model2_persisted
            )
            data["settingsModelCycle"] = {
                "clicked": model2_clicked,
                "done": model2_done,
                "uiUpdated": model2_ui_updated,
                "requests": model2_requests[:2],
                "fingerprintChanged": model2_change.get("expectedFingerprint") != first_model_fingerprint,
                "reply": {
                    "persisted": model2_reply_value.get("persisted"),
                    "issues": model2_reply_value.get("issues"),
                },
                "configPersisted": model2_persisted,
            }

            terminal_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "TerminalWorkspaceForTab"]
            )
            shell_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "RunShellForTab"]
            )
            terminal_button_box = page.get_by_role("button", name="Terminal").bounding_box()
            terminal_clicked = False
            terminal_loaded = False
            if terminal_button_box:
                page.mouse.click(
                    terminal_button_box["x"] + terminal_button_box["width"] / 2,
                    terminal_button_box["y"] + terminal_button_box["height"] / 2,
                )
                terminal_clicked = True
                try:
                    wait_text(page, "Terminal: available", timeout=30000)
                    terminal_loaded = True
                except Exception:
                    terminal_loaded = False
            terminal_command_box = page.get_by_role("textbox", name="Terminal command").bounding_box()
            shell_command = "printf 'TERM_%s\\n' OK"
            shell_marker = "TERM_OK"
            shell_submitted = False
            shell_output_visible = False
            shell_idle = False
            if terminal_command_box:
                page.mouse.click(
                    terminal_command_box["x"] + terminal_command_box["width"] / 2,
                    terminal_command_box["y"] + terminal_command_box["height"] / 2,
                )
                page.keyboard.type(shell_command)
                page.wait_for_function(
                    "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Run shell command'); return b && !b.disabled; }",
                    timeout=10000,
                    polling=100,
                )
                run_shell_button_box = page.locator("button").filter(has_text="Run shell command").first.bounding_box()
                if run_shell_button_box:
                    page.mouse.click(
                        run_shell_button_box["x"] + run_shell_button_box["width"] / 2,
                        run_shell_button_box["y"] + run_shell_button_box["height"] / 2,
                    )
                    shell_submitted = True
                    try:
                        wait_text(page, shell_marker, timeout=30000)
                        wait_text(page, "$ " + shell_command, timeout=30000)
                        shell_output_visible = True
                    except Exception:
                        shell_output_visible = False
                    try:
                        wait_text(page, "(idle)", timeout=30000)
                        shell_idle = True
                    except Exception:
                        shell_idle = False
            body_after_terminal = page.locator("body").inner_text()
            terminal_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "TerminalWorkspaceForTab"
            ][terminal_requests_before:]
            shell_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "RunShellForTab"
            ][shell_requests_before:]
            terminal_replies = [
                frame for frame in received_replies_now()
                if isinstance(frame["value"].get("available"), bool)
                and isinstance(frame["value"].get("shells"), list)
            ]
            shell_output_events = [
                event
                for event in received_agent_events()
                if isinstance(event.get("tool"), dict)
                and event.get("kind") in ("tool_progress", "tool_result")
                and shell_marker in str(event["tool"].get("output", ""))
            ]
            shell_tool_result = [
                event for event in shell_output_events if event.get("kind") == "tool_result"
            ]
            shell_request_ids = {
                frame.get("id")
                for frame in shell_requests
                if isinstance(frame.get("args"), list)
                and frame["args"] == [expected_tab, shell_command]
            }
            shell_error_replies = [
                frame
                for frame in parse_frames(
                    [entry for entry in ws_frames if entry.get("direction") == "received"]
                )
                if isinstance(frame, dict)
                and frame.get("id") in shell_request_ids
                and "error" in frame
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "terminal.png"))
            checks["real_terminal_workspace_and_shell_output"] = (
                terminal_clicked
                and terminal_loaded
                and shell_submitted
                and shell_output_visible
                and shell_idle
                and "$ " + shell_command in body_after_terminal
                and shell_marker in body_after_terminal
                and any(
                    isinstance(frame.get("args"), list) and frame["args"] == [expected_tab]
                    for frame in terminal_requests
                )
                and bool(terminal_replies)
                and any(
                    isinstance(shell, dict) and "bash" in str(shell.get("label", ""))
                    for shell in terminal_replies[-1]["value"].get("shells", [])
                )
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == [expected_tab, shell_command]
                    for frame in shell_requests
                )
                and bool(shell_request_ids)
                and not shell_error_replies
                and bool(shell_output_events)
                and bool(shell_tool_result)
            )
            data["terminal"] = {
                "clicked": terminal_clicked,
                "workspaceLoaded": terminal_loaded,
                "availableText": "Terminal: available" in body_after_terminal,
                "shellSubmitted": shell_submitted,
                "outputVisible": shell_output_visible,
                "idleAfterCommand": shell_idle,
                "commandVisible": "$ " + shell_command in body_after_terminal,
                "terminalRequests": terminal_requests[:2],
                "shellRequests": shell_requests[:2],
                "workspaceReply": {
                    "available": terminal_replies[-1]["value"].get("available") if terminal_replies else None,
                    "shells": terminal_replies[-1]["value"].get("shells") if terminal_replies else [],
                },
                "shellOutputEvents": [
                    {"kind": event.get("kind"), "output": event.get("tool", {}).get("output")}
                    for event in shell_output_events[:3]
                ],
            }

            create_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "CreateTerminalForTab"]
            )
            write_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "WriteTerminalForTab"]
            )
            output_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "TerminalOutputForTab"]
            )
            close_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "CloseTerminalForTab"]
            )
            new_terminal_box = page.locator("button").filter(has_text="New terminal").first.bounding_box()
            new_terminal_clicked = False
            pty_session_created = False
            pty_session_id = ""
            if new_terminal_box:
                page.mouse.click(
                    new_terminal_box["x"] + new_terminal_box["width"] / 2,
                    new_terminal_box["y"] + new_terminal_box["height"] / 2,
                )
                new_terminal_clicked = True
                def create_roundtrip():
                    requests_now = [
                        frame for frame in sent_commands_now() if frame.get("method") == "CreateTerminalForTab"
                    ][create_requests_before:]
                    ids = {frame.get("id") for frame in requests_now}
                    replies = [
                        frame for frame in received_frames_now() if frame.get("id") in ids
                    ]
                    return requests_now, replies

                pty_session_created = wait_until(lambda: bool(create_roundtrip()[1]))
                create_requests_now, create_replies_now = create_roundtrip()
                if create_replies_now and isinstance(create_replies_now[-1].get("value"), dict):
                    pty_session_id = str(create_replies_now[-1]["value"].get("id", "")).strip()
            pty_command = "printf 'PTY_%s\\n' OK"
            pty_command_submitted = False
            pty_output_visible = False
            body_before_pty_close = ""
            pty_close_clicked = False
            pty_closed = False
            if pty_session_created and pty_session_id:
                pty_command_box = page.get_by_role("textbox", name="Terminal command").bounding_box()
                if pty_command_box:
                    page.mouse.click(
                        pty_command_box["x"] + pty_command_box["width"] / 2,
                        pty_command_box["y"] + pty_command_box["height"] / 2,
                    )
                    page.keyboard.type(pty_command)
                    page.wait_for_function(
                        "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Run shell command'); return b && !b.disabled; }",
                        timeout=10000,
                    )
                    def pty_write_requests_now():
                        return [
                            frame
                            for frame in sent_commands_now()
                            if frame.get("method") == "WriteTerminalForTab"
                        ][write_requests_before:]

                    for _attempt in range(3):
                        pty_run_box = page.locator("button").filter(
                            has_text="Run shell command"
                        ).first.bounding_box()
                        if not pty_run_box:
                            break
                        page.mouse.click(
                            pty_run_box["x"] + pty_run_box["width"] / 2,
                            pty_run_box["y"] + pty_run_box["height"] / 2,
                        )
                        pty_command_submitted = True
                        if wait_until(lambda: bool(pty_write_requests_now()), timeout=3):
                            break
                for _ in range(15):
                    output_requests_now = [
                        frame for frame in sent_commands_now() if frame.get("method") == "TerminalOutputForTab"
                    ][output_requests_before:]
                    output_ids = {frame.get("id") for frame in output_requests_now}
                    output_replies_now = [
                        frame
                        for frame in received_frames_now()
                        if frame.get("id") in output_ids
                        and isinstance(frame.get("value"), str)
                        and "PTY_OK" in frame["value"]
                    ]
                    if output_replies_now or "PTY_OK" in page.locator("body").inner_text():
                        pty_output_visible = True
                        break
                    refresh_box = page.locator("button").filter(has_text="Refresh terminal output").first.bounding_box()
                    if refresh_box:
                        page.mouse.click(
                            refresh_box["x"] + refresh_box["width"] / 2,
                            refresh_box["y"] + refresh_box["height"] / 2,
                        )
                    page.wait_for_timeout(300)
                wait_until(
                    lambda: "PTY_OK" in page.locator("body").inner_text(), timeout=10
                )
                page.wait_for_timeout(200)
                body_before_pty_close = page.locator("body").inner_text()
                page.screenshot(path=str(screenshot_dir / "terminal-pty.png"))
                close_terminal_box = page.locator("button").filter(has_text="Close terminal").first.bounding_box()
                if close_terminal_box:
                    page.mouse.click(
                        close_terminal_box["x"] + close_terminal_box["width"] / 2,
                        close_terminal_box["y"] + close_terminal_box["height"] / 2,
                    )
                    pty_close_clicked = True
                    def close_reply_arrived():
                        requests_now = [
                            frame for frame in sent_commands_now() if frame.get("method") == "CloseTerminalForTab"
                        ][close_requests_before:]
                        ids = {frame.get("id") for frame in requests_now}
                        return bool(
                            [frame for frame in received_frames_now() if frame.get("id") in ids]
                        )

                    pty_closed = wait_until(close_reply_arrived)
                    wait_until(lambda: "PTY_OK" not in page.locator("body").inner_text(), timeout=10)
            body_after_pty_close = page.locator("body").inner_text()
            create_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "CreateTerminalForTab"
            ][create_requests_before:]
            write_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "WriteTerminalForTab"
            ][write_requests_before:]
            pty_output_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "TerminalOutputForTab"
            ][output_requests_before:]
            close_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "CloseTerminalForTab"
            ][close_requests_before:]
            pty_output_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in pty_output_requests}
                and isinstance(frame.get("value"), str)
                and "PTY_OK" in frame["value"]
            ]
            close_error_replies = [
                frame
                for frame in parse_frames(
                    [entry for entry in ws_frames if entry.get("direction") == "received"]
                )
                if isinstance(frame, dict)
                and frame.get("id") in {request.get("id") for request in close_requests}
                and "error" in frame
            ]
            checks["real_interactive_terminal_session_roundtrip"] = (
                new_terminal_clicked
                and pty_session_created
                and bool(pty_session_id)
                and pty_command_submitted
                and pty_output_visible
                and "PTY_OK" in body_before_pty_close
                and pty_close_clicked
                and pty_closed
                and "PTY_OK" not in body_after_pty_close
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == [expected_tab, ".", "default"]
                    for frame in create_requests
                )
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"]
                    == [expected_tab, pty_session_id, pty_command + "\n"]
                    for frame in write_requests
                )
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == [expected_tab, pty_session_id]
                    for frame in pty_output_requests
                )
                and bool(pty_output_replies)
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == [expected_tab, pty_session_id]
                    for frame in close_requests
                )
                and not close_error_replies
            )
            data["interactiveTerminal"] = {
                "newTerminalClicked": new_terminal_clicked,
                "sessionCreated": pty_session_created,
                "sessionId": pty_session_id,
                "commandSubmitted": pty_command_submitted,
                "outputVisible": pty_output_visible,
                "outputRoundtripped": bool(pty_output_replies),
                "closed": pty_closed,
                "outputRemovedAfterClose": "PTY_OK" not in body_after_pty_close,
                "createRequests": create_requests[:2],
                "writeRequests": write_requests[:2],
                "outputRequests": pty_output_requests[:4],
                "closeRequests": close_requests[:2],
            }

            # A second page takes over the single command socket; reloading the
            # first page reconnects from its existing cookie + session key.
            page2 = context.new_page()
            wire(page2, "second")
            page2.goto(access_url, wait_until="load", timeout=60000)
            wait_text(page2, "Connected · Deepzora")
            page.bring_to_front()
            wait_text(page, "only one page can control this workspace", timeout=60000)
            page.screenshot(path=str(screenshot_dir / "takeover.png"))
            first_after_takeover = page.locator("body").inner_text()
            second_body = page2.locator("body").inner_text()
            page.reload(wait_until="load", timeout=60000)
            wait_text(page, "Connected · Deepzora")
            wait_text(page, "RETRY_REPLY", timeout=30000)
            page2.bring_to_front()
            wait_text(page2, "only one page can control this workspace", timeout=60000)
            first_after_reload = page.locator("body").inner_text()
            checks["single_page_control_handover"] = (
                "Connected · Deepzora" in second_body
                and "only one page can control this workspace" in first_after_takeover
                and "Connected · Deepzora" in first_after_reload
            )
            checks["live_turn_persisted_after_reload"] = (
                "LIVE_PROMPT" in first_after_reload and "LIVE_REPLY" in first_after_reload
            )
            data["singlePageControl"] = {
                "secondConnectedFirstDisconnected": "only one page can control this workspace" in first_after_takeover,
                "firstReloadReconnectedFromSession": "Connected · Deepzora" in first_after_reload,
            }
            if args.browser != "webkit":
                page2.close()

            # A wrong access token fails closed before opening the socket.
            bad_context = browser.new_context(viewport={"width": 960, "height": 760})
            bad_page = bad_context.new_page()
            bad_errors: list[str] = []
            bad_page.on("pageerror", lambda error: bad_errors.append(str(error)))
            bad_url = base_origin + "/#token=" + "0" * 64
            bad_page.goto(bad_url, wait_until="load", timeout=60000)
            wait_text(bad_page, "Access URL rejected. Open the current URL from the terminal.", timeout=20000)
            bad_body = bad_page.locator("body").inner_text()
            bad_page.screenshot(path=str(screenshot_dir / "rejected-token.png"))
            checks["wrong_access_token_rejected"] = (
                "Access URL rejected. Open the current URL from the terminal." in bad_body
                and "#token=" not in bad_page.url
                and not bad_errors
            )
            data["wrongToken"] = {
                "rejectedMessageVisible": "Access URL rejected. Open the current URL from the terminal." in bad_body,
                "hashRemoved": "#token=" not in bad_page.url,
                "pageErrors": bad_errors,
            }
            if args.browser != "webkit":
                bad_context.close()

            # A mismatched protocol version or contract digest must fail closed
            # in the browser before any command is sent to the service.
            handshake_results = {}
            for mode in ("version", "digest"):
                mock_server, mock_port, mock_records = start_handshake_mock(mode)
                mock_context = browser.new_context(viewport={"width": 960, "height": 760})
                mock_page = mock_context.new_page()
                mock_errors: list[str] = []
                mock_page.on("pageerror", lambda error, bucket=mock_errors: bucket.append(str(error)))
                mock_url = f"http://127.0.0.1:{mock_port}/#token=" + "0" * 64
                mock_response = mock_page.goto(mock_url, wait_until="load", timeout=60000)
                mock_error_visible = False
                try:
                    wait_text(
                        mock_page,
                        "Web UI and service versions differ. Restart deepzora web and reload.",
                        timeout=30000,
                    )
                    mock_error_visible = True
                except Exception:
                    mock_error_visible = False
                mock_body = mock_page.locator("body").inner_text()
                mock_page.wait_for_timeout(200)
                mock_page.screenshot(
                    path=str(screenshot_dir / f"handshake-mismatch-{mode}.png")
                )
                handshake_results[mode] = {
                    "httpStatus": mock_response.status if mock_response else None,
                    "errorVisible": mock_error_visible,
                    "message": "Web UI and service versions differ. Restart deepzora web and reload."
                    in mock_body,
                    "authRequests": mock_records["auth"],
                    "socketRequests": mock_records["socket"],
                    "protocolVersion": mock_records["protocolVersion"],
                    "digest": mock_records["digest"],
                    "offeredProtocol": mock_records["protocols"][0] if mock_records["protocols"] else "",
                    "hashRemoved": "#token=" not in mock_page.url,
                    "pageErrors": mock_errors,
                }
                if args.browser != "webkit":
                    mock_context.close()
                mock_server.shutdown()
                mock_server.server_close()
            expected_bad_version = protocol_version + 1
            wrong_digest = "sha256:" + "0" * 64
            version_mock = handshake_results.get("version", {})
            digest_mock = handshake_results.get("digest", {})
            checks["wrong_handshake_rejected"] = (
                version_mock.get("httpStatus") == 200
                and version_mock.get("errorVisible") is True
                and version_mock.get("message") is True
                and version_mock.get("authRequests") == 1
                and version_mock.get("socketRequests") == 1
                and version_mock.get("protocolVersion") == expected_bad_version
                and version_mock.get("digest") == contract_digest
                and "deepzora-web" in str(version_mock.get("offeredProtocol", ""))
                and version_mock.get("hashRemoved") is True
                and not version_mock.get("pageErrors")
                and digest_mock.get("httpStatus") == 200
                and digest_mock.get("errorVisible") is True
                and digest_mock.get("message") is True
                and digest_mock.get("authRequests") == 1
                and digest_mock.get("socketRequests") == 1
                and digest_mock.get("protocolVersion") == protocol_version
                and digest_mock.get("digest") == wrong_digest
                and digest_mock.get("hashRemoved") is True
                and not digest_mock.get("pageErrors")
            )
            data["handshakeMismatch"] = {
                "expectedProtocolVersion": protocol_version,
                "expectedDigest": contract_digest,
                "version": version_mock,
                "digest": digest_mock,
            }

            # Stopping the service surfaces a reloadable connection error.
            page.bring_to_front()
            first_exit = stop_service()
            wait_text(page, "Web connection closed", timeout=20000)
            disconnected_body = page.locator("body").inner_text()
            page.screenshot(path=str(screenshot_dir / "service-stopped.png"))
            checks["service_shutdown_surfaces_disconnect"] = (
                first_exit == 0 and "Web connection closed" in disconnected_body and "Tasks remain on the server" in disconnected_body
            )
            data["firstShutdownExit"] = first_exit

            # Restart with the same home/workspace and reconnect with a fresh URL.
            restarted_url, restarted_token, _, _ = start_service()
            page.goto(restarted_url, wait_until="load", timeout=60000)
            wait_text(page, "Connected · Deepzora", timeout=30000)
            page.wait_for_timeout(300)
            page.screenshot(path=str(screenshot_dir / "service-restarted.png"))
            restarted_body = page.locator("body").inner_text()
            restarted_storage = page.evaluate(
                "() => ({session: {...sessionStorage}, local: {...localStorage}})"
            )
            checks["service_restart_reconnects_without_leaking_token"] = (
                "Connected · Deepzora" in restarted_body
                and "#token=" not in page.url
                and restarted_token not in json.dumps(restarted_storage)
                and restarted_token not in page.content()
            )
            data["restarted"] = {
                "connected": "Connected · Deepzora" in restarted_body,
                "tokenInUrl": "#token=" in page.url,
                "tokenInStorage": restarted_token in json.dumps(restarted_storage),
            }

            settings_restart_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "Settings"]
            )
            settings_restart_box = page.get_by_role("button", name="Settings").bounding_box()
            settings_restart_clicked = False
            settings_restart_loaded = False
            if settings_restart_box:
                page.mouse.click(
                    settings_restart_box["x"] + settings_restart_box["width"] / 2,
                    settings_restart_box["y"] + settings_restart_box["height"] / 2,
                )
                settings_restart_clicked = True
                try:
                    wait_text(page, "Settings loaded from service", timeout=30000)
                    wait_text(page, "Theme: light", timeout=30000)
                    wait_text(page, "Approval mode: danger-full-access", timeout=30000)
                    wait_text(page, "Model: wp14/model", timeout=30000)
                    settings_restart_loaded = True
                except Exception:
                    settings_restart_loaded = False
            body_after_restart_settings = page.locator("body").inner_text()
            settings_restart_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "Settings"
            ][settings_restart_requests_before:]
            settings_restart_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in settings_restart_requests}
                and isinstance(frame.get("value"), dict)
            ]
            restart_settings_reply = (
                settings_restart_replies[-1]["value"] if settings_restart_replies else {}
            )
            restart_config_text = (
                (home / "config.toml").read_text(encoding="utf-8")
                if (home / "config.toml").exists()
                else ""
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "settings-restarted.png"))
            checks["settings_persist_across_service_restart"] = (
                settings_restart_clicked
                and settings_restart_loaded
                and "Model: wp14/model" in body_after_restart_settings
                and "Approval mode: danger-full-access" in body_after_restart_settings
                and "Theme: light" in body_after_restart_settings
                and "Source: service" in body_after_restart_settings
                and any(
                    isinstance(frame.get("args"), list) and frame["args"] == []
                    for frame in settings_restart_requests
                )
                and restart_settings_reply.get("defaultModel") == "wp14/model"
                and restart_settings_reply.get("defaultToolApprovalMode") == "danger-full-access"
                and restart_settings_reply.get("desktopTheme") == "light"
                and bool(re.search(r'(?m)^\s*default_model\s*=\s*"wp14/model"\s*(?:#.*)?$', restart_config_text))
                and bool(re.search(r'(?m)^\s*default_tool_approval_mode\s*=\s*"danger-full-access"\s*(?:#.*)?$', restart_config_text))
                and bool(re.search(r'(?m)^\s*theme\s*=\s*"light"\s*(?:#.*)?$', restart_config_text))
            )
            data["restartSettings"] = {
                "clicked": settings_restart_clicked,
                "loaded": settings_restart_loaded,
                "requests": settings_restart_requests[:2],
                "reply": {
                    "defaultModel": restart_settings_reply.get("defaultModel"),
                    "defaultToolApprovalMode": restart_settings_reply.get("defaultToolApprovalMode"),
                    "desktopTheme": restart_settings_reply.get("desktopTheme"),
                },
                "themeVisible": "Theme: light" in body_after_restart_settings,
                "approvalVisible": "Approval mode: danger-full-access" in body_after_restart_settings,
                "modelVisible": "Model: wp14/model" in body_after_restart_settings,
            }

            service_version_replies = [
                frame["value"]
                for frame in received_frames_now()
                if frame.get("id") == 1 and isinstance(frame.get("value"), str)
            ]
            expected_service_version = service_version_replies[-1] if service_version_replies else ""
            updater_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "CheckUpdate"]
            )
            updater_button_box = page.get_by_role("button", name="Updates").bounding_box()
            updater_clicked = False
            updater_version_visible = False
            if updater_button_box:
                page.mouse.click(
                    updater_button_box["x"] + updater_button_box["width"] / 2,
                    updater_button_box["y"] + updater_button_box["height"] / 2,
                )
                updater_clicked = True
                try:
                    wait_text(page, f"Version: {expected_service_version}", timeout=20000)
                    updater_version_visible = True
                except Exception:
                    updater_version_visible = False
            body_before_updater_check = page.locator("body").inner_text()
            updater_check_box = page.locator("button").filter(has_text="Check for updates").first.bounding_box()
            updater_check_clicked = False
            updater_settled = False
            if updater_check_box:
                page.mouse.click(
                    updater_check_box["x"] + updater_check_box["width"] / 2,
                    updater_check_box["y"] + updater_check_box["height"] / 2,
                )
                updater_check_clicked = True
                try:
                    wait_text(page, "Status: up-to-date", timeout=20000)
                    wait_text(page, "Channel: stable", timeout=20000)
                    updater_settled = True
                except Exception:
                    updater_settled = False
            body_after_updater_check = page.locator("body").inner_text()
            updater_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "CheckUpdate"
            ][updater_requests_before:]
            updater_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in updater_requests}
            ]
            updater_reply_value = (
                updater_replies[-1].get("value")
                if updater_replies and isinstance(updater_replies[-1].get("value"), dict)
                else {}
            )
            updater_error_replies = [
                frame for frame in updater_replies if "error" in frame
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "updater.png"))
            checks["real_updater_check_from_service"] = (
                updater_clicked
                and updater_version_visible
                and bool(expected_service_version)
                and f"Version: {expected_service_version}" in body_before_updater_check
                and "Version: 0.0.16" not in body_before_updater_check
                and updater_check_clicked
                and updater_settled
                and "Status: up-to-date" in body_after_updater_check
                and "Channel: stable" in body_after_updater_check
                and any(
                    isinstance(frame.get("args"), list) and frame["args"] == ["stable"]
                    for frame in updater_requests
                )
                and bool(updater_replies)
                and not updater_error_replies
                and updater_reply_value.get("current") == expected_service_version
                and updater_reply_value.get("channel") == "stable"
                and updater_reply_value.get("available") is not True
                and "Up to date" in body_after_updater_check
                and "Install update" not in body_before_updater_check
                and "Install update" not in body_after_updater_check
            )
            data["updater"] = {
                "clicked": updater_clicked,
                "versionVisible": updater_version_visible,
                "expectedVersion": expected_service_version,
                "checkClicked": updater_check_clicked,
                "settled": updater_settled,
                "requests": updater_requests[:2],
                "reply": {
                    "current": updater_reply_value.get("current"),
                    "channel": updater_reply_value.get("channel"),
                    "available": updater_reply_value.get("available"),
                },
                "statusText": "Status: up-to-date" in body_after_updater_check,
                "installHiddenWithoutUpdate": "Install update"
                not in body_after_updater_check,
            }

            plugin_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "Plugins"]
            )
            modules_requests_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "Modules"]
            )
            plugin_toggle_before = len(
                [frame for frame in sent_commands_now() if frame.get("method") == "SetPluginEnabled"]
            )
            plugins_button_box = page.get_by_role("button", name="Plugins").bounding_box()
            plugins_clicked = False
            plugins_loaded = False
            modules_loaded = False
            if plugins_button_box:
                page.mouse.click(
                    plugins_button_box["x"] + plugins_button_box["width"] / 2,
                    plugins_button_box["y"] + plugins_button_box["height"] / 2,
                )
                plugins_clicked = True
                try:
                    wait_text(page, "Plugins loaded: 2 plugin(s)", timeout=30000)
                    wait_text(page, "wp14-demo v1.2.0 · enabled", timeout=30000)
                    modules_loaded = wait_until(
                        lambda: "coding · installed · enabled · builtin"
                        in page.locator("body").inner_text()
                        and "browser · installed · enabled · plugincenter:official/browser"
                        in page.locator("body").inner_text()
                        and "team · not installed · disabled · missing"
                        in page.locator("body").inner_text(),
                        timeout=30,
                    )
                    plugins_loaded = True
                except Exception:
                    plugins_loaded = False
            body_after_plugins = page.locator("body").inner_text()
            plugin_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "Plugins"
            ][plugin_requests_before:]
            plugin_list_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in plugin_requests}
                and isinstance(frame.get("value"), list)
            ]
            initial_plugin_list = plugin_list_replies[0]["value"] if plugin_list_replies else []
            module_requests = [
                frame for frame in sent_commands_now() if frame.get("method") == "Modules"
            ][modules_requests_before:]
            module_list_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in module_requests}
                and isinstance(frame.get("value"), list)
            ]
            initial_module_list = module_list_replies[0]["value"] if module_list_replies else []
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "plugins.png"))

            def plugin_toggle_roundtrip():
                requests_now = [
                    frame
                    for frame in sent_commands_now()
                    if frame.get("method") == "SetPluginEnabled"
                ][plugin_toggle_before:]
                ids = {frame.get("id") for frame in requests_now}
                replies = [frame for frame in received_frames_now() if frame.get("id") in ids]
                return requests_now, replies

            disable_box = page.locator("button").filter(has_text="Disable").nth(1).bounding_box()
            disable_clicked = False
            disable_roundtrip = False
            disabled_ui = False
            if disable_box:
                page.mouse.click(
                    disable_box["x"] + disable_box["width"] / 2,
                    disable_box["y"] + disable_box["height"] / 2,
                )
                disable_clicked = True
                disable_roundtrip = wait_until(
                    lambda: len(plugin_toggle_roundtrip()[0]) >= 1
                    and len(plugin_toggle_roundtrip()[1]) >= 1
                    and plugin_fixture_enabled() is False,
                    timeout=30,
                )
                try:
                    wait_text(page, "wp14-demo v1.2.0 · disabled", timeout=20000)
                    wait_text(page, "Plugin wp14-demo updated", timeout=20000)
                    disabled_ui = True
                except Exception:
                    disabled_ui = False
            body_after_disable = page.locator("body").inner_text()
            disable_requests, disable_replies = plugin_toggle_roundtrip()
            disable_reply_ok = bool(disable_replies) and not any(
                "error" in frame for frame in disable_replies
            )

            enable_box = page.locator("button").filter(has_text="Enable").first.bounding_box()
            enable_clicked = False
            enable_roundtrip = False
            enabled_ui = False
            if enable_box:
                page.mouse.click(
                    enable_box["x"] + enable_box["width"] / 2,
                    enable_box["y"] + enable_box["height"] / 2,
                )
                enable_clicked = True
                enable_roundtrip = wait_until(
                    lambda: len(plugin_toggle_roundtrip()[0]) >= 2
                    and len(plugin_toggle_roundtrip()[1]) >= 2
                    and plugin_fixture_enabled() is True,
                    timeout=30,
                )
                try:
                    wait_text(page, "wp14-demo v1.2.0 · enabled", timeout=20000)
                    wait_text(page, "Plugin wp14-demo updated", timeout=20000)
                    enabled_ui = True
                except Exception:
                    enabled_ui = False
            body_after_plugins_enabled = page.locator("body").inner_text()
            toggle_requests, toggle_replies = plugin_toggle_roundtrip()
            plugin_requests_after = [
                frame for frame in sent_commands_now() if frame.get("method") == "Plugins"
            ][plugin_requests_before:]
            plugin_refresh_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in plugin_requests_after}
                and isinstance(frame.get("value"), list)
            ]
            final_plugin_list = plugin_refresh_replies[-1]["value"] if plugin_refresh_replies else []
            module_requests_after = [
                frame for frame in sent_commands_now() if frame.get("method") == "Modules"
            ][modules_requests_before:]
            module_refresh_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in module_requests_after}
                and isinstance(frame.get("value"), list)
            ]
            final_module_list = module_refresh_replies[-1]["value"] if module_refresh_replies else []
            toggle_error_replies = [
                frame
                for frame in received_frames_now()
                if frame.get("id") in {request.get("id") for request in toggle_requests}
                and "error" in frame
            ]
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "plugins-enabled.png"))
            checks["real_plugins_loaded_and_toggled"] = (
                plugins_clicked
                and plugins_loaded
                and "Plugins loaded: 2 plugin(s)" in body_after_plugins
                and "wp14-demo v1.2.0 · enabled · skills 1" in body_after_plugins
                and modules_loaded
                and "coding · installed · enabled · builtin" in body_after_plugins
                and "browser · installed · enabled · plugincenter:official/browser" in body_after_plugins
                and "team · not installed · disabled · missing" in body_after_plugins
                and bool(module_requests)
                and all(
                    isinstance(frame.get("args"), list) and frame["args"] == []
                    for frame in module_requests
                )
                and any(
                    isinstance(module, dict)
                    and module.get("id") == "coding"
                    and module.get("installed") is True
                    and module.get("enabled") is True
                    and module.get("source") == "builtin"
                    for module in initial_module_list
                )
                and any(
                    isinstance(module, dict)
                    and module.get("id") == "browser"
                    and module.get("installed") is True
                    and module.get("enabled") is True
                    and module.get("source") == "plugincenter:official/browser"
                    for module in initial_module_list
                )
                and len(module_refresh_replies) >= 3
                and any(
                    isinstance(module, dict)
                    and module.get("id") == "coding"
                    and module.get("enabled") is True
                    for module in final_module_list
                )
                and bool(plugin_requests)
                and all(
                    isinstance(frame.get("args"), list) and frame["args"] == []
                    for frame in plugin_requests
                )
                and any(
                    isinstance(plugin, dict)
                    and plugin.get("name") == "wp14-demo"
                    and plugin.get("version") == "1.2.0"
                    and plugin.get("enabled") is True
                    and plugin.get("skills") == 1
                    for plugin in initial_plugin_list
                )
                and disable_clicked
                and disable_roundtrip
                and disable_reply_ok
                and disabled_ui
                and "wp14-demo v1.2.0 · disabled" in body_after_disable
                and "Plugin wp14-demo updated" in body_after_disable
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == ["wp14-demo", False]
                    for frame in disable_requests
                )
                and enable_clicked
                and enable_roundtrip
                and enabled_ui
                and "wp14-demo v1.2.0 · enabled" in body_after_plugins_enabled
                and "Plugin wp14-demo updated" in body_after_plugins_enabled
                and len(toggle_requests) >= 2
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == ["wp14-demo", True]
                    for frame in toggle_requests
                )
                and not toggle_error_replies
                and plugin_fixture_enabled() is True
                and len(plugin_refresh_replies) >= 3
                and any(
                    isinstance(plugin, dict)
                    and plugin.get("name") == "wp14-demo"
                    and plugin.get("enabled") is False
                    for reply in plugin_refresh_replies
                    for plugin in (reply.get("value") if isinstance(reply.get("value"), list) else [])
                )
                and any(
                    isinstance(plugin, dict)
                    and plugin.get("name") == "wp14-demo"
                    and plugin.get("enabled") is True
                    for plugin in final_plugin_list
                )
            )
            module_action_before = len(sent_commands_now())
            def browser_state_files():
                try:
                    state = json.loads(plugin_state_path.read_text(encoding="utf-8"))
                    center = json.loads(center_lock_path.read_text(encoding="utf-8"))
                except (OSError, json.JSONDecodeError):
                    return None, None, []
                browser_entry = next(
                    (p for p in state.get("plugins", []) if isinstance(p, dict) and p.get("name") == "browser"),
                    None,
                )
                center_entry = next(
                    (
                        e for e in center.get("entries", [])
                        if isinstance(e, dict)
                        and isinstance(e.get("descriptor"), dict)
                        and e["descriptor"].get("id") == "official/browser"
                    ),
                    None,
                )
                return browser_entry, center_entry, center.get("removed", [])

            module_disable_clicked = False
            module_disable_roundtrip = False
            module_disabled_ui = False
            module_disable_box = page.get_by_role("button", name="Disable module browser", exact=True).bounding_box()
            if module_disable_box:
                page.mouse.click(
                    module_disable_box["x"] + module_disable_box["width"] / 2,
                    module_disable_box["y"] + module_disable_box["height"] / 2,
                )
                module_disable_clicked = True
                module_disable_roundtrip = wait_until(
                    lambda: (lambda s: s[0] is not None and s[0].get("enabled") is False and s[1] is not None and s[1].get("enabled") is False)(browser_state_files()),
                    timeout=30,
                )
                try:
                    module_disabled_ui = wait_until(
                        lambda: "browser · installed · disabled · plugincenter:official/browser"
                        in page.locator("body").inner_text(),
                        timeout=30,
                    )
                except Exception:
                    module_disabled_ui = False
            body_after_module_disable = page.locator("body").inner_text()
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "module-disabled.png"))

            module_remove_clicked = False
            module_confirm_clicked = False
            module_remove_roundtrip = False
            module_removed_ui = False
            uninstall_box = page.locator("button").filter(has_text="Uninstall").first.bounding_box()
            if uninstall_box:
                page.mouse.click(
                    uninstall_box["x"] + uninstall_box["width"] / 2,
                    uninstall_box["y"] + uninstall_box["height"] / 2,
                )
                module_remove_clicked = True
                confirm_box = page.locator("button").filter(has_text="Confirm uninstall").first.bounding_box()
                if confirm_box:
                    page.mouse.click(
                        confirm_box["x"] + confirm_box["width"] / 2,
                        confirm_box["y"] + confirm_box["height"] / 2,
                    )
                    module_confirm_clicked = True
                    module_remove_roundtrip = wait_until(
                        lambda: (lambda s: s[0] is None and s[1] is None and "official/browser" in (s[2] or []))(browser_state_files()),
                        timeout=30,
                    )
                    try:
                        module_removed_ui = wait_until(
                            lambda: "browser · not installed · disabled · missing"
                            in page.locator("body").inner_text(),
                            timeout=30,
                        )
                    except Exception:
                        module_removed_ui = False
            body_after_module_remove = page.locator("body").inner_text()
            module_actions = [f for f in sent_commands_now()[module_action_before:] if f.get("method") in {"SetPluginEnabled", "RemovePlugin"}]
            module_toggle_requests = [f for f in module_actions if f.get("method") == "SetPluginEnabled"]
            module_remove_requests = [f for f in module_actions if f.get("method") == "RemovePlugin"]
            module_action_ids = {f.get("id") for f in module_actions}
            module_action_replies = [f for f in received_frames_now() if f.get("id") in module_action_ids]
            all_module_requests = [f for f in sent_commands_now() if f.get("method") == "Modules"][modules_requests_before:]
            all_module_replies = [
                f for f in received_frames_now()
                if f.get("id") in {r.get("id") for r in all_module_requests}
                and isinstance(f.get("value"), list)
            ]
            final_modules_after_remove = all_module_replies[-1]["value"] if all_module_replies else []
            all_plugin_requests = [f for f in sent_commands_now() if f.get("method") == "Plugins"][plugin_requests_before:]
            all_plugin_replies = [
                f for f in received_frames_now()
                if f.get("id") in {r.get("id") for r in all_plugin_requests}
                and isinstance(f.get("value"), list)
            ]
            final_plugins_after_remove = all_plugin_replies[-1]["value"] if all_plugin_replies else []
            checks["real_modules_managed_in_web_ui"] = (
                module_disable_clicked
                and module_disable_roundtrip
                and module_disabled_ui
                and "browser · installed · disabled · plugincenter:official/browser" in body_after_module_disable
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == ["browser", False]
                    for frame in module_toggle_requests
                )
                and module_remove_clicked
                and module_confirm_clicked
                and module_remove_roundtrip
                and module_removed_ui
                and "browser · not installed · disabled · missing" in body_after_module_remove
                and any(
                    isinstance(frame.get("args"), list)
                    and frame["args"] == ["browser"]
                    for frame in module_remove_requests
                )
                and not any("error" in frame for frame in module_action_replies)
                and any(
                    isinstance(module, dict)
                    and module.get("id") == "browser"
                    and module.get("installed") is False
                    and module.get("enabled") is False
                    and module.get("source") == "missing"
                    for module in final_modules_after_remove
                )
                and all(
                    not (isinstance(plugin, dict) and plugin.get("name") == "browser")
                    for plugin in final_plugins_after_remove
                )
                and any(
                    isinstance(plugin, dict)
                    and plugin.get("name") == "wp14-demo"
                    and plugin.get("enabled") is True
                    for plugin in final_plugins_after_remove
                )
            )
            page.wait_for_timeout(200)
            page.screenshot(path=str(screenshot_dir / "module-removed.png"))
            data["modules"] = {
                "disableClicked": module_disable_clicked,
                "disableRoundtrip": module_disable_roundtrip,
                "disabledUi": module_disabled_ui,
                "removeClicked": module_remove_clicked,
                "confirmClicked": module_confirm_clicked,
                "removeRoundtrip": module_remove_roundtrip,
                "removedUi": module_removed_ui,
                "toggleRequests": module_toggle_requests[:4],
                "removeRequests": module_remove_requests[:4],
                "finalModules": final_modules_after_remove,
                "finalPlugins": final_plugins_after_remove,
            }
            data["plugins"] = {
                "clicked": plugins_clicked,
                "loaded": plugins_loaded,
                "requests": plugin_requests[:4],
                "initialList": initial_plugin_list,
                "modulesLoaded": modules_loaded,
                "moduleRequests": module_requests[:4],
                "initialModules": initial_module_list,
                "moduleRefreshReplyCount": len(module_refresh_replies),
                "finalModules": final_module_list,
                "disableClicked": disable_clicked,
                "disableRoundtrip": disable_roundtrip,
                "disabledUi": disabled_ui,
                "enabledClicked": enable_clicked,
                "enableRoundtrip": enable_roundtrip,
                "enabledUi": enabled_ui,
                "toggleRequests": toggle_requests[:4],
                "refreshReplyCount": len(plugin_refresh_replies),
                "stateEnabled": plugin_fixture_enabled(),
            }
            chat_button_box = page.get_by_role("button", name="Chat", exact=True).bounding_box()
            new_session_chat_clicked = False
            new_session_old_visible = False
            if chat_button_box:
                page.mouse.click(
                    chat_button_box["x"] + chat_button_box["width"] / 2,
                    chat_button_box["y"] + chat_button_box["height"] / 2,
                )
                new_session_chat_clicked = True
                try:
                    wait_text(page, "KEYBOARD_PROMPT", timeout=20000)
                    new_session_old_visible = True
                except Exception:
                    new_session_old_visible = False
            old_session_id = ""
            old_tab_id = ""
            for frame in reversed(sent_commands_now()):
                if (
                    not old_session_id
                    and frame.get("method") == "ReadSessionHistory"
                    and isinstance(frame.get("args"), list)
                    and frame["args"]
                    and isinstance(frame["args"][0], dict)
                    and frame["args"][0].get("sessionId")
                ):
                    old_session_id = str(frame["args"][0]["sessionId"])
                if (
                    not old_tab_id
                    and frame.get("method") == "SubmitToTabWithID"
                    and isinstance(frame.get("args"), list)
                    and frame["args"]
                ):
                    old_tab_id = str(frame["args"][0])
                if old_session_id and old_tab_id:
                    break
            new_session_frame_start = len(ws_frames)
            new_session_provider_before = len(seed_requests)
            new_session_box = page.get_by_role("button", name="New session", exact=True).bounding_box()
            new_session_clicked = False
            if new_session_box:
                page.mouse.click(
                    new_session_box["x"] + new_session_box["width"] / 2,
                    new_session_box["y"] + new_session_box["height"] / 2,
                )
                new_session_clicked = True
            new_session_tab_arg = ""
            new_session_command_id = None
            new_session_reply_ok = False
            new_session_reply_error = ""
            new_session_runtime_reply = {}
            new_session_target_id = ""
            new_session_history_request = {}
            new_session_history_reply = {}
            new_session_workspace_request = {}
            new_session_workspace_reply = {}
            new_session_workspace_sessions: list[str] = []

            def new_session_roundtrip():
                nonlocal new_session_tab_arg, new_session_command_id, new_session_reply_ok
                nonlocal new_session_reply_error, new_session_runtime_reply
                nonlocal new_session_target_id, new_session_history_request, new_session_history_reply
                nonlocal new_session_workspace_request, new_session_workspace_reply
                nonlocal new_session_workspace_sessions
                sent_slice = parse_frames([
                    entry for entry in ws_frames[new_session_frame_start:]
                    if entry.get("direction") == "sent"
                ])
                recv_slice = parse_frames([
                    entry for entry in ws_frames[new_session_frame_start:]
                    if entry.get("direction") == "received"
                ])
                command = next((
                    frame for frame in sent_slice
                    if isinstance(frame, dict) and frame.get("method") == "NewSessionForTab"
                ), None)
                if command is None:
                    return False
                args = command.get("args")
                new_session_tab_arg = str(args[0]) if isinstance(args, list) and args else ""
                new_session_command_id = command.get("id")
                reply = next((
                    frame for frame in recv_slice
                    if isinstance(frame, dict)
                    and frame.get("id") == new_session_command_id
                    and ("value" in frame or "error" in frame)
                ), None)
                if reply is None:
                    return False
                if "error" in reply:
                    error = reply.get("error")
                    new_session_reply_error = str(error.get("message", "")) if isinstance(error, dict) else str(error)
                    return True
                new_session_reply_ok = True
                runtime_candidates = [
                    frame for frame in recv_slice
                    if isinstance(frame, dict)
                    and isinstance(frame.get("value"), dict)
                    and isinstance(frame["value"].get("sessions"), list)
                ]
                for candidate in reversed(runtime_candidates):
                    for session in candidate["value"]["sessions"]:
                        if (
                            isinstance(session, dict)
                            and session.get("open") is True
                            and session.get("tabId") == new_session_tab_arg
                            and session.get("sessionId")
                            and str(session["sessionId"]) != old_session_id
                        ):
                            new_session_runtime_reply = candidate["value"]
                            new_session_target_id = str(session["sessionId"])
                            break
                    if new_session_target_id:
                        break
                if not new_session_target_id:
                    return False
                workspace_request = next((
                    frame for frame in sent_slice
                    if isinstance(frame, dict) and frame.get("method") == "GetWorkspaceSnapshot"
                ), None)
                if workspace_request is None:
                    return False
                workspace_reply = next((
                    frame for frame in recv_slice
                    if isinstance(frame, dict)
                    and frame.get("id") == workspace_request.get("id")
                    and isinstance(frame.get("value"), dict)
                ), None)
                if workspace_reply is None:
                    return False
                new_session_workspace_request = workspace_request
                new_session_workspace_reply = workspace_reply["value"]
                for workspace in new_session_workspace_reply.get("workspaces", []):
                    if not isinstance(workspace, dict):
                        continue
                    for session_id in workspace.get("sessionIds", []) or []:
                        if isinstance(session_id, str) and session_id and session_id not in new_session_workspace_sessions:
                            new_session_workspace_sessions.append(session_id)
                histories = [
                    frame for frame in sent_slice
                    if isinstance(frame, dict)
                    and frame.get("method") == "ReadSessionHistory"
                    and isinstance(frame.get("args"), list)
                    and frame["args"]
                    and isinstance(frame["args"][0], dict)
                    and frame["args"][0].get("sessionId") == new_session_target_id
                ]
                if not histories:
                    return False
                new_session_history_request = histories[-1]
                history_reply = next((
                    frame for frame in recv_slice
                    if isinstance(frame, dict)
                    and frame.get("id") == new_session_history_request.get("id")
                    and isinstance(frame.get("value"), dict)
                ), None)
                if history_reply is None:
                    return False
                new_session_history_reply = history_reply["value"]
                return True

            if new_session_clicked:
                wait_until(new_session_roundtrip, timeout=30)
            new_session_status_visible = False
            if new_session_target_id:
                try:
                    wait_text(page, f"Session {new_session_target_id}", timeout=10000)
                    new_session_status_visible = True
                except Exception:
                    new_session_status_visible = False
            page.wait_for_timeout(200)
            body_after_new_session = page.locator("body").inner_text()
            new_session_old_messages_hidden = (
                "KEYBOARD_REPLY" not in body_after_new_session
                and "SEEDED_REPLY" not in body_after_new_session
                and "LIVE_PROMPT" not in body_after_new_session
            )
            page.screenshot(path=str(screenshot_dir / "new-session.png"))
            new_session_prompt = "NEWSESSION_PROMPT fresh conversation"
            new_session_prompt_submitted = False
            new_session_prompt_reply_visible = False
            if new_session_target_id:
                new_session_prompt_submitted, new_session_prompt_reply_visible = submit_prompt(
                    new_session_prompt, "NEWSESSION_REPLY", timeout=30000
                )
            page.wait_for_timeout(200)
            body_after_new_session_reply = page.locator("body").inner_text()
            page.screenshot(path=str(screenshot_dir / "new-session-reply.png"))
            new_session_sent = parse_frames([
                entry for entry in ws_frames[new_session_frame_start:]
                if entry.get("direction") == "sent"
            ])
            new_session_received = parse_frames([
                entry for entry in ws_frames[new_session_frame_start:]
                if entry.get("direction") == "received"
            ])
            new_session_command = next((
                frame for frame in new_session_sent
                if isinstance(frame, dict) and frame.get("method") == "NewSessionForTab"
            ), {})
            new_session_command_error = next((
                frame for frame in new_session_received
                if isinstance(frame, dict)
                and frame.get("id") == new_session_command_id
                and "error" in frame
            ), None)
            new_session_submit_commands = [
                frame for frame in new_session_sent
                if isinstance(frame, dict)
                and frame.get("method") == "SubmitToTabWithID"
                and isinstance(frame.get("args"), list)
                and len(frame["args"]) >= 2
                and frame["args"][0] == new_session_tab_arg
                and new_session_prompt in str(frame["args"][1])
            ]
            new_session_provider_requests = [
                request for request in seed_requests[new_session_provider_before:]
                if request.get("kind") == "newsession"
            ]
            checks["new_session_rotates_tab_clears_history_and_accepts_prompt"] = (
                new_session_chat_clicked
                and new_session_old_visible
                and new_session_clicked
                and new_session_reply_ok
                and not new_session_reply_error
                and new_session_command_error is None
                and bool(old_tab_id)
                and bool(old_session_id)
                and new_session_tab_arg == old_tab_id
                and bool(new_session_command)
                and new_session_command.get("args") == [old_tab_id]
                and bool(new_session_target_id)
                and new_session_target_id != old_session_id
                and new_session_status_visible
                and new_session_old_messages_hidden
                and "KEYBOARD_PROMPT" not in body_after_new_session
                and "2 session(s)" in body_after_new_session
                and old_session_id in new_session_workspace_sessions
                and new_session_target_id in new_session_workspace_sessions
                and bool(new_session_workspace_request)
                and bool(new_session_history_request)
                and isinstance(new_session_history_request.get("args"), list)
                and new_session_history_request["args"][0].get("sessionId") == new_session_target_id
                and new_session_prompt_submitted
                and new_session_prompt_reply_visible
                and new_session_prompt in body_after_new_session_reply
                and "NEWSESSION_REPLY" in body_after_new_session_reply
                and bool(new_session_submit_commands)
                and any(
                    request.get("authorized") and request.get("kind") == "newsession"
                    for request in new_session_provider_requests
                )
            )
            data["newSession"] = {
                "clicked": new_session_clicked,
                "chatClicked": new_session_chat_clicked,
                "oldVisible": new_session_old_visible,
                "oldTabId": old_tab_id,
                "oldSessionId": old_session_id,
                "tabArg": new_session_tab_arg,
                "command": new_session_command,
                "replyOk": new_session_reply_ok,
                "replyError": new_session_reply_error,
                "runtimeSessions": new_session_runtime_reply.get("sessions", [])[:4],
                "newSessionId": new_session_target_id,
                "statusVisible": new_session_status_visible,
                "oldMessagesHidden": new_session_old_messages_hidden,
                "workspaceRequest": new_session_workspace_request,
                "workspaceSessions": new_session_workspace_sessions,
                "workspaceSummary": "Workspace · workspace · 2 session(s)"
                    if "2 session(s)" in body_after_new_session else "missing",
                "historyRequest": new_session_history_request,
                "historyReply": {
                    "startTurn": new_session_history_reply.get("startTurn"),
                    "totalTurns": new_session_history_reply.get("totalTurns"),
                    "messageCount": len(new_session_history_reply.get("messages", []))
                    if isinstance(new_session_history_reply.get("messages"), list)
                    else 0,
                },
                "promptSubmitted": new_session_prompt_submitted,
                "promptReplyVisible": new_session_prompt_reply_visible,
                "submitCommands": new_session_submit_commands[:2],
                "providerRequests": new_session_provider_requests[:2],
            }
            # Real MCP interaction: configured stdio MCP server returns an MRTR
            # elicitation input request; the shared WASM card answers it and the
            # retried tool call completes.
            mcp_frame_start = len(ws_frames)
            mcp_provider_before = len(seed_requests)
            mcp_prompt_submitted = False
            mcp_interaction_visible = False
            mcp_reply_visible = False
            mcp_command = None
            mcp_command_args = None
            mcp_reply_error = ""
            mcp_event_seen = False
            mcp_provider_requests: list[dict[str, object]] = []
            if new_session_target_id:
                mcp_box = page.get_by_role("textbox", name="Message").bounding_box()
                if mcp_box:
                    page.mouse.click(
                        mcp_box["x"] + mcp_box["width"] / 2,
                        mcp_box["y"] + mcp_box["height"] / 2,
                    )
                    page.wait_for_timeout(100)
                    page.keyboard.type("MCP_PROMPT request metadata")
                    page.wait_for_function(
                        "() => { const b = [...document.querySelectorAll('button')].find(e => e.innerText.trim() === 'Send'); return b && !b.disabled; }",
                        timeout=10000,
                    )
                    mcp_send_box = page.get_by_role("button", name="Send").bounding_box()
                    if mcp_send_box:
                        page.mouse.click(
                            mcp_send_box["x"] + mcp_send_box["width"] / 2,
                            mcp_send_box["y"] + mcp_send_box["height"] / 2,
                        )
                        mcp_prompt_submitted = True
                if mcp_prompt_submitted:
                    try:
                        wait_text(page, "Save metadata?", timeout=30000)
                        mcp_interaction_visible = True
                    except Exception:
                        mcp_interaction_visible = False
                    page.screenshot(path=str(screenshot_dir / "mcp-interaction.png"))
                if mcp_interaction_visible:
                    title_box = page.get_by_role("textbox", name="Title", exact=True).bounding_box()
                    if title_box:
                        page.mouse.click(
                            title_box["x"] + title_box["width"] / 2,
                            title_box["y"] + title_box["height"] / 2,
                        )
                        page.wait_for_timeout(100)
                        page.keyboard.type("Notes")
                    for label in ("Bucket: Archive", "Archived: No"):
                        option_box = page.get_by_role("button", name=label).bounding_box()
                        if option_box:
                            page.mouse.click(
                                option_box["x"] + option_box["width"] / 2,
                                option_box["y"] + option_box["height"] / 2,
                            )
                            page.wait_for_timeout(100)
                    submit_box = page.get_by_role("button", name="Submit", exact=True).bounding_box()
                    if submit_box:
                        page.mouse.click(
                            submit_box["x"] + submit_box["width"] / 2,
                            submit_box["y"] + submit_box["height"] / 2,
                        )
                    try:
                        wait_text(page, "MCP_DONE", timeout=30000)
                    except Exception:
                        pass
                    page.wait_for_timeout(200)
                    body_after_mcp = page.locator("body").inner_text()
                    mcp_reply_visible = (
                        "MCP_DONE" in body_after_mcp
                        and "accept" in body_after_mcp
                        and "Notes" in body_after_mcp
                        and "archive" in body_after_mcp
                    )
                    page.screenshot(path=str(screenshot_dir / "mcp-interaction-reply.png"))
                mcp_sent = parse_frames([
                    entry for entry in ws_frames[mcp_frame_start:]
                    if entry.get("direction") == "sent"
                ])
                mcp_received = parse_frames([
                    entry for entry in ws_frames[mcp_frame_start:]
                    if entry.get("direction") == "received"
                ])
                mcp_command = next((
                    frame for frame in mcp_sent
                    if isinstance(frame, dict) and frame.get("method") == "ResolvePromptForTab"
                ), None)
                if mcp_command is not None:
                    args_list = mcp_command.get("args")
                    reply = next((
                        frame for frame in mcp_received
                        if isinstance(frame, dict) and frame.get("id") == mcp_command.get("id")
                    ), None)
                    if isinstance(reply, dict) and "error" in reply:
                        err = reply.get("error")
                        mcp_reply_error = str(err.get("message", "")) if isinstance(err, dict) else str(err)
                    if isinstance(args_list, list) and len(args_list) == 6:
                        answer = args_list[5] if isinstance(args_list[5], dict) else {}
                        mcp_command_args = {
                            "tabId": args_list[0],
                            "promptId": args_list[1],
                            "turnId": args_list[2],
                            "runtimeEpoch": args_list[3],
                            "kind": args_list[4],
                            "action": answer.get("action"),
                            "content": answer.get("content"),
                        }
                mcp_event_seen = any(
                    isinstance(frame, dict)
                    and frame.get("event") == "agent:event"
                    and isinstance(frame.get("args"), list)
                    and frame["args"]
                    and isinstance(frame["args"][0], dict)
                    and frame["args"][0].get("kind") == "mcp_interaction"
                    for frame in mcp_received
                )
                mcp_provider_requests = [
                    request for request in seed_requests[mcp_provider_before:]
                    if str(request.get("kind", "")).startswith("mcp_")
                ]
                checks["mcp_interaction_form_and_mrtr_tool_complete"] = (
                    mcp_prompt_submitted
                    and mcp_interaction_visible
                    and mcp_event_seen
                    and mcp_command is not None
                    and not mcp_reply_error
                    and mcp_command_args is not None
                    and mcp_command_args["tabId"] == new_session_tab_arg
                    and bool(mcp_command_args["promptId"])
                    and bool(mcp_command_args["turnId"])
                    and bool(mcp_command_args["runtimeEpoch"])
                    and mcp_command_args["kind"] == "mcp"
                    and mcp_command_args["action"] == "accept"
                    and mcp_command_args["content"]
                    == {"title": "Notes", "bucket": "archive", "archived": True}
                    and mcp_reply_visible
                    and any(
                        request.get("kind") == "mcp_call" and request.get("authorized")
                        for request in mcp_provider_requests
                    )
                    and any(
                        request.get("kind") == "mcp_done" and request.get("authorized")
                        for request in mcp_provider_requests
                    )
                )
                data["mcpInteraction"] = {
                    "promptSubmitted": mcp_prompt_submitted,
                    "formVisible": mcp_interaction_visible,
                    "eventSeen": mcp_event_seen,
                    "command": mcp_command,
                    "replyError": mcp_reply_error,
                    "providerRequests": mcp_provider_requests[:4],
                    "replyVisible": mcp_reply_visible,
                }
            else:
                checks["mcp_interaction_form_and_mrtr_tool_complete"] = False
            if new_session_target_id:
                # URL-mode elicitation declined in the shared workbench card.
                url_frame_start = len(ws_frames)
                url_provider_before = len(seed_requests)
                url_submitted = send_prompt_only("MCP_URL_PROMPT authorize link")
                url_visible = False
                url_reply_visible = False
                url_cmd_ok = False
                url_reply_error = ""
                url_command = None
                if url_submitted:
                    try:
                        wait_text(page, "Authorize the app", timeout=30000)
                        url_visible = True
                    except Exception:
                        url_visible = False
                    page.wait_for_timeout(150)
                    body_url = page.locator("body").inner_text()
                    page.screenshot(path=str(screenshot_dir / "mcp-url.png"))
                    if url_visible:
                        url_decline_box = page.get_by_role("button", name="Decline", exact=True).bounding_box()
                        if url_decline_box:
                            page.mouse.click(
                                url_decline_box["x"] + url_decline_box["width"] / 2,
                                url_decline_box["y"] + url_decline_box["height"] / 2,
                            )
                        try:
                            wait_text(page, "MCP_URL_DONE", timeout=30000)
                        except Exception:
                            pass
                        page.wait_for_timeout(150)
                        body_url_reply = page.locator("body").inner_text()
                        url_reply_visible = (
                            "MCP_URL_DONE" in body_url_reply
                            and "url-elicitation:decline" in body_url_reply
                        )
                        page.screenshot(path=str(screenshot_dir / "mcp-url-reply.png"))
                    url_sent = parse_frames([
                        entry for entry in ws_frames[url_frame_start:]
                        if entry.get("direction") == "sent"
                    ])
                    url_received = parse_frames([
                        entry for entry in ws_frames[url_frame_start:]
                        if entry.get("direction") == "received"
                    ])
                    url_command = next((
                        frame for frame in url_sent
                        if isinstance(frame, dict) and frame.get("method") == "ResolvePromptForTab"
                    ), None)
                    if url_command is not None:
                        url_args = url_command.get("args")
                        if isinstance(url_args, list) and len(url_args) == 6:
                            url_answer = url_args[5] if isinstance(url_args[5], dict) else {}
                            url_reply = next((
                                frame for frame in url_received
                                if isinstance(frame, dict) and frame.get("id") == url_command.get("id")
                            ), None)
                            if isinstance(url_reply, dict) and "error" in url_reply:
                                err = url_reply.get("error")
                                url_reply_error = str(err.get("message", "")) if isinstance(err, dict) else str(err)
                            url_cmd_ok = (
                                url_args[0] == new_session_tab_arg
                                and bool(url_args[1])
                                and bool(url_args[2])
                                and bool(url_args[3])
                                and url_args[4] == "mcp"
                                and url_answer.get("action") == "decline"
                                and url_answer.get("content") is None
                                and not url_reply_error
                            )
                url_requests = [
                    request for request in seed_requests[url_provider_before:]
                    if str(request.get("kind", "")).startswith("mcp_url")
                ]
                mcp_url_rendered = False
                if url_submitted and url_visible:
                    mcp_url_rendered = (
                        "wp14elicit · URL" in body_url
                        and "example.com" in body_url
                        and "https://example.com/authorize?state=1" in body_url
                    )
                checks["mcp_url_elicitation_decline_completes"] = (
                    url_submitted
                    and url_visible
                    and mcp_url_rendered
                    and url_reply_visible
                    and url_command is not None
                    and url_cmd_ok
                    and any(
                        request.get("kind") == "mcp_url_call" and request.get("authorized")
                        for request in url_requests
                    )
                    and any(
                        request.get("kind") == "mcp_url_done" and request.get("authorized")
                        for request in url_requests
                    )
                )
                data["mcpUrlInteraction"] = {
                    "promptSubmitted": url_submitted,
                    "urlVisible": url_visible,
                    "urlRendered": mcp_url_rendered,
                    "command": url_command,
                    "replyError": url_reply_error,
                    "replyVisible": url_reply_visible,
                    "providerRequests": url_requests[:4],
                }

                # Legacy enum schema is blocked in the shared UI; Cancel still
                # resolves the MRTR request and the tool completes.
                legacy_frame_start = len(ws_frames)
                legacy_provider_before = len(seed_requests)
                legacy_submitted = send_prompt_only("MCP_CANCEL_PROMPT legacy form")
                legacy_visible = False
                legacy_blocked = False
                legacy_submit_sent_command = True
                legacy_cancel_visible = False
                legacy_cancel_cmd_ok = False
                legacy_reply_error = ""
                legacy_command = None
                if legacy_submitted:
                    try:
                        wait_text(page, "Legacy enum form", timeout=30000)
                        legacy_visible = True
                    except Exception:
                        legacy_visible = False
                    page.wait_for_timeout(150)
                    body_legacy = page.locator("body").inner_text()
                    page.screenshot(path=str(screenshot_dir / "mcp-legacy.png"))
                    if legacy_visible:
                        legacy_submit_start = len(ws_frames)
                        legacy_submit_box = page.get_by_role("button", name="Submit", exact=True).bounding_box()
                        if legacy_submit_box:
                            page.mouse.click(
                                legacy_submit_box["x"] + legacy_submit_box["width"] / 2,
                                legacy_submit_box["y"] + legacy_submit_box["height"] / 2,
                            )
                        try:
                            wait_text(page, "MCP form schema is unsupported", timeout=10000)
                            legacy_blocked = True
                        except Exception:
                            legacy_blocked = False
                        page.wait_for_timeout(200)
                        legacy_submit_sent = parse_frames([
                            entry for entry in ws_frames[legacy_submit_start:]
                            if entry.get("direction") == "sent"
                        ])
                        legacy_submit_sent_command = any(
                            isinstance(frame, dict) and frame.get("method") == "ResolvePromptForTab"
                            for frame in legacy_submit_sent
                        )
                        legacy_cancel_box = page.get_by_role("button", name="Cancel", exact=True).bounding_box()
                        if legacy_cancel_box:
                            page.mouse.click(
                                legacy_cancel_box["x"] + legacy_cancel_box["width"] / 2,
                                legacy_cancel_box["y"] + legacy_cancel_box["height"] / 2,
                            )
                            legacy_cancel_visible = True
                        try:
                            wait_text(page, "MCP_CANCEL_DONE", timeout=30000)
                        except Exception:
                            pass
                        page.wait_for_timeout(150)
                        body_legacy_reply = page.locator("body").inner_text()
                        legacy_reply_visible = (
                            "MCP_CANCEL_DONE" in body_legacy_reply
                            and "legacy-elicitation:cancel" in body_legacy_reply
                        )
                        page.screenshot(path=str(screenshot_dir / "mcp-legacy-cancel.png"))
                    else:
                        legacy_reply_visible = False
                    legacy_sent = parse_frames([
                        entry for entry in ws_frames[legacy_frame_start:]
                        if entry.get("direction") == "sent"
                    ])
                    legacy_received = parse_frames([
                        entry for entry in ws_frames[legacy_frame_start:]
                        if entry.get("direction") == "received"
                    ])
                    legacy_resolves = [
                        frame for frame in legacy_sent
                        if isinstance(frame, dict) and frame.get("method") == "ResolvePromptForTab"
                    ]
                    legacy_command = legacy_resolves[0] if len(legacy_resolves) == 1 else None
                    if legacy_command is not None:
                        legacy_args = legacy_command.get("args")
                        if isinstance(legacy_args, list) and len(legacy_args) == 6:
                            legacy_answer = legacy_args[5] if isinstance(legacy_args[5], dict) else {}
                            legacy_reply = next((
                                frame for frame in legacy_received
                                if isinstance(frame, dict) and frame.get("id") == legacy_command.get("id")
                            ), None)
                            if isinstance(legacy_reply, dict) and "error" in legacy_reply:
                                err = legacy_reply.get("error")
                                legacy_reply_error = str(err.get("message", "")) if isinstance(err, dict) else str(err)
                            legacy_cancel_cmd_ok = (
                                legacy_args[0] == new_session_tab_arg
                                and bool(legacy_args[1])
                                and bool(legacy_args[2])
                                and bool(legacy_args[3])
                                and legacy_args[4] == "mcp"
                                and legacy_answer.get("action") == "cancel"
                                and legacy_answer.get("content") is None
                                and not legacy_reply_error
                            )
                legacy_requests = [
                    request for request in seed_requests[legacy_provider_before:]
                    if str(request.get("kind", "")).startswith("mcp_cancel")
                ]
                checks["mcp_legacy_schema_blocks_accept_and_cancel_completes"] = (
                    legacy_submitted
                    and legacy_visible
                    and "Unsupported MCP form schema" in body_legacy
                    and legacy_blocked
                    and not legacy_submit_sent_command
                    and legacy_cancel_visible
                    and legacy_cancel_cmd_ok
                    and legacy_reply_visible
                    and any(
                        request.get("kind") == "mcp_cancel_call" and request.get("authorized")
                        for request in legacy_requests
                    )
                    and any(
                        request.get("kind") == "mcp_cancel_done" and request.get("authorized")
                        for request in legacy_requests
                    )
                )
                data["mcpLegacyInteraction"] = {
                    "promptSubmitted": legacy_submitted,
                    "formVisible": legacy_visible,
                    "unsupportedShown": "Unsupported MCP form schema" in body_legacy,
                    "blockedSubmit": legacy_blocked,
                    "submitSentCommand": legacy_submit_sent_command,
                    "cancelClicked": legacy_cancel_visible,
                    "command": legacy_command,
                    "replyError": legacy_reply_error,
                    "replyVisible": legacy_reply_visible,
                    "providerRequests": legacy_requests[:4],
                }
            else:
                checks["mcp_url_elicitation_decline_completes"] = False
                checks["mcp_legacy_schema_blocks_accept_and_cancel_completes"] = False
            # Plugins page lists MCP servers and toggles them through the real service.
            plugins_nav_box = page.get_by_role("button", name="Plugins", exact=True).bounding_box()
            mcp_servers_clicked = False
            mcp_servers_visible = False
            mcp_servers_disable = False
            mcp_servers_enable = False
            mcp_reconnect_clicked = False
            mcp_reconnect_done = False
            mcp_remove_clicked = False
            mcp_remove_confirm_visible = False
            mcp_remove_confirm_clicked = False
            mcp_remove_roundtrip = False
            mcp_remove_done = False
            mcp_add_clicked = False
            mcp_add_submitted = False
            mcp_add_roundtrip = False
            mcp_add_done = False
            mcp_edit_clicked = False
            mcp_edit_modified = False
            mcp_edit_submitted = False
            mcp_edit_roundtrip = False
            mcp_edit_done = False
            mcp_tools_clicked = False
            mcp_tools_visible = False
            mcp_tools_hidden = False
            mcp_clear_auth_clicked = False
            mcp_clear_auth_roundtrip = False
            mcp_clear_auth_done = False
            mcp_oauth_signin_clicked = False
            mcp_oauth_signin_roundtrip = False
            mcp_oauth_signin_done = False
            mcp_marketplace_toggle_clicked = False
            mcp_marketplace_search_clicked = False
            mcp_marketplace_search_done = False
            mcp_marketplace_install_clicked = False
            mcp_marketplace_install_roundtrip = False
            mcp_marketplace_install_done = False
            mcp_marketplace_cached_search_done = False
            mcp_marketplace_cached_fail_done = False
            mcp_servers_commands_ok = False
            mcp_servers_frame_start = len(ws_frames)
            if plugins_nav_box:
                page.mouse.click(
                    plugins_nav_box["x"] + plugins_nav_box["width"] / 2,
                    plugins_nav_box["y"] + plugins_nav_box["height"] / 2,
                )
                mcp_servers_clicked = True
                try:
                    wait_text(page, "MCP servers", timeout=20000)
                    wait_text(page, "wp14elicit · stdio", timeout=20000)
                    mcp_servers_visible = True
                except Exception:
                    mcp_servers_visible = False
                page.wait_for_timeout(150)
                page.screenshot(path=str(screenshot_dir / "mcp-servers.png"))
                if mcp_servers_visible:
                    disable_box = page.get_by_role("button", name="Disable wp14elicit", exact=True).first.bounding_box()
                    if disable_box:
                        page.mouse.click(
                            disable_box["x"] + disable_box["width"] / 2,
                            disable_box["y"] + disable_box["height"] / 2,
                        )
                        mcp_servers_disable = wait_until(
                            lambda: (
                                "MCP server wp14elicit disabled" in page.locator("body").inner_text()
                                and page.get_by_role("button", name="Enable wp14elicit", exact=True).count() > 0
                            ),
                            timeout=20,
                        )
                    page.wait_for_timeout(150)
                    page.screenshot(path=str(screenshot_dir / "mcp-servers-disabled.png"))
                    enable_box = page.get_by_role("button", name="Enable wp14elicit", exact=True).first.bounding_box()
                    if enable_box:
                        page.mouse.click(
                            enable_box["x"] + enable_box["width"] / 2,
                            enable_box["y"] + enable_box["height"] / 2,
                        )
                        mcp_servers_enable = wait_until(
                            lambda: (
                                "MCP server wp14elicit enabled" in page.locator("body").inner_text()
                                and page.get_by_role("button", name="Disable wp14elicit", exact=True).count() > 0
                            ),
                            timeout=20,
                        )
                    page.wait_for_timeout(150)
                    page.screenshot(path=str(screenshot_dir / "mcp-servers-enabled.png"))
                    reconnect_box = page.get_by_role("button", name="Reconnect wp14elicit", exact=True).first.bounding_box()
                    if reconnect_box:
                        page.mouse.click(
                            reconnect_box["x"] + reconnect_box["width"] / 2,
                            reconnect_box["y"] + reconnect_box["height"] / 2,
                        )
                        mcp_reconnect_clicked = True
                        mcp_reconnect_done = wait_until(
                            lambda: (
                                "MCP server wp14elicit reconnected" in page.locator("body").inner_text()
                                and page.get_by_role("button", name="Reconnect wp14elicit", exact=True).count() > 0
                            ),
                            timeout=30,
                        )
                    page.wait_for_timeout(150)
                    page.screenshot(path=str(screenshot_dir / "mcp-servers-reconnected.png"))
                    remove_box = page.get_by_role("button", name="Remove wp14elicit", exact=True).first.bounding_box()
                    if remove_box:
                        page.mouse.click(
                            remove_box["x"] + remove_box["width"] / 2,
                            remove_box["y"] + remove_box["height"] / 2,
                        )
                        mcp_remove_clicked = True
                        mcp_remove_confirm_visible = wait_until(
                            lambda: (
                                "Confirm remove MCP server wp14elicit" in page.locator("body").inner_text()
                                and page.get_by_role(
                                    "button", name="Confirm remove wp14elicit", exact=True
                                ).count() > 0
                            ),
                            timeout=10,
                        )
                    page.wait_for_timeout(150)
                    page.screenshot(path=str(screenshot_dir / "mcp-servers-confirm-remove.png"))
                    confirm_box = page.get_by_role(
                        "button", name="Confirm remove wp14elicit", exact=True
                    ).first.bounding_box()
                    if confirm_box:
                        page.mouse.click(
                            confirm_box["x"] + confirm_box["width"] / 2,
                            confirm_box["y"] + confirm_box["height"] / 2,
                        )
                        mcp_remove_confirm_clicked = True
                        mcp_remove_roundtrip = wait_until(
                            lambda: 'name = "wp14elicit"' not in (home / "config.toml").read_text(encoding="utf-8"),
                            timeout=30,
                        )
                        mcp_remove_done = wait_until(
                            lambda: (
                                "MCP server wp14elicit removed" in page.locator("body").inner_text()
                                and "wp14elicit · stdio" not in page.locator("body").inner_text()
                                and page.get_by_role(
                                    "button", name="Reconnect wp14elicit", exact=True
                                ).count() == 0
                            ),
                            timeout=30,
                        )
                    page.wait_for_timeout(150)
                    page.screenshot(path=str(screenshot_dir / "mcp-servers-removed.png"))
                    add_toggle_box = page.get_by_role(
                        "button", name="Open add MCP server form", exact=True
                    ).first.bounding_box()
                    if add_toggle_box:
                        page.mouse.click(
                            add_toggle_box["x"] + add_toggle_box["width"] / 2,
                            add_toggle_box["y"] + add_toggle_box["height"] / 2,
                        )
                        mcp_add_clicked = True
                        wait_until(
                            lambda: page.get_by_role(
                                "textbox", name="MCP server name", exact=True
                            ).count() > 0,
                            timeout=10,
                        )
                        for field_label, field_value in [
                            ("MCP server name", "wp14added"),
                            ("MCP server transport", "stdio"),
                            ("MCP server command", sys.executable),
                            ("MCP server args", str(mcp_server_path)),
                            ("MCP server env", '{"WP14_KEY":"one"}'),
                        ]:
                            field_box = page.get_by_role(
                                "textbox", name=field_label, exact=True
                            ).bounding_box()
                            if field_box:
                                page.mouse.click(
                                    field_box["x"] + field_box["width"] / 2,
                                    field_box["y"] + field_box["height"] / 2,
                                )
                                page.keyboard.type(field_value)
                        page.wait_for_timeout(100)
                        save_box = page.get_by_role(
                            "button", name="Save MCP server", exact=True
                        ).first.bounding_box()
                        if save_box:
                            page.mouse.click(
                                save_box["x"] + save_box["width"] / 2,
                                save_box["y"] + save_box["height"] / 2,
                            )
                            mcp_add_submitted = True
                            mcp_add_roundtrip = wait_until(
                                lambda: "wp14added" in (home / "config.toml").read_text(
                                    encoding="utf-8"
                                ),
                                timeout=30,
                            )
                            mcp_add_done = wait_until(
                                lambda: (
                                    "MCP server wp14added added" in page.locator("body").inner_text()
                                    and "wp14added · stdio" in page.locator("body").inner_text()
                                    and "Env: WP14_KEY" in page.locator("body").inner_text()
                                ),
                                timeout=30,
                            )
                    page.wait_for_timeout(150)
                    page.screenshot(path=str(screenshot_dir / "mcp-servers-added.png"))
                    if mcp_add_done:
                        edit_box = page.get_by_role(
                            "button", name="Edit wp14added", exact=True
                        ).first.bounding_box()
                        if edit_box:
                            page.mouse.click(
                                edit_box["x"] + edit_box["width"] / 2,
                                edit_box["y"] + edit_box["height"] / 2,
                            )
                            mcp_edit_clicked = True
                            wait_until(
                                lambda: (
                                    "Editing MCP server wp14added" in page.locator("body").inner_text()
                                    and page.get_by_role(
                                        "textbox", name="MCP server args", exact=True
                                    ).count() > 0
                                ),
                                timeout=10,
                            )
                            args_box = page.get_by_role(
                                "textbox", name="MCP server args", exact=True
                            ).bounding_box()
                            if args_box:
                                page.mouse.click(
                                    args_box["x"] + args_box["width"] / 2,
                                    args_box["y"] + args_box["height"] / 2,
                                )
                                page.keyboard.press("Meta+A")
                                page.keyboard.press("Backspace")
                                page.keyboard.type(f"{mcp_server_path} --edited")
                                mcp_edit_modified = True
                            env_box = page.get_by_role(
                                "textbox", name="MCP server env", exact=True
                            ).bounding_box()
                            if env_box:
                                page.mouse.click(
                                    env_box["x"] + env_box["width"] / 2,
                                    env_box["y"] + env_box["height"] / 2,
                                )
                                page.keyboard.type('{"WP14_KEY":"two","WP14_SECOND":"x"}')
                            page.wait_for_timeout(100)
                            page.screenshot(path=str(screenshot_dir / "mcp-servers-editing.png"))
                            save_edit_box = page.get_by_role(
                                "button", name="Save MCP server", exact=True
                            ).first.bounding_box()
                            if save_edit_box:
                                page.mouse.click(
                                    save_edit_box["x"] + save_edit_box["width"] / 2,
                                    save_edit_box["y"] + save_edit_box["height"] / 2,
                                )
                                mcp_edit_submitted = True
                                mcp_edit_roundtrip = wait_until(
                                    lambda: (
                                        "--edited" in (home / "config.toml").read_text(encoding="utf-8")
                                        and "WP14_SECOND"
                                        in (home / "config.toml").read_text(encoding="utf-8")
                                        and '\"two\"' in (home / "config.toml").read_text(encoding="utf-8")
                                    ),
                                    timeout=30,
                                )
                                mcp_edit_done = wait_until(
                                    lambda: (
                                        "MCP server wp14added updated" in page.locator("body").inner_text()
                                        and "wp14added · stdio" in page.locator("body").inner_text()
                                        and "Env: WP14_KEY,WP14_SECOND"
                                        in page.locator("body").inner_text()
                                    ),
                                    timeout=30,
                                )
                        page.wait_for_timeout(150)
                        page.screenshot(path=str(screenshot_dir / "mcp-servers-edited.png"))
                        if mcp_edit_done:
                            tools_box = page.get_by_role(
                                "button", name="Show tools wp14added", exact=True
                            ).first.bounding_box()
                            if tools_box:
                                page.mouse.click(
                                    tools_box["x"] + tools_box["width"] / 2,
                                    tools_box["y"] + tools_box["height"] / 2,
                                )
                                mcp_tools_clicked = True
                                mcp_tools_visible = wait_until(
                                    lambda: (
                                        "Ask the user for document metadata"
                                        in page.locator("body").inner_text()
                                        and page.get_by_role(
                                            "button", name="Hide tools wp14added", exact=True
                                        ).count() > 0
                                    ),
                                    timeout=15,
                                )
                            page.wait_for_timeout(150)
                            page.screenshot(path=str(screenshot_dir / "mcp-servers-tools.png"))
                            hide_box = page.get_by_role(
                                "button", name="Hide tools wp14added", exact=True
                            ).first.bounding_box()
                            if hide_box:
                                page.mouse.click(
                                    hide_box["x"] + hide_box["width"] / 2,
                                    hide_box["y"] + hide_box["height"] / 2,
                                )
                                mcp_tools_hidden = wait_until(
                                    lambda: (
                                        "Ask the user for document metadata"
                                        not in page.locator("body").inner_text()
                                        and page.get_by_role(
                                            "button", name="Show tools wp14added", exact=True
                                        ).count() > 0
                                    ),
                                    timeout=15,
                                )
                        clear_auth_box = page.get_by_role(
                            "button", name="Clear auth wp14auth", exact=True
                        ).first.bounding_box()
                        if clear_auth_box:
                            page.mouse.click(
                                clear_auth_box["x"] + clear_auth_box["width"] / 2,
                                clear_auth_box["y"] + clear_auth_box["height"] / 2,
                            )
                            mcp_clear_auth_clicked = True
                            mcp_clear_auth_roundtrip = wait_until(
                                lambda: "fixture-token"
                                not in (home / "config.toml").read_text(encoding="utf-8"),
                                timeout=30,
                            )
                            mcp_clear_auth_done = wait_until(
                                lambda: (
                                    "MCP server wp14auth authentication cleared"
                                    in page.locator("body").inner_text()
                                    and "wp14auth · http" in page.locator("body").inner_text()
                                    and "Auth: configured"
                                    not in page.locator("body").inner_text()
                                ),
                                timeout=30,
                            )
                        page.wait_for_timeout(150)
                        page.screenshot(path=str(screenshot_dir / "mcp-servers-auth-cleared.png"))
                        oauth_signin_box = page.get_by_role(
                            "button", name="Sign in wp14oauth", exact=True
                        ).first.bounding_box()
                        if oauth_signin_box:
                            page.mouse.click(
                                oauth_signin_box["x"] + oauth_signin_box["width"] / 2,
                                oauth_signin_box["y"] + oauth_signin_box["height"] / 2,
                            )
                            mcp_oauth_signin_clicked = True
                            mcp_oauth_signin_done = wait_until(
                                lambda: (
                                    "MCP server wp14oauth authenticated"
                                    in page.locator("body").inner_text()
                                    and "wp14oauth · http · connected · tools 1"
                                    in page.locator("body").inner_text()
                                    and "Auth: required" not in page.locator("body").inner_text()
                                ),
                                timeout=45,
                            )
                            mcp_oauth_signin_roundtrip = wait_until(
                                lambda: (
                                    oauth_launch_log.exists()
                                    and oauth_state["tokenRequests"] == 1
                                    and oauth_state["authorizedRequests"] >= 1
                                    and "fixture-oauth-token"
                                    not in (home / "config.toml").read_text(encoding="utf-8")
                                ),
                                timeout=15,
                            )
                        page.wait_for_timeout(150)
                        page.screenshot(path=str(screenshot_dir / "mcp-servers-oauth-signed-in.png"))
                        marketplace_toggle = page.get_by_role(
                            "button", name="Open MCP marketplace", exact=True
                        ).first.bounding_box()
                        if marketplace_toggle:
                            page.mouse.click(
                                marketplace_toggle["x"] + marketplace_toggle["width"] / 2,
                                marketplace_toggle["y"] + marketplace_toggle["height"] / 2,
                            )
                            mcp_marketplace_toggle_clicked = True
                            wait_until(
                                lambda: page.get_by_role(
                                    "textbox", name="MCP marketplace search", exact=True
                                ).count() > 0,
                                timeout=10,
                            )
                            market_query_box = page.get_by_role(
                                "textbox", name="MCP marketplace search", exact=True
                            ).bounding_box()
                            if market_query_box:
                                page.mouse.click(
                                    market_query_box["x"] + market_query_box["width"] / 2,
                                    market_query_box["y"] + market_query_box["height"] / 2,
                                )
                                page.keyboard.type("wp14")
                            market_search_box = page.get_by_role(
                                "button", name="Search MCP marketplace", exact=True
                            ).first.bounding_box()
                            if market_search_box:
                                page.mouse.click(
                                    market_search_box["x"] + market_search_box["width"] / 2,
                                    market_search_box["y"] + market_search_box["height"] / 2,
                                )
                                mcp_marketplace_search_clicked = True
                                mcp_marketplace_search_done = wait_until(
                                    lambda: (
                                        "io.example/wp14market" in page.locator("body").inner_text()
                                        and "WP14 Market" in page.locator("body").inner_text()
                                        and "Marketplace warning:" not in page.locator("body").inner_text()
                                    ),
                                    timeout=30,
                                )
                            page.wait_for_timeout(150)
                            page.screenshot(path=str(screenshot_dir / "mcp-marketplace.png"))
                            market_install_box = page.get_by_role(
                                "button", name="Install marketplace wp14market", exact=True
                            ).first.bounding_box()
                            if market_install_box:
                                page.mouse.click(
                                    market_install_box["x"] + market_install_box["width"] / 2,
                                    market_install_box["y"] + market_install_box["height"] / 2,
                                )
                                mcp_marketplace_install_clicked = True
                                mcp_marketplace_install_roundtrip = wait_until(
                                    lambda: "wp14market"
                                    in (home / "config.toml").read_text(encoding="utf-8"),
                                    timeout=30,
                                )
                                mcp_marketplace_install_done = wait_until(
                                    lambda: (
                                        "MCP server wp14market added"
                                        in page.locator("body").inner_text()
                                        and "wp14market · http"
                                        in page.locator("body").inner_text()
                                    ),
                                    timeout=30,
                                )
                            page.wait_for_timeout(150)
                            page.screenshot(path=str(screenshot_dir / "mcp-marketplace-installed.png"))
                            cached_toggle = page.get_by_role(
                                "button", name="Open MCP marketplace", exact=True
                            ).first.bounding_box()
                            if cached_toggle:
                                page.mouse.click(
                                    cached_toggle["x"] + cached_toggle["width"] / 2,
                                    cached_toggle["y"] + cached_toggle["height"] / 2,
                                )
                                wait_until(
                                    lambda: page.get_by_role(
                                        "textbox", name="MCP marketplace search", exact=True
                                    ).count() > 0,
                                    timeout=10,
                                )
                                cached_query = page.get_by_role(
                                    "textbox", name="MCP marketplace search", exact=True
                                ).bounding_box()
                                if cached_query:
                                    page.mouse.click(
                                        cached_query["x"] + cached_query["width"] / 2,
                                        cached_query["y"] + cached_query["height"] / 2,
                                    )
                                    page.keyboard.press("Meta+A")
                                    page.keyboard.press("Backspace")
                                    page.keyboard.type("cached")
                                cached_search = page.get_by_role(
                                    "button", name="Search MCP marketplace", exact=True
                                ).first.bounding_box()
                                if cached_search:
                                    page.mouse.click(
                                        cached_search["x"] + cached_search["width"] / 2,
                                        cached_search["y"] + cached_search["height"] / 2,
                                    )
                                    mcp_marketplace_cached_search_done = wait_until(
                                        lambda: (
                                            "io.example/cached" in page.locator("body").inner_text()
                                            and "Cached Server" in page.locator("body").inner_text()
                                            and "Marketplace warning:"
                                            in page.locator("body").inner_text()
                                            and page.get_by_role(
                                                "button",
                                                name="Install marketplace wp14cached",
                                                exact=True,
                                            ).count() > 0
                                        ),
                                        timeout=30,
                                    )
                                page.wait_for_timeout(150)
                                page.screenshot(path=str(screenshot_dir / "mcp-marketplace-cached.png"))
                                cached_install_box = page.get_by_role(
                                    "button", name="Install marketplace wp14cached", exact=True
                                ).first.bounding_box()
                                if cached_install_box:
                                    page.mouse.click(
                                        cached_install_box["x"] + cached_install_box["width"] / 2,
                                        cached_install_box["y"] + cached_install_box["height"] / 2,
                                    )
                                    mcp_marketplace_cached_fail_done = wait_until(
                                        lambda: (
                                            "MCP marketplace io.example/cached resolve failed:"
                                            in page.locator("body").inner_text()
                                            and "wp14cached"
                                            not in (home / "config.toml").read_text(encoding="utf-8")
                                            and "MCP server wp14cached added"
                                            not in page.locator("body").inner_text()
                                        ),
                                        timeout=30,
                                    )
                                page.wait_for_timeout(150)
                                page.screenshot(
                                    path=str(screenshot_dir / "mcp-marketplace-cached-failed.png")
                                )
                mcp_servers_frames = parse_frames([
                    entry for entry in ws_frames[mcp_servers_frame_start:]
                    if entry.get("direction") == "sent"
                ])
                set_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "SetMCPServerEnabled"
                ]
                list_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "MCPServers"
                ]
                reconnect_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "ReconnectMCPServer"
                ]
                remove_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "RemoveMCPServer"
                ]
                marketplace_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "MCPMarketplace"
                ]
                marketplace_resolve_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "MCPMarketplaceResolve"
                ]
                marketplace_install_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict)
                    and frame.get("method") == "InstallMCPServer"
                    and isinstance(frame.get("args"), list)
                    and frame["args"]
                    and isinstance(frame["args"][0], dict)
                    and frame["args"][0].get("name") == "wp14market"
                ]
                add_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict)
                    and frame.get("method") == "InstallMCPServer"
                    and isinstance(frame.get("args"), list)
                    and frame["args"]
                    and isinstance(frame["args"][0], dict)
                    and frame["args"][0].get("name") == "wp14added"
                ]
                add_input = (
                    add_commands[0].get("args", [{}])[0]
                    if len(add_commands) == 1 and isinstance(add_commands[0].get("args"), list)
                    else {}
                )
                update_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "UpdateMCPServer"
                ]
                update_args = (
                    update_commands[0].get("args", [])
                    if len(update_commands) == 1 and isinstance(update_commands[0].get("args"), list)
                    else []
                )
                update_input = update_args[1] if len(update_args) == 2 and isinstance(update_args[1], dict) else {}
                market_install_input = (
                    marketplace_install_commands[0].get("args", [{}])[0]
                    if len(marketplace_install_commands) == 1
                    and isinstance(marketplace_install_commands[0].get("args"), list)
                    else {}
                )
                clear_auth_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "ClearMCPServerAuthentication"
                ]
                authenticate_commands = [
                    frame for frame in mcp_servers_frames
                    if isinstance(frame, dict) and frame.get("method") == "AuthenticateMCPServer"
                ]
                oauth_browser_record = {}
                if oauth_launch_log.exists():
                    launch_lines = [
                        line for line in oauth_launch_log.read_text(encoding="utf-8").splitlines()
                        if line.strip()
                    ]
                    if launch_lines:
                        try:
                            oauth_browser_record = json.loads(launch_lines[-1])
                        except Exception:
                            oauth_browser_record = {}
                with oauth_lock:
                    oauth_snapshot = dict(oauth_state)
                mcp_servers_commands_ok = (
                    len(set_commands) == 2
                    and set_commands[0].get("args") == ["wp14elicit", False]
                    and set_commands[1].get("args") == ["wp14elicit", True]
                    and len(reconnect_commands) == 1
                    and reconnect_commands[0].get("args") == ["wp14elicit"]
                    and len(remove_commands) == 1
                    and remove_commands[0].get("args") == ["wp14elicit"]
                    and len(add_commands) == 1
                    and add_input.get("name") == "wp14added"
                    and add_input.get("transport") == "stdio"
                    and add_input.get("command") == sys.executable
                    and add_input.get("args") == [str(mcp_server_path)]
                    and add_input.get("url") == ""
                    and add_input.get("env") == {"WP14_KEY": "one"}
                    and add_input.get("headers") is None
                    and len(update_commands) == 1
                    and len(update_args) == 2
                    and update_args[0] == "wp14added"
                    and update_input.get("name") == "wp14added"
                    and update_input.get("transport") == "stdio"
                    and update_input.get("command") == sys.executable
                    and update_input.get("args") == [str(mcp_server_path), "--edited"]
                    and update_input.get("url") == ""
                    and update_input.get("env") == {"WP14_KEY": "two", "WP14_SECOND": "x"}
                    and update_input.get("headers") is None
                    and len(clear_auth_commands) == 1
                    and clear_auth_commands[0].get("args") == ["wp14auth"]
                    and len(marketplace_commands) == 2
                    and marketplace_commands[0].get("args") == ["wp14"]
                    and marketplace_commands[1].get("args") == ["cached"]
                    and len(marketplace_resolve_commands) == 2
                    and marketplace_resolve_commands[0].get("args") == ["io.example/wp14market"]
                    and marketplace_resolve_commands[1].get("args") == ["io.example/cached"]
                    and len(marketplace_install_commands) == 1
                    and market_install_input.get("name") == "wp14market"
                    and market_install_input.get("transport") == "http"
                    and market_install_input.get("command") == ""
                    and market_install_input.get("args") == []
                    and market_install_input.get("url") == market_mcp_url
                    and market_install_input.get("env") is None
                    and market_install_input.get("headers") is None
                    and len(list_commands) >= 9
                )
                data["mcpServers"] = {
                    "clicked": mcp_servers_clicked,
                    "visible": mcp_servers_visible,
                    "disabled": mcp_servers_disable,
                    "enabled": mcp_servers_enable,
                    "reconnectClicked": mcp_reconnect_clicked,
                    "reconnected": mcp_reconnect_done,
                    "removeClicked": mcp_remove_clicked,
                    "removeConfirmVisible": mcp_remove_confirm_visible,
                    "removeConfirmClicked": mcp_remove_confirm_clicked,
                    "removeRoundtrip": mcp_remove_roundtrip,
                    "removed": mcp_remove_done,
                    "addClicked": mcp_add_clicked,
                    "addSubmitted": mcp_add_submitted,
                    "addRoundtrip": mcp_add_roundtrip,
                    "added": mcp_add_done,
                    "editClicked": mcp_edit_clicked,
                    "editModified": mcp_edit_modified,
                    "editSubmitted": mcp_edit_submitted,
                    "editRoundtrip": mcp_edit_roundtrip,
                    "edited": mcp_edit_done,
                    "toolsClicked": mcp_tools_clicked,
                    "toolsVisible": mcp_tools_visible,
                    "toolsHidden": mcp_tools_hidden,
                    "clearAuthClicked": mcp_clear_auth_clicked,
                    "clearAuthRoundtrip": mcp_clear_auth_roundtrip,
                    "clearAuthDone": mcp_clear_auth_done,
                    "oauthSignInClicked": mcp_oauth_signin_clicked,
                    "oauthSignInRoundtrip": mcp_oauth_signin_roundtrip,
                    "oauthSignInDone": mcp_oauth_signin_done,
                    "oauthBrowser": {
                        "path": oauth_browser_record.get("path"),
                        "method": oauth_browser_record.get("method"),
                        "resource": oauth_browser_record.get("resource"),
                        "hasChallenge": bool(oauth_browser_record.get("challenge")),
                    },
                    "oauthFixture": {
                        "registeredRedirect": oauth_snapshot.get("registeredRedirect", ""),
                        "tokenRequests": oauth_snapshot.get("tokenRequests", 0),
                        "authorizedRequests": oauth_snapshot.get("authorizedRequests", 0),
                    },
                    "authenticateCommands": authenticate_commands[:2],
                    "marketplaceToggleClicked": mcp_marketplace_toggle_clicked,
                    "marketplaceSearchClicked": mcp_marketplace_search_clicked,
                    "marketplaceSearchDone": mcp_marketplace_search_done,
                    "marketplaceInstallClicked": mcp_marketplace_install_clicked,
                    "marketplaceInstallRoundtrip": mcp_marketplace_install_roundtrip,
                    "marketplaceInstallDone": mcp_marketplace_install_done,
                    "marketplaceCachedSearchDone": mcp_marketplace_cached_search_done,
                    "marketplaceCachedFailDone": mcp_marketplace_cached_fail_done,
                    "setCommands": set_commands[:4],
                    "reconnectCommands": reconnect_commands[:2],
                    "removeCommands": remove_commands[:2],
                    "addCommands": add_commands[:2],
                    "updateCommands": update_commands[:2],
                    "clearAuthCommands": clear_auth_commands[:2],
                    "marketplaceCommands": marketplace_commands[:4],
                    "marketplaceResolveCommands": marketplace_resolve_commands[:4],
                    "marketplaceInstallCommands": marketplace_install_commands[:2],
                    "listRequests": len(list_commands),
                }
            checks["mcp_servers_list_and_toggle_complete"] = (
                mcp_servers_clicked
                and mcp_servers_visible
                and mcp_servers_disable
                and mcp_servers_enable
                and mcp_servers_commands_ok
            )
            checks["mcp_server_reconnect_and_remove_complete"] = (
                mcp_reconnect_clicked
                and mcp_reconnect_done
                and mcp_remove_clicked
                and mcp_remove_confirm_visible
                and mcp_remove_confirm_clicked
                and mcp_remove_roundtrip
                and mcp_remove_done
            )
            checks["mcp_server_add_complete"] = (
                mcp_add_clicked
                and mcp_add_submitted
                and mcp_add_roundtrip
                and mcp_add_done
            )
            checks["mcp_server_edit_complete"] = (
                mcp_edit_clicked
                and mcp_edit_modified
                and mcp_edit_submitted
                and mcp_edit_roundtrip
                and mcp_edit_done
            )
            checks["mcp_server_tool_details_complete"] = (
                mcp_tools_clicked and mcp_tools_visible and mcp_tools_hidden
            )
            checks["mcp_server_clear_auth_complete"] = (
                mcp_clear_auth_clicked
                and mcp_clear_auth_roundtrip
                and mcp_clear_auth_done
            )
            checks["mcp_server_oauth_sign_in_complete"] = (
                mcp_oauth_signin_clicked
                and mcp_oauth_signin_roundtrip
                and mcp_oauth_signin_done
                and len(authenticate_commands) == 1
                and authenticate_commands[0].get("args") == ["wp14oauth"]
                and oauth_browser_record.get("path") == "/authorize"
                and oauth_browser_record.get("method") == "S256"
                and oauth_browser_record.get("resource") == oauth_mcp_url
                and bool(oauth_browser_record.get("challenge"))
                and oauth_snapshot.get("tokenRequests") == 1
                and oauth_snapshot.get("authorizedRequests", 0) >= 1
                and oauth_snapshot.get("registeredRedirect", "").startswith("http://127.0.0.1:")
            )
            checks["mcp_marketplace_search_install_complete"] = (
                mcp_marketplace_toggle_clicked
                and mcp_marketplace_search_clicked
                and mcp_marketplace_search_done
                and mcp_marketplace_install_clicked
                and mcp_marketplace_install_roundtrip
                and mcp_marketplace_install_done
            )
            checks["mcp_marketplace_cached_install_fails_closed"] = (
                mcp_marketplace_cached_search_done and mcp_marketplace_cached_fail_done
            )
            second_exit = stop_service()
            checks["clean_service_shutdowns"] = first_exit == 0 and second_exit == 0
            data["secondShutdownExit"] = second_exit
            browser.close()

        # Redact ephemeral credentials from persisted service logs.
        all_logs = "".join(active.get("logs", []))
        for secret in (token, model_secret, active.get("token", "")):
            if isinstance(secret, str) and secret:
                all_logs = all_logs.replace(secret, "[redacted]")
        (evidence / "service.log").write_text(all_logs, encoding="utf-8")
        (evidence / "ws-frames.json").write_text(
            json.dumps({"frames": ws_frames}, ensure_ascii=False, indent=2) + "\n",
            encoding="utf-8",
        )
        safe_requests = []
        for url in requests_seen:
            parsed = urllib.parse.urlparse(url)
            safe_requests.append(urllib.parse.urlunparse(parsed._replace(fragment="")))
        data["requests"] = safe_requests[:80]
        data["consoleWarnings"] = [line for line in console if line.split(" ", 1)[-1].startswith(("warning", "error"))][:20]
        data["binarySha256"] = sha256_file(binary)
        data["wasmSha256"] = sha256_file(dist / "app_bg.wasm")
    except Exception as error:
        errors.append(str(error))
        checks.setdefault("no_uncaught_driver_error", False)
        try:
            stop_service()
        except Exception:
            pass
        data["driverError"] = str(error)
    finally:
        try:
            stop_service()
        except Exception:
            pass
        try:
            provider.shutdown()
            provider.server_close()
        except Exception:
            pass
        try:
            oauth_mcp.shutdown()
            oauth_mcp.server_close()
        except Exception:
            pass

    passed = bool(checks) and all(checks.values())
    result = {
        "scenario": "WP-14-workbench-real-service",
        "browser": args.browser,
        "checks": checks,
        "passed": passed,
        "data": data,
        "pageErrors": errors,
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if passed else 1


if __name__ == "__main__":
    raise SystemExit(main())
