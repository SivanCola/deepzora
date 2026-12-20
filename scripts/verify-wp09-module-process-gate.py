#!/usr/bin/env python3
"""Verify optional modules do not start processes when not installed.

This runs a real local deepzora web service with a fresh home, legacy browser
config enabled and a fake Chrome path. A plugin-center tombstone marks the
official browser module as removed so legacy auto-migration cannot install it.
The service must not execute the fake browser and must exit cleanly on SIGTERM.
"""
from __future__ import annotations

import argparse
import json
import os
import queue
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, default=Path("bin/deepzora"))
    parser.add_argument("--dist", type=Path, default=Path("desktop-rust/target/wp-14-web-release"))
    parser.add_argument(
        "--evidence",
        type=Path,
        default=Path("docs/plans/deepzora-refactor/wp-09/evidence/process-module-gate"),
    )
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
        print(f"missing CLI binary {binary}", file=sys.stderr)
        return 2
    for name in ("index.html", "app.js", "app_bg.wasm", "assets.json"):
        if not (dist / name).exists():
            print(f"missing web asset {dist / name}", file=sys.stderr)
            return 2

    root = Path(tempfile.mkdtemp(prefix="deepzora-wp09-module-gate-"))
    home = root / "home"
    home.mkdir()
    workspace = root / "workspace"
    workspace.mkdir()
    marker = root / "fake-chrome-started.txt"
    fake_chrome = root / "fake-chrome"
    fake_chrome.write_text(f"#!/bin/sh\nprintf started > {marker}\n", encoding="utf-8")
    os.chmod(fake_chrome, 0o755)
    config_path = home / "config.toml"
    config_path.write_text(
        'default_model = "local/model"\n'
        "[desktop]\n"
        'language = "en"\n'
        "check_updates = false\n"
        "telemetry = false\n"
        "metrics = false\n"
        "[browser]\n"
        "enabled = true\n"
        f"chrome_path = {json.dumps(str(fake_chrome))}\n"
        "headless = true\n"
        "[[providers]]\n"
        'name = "local"\n'
        'kind = "openai"\n'
        'base_url = "http://127.0.0.1:9/v1"\n'
        'models = ["model"]\n'
        'api_key_env = "WP09_GATE_KEY"\n',
        encoding="utf-8",
    )
    tombstones = home / "plugin-center.lock.json"
    tombstones.write_text(
        json.dumps(
            {
                "version": 1,
                "removed": [
                    "official/browser",
                    "official/team",
                    "official/scheduler",
                    "official/bots",
                ],
            }
        ),
        encoding="utf-8",
    )
    state_dir = home / "state"
    state_dir.mkdir()
    heartbeat = state_dir / "heartbeat-tasks.json"
    heartbeat_before = json.dumps(
        {
            "schemaVersion": 2,
            "revision": 1,
            "tasks": [
                {
                    "id": "gate-task",
                    "title": "Gate",
                    "prompt": "write marker",
                    "interval": "1m",
                    "enabled": True,
                }
            ],
        }
    )
    heartbeat.write_text(heartbeat_before, encoding="utf-8")
    bot_channels_dir = home / "bot-channels"
    bot_channels_dir.mkdir()
    bot_connections = bot_channels_dir / "connections.json"
    bot_connections_before = json.dumps(
        [
            {
                "id": "gate-bot",
                "name": "Gate Bot",
                "provider": "telegram",
                "sessionId": "legacy-session",
                "chatId": "legacy-chat",
                "senderId": "legacy-sender",
                "secret": "fixture-bot-secret",
                "enabled": True,
            }
        ],
        indent=2,
    )
    bot_connections.write_text(bot_connections_before, encoding="utf-8")
    team_roster = state_dir / "team" / "roster.json"
    config_before = config_path.read_text(encoding="utf-8")
    env = {
        **os.environ,
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_STATE_HOME": str(state_dir),
        "XDG_CACHE_HOME": str(root / "cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "XDG_CONFIG_HOME": str(root / "config"),
        "WP09_GATE_KEY": "wp09-local-test-key",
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
    process = subprocess.Popen(
        command,
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )
    lines: queue.Queue[str] = queue.Queue()
    logs: list[str] = []

    def read_logs() -> None:
        assert process.stdout is not None
        for line in process.stdout:
            logs.append(line)
            lines.put(line)

    threading.Thread(target=read_logs, daemon=True).start()
    access_url = None
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        if process.poll() is not None:
            break
        try:
            line = lines.get(timeout=0.5)
        except queue.Empty:
            continue
        match = re.search(r"Deepzora Web: (http://127\.0\.0\.1:\d+/#token=[a-f0-9]+)", line)
        if match:
            access_url = match.group(1)
            break
    children: list[str] = []
    if access_url and process.poll() is None:
        time.sleep(1.5)
        try:
            ps = subprocess.run(
                ["ps", "-o", "pid=,ppid=,command=", "-ax"],
                capture_output=True,
                text=True,
                timeout=10,
            ).stdout
            for row in ps.splitlines():
                parts = row.strip().split(None, 2)
                if len(parts) == 3 and parts[1].isdigit() and int(parts[1]) == process.pid:
                    children.append(parts[2])
        except Exception as exc:
            children.append(f"ps failed: {exc}")
    exit_code = None
    if process.poll() is None:
        process.send_signal(signal.SIGTERM)
        try:
            exit_code = process.wait(timeout=20)
        except subprocess.TimeoutExpired:
            process.kill()
            exit_code = process.wait(timeout=5)
    else:
        exit_code = process.returncode
    time.sleep(0.2)
    checks = {
        "service_started": access_url is not None,
        "browser_module_not_installed": "official/browser" not in (home / "plugin-packages.json").read_text(encoding="utf-8")
        if (home / "plugin-packages.json").exists()
        else True,
        "fake_chrome_not_started": not marker.exists(),
        "no_child_processes_including_chrome": not any(
            "fake-chrome" in child
            or "chrome" in child.lower() and "deepzora" not in child.lower()
            for child in children
        ),
        "config_unchanged": config_path.read_text(encoding="utf-8") == config_before,
        "heartbeat_tasks_unchanged": heartbeat.read_text(encoding="utf-8") == heartbeat_before,
        "legacy_bot_connections_unchanged": bot_connections.read_text(encoding="utf-8") == bot_connections_before,
        "disabled_bots_not_migrated_to_team_roster": not team_roster.exists(),
        "tombstones_preserved": set(
            json.loads(tombstones.read_text(encoding="utf-8")).get("removed", [])
        )
        >= {"official/browser", "official/team", "official/scheduler", "official/bots"},
        "optional_modules_not_installed": not (home / "plugin-packages.json").exists()
        or all(
            entry.get("name") not in {"browser", "team", "scheduler", "bots"}
            for entry in json.loads((home / "plugin-packages.json").read_text(encoding="utf-8")).get("plugins", [])
        ),
        "clean_service_shutdown": exit_code == 0,
    }
    redacted_logs = "".join(logs).replace("wp09-local-test-key", "<redacted>")
    (evidence / "service.log").write_text(redacted_logs, encoding="utf-8")
    result = {
        "scenario": "WP-09-module-process-gate",
        "binarySha256": __import__("hashlib").sha256(binary.read_bytes()).hexdigest(),
        "passed": all(checks.values()),
        "checks": checks,
        "data": {
            "accessUrlPresent": access_url is not None,
            "children": children[:20],
            "fakeChromeMarkerExists": marker.exists(),
            "exitCode": exit_code,
        },
    }
    (evidence / "result.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    shutil.rmtree(root, ignore_errors=True)
    print(json.dumps(result, indent=2))
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
