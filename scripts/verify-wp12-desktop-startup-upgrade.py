#!/usr/bin/env python3
"""Verify WP-12 automatic legacy upgrade before the desktop shell/host starts."""
from __future__ import annotations

import argparse
import fcntl
import hashlib
import json
import os
import platform
import queue
import re
import stat
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path


def run(cmd: list[str], cwd: Path, env: dict[str, str] | None = None, timeout: int = 300) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, cwd=str(cwd), env=env, text=True, capture_output=True, timeout=timeout)


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def write_legacy_home(root: Path, *, with_usage: bool = True) -> dict[str, dict[str, object]]:
    files: dict[str, tuple[bytes, int]] = {
        "config.toml": (b'default_model = "m"\n', 0o644),
        ".env": (b"DEEPSEEK_API_KEY=secret\n", 0o600),
    }
    if with_usage:
        files.update({
            "team/roster.json": (b'{"agents":[{"id":"a-1"}],"groups":[]}\n', 0o644),
            "bot-channels/connections.json": (b'[{"id":"bot-1","provider":"telegram"}]\n', 0o600),
            "heartbeat-tasks.json": (b'{"tasks":[{"id":"t-1","enabled":true}]}\n', 0o644),
            "browser/profile/Default/Cookies": (b"cookie-data", 0o644),
        })
    recorded: dict[str, dict[str, object]] = {}
    for rel, (body, mode) in files.items():
        path = root / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(body)
        os.chmod(path, mode)
        recorded[rel] = {"sha256": hashlib.sha256(body).hexdigest(), "mode": mode}
    return recorded


def verify_legacy_unchanged(root: Path, recorded: dict[str, dict[str, object]]) -> tuple[bool, list[str]]:
    problems: list[str] = []
    for rel, want in recorded.items():
        path = root / rel
        if not path.exists():
            problems.append(f"missing {rel}")
            continue
        if sha256_file(path) != want["sha256"]:
            problems.append(f"changed {rel}")
        if stat.S_IMODE(path.stat().st_mode) != want["mode"]:
            problems.append(f"mode {rel}")
    return not problems, problems


def hello_frame(protocol: int, digest: str, home: Path) -> dict[str, object]:
    plat = {"darwin": "darwin", "linux": "linux"}.get(sys.platform, "windows")
    arch = platform.machine()
    return {
        "jsonrpc": "2.0",
        "id": "shell-1",
        "method": "desktop/hello",
        "params": {
            "protocolVersion": protocol,
            "contractDigest": digest,
            "build": {"version": "dev", "channel": "rust-shell", "commit": ""},
            "host": {"name": "deepzora-rust", "version": "dev", "chrome": "", "platform": plat, "arch": arch},
            "instance": {"home": str(home), "dev": True},
        },
    }


class HostRun:
    def __init__(self, binary: Path, env: dict[str, str], cwd: Path) -> None:
        self.proc = subprocess.Popen(
            [str(binary), "--host-rpc"],
            cwd=str(cwd),
            env=env,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            bufsize=1,
        )
        self.lines: list[str] = []
        self.stderr_text = ""
        self._queue: queue.Queue[str | None] = queue.Queue()
        self._reader = threading.Thread(target=self._read_stdout, daemon=True)
        self._reader.start()

    def _read_stdout(self) -> None:
        assert self.proc.stdout is not None
        for line in self.proc.stdout:
            self._queue.put(line)
        self._queue.put(None)

    def send(self, frame: dict[str, object]) -> None:
        assert self.proc.stdin is not None
        self.proc.stdin.write(json.dumps(frame) + "\n")
        self.proc.stdin.flush()

    def read_frame(self, timeout: float = 90.0) -> dict[str, object] | None:
        deadline = time.time() + timeout
        while True:
            remaining = deadline - time.time()
            if remaining <= 0:
                return None
            try:
                line = self._queue.get(timeout=remaining)
            except queue.Empty:
                return None
            if line is None:
                return None
            self.lines.append(line)
            text = line.strip()
            if not text:
                continue
            try:
                return json.loads(text)
            except Exception:
                return {"__invalid__": text}

    def close_stdin(self) -> None:
        if self.proc.stdin is not None:
            try:
                self.proc.stdin.close()
            except Exception:
                pass

    def finish(self, timeout: float = 60.0) -> int:
        self.close_stdin()
        try:
            self.proc.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            self.proc.wait(timeout=10)
            return 124
        if self.proc.stderr is not None:
            self.stderr_text = self.proc.stderr.read()
        return self.proc.returncode

    def hello(self, protocol: int, digest: str, home: Path) -> dict[str, object] | None:
        self.send(hello_frame(protocol, digest, home))
        deadline = time.time() + 90
        while time.time() < deadline:
            frame = self.read_frame(timeout=max(1.0, deadline - time.time()))
            if frame is None:
                return None
            if "__invalid__" in frame:
                return frame
            if frame.get("id") == "shell-1":
                return frame
        return None


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = Path(args.evidence).resolve() if args.evidence else repo / "docs/plans/deepzora-refactor/wp-12/evidence/desktop-startup-upgrade"
    evidence.mkdir(parents=True, exist_ok=True)
    checks: dict[str, dict[str, object]] = {}
    logs: list[str] = []
    all_ok = True

    def record(name: str, ok: bool, detail: object) -> None:
        nonlocal all_ok
        checks[name] = {"ok": ok, "detail": detail}
        logs.append(f"[{'PASS' if ok else 'FAIL'}] {name}: {detail}")
        if not ok:
            all_ok = False

    contract = (repo / "desktop/frontend/src/generated/hostContract.generated.rs").read_text(encoding="utf-8")
    protocol = int(re.search(r"PROTOCOL_VERSION: i64 = (\d+);", contract).group(1))
    digest = re.search(r'CONTRACT_DIGEST: &str = "([^"]+)";', contract).group(1)

    with tempfile.TemporaryDirectory(prefix="deepzora-wp12-startup-") as tmp:
        tmp_path = Path(tmp)
        host_bin = tmp_path / "deepzora-desktop"
        build = run(["go", "build", "-o", str(host_bin), "./desktop/cmd/desktop"], repo)
        record("build-desktop-host", build.returncode == 0 and host_bin.exists(), build.stderr.strip()[-2000:])
        if build.returncode != 0:
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1

        repo_dir = tmp_path / "official-repo"
        pub_path = tmp_path / "module.pub"
        built = run(
            ["go", "run", "./cmd/build-official-modules", "--out", str(repo_dir), "--public-key-out", str(pub_path)],
            repo,
            {**os.environ, "GOWORK": "off"},
        )
        (evidence / "official-modules.txt").write_text(built.stdout + built.stderr, encoding="utf-8")
        record("build-official-modules", built.returncode == 0 and pub_path.exists(), built.stdout.strip().splitlines()[-5:])
        if built.returncode != 0 or not pub_path.exists():
            (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
            return 1
        pub_text = pub_path.read_text(encoding="utf-8").strip()
        expected_ids = ["official/bots", "official/browser", "official/scheduler", "official/team"]

        def base_env(target: Path, legacy: Path | None, *, repo_source: str = "", keys: str = "") -> dict[str, str]:
            home = tmp_path / "user"
            state = tmp_path / "state"
            cache = tmp_path / "cache"
            for d in (home, state, cache, tmp_path / "xdg-config", tmp_path / "xdg-cache"):
                d.mkdir(parents=True, exist_ok=True)
            env = {k: v for k, v in os.environ.items() if not k.startswith("DEEPZORA_")}
            env.update({
                "HOME": str(home),
                "USERPROFILE": str(home),
                "DEEPZORA_HOME": str(target),
                "DEEPZORA_STATE_HOME": str(state),
                "DEEPZORA_CACHE_HOME": str(cache),
                "XDG_CONFIG_HOME": str(tmp_path / "xdg-config"),
                "XDG_CACHE_HOME": str(tmp_path / "xdg-cache"),
            })
            if legacy is not None:
                env["DEEPZORA_LEGACY_HOME"] = str(legacy)
            if repo_source:
                env["DEEPZORA_OFFICIAL_MODULE_REPO"] = repo_source
            if keys:
                env["DEEPZORA_PLUGIN_PUBLIC_KEYS"] = keys
            env["DEEPZORA_OFFICIAL_ENGINE_VERSION"] = "0.1.0"
            return env

        # --- First start: migrate + install used official modules ---
        case1 = tmp_path / "case1"
        legacy = case1 / "legacy-home"
        legacy.mkdir(parents=True)
        legacy_files = write_legacy_home(legacy)
        target = case1 / "new-home"
        work = case1 / ".deepzora-migration"
        env = base_env(target, legacy, repo_source=str(repo_dir), keys=pub_text)
        host = HostRun(host_bin, env, repo)
        hello = host.hello(protocol, digest, target)
        record(
            "first-start-hello",
            isinstance(hello, dict) and "__invalid__" not in hello
            and (hello.get("result") or {}).get("protocolVersion") == protocol
            and (hello.get("result") or {}).get("contractDigest") == digest,
            hello if not isinstance(hello, dict) else {k: hello.get(k) for k in ("id", "result", "error")},
        )
        receipt_path = work / "upgrade-receipt.json"
        manifest_path = work / "manifest.json"
        receipt = json.loads(receipt_path.read_text()) if receipt_path.exists() else {}
        manifest = json.loads(manifest_path.read_text()) if manifest_path.exists() else {}
        lock_path = target / "plugin-center.lock.json"
        lock_doc = json.loads(lock_path.read_text()) if lock_path.exists() else {}
        lock_ids = sorted(entry["descriptor"]["id"] for entry in lock_doc.get("entries", []))
        packages_path = target / "plugin-packages.json"
        packages = json.loads(packages_path.read_text()) if packages_path.exists() else {}
        installed_plugins = {p["name"]: p for p in packages.get("plugins", [])}
        sources_ok = all(
            installed_plugins.get(name, {}).get("source") == f"plugincenter:official/{name}"
            and installed_plugins.get(name, {}).get("enabled") is True
            for name in ["browser", "team", "scheduler", "bots"]
        )
        record(
            "startup-migrated-before-host-hello",
            manifest.get("stage") == "completed"
            and receipt.get("outcome") == "migrated"
            and receipt.get("stage") == "completed"
            and sorted(m.get("id") for m in receipt.get("modules", [])) == expected_ids
            and receipt_path.exists() and stat.S_IMODE(receipt_path.stat().st_mode) == 0o600,
            {"stage": manifest.get("stage"), "outcome": receipt.get("outcome"), "modules": receipt.get("modules")},
        )
        record(
            "migrated-files-and-modes",
            (target / "config.toml").read_bytes() == b'default_model = "m"\n'
            and (target / ".env").read_bytes() == b"DEEPSEEK_API_KEY=secret\n"
            and stat.S_IMODE((target / ".env").stat().st_mode) == 0o600
            and stat.S_IMODE((target / "team/roster.json").stat().st_mode) == 0o644
            and stat.S_IMODE((target / "bot-channels/connections.json").stat().st_mode) == 0o600,
            {"envMode": oct(stat.S_IMODE((target / ".env").stat().st_mode)) if (target / ".env").exists() else None},
        )
        record(
            "used-official-modules-installed",
            lock_ids == expected_ids and sources_ok and "coding" not in installed_plugins,
            {"lockIds": lock_ids, "sourcesOk": sources_ok},
        )
        legacy_ok, legacy_problems = verify_legacy_unchanged(legacy, legacy_files)
        record("legacy-source-unchanged", legacy_ok, legacy_problems)
        stdout_valid = True
        for line in host.lines:
            if not line.strip():
                continue
            try:
                parsed_line = json.loads(line)
            except Exception:
                stdout_valid = False
                break
            if not isinstance(parsed_line, dict) or "jsonrpc" not in parsed_line:
                stdout_valid = False
                break
        first_exit = host.finish()
        stderr_first = host.stderr_text
        record(
            "first-host-clean-exit",
            first_exit == 0 and stdout_valid and "ERROR" not in stderr_first and "panic:" not in stderr_first
            and "legacy data upgrade migrated" in stderr_first,
            {"exit": first_exit, "stderr": stderr_first.strip()[-1000:], "stdoutValid": stdout_valid},
        )

        # --- Second start: completed outcome keeps new data and modules ---
        marker = target / "rust-desktop" / "new-state.json"
        marker.parent.mkdir(parents=True, exist_ok=True)
        marker.write_text("new-version-only", encoding="utf-8")
        host2 = HostRun(host_bin, env, repo)
        hello2 = host2.hello(protocol, digest, target)
        record(
            "second-start-hello",
            isinstance(hello2, dict) and "__invalid__" not in hello2 and (hello2.get("result") or {}).get("protocolVersion") == protocol,
            hello2 if not isinstance(hello2, dict) else {k: hello2.get(k) for k in ("id", "error")},
        )
        receipt2 = json.loads(receipt_path.read_text()) if receipt_path.exists() else {}
        lock_doc2 = json.loads(lock_path.read_text()) if lock_path.exists() else {}
        lock_ids2 = sorted(entry["descriptor"]["id"] for entry in lock_doc2.get("entries", []))
        second_exit = host2.finish()
        record(
            "repeat-start-idempotent-keeps-new-data",
            second_exit == 0
            and receipt2.get("outcome") == "completed"
            and lock_ids2 == expected_ids
            and marker.read_text(encoding="utf-8") == "new-version-only"
            and "legacy data upgrade" not in host2.stderr_text,
            {"exit": second_exit, "outcome": receipt2.get("outcome"), "lockIds": lock_ids2, "stderr": host2.stderr_text.strip()},
        )

        # --- Failure: active legacy writer fails closed and can be retried ---
        case2 = tmp_path / "case2"
        legacy_busy = case2 / "legacy-busy"
        legacy_busy.mkdir(parents=True)
        write_legacy_home(legacy_busy, with_usage=False)
        target_busy = case2 / "new-busy"
        env_busy = base_env(target_busy, legacy_busy)
        lock_file = legacy_busy / ".migration-legacy-writer.lock"
        lock_fd = lock_file.open("a+")
        fcntl.flock(lock_fd.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        try:
            busy = subprocess.run(
                [str(host_bin), "--host-rpc"], cwd=str(repo), env=env_busy,
                text=True, capture_output=True, timeout=90,
            )
        finally:
            fcntl.flock(lock_fd.fileno(), fcntl.LOCK_UN)
            lock_fd.close()
        record(
            "active-legacy-writer-blocks-startup",
            busy.returncode != 0
            and busy.stdout.strip() == ""
            and "legacy writer is still active" in busy.stderr
            and "legacy data upgrade failed" in busy.stderr
            and not target_busy.exists(),
            {"returncode": busy.returncode, "stdout": busy.stdout[:200], "stderr": busy.stderr.strip()[-500:], "targetExists": target_busy.exists()},
        )
        retry = HostRun(host_bin, env_busy, repo)
        retry_hello = retry.hello(protocol, digest, target_busy)
        retry_exit = retry.finish()
        retry_manifest_path = case2 / ".deepzora-migration" / "manifest.json"
        retry_manifest = json.loads(retry_manifest_path.read_text()) if retry_manifest_path.exists() else {}
        record(
            "retry-after-writer-stop-completes",
            isinstance(retry_hello, dict) and "__invalid__" not in retry_hello and retry_exit == 0
            and retry_manifest.get("stage") == "completed"
            and (target_busy / "config.toml").exists(),
            {"exit": retry_exit, "stage": retry_manifest.get("stage")},
        )

        # --- Pending modules without repository: migrate and warn, no modules ---
        case3 = tmp_path / "case3"
        legacy_norepo = case3 / "legacy-norepo"
        legacy_norepo.mkdir(parents=True)
        write_legacy_home(legacy_norepo)
        target_norepo = case3 / "new-norepo"
        env_norepo = base_env(target_norepo, legacy_norepo)
        norepo = HostRun(host_bin, env_norepo, repo)
        norepo_hello = norepo.hello(protocol, digest, target_norepo)
        norepo_exit = norepo.finish()
        norepo_receipt_path = case3 / ".deepzora-migration" / "upgrade-receipt.json"
        norepo_receipt = json.loads(norepo_receipt_path.read_text()) if norepo_receipt_path.exists() else {}
        record(
            "startup-without-repository-migrates-and-warns",
            isinstance(norepo_hello, dict) and "__invalid__" not in norepo_hello and norepo_exit == 0
            and norepo_receipt.get("outcome") == "migrated"
            and len(norepo_receipt.get("modules", [])) == 0
            and "DEEPZORA_OFFICIAL_MODULE_REPO" in norepo.stderr_text
            and "official/browser" in norepo.stderr_text,
            {"exit": norepo_exit, "stderr": norepo.stderr_text.strip()[-500:]},
        )

        # Preserve a compact evidence snapshot.
        if manifest_path.exists():
            (evidence / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        if receipt_path.exists():
            (evidence / "upgrade-receipt.json").write_text(json.dumps(receipt, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        if lock_path.exists():
            (evidence / "plugin-center.lock.json").write_text(json.dumps(lock_doc, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        (evidence / "host-first-stderr.txt").write_text(stderr_first, encoding="utf-8")
        (evidence / "host-second-stderr.txt").write_text(host2.stderr_text, encoding="utf-8")
        (evidence / "host-busy-stderr.txt").write_text(busy.stderr, encoding="utf-8")
        (evidence / "host-norepo-stderr.txt").write_text(norepo.stderr_text, encoding="utf-8")

    result = {
        "scenario": "WP-12-desktop-startup-upgrade",
        "protocolVersion": protocol,
        "contractDigest": digest,
        "checks": checks,
        "passed": all_ok,
        "note": "Real deepzora-desktop --host-rpc process runs migration.Upgrade before serving hello: configured legacy home auto-migrates, signed repository installs used official modules, repeated start keeps new data, active legacy writer fails closed without target, retry completes, and missing repository migrates with pending-module warning.",
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    (evidence / "verify.log").write_text("\n".join(logs) + "\n", encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if all_ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
