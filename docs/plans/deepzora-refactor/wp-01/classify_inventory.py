#!/usr/bin/env python3
"""First-pass WP-01 classification of docs/desktop-contract/inventory.json.

Every row is a proposal derived from source location and command name rules. It is not a
verified ownership record: failure behavior, tests and authorization still need review.
"""
from __future__ import annotations

import csv
import json
import os
import re
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
INVENTORY = ROOT / "docs/desktop-contract/inventory.json"
OUT_DIR = Path(__file__).resolve().parent
REVIEW_DECISIONS = OUT_DIR / "review-decisions.json"

CODING_FILES = {
    "desktop/delivery_worktree.go",
    "desktop/workspace_changes.go",
    "desktop/workspace_git_branches.go",
    "desktop/workspace_turn_changes.go",
    "desktop/terminal.go",
    "desktop/terminal_worktree_admission.go",
    "desktop/rewind_tab.go",
    "desktop/session_checkpoints.go",
}
TEAM_FILES = {
    "desktop/team_api.go", "desktop/team_organization.go", "desktop/team_group_api.go",
    "desktop/team_memory_api.go", "desktop/team_schedule_api.go", "desktop/team_secrets_api.go",
    "desktop/team_history.go", "desktop/team_preferences.go", "desktop/team_template.go",
    "desktop/team_usage.go", "desktop/team_secret_protection.go", "desktop/delivery_accept.go",
}
BOT_FILES = {
    "desktop/bot_channels.go", "desktop/bot_channels_feishu_login.go", "desktop/bot_channels_login.go",
    "desktop/bot_config.go", "desktop/bot_models.go", "desktop/bot_lifecycle.go", "desktop/bot_team.go",
}
SCHEDULER_FILES = {"desktop/heartbeat.go"}
BROWSER_FILES = {
    "desktop/browser_capabilities.go", "desktop/browser_control.go",
    "desktop/browser_diagnostic_export.go", "desktop/browser_executor.go",
}
PLATFORM_FILES = {
    "desktop/updater_app.go", "desktop/app_window.go", "desktop/zoom_factor.go",
    "desktop/window_state.go", "desktop/crash_app.go", "desktop/external_opener.go",
    "desktop/export_files.go", "desktop/shell_support.go", "desktop/app.go",
    "desktop/desktop_shell_status.go", "desktop/open_local_path.go",
}

RULES = [
    ("team", re.compile(r"(Team|team)")),
    ("bot-channels", re.compile(r"(BotChannel|BotConnection|BotLogin|BotMember|BotModel|ConnectBot|DisconnectBot|DeleteBotConnection|SaveBotConnection|TestBotModel|BeginFeishu|PollFeishu|BeginWeixin|PollWeixin)")),
    ("scheduler", re.compile(r"^Heartbeat")),
    ("browser", re.compile(r"^Browser")),
    ("platform-adapter", re.compile(r"^(Pick|OpenLocalPath|OpenUserConfigPath|RestartApplication|ReportCrash|ReportDesktopWebViewReady|Platform|ConfirmAction|GetDesktopZoomFactor|SetDesktopZoomFactor|SaveWindowState|GetDesktopShellStatus|CheckUpdate|AbandonPendingUpdate|ApplyUpdateRequest|OpenDownloadPage|SaveLocalPathAs|RevealPath|SaveExport)")),
    ("coding", re.compile(r"(Git|Worktree|Terminal|Rewind|Checkpoint)")),
    ("legacy-migration", re.compile(r"(Migrate|Legacy)")),
]

TARGET = {
    "general": ("core", "engine", "engine-mediated"),
    "coding": ("coding", "module:coding", "engine-mediated"),
    "team": ("team", "module:team", "module-grant"),
    "bot-channels": ("bot-channels", "module:bot-channels", "module-grant"),
    "scheduler": ("scheduler", "module:scheduler", "module-grant"),
    "browser": ("browser", "module:browser", "module-grant"),
    "platform-adapter": ("host", "host:desktop", "host-native"),
    "legacy-migration": ("migration", "migration", "one-shot-local"),
}

FAILURE = {
    "general": "引擎返回错误或空结果，不产生部分写入；调用方重试或恢复",
    "coding": "模块未安装或已禁用时不注册专用工具/入口；通用命令权限仍可经命令行调用 Git",
    "team": "模块未安装或已禁用时不启动后台服务、不注册工具，调用返回不可用；卸载保留配置",
    "bot-channels": "模块未安装或已禁用时不启动渠道后台服务，调用返回不可用；卸载保留配置",
    "scheduler": "模块未安装或已禁用时不调度任务，调用返回不可用；卸载保留配置",
    "browser": "模块未安装或已禁用时禁用浏览器入口与后台进程，不静默回退外部 Chrome",
    "platform-adapter": "宿主能力缺失时显式降级或禁用入口，不静默回退",
    "legacy-migration": "只读保留历史或一次性转换；失败保留源数据，不覆盖",
}

OWNER = {
    "general": "engine",
    "coding": "module:coding",
    "team": "module:team",
    "bot-channels": "module:bot-channels",
    "scheduler": "module:scheduler",
    "browser": "module:browser",
    "platform-adapter": "host:desktop-rust",
    "legacy-migration": "migration",
}

PLATFORM_EVENT_TARGETS = {
    "desktop:shell-status": "host:desktop",
    "updater:progress": "host:desktop",
    "app:open-settings": "host:desktop-shell",
    "desktop:resync": "host:desktop-shell",
}

PERSISTENCE = {
    "desktop-window.json": "platform-adapter", "desktop-zoom.json": "platform-adapter",
    "downloaded.json": "platform-adapter", "heartbeat-tasks.json": "scheduler",
    "heartbeat-tasks.runs.json": "scheduler", "connections.pre-members.json": "bot-channels",
    "review.json": "team", "operations-v1.json": "browser",
}


def classify(entry: dict) -> tuple[str, str]:
    kind = entry["kind"]
    name = entry.get("name") or ""
    location = (entry.get("location") or "").split(":")[0]
    if kind == "command":
        if location in CODING_FILES:
            return "coding", "file:" + location
        if location in TEAM_FILES:
            return "team", "file:" + location
        if location in BOT_FILES:
            return "bot-channels", "file:" + location
        if location in SCHEDULER_FILES:
            return "scheduler", "file:" + location
        if location in BROWSER_FILES:
            return "browser", "file:" + location
        if location in PLATFORM_FILES:
            return "platform-adapter", "file:" + location
        for scope, pattern in RULES:
            if pattern.search(name):
                return scope, "name:" + pattern.pattern[:40]
        return "general", "default:engine"
    if kind in ("event", "frontend-event"):
        if name in PLATFORM_EVENT_TARGETS:
            return "platform-adapter", "platform-event"
        return classify({"kind": "command", "name": name, "location": ""})
    if kind == "css-marker":
        return "general", "ui:theme-css"
    if kind == "persistence":
        return PERSISTENCE.get(name, "general"), "persistence-file"
    if kind == "shell-file":
        return "platform-adapter", "host-shell-file"
    if kind == "artifact":
        return "platform-adapter", "release-artifact"
    if kind == "ci-job":
        return "platform-adapter", "release-ci-job"
    return "general", "unclassified-kind"


def existing_tests(location: str) -> str:
    """Return sibling Go test files for a source location, if any exist."""
    rel = (location or "").split(":")[0]
    if not rel.endswith(".go"):
        return ""
    path = ROOT / rel
    if not path.exists():
        return ""
    stem = path.name[:-3]
    tests = sorted(p.name for p in path.parent.glob(stem + "_*test.go"))
    direct = path.with_name(stem + "_test.go")
    if direct.exists():
        tests.insert(0, direct.name)
    return ";".join(dict.fromkeys(tests))


_FRONTEND_TESTS: list[tuple[str, str]] | None = None


def _frontend_test_texts() -> list[tuple[str, str]]:
    global _FRONTEND_TESTS
    if _FRONTEND_TESTS is None:
        base = ROOT / "desktop/frontend/src"
        _FRONTEND_TESTS = []
        for path in sorted(base.rglob("*")):
            if path.suffix not in (".ts", ".tsx"):
                continue
            if not (path.name.endswith(".test.ts") or path.name.endswith(".test.tsx")):
                continue
            try:
                _FRONTEND_TESTS.append((str(path.relative_to(ROOT)), path.read_text(encoding="utf-8", errors="ignore")))
            except OSError:
                continue
    return _FRONTEND_TESTS


_REPO_TESTS: list[tuple[str, str]] | None = None


def _repo_test_texts() -> list[tuple[str, str]]:
    global _REPO_TESTS
    if _REPO_TESTS is None:
        _REPO_TESTS = []
        skip = {"node_modules", ".git", "dist", "build", "target", ".worktrees", "testdata", ".pw-browsers"}
        for root in ("internal", "desktop", "engine", "scripts", "cmd"):
            base = ROOT / root
            if not base.exists():
                continue
            for dirpath, dirnames, filenames in os.walk(base):
                dirnames[:] = [d for d in dirnames if d not in skip]
                for filename in filenames:
                    if not (
                        "_test.go" in filename
                        or filename.endswith((".test.ts", ".test.tsx", ".test.mjs", ".test.sh"))
                    ):
                        continue
                    path = Path(dirpath) / filename
                    try:
                        _REPO_TESTS.append((str(path.relative_to(ROOT)), path.read_text(encoding="utf-8", errors="ignore")))
                    except OSError:
                        continue
    return _REPO_TESTS


_SCRIPT_TESTS: list[tuple[str, str]] | None = None


def _script_test_texts() -> list[tuple[str, str]]:
    global _SCRIPT_TESTS
    if _SCRIPT_TESTS is None:
        _SCRIPT_TESTS = []
        base = ROOT / "scripts"
        for path in sorted(base.rglob("*")):
            if not path.is_file() or not path.name.endswith((".test.mjs", ".test.sh")):
                continue
            try:
                _SCRIPT_TESTS.append((str(path.relative_to(ROOT)), path.read_text(encoding="utf-8", errors="ignore")))
            except OSError:
                continue
    return _SCRIPT_TESTS


def related_test_reference(location: str, name: str, kind: str = "") -> tuple[str, str]:
    """Best-effort test reference: sibling test file, then symbol/marker search."""
    if kind == "artifact":
        suffix = name[len("Deepzora-VERSION-"):] if name.startswith("Deepzora-VERSION-") else name
        hits = [
            path
            for path, text in _repo_test_texts()
            if name in text or (suffix and suffix in text)
        ]
        if hits:
            return ";".join(hits), "artifact-reference"
        return "", "missing"
    if kind == "ci-job" and "/" in name:
        workflow, job = name.split("/", 1)
        stem = workflow[:-4] if workflow.endswith(".yml") else workflow
        quoted = re.compile(r'["\'\`]' + re.escape(job) + r'["\'\`]')
        hits = [
            path
            for path, text in _script_test_texts()
            if quoted.search(text) and (stem in text or workflow in text)
        ]
        if hits:
            return ";".join(hits), "workflow-reference"
        return "", "missing"
    sibling = existing_tests(location)
    if sibling:
        return sibling, "sibling-file"
    # Shell-file inventory entries carry their repo-relative Go path in name
    # rather than location; resolve sibling tests from that path.
    if not location and name.endswith(".go"):
        sibling = existing_tests(name)
        if sibling:
            return sibling, "sibling-file"
        return "", "missing"
    rel = (location or "").split(":")[0]
    name = (name or "").strip()
    if not rel or not name:
        return "", "missing"
    if rel.endswith(".go"):
        src = ROOT / rel
        if not src.exists():
            return "", "missing"
        pattern = re.compile(r"(?<![A-Za-z0-9_])" + re.escape(name) + r"(?![A-Za-z0-9_])")
        hits = []
        for test in sorted(src.parent.glob("*_test.go")):
            try:
                text = test.read_text(encoding="utf-8", errors="ignore")
            except OSError:
                continue
            if pattern.search(text):
                hits.append(test.name)
        if hits:
            return ";".join(hits), "symbol-reference"
        frontend_hits = [path for path, text in _frontend_test_texts() if pattern.search(text)]
        if frontend_hits:
            return ";".join(frontend_hits), "frontend-reference"
        if kind in ("command", "event", "frontend-event") and len(name) >= 8:
            repo_hits = [path for path, text in _repo_test_texts() if pattern.search(text)]
            if repo_hits:
                return ";".join(repo_hits), "repo-reference"
        return "", "missing"
    if rel.startswith("desktop/frontend/src"):
        hits = [path for path, text in _frontend_test_texts() if name in text]
        if hits:
            return ";".join(hits), "frontend-reference"
        if kind in ("command", "event", "frontend-event") and len(name) >= 8:
            pattern = re.compile(r"(?<![A-Za-z0-9_])" + re.escape(name) + r"(?![A-Za-z0-9_])")
            repo_hits = [path for path, text in _repo_test_texts() if pattern.search(text)]
            if repo_hits:
                return ";".join(repo_hits), "repo-reference"
    return "", "missing"


def load_reviewed() -> dict[str, str]:
    if not REVIEW_DECISIONS.exists():
        return {}
    data = json.loads(REVIEW_DECISIONS.read_text(encoding="utf-8"))
    reviewed = data.get("reviewed", {})
    return {key: str(note) for key, note in reviewed.items()}


def review_key(row: dict) -> str:
    return f"{row['kind']}|{row['name']}|{row['location']}"


def main() -> int:
    inventory = json.loads(INVENTORY.read_text(encoding="utf-8"))
    reviewed = load_reviewed()
    rows = []
    missing_sources = []
    for entry in inventory["entries"]:
        scope, basis = classify(entry)
        module, target, authorization = TARGET[scope]
        if basis == "release-artifact" or basis == "release-ci-job":
            target = "host:release"
        if basis == "platform-event":
            target = PLATFORM_EVENT_TARGETS.get(entry.get("name") or "", "host:desktop")
        if basis == "ui:theme-css":
            target = "ui:shared"
        if basis == "host-shell-file":
            target = "host:desktop-shell"
        owner = OWNER[scope]
        if target == "host:release":
            owner = "host:release"
        if target == "ui:shared":
            owner = "ui:shared"
        if target == "host:desktop-shell":
            owner = "host:desktop-shell"
        location = entry.get("location") or ""
        if location:
            src = ROOT / location.split(":")[0]
            if not src.exists():
                missing_sources.append((entry["kind"], entry.get("name") or "", location))
        test_ref, test_source = related_test_reference(location, entry.get("name") or "", entry["kind"])
        row = {
            "kind": entry["kind"],
            "name": entry.get("name") or "",
            "existing_class": entry.get("class", ""),
            "location": location,
            "existing_owner": entry.get("owner", ""),
            "proposed_scope": scope,
            "proposed_module": module,
            "proposed_target": target,
            "proposed_owner": owner,
            "proposed_authorization": authorization,
            "failure_behavior": FAILURE[scope],
            "test_reference": test_ref or "待补充（无同名或符号引用测试）",
            "test_reference_source": test_source,
            "rule_basis": basis,
            "review_state": "reviewed" if f"{entry['kind']}|{entry.get('name') or ''}|{location}" in reviewed else "proposed",
        }
        rows.append(row)
    out = OUT_DIR / "inventory-classification.csv"
    with out.open("w", newline="", encoding="utf-8") as fh:
        writer = csv.DictWriter(fh, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)

    print("wrote", out.relative_to(ROOT), "rows", len(rows))
    for field in ("proposed_scope", "proposed_target"):
        print(field, dict(sorted(Counter(r[field] for r in rows).items(), key=lambda x: -x[1])))
    print("commands by scope", dict(sorted(Counter(r["proposed_scope"] for r in rows if r["kind"] == "command").items())))
    print("by kind", dict(Counter(r["kind"] for r in rows)))
    print("test reference sources", dict(sorted(Counter(r["test_reference_source"] for r in rows).items())))
    print("rows without test reference", sum(1 for r in rows if r["test_reference_source"] == "missing"))
    print("review states", dict(sorted(Counter(r["review_state"] for r in rows).items())))
    print("missing source locations", len(missing_sources), missing_sources[:5])
    if "--list-review" in sys.argv:
        want = sys.argv[sys.argv.index("--list-review") + 1]
        for r in rows:
            if r["proposed_scope"] == want:
                print(r["kind"], r["name"], r["location"], r["rule_basis"])
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
