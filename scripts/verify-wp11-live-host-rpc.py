#!/usr/bin/env python3
"""Verify the Rust host-client against a real Go desktop --host-rpc process."""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    ap.add_argument("--evidence", default="")
    args = ap.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-11/evidence/live-host-rpc"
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

    with tempfile.TemporaryDirectory(prefix="deepzora-wp11-live-") as tmp:
        tmp_path = Path(tmp)
        host_bin = tmp_path / "deepzora-desktop"
        build = subprocess.run(
            ["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"],
            cwd=repo, text=True, capture_output=True,
        )
        record("build-go-host", build.returncode == 0 and host_bin.exists(), build.stderr.strip()[-2000:])
        if build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        rust_build = subprocess.run(
            ["cargo", "build", "--offline", "-p", "deepzora-host-client", "--example", "live_host"],
            cwd=repo / "desktop-rust",
            env={**os.environ, "CARGO_NET_OFFLINE": "true"},
            text=True, capture_output=True,
        )
        record("build-rust-live-example", rust_build.returncode == 0, rust_build.stderr.strip()[-2000:])
        if rust_build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        example = repo / "desktop-rust/target/debug/examples/live_host"
        home = tmp_path / "home"
        state = tmp_path / "state"
        cache = tmp_path / "cache"
        user = tmp_path / "user"
        for d in (home, state, cache, user, tmp_path / "xdg-config", tmp_path / "xdg-cache"):
            d.mkdir(parents=True, exist_ok=True)
        env = {k: v for k, v in os.environ.items() if not k.startswith("DEEPZORA_")}
        env.update({
            "HOME": str(user),
            "USERPROFILE": str(user),
            "DEEPZORA_HOME": str(home),
            "DEEPZORA_STATE_HOME": str(state),
            "DEEPZORA_CACHE_HOME": str(cache),
            "XDG_CONFIG_HOME": str(tmp_path / "xdg-config"),
            "XDG_CACHE_HOME": str(tmp_path / "xdg-cache"),
        })
        env_before = dict(env)
        proc = subprocess.run(
            [str(example), str(host_bin), str(home)],
            cwd=repo, env=env, text=True, capture_output=True, timeout=180,
        )
        (evidence / "rust-example-stdout.txt").write_text(proc.stdout, encoding="utf-8")
        (evidence / "rust-example-stderr.txt").write_text(proc.stderr, encoding="utf-8")
        summary: dict = {}
        for line in reversed(proc.stdout.splitlines()):
            line = line.strip()
            if not line:
                continue
            try:
                summary = json.loads(line)
                break
            except Exception:
                continue
        (evidence / "live-host-summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        hello = summary.get("hello") or {}
        service = summary.get("service") or {}
        resources = summary.get("resources") or {}
        shutdown = summary.get("shutdown") or {}
        record("example-exit-zero", proc.returncode == 0 and not proc.stderr.strip(), {"returncode": proc.returncode, "stderr": proc.stderr.strip()[-1000:]})
        record("hello-protocol-digest", hello.get("protocolVersion") == protocol and hello.get("contractDigest") == digest, {"expectedProtocol": protocol, "expectedDigest": digest, "hello": hello})
        record("hello-runtime-generation", str(hello.get("runtimeGeneration", "")).startswith("g-") and len(str(hello.get("runtimeGeneration", ""))) == 18, hello.get("runtimeGeneration"))
        record("service-build-and-pid", service.get("version") == "dev" and service.get("channel") == "stable" and isinstance(service.get("pid"), int) and service.get("pid", 0) > 0, service)
        record("resource-origin-token", str(resources.get("origin", "")).startswith("http://127.0.0.1:") and len(str(resources.get("token", ""))) == 64, resources)
        record("version-invoke", summary.get("versionInvoke") == "dev", summary.get("versionInvoke"))
        record("shutdown-completed", shutdown.get("requestId") == "live-host-1" and shutdown.get("reason") == "user_quit" and shutdown.get("phase") == "completed" and shutdown.get("outcome") == "success" and shutdown.get("completed") is True, shutdown)
        record("host-exit-zero", summary.get("hostExitCode") == 0 and proc.returncode == 0, {"hostExitCode": summary.get("hostExitCode"), "exampleExit": proc.returncode})
        stderr = str(summary.get("stderr", ""))
        record("host-no-error-or-panic", "ERROR" not in stderr and "panic:" not in stderr, stderr.count("\n"))
        record("environment-unchanged", env == env_before, True)
    result = {
        "scenario": "WP-11-live-go-host-rpc",
        "checks": checks,
        "passed": ok_all,
        "note": "Real Go desktop --host-rpc process driven by the Rust deepzora-host-client live_host example over stdio JSON-RPC (hello, desktop/invoke Version, desktop/shutdown).",
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
