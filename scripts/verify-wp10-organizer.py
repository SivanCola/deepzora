#!/usr/bin/env python3
"""Verify the portable docs-organizer sidecar protocol and write-once flow."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import shutil
import subprocess
import tempfile
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-10/evidence/organizer"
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

    with tempfile.TemporaryDirectory(prefix="deepzora-wp10-") as tmp:
        tmp_path = Path(tmp)
        binary = tmp_path / "bin" / "docs-organizer"
        build = subprocess.run(["go", "build", "-o", str(binary), "./examples/docs-organizer"], cwd=repo, text=True, capture_output=True)
        record("build-sidecar", build.returncode == 0 and binary.exists(), build.stderr.strip())
        if build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n")
            return 1
        unit_tests = subprocess.run(
            ["go", "test", "./examples/docs-organizer", "-count=1"],
            cwd=repo, text=True, capture_output=True,
        )
        record(
            "organizer-go-tests",
            unit_tests.returncode == 0 and "ok" in unit_tests.stdout,
            unit_tests.stdout.strip()[-500:],
        )
        cli_bin = tmp_path / "bin" / "deepzora"
        cli_build = subprocess.run(
            ["go", "build", "-o", str(cli_bin), "./cmd/deepzora"],
            cwd=repo, text=True, capture_output=True,
        )
        record("build-cli-install", cli_build.returncode == 0 and cli_bin.exists(), cli_build.stderr.strip()[-500:])
        installed_bin = tmp_path / "install-home" / "plugins" / "docs-organizer" / "bin" / "docs-organizer"
        if cli_build.returncode == 0:
            stage = tmp_path / "packages" / "docs-organizer"
            shutil.copytree(repo / "examples/docs-organizer/skills", stage / "skills")
            shutil.copy2(repo / "examples/docs-organizer/deepzora-plugin.json", stage / "deepzora-plugin.json")
            (stage / "bin").mkdir(parents=True)
            shutil.copy2(binary, stage / "bin" / "docs-organizer")
            install_home = tmp_path / "install-home"
            install_home.mkdir()
            install_env = {**os.environ, "DEEPZORA_HOME": str(install_home)}
            dry = subprocess.run(
                [str(cli_bin), "plugin", "install", str(stage), "--dry-run"],
                cwd=repo, env=install_env, text=True, capture_output=True,
            )
            try:
                dry_json = json.loads(dry.stdout or "{}")
            except json.JSONDecodeError:
                dry_json = {}
            plan_id = str(dry_json.get("planId", ""))
            dry_action = next((a for a in dry_json.get("actions", []) if isinstance(a, dict) and a.get("name") == "docs-organizer"), {})
            dry_ok = (
                dry.returncode == 0
                and dry_json.get("ok") is True
                and dry_json.get("applied") is False
                and bool(plan_id)
                and dry_action.get("kind") == "plugin"
                and dry_action.get("manifestKind") == "deepzora"
                and dry_action.get("compatibility") == "full"
                and (dry_action.get("runtime") or {}).get("capabilities") == ["ui"]
                and not (install_home / "plugins" / "docs-organizer").exists()
            )
            apply = subprocess.run(
                [str(cli_bin), "plugin", "install", str(stage), "--yes", "--plan-id", plan_id],
                cwd=repo, env=install_env, text=True, capture_output=True,
            )
            try:
                apply_json = json.loads(apply.stdout or "{}")
            except json.JSONDecodeError:
                apply_json = {}
            state_path = install_home / "plugin-packages.json"
            state = json.loads(state_path.read_text()) if state_path.exists() else {}
            recorded = next((p for p in state.get("plugins", []) if isinstance(p, dict) and p.get("name") == "docs-organizer"), {})
            listed = subprocess.run(
                [str(cli_bin), "plugin", "list"],
                cwd=repo, env=install_env, text=True, capture_output=True,
            )
            apply_ok = (
                apply.returncode == 0
                and apply_json.get("ok") is True
                and apply_json.get("applied") is True
                and installed_bin.exists()
                and os.access(installed_bin, os.X_OK)
                and recorded.get("enabled") is True
                and recorded.get("version") == "0.1.0"
                and recorded.get("manifestKind") == "deepzora"
                and "docs-organizer\tenabled\t0.1.0" in listed.stdout
                and (install_home / "plugins" / "docs-organizer" / "deepzora-plugin.json").exists()
                and (install_home / "plugins" / "docs-organizer" / "skills").is_dir()
            )
            record(
                "plugin-install-dry-run-apply",
                dry_ok and apply_ok,
                {
                    "planId": plan_id,
                    "dryApplied": dry_json.get("applied"),
                    "dryAction": dry_action,
                    "applyOk": apply_json.get("ok"),
                    "applyApplied": apply_json.get("applied"),
                    "installedBinary": installed_bin.exists(),
                    "installedExecutable": installed_bin.exists() and os.access(installed_bin, os.X_OK),
                    "recorded": recorded,
                    "list": listed.stdout.strip(),
                },
            )
        manifest = json.loads((repo / "examples/docs-organizer/deepzora-plugin.json").read_text())
        actions = sorted(p["id"] for p in manifest.get("provides", []) if p.get("kind") == "uiaction")
        record("manifest-ui-actions", actions == ["apply", "cancel", "organize"] and manifest.get("runtime", {}).get("capabilities") == ["ui"], actions)
        deps_proc = subprocess.run(
            ["go", "list", "-deps", "./examples/docs-organizer"],
            cwd=repo, text=True, capture_output=True,
        )
        non_std_proc = subprocess.run(
            ["go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "./examples/docs-organizer"],
            cwd=repo, text=True, capture_output=True,
        )
        all_deps = [line.strip() for line in deps_proc.stdout.splitlines() if line.strip()]
        non_std = [line.strip() for line in non_std_proc.stdout.splitlines() if line.strip()]
        net_deps = [dep for dep in all_deps if dep == "net" or dep.startswith("net/")]
        record(
            "portable-no-internal-no-net",
            deps_proc.returncode == 0
            and non_std_proc.returncode == 0
            and non_std == ["github.com/SivanCola/deepzora/examples/docs-organizer"]
            and not net_deps,
            {"nonStandard": non_std, "netDeps": net_deps},
        )

        workspace = tmp_path / "workspace"
        docs = workspace / "docs"
        docs.mkdir(parents=True)
        (docs / "intro.md").write_text("# Intro\n")
        (workspace / "api-reference.md").write_text("# API\n")
        (workspace / "notes.md").write_text("# Notes\n")

        proc = subprocess.Popen([str(binary)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1)
        next_id = 0
        publishes: list[dict] = []

        def write_message(message: dict) -> None:
            assert proc.stdin is not None
            proc.stdin.write(json.dumps(message) + "\n")
            proc.stdin.flush()

        def read_until_response(request_id: str) -> dict:
            assert proc.stdout is not None
            while True:
                line = proc.stdout.readline()
                if not line:
                    raise RuntimeError("sidecar closed stdout; stderr=" + (proc.stderr.read() if proc.stderr else ""))
                msg = json.loads(line)
                if msg.get("method") == "host/ui/publish":
                    publishes.append(msg["params"])
                    write_message({"jsonrpc": "2.0", "id": msg["id"], "result": {"accepted": True}})
                    continue
                if msg.get("method") == "host/ui/request":
                    write_message({"jsonrpc": "2.0", "id": msg["id"], "result": {"cancelled": True}})
                    continue
                if str(msg.get("id")) == str(request_id):
                    if "error" in msg:
                        raise RuntimeError(f"rpc error: {msg['error']}")
                    return msg.get("result", {})

        def request(method: str, params: dict) -> dict:
            nonlocal next_id
            next_id += 1
            rid = f"host-{next_id}"
            write_message({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
            return read_until_response(rid)

        try:
            init = request("extension/initialize", {
                "protocolVersion": "2",
                "protocolId": "deepzora.extension.v2",
                "manifest": {"uiActions": ["organize", "apply", "cancel"], "capabilities": ["ui"]},
                "session": {"sessionId": "sess-1", "workspaceRoot": str(workspace), "generation": 7},
                "capabilities": {"contentRefs": True, "uiHost": "desktop", "protocolVersion": "2"},
                "dependencySchemaVersion": 1,
            })
            declared = sorted(a["actionId"] for a in init.get("uiActions", []))
            record("initialize", init.get("protocolVersion") == "2" and init.get("name") == "docs-organizer" and declared == ["apply", "cancel", "organize"], {"declared": declared})
            write_message({"jsonrpc": "2.0", "method": "extension/initialized", "params": {}})

            canceled = request("extension/ui/action", {"actionId": "cancel", "sessionId": "sess-1", "generation": 7, "args": {}})
            record("cancel-writes-nothing", canceled.get("accepted") is True and not (workspace / "organize-summary.md").exists() and any(p["kind"] == "notification" for p in publishes), canceled)

            organized = request("extension/ui/action", {"actionId": "organize", "sessionId": "sess-1", "generation": 7, "args": {}})
            panel = next((p for p in publishes if p["kind"] == "panel"), None)
            panel_items = sorted(item["id"] for item in (panel or {}).get("payload", {}).get("items", []))
            panel_ok = (
                organized.get("accepted") is True
                and panel is not None
                and panel["surfaceId"] == "organizer-panel"
                and panel["payload"].get("draggable") is True
                and sorted(panel["payload"].get("buckets", []), key=lambda b: b["id"]) == [{"id": "archive", "label": "Archive"}, {"id": "guides", "label": "Guides"}, {"id": "reference", "label": "Reference"}]
                and panel_items == ["api-reference.md", "docs/intro.md", "notes.md"]
                and sorted(a["actionId"] for a in panel["payload"].get("actions", [])) == ["apply", "cancel"]
                and not (workspace / "organize-summary.md").exists()
            )
            record("organize-publishes-panel", panel_ok, {"items": panel_items, "surface": panel.get("surfaceId") if panel else None})

            assignments = json.dumps([
                {"id": "docs/intro.md", "bucket": "archive"},
                {"id": "api-reference.md", "bucket": "guides"},
                {"id": "notes.md", "bucket": "reference"},
            ])
            applied = request("extension/ui/action", {"actionId": "apply", "sessionId": "sess-1", "generation": 7, "args": {"surfaceId": "organizer-panel", "items": assignments}})
            summary = workspace / "organize-summary.md"
            first_body = summary.read_text() if summary.exists() else ""
            first_hash = hashlib.sha256(first_body.encode()).hexdigest() if summary.exists() else ""
            record(
                "apply-writes-one-summary",
                applied.get("accepted") is True and summary.exists()
                and "## Archive\n- docs/intro.md" in first_body
                and "## Guides\n- api-reference.md" in first_body
                and "## Reference\n- notes.md" in first_body,
                {"message": applied.get("message")},
            )

            applied_again = request("extension/ui/action", {"actionId": "apply", "sessionId": "sess-1", "generation": 7, "args": {"surfaceId": "organizer-panel", "items": assignments}})
            second_body = summary.read_text() if summary.exists() else ""
            second_hash = hashlib.sha256(second_body.encode()).hexdigest() if summary.exists() else ""
            record(
                "repeat-apply-does-not-duplicate",
                applied_again.get("accepted") is True and "already exists" in str(applied_again.get("message", ""))
                and summary.exists() and first_hash == second_hash,
                {"message": applied_again.get("message"), "sha256": first_hash},
            )

            request("extension/shutdown", {"timeoutMillis": 1000})
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()

        installed_ok = False
        installed_detail: dict[str, object] = {}
        if installed_bin.exists() and os.access(installed_bin, os.X_OK):
            install_ws = tmp_path / "install-workspace"
            install_ws.mkdir()
            installed_proc = subprocess.Popen(
                [str(installed_bin)], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                stderr=subprocess.PIPE, text=True, bufsize=1,
            )
            try:
                assert installed_proc.stdin is not None and installed_proc.stdout is not None
                init_payload = {
                    "jsonrpc": "2.0", "id": "installed-1", "method": "extension/initialize",
                    "params": {
                        "protocolVersion": "2",
                        "protocolId": "deepzora.extension.v2",
                        "manifest": {"uiActions": ["organize", "apply", "cancel"], "capabilities": ["ui"]},
                        "session": {"sessionId": "installed-sess", "workspaceRoot": str(install_ws), "generation": 1},
                        "capabilities": {"contentRefs": True, "uiHost": "desktop", "protocolVersion": "2"},
                        "dependencySchemaVersion": 1,
                    },
                }
                installed_proc.stdin.write(json.dumps(init_payload) + "\n")
                installed_proc.stdin.flush()
                init_result: dict = {}
                while True:
                    line = installed_proc.stdout.readline()
                    if not line:
                        break
                    msg = json.loads(line)
                    if str(msg.get("id")) == "installed-1":
                        if "error" in msg:
                            raise RuntimeError(f"installed sidecar initialize error: {msg['error']}")
                        init_result = msg.get("result", {})
                        break
                    if msg.get("method") == "host/ui/publish":
                        installed_proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": msg["id"], "result": {"accepted": True}}) + "\n")
                        installed_proc.stdin.flush()
                installed_proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": "installed-2", "method": "extension/shutdown", "params": {"timeoutMillis": 1000}}) + "\n")
                installed_proc.stdin.flush()
                installed_declared = sorted(a["actionId"] for a in init_result.get("uiActions", []))
                installed_ok = (
                    init_result.get("protocolVersion") == "2"
                    and init_result.get("name") == "docs-organizer"
                    and installed_declared == ["apply", "cancel", "organize"]
                )
                installed_detail = {"protocolVersion": init_result.get("protocolVersion"), "name": init_result.get("name"), "uiActions": installed_declared}
            except Exception as error:
                installed_detail = {"error": str(error)}
            finally:
                installed_proc.terminate()
                try:
                    installed_proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    installed_proc.kill()
        record("installed-runtime-initialize", installed_ok, installed_detail)

        summary_doc = {
            "commit": subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
            "platform": {"system": platform.system(), "machine": platform.machine()},
            "panel": panel if "panel" in locals() else None,
            "checks": checks,
            "passed": ok_all,
        }
        (evidence / "evidence.json").write_text(json.dumps(summary_doc, indent=2, ensure_ascii=False) + "\n")
        (evidence / "verify.log").write_text("\n".join(logs) + "\n")
        print(json.dumps(checks, indent=2, ensure_ascii=False))
        return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
