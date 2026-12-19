#!/usr/bin/env python3
"""Verify WP-12 staged migration, interruption resume, fail-closed secrets and rollback."""
from __future__ import annotations

import argparse
import json
import os
import stat
import subprocess
import tempfile
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-12/evidence/migration"
    evidence.mkdir(parents=True, exist_ok=True)
    checks: dict[str, object] = {}
    logs: list[str] = []
    ok_all = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal ok_all
        checks[name] = {"ok": ok, "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            ok_all = False

    with tempfile.TemporaryDirectory(prefix="deepzora-wp12-") as tmp:
        tmp_path = Path(tmp)
        binary = tmp_path / "deepzora-migrate"
        build = subprocess.run(["go", "build", "-o", str(binary), "./cmd/deepzora-migrate"], cwd=repo, text=True, capture_output=True)
        record("build", build.returncode == 0, build.stderr.strip())
        if build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n")
            return 1

        source = tmp_path / "old-home"
        files = {
            "config.toml": b"default_model = \"m\"\n",
            ".env": b"DEEPSEEK_API_KEY=secret\n",
            "sessions/s1/transcript.jsonl": b"{\"role\":\"user\",\"text\":\"hi\"}\n",
            "sessions/s1/inbox-pending.json": b"{\"pending\":true}\n",
            "memory/facts.json": b"{\"facts\":[]}\n",
            "plugins/legacy/deepzora-plugin.json": b"{\"name\":\"legacy\"}",
            "plugin-packages.json": b"{\"plugins\":[]}",
            "bot-channels/connections.json": b'[{"id":"bot-1","name":"Bot","provider":"telegram"}]\n',
            "team/roster.json": b"{\"agents\":[{\"id\":\"a-1\"}],\"groups\":[]}\n",
            "team/secrets.enc": b"ENCRYPTED_TEAM_KEY_V1",
            "heartbeat-tasks.json": b"{\"tasks\":[{\"id\":\"task-1\",\"enabled\":true}]}\n",
            "browser/profile/Default/Cookies": b"cookie-data",
        }
        for rel, body in files.items():
            path = source / rel
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
            os.chmod(
                path,
                0o600
                if rel in (".env", "team/secrets.enc") or rel.startswith("bot-channels")
                else 0o644,
            )
        target = tmp_path / "new-home"
        work = tmp_path / "migration-work"
        base = [str(binary), "-source", str(source), "-target", str(target), "-work", str(work)]
        cli_log: list[str] = []

        def run(label: str, extra: list[str]) -> subprocess.CompletedProcess[str]:
            proc = subprocess.run(base + extra, text=True, capture_output=True)
            cli_log.append(f"$ deepzora-migrate {' '.join(extra)}\n{proc.stdout}{proc.stderr}")
            return proc

        plan = run("plan", ["-action", "plan"])
        plan_doc = json.loads(plan.stdout) if plan.returncode == 0 else {}
        usage = plan_doc.get("usage", {})
        record(
            "plan-readonly-usage",
            plan.returncode == 0 and not work.exists() and all(usage.get(k) for k in ["teamRoster", "botChannels", "heartbeatTasks", "browserProfile", "plugins", "pendingApprovals"]),
            usage,
        )

        disk_full = run("run-disk-full", ["-action", "run", "-fault-step", "copy:.env"])
        record(
            "disk-full-staging-cleans-and-resumes",
            disk_full.returncode != 0
            and "injected fault at copy:.env" in disk_full.stderr
            and not target.exists()
            and not (work / "manifest.json").exists()
            and not (work / "staging").exists()
            and (source / ".env").read_text() == "DEEPSEEK_API_KEY=secret\n",
            disk_full.stderr.strip(),
        )

        interrupted = run("run-fault", ["-action", "run", "-fault-step", "after-rename"])
        record("interrupt-after-rename", interrupted.returncode != 0 and target.exists(), interrupted.stderr.strip())
        resumed = run("resume", ["-action", "resume"])
        resumed_doc = json.loads(resumed.stdout) if resumed.returncode == 0 else {}
        record("resume-to-completed", resumed.returncode == 0 and resumed_doc.get("stage") == "completed", resumed_doc.get("stage"))
        env_mode = stat.S_IMODE((target / ".env").stat().st_mode) if (target / ".env").exists() else None
        record("secret-mode-preserved", env_mode == 0o600 and (target / ".env").read_text() == "DEEPSEEK_API_KEY=secret\n", oct(env_mode or 0))
        protected = {}
        for rel in [".env", "team/secrets.enc", "bot-channels/connections.json", "heartbeat-tasks.json"]:
            dst = target / rel
            mode = stat.S_IMODE(dst.stat().st_mode) if dst.exists() else None
            expected_mode = 0o600 if rel in (".env", "team/secrets.enc") or rel.startswith("bot-channels") else 0o644
            protected[rel] = {
                "present": dst.exists(),
                "mode": oct(mode) if mode is not None else None,
                "bytesEqual": dst.exists() and dst.read_bytes() == files[rel],
            }
        record(
            "protected-team-bot-scheduler-files-preserved",
            all(
                entry["present"] and entry["bytesEqual"] and entry["mode"] == (oct(0o600) if rel in (".env", "team/secrets.enc") or rel.startswith("bot-channels") else oct(0o644))
                for rel, entry in protected.items()
            ),
            protected,
        )

        # New version writes new-only data plus compatible data, then rolls back.
        (target / "rust-desktop").mkdir(parents=True, exist_ok=True)
        (target / "rust-desktop" / "new-state.json").write_text("new-only")
        (target / "memory" / "new-facts.json").write_text("new-memory")
        rollback_fault = run(
            "rollback-disk-full",
            ["-action", "rollback", "-fault-step", "rollback-copy:rust-desktop/new-state.json"],
        )
        manifest_after_rollback_fault = json.loads((work / "manifest.json").read_text())
        record(
            "rollback-disk-full-keeps-target-and-retries",
            rollback_fault.returncode != 0
            and "injected fault at rollback-copy:rust-desktop/new-state.json" in rollback_fault.stderr
            and (target / "rust-desktop" / "new-state.json").read_text() == "new-only"
            and manifest_after_rollback_fault.get("stage") != "rolled_back"
            and "rollback" not in manifest_after_rollback_fault,
            manifest_after_rollback_fault.get("stage"),
        )
        rollback = run("rollback", ["-action", "rollback"])
        rollback_doc = json.loads(rollback.stdout) if rollback.returncode == 0 else {}
        rb = rollback_doc.get("rollback") or {}
        record(
            "rollback-saves-new-and-legacy-copy",
            rollback.returncode == 0 and rollback_doc.get("stage") == "rolled_back"
            and (Path(rb.get("newVersionBackup", "/nonexistent")) / "rust-desktop" / "new-state.json").exists()
            and not (Path(rb.get("legacyCompatibleCopy", "/nonexistent")) / "rust-desktop" / "new-state.json").exists()
            and (Path(rb.get("legacyCompatibleCopy", "/nonexistent")) / "memory" / "new-facts.json").exists()
            and (Path(rb.get("legacyCompatibleCopy", "/nonexistent")) / ".env").exists()
            and (source / "config.toml").read_text() == "default_model = \"m\"\n",
            rollback_doc.get("stage"),
        )

        # Unreadable credential fails closed and never creates target/manifest.
        bad_source = tmp_path / "bad-home"
        bad_source.mkdir()
        bad_env = bad_source / ".env"
        bad_env.write_text("SECRET=1\n")
        os.chmod(bad_env, 0o000)
        bad_target = tmp_path / "bad-target"
        bad_work = tmp_path / "bad-work"
        bad = subprocess.run([str(binary), "-source", str(bad_source), "-target", str(bad_target), "-work", str(bad_work), "-action", "run"], text=True, capture_output=True)
        os.chmod(bad_env, 0o600)
        record(
            "unreadable-credential-fails-closed",
            bad.returncode != 0 and "credential file is unreadable" in bad.stderr and not bad_target.exists() and not (bad_work / "manifest.json").exists(),
            bad.stderr.strip(),
        )

        (evidence / "migration-cli.txt").write_text("\n".join(cli_log))
        summary = {
            "commit": subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
            "checks": checks,
            "passed": ok_all,
        }
        (evidence / "evidence.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n")
        (evidence / "verify.log").write_text("\n".join(logs) + "\n")
        print(json.dumps(checks, indent=2, ensure_ascii=False))
        return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
