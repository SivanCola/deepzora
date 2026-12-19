#!/usr/bin/env python3
"""Verify the native Rune workbench renders state loaded from a real Go host RPC."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import struct
import subprocess
import tempfile
from pathlib import Path


def png_size(path: Path) -> tuple[int, int]:
    data = path.read_bytes()
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG")
    return struct.unpack(">II", data[16:24])


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-11/evidence/workbench-host"
    )
    evidence.mkdir(parents=True, exist_ok=True)
    contract = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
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

    with tempfile.TemporaryDirectory(prefix="deepzora-wp11-workbench-host-") as tmp:
        tmp_path = Path(tmp)
        host_bin = tmp_path / "deepzora-desktop"
        go_build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
            cwd=repo, text=True, capture_output=True,
        )
        record("build-go-host", go_build.returncode == 0 and host_bin.exists(), go_build.stderr.strip()[-2000:])
        if go_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        cargo_env = {**os.environ, "CARGO_NET_OFFLINE": "true"}
        rust_build = subprocess.run(
            ["cargo", "build", "--offline", "-p", "deepzora-workbench-ui", "--example", "workbench_host"],
            cwd=repo / "desktop-rust", env=cargo_env, text=True, capture_output=True,
        )
        record("build-rust-workbench-example", rust_build.returncode == 0, rust_build.stderr.strip()[-2000:])
        if rust_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        example = repo / "desktop-rust/target/debug/examples/workbench_host"
        home = tmp_path / "home"
        state = tmp_path / "state"
        cache = tmp_path / "cache"
        user = tmp_path / "user"
        xdg_config = tmp_path / "xdg-config"
        xdg_cache = tmp_path / "xdg-cache"
        for directory in (home, state, cache, user, xdg_config, xdg_cache):
            directory.mkdir(parents=True, exist_ok=True)
        plugin_root = home / "plugins" / "wp11-native-plugin"
        (plugin_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
        (plugin_root / "skills" / "plan").mkdir(parents=True, exist_ok=True)
        (plugin_root / "skills" / "plan" / "SKILL.md").write_text(
            "---\ndescription: WP-11 native host plugin fixture\n---\nbody\n",
            encoding="utf-8",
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
        browser_root = home / "plugins" / "browser"
        (browser_root / ".codex-plugin").mkdir(parents=True, exist_ok=True)
        (browser_root / "skills").mkdir(parents=True, exist_ok=True)
        (browser_root / ".codex-plugin" / "plugin.json").write_text(
            json.dumps(
                {
                    "name": "browser",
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
                            "name": "browser",
                            "source": "plugincenter:official/browser",
                            "root": "plugins/browser",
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
                                "id": "official/browser",
                                "name": "browser",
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
        (home / "config.toml").write_text(
            'default_model = "wp11/model"\n'
            "[desktop]\n"
            'language = "en"\n'
            "check_updates = false\n"
            "telemetry = false\n"
            "metrics = false\n"
            'theme = "dark"\n'
            'default_tool_approval_mode = "workspace-write"\n'
            "[[providers]]\n"
            'name = "wp11"\n'
            'kind = "openai"\n'
            'base_url = "http://127.0.0.1:9/v1"\n'
            'models = ["model", "model2"]\n'
            'api_key_env = "WP11_MODEL_KEY"\n',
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
                "WP11_MODEL_KEY": "wp11-local-test-key",
            }
        )
        env_before = dict(env)
        shot = evidence / "workbench-host.png"
        if shot.exists():
            shot.unlink()
        proc = subprocess.run(
            [str(example), str(host_bin), str(home), "--snap", str(shot)],
            cwd=repo, env=env, text=True, capture_output=True, timeout=180,
        )
        (evidence / "rust-example-stdout.txt").write_text(proc.stdout, encoding="utf-8")
        (evidence / "rust-example-stderr.txt").write_text(proc.stderr, encoding="utf-8")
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
        (evidence / "workbench-host-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        hello = summary.get("hello") or {}
        shutdown = summary.get("shutdown") or {}
        ui = summary.get("ui") or {}
        version = str(summary.get("versionInvoke", ""))
        stderr = str(summary.get("stderr", ""))
        width, height = (0, 0)
        if shot.exists():
            width, height = png_size(shot)
        log = proc.stderr
        record(
            "example-exit-zero",
            proc.returncode == 0 and not proc.stderr.lower().startswith("error"),
            {"returncode": proc.returncode, "stderrTail": proc.stderr.strip()[-1000:]},
        )
        record(
            "hello-protocol-digest",
            hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
            {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello},
        )
        record(
            "hello-runtime-generation",
            str(hello.get("runtimeGeneration", "")).startswith("g-") and len(str(hello.get("runtimeGeneration", ""))) == 18,
            hello.get("runtimeGeneration"),
        )
        record("version-invoke", version == "dev", version)
        record(
            "ui-uses-live-host-state",
            ui.get("serviceStatus") == f"Connected · Deepzora {version}"
            and ui.get("serviceLabel") == f"Connected · Deepzora {version}",
            ui,
        )
        workspace_invoke = summary.get("workspaceInvoke") or {}
        workspace_data = summary.get("workspace") or {}
        sessions_invoke = summary.get("sessionsInvoke")
        record(
            "workspace-invoke-live-host",
            isinstance(workspace_invoke, dict)
            and isinstance(workspace_invoke.get("workspaces"), list)
            and isinstance(sessions_invoke, list)
            and sessions_invoke == []
            and workspace_data.get("sessionIds") == []
            and workspace_data.get("sessionTitles") == []
            and workspace_data.get("summary") == "Workspace · 0 session(s)",
            {
                "workspaceInvoke": workspace_invoke,
                "sessionsInvoke": sessions_invoke,
                "workspace": workspace_data,
            },
        )
        record(
            "ui-workspace-summary-live-state",
            ui.get("workspaceSummary") == "Workspace · 0 session(s)"
            and workspace_data.get("uiSummary") == "Workspace · 0 session(s)",
            ui.get("workspaceSummary"),
        )
        update_invoke = summary.get("updateInvoke") or {}
        update_data = summary.get("update") or {}
        ui_updater = ui.get("updater") or {}
        record(
            "update-check-live-host",
            isinstance(update_invoke, dict)
            and update_data.get("available") is False
            and update_data.get("channel") == "stable"
            and not update_data.get("error")
            and ui_updater.get("available") is False
            and ui_updater.get("channel") == "stable"
            and ui_updater.get("version") == update_data.get("current")
            and ui_updater.get("status") == "up-to-date",
            {
                "updateInvoke": update_invoke,
                "update": update_data,
                "uiUpdater": ui_updater,
            },
        )
        plugins_invoke = summary.get("pluginsInvoke") or []
        ui_plugins = ui.get("plugins") or []
        plugin = next(
            (
                entry
                for entry in plugins_invoke
                if isinstance(entry, dict) and entry.get("name") == "wp11-native-plugin"
            ),
            None,
        )
        record(
            "plugins-invoke-live-host",
            isinstance(plugin, dict)
            and plugin.get("version") == "2.0.0"
            and plugin.get("enabled") is True
            and plugin.get("skills") == 1,
            plugin,
        )
        record(
            "ui-plugins-live-state",
            ui.get("surface") == "Plugins"
            and ui.get("pluginCount") == 2
            and sorted(ui.get("pluginNames") or []) == ["browser", "wp11-native-plugin"]
            and any(
                isinstance(entry, dict)
                and entry.get("name") == "wp11-native-plugin"
                and entry.get("version") == "2.0.0"
                and entry.get("enabled") is True
                and entry.get("capabilities") == "skills 1"
                for entry in ui_plugins
            ),
            {"surface": ui.get("surface"), "plugins": ui_plugins},
        )
        modules_invoke = summary.get("modulesInvoke") or []
        ui_modules = ui.get("modules") or []
        module_by_id = {
            entry.get("id"): entry
            for entry in modules_invoke
            if isinstance(entry, dict)
        }
        record(
            "modules-invoke-live-host",
            [entry.get("id") for entry in modules_invoke if isinstance(entry, dict)]
            == ["coding", "browser", "team", "scheduler", "bots"]
            and module_by_id.get("coding")
            == {"id": "coding", "installed": True, "enabled": True, "source": "builtin"}
            and module_by_id.get("browser")
            == {
                "id": "browser",
                "installed": True,
                "enabled": True,
                "source": "plugincenter:official/browser",
            }
            and all(
                module_by_id.get(module_id)
                == {"id": module_id, "installed": False, "enabled": False, "source": "missing"}
                for module_id in ("team", "scheduler", "bots")
            ),
            modules_invoke,
        )
        record(
            "ui-modules-live-state",
            ui.get("moduleCount") == 5 and ui_modules == modules_invoke,
            {"moduleCount": ui.get("moduleCount"), "modules": ui_modules},
        )
        modules_after_disable = summary.get("modulesAfterDisable") or []
        browser_after_disable = next(
            (
                entry
                for entry in modules_after_disable
                if isinstance(entry, dict) and entry.get("id") == "browser"
            ),
            {},
        )
        record(
            "module-disable-live-host",
            summary.get("moduleDisableInvoke") is None
            and browser_after_disable
            == {
                "id": "browser",
                "installed": True,
                "enabled": False,
                "source": "plugincenter:official/browser",
            },
            {
                "moduleDisableInvoke": summary.get("moduleDisableInvoke"),
                "modulesAfterDisable": modules_after_disable,
            },
        )
        modules_after_remove = summary.get("modulesAfterRemove") or []
        browser_after_remove = next(
            (
                entry
                for entry in modules_after_remove
                if isinstance(entry, dict) and entry.get("id") == "browser"
            ),
            {},
        )
        plugin_state_after_remove = json.loads(
            (home / "plugin-packages.json").read_text(encoding="utf-8")
        )
        center_after_remove = json.loads(
            (home / "plugin-center.lock.json").read_text(encoding="utf-8")
        )
        record(
            "module-remove-live-host",
            summary.get("moduleRemoveInvoke") is None
            and browser_after_remove
            == {"id": "browser", "installed": False, "enabled": False, "source": "missing"}
            and all(
                not (
                    isinstance(entry, dict)
                    and entry.get("name") == "browser"
                )
                for entry in plugin_state_after_remove.get("plugins", [])
            )
            and not center_after_remove.get("entries")
            and "official/browser" in (center_after_remove.get("removed") or []),
            {
                "modulesAfterRemove": modules_after_remove,
                "pluginPackages": plugin_state_after_remove,
                "centerLock": center_after_remove,
            },
        )
        settings_data = summary.get("settings") or {}
        settings_after = summary.get("settingsAfter") or {}
        settings_write = summary.get("settingsWrite") or {}
        ui_settings = ui.get("settings") or {}
        config_after = (
            (home / "config.toml").read_text(encoding="utf-8")
            if (home / "config.toml").exists()
            else ""
        )
        record(
            "settings-invoke-live-host",
            settings_data.get("defaultModel") == "wp11/model"
            and settings_data.get("approvalMode") == "workspace-write"
            and settings_data.get("theme") == "dark"
            and settings_data.get("fingerprintPresent") is True
            and "wp11/model" in (settings_data.get("models") or [])
            and "wp11/model2" in (settings_data.get("models") or []),
            settings_data,
        )
        record(
            "settings-write-live-host",
            "approval" in settings_write
            and "appearance" in settings_write
            and settings_after.get("defaultModel") == "wp11/model"
            and settings_after.get("approvalMode") == "danger-full-access"
            and settings_after.get("theme") == "light"
            and settings_after.get("fingerprintPresent") is True
            and bool(
                re.search(
                    r'(?m)^\s*default_tool_approval_mode\s*=\s*"danger-full-access"\s*(?:#.*)?$',
                    config_after,
                )
            )
            and bool(re.search(r'(?m)^\s*theme\s*=\s*"light"\s*(?:#.*)?$', config_after)),
            {
                "write": settings_write,
                "after": settings_after,
                "configHasApproval": "danger-full-access" in config_after,
                "configHasTheme": 'theme = "light"' in config_after,
            },
        )
        record(
            "ui-settings-live-state",
            ui_settings.get("model") == "wp11/model"
            and ui_settings.get("approvalMode") == "danger-full-access"
            and ui_settings.get("theme") == "light"
            and ui_settings.get("loadedFromService") is True
            and ui_settings.get("fingerprintPresent") is True
            and "wp11/model" in (ui_settings.get("models") or []),
            ui_settings,
        )
        host_events = summary.get("hostEvents") or []
        record(
            "host-events-observed",
            len(host_events) >= 2
            and all(
                isinstance(event, dict)
                and isinstance(event.get("seq"), int)
                and event.get("seq") >= 1
                and event.get("name")
                == "history-index:changed-v1"
                and event.get("generation") == hello.get("runtimeGeneration")
                for event in host_events
            )
            and [event["seq"] for event in host_events]
            == sorted({event["seq"] for event in host_events}),
            host_events,
        )
        record(
            "shutdown-completed",
            shutdown.get("requestId") == "workbench-host-1"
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
        record("snapshot-created", shot.exists() and shot.stat().st_size > 10_000, shot.stat().st_size if shot.exists() else 0)
        record("png-2x-workbench-size", width == 1920 and height == 1520, {"width": width, "height": height})
        record("rune-logged-frame", "1 frames" in log and "gpu init" in log, log.strip().splitlines()[-3:])
        record("environment-unchanged", env == env_before, True)
        result = {
            "scenario": "WP-11-workbench-native-live-host",
            "commit": subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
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
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
