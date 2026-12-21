#!/usr/bin/env python3
"""Verify the headless real-time Rune workbench loop against a real Go desktop host."""
from __future__ import annotations

import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
EVIDENCE = REPO / "docs/plans/deepzora-refactor/wp-11/evidence/workbench-live"
LOGS: list[str] = []
CHECKS: dict[str, bool] = {}
RESULTS: dict[str, object] = {}


def record(name: str, ok: bool, detail: object = "") -> None:
    CHECKS[name] = bool(ok)
    line = f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}"
    LOGS.append(line)
    print(line, file=sys.stdout)


def contract_facts() -> tuple[int, str]:
    contract = (REPO / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
    protocol = int(re.search(r"PROTOCOL_VERSION: i64 = (\d+);", contract).group(1))
    digest = re.search(r'CONTRACT_DIGEST: &str = "([^"]+)";', contract).group(1)
    return protocol, digest


def main() -> int:
    EVIDENCE.mkdir(parents=True, exist_ok=True)
    protocol, digest = contract_facts()
    with tempfile.TemporaryDirectory(prefix="deepzora-wp11-workbench-live-") as tmp:
        tmp_path = Path(tmp)
        host_bin = tmp_path / "deepzora-desktop"
        build_env = {**os.environ, "CGO_ENABLED": "0"}
        host_build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./cmd/desktop"],
            cwd=REPO / "desktop",
            env=build_env,
            text=True,
            capture_output=True,
        )
        record("build-go-host", host_build.returncode == 0, host_build.stderr.strip()[-2000:])
        if host_build.returncode != 0:
            (EVIDENCE / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
            return 1
        cargo_env = {**os.environ, "CARGO_NET_OFFLINE": "true"}
        rust_build = subprocess.run(
            ["cargo", "build", "--offline", "-p", "deepzora-workbench-ui", "--example", "workbench_live"],
            cwd=REPO / "desktop-rust",
            env=cargo_env,
            text=True,
            capture_output=True,
        )
        record("build-rust-workbench-live", rust_build.returncode == 0, rust_build.stderr.strip()[-2000:])
        if rust_build.returncode != 0:
            (EVIDENCE / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
            return 1
        example = REPO / "desktop-rust/target/debug/examples/workbench_live"
        home = tmp_path / "home"
        state = tmp_path / "state"
        cache = tmp_path / "cache"
        user = tmp_path / "user"
        xdg_config = tmp_path / "xdg-config"
        xdg_cache = tmp_path / "xdg-cache"
        for directory in (home, state, cache, user, xdg_config, xdg_cache):
            directory.mkdir(parents=True, exist_ok=True)
        scheduler_root = home / "plugins" / "scheduler"
        (scheduler_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
        (scheduler_root / "skills").mkdir(parents=True, exist_ok=True)
        (scheduler_root / ".codex-plugin" / "plugin.json").write_text(
            json.dumps(
                {
                    "name": "scheduler",
                    "version": "0.1.0",
                    "description": "WP-11 live official module fixture",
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
                            "description": "WP-11 live official module fixture",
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
                                "description": "WP-11 live official module fixture",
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
            }
        )
        proc = subprocess.run(
            [str(example), str(host_bin), str(home)],
            cwd=REPO,
            env=env,
            text=True,
            capture_output=True,
            timeout=180,
        )
        (EVIDENCE / "rust-example-stdout.txt").write_text(proc.stdout, encoding="utf-8")
        (EVIDENCE / "rust-example-stderr.txt").write_text(proc.stderr, encoding="utf-8")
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
        (EVIDENCE / "workbench-live-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        hello = summary.get("hello") or {}
        shutdown = summary.get("shutdown") or {}
        input_state = summary.get("input") or {}
        initial_modules = summary.get("initialModules") or []
        after_disable = summary.get("afterDisable") or []
        after_remove = summary.get("afterRemove") or []
        initial_scheduler = summary.get("initialScheduler") or {}
        scheduler_after_disable = summary.get("schedulerAfterDisable") or {}
        scheduler_after_remove = summary.get("schedulerAfterRemove") or {}
        stderr = str(summary.get("stderr", ""))
        plugin_state_final = json.loads((home / "plugin-packages.json").read_text(encoding="utf-8"))
        center_final = json.loads((home / "plugin-center.lock.json").read_text(encoding="utf-8"))

        record("example-exit-zero", proc.returncode == 0 and not proc.stderr.lower().startswith("error"), proc.stderr.strip()[-1000:])
        record(
            "hello-protocol-digest",
            hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
            {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello},
        )
        record("version-invoke", summary.get("versionInvoke") == "dev", summary.get("versionInvoke"))
        record(
            "initial-modules-live",
            any(
                isinstance(entry, dict)
                and entry.get("id") == "coding"
                and entry.get("installed") is True
                and entry.get("enabled") is True
                and entry.get("source") == "builtin"
                for entry in initial_modules
            )
            and initial_scheduler
            == {
                "id": "scheduler",
                "installed": True,
                "enabled": True,
                "source": "plugincenter:official/scheduler",
            },
            {"initialModules": initial_modules, "initialScheduler": initial_scheduler},
        )
        record(
            "module-toggle-live",
            scheduler_after_disable
            == {
                "id": "scheduler",
                "installed": True,
                "enabled": False,
                "source": "plugincenter:official/scheduler",
            }
            and any(
                isinstance(entry, dict)
                and entry.get("id") == "scheduler"
                and entry.get("installed") is True
                and entry.get("enabled") is False
                for entry in after_disable
            ),
            {"afterDisable": after_disable},
        )
        record(
            "module-remove-live",
            scheduler_after_remove
            == {"id": "scheduler", "installed": False, "enabled": False, "source": "missing"}
            and any(
                isinstance(entry, dict)
                and entry.get("id") == "scheduler"
                and entry.get("installed") is False
                for entry in after_remove
            ),
            {"afterRemove": after_remove},
        )
        record(
            "realtime-input-and-submit",
            input_state.get("typed") == "live"
            and input_state.get("submitted") == ["live"]
            and input_state.get("composerAfterSend") == ""
            and input_state.get("status") == "Queued for live-session",
            input_state,
        )
        record(
            "frame-loop-rendered",
            isinstance(summary.get("frames"), int)
            and summary["frames"] >= 8
            and summary.get("moduleRowsRendered") is True,
            {"frames": summary.get("frames"), "moduleRowsRendered": summary.get("moduleRowsRendered")},
        )
        record(
            "final-module-state-files",
            all(not (isinstance(entry, dict) and entry.get("name") == "scheduler") for entry in plugin_state_final.get("plugins", []))
            and not center_final.get("entries")
            and "official/scheduler" in (center_final.get("removed") or []),
            {"pluginPackages": plugin_state_final, "centerLock": center_final},
        )
        record(
            "shutdown-completed",
            isinstance(shutdown, dict)
            and shutdown.get("completed") is True
            and shutdown.get("outcome") == "success",
            shutdown,
        )
        record("host-exit-zero", summary.get("hostExitCode") == 0, summary.get("hostExitCode"))
        record("host-no-error-or-panic", not re.search(r"(?i)(panic|\bERROR\b)", stderr), stderr[-1000:])
        passed = all(CHECKS.values())
        result = {
            "scenario": "WP-11-workbench-live-event-loop",
            "passed": passed,
            "checks": CHECKS,
            "summary": summary,
        }
        (EVIDENCE / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        (EVIDENCE / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
        print(f"WP-11 workbench live: {sum(CHECKS.values())}/{len(CHECKS)} checks passed")
        return 0 if passed else 1


if __name__ == "__main__":
    sys.exit(main())
