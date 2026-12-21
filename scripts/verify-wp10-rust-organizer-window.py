#!/usr/bin/env python3
"""Verify the docs-organizer panel in a real native Rune window against a real Go host."""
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
        else repo / "docs/plans/deepzora-refactor/wp-10/evidence/rust-organizer-window"
    )
    evidence.mkdir(parents=True, exist_ok=True)
    contract = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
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

    with tempfile.TemporaryDirectory(prefix="deepzora-wp10-rust-organizer-window-") as tmp:
        tmp_path = Path(tmp)
        home = tmp_path / "home"
        workspace = tmp_path / "workspace"
        user = tmp_path / "user"
        for directory in (home, workspace, user, tmp_path / "state", tmp_path / "cache", tmp_path / "xdg-config", tmp_path / "xdg-cache"):
            directory.mkdir(parents=True, exist_ok=True)
        for rel in ("guides/intro.md", "reference/api.md", "misc/notes.md"):
            target = workspace / rel
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(f"# {rel}\n\nFixture document for the native window organizer.\n", encoding="utf-8")

        sidecar = tmp_path / "bin" / "docs-organizer"
        sidecar.parent.mkdir()
        sidecar_build = subprocess.run(
            ["go", "build", "-o", str(sidecar), "./examples/docs-organizer"],
            cwd=repo, text=True, capture_output=True,
        )
        record("build-sidecar", sidecar_build.returncode == 0 and sidecar.exists(), sidecar_build.stderr.strip()[-1000:])
        if sidecar_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        cli_bin = tmp_path / "bin" / "deepzora"
        cli_build = subprocess.run(
            ["go", "build", "-o", str(cli_bin), "./cmd/deepzora"],
            cwd=repo, text=True, capture_output=True,
        )
        record("build-cli", cli_build.returncode == 0 and cli_bin.exists(), cli_build.stderr.strip()[-1000:])
        if cli_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        stage = tmp_path / "packages" / "docs-organizer"
        shutil.copytree(repo / "examples/docs-organizer/skills", stage / "skills")
        shutil.copy2(repo / "examples/docs-organizer/deepzora-plugin.json", stage / "deepzora-plugin.json")
        (stage / "bin").mkdir()
        shutil.copy2(sidecar, stage / "bin" / "docs-organizer")
        os.chmod(stage / "bin" / "docs-organizer", 0o755)
        install_env = {
            **os.environ,
            "HOME": str(user),
            "USERPROFILE": str(user),
            "DEEPZORA_HOME": str(home),
            "DEEPZORA_STATE_HOME": str(tmp_path / "state"),
            "DEEPZORA_CACHE_HOME": str(tmp_path / "cache"),
            "XDG_CONFIG_HOME": str(tmp_path / "xdg-config"),
            "XDG_CACHE_HOME": str(tmp_path / "xdg-cache"),
        }
        dry = subprocess.run([str(cli_bin), "plugin", "install", str(stage), "--dry-run"], cwd=repo, env=install_env, text=True, capture_output=True)
        try:
            dry_json = json.loads(dry.stdout or "{}")
        except json.JSONDecodeError:
            dry_json = {}
        plan_id = str(dry_json.get("planId", ""))
        apply = subprocess.run([str(cli_bin), "plugin", "install", str(stage), "--yes", "--plan-id", plan_id], cwd=repo, env=install_env, text=True, capture_output=True)
        try:
            apply_json = json.loads(apply.stdout or "{}")
        except json.JSONDecodeError:
            apply_json = {}
        record(
            "plugin-installed",
            dry.returncode == 0 and bool(plan_id) and apply.returncode == 0
            and apply_json.get("ok") is True and apply_json.get("applied") is True
            and (home / "plugins" / "docs-organizer" / "bin" / "docs-organizer").exists(),
            {"planId": plan_id, "applyOk": apply_json.get("ok")},
        )
        (home / "config.toml").write_text(
            'default_model = "wp10-window-fixture/test"\n'
            "[desktop]\n"
            'language = "en"\n'
            "check_updates = false\n"
            "telemetry = false\n"
            "metrics = false\n"
            "[[providers]]\n"
            'name = "wp10-window-fixture"\n'
            'kind = "openai"\n'
            'base_url = "http://127.0.0.1:9/v1"\n'
            'models = ["test"]\n'
            'api_key_env = "WP10_WINDOW_KEY"\n',
            encoding="utf-8",
        )
        (home / ".env").write_text("WP10_WINDOW_KEY=fixture-only\n", encoding="utf-8")
        os.chmod(home / ".env", 0o600)

        host_bin = tmp_path / "bin" / "deepzora-desktop"
        host_build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
            cwd=repo, text=True, capture_output=True,
        )
        record("build-go-host", host_build.returncode == 0 and host_bin.exists(), host_build.stderr.strip()[-1000:])
        if host_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        rust_build = subprocess.run(
            ["cargo", "build", "--offline", "-p", "deepzora-workbench-ui", "--example", "workbench_window"],
            cwd=repo / "desktop-rust",
            env={**os.environ, "CARGO_NET_OFFLINE": "true"},
            text=True, capture_output=True,
        )
        record("build-rust-window", rust_build.returncode == 0, rust_build.stderr.strip()[-1500:])
        if rust_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        example = repo / "desktop-rust/target/debug/examples/workbench_window"
        env = {key: value for key, value in install_env.items() if not key.startswith("DEEPZORA_")}
        env.update(
            {
                "HOME": str(user),
                "USERPROFILE": str(user),
                "DEEPZORA_HOME": str(home),
                "DEEPZORA_STATE_HOME": str(tmp_path / "state"),
                "DEEPZORA_CACHE_HOME": str(tmp_path / "cache"),
                "XDG_CONFIG_HOME": str(tmp_path / "xdg-config"),
                "XDG_CACHE_HOME": str(tmp_path / "xdg-cache"),
                "WP10_WINDOW_KEY": "fixture-only",
            }
        )
        env_before = dict(env)
        snapshot_path = evidence / "native-window-organizer.html"
        if snapshot_path.exists():
            snapshot_path.unlink()
        proc = subprocess.run(
            [
                str(example),
                str(host_bin),
                str(home),
                "--self-test",
                "--organizer-workspace",
                str(workspace),
                "--snapshot-out",
                str(snapshot_path),
            ],
            cwd=repo, env=env, text=True, capture_output=True, timeout=120,
        )
        (evidence / "rust-example-stdout.txt").write_text(proc.stdout, encoding="utf-8")
        (evidence / "rust-example-stderr.txt").write_text(proc.stderr, encoding="utf-8")
        summary: dict[str, object] = {}
        for line in reversed(proc.stdout.splitlines()):
            try:
                parsed = json.loads(line.strip())
            except Exception:
                continue
            if isinstance(parsed, dict):
                summary = parsed
                break
        (evidence / "window-organizer-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        hello = summary.get("hello") or {}
        window = summary.get("window") or {}
        snapshot = summary.get("snapshot") or {}
        organizer = summary.get("organizerPanel") or {}
        shutdown = summary.get("shutdown") or {}
        stderr = str(summary.get("stderr", ""))
        record(
            "native-window-example-exit-zero",
            proc.returncode == 0 and summary.get("ok") is True and summary.get("organizerMode") is True,
            {"returncode": proc.returncode, "ok": summary.get("ok"), "organizerMode": summary.get("organizerMode"), "stderrTail": proc.stderr.strip()[-1000:]},
        )
        record(
            "native-window-hello-contract",
            hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest,
            {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello},
        )
        record(
            "native-window-visible",
            window.get("visible") is True and window.get("error") is None,
            window,
        )
        items = organizer.get("items") or []
        item_buckets = {item.get("id"): item.get("bucket") for item in items if isinstance(item, dict)}
        action_ids = [action.get("actionId") for action in organizer.get("actions") or [] if isinstance(action, dict)]
        record(
            "organizer-panel-state",
            organizer.get("title") == "Organize documents"
            and organizer.get("surfaceId") == "organizer-panel"
            and item_buckets == {
                "guides/intro.md": "guides",
                "misc/notes.md": "archive",
                "reference/api.md": "reference",
            }
            and action_ids == ["apply", "cancel"],
            organizer,
        )
        snapshot_bytes = snapshot_path.stat().st_size if snapshot_path.exists() else 0
        snapshot_text = snapshot_path.read_text(encoding="utf-8") if snapshot_path.exists() else ""
        record(
            "native-window-organizer-snapshot-rendered",
            snapshot_path.exists()
            and snapshot_bytes > 1000
            and snapshot.get("containsOrganizer") is True
            and summary.get("snapshotStateSurfaceChat") is True
            and snapshot.get("viewport") == [960, 760]
            and "Organize documents" in snapshot_text
            and "intro.md [Guides]" in snapshot_text
            and "notes.md [Archive]" in snapshot_text
            and "api.md [Reference]" in snapshot_text
            and "Apply" in snapshot_text
            and "Cancel" in snapshot_text,
            snapshot,
        )
        reverse = summary.get("reverseCalls") or []
        record(
            "native-window-reverse-calls",
            bool(reverse)
            and all(isinstance(call, dict) and call.get("ok") is True for call in reverse)
            and any(isinstance(call, dict) and call.get("method") == "host/dialog.message" for call in reverse)
            and summary.get("confirmAction") is False,
            {"reverseCalls": reverse, "confirmAction": summary.get("confirmAction")},
        )
        record(
            "native-window-clean-shutdown",
            shutdown.get("completed") is True
            and summary.get("hostExitCode") == 0
            and summary.get("updateRan") is True
            and "ERROR" not in stderr
            and "panic" not in stderr,
            {"shutdown": shutdown, "hostExitCode": summary.get("hostExitCode"), "updateRan": summary.get("updateRan")},
        )
        record("environment-unchanged", env == env_before, True)
        result = {
            "scenario": "WP-10-native-rune-window-organizer",
            "commit": subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
            "platform": {"system": platform.system(), "machine": platform.machine()},
            "checks": checks,
            "passed": ok_all,
            "snapshot": {
                "path": "evidence/rust-organizer-window/native-window-organizer.html",
                "bytes": snapshot_bytes,
                "sha256": hashlib.sha256(snapshot_text.encode("utf-8")).hexdigest() if snapshot_text else "",
            },
            "summary": summary,
        }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
