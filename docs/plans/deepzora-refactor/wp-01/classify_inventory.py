#!/usr/bin/env python3
"""First-pass WP-01 classification of docs/desktop-contract/inventory.json.

Every row is a proposal derived from source location and command name rules. It is not a
verified ownership record: failure behavior, tests and authorization still need review.
"""
from __future__ import annotations

import csv
import json
import re
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
INVENTORY = ROOT / "docs/desktop-contract/inventory.json"
OUT_DIR = Path(__file__).resolve().parent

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
    ("legacy-migration", re.compile(r"(RestoreGraphiteAppearance|Migrate|Legacy)")),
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


def main() -> int:
    inventory = json.loads(INVENTORY.read_text(encoding="utf-8"))
    rows = []
    for entry in inventory["entries"]:
        scope, basis = classify(entry)
        module, target, authorization = TARGET[scope]
        if basis == "release-artifact" or basis == "release-ci-job":
            target = "host:release"
        if basis == "ui:theme-css":
            target = "ui:shared"
        if basis == "host-shell-file":
            target = "host:desktop-shell"
        rows.append({
            "kind": entry["kind"],
            "name": entry.get("name") or "",
            "existing_class": entry.get("class", ""),
            "location": entry.get("location") or "",
            "existing_owner": entry.get("owner", ""),
            "proposed_scope": scope,
            "proposed_module": module,
            "proposed_target": target,
            "proposed_authorization": authorization,
            "failure_behavior": "待补充（WP-01 人工核对）",
            "test_reference": "待补充（WP-01 人工核对）",
            "rule_basis": basis,
            "review_state": "proposed",
        })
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
    if "--list-review" in sys.argv:
        want = sys.argv[sys.argv.index("--list-review") + 1]
        for r in rows:
            if r["proposed_scope"] == want:
                print(r["kind"], r["name"], r["location"], r["rule_basis"])
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
