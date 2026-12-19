#!/usr/bin/env python3
"""Record WP-01 S2 Web UI history pagination with the default React workspace.

Seeds a long local session (default 100 turns) through the real deepzora web UI
and local SSE model fixture, reloads the session from durable storage, then
verifies bounded 32-entry history pages, repeated Load earlier messages clicks,
the 3-page retained-window cap with newest-page eviction, an older-exhaustion
boundary, one Load newer messages step, and reload restoration.

The React transcript pages by entries (32 messages per window page), which is
16 simple user+assistant turns per page.
"""
from __future__ import annotations

import argparse
import json
import os
import queue
import re
import subprocess
import tempfile
import threading
import time
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

RANGE_PATTERN = re.compile(r"Turns (\d+)–(\d+) of (\d+)")
PAGE_ENTRIES = 32
WINDOW_PAGES = 3
MAX_RETAINED_TURNS = (PAGE_ENTRIES * WINDOW_PAGES) // 2


def parse_range(label: str) -> tuple[int, int, int]:
    match = RANGE_PATTERN.search(label)
    if not match:
        raise AssertionError(f"unexpected history range label: {label!r}")
    return int(match.group(1)), int(match.group(2)), int(match.group(3))


def wait_settled(page, previous: str, timeout: int = 30000) -> str:
    """Wait for a page transition to finish and the range label to stay stable."""
    deadline = time.monotonic() + timeout / 1000
    last = None
    stable_since = None
    first_seen = time.monotonic()
    while time.monotonic() < deadline:
        label = page.locator(".chat-history-window")
        current = label.inner_text().strip() if label.count() else None
        older = page.locator(".chat-older")
        older_idle = older.count() == 0 or (older.is_enabled() and older.inner_text().strip() != "Loading…")
        newer = page.locator(".chat-history-newer button")
        newer_idle = newer.count() == 0 or (newer.first.is_enabled() and newer.first.inner_text().strip() != "Loading…")
        if current != last:
            last = current
            stable_since = time.monotonic()
        changed = current and current != previous
        settled = time.monotonic() - (stable_since or first_seen) >= 0.35
        if current and older_idle and newer_idle and settled and (changed or time.monotonic() - first_seen > 0.8):
            return current
        time.sleep(0.05)
    raise AssertionError(f"history range did not settle after {previous!r}; last={last!r}")


def is_history_frame(data: str) -> bool:
    return any(key in data for key in (
        "ReadSessionHistoryWindow",
        "BeginSessionHistoryReadForTab",
        '"startTurn"',
        '"olderCursor"',
        '"hasOlder"',
    ))


def write_protocol_evidence(evidence: Path, frames: list[dict[str, object]]) -> None:
    history = [frame for frame in frames if isinstance(frame.get("data"), str) and is_history_frame(frame["data"])]
    sent_methods: Counter[str] = Counter()
    for frame in frames:
        if frame.get("direction") != "sent":
            continue
        try:
            message = json.loads(str(frame.get("data", "")))
        except json.JSONDecodeError:
            continue
        method = message.get("method") or message.get("type")
        if isinstance(method, str):
            sent_methods[method] += 1
    summary = {
        "totalFrames": len(frames),
        "sentFrames": sum(1 for frame in frames if frame.get("direction") == "sent"),
        "receivedFrames": sum(1 for frame in frames if frame.get("direction") == "received"),
        "historyFrames": len(history),
        "historyBytes": sum(len(str(frame.get("data", ""))) for frame in history),
        "sentMethods": dict(sorted(sent_methods.items())),
    }
    (evidence / "history-protocol.json").write_text(json.dumps(history, ensure_ascii=False))
    (evidence / "protocol-summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--turns", type=int, default=100)
    parser.add_argument("--evidence", type=Path)
    parser.add_argument("--browser-executable")
    args = parser.parse_args()
    if args.turns < 97:
        raise SystemExit("--turns must be >= 97 to exercise more than 3 pages of 32 entries")

    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s2-web-"))
    evidence = args.evidence or root / "evidence"
    evidence.mkdir(parents=True, exist_ok=True)
    workspace = root / "workspace"
    workspace.mkdir()
    home = root / "home"
    home.mkdir()
    requests = []

    class Provider(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_GET(self):
            body = json.dumps({"data": [{"id": "test", "object": "model"}]}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            raw = self.rfile.read(int(self.headers["Content-Length"]))
            payload = json.loads(raw)
            messages = payload.get("messages", [])
            user_index = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
            user = json.dumps(messages[user_index].get("content", "")) if user_index >= 0 else ""
            match = re.search(r"PAGE_SEED_(\d{3})", user)
            requests.append({
                "index": len(requests),
                "marker": match.group(0) if match else None,
                "messageCount": len(messages),
                "userMessageIndex": user_index,
                "payloadBytes": len(raw),
            })
            reply = f"PAGE_REPLY_{match.group(1)}" if match else "PAGE_UNEXPECTED"
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            chunk = {"choices": [{"index": 0, "delta": {"content": reply}, "finish_reason": "stop"}]}
            self.wfile.write(("data: " + json.dumps(chunk) + "\n\n").encode())
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()

    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    (home / "config.toml").write_text(f'''default_model = "pagination-smoke/test"
[desktop]
language = "en"
check_updates = false
telemetry = false
metrics = false
default_tool_approval_mode = "workspace-write"
[[providers]]
name = "pagination-smoke"
kind = "openai"
base_url = "http://127.0.0.1:{provider.server_port}/v1"
models = ["test"]
api_key_env = "DEEPZORA_REFACTOR_S2_KEY"
''')
    env = {
        **os.environ,
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_REFACTOR_S2_KEY": "fixture-only",
        "XDG_CACHE_HOME": str(root / "cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "XDG_CONFIG_HOME": str(root / "config"),
    }
    process = subprocess.Popen(
        [str(args.binary.resolve()), "web", "--no-open", "--dir", str(workspace)],
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )
    lines: queue.Queue[str] = queue.Queue()
    logs: list[str] = []

    def read_log(stream):
        for line in stream:
            logs.append(line)
            lines.put(line)

    threading.Thread(target=read_log, args=(process.stdout,), daemon=True).start()
    frames: list[dict[str, object]] = []
    errors: list[str] = []
    console: list[str] = []
    checks: dict[str, bool] = {}
    ranges: list[str] = []
    steps: list[dict[str, object]] = []
    result_extra: dict[str, object] = {}
    try:
        access_url = None
        deadline = time.monotonic() + 90
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError("CLI exited before startup: " + "".join(logs))
            try:
                line = lines.get(timeout=1)
            except queue.Empty:
                continue
            match = re.search(r"Deepzora Web: (http://127\.0\.0\.1:\d+/#token=[a-f0-9]+)", line)
            if match:
                access_url = match.group(1)
                break
        assert access_url, "CLI did not print a local authenticated URL"

        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(headless=True, executable_path=args.browser_executable)
            context = browser.new_context(viewport={"width": 1440, "height": 1000})
            page = context.new_page()
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on("console", lambda message: console.append(f"{message.type}: {message.text}"))
            page.on("websocket", lambda socket: (
                socket.on("framesent", lambda data: frames.append({"direction": "sent", "data": data})),
                socket.on("framereceived", lambda data: frames.append({"direction": "received", "data": data})),
            ))
            page.goto(access_url)
            page.wait_for_load_state("networkidle")
            composer = page.locator("#composer-input")
            composer.wait_for(state="visible", timeout=60000)

            for index in range(args.turns):
                marker = f"PAGE_SEED_{index:03d}"
                composer.fill(marker)
                expect(page.locator(".composer__btn--send")).to_be_enabled(timeout=60000)
                composer.press("Enter")
                page.get_by_text(f"PAGE_REPLY_{index:03d}", exact=True).wait_for(timeout=60000)
                if (index + 1) % 25 == 0:
                    print(f"seeded {index + 1}/{args.turns} turns", flush=True)

            expect(page.get_by_text(f"PAGE_REPLY_{args.turns - 1:03d}", exact=True)).to_be_visible(timeout=60000)
            page.screenshot(path=str(evidence / "seeded-latest.png"), full_page=True)

            # Reload restores the session from durable storage, not live DOM.
            page.reload(wait_until="networkidle")
            composer = page.locator("#composer-input")
            composer.wait_for(state="visible", timeout=60000)
            page.get_by_text(f"PAGE_REPLY_{args.turns - 1:03d}", exact=True).wait_for(timeout=60000)
            range_label = page.locator(".chat-history-window")
            range_label.wait_for(state="visible", timeout=30000)
            initial_range = range_label.inner_text().strip()
            initial_start, initial_end, initial_total = parse_range(initial_range)
            ranges.append(initial_range)
            steps.append({"step": "initial", "range": initial_range})
            checks["initial_page_is_entry_bounded_newest"] = (
                initial_total == args.turns
                and initial_end == args.turns
                and 1 < initial_start
                and (initial_end - initial_start + 1) <= PAGE_ENTRIES // 2
            )
            checks["older_button_visible"] = page.locator(".chat-older").is_visible()
            checks["no_newer_controls_initially"] = page.locator(".chat-history-newer").count() == 0
            page.screenshot(path=str(evidence / "page-1.png"), full_page=True)

            # Reading earlier pages is a reader-mode action: scroll up in the
            # transcript first so the follow cut no longer auto-fills newer pages.
            scroller = page.locator(".chat-flow-scroll")
            scroller.focus()
            page.keyboard.press("PageUp")
            page.wait_for_function(
                "() => document.querySelector('.chat-flow-scroll')?.getAttribute('data-scroll-mode') === 'reader'",
                timeout=15000,
            )
            checks["transcript_in_reader_mode"] = scroller.get_attribute("data-scroll-mode") == "reader"

            # Three Load earlier clicks: pages 2 and 3 extend the window, page 4
            # exceeds the 3-page cap and evicts the newest page.
            click_ranges: list[str] = []
            current = initial_range
            for index in range(1, 4):
                expect(page.locator(".chat-older")).to_be_enabled(timeout=30000)
                page.locator(".chat-older").click()
                current = wait_settled(page, current)
                ranges.append(current)
                click_ranges.append(current)
                steps.append({"step": f"older-click-{index}", "range": current})
                page.screenshot(path=str(evidence / f"older-click-{index}.png"), full_page=True)

            start1, end1, total1 = parse_range(click_ranges[0])
            start2, end2, total2 = parse_range(click_ranges[1])
            start3, end3, total3 = parse_range(click_ranges[2])
            checks["first_older_page_extends_window"] = (
                start1 < initial_start and end1 == args.turns and total1 == args.turns
                and (start1 - 0) > 0
            )
            checks["second_older_page_extends_window"] = (
                start2 < start1 and end2 == args.turns and total2 == args.turns
            )
            checks["third_page_retains_3_page_cap"] = (
                start3 < start2 and end3 < args.turns
                and (end3 - start3 + 1) <= MAX_RETAINED_TURNS
                and page.locator(".chat-history-newer").is_visible()
            )
            checks["newest_page_evicted_from_window"] = end3 < args.turns and start3 >= 1

            # Keep loading earlier until the boundary is exhausted, confirming
            # the window stays capped while moving toward turn 1.
            click_count = 3
            while page.locator(".chat-older").count() > 0 and click_count < 12:
                if not page.locator(".chat-older").is_visible():
                    break
                expect(page.locator(".chat-older")).to_be_enabled(timeout=30000)
                page.locator(".chat-older").click()
                click_count += 1
                current = wait_settled(page, current)
                ranges.append(current)
                steps.append({"step": f"older-click-{click_count}", "range": current})
                span_start, span_end, _ = parse_range(current)
                if page.locator(".chat-older").count() == 0:
                    break
                if span_start == 1:
                    break
            exhausted_start, exhausted_end, exhausted_total = parse_range(current)
            checks["older_exhaustion_reaches_turn_one"] = (
                exhausted_start <= 2 and exhausted_total == args.turns
                and page.locator(".chat-older").count() == 0
                and page.get_by_text("PAGE_REPLY_000", exact=True).count() >= 1
            )
            checks["older_paging_keeps_3_page_cap"] = (
                (exhausted_end - exhausted_start + 1) <= MAX_RETAINED_TURNS
                and page.locator(".chat-history-newer").is_visible()
            )
            page.screenshot(path=str(evidence / "older-exhausted.png"), full_page=True)

            # One newer page step returns toward the latest turns while keeping
            # the retained window capped.
            newer_button = page.locator(".chat-history-newer button").first
            newer_button.wait_for(state="visible", timeout=30000)
            newer_button.click()
            newer_range = wait_settled(page, current)
            ranges.append(newer_range)
            steps.append({"step": "newer-click-1", "range": newer_range})
            current = newer_range
            newer_start, newer_end, newer_total = parse_range(newer_range)
            checks["newer_page_moves_toward_latest"] = (
                newer_end > exhausted_end and newer_total == args.turns
                and (newer_end - newer_start + 1) <= MAX_RETAINED_TURNS
            )
            page.screenshot(path=str(evidence / "newer-step.png"), full_page=True)
            result_extra["olderClicks"] = click_count

            # A clean reload returns to the newest page window and preserves history.
            page.reload(wait_until="networkidle")
            composer = page.locator("#composer-input")
            composer.wait_for(state="visible", timeout=60000)
            page.get_by_text(f"PAGE_REPLY_{args.turns - 1:03d}", exact=True).wait_for(timeout=60000)
            range_label = page.locator(".chat-history-window")
            range_label.wait_for(state="visible", timeout=30000)
            reload_range = range_label.inner_text().strip()
            ranges.append(reload_range)
            steps.append({"step": "reload", "range": reload_range})
            checks["reload_restores_newest_page"] = reload_range == initial_range
            checks["no_duplicate_provider_requests"] = len(requests) == args.turns
            checks["no_page_errors"] = not errors
            checks["history_has_no_older_after_reload_latest"] = (reload_range == initial_range)
            page.screenshot(path=str(evidence / "reload-restored.png"), full_page=True)
            browser.close()

        (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False, indent=2) + "\n")
        write_protocol_evidence(evidence, frames)
        (evidence / "browser-errors.json").write_text(json.dumps(errors))
        (evidence / "console.txt").write_text("\n".join(console))
        (evidence / "service.log").write_text("".join(logs))
        result = {
            "scenario": "S2-web-history-pagination",
            "surface": "web (default React UI, real CLI service, headless Chromium)",
            "turns": args.turns,
            "pageEntries": PAGE_ENTRIES,
            "windowMaxPages": WINDOW_PAGES,
            "maxRetainedTurns": MAX_RETAINED_TURNS,
            "ranges": ranges,
            "steps": steps,
            "providerRequestCount": len(requests),
            "checks": checks,
            "passed": all(checks.values()),
            "evidence": str(evidence),
            **result_extra,
        }
        (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n")
        print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)
        return 0 if result["passed"] else 1
    except Exception as error:
        failure = {
            "scenario": "S2-web-history-pagination",
            "error": f"{type(error).__name__}: {error}",
            "ranges": ranges,
            "steps": steps,
            "checks": checks,
            "providerRequestCount": len(requests),
            "evidence": str(evidence),
        }
        try:
            (evidence / "failure.json").write_text(json.dumps(failure, ensure_ascii=False, indent=2) + "\n")
            (evidence / "service.log").write_text("".join(logs))
            (evidence / "console.txt").write_text("\n".join(console))
            (evidence / "browser-errors.json").write_text(json.dumps(errors))
            (evidence / "model-requests.json").write_text(json.dumps(requests, ensure_ascii=False, indent=2) + "\n")
            write_protocol_evidence(evidence, frames)
        except OSError:
            pass
        print(json.dumps(failure, ensure_ascii=False, indent=2), flush=True)
        raise
    finally:
        process.terminate()
        try:
            process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            process.kill()
        provider.shutdown()


if __name__ == "__main__":
    raise SystemExit(main())
