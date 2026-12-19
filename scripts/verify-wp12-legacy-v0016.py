#!/usr/bin/env python3
"""Verify WP-12 migration against a genuine legacy v0.0.16 data directory.

Builds (or accepts) the released v0.0.16 CLI, generates a real legacy session
with a local SSE fixture provider, runs the current copy-only migrator over it,
verifies byte/mode preservation and rollback, and checks the current CLI can
still list the migrated session.
"""
from __future__ import annotations

import argparse
import hashlib
import http.server
import json
import os
import shutil
import socketserver
import stat
import subprocess
import sys
import tempfile
import threading
from pathlib import Path


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def snapshot_tree(root: Path) -> dict[str, dict[str, object]]:
    out: dict[str, dict[str, object]] = {}
    for path in sorted(root.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(root).as_posix()
        out[rel] = {
            "sha256": sha256_file(path),
            "mode": stat.S_IMODE(path.stat().st_mode),
            "size": path.stat().st_size,
        }
    return out


def build_legacy_cli(repo: Path, tmp: Path, tag: str, provided: str) -> tuple[Path, str]:
    commit = subprocess.run(
        ["git", "rev-parse", tag + "^{commit}"], cwd=repo, text=True, capture_output=True
    )
    commit_sha = commit.stdout.strip() if commit.returncode == 0 else ""
    if provided:
        binary = Path(provided).resolve()
        if not binary.is_file():
            raise SystemExit(f"legacy CLI not found: {binary}")
        return binary, commit_sha
    worktree = tmp / "legacy-worktree"
    add = subprocess.run(
        ["git", "worktree", "add", "--detach", str(worktree), tag],
        cwd=repo, text=True, capture_output=True,
    )
    if add.returncode != 0:
        raise SystemExit("git worktree add failed: " + add.stderr.strip())
    try:
        binary = tmp / "deepzora-v0.0.16"
        build = subprocess.run(
            ["go", "build", "-o", str(binary), "./cmd/deepzora"],
            cwd=worktree, text=True, capture_output=True, timeout=600,
        )
        if build.returncode != 0:
            raise SystemExit("legacy CLI build failed: " + build.stderr.strip())
        return binary, commit_sha
    finally:
        subprocess.run(["git", "worktree", "remove", "--force", str(worktree)], cwd=repo, capture_output=True)


class FixtureState:
    def __init__(self) -> None:
        self.requests: list[dict[str, object]] = []


class FixtureHandler(http.server.BaseHTTPRequestHandler):
    state: FixtureState

    def do_GET(self) -> None:  # noqa: N802
        body = json.dumps({"data": [{"id": "test", "object": "model"}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length)
        payload = json.loads(raw.decode("utf-8") or "{}")
        messages = payload.get("messages") if isinstance(payload.get("messages"), list) else []
        user_text = ""
        for message in messages:
            if isinstance(message, dict) and message.get("role") == "user":
                user_text = str(message.get("content") or "")
        index = len(self.state.requests)
        self.state.requests.append({"index": index, "messageCount": len(messages), "userHasMarker": "LEGACY_V0016" in user_text})
        reply = f"LEGACY_V0016_REPLY_{index + 1}"
        frame = "data: " + json.dumps({"choices": [{"index": 0, "delta": {"content": reply}, "finish_reason": "stop"}]}) + "\n\n"
        body = (frame + "data: [DONE]\n\n").encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args: object) -> None:
        return


class ThreadingServer(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True


def run_cmd(argv: list[str], *, cwd: Path, env: dict[str, str] | None = None, timeout: int = 120) -> subprocess.CompletedProcess[str]:
    return subprocess.run(argv, cwd=cwd, env=env, text=True, capture_output=True, timeout=timeout)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    parser.add_argument("--legacy-cli", default=os.environ.get("DEEPZORA_LEGACY_V0016_CLI", ""))
    parser.add_argument("--legacy-tag", default="desktop-v0.0.16")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-12/evidence/legacy-v0016"
    evidence.mkdir(parents=True, exist_ok=True)
    checks: dict[str, dict[str, object]] = {}
    logs: list[str] = []
    ok_all = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal ok_all
        checks[name] = {"ok": bool(ok), "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            ok_all = False

    linux_hint = "仅验证本机平台（macOS arm64 或当前宿主）；其他平台未验证。"
    with tempfile.TemporaryDirectory(prefix="deepzora-wp12-legacy-") as tmp_raw:
        tmp = Path(tmp_raw)
        legacy_binary, legacy_commit = build_legacy_cli(repo, tmp, args.legacy_tag, args.legacy_cli)
        migrate_binary = tmp / "deepzora-migrate"
        build_migrate = run_cmd(["go", "build", "-o", str(migrate_binary), "./cmd/deepzora-migrate"], cwd=repo)
        record("build_current_migrator", build_migrate.returncode == 0, build_migrate.stderr.strip())
        current_cli = tmp / "deepzora-current"
        build_cli = run_cmd(["go", "build", "-o", str(current_cli), "./cmd/deepzora"], cwd=repo, timeout=300)
        record("build_current_cli", build_cli.returncode == 0, build_cli.stderr.strip())
        if build_migrate.returncode != 0 or build_cli.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n")
            return 1

        state = FixtureState()
        FixtureHandler.state = state
        server = ThreadingServer(("127.0.0.1", 0), FixtureHandler)
        port = server.server_address[1]
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()

        old_home = tmp / "old-home"
        old_home.mkdir()
        workspace = (tmp / "workspace").resolve()
        workspace.mkdir()
        cache_old = tmp / "cache-old"
        (old_home / "config.toml").write_text(
            "default_model = \"old-smoke/test\"\n"
            "[[providers]]\n"
            "name = \"old-smoke\"\n"
            "kind = \"openai\"\n"
            f"base_url = \"http://127.0.0.1:{port}/v1\"\n"
            "models = [\"test\"]\n"
            "api_key_env = \"DEEPZORA_OLD_FIXTURE_KEY\"\n",
            "utf-8",
        )
        os.chmod(old_home / "config.toml", 0o644)
        (old_home / ".env").write_text("DEEPZORA_OLD_FIXTURE_KEY=fixture-only\n", "utf-8")
        os.chmod(old_home / ".env", 0o600)
        legacy_env = {
            **os.environ,
            "DEEPZORA_HOME": str(old_home),
            "DEEPZORA_STATE_HOME": str(old_home),
            "DEEPZORA_CACHE_HOME": str(cache_old),
        }
        first = run_cmd([str(legacy_binary), "-p", "LEGACY_V0016_FIRST prompt", "--output-format", "text"], cwd=workspace, env=legacy_env)
        second = run_cmd([str(legacy_binary), "-c", "-p", "LEGACY_V0016_SECOND prompt", "--output-format", "text"], cwd=workspace, env=legacy_env)
        legacy_log = f"first exit={first.returncode}\n{first.stdout}\n{first.stderr}\nsecond exit={second.returncode}\n{second.stdout}\n{second.stderr}\n"
        (evidence / "legacy-cli.log").write_text(legacy_log, "utf-8")
        record(
            "legacy_cli_created_real_session",
            first.returncode == 0 and second.returncode == 0
            and "LEGACY_V0016_REPLY_1" in first.stdout
            and "LEGACY_V0016_REPLY_2" in second.stdout
            and len(state.requests) == 2,
            {"legacyCommit": legacy_commit, "requests": state.requests},
        )

        session_manifests = sorted(old_home.glob("projects/*/sessions-v4/*/manifest.json"))
        legacy_session_files = sorted(old_home.glob("projects/*/sessions-v4/*/events.frames"))
        stats_files = sorted(old_home.glob("stats/*.jsonl"))
        legacy_layout = {
            "sessionManifests": [p.relative_to(old_home).as_posix() for p in session_manifests],
            "eventFiles": [p.relative_to(old_home).as_posix() for p in legacy_session_files],
            "statsFiles": [p.relative_to(old_home).as_posix() for p in stats_files],
            "hasTopLevelSessionsV4": (old_home / "sessions-v4").exists(),
        }
        record(
            "legacy_cli_wrote_v016_layout",
            len(session_manifests) == 1 and len(legacy_session_files) == 1 and len(stats_files) >= 1
            and not (old_home / "sessions").exists(),
            legacy_layout,
        )
        legacy_session_id = session_manifests[0].parent.name if session_manifests else ""
        try:
            manifest_body = json.loads(session_manifests[0].read_text("utf-8")) if session_manifests else {}
        except Exception:
            manifest_body = {}

        # Synthetic legacy desktop-layout markers and module-state files (not produced by the old binary).
        synthetic_files = {
            "desktop/workspace-state-v1.json": (json.dumps({"schemaVersion": 1, "workspaces": []}) + "\n", 0o600),
            "desktop/session-ui-v1.sqlite": ("legacy-session-ui-sqlite", 0o600),
            "desktop-sessions-v5/by-id/desktop-legacy/manifest.json": (json.dumps({"id": "desktop-legacy"}) + "\n", 0o600),
            "archive/2026-12-20.jsonl": (json.dumps({"archive": True}) + "\n", 0o644),
            "team/roster.json": (json.dumps({"schemaVersion": 2, "revision": 1, "agents": [{"id": "a-0000000000000000", "name": "Legacy", "main": True}], "groups": []}) + "\n", 0o644),
            "team/secrets.enc": ("ENCRYPTED_TEAM_KEY_V1", 0o600),
            "bot-channels/connections.json": (json.dumps([{"id": "bot-legacy", "name": "Legacy", "provider": "telegram", "chatId": "1", "senderId": "1", "secret": "fixture-secret"}]) + "\n", 0o600),
            "heartbeat-tasks.json": (json.dumps({"schemaVersion": 2, "tasks": [{"id": "legacy-task", "title": "Legacy", "prompt": "fixture", "interval": "1h", "enabled": True}]}) + "\n", 0o644),
            "browser/profile/Default/Cookies": ("cookie-data", 0o644),
        }
        for rel, (body, mode) in synthetic_files.items():
            path = old_home / rel
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(body, "utf-8")
            os.chmod(path, mode)

        legacy_list = run_cmd(
            [str(legacy_binary), "session", "list", "--json", "--project-root", str(workspace)],
            cwd=repo, env=legacy_env,
        )
        legacy_list_doc = json.loads(legacy_list.stdout) if legacy_list.returncode == 0 else {}
        legacy_sessions = legacy_list_doc.get("sessions", [])
        record(
            "legacy_cli_lists_its_session",
            legacy_list.returncode == 0 and len(legacy_sessions) == 1 and legacy_sessions[0].get("turns") == 2,
            {"exit": legacy_list.returncode, "sessions": legacy_sessions, "stderr": legacy_list.stderr.strip()},
        )

        source_before = snapshot_tree(old_home)
        target = tmp / "new-home"
        work = tmp / "migration-work"
        base = [str(migrate_binary), "-source", str(old_home), "-target", str(target), "-work", str(work)]
        plan_proc = run_cmd(base + ["-action", "plan"], cwd=repo)
        plan_doc = json.loads(plan_proc.stdout) if plan_proc.returncode == 0 else {}
        plan_kinds = {item["path"]: item["kind"] for item in plan_doc.get("items", [])}
        expected_kinds = {}
        for rel in legacy_layout["eventFiles"] + legacy_layout["statsFiles"]:
            expected_kinds[rel] = "sessions" if "/sessions-v4/" in rel else "stats"
        for rel in ["desktop/workspace-state-v1.json", "desktop/session-ui-v1.sqlite", "desktop-sessions-v5/by-id/desktop-legacy/manifest.json"]:
            expected_kinds[rel] = "sessions"
        expected_kinds["archive/2026-12-20.jsonl"] = "archive"
        record(
            "plan_classifies_real_legacy_layout",
            plan_proc.returncode == 0 and not work.exists()
            and all(plan_kinds.get(rel) == kind for rel, kind in expected_kinds.items())
            and plan_doc.get("usage", {}).get("teamRoster") is True
            and plan_doc.get("usage", {}).get("botChannels") is True
            and plan_doc.get("usage", {}).get("heartbeatTasks") is True
            and plan_doc.get("usage", {}).get("browserProfile") is True
            and not plan_doc.get("usage", {}).get("pendingApprovals", False),
            {"usage": plan_doc.get("usage", {}), "expectedKinds": expected_kinds, "actual": {k: plan_kinds.get(k) for k in expected_kinds}},
        )

        run_proc = run_cmd(base + ["-action", "run"], cwd=repo)
        run_doc = json.loads(run_proc.stdout) if run_proc.returncode == 0 else {}
        manifest_path = work / "manifest.json"
        manifest_doc = json.loads(manifest_path.read_text("utf-8")) if manifest_path.exists() else {}
        record(
            "run_completed_with_real_legacy_data",
            run_proc.returncode == 0 and run_doc.get("stage") == "completed" and manifest_doc.get("stage") == "completed",
            {"exit": run_proc.returncode, "stderr": run_proc.stderr.strip(), "stage": manifest_doc.get("stage"), "items": len(manifest_doc.get("items", []))},
        )

        skipped_locks = {rel for rel in source_before if rel.endswith(".lock")}
        mismatches = []
        missing = []
        source_after = snapshot_tree(old_home)
        for rel, meta in source_before.items():
            if rel in skipped_locks:
                continue
            dst = target / rel
            if not dst.exists():
                missing.append(rel)
                continue
            dst_mode = stat.S_IMODE(dst.stat().st_mode)
            if dst_mode != meta["mode"] or sha256_file(dst) != meta["sha256"]:
                mismatches.append({"path": rel, "mode": oct(dst_mode), "wantMode": oct(meta["mode"])})
        lock_copied = [rel for rel in skipped_locks if (target / rel).exists()]
        record(
            "copy_preserves_bytes_modes_and_skips_locks",
            not missing and not mismatches and not lock_copied and len(source_before) > len(skipped_locks),
            {"copied": len(source_before) - len(skipped_locks) - len(missing) - len(mismatches), "skippedLocks": sorted(skipped_locks), "missing": missing, "mismatches": mismatches, "lockCopied": lock_copied},
        )
        lock_file = ".migration-legacy-writer.lock"
        source_after_restricted = {k: v for k, v in source_after.items() if k != lock_file}
        record(
            "source_home_unmodified_except_expected_writer_lock",
            source_after_restricted == source_before and lock_file in source_after,
            {"files": len(source_after), "addedLock": lock_file, "lockPresent": lock_file in source_after},
        )

        current_env = {
            **os.environ,
            "DEEPZORA_HOME": str(target),
            "DEEPZORA_STATE_HOME": str(target),
            "DEEPZORA_CACHE_HOME": str(tmp / "cache-new"),
        }
        listed = run_cmd([str(current_cli), "session", "list", "--json", "--project-root", str(workspace)], cwd=repo, env=current_env)
        listed_doc = json.loads(listed.stdout) if listed.returncode == 0 else {}
        sessions = listed_doc.get("sessions", [])
        legacy_public_id = legacy_sessions[0].get("id") if legacy_sessions else None
        matched = [s for s in sessions if s.get("id") == legacy_public_id]
        record(
            "current_cli_lists_migrated_legacy_session",
            listed.returncode == 0 and len(sessions) == 1 and len(matched) == 1
            and matched[0].get("turns") == 2 and matched[0].get("state") == "idle",
            {"exit": listed.returncode, "sessionDirName": legacy_session_id, "legacyPublicId": legacy_public_id, "sessions": sessions, "stdout": listed.stdout.strip(), "stderr": listed.stderr.strip(), "legacyManifestKeys": sorted(manifest_body.keys())},
        )

        new_only = target / "rust-desktop" / "new-state.json"
        new_only.parent.mkdir(parents=True, exist_ok=True)
        new_only.write_text("new-only-state", "utf-8")
        os.chmod(new_only, 0o600)
        rollback_proc = run_cmd(base + ["-action", "rollback"], cwd=repo)
        rollback_doc = json.loads(rollback_proc.stdout) if rollback_proc.returncode == 0 else {}
        rb = rollback_doc.get("rollback") or {}
        legacy_copy = Path(rb.get("legacyCompatibleCopy", "")) if rb.get("legacyCompatibleCopy") else None
        backup = Path(rb.get("newVersionBackup", "")) if rb.get("newVersionBackup") else None
        legacy_copy_ok = bool(legacy_copy and (legacy_copy / legacy_session_files[0].relative_to(old_home)).exists() and (legacy_copy / stats_files[0].relative_to(old_home)).exists())
        backup_ok = bool(backup and (backup / "rust-desktop" / "new-state.json").exists())
        record(
            "rollback_keeps_legacy_copy_with_real_session",
            rollback_proc.returncode == 0 and rollback_doc.get("stage") == "rolled_back"
            and legacy_copy_ok and backup_ok and not (legacy_copy / "rust-desktop" / "new-state.json").exists(),
            {"exit": rollback_proc.returncode, "stage": rollback_doc.get("stage"), "rollback": rb},
        )

        server.shutdown()
        server.server_close()
        result = {
            "ok": ok_all,
            "platform": {"system": sys.platform, "machine": os.uname().machine},
            "legacyTag": args.legacy_tag,
            "legacyCommit": legacy_commit,
            "legacyBinary": str(legacy_binary),
            "legacyLayout": legacy_layout,
            "syntheticFiles": sorted(synthetic_files),
            "providerRequests": state.requests,
            "sourceFileCount": len(source_before),
            "sourceDigest": hashlib.sha256(json.dumps(source_before, sort_keys=True).encode()).hexdigest(),
            "checks": checks,
            "limitations": [
                linux_hint,
                "desktop/、desktop-sessions-v5/、archive/ 与模块状态文件为合成旧布局标记，不是旧版 Electron 实机产生；真实会话、stats、config/.env 由 v0.0.16 CLI 生成。",
                "未启动真实旧版 Electron GUI，也未验证真实断电/跨平台。",
            ],
        }
        (evidence / "result.json").write_text(json.dumps(result, indent=2, sort_keys=True) + "\n", "utf-8")
        (evidence / "verify.log").write_text("\n".join(logs) + "\n", "utf-8")
        print("\n".join(logs))
        print("RESULT", "PASS" if ok_all else "FAIL")
        return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
