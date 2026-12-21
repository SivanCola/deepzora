#!/usr/bin/env python3
"""Archive Rune license/notices and the locked Rust dependency license manifest."""
from __future__ import annotations

import argparse
import json
import shutil
import subprocess
from pathlib import Path


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--rune-source", default="/tmp/rune-ref")
    ap.add_argument("--evidence", default="docs/plans/deepzora-refactor/wp-02/evidence/licenses")
    args = ap.parse_args()
    repo = Path(__file__).resolve().parent.parent
    evidence = (repo / args.evidence).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    rune = Path(args.rune_source).resolve()
    for name, dest in (("LICENSE", "rune-LICENSE.txt"), ("THIRD_PARTY_NOTICES.md", "rune-THIRD_PARTY_NOTICES.md")):
        src = rune / name
        if not src.exists():
            raise SystemExit(f"missing {src}")
        shutil.copyfile(src, evidence / dest)
    shutil.copyfile(repo / "LICENSE", evidence / "deepzora-LICENSE.txt")
    proc = subprocess.run(
        ["cargo", "metadata", "--format-version", "1", "--locked", "--offline"],
        cwd=repo / "desktop-rust", text=True, capture_output=True, check=True,
    )
    meta = json.loads(proc.stdout)
    cases = []
    for pkg in meta["packages"]:
        lic = pkg.get("license") or ""
        if not lic and not pkg.get("source"):
            lic = "Deepzora workspace crate (see deepzora-LICENSE.txt)"
        try:
            manifest = str(Path(pkg["manifest_path"]).relative_to(repo))
        except ValueError:
            manifest = pkg["manifest_path"]
        cases.append({
            "name": pkg["name"],
            "version": pkg["version"],
            "license": lic or "UNKNOWN",
            "source": pkg.get("source") or "workspace",
            "manifestPath": manifest,
        })
    cases.sort(key=lambda item: (item["name"], item["version"]))
    summary: dict[str, int] = {}
    for item in cases:
        summary[item["license"]] = summary.get(item["license"], 0) + 1
    (evidence / "cargo-licenses.json").write_text(
        json.dumps({"packages": cases, "summary": summary}, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    lines = [
        "# Rust dependency license inventory",
        "",
        "Locked offline cargo metadata manifest for desktop-rust/ (workspace Rune crates included).",
        "",
        "| License | Packages |",
        "| --- | ---: |",
    ]
    for lic, count in sorted(summary.items()):
        lines.append(f"| {lic} | {count} |")
    lines += ["", "| Package | Version | License | Source |", "| --- | --- | --- | --- |"]
    for item in cases:
        lines.append(f"| {item['name']} | {item['version']} | {item['license']} | {item['source']} |")
    (evidence / "cargo-licenses.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    result = {"scenario": "WP-02-license-archive", "packages": len(cases), "summary": summary, "evidence": str(evidence.relative_to(repo))}
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
