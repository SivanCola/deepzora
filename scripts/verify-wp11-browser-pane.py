#!/usr/bin/env python3
"""Verify the WP-11 embedded browser prototype (sidecar engine + Rune NativeSurface).

Two engine backends share one wire protocol and Rune pane:
  * synthetic-windowless: deterministic in-repo paint engine (no CEF build needed)
  * cef-windowless: a real windowless CEF (Chromium Embedded Framework) sidecar
    assembled as a macOS .app bundle with Helper/GPU/Renderer/Plugin/Alerts apps.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
CHECKS: dict[str, dict[str, object]] = {}
LOGS: list[str] = []

BLUE = [37, 99, 235]
ORANGE = [234, 88, 12]
CHROME = [28, 32, 40]
BG_INITIAL = [232, 245, 236]
BG_SECOND = [244, 236, 228]

APP_NAME = "Deepzora Browser Engine"
BUNDLE_ID = "com.deepzora.browser-engine"
HELPER_SUFFIXES = [
    ("", "helper"),
    (" (GPU)", "helper.gpu"),
    (" (Renderer)", "helper.renderer"),
    (" (Plugin)", "helper.plugin"),
    (" (Alerts)", "helper.alerts"),
]


def record(name: str, ok: bool, detail: object = "") -> bool:
    CHECKS[name] = {"ok": bool(ok), "detail": detail}
    line = f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}"
    LOGS.append(line)
    print(line, flush=True)
    return bool(ok)


def parse_last_json(stdout: str) -> dict[str, object]:
    for line in reversed(stdout.splitlines()):
        line = line.strip()
        if not line:
            continue
        try:
            parsed = json.loads(line)
        except Exception:
            continue
        if isinstance(parsed, dict):
            return parsed
    return {}


def process_exists(pattern: str) -> list[str]:
    proc = subprocess.run(["pgrep", "-fl", pattern], text=True, capture_output=True)
    return [line for line in proc.stdout.splitlines() if line.strip()]


def plist(title: str, identifier: str, executable: str) -> str:
    return f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>{title}</string>
<key>CFBundleDisplayName</key><string>{title}</string>
<key>CFBundleIdentifier</key><string>{identifier}</string>
<key>CFBundleExecutable</key><string>{executable}</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>0.0.0</string>
<key>CFBundleShortVersionString</key><string>0.0.0</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>LSUIElement</key><string>1</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
"""


def assemble_cef_bundle(repo: Path, dest: Path, evidence: Path) -> Path:
    engine_dir = repo / "desktop-rust/browser-engine"
    main_bin = engine_dir / "target/debug/deepzora-browser-engine"
    helper_bin = engine_dir / "target/debug/deepzora-browser-engine-helper"
    frameworks = sorted(engine_dir.glob("target/debug/build/cef-dll-sys-*/out/cef_macos_aarch64/Chromium Embedded Framework.framework"))
    if not main_bin.is_file() or not helper_bin.is_file() or not frameworks:
        raise RuntimeError(
            f"CEF build artifacts missing: main={main_bin.is_file()} helper={helper_bin.is_file()} frameworks={len(frameworks)}"
        )
    framework = frameworks[-1]
    app = dest / f"{APP_NAME}.app"
    contents = app / "Contents"
    for sub in ("MacOS", "Frameworks", "Resources"):
        (contents / sub).mkdir(parents=True, exist_ok=True)
    shutil.copy2(main_bin, contents / "MacOS" / APP_NAME)
    (contents / "Info.plist").write_text(plist(APP_NAME, BUNDLE_ID, APP_NAME), encoding="utf-8")
    # Keep the assembled prototype bundle self-contained: external symlinks
    # make macOS code-signature validation fail for CEF helper processes.
    framework_dest = contents / "Frameworks" / "Chromium Embedded Framework.framework"
    clone = subprocess.run(["cp", "-cR", str(framework), str(framework_dest)], text=True, capture_output=True)
    if clone.returncode != 0:
        if framework_dest.exists() or framework_dest.is_symlink():
            shutil.rmtree(framework_dest) if framework_dest.is_dir() and not framework_dest.is_symlink() else framework_dest.unlink()
        shutil.copytree(framework, framework_dest, symlinks=True)
    resources = framework / "Resources"
    for name in (
        "icudtl.dat",
        "chrome_100_percent.pak",
        "chrome_200_percent.pak",
        "resources.pak",
        "v8_context_snapshot.arm64.bin",
        "gpu_shader_cache.bin",
    ):
        src = resources / name
        if src.exists():
            shutil.copy2(src, contents / "Resources" / name)
    for suffix, ident_suffix in HELPER_SUFFIXES:
        helper_name = f"{APP_NAME} Helper{suffix}"
        helper_app = contents / "Frameworks" / f"{helper_name}.app"
        (helper_app / "Contents" / "MacOS").mkdir(parents=True, exist_ok=True)
        shutil.copy2(helper_bin, helper_app / "Contents" / "MacOS" / helper_name)
        (helper_app / "Contents" / "Info.plist").write_text(
            plist(helper_name, f"{BUNDLE_ID}.{ident_suffix}", helper_name), encoding="utf-8"
        )
        subprocess.run(
            ["/usr/bin/codesign", "--force", "--sign", "-", str(helper_app)],
            text=True,
            capture_output=True,
        )
    subprocess.run(
        ["/usr/bin/codesign", "--force", "--deep", "--sign", "-", str(app)],
        text=True,
        capture_output=True,
    )
    (evidence / "cef-bundle.txt").write_text(
        f"app={app}\nmain={contents / 'MacOS' / APP_NAME}\nframework={framework}\nhelpers={len(HELPER_SUFFIXES)}\n",
        encoding="utf-8",
    )
    return contents / "MacOS" / APP_NAME


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(REPO))
    parser.add_argument("--evidence", default="")
    parser.add_argument("--backend", choices=("synthetic", "cef"), default="synthetic")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    backend_name = "synthetic-windowless" if args.backend == "synthetic" else "cef-windowless"
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-11/evidence/browser-pane" / args.backend
    )
    evidence.mkdir(parents=True, exist_ok=True)
    cargo_env = {**os.environ, "CARGO_NET_OFFLINE": "true", "CMAKE_BUILD_PARALLEL_LEVEL": "8"}
    engine_dir = repo / "desktop-rust/browser-engine"

    engine_build_args = ["cargo", "build", "--offline", "--manifest-path", "Cargo.toml"]
    if args.backend == "cef":
        engine_build_args += ["--features", "cef", "--bins"]
    engine_build = subprocess.run(
        engine_build_args,
        cwd=engine_dir,
        env=cargo_env,
        text=True,
        capture_output=True,
    )
    (evidence / "engine-build.log").write_text(engine_build.stdout + engine_build.stderr, encoding="utf-8")
    engine_bin = engine_dir / "target/debug/deepzora-browser-engine"
    record(
        "build-browser-engine",
        engine_build.returncode == 0 and engine_bin.is_file(),
        engine_build.stderr.strip()[-2000:],
    )
    if args.backend == "cef":
        helper_bin = engine_dir / "target/debug/deepzora-browser-engine-helper"
        record(
            "build-cef-helper",
            engine_build.returncode == 0 and helper_bin.is_file(),
            str(helper_bin),
        )
    engine_tests = subprocess.run(
        ["cargo", "test", "--offline", "--manifest-path", "Cargo.toml"],
        cwd=engine_dir,
        env=cargo_env,
        text=True,
        capture_output=True,
    )
    (evidence / "engine-tests.txt").write_text(engine_tests.stdout + engine_tests.stderr, encoding="utf-8")
    engine_passed = int(re.search(r"(\d+) passed", engine_tests.stdout).group(1)) if re.search(r"(\d+) passed", engine_tests.stdout) else 0
    record(
        "browser-engine-unit-tests",
        engine_tests.returncode == 0 and engine_passed >= 3,
        engine_tests.stdout.strip()[-1000:],
    )
    pane_build = subprocess.run(
        ["cargo", "build", "--offline", "-p", "browser-pane", "--example", "browser_pane"],
        cwd=repo / "desktop-rust",
        env=cargo_env,
        text=True,
        capture_output=True,
    )
    record("build-browser-pane", pane_build.returncode == 0, pane_build.stderr.strip()[-2000:])
    pane_tests = subprocess.run(
        ["cargo", "test", "--offline", "-p", "browser-pane"],
        cwd=repo / "desktop-rust",
        env=cargo_env,
        text=True,
        capture_output=True,
    )
    (evidence / "browser-pane-tests.txt").write_text(pane_tests.stdout + pane_tests.stderr, encoding="utf-8")
    pane_passed = int(re.search(r"(\d+) passed", pane_tests.stdout).group(1)) if re.search(r"(\d+) passed", pane_tests.stdout) else 0
    record(
        "browser-pane-unit-tests",
        pane_tests.returncode == 0 and pane_passed >= 5,
        pane_tests.stdout.strip()[-1000:],
    )
    if not all(entry["ok"] for entry in CHECKS.values()):
        (evidence / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
        (evidence / "result.json").write_text(json.dumps({"ok": False, "checks": CHECKS}, indent=2) + "\n", encoding="utf-8")
        return 1
    example = repo / "desktop-rust/target/debug/examples/browser_pane"

    with tempfile.TemporaryDirectory(prefix="wp11b-", dir="/tmp") as tmp_name:
        tmp = Path(tmp_name)
        if args.backend == "cef":
            try:
                engine_exec = assemble_cef_bundle(repo, tmp / "bundle", evidence)
                bundle_ok = engine_exec.is_file()
            except Exception as error:
                engine_exec = engine_bin
                bundle_ok = False
                record("assemble-cef-bundle", False, str(error))
            if bundle_ok:
                record("assemble-cef-bundle", True, str(engine_exec))
        else:
            engine_exec = engine_bin
        socket = tmp / "browser-engine.sock"
        run_env = {**os.environ, "DEEPZORA_BROWSER_BACKEND": args.backend}
        self_proc = subprocess.run(
            [str(example), "--self-test", str(engine_exec), str(socket)],
            cwd=repo,
            env=run_env,
            text=True,
            capture_output=True,
            timeout=180,
        )
        (evidence / "self-test-stdout.txt").write_text(self_proc.stdout, encoding="utf-8")
        (evidence / "self-test-stderr.txt").write_text(self_proc.stderr, encoding="utf-8")
        summary = parse_last_json(self_proc.stdout)
        (evidence / "self-test-summary.json").write_text(
            json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        engine = summary.get("engine") or {}
        tab = summary.get("tab") or {}
        rune_surface = summary.get("runeSurface") or {}
        snap_initial = summary.get("snapshotInitial") or {}
        surf_initial = summary.get("surfaceInitial") or {}
        samples_initial = surf_initial.get("samples") or {}
        rune_input = summary.get("runeInput") or {}
        snap_click = summary.get("snapshotAfterClick") or {}
        surf_click = summary.get("surfaceAfterClick") or {}
        samples_click = surf_click.get("samples") or {}
        snap_text = summary.get("snapshotText") or {}
        snap_nav = summary.get("snapshotNavigate") or {}
        surf_nav = summary.get("surfaceNavigate") or {}
        samples_nav = surf_nav.get("samples") or {}
        snap_resize = summary.get("snapshotResize") or {}
        surf_resize = summary.get("surfaceResize") or {}
        samples_resize = surf_resize.get("samples") or {}
        invalid = summary.get("invalidUrl") or {}
        shutdown = summary.get("shutdown") or {}

        record(
            "self-test-exit-zero",
            self_proc.returncode == 0 and summary.get("ok") is True,
            {"exit": self_proc.returncode, "error": summary.get("error")},
        )
        record(
            "sidecar-separate-process",
            engine.get("protocolVersion") == 1
            and engine.get("engine") == "deepzora-browser-engine"
            and engine.get("backend") == backend_name
            and isinstance(engine.get("pid"), int)
            and engine.get("pid") not in (0, summary.get("clientPid"))
            and summary.get("clientPid") != engine.get("pid"),
            {"clientPid": summary.get("clientPid"), "engine": engine},
        )
        expected_title = "deepzora.test" if args.backend == "synthetic" else "WP11 CEF First"
        record(
            "open-tab",
            tab.get("tabId") == "tab-1"
            and tab.get("url") == "https://deepzora.test/docs"
            and expected_title in str(tab.get("title"))
            and tab.get("width") == 480
            and tab.get("height") == 320,
            tab,
        )
        record(
            "rune-native-surface-element",
            rune_surface.get("foundElement") is True
            and (rune_surface.get("registeredSurfaces") or 0) >= 1
            and rune_surface.get("matchesPaneSurface") is True,
            rune_surface,
        )
        record(
            "initial-native-surface-frame",
            surf_initial.get("lastError") is None
            and (surf_initial.get("frames") or 0) >= 1
            and surf_initial.get("latestId") == surf_initial.get("lastSeq")
            and surf_initial.get("latestSize") == [480, 320]
            and surf_initial.get("latestFormat") == "Bgra"
            and surf_initial.get("lastFrameBytes") == 480 * 320 * 4
            and bool(surf_initial.get("lastFrameHash"))
            and samples_initial.get("chrome") == CHROME + [255]
            and samples_initial.get("background") == BG_INITIAL + [255]
            and samples_initial.get("button") == BLUE + [255],
            surf_initial,
        )
        record(
            "rune-pointer-input-to-sidecar",
            (rune_input.get("pointerMoves") or 0) >= 1
            and rune_input.get("clicksSent") == 1
            and rune_input.get("hover") == [100.0, 130.0],
            rune_input,
        )
        record(
            "native-surface-frame-after-click",
            (surf_click.get("frames") or 0) > (surf_initial.get("frames") or 0)
            and surf_click.get("lastError") is None
            and surf_click.get("latestId") == surf_click.get("lastSeq")
            and surf_click.get("latestSize") == [480, 320]
            and surf_click.get("latestFormat") == "Bgra"
            and bool(surf_click.get("lastFrameHash"))
            and surf_click.get("lastFrameHash") != surf_initial.get("lastFrameHash")
            and samples_click.get("button") == ORANGE + [255]
            and samples_click.get("background") == BG_INITIAL + [255]
            and samples_click.get("chrome") == CHROME + [255],
            surf_click,
        )
        record(
            "navigate-updates-frame",
            snap_nav.get("url") == "https://deepzora.test/second"
            and (surf_nav.get("frames") or 0) > (surf_click.get("frames") or 0)
            and surf_nav.get("lastError") is None
            and surf_nav.get("latestId") == surf_nav.get("lastSeq")
            and surf_nav.get("latestSize") == [480, 320]
            and samples_nav.get("background") == BG_SECOND + [255]
            and surf_nav.get("lastFrameHash") != surf_click.get("lastFrameHash"),
            {"snapshot": snap_nav, "surface": surf_nav},
        )
        record(
            "resize-updates-native-surface",
            snap_resize.get("width") == 640
            and snap_resize.get("height") == 400
            and (surf_resize.get("frames") or 0) > (surf_nav.get("frames") or 0)
            and surf_resize.get("lastError") is None
            and surf_resize.get("latestId") == surf_resize.get("lastSeq")
            and surf_resize.get("latestSize") == [640, 400]
            and surf_resize.get("lastFrameBytes") == 640 * 400 * 4
            and samples_resize.get("width") == 640
            and samples_resize.get("height") == 400
            and samples_resize.get("background") == BG_SECOND + [255]
            and bool(surf_resize.get("lastFrameHash")),
            {"snapshot": snap_resize, "surface": surf_resize},
        )
        if args.backend == "synthetic":
            record(
                "initial-snapshot-state",
                snap_initial.get("clicks") == 0
                and snap_initial.get("buttonHighlighted") is False
                and snap_initial.get("buttonColor") == BLUE
                and snap_initial.get("background") == BG_INITIAL,
                snap_initial,
            )
            record(
                "click-snapshot-state",
                snap_click.get("clicks") == 1
                and snap_click.get("buttonHighlighted") is True
                and snap_click.get("buttonColor") == ORANGE
                and snap_click.get("lastClick") == [100.0, 130.0],
                snap_click,
            )
            record(
                "text-input-roundtrip",
                snap_text.get("text") == "hello"
                and snap_text.get("clicks") == 1
                and snap_text.get("buttonHighlighted") is True,
                snap_text,
            )
            record(
                "navigate-snapshot-state",
                snap_nav.get("background") == BG_SECOND
                and snap_nav.get("text") == "hello"
                and samples_nav.get("button") == ORANGE + [255],
                {"snapshot": snap_nav, "surface": surf_nav},
            )
        else:
            record(
                "cef-initial-title",
                "WP11 CEF First" in str(snap_initial.get("title")),
                snap_initial.get("title"),
            )
            record(
                "cef-click-updates-page-title",
                "WP11 CEF Clicked 1" in str(snap_click.get("title")),
                snap_click.get("title"),
            )
            record(
                "cef-text-input",
                "WP11 CEF Text hello" in str(snap_text.get("title")),
                snap_text.get("title"),
            )
            record(
                "cef-navigate-title-and-button",
                "WP11 CEF Second" in str(snap_nav.get("title"))
                and samples_nav.get("background") == BG_SECOND + [255]
                and samples_nav.get("button") == BLUE + [255],
                {"title": snap_nav.get("title"), "samples": samples_nav},
            )
        record(
            "url-policy-rejects-file-scheme",
            invalid.get("rejected") is True
            and invalid.get("code") == -32602
            and "not allowed" in str(invalid.get("message", "")),
            invalid,
        )
        record(
            "close-tab-and-shutdown",
            (summary.get("close") or {}).get("closed") is True
            and shutdown.get("completed") is True
            and shutdown.get("exitCode") == 0
            and shutdown.get("killed") is False
            and "panic" not in str(shutdown.get("stderr", "")).lower(),
            {"close": summary.get("close"), "shutdown": shutdown},
        )
        record("engine-exited-after-shutdown", not process_exists(str(socket)), process_exists(str(socket)))
        if args.backend == "cef":
            leftovers = process_exists(f"{APP_NAME} Helper")
            record("cef-helpers-exited", not leftovers, leftovers)

        window_socket = tmp / "browser-window.sock"
        window_proc = subprocess.run(
            [str(example), "--window-smoke", str(engine_exec), str(window_socket)],
            cwd=repo,
            env=run_env,
            text=True,
            capture_output=True,
            timeout=120,
        )
        (evidence / "window-smoke-stdout.txt").write_text(window_proc.stdout, encoding="utf-8")
        (evidence / "window-smoke-stderr.txt").write_text(window_proc.stderr, encoding="utf-8")
        window_summary = parse_last_json(window_proc.stdout)
        (evidence / "window-smoke-summary.json").write_text(
            json.dumps(window_summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
        )
        window_status = window_summary.get("status") or {}
        window_shutdown = window_summary.get("shutdown") or {}
        record(
            "window-smoke-native-surface",
            window_proc.returncode == 0
            and window_summary.get("ok") is True
            and window_summary.get("mode") == "window-smoke"
            and window_summary.get("backend") == backend_name
            and isinstance(window_summary.get("enginePid"), int)
            and window_summary.get("enginePid") not in (0, window_summary.get("clientPid"))
            and (window_status.get("frames") or 0) >= 1
            and window_status.get("width") == 480
            and window_status.get("height") == 320
            and window_status.get("lastError") is None
            and bool(window_status.get("lastFrameHash"))
            and window_shutdown.get("completed") is True
            and window_shutdown.get("exitCode") == 0
            and window_shutdown.get("killed") is False,
            {"summary": window_summary, "exit": window_proc.returncode},
        )
        record("window-engine-exited", not process_exists(str(window_socket)), process_exists(str(window_socket)))
        if args.backend == "cef":
            leftovers = process_exists(f"{APP_NAME} Helper")
            record("window-cef-helpers-exited", not leftovers, leftovers)

    ok = all(entry["ok"] for entry in CHECKS.values())
    result = {
        "ok": ok,
        "backend": backend_name,
        "passed": sum(1 for entry in CHECKS.values() if entry["ok"]),
        "total": len(CHECKS),
        "checks": CHECKS,
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(LOGS) + "\n", encoding="utf-8")
    print(f"{'PASS' if ok else 'FAIL'}: {result['passed']}/{result['total']} checks ({backend_name})")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
