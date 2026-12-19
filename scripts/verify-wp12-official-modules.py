#!/usr/bin/env python3
"""Verify WP-12 post-migration automatic installation of used official modules."""
from __future__ import annotations

import argparse
import json
import os
import platform
import stat
import subprocess
import tempfile
from pathlib import Path


def run(cmd: list[str], cwd: Path, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=str(cwd), env=env, text=True, capture_output=True)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-12/evidence/official-modules"
    evidence.mkdir(parents=True, exist_ok=True)
    commit = run(["git", "rev-parse", "HEAD"], repo).stdout.strip()
    go_version = run(["go", "version"], repo).stdout.strip()
    checks: dict[str, dict[str, object]] = {}
    log_lines: list[str] = []
    all_ok = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal all_ok
        checks[name] = {"ok": ok, "detail": detail}
        log_lines.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            all_ok = False

    with tempfile.TemporaryDirectory(prefix="deepzora-wp12-official-") as tmp:
        tmp_path = Path(tmp)
        migrate = tmp_path / "deepzora-migrate"
        cli = tmp_path / "deepzora"
        build_migrate = run(["go", "build", "-o", str(migrate), "./cmd/deepzora-migrate"], repo)
        build_cli = run(["go", "build", "-o", str(cli), "./cmd/deepzora"], repo)
        record(
            "build-binaries",
            build_migrate.returncode == 0 and build_cli.returncode == 0 and migrate.exists() and cli.exists(),
            build_migrate.stderr.strip() or build_cli.stderr.strip(),
        )
        if build_migrate.returncode != 0 or build_cli.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(log_lines) + "\n")
            return 1

        repo_dir = tmp_path / "official-repo"
        pub_path = tmp_path / "module.pub"
        built = run(
            ["go", "run", "./cmd/build-official-modules", "--out", str(repo_dir), "--public-key-out", str(pub_path)],
            repo,
            {**os.environ, "GOWORK": "off"},
        )
        (evidence / "official-modules.txt").write_text(built.stdout + built.stderr)
        record("build-official-modules", built.returncode == 0 and pub_path.exists(), built.stdout.strip().splitlines())

        source = tmp_path / "old-home"
        source_files = {
            "config.toml": b"default_model = \"m\"\n",
            ".env": b"DEEPSEEK_API_KEY=secret\n",
            "browser/profile/Default/Cookies": b"cookie-data",
            "team/roster.json": b'{"agents":[{"id":"a-1"}],"groups":[]}\n',
            "bot-channels/connections.json": b'[{"id":"bot-1","name":"Bot","provider":"telegram"}]\n',
            "heartbeat-tasks.json": b'{"tasks":[{"id":"task-1","enabled":true}]}\n',
        }
        for rel, body in source_files.items():
            path = source / rel
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(body)
            os.chmod(path, 0o600 if rel in (".env", "bot-channels/connections.json") else 0o644)

        target = tmp_path / "new-home"
        work = tmp_path / "migration-work"
        result_path = tmp_path / "official-result.json"
        cli_log: list[str] = []
        base = [
            str(migrate),
            "-source", str(source),
            "-target", str(target),
            "-work", str(work),
            "-official-repo", str(repo_dir),
        ]

        def migrate_run(label: str, extra: list[str], env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
            proc = run(base + extra, repo, env)
            cli_log.append(f"$ deepzora-migrate {label} {' '.join(extra)}\n{proc.stdout}{proc.stderr}")
            return proc

        clean_env = {k: v for k, v in os.environ.items() if k != "DEEPZORA_PLUGIN_PUBLIC_KEYS"}
        first = migrate_run(
            "run-with-official-repo",
            ["-action", "run", "-official-engine-version", "0.1.0", "-official-public-keys", str(pub_path), "-official-result", str(result_path)],
            clean_env,
        )
        first_doc = json.loads(first.stdout) if first.returncode == 0 else {}
        result_entries = json.loads(result_path.read_text()) if result_path.exists() else []
        result_ids = sorted(entry["descriptor"]["id"] for entry in result_entries)
        expected_ids = ["official/bots", "official/browser", "official/scheduler", "official/team"]
        record(
            "migration-completes-and-installs-used-modules",
            first.returncode == 0
            and first_doc.get("stage") == "completed"
            and result_ids == expected_ids
            and all(entry.get("enabled") is True for entry in result_entries),
            {"stage": first_doc.get("stage"), "ids": result_ids, "stderr": first.stderr.strip()},
        )
        result_mode = stat.S_IMODE(result_path.stat().st_mode) if result_path.exists() else None
        record("official-result-private-mode", result_mode == 0o600, oct(result_mode or 0))

        lock_path = target / "plugin-center.lock.json"
        lock_doc = json.loads(lock_path.read_text()) if lock_path.exists() else {}
        lock_ids = sorted(entry["descriptor"]["id"] for entry in lock_doc.get("entries", []))
        packages_path = target / "plugin-packages.json"
        packages_doc = json.loads(packages_path.read_text()) if packages_path.exists() else {}
        installed_plugins = {p["name"]: p for p in packages_doc.get("plugins", [])}
        sources_ok = all(
            installed_plugins.get(name, {}).get("source") == f"plugincenter:official/{name}"
            and installed_plugins.get(name, {}).get("enabled") is True
            for name in ["browser", "team", "scheduler", "bots"]
        )
        resources = {
            name: (target / "plugins" / name / "skills" / f"{name}-guide" / "SKILL.md").exists()
            for name in ["browser", "team", "scheduler", "bots"]
        }
        record(
            "lock-and-installed-state",
            lock_ids == expected_ids
            and sources_ok
            and all(resources.values())
            and "coding" not in installed_plugins
            and not (target / "plugins" / "coding").exists(),
            {"lock_ids": lock_ids, "sources_ok": sources_ok, "resources": resources},
        )

        disable = run(
            [str(cli), "plugin", "disable", "browser"],
            repo,
            {**clean_env, "DEEPZORA_HOME": str(target), "DEEPZORA_PLUGIN_PUBLIC_KEYS": pub_path.read_text().strip()},
        )
        cli_log.append(f"$ deepzora plugin disable browser\n{disable.stdout}{disable.stderr}")
        after_disable = json.loads(lock_path.read_text()) if lock_path.exists() else {}
        browser_disabled = any(
            entry["descriptor"]["id"] == "official/browser" and entry.get("enabled") is False
            for entry in after_disable.get("entries", [])
        )
        record("disable-installed-module", disable.returncode == 0 and browser_disabled, disable.stderr.strip())

        result_repeat = tmp_path / "official-result-repeat.json"
        repeated = migrate_run(
            "repeat-after-manual-disable",
            ["-action", "run", "-official-engine-version", "0.1.0", "-official-public-keys", str(pub_path), "-official-result", str(result_repeat)],
            clean_env,
        )
        repeat_entries = json.loads(result_repeat.read_text()) if result_repeat.exists() else []
        repeat_ids = sorted(entry["descriptor"]["id"] for entry in repeat_entries)
        browser_entry = next((e for e in repeat_entries if e["descriptor"]["id"] == "official/browser"), None)
        after_repeat = json.loads(lock_path.read_text()) if lock_path.exists() else {}
        browser_still_disabled = any(
            entry["descriptor"]["id"] == "official/browser" and entry.get("enabled") is False
            for entry in after_repeat.get("entries", [])
        )
        record(
            "repeat-install-preserves-disabled-state",
            repeated.returncode == 0
            and repeat_ids == expected_ids
            and browser_still_disabled
            and browser_entry is not None
            and browser_entry.get("enabled") is False,
            {"ids": repeat_ids, "browser_entry": browser_entry},
        )

        bad_target = tmp_path / "bad-home"
        bad_result = tmp_path / "bad-result.json"
        bad = run(
            [
                str(migrate),
                "-source", str(source),
                "-target", str(bad_target),
                "-work", str(tmp_path / "bad-work"),
                "-action", "run",
                "-official-repo", str(repo_dir),
                "-official-engine-version", "0.1.0",
                "-official-result", str(bad_result),
            ],
            repo,
            clean_env,
        )
        cli_log.append(f"$ deepzora-migrate run-missing-public-keys\n{bad.stdout}{bad.stderr}")
        record(
            "missing-public-key-fails-closed",
            bad.returncode != 0
            and ("public key" in bad.stderr.lower() or "signing key" in bad.stderr.lower())
            and not bad_result.exists()
            and not (bad_target / "plugin-center.lock.json").exists(),
            {"exit": bad.returncode, "stderr": bad.stderr.strip()},
        )

        (evidence / "migration-cli.txt").write_text("\n".join(cli_log))
        summary = {
            "commit": commit,
            "platform": {"system": platform.system(), "machine": platform.machine()},
            "go_version": go_version,
            "ok": all_ok,
            "checks": checks,
        }
        (evidence / "evidence.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n")
        (evidence / "verify.log").write_text("\n".join(log_lines) + "\n")
        print(json.dumps({"ok": all_ok, "checks": checks}, indent=2, ensure_ascii=False))
        return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
