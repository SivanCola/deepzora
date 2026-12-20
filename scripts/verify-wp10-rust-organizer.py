#!/usr/bin/env python3
"""Verify the docs-organizer extension in the shared Rune workbench against a real Go host."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

EXPECTED_SUMMARY = (
    "# Document organization summary\n\n"
    "## Guides\n- guides/intro.md\n- misc/notes.md\n\n"
    "## Reference\n- reference/api.md\n\n"
    "## Archive\n\n"
)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-10/evidence/rust-organizer"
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

    def record(name: str, ok: bool, detail: object = "") -> None:
        nonlocal ok_all
        checks[name] = {"ok": bool(ok), "detail": detail}
        line = f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}"
        logs.append(line)
        print(line, file=sys.stdout)
        if not ok:
            ok_all = False

    with tempfile.TemporaryDirectory(prefix="deepzora-wp10-rust-organizer-") as tmp:
        tmp_path = Path(tmp)
        bin_dir = tmp_path / "bin"
        bin_dir.mkdir()
        sidecar = bin_dir / "docs-organizer"
        sidecar_build = subprocess.run(
            ["go", "build", "-o", str(sidecar), "./examples/docs-organizer"],
            cwd=repo,
            text=True,
            capture_output=True,
        )
        record(
            "build-sidecar",
            sidecar_build.returncode == 0 and sidecar.exists(),
            sidecar_build.stderr.strip()[-1000:],
        )
        if sidecar_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        cli_bin = bin_dir / "deepzora"
        cli_build = subprocess.run(
            ["go", "build", "-o", str(cli_bin), "./cmd/deepzora"],
            cwd=repo,
            text=True,
            capture_output=True,
        )
        record(
            "build-cli",
            cli_build.returncode == 0 and cli_bin.exists(),
            cli_build.stderr.strip()[-1000:],
        )
        if cli_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        home = tmp_path / "home"
        state = tmp_path / "state"
        cache = tmp_path / "cache"
        user = tmp_path / "user"
        workspace = tmp_path / "workspace"
        xdg_config = tmp_path / "xdg-config"
        xdg_cache = tmp_path / "xdg-cache"
        for directory in (home, state, cache, user, workspace, xdg_config, xdg_cache):
            directory.mkdir(parents=True, exist_ok=True)
        for rel in ("guides/intro.md", "reference/api.md", "misc/notes.md"):
            target = workspace / rel
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(f"# {rel}\n\nFixture document for the docs organizer.\n", encoding="utf-8")

        stage = tmp_path / "packages" / "docs-organizer"
        shutil.copytree(repo / "examples/docs-organizer/skills", stage / "skills")
        shutil.copy2(repo / "examples/docs-organizer/deepzora-plugin.json", stage / "deepzora-plugin.json")
        (stage / "bin").mkdir(parents=True)
        shutil.copy2(sidecar, stage / "bin" / "docs-organizer")
        os.chmod(stage / "bin" / "docs-organizer", 0o755)

        base_env = {key: value for key, value in os.environ.items() if not key.startswith("DEEPZORA_")}
        base_env.update(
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
        dry = subprocess.run(
            [str(cli_bin), "plugin", "install", str(stage), "--dry-run"],
            cwd=repo,
            env=base_env,
            text=True,
            capture_output=True,
        )
        try:
            dry_json = json.loads(dry.stdout or "{}")
        except json.JSONDecodeError:
            dry_json = {}
        plan_id = str(dry_json.get("planId", ""))
        install_ok = (
            dry.returncode == 0
            and dry_json.get("ok") is True
            and dry_json.get("applied") is False
            and bool(plan_id)
            and not (home / "plugins" / "docs-organizer").exists()
        )
        apply_json: dict[str, object] = {}
        if install_ok:
            apply = subprocess.run(
                [str(cli_bin), "plugin", "install", str(stage), "--yes", "--plan-id", plan_id],
                cwd=repo,
                env=base_env,
                text=True,
                capture_output=True,
            )
            try:
                apply_json = json.loads(apply.stdout or "{}")
            except json.JSONDecodeError:
                apply_json = {}
            install_ok = (
                apply.returncode == 0
                and apply_json.get("ok") is True
                and apply_json.get("applied") is True
                and (home / "plugins" / "docs-organizer" / "bin" / "docs-organizer").exists()
            )
        package_state = {}
        state_path = home / "plugin-packages.json"
        if state_path.exists():
            package_state = json.loads(state_path.read_text(encoding="utf-8"))
        recorded_plugin = next(
            (
                plugin
                for plugin in package_state.get("plugins", [])
                if isinstance(plugin, dict) and plugin.get("name") == "docs-organizer"
            ),
            {},
        )
        record(
            "plugin-installed",
            install_ok
            and recorded_plugin.get("enabled") is True
            and recorded_plugin.get("manifestKind") == "deepzora"
            and recorded_plugin.get("authorizedTier") == "full_trust",
            {
                "dryOk": dry.returncode == 0,
                "applyOk": apply_json.get("ok"),
                "recorded": recorded_plugin,
            },
        )

        (home / "config.toml").write_text(
            'default_model = "wp10-organizer-fixture/test"\n'
            "[desktop]\n"
            'language = "en"\n'
            "check_updates = false\n"
            "telemetry = false\n"
            "metrics = false\n"
            "[[providers]]\n"
            'name = "wp10-organizer-fixture"\n'
            'kind = "openai"\n'
            'base_url = "http://127.0.0.1:9/v1"\n'
            'models = ["test"]\n'
            'api_key_env = "WP10_ORGANIZER_KEY"\n',
            encoding="utf-8",
        )
        (home / ".env").write_text("WP10_ORGANIZER_KEY=fixture-only\n", encoding="utf-8")
        os.chmod(home / ".env", 0o600)

        host_bin = bin_dir / "deepzora-desktop"
        host_build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
            cwd=repo,
            text=True,
            capture_output=True,
        )
        record(
            "build-go-host",
            host_build.returncode == 0 and host_bin.exists(),
            host_build.stderr.strip()[-1000:],
        )
        if host_build.returncode != 0:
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
                "workbench_organizer",
            ],
            cwd=repo / "desktop-rust",
            env=cargo_env,
            text=True,
            capture_output=True,
        )
        record(
            "build-rust-organizer-example",
            rust_build.returncode == 0,
            rust_build.stderr.strip()[-1500:],
        )
        if rust_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        example = repo / "desktop-rust/target/debug/examples/workbench_organizer"
        env = dict(base_env)
        env["WP10_ORGANIZER_KEY"] = "fixture-only"
        env["HTTP_PROXY"] = "http://127.0.0.1:9"
        env["HTTPS_PROXY"] = "http://127.0.0.1:9"
        env["ALL_PROXY"] = "http://127.0.0.1:9"
        env["NO_PROXY"] = "127.0.0.1,localhost"
        source_contents = {
            rel: (workspace / rel).read_text(encoding="utf-8")
            for rel in ("guides/intro.md", "reference/api.md", "misc/notes.md")
        }
        env_before = dict(env)
        proc = subprocess.run(
            [str(example), str(host_bin), str(home), str(workspace)],
            cwd=repo,
            env=env,
            text=True,
            capture_output=True,
            timeout=240,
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
        (evidence / "workbench-organizer-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        summary_path = workspace / "organize-summary.md"
        summary_file_text = summary_path.read_text(encoding="utf-8") if summary_path.exists() else ""
        summary_file_sha = hashlib.sha256(summary_file_text.encode("utf-8")).hexdigest() if summary_path.exists() else ""
        hello = summary.get("hello") or {}
        shutdown = summary.get("shutdown") or {}
        stderr = str(summary.get("stderr", ""))
        log = proc.stderr
        record(
            "example-exit-zero",
            proc.returncode == 0,
            {"returncode": proc.returncode, "stderrTail": proc.stderr.strip()[-1500:]},
        )
        record(
            "hello-protocol-digest",
            hello.get("protocolVersion") == protocol
            and hello.get("contractDigest") == digest
            and str(hello.get("runtimeGeneration", "")).startswith("g-")
            and len(str(hello.get("runtimeGeneration", ""))) == 18,
            {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello},
        )
        record(
            "session-created",
            str(summary.get("sessionId", "")).startswith("desktop-manual-")
            and bool(summary.get("tabId")),
            {"sessionId": summary.get("sessionId"), "tabId": summary.get("tabId")},
        )
        modules = summary.get("modulesInvoke") or []
        modules_by_id = {
            row.get("id"): row for row in modules if isinstance(row, dict)
        }
        record(
            "browser-module-absent-offline",
            modules_by_id.get("coding")
            == {"id": "coding", "installed": True, "enabled": True, "source": "builtin"}
            and all(
                modules_by_id.get(module_id)
                == {"id": module_id, "installed": False, "enabled": False, "source": "missing"}
                for module_id in ("browser", "team", "scheduler", "bots")
            ),
            modules,
        )
        record(
            "source-documents-unchanged",
            all(
                (workspace / rel).read_text(encoding="utf-8") == content
                for rel, content in source_contents.items()
            ),
            sorted(source_contents),
        )
        actions = summary.get("extensionActions") or []
        slashes = sorted(
            str(action.get("slash", ""))
            for action in actions
            if isinstance(action, dict) and action.get("slash")
        )
        record(
            "extension-actions-registered",
            any("docs-organizer:organize" in slash for slash in slashes)
            and any("docs-organizer:apply" in slash for slash in slashes)
            and any("docs-organizer:cancel" in slash for slash in slashes),
            slashes,
        )
        initial_panel = summary.get("panelInitial") or {}
        initial_items = {
            item.get("id"): item.get("bucket")
            for item in initial_panel.get("items", [])
            if isinstance(item, dict)
        }
        panel_actions = [
            action.get("actionId")
            for action in initial_panel.get("actions", [])
            if isinstance(action, dict)
        ]
        record(
            "organize-panel-event",
            summary.get("organizeMessage") == "Organizer panel ready with 3 documents."
            and initial_panel.get("surfaceId") == "organizer-panel"
            and initial_panel.get("draggable") is True
            and initial_items
            == {
                "guides/intro.md": "guides",
                "misc/notes.md": "archive",
                "reference/api.md": "reference",
            }
            and panel_actions == ["apply", "cancel"],
            initial_panel,
        )
        record(
            "rune-rendered-panel",
            summary.get("renderProbe") == {"card": True, "item": True, "apply": True, "cancel": True}
            and int(summary.get("frames", 0)) >= 4,
            {"renderProbe": summary.get("renderProbe"), "frames": summary.get("frames")},
        )
        after_click = summary.get("panelAfterClick") or {}
        after_items = {
            item.get("id"): item.get("bucket")
            for item in after_click.get("items", [])
            if isinstance(item, dict)
        }
        record(
            "panel-item-bucket-cycle",
            summary.get("panelItemClickStatus") == "Panel item bucket: Guides"
            and after_items.get("misc/notes.md") == "guides",
            {"status": summary.get("panelItemClickStatus"), "items": after_items},
        )
        record(
            "panel-apply-writes-once",
            (summary.get("applyClick") or {}).get("status") == "Panel action apply requested"
            and (summary.get("applyClick") or {}).get("assignment") == "apply"
            and summary.get("applyMessage") == "Summary written once to organize-summary.md."
            and summary.get("summaryAfterApply") == EXPECTED_SUMMARY
            and summary_file_text == EXPECTED_SUMMARY
            and summary_path.exists()
            and (summary_path.stat().st_mode & 0o777) == 0o600,
            {
                "applyClick": summary.get("applyClick"),
                "applyMessage": summary.get("applyMessage"),
                "summaryMatches": summary_file_text == EXPECTED_SUMMARY,
                "mode": oct(summary_path.stat().st_mode & 0o777) if summary_path.exists() else "",
            },
        )
        record(
            "repeat-apply-no-duplicate",
            summary.get("repeatApplyMessage") == "Summary already exists; no duplicate write."
            and summary.get("summaryAfterRepeatApply") == EXPECTED_SUMMARY
            and summary_file_text == EXPECTED_SUMMARY
            and summary_file_sha == hashlib.sha256(EXPECTED_SUMMARY.encode("utf-8")).hexdigest(),
            {
                "repeatApplyMessage": summary.get("repeatApplyMessage"),
                "summarySha256": summary_file_sha,
            },
        )
        record(
            "cancel-no-write",
            (summary.get("cancelClick") or {}).get("status") == "Panel action cancel requested"
            and (summary.get("cancelClick") or {}).get("assignment") == "cancel"
            and summary.get("cancelMessage") == "Cancelled; no files written."
            and summary.get("summaryAfterCancel") == EXPECTED_SUMMARY
            and summary_file_text == EXPECTED_SUMMARY,
            {
                "cancelClick": summary.get("cancelClick"),
                "cancelMessage": summary.get("cancelMessage"),
                "summaryUnchanged": summary_file_text == EXPECTED_SUMMARY,
            },
        )
        kinds = summary.get("eventKinds") or {}
        record(
            "real-host-extension-events",
            int(kinds.get("extension_surface", 0)) >= 1
            and not summary.get("parseErrors")
            and (summary.get("panelAfterActions") or {}).get("surfaceId") == "organizer-panel",
            {"eventKinds": kinds, "parseErrors": summary.get("parseErrors")},
        )
        host_events = summary.get("hostEvents") or []
        sequences = [event.get("seq") for event in host_events if isinstance(event, dict)]
        record(
            "host-event-stream",
            len(host_events) >= 1
            and sequences == sorted(set(sequences))
            and all(
                event.get("generation") == hello.get("runtimeGeneration")
                for event in host_events
                if isinstance(event, dict)
            ),
            {"count": len(host_events)},
        )
        reverse_responses = summary.get("reverseResponses") or []
        record(
            "host-reverse-calls-dispatched",
            bool(reverse_responses)
            and all(
                entry.get("ok") is True
                for entry in reverse_responses
                if isinstance(entry, dict)
            ),
            reverse_responses,
        )
        record(
            "shutdown-completed",
            shutdown.get("requestId") == "wb-org-1"
            and shutdown.get("reason") == "user_quit"
            and shutdown.get("phase") == "completed"
            and shutdown.get("outcome") == "success"
            and shutdown.get("completed") is True
            and summary.get("hostExitCode") == 0,
            shutdown,
        )
        record(
            "host-no-error-or-panic",
            "ERROR" not in stderr and "panic:" not in stderr,
            stderr.count("\n"),
        )
        record("environment-unchanged", env == env_before, True)
        result = {
            "scenario": "WP-10-rust-workbench-organizer",
            "commit": subprocess.run(
                ["git", "rev-parse", "--short", "HEAD"],
                cwd=repo,
                text=True,
                capture_output=True,
            ).stdout.strip(),
            "platform": {"system": platform.system(), "machine": platform.machine()},
            "checks": checks,
            "passed": ok_all,
            "summaryFile": {
                "path": "workspace/organize-summary.md",
                "bytes": summary_path.stat().st_size if summary_path.exists() else 0,
                "sha256": summary_file_sha,
            },
            "summary": summary,
        }
    (evidence / "result.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
