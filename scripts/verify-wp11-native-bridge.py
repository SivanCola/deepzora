#!/usr/bin/env python3
"""Verify the Rust native desktop bridge, real-window smoke and approval turns."""
from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

SUMMARY_TEXT = "# WP-11 summary\n\nApproved write from the Rust workbench host turn.\n"
DENIED_CONTENT = "this denied write must never reach disk\n"
REPLY = "WP11_TURN_DONE"

CHECKS: dict[str, dict[str, object]] = {}
LOGS: list[str] = []


def record(name: str, ok: bool, detail: object = "") -> bool:
    CHECKS[name] = {"ok": bool(ok), "detail": detail}
    line = f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}"
    LOGS.append(line)
    print(line, flush=True)
    return bool(ok)


def contract_facts(repo: Path) -> tuple[int, str]:
    contract = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
    protocol = int(re.search(r"PROTOCOL_VERSION: i64 = (\d+);", contract).group(1))
    digest = re.search(r'CONTRACT_DIGEST: &str = "([^"]+)";', contract).group(1)
    return protocol, digest


def write_json(path: Path, value: object) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def parse_last_json(stdout: str) -> dict[str, object]:
    for line in reversed(stdout.splitlines()):
        line = line.strip()
        if not line:
            continue
        try:
            parsed = json.loads(line)
        except Exception:
            continue
        if isinstance(parsed, dict):
            return parsed
    return {}


def base_env(home: Path, extra: dict[str, str] | None = None) -> dict[str, str]:
    env = {key: value for key, value in os.environ.items() if not key.startswith("DEEPZORA_")}
    env.update(
        {
            "HOME": str(home / "user"),
            "USERPROFILE": str(home / "user"),
            "DEEPZORA_HOME": str(home),
            "DEEPZORA_STATE_HOME": str(home / "state"),
            "DEEPZORA_CACHE_HOME": str(home / "cache"),
            "XDG_CONFIG_HOME": str(home / "xdg-config"),
            "XDG_CACHE_HOME": str(home / "xdg-cache"),
        }
    )
    if extra:
        env.update(extra)
    return env


def prepare_dirs(home: Path) -> None:
    for name in ("", "state", "cache", "user", "xdg-config", "xdg-cache"):
        (home / name).mkdir(parents=True, exist_ok=True)


def write_plugins_fixture(home: Path) -> None:
    plugin_root = home / "plugins" / "wp11-native-plugin"
    (plugin_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
    (plugin_root / "skills" / "plan").mkdir(parents=True, exist_ok=True)
    (plugin_root / "skills" / "plan" / "SKILL.md").write_text(
        "---\ndescription: WP-11 native host plugin fixture\n---\nbody\n", encoding="utf-8"
    )
    (plugin_root / ".codex-plugin" / "plugin.json").write_text(
        json.dumps(
            {
                "name": "wp11-native-plugin",
                "version": "2.0.0",
                "description": "WP-11 native host plugin fixture",
                "skills": "./skills/",
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    scheduler_root = home / "plugins" / "scheduler"
    (scheduler_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
    (scheduler_root / "skills").mkdir(parents=True, exist_ok=True)
    (scheduler_root / ".codex-plugin" / "plugin.json").write_text(
        json.dumps(
            {
                "name": "scheduler",
                "version": "0.1.0",
                "description": "WP-11 official module fixture",
                "skills": "./skills/",
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    (home / "plugin-packages.json").write_text(
        json.dumps(
            {
                "version": 1,
                "plugins": [
                    {
                        "name": "wp11-native-plugin",
                        "root": "plugins/wp11-native-plugin",
                        "version": "2.0.0",
                        "description": "WP-11 native host plugin fixture",
                        "manifestKind": "codex",
                        "enabled": True,
                    },
                    {
                        "name": "scheduler",
                        "source": "plugincenter:official/scheduler",
                        "root": "plugins/scheduler",
                        "version": "0.1.0",
                        "description": "WP-11 official module fixture",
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
    (home / "plugin-center.lock.json").write_text(
        json.dumps(
            {
                "version": 1,
                "entries": [
                    {
                        "descriptor": {
                            "schemaVersion": 1,
                            "id": "official/scheduler",
                            "name": "scheduler",
                            "version": "0.1.0",
                            "description": "WP-11 official module fixture",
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


def config_text(base_url: str = "http://127.0.0.1:9/v1", *, ask_write: bool = False) -> str:
    permissions = '[permissions]\nask = ["write_file"]\n' if ask_write else ""
    return (
        'default_model = "wp11/model"\n'
        "[desktop]\n"
        'language = "en"\n'
        "check_updates = false\n"
        "telemetry = false\n"
        "metrics = false\n"
        'theme = "dark"\n'
        'default_tool_approval_mode = "workspace-write"\n'
        + permissions
        + "[[providers]]\n"
        'name = "wp11"\n'
        'kind = "openai"\n'
        f'base_url = "{base_url}"\n'
        'models = ["model", "model2"]\n'
        'api_key_env = "WP11_MODEL_KEY"\n'
    )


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
                content = DENIED_CONTENT if denied else SUMMARY_TEXT
                emit(
                    {
                        "tool_calls": [
                            {
                                "index": 0,
                                "id": "wp11-bridge-write-" + ("deny" if denied else "allow"),
                                "type": "function",
                                "function": {
                                    "name": "write_file",
                                    "arguments": json.dumps({"path": path, "content": content}),
                                },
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


def build_binaries(repo: Path, tmp: Path, evidence: Path) -> tuple[Path, dict[str, bool]]:
    host_bin = tmp / "deepzora-desktop"
    go_build = subprocess.run(
        ["go", "build", "-o", str(host_bin), "./cmd/desktop"],
        cwd=repo / "desktop",
        env={**os.environ, "CGO_ENABLED": "0"},
        text=True,
        capture_output=True,
    )
    built = {"go-host": go_build.returncode == 0}
    record(
        "build-go-host",
        go_build.returncode == 0 and host_bin.exists(),
        go_build.stderr.strip()[-2000:],
    )
    cargo_env = {**os.environ, "CARGO_NET_OFFLINE": "true"}
    for label, args in (
        ("workbench-bridge", ["-p", "deepzora-workbench-ui", "--example", "workbench_bridge"]),
        ("workbench-bridge-turn", ["-p", "deepzora-workbench-ui", "--example", "workbench_bridge_turn"]),
        ("workbench-platform", ["-p", "deepzora-workbench-ui", "--example", "workbench_platform"]),
        ("deepzora-native", ["-p", "deepzora-desktop-app"]),
    ):
        build = subprocess.run(
            ["cargo", "build", "--offline", *args],
            cwd=repo / "desktop-rust",
            env=cargo_env,
            text=True,
            capture_output=True,
        )
        built[label] = build.returncode == 0
        record(f"build-{label}", build.returncode == 0, build.stderr.strip()[-2000:])
    (evidence / "build.log").write_text(
        "\n".join(LOGS) + "\n", encoding="utf-8"
    )
    return host_bin, built


def run_surfaces(repo: Path, host_bin: Path, tmp: Path, evidence: Path, protocol: int, digest: str) -> None:
    home = tmp / "surfaces-home"
    prepare_dirs(home)
    write_plugins_fixture(home)
    (home / "config.toml").write_text(config_text(), encoding="utf-8")
    example = repo / "desktop-rust/target/debug/examples/workbench_bridge"
    proc = subprocess.run(
        [str(example), str(host_bin), str(home)],
        cwd=repo,
        env=base_env(home, {"WP11_MODEL_KEY": "wp11-local-test-key"}),
        text=True,
        capture_output=True,
        timeout=180,
    )
    (evidence / "surfaces-stdout.txt").write_text(proc.stdout, encoding="utf-8")
    (evidence / "surfaces-stderr.txt").write_text(proc.stderr, encoding="utf-8")
    summary = parse_last_json(proc.stdout)
    write_json(evidence / "surfaces-summary.json", summary)
    hello = summary.get("hello") or {}
    initial = summary.get("initial") or {}
    plugins_initial = summary.get("pluginsInitial") or {}
    after_disable = summary.get("afterDisable") or {}
    after_remove = summary.get("afterRemove") or {}
    settings_initial = summary.get("settingsInitial") or {}
    settings_after = summary.get("settingsAfter") or {}
    terminal = summary.get("terminal") or {}
    diff_state = summary.get("diff") or {}
    updater = summary.get("updater") or {}
    input_state = summary.get("input") or {}
    post_turn = summary.get("postTurn") or {}
    stats = summary.get("stats") or {}
    shutdown = summary.get("shutdown") or {}
    reverse_calls = summary.get("reverseCalls") or []
    host_stderr = str(summary.get("stderr", ""))
    plugin_state = json.loads((home / "plugin-packages.json").read_text(encoding="utf-8"))
    center = json.loads((home / "plugin-center.lock.json").read_text(encoding="utf-8"))

    record("surfaces-exit-zero", proc.returncode == 0 and summary.get("ok") is True, {"exit": proc.returncode, "error": summary.get("error")})
    record(
        "surfaces-hello-contract",
        hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
        hello,
    )
    record(
        "surfaces-initial-workspace",
        initial.get("status") == "Connected · Deepzora dev"
        and isinstance(initial.get("activeTabId"), str)
        and bool(initial.get("activeTabId"))
        and "1 session(s)" in str(initial.get("workspaceSummary", "")),
        initial,
    )
    scheduler_initial = plugins_initial.get("scheduler") or {}
    record(
        "surfaces-plugins-initial",
        plugins_initial.get("plugins") == 2
        and plugins_initial.get("modules") == 2
        and scheduler_initial
        == {"id": "scheduler", "installed": True, "enabled": True, "source": "plugincenter:official/scheduler"},
        plugins_initial,
    )
    record(
        "surfaces-module-disable",
        (after_disable.get("scheduler") or {}).get("enabled") is False
        and (after_disable.get("scheduler") or {}).get("installed") is True
        and after_disable.get("pendingAction") is None,
        after_disable,
    )
    record(
        "surfaces-module-remove",
        (after_remove.get("scheduler") or {})
        == {"id": "scheduler", "installed": False, "enabled": False, "source": "missing"}
        and after_remove.get("renderedModules") is True,
        after_remove,
    )
    record(
        "surfaces-module-files",
        all(item.get("name") != "scheduler" for item in plugin_state.get("plugins", []))
        and "official/scheduler" in center.get("removed", []),
        {"plugins": [item.get("name") for item in plugin_state.get("plugins", [])], "removed": center.get("removed")},
    )
    record(
        "surfaces-settings-load",
        settings_initial.get("model") == "wp11/model"
        and settings_initial.get("approvalMode") == "workspace-write"
        and settings_initial.get("theme") == "dark"
        and settings_initial.get("source") is True
        and "wp11/model2" in (settings_initial.get("models") or []),
        settings_initial,
    )
    record(
        "surfaces-settings-writeback",
        settings_after.get("ok") is True
        and settings_after.get("theme") == "auto"
        and settings_after.get("status") == "Theme setting saved"
        and settings_after.get("surface") is True,
        settings_after,
    )
    terminal_initial = terminal.get("initial") or {}
    record(
        "surfaces-terminal-workspace",
        terminal_initial.get("loaded") is True
        and "zsh" in (terminal_initial.get("shellIds") or [])
        and terminal_initial.get("tabs") == 1,
        terminal_initial,
    )
    record(
        "surfaces-terminal-roundtrip",
        terminal.get("created") is True
        and isinstance(terminal.get("createdTab"), dict)
        and bool(terminal["createdTab"].get("id"))
        and terminal.get("typed") is True
        and terminal.get("commandDone") is True
        and any("BRIDGE_TERMINAL" in str(line) for line in terminal.get("lines") or [])
        and terminal.get("closeClicked") is True
        and terminal.get("closed") is True
        and terminal.get("tabsAfterClose") == 1,
        terminal,
    )
    record(
        "surfaces-diff-workspace",
        diff_state.get("ok") is True
        and diff_state.get("files") == 0
        and diff_state.get("status") == "No workspace changes",
        diff_state,
    )
    record(
        "surfaces-updater",
        updater.get("ok") is True
        and updater.get("status") == "up-to-date"
        and updater.get("channel") == "stable"
        and updater.get("version") == "dev"
        and updater.get("available") is False,
        updater,
    )
    record(
        "surfaces-input-submit",
        input_state.get("accepted") is True
        and input_state.get("typed") == "bridge-native"
        and input_state.get("submitted") == ["bridge-native"]
        and input_state.get("composerAfterSend") == ""
        and str(input_state.get("status", "")).startswith("Queued for ")
        and input_state.get("ok") is True,
        input_state,
    )
    record(
        "surfaces-events-and-notification",
        isinstance(post_turn.get("messages"), int)
        and post_turn["messages"] >= 2
        and post_turn.get("status") == "Turn failed"
        and isinstance(post_turn.get("notifications"), int)
        and post_turn["notifications"] >= 1,
        post_turn,
    )
    reverse_methods = [
        call.get("method") if isinstance(call, dict) else call for call in reverse_calls
    ]
    record(
        "surfaces-reverse-calls",
        "host/window.show" in reverse_methods
        and "host/window.unminimise" in reverse_methods
        and all(call.get("ok") is True for call in reverse_calls if isinstance(call, dict)),
        reverse_calls,
    )
    record(
        "surfaces-bridge-stats",
        stats.get("connected") is True
        and stats.get("errors") == 0
        and isinstance(stats.get("requests"), int)
        and stats["requests"] >= 15
        and isinstance(stats.get("events"), int)
        and stats["events"] >= 10,
        stats,
    )
    record(
        "surfaces-shutdown",
        shutdown.get("completed") is True
        and shutdown.get("outcome") == "success"
        and summary.get("hostExitCode") == 0
        and "ERROR" not in host_stderr
        and "panic" not in host_stderr,
        {"shutdown": shutdown, "hostExitCode": summary.get("hostExitCode")},
    )


def run_turn(repo: Path, host_bin: Path, tmp: Path, evidence: Path, protocol: int, digest: str) -> None:
    home = tmp / "turn-home"
    prepare_dirs(home)
    workspace = tmp / "turn-workspace"
    workspace.mkdir(parents=True, exist_ok=True)
    summary_path = workspace / "summary.md"
    denied_path = workspace / "denied.md"
    fixture = Fixture(summary_path, denied_path)
    server = ThreadingHTTPServer(("127.0.0.1", 0), make_handler(fixture))
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        (home / "config.toml").write_text(
            config_text(f"http://127.0.0.1:{server.server_address[1]}/v1", ask_write=True),
            encoding="utf-8",
        )
        (home / ".env").write_text("WP11_MODEL_KEY=fixture-only\n", encoding="utf-8")
        os.chmod(home / ".env", 0o600)
        example = repo / "desktop-rust/target/debug/examples/workbench_bridge_turn"
        proc = subprocess.run(
            [str(example), str(host_bin), str(home), str(workspace)],
            cwd=repo,
            env=base_env(home, {"WP11_MODEL_KEY": "fixture-only"}),
            text=True,
            capture_output=True,
            timeout=180,
        )
    finally:
        server.shutdown()
        server.server_close()
    (evidence / "turn-stdout.txt").write_text(proc.stdout, encoding="utf-8")
    (evidence / "turn-stderr.txt").write_text(proc.stderr, encoding="utf-8")
    summary = parse_last_json(proc.stdout)
    write_json(evidence / "turn-summary.json", summary)
    write_json(evidence / "turn-model-requests.json", fixture.requests)
    hello = summary.get("hello") or {}
    turn1 = summary.get("turn1") or {}
    turn2 = summary.get("turn2") or {}
    approval1 = turn1.get("approval") or {}
    approval2 = turn2.get("approval") or {}
    session1 = turn1.get("session") or {}
    session2 = turn2.get("session") or {}
    shutdown = summary.get("shutdown") or {}
    stats = summary.get("stats") or {}
    host_stderr = str(summary.get("stderr", ""))
    turn2_text = "\n".join(str(item.get("text", "")) for item in session2.get("messages", []) if isinstance(item, dict))
    record("turn-exit-zero", proc.returncode == 0 and summary.get("ok") is True, {"exit": proc.returncode, "error": summary.get("error")})
    record(
        "turn-hello-contract",
        hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
        hello,
    )
    record(
        "turn-approval-identities",
        approval1.get("tool") == "write_file"
        and approval2.get("tool") == "write_file"
        and bool(approval1.get("promptId"))
        and bool(approval1.get("turnId"))
        and bool(approval1.get("runtimeEpoch"))
        and approval1.get("promptId") != approval2.get("promptId"),
        {"allow": approval1, "deny": approval2},
    )
    record(
        "turn-allow-file-written",
        summary_path.is_file() and summary_path.read_text(encoding="utf-8") == SUMMARY_TEXT,
        {"exists": summary_path.is_file(), "bytes": summary_path.stat().st_size if summary_path.is_file() else 0},
    )
    record(
        "turn-deny-file-absent",
        not denied_path.exists(),
        {"exists": denied_path.exists()},
    )
    record(
        "turn-session-projection",
        turn1.get("ok") is True
        and turn2.get("ok") is True
        and turn2_text.count(REPLY) >= 2
        and any(
            isinstance(item.get("tool"), dict)
            and item["tool"].get("name") == "write_file"
            and item["tool"].get("status") == "completed"
            for item in session1.get("messages", [])
            if isinstance(item, dict)
        )
        and any(
            isinstance(item.get("tool"), dict)
            and item["tool"].get("name") == "write_file"
            and item["tool"].get("status") == "blocked"
            for item in session2.get("messages", [])
            if isinstance(item, dict)
        ),
        {"turn1": session1, "turn2": session2},
    )
    record(
        "turn-model-requests",
        len(fixture.requests) == 4
        and fixture.tools == ["write_file", "write_file"]
        and any("Please create the summary file" in str(req.get("userText")) for req in fixture.requests)
        and any("DENY: do not write denied.md" in str(req.get("userText")) for req in fixture.requests),
        {"count": len(fixture.requests), "tools": fixture.tools},
    )
    record(
        "turn-bridge-stats",
        stats.get("connected") is True and stats.get("errors") == 0 and (stats.get("requests") or 0) >= 8,
        stats,
    )
    record(
        "turn-shutdown",
        shutdown.get("completed") is True
        and shutdown.get("outcome") == "success"
        and summary.get("hostExitCode") == 0
        and "ERROR" not in host_stderr
        and "panic" not in host_stderr,
        {"shutdown": shutdown, "hostExitCode": summary.get("hostExitCode")},
    )


def run_native_smoke(repo: Path, host_bin: Path, tmp: Path, evidence: Path) -> None:
    home = tmp / "native-home"
    prepare_dirs(home)
    (home / "config.toml").write_text(config_text(), encoding="utf-8")
    binary = repo / "desktop-rust/target/debug/deepzora-native"
    proc = subprocess.run(
        [str(binary), "--host", str(host_bin), "--home", str(home), "--smoke", "--smoke-timeout", "25"],
        cwd=repo,
        env=base_env(home, {"WP11_MODEL_KEY": "wp11-local-test-key"}),
        text=True,
        capture_output=True,
        timeout=90,
    )
    (evidence / "native-smoke-stdout.txt").write_text(proc.stdout, encoding="utf-8")
    (evidence / "native-smoke-stderr.txt").write_text(proc.stderr, encoding="utf-8")
    summary = parse_last_json(proc.stdout)
    write_json(evidence / "native-smoke-summary.json", summary)
    state = summary.get("state") or {}
    bridge = summary.get("bridge") or {}
    calls = summary.get("reverseCalls") or []
    methods = [call.get("method") for call in calls if isinstance(call, dict)]
    record(
        "native-smoke-exit-zero",
        proc.returncode == 0 and summary.get("ok") is True and summary.get("mode") == "smoke",
        {"exit": proc.returncode, "summary": summary},
    )
    record(
        "native-smoke-window-state",
        state.get("status") == "Connected · Deepzora dev"
        and isinstance(state.get("activeTabId"), str)
        and bool(state.get("activeTabId"))
        and state.get("surface") == "Chat"
        and (state.get("workspaceSessions") or 0) >= 1
        and "1 session(s)" in str(state.get("workspaceSummary", "")),
        state,
    )
    record(
        "native-smoke-bridge",
        bridge.get("connected") is True
        and bridge.get("errors") == 0
        and (bridge.get("requests") or 0) >= 4
        and (bridge.get("events") or 0) >= 5,
        bridge,
    )
    record(
        "native-smoke-reverse-calls",
        "host/window.show" in methods
        and "host/window.unminimise" in methods
        and all(call.get("ok") is True for call in calls if isinstance(call, dict)),
        calls,
    )
    record(
        "native-smoke-clean-exit",
        "panic" not in proc.stderr.lower(),
        proc.stderr.strip()[-1000:],
    )


def run_platform(repo: Path, evidence: Path) -> None:
    example = repo / "desktop-rust/target/debug/examples/workbench_platform"
    proc = subprocess.run(
        [str(example)],
        cwd=repo,
        text=True,
        capture_output=True,
        timeout=90,
    )
    (evidence / "platform-stdout.txt").write_text(proc.stdout, encoding="utf-8")
    (evidence / "platform-stderr.txt").write_text(proc.stderr, encoding="utf-8")
    summary = parse_last_json(proc.stdout)
    write_json(evidence / "platform-summary.json", summary)
    calls = summary.get("calls") or {}
    screens = summary.get("screenList", {}).get("screens") or []
    record(
        "platform-exit-zero",
        proc.returncode == 0 and summary.get("ok") is True and summary.get("windowVisible") is True and summary.get("windowError") is None,
        {k: summary.get(k) for k in ("ok", "windowVisible", "windowError")},
    )
    record(
        "platform-screen-list",
        summary.get("screens", 0) >= 1
        and all(isinstance(item.get("width"), (int, float)) and item.get("width", 0) > 0 and item.get("scale", 0) > 0 for item in screens if isinstance(item, dict)),
        screens,
    )
    window_calls_ok = all(
        (calls.get(name) or {}).get("ok") is True
        for name in (
            "host/window.setTitle",
            "host/window.center",
            "host/window.setPosition",
            "host/window.maximise",
            "host/window.unmaximise",
            "host/window.hide",
            "host/window.show",
        )
    )
    record(
        "platform-window-effects",
        window_calls_ok
        and summary.get("maximisedBefore") == {"value": False}
        and summary.get("maximisedAfter") == {"value": True}
        and summary.get("maximisedFinal") == {"value": False}
        and summary.get("maximisedOk") is True
        and summary.get("visibleAfterHide") is False
        and summary.get("visibleAfterShow") is True,
        {k: summary.get(k) for k in ("maximisedBefore", "maximisedAfter", "maximisedFinal", "maximisedOk", "visibleAfterHide", "visibleAfterShow")},
    )
    record(
        "platform-tray",
        summary.get("trayReady") is True
        and summary.get("traySecondReady") is True
        and (calls.get("host/tray.ensure") or {}).get("ok") is True
        and (calls.get("host/tray.destroy") or {}).get("ok") is True,
        {k: summary.get(k) for k in ("trayReady", "trayReason", "traySecondReady")},
    )
    external = calls.get("host/shell.openExternal") or {}
    unknown = calls.get("host/window.explode") or {}
    record(
        "platform-validation",
        external.get("ok") is False
        and external.get("code") == -32602
        and "unsupported protocol" in str(external.get("message", ""))
        and unknown.get("ok") is False
        and unknown.get("code") == -32601,
        {"openExternal": external, "unknownMethod": unknown},
    )
    record("platform-clean-exit", "panic" not in proc.stderr.lower(), proc.stderr.strip()[-1000:])


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-11/evidence/native-bridge"
    )
    evidence.mkdir(parents=True, exist_ok=True)
    protocol, digest = contract_facts(repo)
    with tempfile.TemporaryDirectory(prefix="deepzora-wp11-native-bridge-") as tmp_name:
        tmp = Path(tmp_name)
        host_bin, built = build_binaries(repo, tmp, evidence)
        if not all(built.values()):
            write_json(evidence / "result.json", {"checks": CHECKS, "ok": False})
            (evidence / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
            return 1
        run_surfaces(repo, host_bin, tmp, evidence, protocol, digest)
        run_turn(repo, host_bin, tmp, evidence, protocol, digest)
        run_native_smoke(repo, host_bin, tmp, evidence)
        run_platform(repo, evidence)
    ok = all(entry["ok"] for entry in CHECKS.values())
    write_json(
        evidence / "result.json",
        {"ok": ok, "checks": CHECKS, "passed": sum(1 for entry in CHECKS.values() if entry["ok"]), "total": len(CHECKS)},
    )
    (evidence / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
    print(f"{'PASS' if ok else 'FAIL'}: {sum(1 for entry in CHECKS.values() if entry['ok'])}/{len(CHECKS)} checks")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
