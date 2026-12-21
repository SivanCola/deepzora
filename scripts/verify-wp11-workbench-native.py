#!/usr/bin/env python3
"""Verify the shared Rune workbench UI renders a native headless snapshot."""
from __future__ import annotations

import argparse
import json
import os
import struct
import subprocess
from pathlib import Path


def png_size(path: Path) -> tuple[int, int]:
    data = path.read_bytes()
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG")
    width, height = struct.unpack(">II", data[16:24])
    return width, height


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--evidence", default="docs/plans/deepzora-refactor/wp-11/evidence/workbench-native")
    args = ap.parse_args()
    repo = Path(__file__).resolve().parent.parent
    evidence = (repo / args.evidence).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    shot = evidence / "workbench-native.png"
    env = {**os.environ, "CARGO_NET_OFFLINE": "true"}
    proc = subprocess.run(
        [
            "cargo", "run", "-p", "deepzora-workbench-ui", "--example", "workbench_snap",
            "--", "--snap", str(shot),
        ],
        cwd=repo / "desktop-rust",
        env=env,
        text=True,
        capture_output=True,
        timeout=300,
    )
    (evidence / "cargo-run.log").write_text(proc.stdout + proc.stderr, encoding="utf-8")
    width, height = (0, 0)
    if shot.exists():
        width, height = png_size(shot)
    log = proc.stdout + proc.stderr
    checks = {
        "cargo_run_exit_zero": proc.returncode == 0,
        "snapshot_created": shot.exists() and shot.stat().st_size > 10_000,
        "png_2x_workbench_size": width == 1920 and height == 1520,
        "rune_logged_frame": "1 frames" in log and "gpu init" in log,
        "no_rune_error": "error" not in proc.stderr.lower() and "panicked" not in log.lower(),
    }
    result = {
        "scenario": "WP-11-workbench-native-headless",
        "commit": subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=repo, text=True, capture_output=True).stdout.strip(),
        "checks": checks,
        "passed": all(checks.values()),
        "snapshot": {"path": str(shot.relative_to(repo)), "bytes": shot.stat().st_size if shot.exists() else 0, "width": width, "height": height},
        "logTail": log.strip().splitlines()[-5:],
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
