#!/usr/bin/env python3
"""Verify a real native Rune window connected to a live Go desktop --host-rpc host."""
from __future__ import annotations

import json
import os
import re
import subprocess
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
EVIDENCE = REPO / "docs/plans/deepzora-refactor/wp-11/evidence/workbench-window"


def contract_facts() -> tuple[int, str]:
    contract = (REPO / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
    protocol = int(re.search(r"PROTOCOL_VERSION: i64 = (\d+);", contract).group(1))
    digest = re.search(r'CONTRACT_DIGEST: &str = "([^"]+)";', contract).group(1)
    return protocol, digest


def write_module_fixture(home: Path) -> None:
    scheduler_root = home / "plugins" / "scheduler"
    (scheduler_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
    (scheduler_root / "skills").mkdir(parents=True, exist_ok=True)
    (scheduler_root / ".codex-plugin" / "plugin.json").write_text(
        json.dumps(
            {
                "name": "scheduler",
                "version": "0.1.0",
                "description": "WP-11 native window official module fixture",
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
                        "name": "scheduler",
                        "source": "plugincenter:official/scheduler",
                        "root": "plugins/scheduler",
                        "version": "0.1.0",
                        "description": "WP-11 native window official module fixture",
                        "manifestKind": "codex",
                        "enabled": True,
                    }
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
                            "description": "WP-11 native window official module fixture",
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


def write_plugin_fixture(root: Path) -> Path:
    plugin = root / "live-plugin"
    (plugin / "skills" / "demo").mkdir(parents=True, exist_ok=True)
    (plugin / "deepzora-plugin.json").write_text(
        json.dumps(
            {
                "apiVersion": "deepzora.com/plugin/v2",
                "name": "wp11-live-plugin",
                "version": "0.1.0",
                "description": "WP-11 native window live plugin fixture",
                "contributes": {"skills": ["skills"]},
            },
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    (plugin / "skills" / "demo" / "SKILL.md").write_text(
        "---\nname: wp11-live\ndescription: WP-11 native window plugin skill\n---\nUse the live plugin fixture.\n",
        encoding="utf-8",
    )
    return plugin


def main() -> int:
    EVIDENCE.mkdir(parents=True, exist_ok=True)
    protocol, digest = contract_facts()
    checks: dict[str, dict[str, object]] = {}
    logs: list[str] = []
    all_ok = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal all_ok
        checks[name] = {"ok": ok, "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            all_ok = False

    with tempfile.TemporaryDirectory(prefix="deepzora-wp11-window-") as tmp:
        tmp_path = Path(tmp)
        host_bin = tmp_path / "deepzora-desktop"
        go_build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
            cwd=REPO, text=True, capture_output=True,
        )
        record("build-go-host", go_build.returncode == 0 and host_bin.exists(), go_build.stderr.strip()[-2000:])
        if go_build.returncode != 0:
            (EVIDENCE / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        rust_build = subprocess.run(
            ["cargo", "build", "--offline", "-p", "deepzora-workbench-ui", "--example", "workbench_window"],
            cwd=REPO / "desktop-rust",
            env={**os.environ, "CARGO_NET_OFFLINE": "true"},
            text=True, capture_output=True,
        )
        record("build-rust-workbench-window", rust_build.returncode == 0, rust_build.stderr.strip()[-2000:])
        if rust_build.returncode != 0:
            (EVIDENCE / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        example = REPO / "desktop-rust/target/debug/examples/workbench_window"
        home = tmp_path / "home"
        for directory in (home, tmp_path / "state", tmp_path / "cache", tmp_path / "user", tmp_path / "xdg-config", tmp_path / "xdg-cache"):
            directory.mkdir(parents=True, exist_ok=True)
        write_module_fixture(home)
        plugin_source = write_plugin_fixture(tmp_path)
        env = {key: value for key, value in os.environ.items() if not key.startswith("DEEPZORA_")}
        env.update(
            {
                "HOME": str(tmp_path / "user"),
                "USERPROFILE": str(tmp_path / "user"),
                "DEEPZORA_HOME": str(home),
                "DEEPZORA_STATE_HOME": str(tmp_path / "state"),
                "DEEPZORA_CACHE_HOME": str(tmp_path / "cache"),
                "XDG_CONFIG_HOME": str(tmp_path / "xdg-config"),
                "XDG_CACHE_HOME": str(tmp_path / "xdg-cache"),
            }
        )
        snapshot_path = EVIDENCE / "native-window-snapshot.html"
        if snapshot_path.exists():
            snapshot_path.unlink()
        proc = subprocess.run(
            [str(example), str(host_bin), str(home), "--self-test", "--snapshot-out", str(snapshot_path), "--plugin-source", str(plugin_source)],
            cwd=REPO, env=env, text=True, capture_output=True, timeout=90,
        )
        (EVIDENCE / "rust-example-stdout.txt").write_text(proc.stdout, encoding="utf-8")
        (EVIDENCE / "rust-example-stderr.txt").write_text(proc.stderr, encoding="utf-8")
        summary: dict[str, object] = {}
        for line in reversed(proc.stdout.splitlines()):
            try:
                parsed = json.loads(line.strip())
            except Exception:
                continue
            if isinstance(parsed, dict):
                summary = parsed
                break
        (EVIDENCE / "window-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        record("native-window-example-exit-zero", proc.returncode == 0 and summary.get("ok") is True, {"returncode": proc.returncode, "stdout": proc.stdout.strip()[-500:], "stderr": proc.stderr.strip()[-1000:]})
        hello = summary.get("hello") or {}
        record(
            "native-window-hello-contract",
            hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
            {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello},
        )
        window = summary.get("window") or {}
        record(
            "native-window-visible",
            window.get("visible") is True and window.get("error") is None,
            window,
        )
        snapshot = summary.get("snapshot") or {}
        record(
            "native-window-live-modules-updated",
            summary.get("initialModules") == 2
            and summary.get("updatedModules") == 2
            and summary.get("initialSchedulerEnabled") is True
            and summary.get("schedulerEnabledAfterUpdate") is True
            and summary.get("schedulerSource") == "plugincenter:official/scheduler"
            and summary.get("updateRan") is True
            and summary.get("snapshotStateSchedulerEnabled") is True
            and summary.get("snapshotStateSurfacePlugins") is True,
            {
                "initialModules": summary.get("initialModules"),
                "updatedModules": summary.get("updatedModules"),
                "initialSchedulerEnabled": summary.get("initialSchedulerEnabled"),
                "schedulerEnabledAfterUpdate": summary.get("schedulerEnabledAfterUpdate"),
                "schedulerSource": summary.get("schedulerSource"),
                "updateRan": summary.get("updateRan"),
                "snapshotStateSchedulerEnabled": summary.get("snapshotStateSchedulerEnabled"),
                "snapshotStateSurfacePlugins": summary.get("snapshotStateSurfacePlugins"),
            },
        )
        record(
            "native-window-snapshot-rendered",
            snapshot_path.exists()
            and snapshot_path.stat().st_size > 1000
            and snapshot.get("containsModules") is True
            and snapshot.get("containsCoding") is True
            and snapshot.get("containsScheduler") is True
            and isinstance(snapshot.get("elements"), int)
            and snapshot.get("elements", 0) > 10
            and snapshot.get("viewport") == [960, 760],
            snapshot,
        )
        shutdown = summary.get("shutdown") or {}
        host_stderr = str(summary.get("stderr") or "")
        record(
            "native-window-clean-shutdown",
            shutdown.get("completed") is True
            and summary.get("hostExitCode") == 0
            and "ERROR" not in host_stderr
            and "panic" not in host_stderr,
            {"shutdown": shutdown, "hostExitCode": summary.get("hostExitCode"), "stderrBytes": len(host_stderr)},
        )
        reverse = summary.get("reverseCalls") or []
        record(
            "native-window-reverse-calls-answered",
            all(isinstance(call, dict) and call.get("ok") is True for call in reverse)
            and any(isinstance(call, dict) and call.get("method") == "host/dialog.message" for call in reverse)
            and summary.get("confirmAction") is False,
            {"reverseCalls": reverse, "confirmAction": summary.get("confirmAction")},
        )
        installed_record = {}
        state_path = home / "plugin-packages.json"
        if state_path.exists():
            try:
                state = json.loads(state_path.read_text(encoding="utf-8"))
                installed_record = next(
                    (item for item in state.get("plugins") or [] if item.get("name") == "wp11-live-plugin"),
                    {},
                )
            except Exception:
                installed_record = {}
        installed_root = home / "plugins" / "wp11-live-plugin"
        record(
            "native-window-plugin-installed-via-host",
            summary.get("installedPlugin", {}).get("planId") not in (None, "")
            and isinstance(summary.get("installedPlugin", {}).get("plugins"), list)
            and any(
                isinstance(item, dict) and item.get("name") == "wp11-live-plugin"
                for item in summary.get("installedPlugin", {}).get("plugins", [])
            )
            and installed_record.get("version") == "0.1.0"
            and installed_record.get("enabled") is True
            and installed_record.get("authorizedTier") == "basic"
            and (installed_root / "deepzora-plugin.json").is_file()
            and (installed_root / "skills" / "demo" / "SKILL.md").is_file(),
            {
                "installedPlugin": summary.get("installedPlugin"),
                "record": installed_record,
                "installedRoot": str(installed_root),
            },
        )
        plugin_html = snapshot_path.read_text(encoding="utf-8") if snapshot_path.exists() else ""
        record(
            "native-window-plugin-snapshot-rendered",
            summary.get("containsPlugin") is True
            and "wp11-live-plugin v0.1.0 · enabled · skills 1" in plugin_html,
            {"containsPlugin": summary.get("containsPlugin"), "htmlBytes": len(plugin_html)},
        )
        (EVIDENCE / "result.json").write_text(
            json.dumps(
                {"ok": all_ok, "checks": checks, "summary": summary},
                ensure_ascii=False,
                indent=2,
            )
            + "\n",
            encoding="utf-8",
        )
        (EVIDENCE / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
        print(json.dumps({"ok": all_ok, "checks": checks}, indent=2, ensure_ascii=False))
        return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
