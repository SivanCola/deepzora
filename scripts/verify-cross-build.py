#!/usr/bin/env python3
"""Cross-compile key Deepzora Go binaries for macOS/Linux/Windows ARM64/AMD64.

Compile-only evidence: this does not build installers, sign artifacts, or run
the binaries on non-host platforms.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import tempfile
from pathlib import Path

PLATFORMS = [
    ("darwin", "amd64"),
    ("darwin", "arm64"),
    ("linux", "amd64"),
    ("linux", "arm64"),
    ("windows", "amd64"),
    ("windows", "arm64"),
]
BINARIES = [
    ("deepzora", "./cmd/deepzora"),
    ("deepzora-engine", "./cmd/deepzora-engine"),
    ("deepzora-migrate", "./cmd/deepzora-migrate"),
    ("deepzora-launcher", "./cmd/deepzora-launcher"),
    ("deepzora-plugin-example", "./cmd/deepzora-plugin-example"),
    ("desktop", "./desktop/cmd/desktop"),
]


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-03/evidence/cross-build"
    )
    evidence.mkdir(parents=True, exist_ok=True)
    go_version = subprocess.run(
        ["go", "env", "GOVERSION"], cwd=repo, text=True, capture_output=True
    ).stdout.strip()
    commit = subprocess.run(
        ["git", "rev-parse", "HEAD"], cwd=repo, text=True, capture_output=True
    ).stdout.strip()
    checks = []
    ok_all = True
    with tempfile.TemporaryDirectory(prefix="deepzora-cross-build-") as tmp:
        for goos, goarch in PLATFORMS:
            for name, package in BINARIES:
                ext = ".exe" if goos == "windows" else ""
                out = Path(tmp) / f"{name}-{goos}-{goarch}{ext}"
                env = {**os.environ, "CGO_ENABLED": "0", "GOOS": goos, "GOARCH": goarch}
                proc = subprocess.run(
                    ["go", "build", "-o", str(out), package],
                    cwd=repo,
                    env=env,
                    text=True,
                    capture_output=True,
                )
                size = 0
                sha256 = ""
                if proc.returncode == 0 and out.exists():
                    data = out.read_bytes()
                    size = len(data)
                    sha256 = hashlib.sha256(data).hexdigest()
                ok = proc.returncode == 0 and size > 0
                if not ok:
                    ok_all = False
                checks.append(
                    {
                        "os": goos,
                        "arch": goarch,
                        "binary": name,
                        "package": package,
                        "exitCode": proc.returncode,
                        "bytes": size,
                        "sha256": sha256,
                        "stderr": proc.stderr.strip()[-2000:],
                        "ok": ok,
                    }
                )
                print(
                    f"[{'PASS' if ok else 'FAIL'}] {goos}/{goarch} {name} "
                    f"bytes={size} rc={proc.returncode}"
                )
    result = {
        "scenario": "WP-03-cross-compile",
        "commit": commit,
        "goVersion": go_version,
        "platforms": [f"{goos}/{goarch}" for goos, goarch in PLATFORMS],
        "binaries": [name for name, _ in BINARIES],
        "cgoEnabled": False,
        "checks": checks,
        "passed": ok_all,
        "knownLimits": [
            "Compile-only evidence: no installer, signing/notarization, or runtime verification on non-host platforms.",
            "desktop/cmd/desktop is the Go host service binary; Electron/renderer packaging is separate.",
        ],
    }
    (evidence / "result.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    print(f"passed={ok_all} checks={len(checks)} evidence={evidence / 'result.json'}")
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
