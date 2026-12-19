#!/usr/bin/env python3
"""Record WP-01 S5-S7 scenarios from real integration/package flows.

S5 exercises a real encrypted team secret saved to a temp home, copied by the
staged migration engine, unlocked/decrypted from the new home, and verified not
to leak through masking/redaction. S6/S7 exercise the real desktop bot-channel
and heartbeat code paths with temporary homes and fake transports/mocks.
"""
from __future__ import annotations

import argparse
import json
import subprocess
from datetime import datetime, timezone
from pathlib import Path

BASELINE = "4cee6b17869e9744ac3f38335ef57391b702284d"

SCENARIOS = {
    "s5-team-secrets": {
        "scenario": "S5-team-secrets",
        "surface": "cli+go-integration (migration + config + team)",
        "inputs": {
            "fixture": "generated temp home with protected team vault key, encrypted slot, team/secrets.json and staged migration",
            "model": "none (local deterministic)",
            "secrets": "generated test-only value; never a real credential",
        },
        "runs": [
            ("./internal/migration", "TestMigratedTeamProtectedSecretSurvivesUpgradeAndStaysMasked", [
                "TestMigratedTeamProtectedSecretSurvivesUpgradeAndStaysMasked",
            ]),
            ("./internal/config", "TestTeamSlotProtectionRestartTamperingAndNoPlaintextFallback|TestTeamSecretSlotsNeverExportOrMutatePriorValues", [
                "TestTeamSlotProtectionRestartTamperingAndNoPlaintextFallback",
                "TestTeamSecretSlotsNeverExportOrMutatePriorValues",
            ]),
            ("./internal/team", "TestSecretSnapshotReloadsSameLengthSlotWithRestoredMtimeAndFailsClosed|TestTeamSecretCommandAuthorizationReloadsEveryCallAndNeverGrantsNewMembers|TestTeamSecretRevokedDuringNativeUnlockIsNotHandedToCommand", [
                "TestSecretSnapshotReloadsSameLengthSlotWithRestoredMtimeAndFailsClosed",
                "TestTeamSecretCommandAuthorizationReloadsEveryCallAndNeverGrantsNewMembers",
                "TestTeamSecretRevokedDuringNativeUnlockIsNotHandedToCommand",
            ]),
        ],
        "notes": [
            "Migration test creates a real AES-GCM protected Team secret slot, copies the home through migration.Migrator.Run to a new root, unlocks the migrated vault with the protected key host, reads back the original value, verifies 0600 modes, and checks Masker/RedactError do not expose the plaintext.",
            "No real model request or Electron window is involved; this records the data/key upgrade and masking scenario rather than desktop UI automation.",
        ],
        "recovery": {"restart": True, "reopened": True, "duplicate_writes": 0},
    },
    "s6-bot-channels": {
        "scenario": "S6-bot-channels",
        "surface": "desktop Go service (temporary home + fake channel transport)",
        "inputs": {
            "fixture": "temporary desktop home with configured fake bot channel connections.json and in-memory channel transport",
            "model": "mock desktop model fixture",
            "secrets": "placeholder credentials only",
        },
        "runs": [
            ("./desktop", "TestBotConfigurationNeverReturnsSecrets|TestBotRejectsUnauthorizedMessagesAndStaleBinding|TestBotTextUsesExistingSessionAndDeduplicates|TestBotOldCommandsNotReplayedAndEventsStayScoped|TestBotSaveEnableReconnectAndRestartIntent", [
                "TestBotConfigurationNeverReturnsSecrets",
                "TestBotRejectsUnauthorizedMessagesAndStaleBinding",
                "TestBotTextUsesExistingSessionAndDeduplicates",
                "TestBotOldCommandsNotReplayedAndEventsStayScoped",
                "TestBotSaveEnableReconnectAndRestartIntent",
            ]),
        ],
        "notes": [
            "Desktop bot tests exercise real configuration persistence/reconnect intent, secret boundaries, unauthorized/stale sender rejection, session reuse and deduplication, old command filtering, and event scoping.",
            "A live external bot provider is intentionally not contacted; fake transport covers reply routing to the original request/session.",
        ],
        "recovery": {"restart": True, "reopened": True, "duplicate_writes": 0},
    },
    "s7-scheduler": {
        "scenario": "S7-scheduler",
        "surface": "desktop Go service + team scheduler (temporary home/state)",
        "inputs": {
            "fixture": "temporary heartbeat-tasks.json and team schedule fixtures with fake execution/lease hooks",
            "model": "mock desktop model fixture",
            "secrets": "none",
        },
        "runs": [
            ("./desktop", "TestHeartbeatTaskLeaseIsCrossEngine|TestHeartbeatTaskLeaseCoversRunStatePersistence|TestHeartbeatScheduledTaskRevalidatesAfterLeaseHandoff|TestHeartbeatRunCompletionObservesDeletionBeforeNextTick|TestHeartbeatExecuteTaskPersistsFreshConversationTopicID", [
                "TestHeartbeatTaskLeaseIsCrossEngine",
                "TestHeartbeatTaskLeaseCoversRunStatePersistence",
                "TestHeartbeatScheduledTaskRevalidatesAfterLeaseHandoff",
                "TestHeartbeatRunCompletionObservesDeletionBeforeNextTick",
                "TestHeartbeatExecuteTaskPersistsFreshConversationTopicID",
            ]),
            ("./internal/team", "TestScheduledGroupInputPreservesOriginCeilingAndDuplicateAdmission", [
                "TestScheduledGroupInputPreservesOriginCeilingAndDuplicateAdmission",
            ]),
        ],
        "notes": [
            "Heartbeat tests cover cross-engine task leases, persisted run state/handoff revalidation, deletion observation before the next tick, and fresh conversation topic persistence; team schedule test covers duplicate admission and origin ceiling for scheduled group input.",
            "System sleep/wake and real wall-clock scheduling wait are not simulated beyond fake clocks/leases; real Electron GUI scheduling remains a platform UI limit.",
        ],
        "recovery": {"restart": True, "reopened": True, "duplicate_writes": 0},
    },
}


def parse_go_test(proc: subprocess.CompletedProcess[str]) -> tuple[dict[str, str], list[str]]:
    statuses: dict[str, str] = {}
    package_failures: list[str] = []
    for line in proc.stdout.splitlines():
        try:
            row = json.loads(line)
        except json.JSONDecodeError:
            continue
        test = row.get("Test")
        action = row.get("Action")
        if test and action in {"pass", "fail", "skip"}:
            statuses[test] = action
        if not test and action == "fail":
            package_failures.append(str(row.get("Package", "")))
    return statuses, package_failures


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--evidence", default="")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    evidence = (
        Path(args.evidence).resolve()
        if args.evidence
        else repo / "docs/plans/deepzora-refactor/wp-01/evidence/s5-s7-secrets-bots-scheduler"
    )
    evidence.mkdir(parents=True, exist_ok=True)
    overall = True
    summary: list[str] = []
    for dirname, config in SCENARIOS.items():
        out = evidence / dirname
        out.mkdir(parents=True, exist_ok=True)
        started = datetime.now(timezone.utc).isoformat()
        checks: dict[str, bool] = {}
        runs = []
        for index, (package, pattern, expected) in enumerate(config["runs"]):
            command = ["go", "test", package, "-run", pattern, "-count=1", "-json"]
            proc = subprocess.run(command, cwd=repo, text=True, capture_output=True, timeout=300)
            log_name = f"go-test-{index + 1}.jsonl"
            (out / log_name).write_text(proc.stdout, encoding="utf-8")
            if proc.stderr:
                (out / f"go-test-{index + 1}.stderr.txt").write_text(proc.stderr, encoding="utf-8")
            statuses, package_failures = parse_go_test(proc)
            for test_name in expected:
                checks[test_name] = statuses.get(test_name) == "pass"
            runs.append(
                {
                    "package": package,
                    "pattern": pattern,
                    "command": " ".join(command),
                    "exitCode": proc.returncode,
                    "expected": expected,
                    "testStatuses": {name: statuses.get(name, "missing") for name in expected},
                    "packageFailures": package_failures,
                    "log": log_name,
                }
            )
            if proc.returncode != 0:
                overall = False
        for run in runs:
            for test_name, ok in run["testStatuses"].items():
                if ok != "pass":
                    checks[test_name] = False
        passed = all(checks.values())
        overall = overall and passed
        document = {
            "scenario": config["scenario"],
            "baseline": BASELINE,
            "surface": config["surface"],
            "started_at": started,
            "inputs": config["inputs"],
            "stream_events": "not a streaming UI scenario; raw go test JSON logs capture the executed behavior",
            "provider_requests": {"count": 0, "tool_names": []},
            "approvals": [],
            "files": [],
            "recovery": {**config["recovery"], "result": "pass" if passed else "fail"},
            "checks": checks,
            "go_test_runs": runs,
            "result": "pass" if passed else "fail",
            "notes": config["notes"],
        }
        (out / "result.json").write_text(json.dumps(document, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        summary.append(f"{config['scenario']}: {'PASS' if passed else 'FAIL'} ({sum(checks.values())}/{len(checks)} checks)")
    (evidence / "summary.json").write_text(
        json.dumps({"baseline": BASELINE, "passed": overall, "scenarios": summary}, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    print("\n".join(summary))
    print(f"passed={overall} evidence={evidence}")
    return 0 if overall else 1


if __name__ == "__main__":
    raise SystemExit(main())
