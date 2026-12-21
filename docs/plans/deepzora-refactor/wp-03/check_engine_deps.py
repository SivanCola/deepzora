#!/usr/bin/env python3
"""WP-03 dependency gate: public engine package must not pull CLI, desktop host,
embedded Web assets or optional-module implementations.

Usage: python3 check_engine_deps.py [package ...]   (default: ./engine)
Exit 0 only when every package resolves and none of the forbidden imports appear.
"""
from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
FORBIDDEN_PREFIXES = (
    "deepzora/internal/cli",
    "deepzora/desktop",
    "github.com/SivanCola/deepzora/internal/cli",
    "github.com/SivanCola/deepzora/desktop",
    "github.com/SivanCola/deepzora/engine/internal/cli",
    "github.com/SivanCola/deepzora/engine/desktop",
)
OPTIONAL_PREFIXES = (
    "internal/team",
    "internal/teamroster",
    "internal/browser",
    "internal/botcredentials",
)
OPTIONAL_COMPAT = (
    "github.com/SivanCola/deepzora/internal/team",
    "github.com/SivanCola/deepzora/internal/teamroster",
    "github.com/SivanCola/deepzora/internal/browser",
    "github.com/SivanCola/deepzora/internal/botcredentials",
    "github.com/SivanCola/deepzora/engine/internal/team",
    "github.com/SivanCola/deepzora/engine/internal/teamroster",
    "github.com/SivanCola/deepzora/engine/internal/browser",
    "github.com/SivanCola/deepzora/engine/internal/botcredentials",
)


def relative(path: str) -> str:
    for prefix in ("github.com/SivanCola/deepzora/engine/", "github.com/SivanCola/deepzora/", "deepzora/"):
        if path.startswith(prefix):
            return path[len(prefix):]
    return ""


def match(path: str, prefixes: tuple[str, ...]) -> bool:
    rel = relative(path)
    return any(rel == p or rel.startswith(p + "/") for p in prefixes)


def rel_startswith(path: str, prefixes: tuple[str, ...]) -> bool:
    rel = relative(path)
    return any(rel == p or rel.startswith(p + "/") for p in prefixes)


def main() -> int:
    packages = sys.argv[1:] or ["./engine"]
    proc = subprocess.run(
        ["go", "list", "-deps", "-json", *packages],
        cwd=ROOT, capture_output=True, text=True,
    )
    if proc.returncode != 0:
        print("cannot resolve package:", " ".join(packages))
        print(proc.stderr.strip())
        return 2
    dec = json.JSONDecoder()
    buf = proc.stdout
    idx = 0
    bad: list[tuple[str, str]] = []
    deps = 0
    while idx < len(buf):
        while idx < len(buf) and buf[idx].isspace():
            idx += 1
        if idx >= len(buf):
            break
        obj, end = dec.raw_decode(buf, idx)
        idx = end
        pkg = obj.get("ImportPath", "")
        deps += 1
        if rel_startswith(pkg, ("internal/cli", "desktop")):
            bad.append((pkg, "forbidden host/CLI"))
        elif match(pkg, OPTIONAL_PREFIXES):
            bad.append((pkg, "optional module"))
        for pat in obj.get("EmbedPatterns", []) or []:
            if "frontend/dist" in pat or pat.endswith("/dist/*") or pat.startswith("frontend/dist"):
                bad.append((pkg, "embedded web assets: " + pat))
    print(f"packages={deps} violations={len(bad)}")
    for pkg, why in sorted(set(bad)):
        print(f"  {pkg}: {why}")
    return 0 if not bad else 1


if __name__ == "__main__":
    raise SystemExit(main())
