#!/usr/bin/env python3
"""WP-08 offline official artifact import through the real CLI process.

Builds the CLI and the signed offline fixture, then drives
`deepzora plugin import <descriptor.json> <bundle.tar.gz>` with a fresh home,
an empty PATH (no Git/shell lookup) and explicit test public key. Verifies
untrusted/tampered rejection, preview planId gating, installation state/lock,
resource-only extraction, and plugin list visibility.
"""
from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


def run(cmd: list[str], *, env: dict[str, str] | None = None, cwd: Path | None = None, timeout: int = 300) -> subprocess.CompletedProcess:
    return subprocess.run(cmd, env=env, cwd=str(cwd) if cwd else None, text=True, capture_output=True, timeout=timeout)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", default="")
    parser.add_argument("--repo", default="")
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve() if args.repo else Path.cwd()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-08/evidence/cli-offline-import"
    evidence.mkdir(parents=True, exist_ok=True)
    temp = Path(tempfile.mkdtemp(prefix="deepzora-wp08-cli-offline-"))
    checks: dict[str, bool] = {}
    details: dict[str, object] = {}
    logs: list[str] = []
    try:
        binary = Path(args.binary).resolve() if args.binary else temp / "deepzora"
        if args.binary:
            checks["cli_binary_present"] = binary.is_file()
        else:
            built = run(["go", "build", "-o", str(binary), "./cmd/deepzora"], cwd=repo)
            logs.append("build cli: " + str(built.returncode) + "\n" + built.stderr)
            checks["cli_binary_present"] = built.returncode == 0 and binary.is_file()
        if not checks.get("cli_binary_present"):
            raise RuntimeError("deepzora CLI binary unavailable")

        fixture = temp / "official-plugin-fixture"
        built = run(["go", "build", "-o", str(fixture), "./scripts/official-plugin-fixture"], cwd=repo)
        logs.append("build fixture: " + str(built.returncode) + "\n" + built.stderr)
        checks["signed_fixture_built"] = built.returncode == 0 and fixture.is_file()
        if not checks["signed_fixture_built"]:
            raise RuntimeError("official-plugin-fixture build failed")
        fixture_out = run([str(fixture), str(temp / "official-repo"), "resource-only"])
        checks["signed_fixture_generated"] = fixture_out.returncode == 0
        if not checks["signed_fixture_generated"]:
            logs.append("fixture stderr: " + fixture_out.stderr)
            raise RuntimeError("fixture generation failed")
        meta = json.loads(fixture_out.stdout)
        public_key = str(meta["publicKey"])
        descriptor = Path(str(meta["descriptorPath"]))
        bundle = Path(str(meta["bundlePath"]))
        details["fixture"] = {
            "id": meta["id"],
            "name": meta["name"],
            "version": meta["version"],
            "digest": meta["digest"],
            "bundleBytes": meta["bundleBytes"],
            "resourceOnly": meta["resourceOnly"],
        }

        # Simulate a downloaded offline artifact pair outside the repository.
        downloaded = temp / "downloaded"
        downloaded.mkdir()
        desc_file = downloaded / descriptor.name
        bundle_file = downloaded / bundle.name
        shutil.copy2(descriptor, desc_file)
        shutil.copy2(bundle, bundle_file)
        tampered = downloaded / "tampered.artifact.json"
        tampered_doc = json.loads(desc_file.read_text(encoding="utf-8"))
        tampered_doc["description"] = "tampered offline artifact"
        tampered.write_text(json.dumps(tampered_doc), encoding="utf-8")

        home = temp / "home"
        home.mkdir()
        cache = temp / "cache"
        cache.mkdir()
        empty_bin = temp / "empty-bin"
        empty_bin.mkdir()
        helper_marker = temp / "helper-invoked.marker"
        helper_script = '#!/bin/sh\nprintf invoked > "$WP08_HELPER_MARKER"\nexit 99\n'
        for helper_name in ("git", "npm", "sh", "node", "curl"):
            helper_path = empty_bin / helper_name
            helper_path.write_text(helper_script, encoding="utf-8")
            helper_path.chmod(0o755)
        env = os.environ.copy()
        for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy", "DEEPZORA_PLUGIN_PUBLIC_KEYS"):
            env.pop(key, None)
        env.update({
            "HOME": str(home),
            "USERPROFILE": str(home),
            "DEEPZORA_HOME": str(home),
            "DEEPZORA_STATE_HOME": str(home),
            "DEEPZORA_CACHE_HOME": str(cache),
            "DEEPZORA_LANG": "en",
            "PATH": str(empty_bin),
            "WP08_HELPER_MARKER": str(helper_marker),
        })

        def cli(*cli_args: str) -> subprocess.CompletedProcess:
            proc = run([str(binary), *cli_args], env=env, cwd=temp, timeout=120)
            logs.append("cli " + " ".join(cli_args) + f" rc={proc.returncode}\nstdout={proc.stdout}\nstderr={proc.stderr}")
            return proc

        base = ["plugin", "import", str(desc_file), str(bundle_file)]
        untrusted = cli(*base, "--dry-run")
        checks["untrusted_key_rejected"] = (
            untrusted.returncode != 0
            and not (home / "plugin-packages.json").exists()
            and not (home / "plugin-center.lock.json").exists()
        )
        tamper_proc = cli("plugin", "import", str(tampered), str(bundle_file), "--public-key", public_key, "--dry-run")
        checks["tampered_descriptor_rejected"] = (
            tamper_proc.returncode != 0
            and not (home / "plugin-packages.json").exists()
        )

        preview_proc = cli(*base, "--public-key", public_key, "--dry-run", "--engine-version", "1.5.0")
        preview = json.loads(preview_proc.stdout) if preview_proc.returncode == 0 and preview_proc.stdout.strip() else {}
        plan_id = str(preview.get("planId") or "")
        actions = preview.get("actions") or []
        details["planId"] = plan_id
        checks["offline_preview_returns_plan"] = (
            preview_proc.returncode == 0
            and bool(plan_id)
            and any(
                action.get("id") == "official/demo"
                and action.get("name") == "official-demo"
                and action.get("operation") == "install"
                and action.get("permissionTier") == "basic"
                for action in actions
            )
        )
        checks["preview_writes_nothing"] = (
            not (home / "plugins").exists()
            and not (home / "plugin-packages.json").exists()
            and not (home / "plugin-center.lock.json").exists()
        )

        no_plan = cli(*base, "--public-key", public_key, "--yes", "--engine-version", "1.5.0")
        checks["apply_requires_plan_id"] = (
            no_plan.returncode == 2
            and "requires a preview and --plan-id" in no_plan.stderr
            and not (home / "plugin-packages.json").exists()
        )
        wrong_plan = cli(
            *base, "--public-key", public_key, "--yes", "--plan-id", "not-the-plan", "--engine-version", "1.5.0"
        )
        checks["wrong_plan_id_rejected"] = (
            wrong_plan.returncode != 0
            and not (home / "plugin-packages.json").exists()
        )

        apply_proc = cli(
            *base, "--public-key", public_key, "--yes", "--plan-id", plan_id, "--engine-version", "1.5.0"
        )
        applied = json.loads(apply_proc.stdout) if apply_proc.returncode == 0 and apply_proc.stdout.strip() else {}
        checks["offline_apply_succeeds"] = (
            apply_proc.returncode == 0
            and applied.get("planId") == plan_id
            and any(entry.get("descriptor", {}).get("id") == "official/demo" for entry in applied.get("installed") or [])
        )

        pkg_state = json.loads((home / "plugin-packages.json").read_text(encoding="utf-8")) if (home / "plugin-packages.json").exists() else {}
        record = next((p for p in pkg_state.get("plugins") or [] if p.get("name") == "official-demo"), {})
        details["pluginRecord"] = record
        checks["plugin_state_records_offline_import"] = (
            record.get("source") == "plugincenter:official/demo"
            and record.get("root") == "plugins/official-demo"
            and record.get("version") == "1.0.0"
            and record.get("enabled") is True
            and record.get("authorizedTier") == "basic"
        )
        lock_state = json.loads((home / "plugin-center.lock.json").read_text(encoding="utf-8")) if (home / "plugin-center.lock.json").exists() else {}
        entries = lock_state.get("entries") or []
        checks["center_lock_records_artifact"] = (
            any(
                entry.get("descriptor", {}).get("id") == "official/demo"
                and entry.get("descriptor", {}).get("version") == "1.0.0"
                and entry.get("enabled") is True
                for entry in entries
            )
        )
        installed = home / "plugins" / "official-demo"
        checks["installed_resources_written_without_runtime"] = (
            (installed / "deepzora-plugin.json").is_file()
            and (installed / "skills" / "demo" / "SKILL.md").is_file()
            and not (installed / "bin" / "runner").exists()
            and not (home / "plugins" / ".center-transaction").exists()
        )
        listed = cli("plugin", "list")
        checks["plugin_list_shows_artifact"] = (
            listed.returncode == 0 and "official-demo" in listed.stdout
        )
        checks["offline_cli_without_helper_exec"] = (
            str(empty_bin) in env["PATH"]
            and all((empty_bin / name).is_file() for name in ("git", "npm", "sh", "node", "curl"))
            and not helper_marker.exists()
        )
        details["fakeHelpers"] = ["git", "npm", "sh", "node", "curl"]
        details["helperMarkerPresent"] = helper_marker.exists()

        passed = all(checks.values())
        commit_proc = run(["git", "rev-parse", "HEAD"], cwd=repo, timeout=30)
        commit = commit_proc.stdout.strip() if commit_proc.returncode == 0 else ""
        result = {
            "scenario": "WP-08-cli-offline-import",
            "commit": commit,
            "platform": sys.platform,
            "passed": passed,
            "checks": checks,
            "details": details,
            "homeFiles": sorted(str(path.relative_to(home)) for path in home.rglob("*") if path.is_file()),
        }
        (evidence / "result.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
        (evidence / "verify.log").write_text("\n\n".join(logs) + "\n", encoding="utf-8")
        print(json.dumps(result, indent=2))
        return 0 if passed else 1
    finally:
        shutil.rmtree(temp, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
