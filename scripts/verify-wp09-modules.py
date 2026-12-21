#!/usr/bin/env python3
"""Verify WP-09 official module packaging, offline install, and engine deps."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import subprocess
import tarfile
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
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-09/evidence/official-modules"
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

    with tempfile.TemporaryDirectory(prefix="deepzora-wp09-") as tmp:
        tmp_path = Path(tmp)
        repo_dir = tmp_path / "repo"
        pub_path = tmp_path / "module.pub"
        index_path = repo_dir / "official-index.json"
        build = run(
            ["go", "run", "./cmd/build-official-modules", "--out", str(repo_dir), "--public-key-out", str(pub_path), "--index-out", str(index_path)],
            repo,
            {**os.environ, "GOWORK": "off"},
        )
        (evidence / "official-modules.txt").write_text(build.stdout + build.stderr)
        record("build-official-modules", build.returncode == 0 and pub_path.exists(), build.stdout.strip().splitlines())
        if build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(log_lines) + "\n")
            return 1

        package_files = {}
        for name in ["coding", "scheduler"]:
            candidates = list(repo_dir.glob(f"{name}-0.1.0-*.tar.gz"))
            if not candidates:
                record("package-files", False, f"missing bundle for {name}")
                break
            bundle = candidates[0]
            with tarfile.open(bundle, "r:gz") as tf:
                package_files[name] = sorted(tf.getnames())
            descriptor = json.loads((repo_dir / f"{name}.artifact.json").read_text())
            package_files[name + ".descriptor"] = {
                "id": descriptor["id"],
                "version": descriptor["version"],
                "digest": descriptor["digest"],
                "dependencies": descriptor.get("dependencies", []),
                "signature_bytes": len(descriptor["signature"]),
            }
        record(
            "package-files",
            all("deepzora-plugin.json" in names and any(n.endswith("/SKILL.md") for n in names) for key, names in package_files.items() if not key.endswith(".descriptor")),
            package_files,
        )
        index_doc = json.loads(index_path.read_text()) if index_path.exists() else {}
        index_artifacts = index_doc.get("artifacts", [])
        index_ids = sorted(item.get("id", "") for item in index_artifacts)
        record(
            "repository-index",
            index_doc.get("schemaVersion") == 1
            and index_ids == ["official/coding", "official/scheduler"]
            and all((repo_dir / item.get("bundleUrl", "")).is_file() for item in index_artifacts),
            {"schemaVersion": index_doc.get("schemaVersion"), "ids": index_ids},
        )

        gate = run(
            ["python3", "docs/plans/deepzora-refactor/wp-03/check_engine_deps.py", "./engine", "./internal/boot", "./internal/control", "./internal/eventwire", "./internal/config"],
            repo,
        )
        (evidence / "module-deps.txt").write_text(gate.stdout + gate.stderr)
        record("engine-dependency-gate", gate.returncode == 0 and "violations=0" in gate.stdout, gate.stdout.strip())

        cli = tmp_path / "deepzora"
        cli_build = run(["go", "build", "-o", str(cli), "./cmd/deepzora"], repo)
        record("build-cli", cli_build.returncode == 0 and cli.exists(), cli_build.stderr.strip())
        if cli_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(log_lines) + "\n")
            return 1

        home = tmp_path / "home"
        state = tmp_path / "state"
        cache = tmp_path / "cache"
        home.mkdir()
        state.mkdir()
        cache.mkdir()
        env = os.environ.copy()
        env.update(
            {
                "HOME": str(tmp_path / "user"),
                "DEEPZORA_HOME": str(home),
                "DEEPZORA_STATE_HOME": str(state),
                "DEEPZORA_CACHE_HOME": str(cache),
                "DEEPZORA_PLUGIN_PUBLIC_KEYS": pub_path.read_text().strip(),
                "DEEPZORA_CREDENTIALS_STORE": "file",
            }
        )
        (tmp_path / "user").mkdir()
        cli_lines: list[str] = []

        def cli_run(label: str, cli_args: list[str]) -> subprocess.CompletedProcess[str]:
            proc = run([str(cli)] + cli_args, repo, env)
            cli_lines.append(f"$ deepzora {' '.join(cli_args)}\n{proc.stdout}{proc.stderr}")
            return proc

        preview = cli_run("preview-scheduler", ["plugin", "official", str(repo_dir), "official/scheduler", "--public-key", str(pub_path), "--engine-version", "0.1.0", "--dry-run"])
        plan = json.loads(preview.stdout) if preview.returncode == 0 else {}
        action_ids = sorted(a["id"] for a in plan.get("actions", []))
        record("preview-official-module", preview.returncode == 0 and action_ids == ["official/scheduler"], action_ids)

        no_plan = cli_run("apply-without-plan", ["plugin", "official", str(repo_dir), "official/scheduler", "--public-key", str(pub_path), "--engine-version", "0.1.0", "--yes"])
        record("install-requires-plan-id", no_plan.returncode != 0, no_plan.stderr.strip())

        applied = cli_run(
            "apply-scheduler",
            ["plugin", "official", str(repo_dir), "official/scheduler", "--public-key", str(pub_path), "--engine-version", "0.1.0", "--yes", "--plan-id", plan.get("planId", "")],
        )
        record("apply-official-module", applied.returncode == 0, applied.stderr.strip())

        package_state = json.loads((home / "plugin-packages.json").read_text())
        sources = {p["name"]: p.get("source", "") for p in package_state.get("plugins", [])}
        record(
            "installed-state-sources",
            all(sources.get(name) == f"plugincenter:official/{name}" for name in ["scheduler"]),
            sources,
        )
        resource_path = home / "plugins" / "scheduler" / "skills" / "scheduler-guide" / "SKILL.md"
        record("installed-resources", resource_path.exists(), {"path": str(resource_path)})

        disable = cli_run("disable-scheduler", ["plugin", "disable", "scheduler"])
        disabled_state = json.loads((home / "plugin-packages.json").read_text())
        disabled = next(p for p in disabled_state["plugins"] if p["name"] == "scheduler")["enabled"] is False
        enable = cli_run("enable-scheduler", ["plugin", "enable", "scheduler"])
        enabled_state = json.loads((home / "plugin-packages.json").read_text())
        enabled = next(p for p in enabled_state["plugins"] if p["name"] == "scheduler")["enabled"] is True
        record("disable-enable-toggles-module-state", disable.returncode == 0 and enable.returncode == 0 and disabled and enabled, {"disabled": disabled, "enabled": enabled})

        removed = cli_run("remove-scheduler", ["plugin", "remove", "scheduler", "--yes"])
        lock = json.loads((home / "plugin-center.lock.json").read_text())
        lock_ids = sorted(e["descriptor"]["id"] for e in lock.get("entries", []))
        record("uninstall-official-module", removed.returncode == 0 and "official/scheduler" not in lock_ids, {"lock_ids": lock_ids})

        (evidence / "module-cli.txt").write_text("\n".join(cli_lines) + "\n")
        summary = {
            "commit": commit,
            "platform": {"system": platform.system(), "machine": platform.machine()},
            "go_version": go_version,
            "public_key_sha256": hashlib.sha256(pub_path.read_bytes()).hexdigest(),
            "artifacts": package_files,
            "checks": checks,
            "passed": all_ok,
            "known_limits": [
                "Module artifacts are signed with a temporary test key generated for this run; production signing keys and public index hosting are not configured.",
                "Verification ran on macOS arm64 only.",
            ],
        }
        (evidence / "evidence.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n")
        (evidence / "verify.log").write_text("\n".join(log_lines) + "\n")
        print(json.dumps(summary, indent=2, ensure_ascii=False))
        return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
