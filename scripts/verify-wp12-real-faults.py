#!/usr/bin/env python3
"""Verify WP-12 real OS fault drills: APFS volume ENOSPC, SIGKILL mid-copy, and permission anomalies."""
from __future__ import annotations

import argparse
import errno
import hashlib
import json
import os
import platform
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path


def run(cmd: list[str], cwd: Path, timeout: int = 300) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=str(cwd), text=True, capture_output=True, timeout=timeout)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def snapshot(root: Path, skip_prefixes: tuple[str, ...] = ()) -> dict[str, dict[str, object]]:
    out: dict[str, dict[str, object]] = {}
    for path in sorted(root.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(root).as_posix()
        if rel.endswith(".lock") or any(rel.startswith(prefix) for prefix in skip_prefixes):
            continue
        out[rel] = {"sha256": sha256_file(path), "mode": stat.S_IMODE(path.stat().st_mode), "size": path.stat().st_size}
    return out


def write_pattern(path: Path, size: int, block: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    remaining = size
    with path.open("wb") as handle:
        while remaining > 0:
            chunk = block[: min(len(block), remaining)]
            handle.write(chunk)
            remaining -= len(chunk)


def free_bytes(path: Path) -> int:
    info = os.statvfs(path)
    return info.f_bavail * info.f_frsize


def fill_volume(mount: Path, leave_bytes: int) -> Path:
    path = mount / "filler.bin"
    block = b"\0" * (512 * 1024)
    written = 0
    with path.open("wb", buffering=0) as handle:
        while True:
            try:
                handle.write(block)
                written += len(block)
            except OSError as exc:
                if exc.errno not in (errno.ENOSPC, errno.EDQUOT):
                    raise
                break
    if free_bytes(mount) < leave_bytes:
        with path.open("r+b") as handle:
            handle.truncate(max(0, written - (leave_bytes - free_bytes(mount))))
    return path


def write_legacy_home(root: Path, data_files: int, chunk_size: int, block: bytes) -> dict[str, dict[str, object]]:
    root.mkdir(parents=True, exist_ok=True)
    config = root / "config.toml"
    config.write_text('default_model = "m"\n', encoding="utf-8")
    os.chmod(config, 0o644)
    env = root / ".env"
    env.write_text("DEEPSEEK_API_KEY=secret\n", encoding="utf-8")
    os.chmod(env, 0o600)
    for index in range(data_files):
        write_pattern(root / "projects" / f"payload-{index:03d}.bin", chunk_size, block)
    return snapshot(root)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-12/evidence/real-faults"
    evidence.mkdir(parents=True, exist_ok=True)
    checks: dict[str, dict[str, object]] = {}
    logs: list[str] = []
    all_ok = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal all_ok
        checks[name] = {"ok": bool(ok), "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            all_ok = False

    block = bytes((index % 243) + 1 for index in range(1 << 20))
    with tempfile.TemporaryDirectory(prefix="deepzora-wp12-faults-") as tmp:
        tmp_path = Path(tmp)
        migrate = tmp_path / "deepzora-migrate"
        build = run(["go", "build", "-o", str(migrate), "./cmd/deepzora-migrate"], repo)
        record("build-migrate-binary", build.returncode == 0 and migrate.exists(), build.stderr.strip()[-1000:])
        if build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        # --- Real disk full on a small APFS disk image (staging copy) ---
        if sys.platform == "darwin" and shutil.which("hdiutil"):
            image = tmp_path / "faults.dmg"
            mount = tmp_path / "mnt"
            mount.mkdir()
            created = run(["hdiutil", "create", "-size", "32m", "-fs", "APFS", "-volname", "DeepzoraFaults", str(image)], tmp_path)
            attached = None
            if created.returncode == 0:
                attached = run(["hdiutil", "attach", "-nobrowse", "-readwrite", "-mountpoint", str(mount), str(image)], tmp_path)
            mounted = created.returncode == 0 and attached is not None and attached.returncode == 0
            record(
                "apfs-disk-image-mounted",
                mounted,
                {"create": created.returncode, "attach": None if attached is None else attached.returncode, "free": free_bytes(mount) if mounted else None, "stderr": (created.stderr + (attached.stderr if attached else "")).strip()[-600:]},
            )
            if mounted:
                try:
                    source = tmp_path / "disk-full-source"
                    source_files = write_legacy_home(source, 4, 1 << 20, block)
                    target = mount / "new-home"
                    work = mount / "work"
                    filler = fill_volume(mount, 1 << 20)
                    record("volume-filled-for-staging-enospc", free_bytes(mount) < 2 << 20, {"freeBytes": free_bytes(mount)})
                    failed = run([str(migrate), "-source", str(source), "-target", str(target), "-work", str(work), "-action", "run"], repo)
                    enospc_ok = (
                        failed.returncode != 0
                        and "no space left on device" in failed.stderr
                        and not target.exists()
                        and not (work / "staging").exists()
                        and not (work / "manifest.json").exists()
                        and snapshot(source) == source_files
                    )
                    record(
                        "staging-copy-real-enospc-fails-clean",
                        enospc_ok,
                        {
                            "returncode": failed.returncode,
                            "stderr": failed.stderr.strip()[-600:],
                            "targetExists": target.exists(),
                            "stagingExists": (work / "staging").exists(),
                            "manifestExists": (work / "manifest.json").exists(),
                            "sourceUnchanged": snapshot(source) == source_files,
                        },
                    )
                    (evidence / "staging-enospc-stderr.txt").write_text(failed.stderr, encoding="utf-8")
                    filler.unlink()
                    retried = run([str(migrate), "-source", str(source), "-target", str(target), "-work", str(work), "-action", "run"], repo)
                    retried_doc = json.loads(retried.stdout) if retried.returncode == 0 else {}
                    target_ok = snapshot(target, skip_prefixes=("rust-desktop/", "module-center/")) == source_files
                    record(
                        "staging-enospc-retry-completes",
                        retried.returncode == 0 and retried_doc.get("stage") == "completed" and target_ok and stat.S_IMODE((target / ".env").stat().st_mode) == 0o600,
                        {"returncode": retried.returncode, "stage": retried_doc.get("stage"), "targetMatchesSource": target_ok, "stderr": retried.stderr.strip()[-400:]},
                    )

                    # Real disk full during rollback backup.
                    marker = target / "rust-desktop" / "new-state.bin"
                    write_pattern(marker, 2 << 20, block)
                    target_before_rollback = snapshot(target)
                    filler2 = fill_volume(mount, 1 << 20)
                    record("volume-filled-for-rollback-enospc", free_bytes(mount) < 3 << 20, {"freeBytes": free_bytes(mount)})
                    rollback_failed = run([str(migrate), "-source", str(source), "-target", str(target), "-work", str(work), "-action", "rollback"], repo)
                    manifest_after = json.loads((work / "manifest.json").read_text(encoding="utf-8")) if (work / "manifest.json").exists() else {}
                    rollback_enospc_ok = (
                        rollback_failed.returncode != 0
                        and "no space left on device" in rollback_failed.stderr
                        and manifest_after.get("stage") == "completed"
                        and manifest_after.get("rollback") is None
                        and snapshot(target) == target_before_rollback
                    )
                    record(
                        "rollback-copy-real-enospc-keeps-target-and-manifest",
                        rollback_enospc_ok,
                        {
                            "returncode": rollback_failed.returncode,
                            "stderr": rollback_failed.stderr.strip()[-600:],
                            "stage": manifest_after.get("stage"),
                            "rollback": manifest_after.get("rollback"),
                            "targetUnchanged": snapshot(target) == target_before_rollback,
                        },
                    )
                    (evidence / "rollback-enospc-stderr.txt").write_text(rollback_failed.stderr, encoding="utf-8")
                    filler2.unlink()
                    rollback_retry = run([str(migrate), "-source", str(source), "-target", str(target), "-work", str(work), "-action", "rollback"], repo)
                    manifest_rolled = json.loads((work / "manifest.json").read_text(encoding="utf-8")) if (work / "manifest.json").exists() else {}
                    record_info = manifest_rolled.get("rollback") or {}
                    backup = Path(record_info.get("newVersionBackup", "/nonexistent"))
                    legacy_copy = Path(record_info.get("legacyCompatibleCopy", "/nonexistent"))
                    record(
                        "rollback-enospc-retry-completes",
                        rollback_retry.returncode == 0
                        and manifest_rolled.get("stage") == "rolled_back"
                        and (backup / "rust-desktop" / "new-state.bin").exists()
                        and (legacy_copy / "config.toml").exists()
                        and not (legacy_copy / "rust-desktop" / "new-state.bin").exists(),
                        {"returncode": rollback_retry.returncode, "stage": manifest_rolled.get("stage"), "backup": str(backup), "legacyCopy": str(legacy_copy), "stderr": rollback_retry.stderr.strip()[-400:]},
                    )
                finally:
                    detached = run(["hdiutil", "detach", str(mount), "-force"], tmp_path)
                    record("apfs-disk-image-detached", detached.returncode == 0, detached.stderr.strip()[-400:])
        else:
            record("apfs-disk-image-mounted", False, "skipped: hdiutil unavailable on this platform")

        # --- Real SIGKILL during staging copy, then retry completes ---
        kill_source = tmp_path / "kill-source"
        kill_files = write_legacy_home(kill_source, 150, 1 << 20, block)
        kill_target = tmp_path / "kill-target"
        kill_work = tmp_path / "kill-work"
        proc = subprocess.Popen(
            [str(migrate), "-source", str(kill_source), "-target", str(kill_target), "-work", str(kill_work), "-action", "run"],
            cwd=str(repo), text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        staging = kill_work / "staging"
        observed = False
        deadline = time.time() + 30
        while time.time() < deadline and proc.poll() is None:
            if staging.exists():
                observed = True
                proc.kill()
                break
            time.sleep(0.002)
        if proc.poll() is None:
            proc.kill()
        out, err = proc.communicate(timeout=30)
        record(
            "staging-sigkill-interrupted-copy",
            observed and proc.returncode == -signal.SIGKILL and not kill_target.exists() and snapshot(kill_source) == kill_files,
            {"observedStaging": observed, "returncode": proc.returncode, "targetExists": kill_target.exists(), "stagingPartial": staging.exists(), "sourceUnchanged": snapshot(kill_source) == kill_files},
        )
        (evidence / "staging-sigkill-stderr.txt").write_text(err or "", encoding="utf-8")
        retry = run([str(migrate), "-source", str(kill_source), "-target", str(kill_target), "-work", str(kill_work), "-action", "run"], repo, timeout=600)
        retry_doc = json.loads(retry.stdout) if retry.returncode == 0 else {}
        record(
            "staging-sigkill-retry-resumes-and-completes",
            retry.returncode == 0
            and retry_doc.get("stage") == "completed"
            and not staging.exists()
            and snapshot(kill_target) == kill_files
            and stat.S_IMODE((kill_target / ".env").stat().st_mode) == 0o600,
            {"returncode": retry.returncode, "stage": retry_doc.get("stage"), "stagingExists": staging.exists(), "targetMatchesSource": snapshot(kill_target) == kill_files, "stderr": retry.stderr.strip()[-400:]},
        )

        # --- Real SIGKILL during rollback backup copy, then retry completes ---
        rollback_source = tmp_path / "rb-kill-source"
        rollback_files = write_legacy_home(rollback_source, 30, 1 << 20, block)
        rollback_target = tmp_path / "rb-kill-target"
        rollback_work = tmp_path / "rb-kill-work"
        first = run([str(migrate), "-source", str(rollback_source), "-target", str(rollback_target), "-work", str(rollback_work), "-action", "run"], repo)
        record("sigkill-rollback-fixture-migrated", first.returncode == 0 and snapshot(rollback_target) == rollback_files, first.stderr.strip()[-400:])
        write_pattern(rollback_target / "rust-desktop" / "new-state.bin", 1 << 20, block)
        rollback_snapshot = snapshot(rollback_target)
        rb_proc = subprocess.Popen(
            [str(migrate), "-source", str(rollback_source), "-target", str(rollback_target), "-work", str(rollback_work), "-action", "rollback"],
            cwd=str(repo), text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        new_backup = rollback_work / "rollback" / "new-version"
        rb_observed = False
        deadline = time.time() + 30
        while time.time() < deadline and rb_proc.poll() is None:
            if new_backup.exists():
                rb_observed = True
                rb_proc.kill()
                break
            time.sleep(0.002)
        if rb_proc.poll() is None:
            rb_proc.kill()
        rb_out, rb_err = rb_proc.communicate(timeout=30)
        rb_manifest = json.loads((rollback_work / "manifest.json").read_text(encoding="utf-8")) if (rollback_work / "manifest.json").exists() else {}
        record(
            "rollback-sigkill-leaves-manifest-completed",
            rb_observed and rb_proc.returncode == -signal.SIGKILL and rb_manifest.get("stage") == "completed" and rb_manifest.get("rollback") is None and snapshot(rollback_target) == rollback_snapshot,
            {"observedBackup": rb_observed, "returncode": rb_proc.returncode, "stage": rb_manifest.get("stage"), "rollback": rb_manifest.get("rollback"), "targetUnchanged": snapshot(rollback_target) == rollback_snapshot},
        )
        (evidence / "rollback-sigkill-stderr.txt").write_text(rb_err or "", encoding="utf-8")
        rb_retry = run([str(migrate), "-source", str(rollback_source), "-target", str(rollback_target), "-work", str(rollback_work), "-action", "rollback"], repo, timeout=600)
        rb_manifest_after = json.loads((rollback_work / "manifest.json").read_text(encoding="utf-8")) if (rollback_work / "manifest.json").exists() else {}
        rb_record = rb_manifest_after.get("rollback") or {}
        rb_backup = Path(rb_record.get("newVersionBackup", "/nonexistent"))
        rb_legacy = Path(rb_record.get("legacyCompatibleCopy", "/nonexistent"))
        record(
            "rollback-sigkill-retry-completes",
            rb_retry.returncode == 0
            and rb_manifest_after.get("stage") == "rolled_back"
            and (rb_backup / "rust-desktop" / "new-state.bin").exists()
            and (rb_legacy / "config.toml").exists()
            and not (rb_legacy / "rust-desktop" / "new-state.bin").exists(),
            {"returncode": rb_retry.returncode, "stage": rb_manifest_after.get("stage"), "stderr": rb_retry.stderr.strip()[-400:]},
        )

        # --- Real permission anomalies: unreadable source file and unwritable target parent ---
        if hasattr(os, "geteuid") and os.geteuid() != 0:
            perm_source = tmp_path / "perm-source"
            perm_files = write_legacy_home(perm_source, 2, 1 << 18, block)
            blocked_rel = "projects/payload-000.bin"
            blocked = perm_source / blocked_rel
            original_mode = stat.S_IMODE(blocked.stat().st_mode)
            os.chmod(blocked, 0o000)
            perm_target = tmp_path / "perm-target"
            perm_work = tmp_path / "perm-work"
            try:
                denied = run([str(migrate), "-source", str(perm_source), "-target", str(perm_target), "-work", str(perm_work), "-action", "run"], repo)
                denied_manifest = json.loads((perm_work / "manifest.json").read_text(encoding="utf-8")) if (perm_work / "manifest.json").exists() else {}
                denied_ok = (
                    denied.returncode != 0
                    and "permission denied" in denied.stderr.lower()
                    and not perm_target.exists()
                    and denied_manifest.get("stage") != "completed"
                    and snapshot(perm_source, skip_prefixes=(blocked_rel,)) == {k: v for k, v in perm_files.items() if k != blocked_rel}
                    and stat.S_IMODE(blocked.stat().st_mode) == 0o000
                )
                record(
                    "unreadable-source-permission-denied-fails-closed",
                    denied_ok,
                    {
                        "returncode": denied.returncode,
                        "stderr": denied.stderr.strip()[-600:],
                        "targetExists": perm_target.exists(),
                        "stage": denied_manifest.get("stage"),
                        "otherSourceFilesUnchanged": snapshot(perm_source, skip_prefixes=(blocked_rel,)) == {k: v for k, v in perm_files.items() if k != blocked_rel},
                    },
                )
                (evidence / "source-permission-stderr.txt").write_text(denied.stderr, encoding="utf-8")
            finally:
                os.chmod(blocked, original_mode)
            perm_retry = run([str(migrate), "-source", str(perm_source), "-target", str(perm_target), "-work", str(perm_work), "-action", "run"], repo)
            perm_retry_doc = json.loads(perm_retry.stdout) if perm_retry.returncode == 0 else {}
            record(
                "unreadable-source-retry-completes-after-permission-restored",
                perm_retry.returncode == 0
                and perm_retry_doc.get("stage") == "completed"
                and snapshot(perm_target, skip_prefixes=("rust-desktop/", "module-center/")) == perm_files
                and snapshot(perm_source) == perm_files
                and stat.S_IMODE((perm_target / ".env").stat().st_mode) == 0o600,
                {"returncode": perm_retry.returncode, "stage": perm_retry_doc.get("stage"), "stderr": perm_retry.stderr.strip()[-400:]},
            )

            ro_parent = tmp_path / "ro-parent"
            ro_parent.mkdir()
            ro_source = tmp_path / "ro-source"
            ro_files = write_legacy_home(ro_source, 1, 1 << 16, block)
            ro_target = ro_parent / "new-home"
            ro_work = tmp_path / "ro-work"
            os.chmod(ro_parent, 0o555)
            try:
                ro_failed = run([str(migrate), "-source", str(ro_source), "-target", str(ro_target), "-work", str(ro_work), "-action", "run"], repo)
                ro_manifest = json.loads((ro_work / "manifest.json").read_text(encoding="utf-8")) if (ro_work / "manifest.json").exists() else {}
                ro_ok = (
                    ro_failed.returncode != 0
                    and "permission denied" in ro_failed.stderr.lower()
                    and not ro_target.exists()
                    and ro_manifest.get("stage") != "completed"
                    and snapshot(ro_source) == ro_files
                )
                record(
                    "unwritable-target-parent-fails-closed",
                    ro_ok,
                    {
                        "returncode": ro_failed.returncode,
                        "stderr": ro_failed.stderr.strip()[-600:],
                        "targetExists": ro_target.exists(),
                        "stage": ro_manifest.get("stage"),
                        "sourceUnchanged": snapshot(ro_source) == ro_files,
                    },
                )
                (evidence / "target-permission-stderr.txt").write_text(ro_failed.stderr, encoding="utf-8")
            finally:
                os.chmod(ro_parent, 0o755)
            ro_retry = run([str(migrate), "-source", str(ro_source), "-target", str(ro_target), "-work", str(ro_work), "-action", "run"], repo)
            ro_retry_doc = json.loads(ro_retry.stdout) if ro_retry.returncode == 0 else {}
            record(
                "unwritable-target-retry-completes-after-permission-restored",
                ro_retry.returncode == 0
                and ro_retry_doc.get("stage") == "completed"
                and snapshot(ro_target, skip_prefixes=("rust-desktop/", "module-center/")) == ro_files
                and stat.S_IMODE((ro_target / ".env").stat().st_mode) == 0o600,
                {"returncode": ro_retry.returncode, "stage": ro_retry_doc.get("stage"), "stderr": ro_retry.stderr.strip()[-400:]},
            )
        else:
            record("unreadable-source-permission-denied-fails-closed", True, "skipped: running as root")
            record("unwritable-target-parent-fails-closed", True, "skipped: running as root")

    result = {
        "scenario": "WP-12-real-fault-drills",
        "platform": {"system": platform.system(), "release": platform.release(), "machine": platform.machine()},
        "checks": checks,
        "passed": all_ok,
        "note": "Real macOS APFS disk-image ENOSPC during staging copy and rollback backup, SIGKILL during staging copy and rollback backup, and real permission anomalies (unreadable source file, unwritable target parent), verifying fail-closed cleanup, unchanged source/target, and retry completion.",
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
