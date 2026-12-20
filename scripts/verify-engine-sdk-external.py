#!/usr/bin/env python3
"""Verify the public Go SDK from a repository-external module.

The check builds a temporary file:// module proxy from the current HEAD commit,
copies the standalone docs-assistant example, and runs it with GOWORK=off, an
empty module cache, and no replace directive in go.mod.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import shutil
import subprocess
import tarfile
import tempfile
import zipfile
from pathlib import Path


def run(cmd: list[str], cwd: Path, env: dict[str, str]) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=str(cwd), env=env, text=True, capture_output=True)


def build_proxy(repo: Path, out: Path) -> tuple[Path, str, str]:
    archive = subprocess.run(["git", "archive", "--format=tar", "HEAD"], cwd=repo, capture_output=True, check=True).stdout
    version = "v0.0.0"
    module_path = "github.com/SivanCola/deepzora"
    escaped = "github.com/!sivan!cola/deepzora"
    vdir = out / escaped / "@v"
    vdir.mkdir(parents=True, exist_ok=True)
    info = {"Version": version, "Time": "2026-12-18T00:00:00Z"}
    (vdir / f"{version}.info").write_text(json.dumps(info))
    go_mod = (repo / "go.mod").read_bytes()
    (vdir / f"{version}.mod").write_bytes(go_mod)
    zip_path = vdir / f"{version}.zip"
    prefix = f"{module_path}@{version}/"
    skip_prefixes = (
        "docs/plans/deepzora-refactor/wp-06/example/",
        "internal/lsp/testdata/lsp/golang/",
    )
    with tarfile.open(fileobj=__import__("io").BytesIO(archive), mode="r:") as tf:
        members = []
        for member in tf.getmembers():
            if not member.isfile():
                continue
            name = member.name.lstrip("./")
            if any(name.startswith(prefix) for prefix in skip_prefixes):
                continue
            if name.endswith("/go.mod") or name.endswith("/go.sum"):
                # Go module zips reject any nested go.mod; evidence/examples in
                # the repository may carry their own standalone module files.
                continue
            members.append((name, member))
        members.sort(key=lambda item: (item[0] != "go.mod", item[0]))
        with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
            for name, member in members:
                f = tf.extractfile(member)
                if f is None:
                    continue
                zf.writestr(prefix + name, f.read())
    digest = hashlib.sha256(zip_path.read_bytes()).hexdigest()
    return zip_path, digest, version


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    example_src = repo / "docs/plans/deepzora-refactor/wp-06/example"
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-06/evidence/sdk-external"
    evidence.mkdir(parents=True, exist_ok=True)
    commit = subprocess.run(["git", "rev-parse", "HEAD"], cwd=repo, text=True, capture_output=True, check=True).stdout.strip()
    go_version = subprocess.run(["go", "version"], cwd=repo, text=True, capture_output=True, check=True).stdout.strip()
    example_mod = (example_src / "go.mod").read_text()
    if "replace " in example_mod:
        raise SystemExit("example go.mod must not contain a replace directive")

    with tempfile.TemporaryDirectory(prefix="deepzora-sdk-external-") as tmp:
        tmp_path = Path(tmp)
        proxy = tmp_path / "proxy"
        zip_path, zip_digest, version = build_proxy(repo, proxy)
        app = tmp_path / "docs-assistant"
        shutil.copytree(example_src, app)
        modcache = tmp_path / "modcache"
        gocache = tmp_path / "gocache"
        modcache.mkdir()
        gocache.mkdir()
        env = os.environ.copy()
        env.update({
            "GOWORK": "off",
            "GOMODCACHE": str(modcache),
            "GOCACHE": str(gocache),
            "GOPROXY": f"file://{proxy},https://proxy.golang.org,direct",
            "GOSUMDB": "off",
            "GONOSUMDB": "*",
            "GOPRIVATE": "",
            "GOFLAGS": "-mod=mod",
            "GOTOOLCHAIN": "local",
            "CGO_ENABLED": "0",
        })
        results: dict[str, object] = {}
        commands = [
            ("go-mod-tidy", ["go", "mod", "tidy"]),
            ("go-list-deps", ["go", "list", "-deps", "."]),
            ("go-run-self-test", ["go", "run", ".", "--self-test"]),
        ]
        forbidden = [
            "github.com/SivanCola/deepzora/internal/cli",
            "github.com/SivanCola/deepzora/desktop",
            "github.com/SivanCola/deepzora/internal/team",
            "github.com/SivanCola/deepzora/internal/browser",
            "github.com/SivanCola/deepzora/internal/botcredentials",
            "frontend/dist",
        ]
        all_ok = True
        for name, cmd in commands:
            proc = run(cmd, app, env)
            (evidence / f"{name}.stdout.txt").write_text(proc.stdout)
            (evidence / f"{name}.stderr.txt").write_text(proc.stderr)
            record = {"command": " ".join(cmd), "exit_code": proc.returncode}
            if name == "go-list-deps":
                hits = [item for item in forbidden if item in proc.stdout]
                record["forbidden_hits"] = hits
                (evidence / "deps.txt").write_text(proc.stdout)
                if hits:
                    all_ok = False
            if name == "go-run-self-test":
                if "SELF-TEST PASS" not in proc.stdout:
                    all_ok = False
                if "external SDK disabled full-trust plugin processes" not in proc.stdout:
                    all_ok = False
            if proc.returncode != 0:
                all_ok = False
            results[name] = record
        (evidence / "go.mod").write_text((app / "go.mod").read_text())
        if (app / "go.sum").exists():
            (evidence / "go.sum").write_text((app / "go.sum").read_text())
        summary = {
            "commit": commit,
            "platform": {
                "system": platform.system(),
                "release": platform.release(),
                "machine": platform.machine(),
            },
            "go_version": go_version,
            "module": "github.com/SivanCola/deepzora",
            "module_version": version,
            "module_zip_sha256": zip_digest,
            "module_zip_bytes": zip_path.stat().st_size,
            "example_go_mod_sha256": hashlib.sha256(example_mod.encode()).hexdigest(),
            "env": {
                "GOWORK": env["GOWORK"],
                "GOMODCACHE": "<empty temporary module cache>",
                "GOCACHE": "<temporary build cache>",
                "GOPROXY": "file://<temporary proxy>,https://proxy.golang.org,direct",
                "GOSUMDB": env["GOSUMDB"],
                "GOFLAGS": env["GOFLAGS"],
                "GOTOOLCHAIN": env["GOTOOLCHAIN"],
                "CGO_ENABLED": env["CGO_ENABLED"],
            },
            "results": results,
            "passed": all_ok,
            "known_limits": [
                "The temporary module proxy verifies a local v0.0.0 snapshot of HEAD; it does not prove a public tagged release.",
                "Windows child-process behavior for the SDK watcher opt-out is not exercised on this platform.",
            ],
        }
        (evidence / "evidence.json").write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n")
        print(json.dumps(summary, indent=2, ensure_ascii=False))
        return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
