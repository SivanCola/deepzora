#!/usr/bin/env python3
"""Record S8 fresh-install baseline: only coding preinstalled, offline boot, no module revival."""
import argparse, json, os, shutil, subprocess, tempfile, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def parse_events(text: str):
    out = []
    for line in text.splitlines():
        try:
            out.append(json.loads(line))
        except Exception:
            pass
    return out


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("binary", type=Path)
    ap.add_argument("--evidence", type=Path, required=True)
    args = ap.parse_args()
    root = Path(tempfile.mkdtemp(prefix="deepzora-refactor-s8-"))
    evidence = args.evidence.resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    home = root / "home"
    state = root / "state"
    cache = root / "cache"
    user = root / "user"
    workspace = root / "workspace"
    for d in (home, state, cache, user, workspace):
        d.mkdir(parents=True, exist_ok=True)
    (workspace / "note.md").write_text("# 离线资料\n\n- 文件工具可用。\n", encoding="utf-8")
    marker = root / "chrome-launched.marker"
    fake_chrome = root / "fake-chrome"
    fake_chrome.write_text("#!/bin/sh\ntouch " + repr(str(marker)) + "\nexit 0\n", encoding="utf-8")
    fake_chrome.chmod(0o755)
    requests = []
    class Provider(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass
        def do_GET(self):
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps({"data": [{"id": "test", "object": "model"}]}).encode())
        def do_POST(self):
            payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            requests.append(payload)
            messages = payload.get("messages", [])
            user_index = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
            tool_messages = [m for m in messages[user_index + 1:] if m.get("role") == "tool"]
            step = len(tool_messages)
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            if step < 2:
                query = "code_index" if step == 0 else "browser"
                call = {"action": "search", "query": query, "limit": 8}
                delta = {"tool_calls": [{"index": 0, "id": f"cap-{step}", "type": "function", "function": {"name": "use_capability", "arguments": json.dumps(call)}}]}
                finish = "tool_calls"
            else:
                delta = {"content": "S8 DONE"}
                finish = "stop"
            self.wfile.write(("data: " + json.dumps({"choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}) + "\n\n").encode())
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
    provider = ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    env = {
        **os.environ,
        "DEEPZORA_HOME": str(home),
        "DEEPZORA_STATE_HOME": str(state),
        "DEEPZORA_CACHE_HOME": str(cache),
        "HOME": str(user),
        "USERPROFILE": str(user),
        "DEEPZORA_REFACTOR_SMOKE_KEY": "fixture-only",
        "XDG_CACHE_HOME": str(root / "xdg-cache"),
        "XDG_CONFIG_HOME": str(root / "xdg-config"),
        "HTTP_PROXY": "http://127.0.0.1:9",
        "HTTPS_PROXY": "http://127.0.0.1:9",
        "NO_PROXY": "127.0.0.1,localhost",
        "no_proxy": "127.0.0.1,localhost",
    }
    env_before = dict(env)

    def base_config(browser_enabled: bool, chrome_path: str = "") -> str:
        browser = "[browser]\nenabled = true\nchrome_path = " + json.dumps(chrome_path) + "\n" if browser_enabled else ""
        return (
            'default_model = "s8-fixture/test"\n'
            '[desktop]\nlanguage = "zh"\ncheck_updates = false\ntelemetry = false\nmetrics = false\n'
            'default_tool_approval_mode = "workspace-write"\n'
            + browser
            + f'[[providers]]\nname = "s8-fixture"\nkind = "openai"\nbase_url = "http://127.0.0.1:{provider.server_port}/v1"\nmodels = ["test"]\napi_key_env = "DEEPZORA_REFACTOR_SMOKE_KEY"\n'
        )

    def run_case(name: str, config_text: str):
        (home / "config.toml").write_text(config_text, encoding="utf-8")
        before = len(requests)
        if marker.exists():
            marker.unlink()
        proc = subprocess.run(
            [str(args.binary.resolve()), "run", "--dir", str(workspace), "--events-jsonl", f"RUN {name}: 离线检查基础能力"],
            cwd=workspace, env=env, capture_output=True, text=True, timeout=180,
        )
        events = parse_events(proc.stdout)
        relevant = requests[before:]
        tools = []
        for req in relevant:
            for tool in req.get("tools", []):
                tool_name = tool.get("function", {}).get("name") or tool.get("name")
                if tool_name:
                    tools.append(tool_name)
        tools = sorted(set(tools))
        search_code_index = ""
        search_browser = ""
        if relevant:
            last = relevant[-1]
            messages = last.get("messages", [])
            user_index = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
            tool_messages = [m for m in messages[user_index + 1:] if m.get("role") == "tool"]
            if len(tool_messages) > 0:
                search_code_index = str(tool_messages[0].get("content", ""))
            if len(tool_messages) > 1:
                search_browser = str(tool_messages[1].get("content", ""))
        (evidence / f"events-{name}.jsonl").write_text(proc.stdout, encoding="utf-8")
        (evidence / f"stderr-{name}.txt").write_text(proc.stderr, encoding="utf-8")
        snapshot = {
            "plugin_packages": (home / "plugin-packages.json").exists(),
            "plugins_dir": (home / "plugins").exists(),
            "plugin_center_lock": (home / "plugin-center.lock.json").exists(),
        }
        run_done = [e for e in events if e.get("kind") == "run_done"]
        return {
            "name": name,
            "exit_zero": proc.returncode == 0,
            "run_done_ok": len(run_done) == 1 and run_done[0].get("ok") is True,
            "requests": len(relevant),
            "events": len(events),
            "exposed_tools": tools,
            "search_code_index": search_code_index[:1000],
            "search_browser": search_browser[:1000],
            "module_state_snapshot": snapshot,
            "chrome_launched": marker.exists(),
        }

    # 1. Fresh empty user home: only the preinstalled coding module exists.
    fresh = run_case("fresh", base_config(False))
    # 2. Optional module installed but disabled: config cannot re-enable it.
    (home / "plugin-packages.json").write_text(json.dumps({
        "version": 1,
        "plugins": [{
            "name": "browser",
            "source": "plugincenter:official/browser",
            "root": "plugins/browser",
            "version": "0.1.0",
            "enabled": False,
        }],
    }), encoding="utf-8")
    (state / "browser").mkdir(parents=True, exist_ok=True)
    disabled = run_case("disabled-browser", base_config(True, str(fake_chrome)))
    # 3. Uninstalled optional module tombstone: leftover legacy usage data must not revive it.
    (home / "plugin-packages.json").write_text(json.dumps({"version": 1, "plugins": []}), encoding="utf-8")
    (home / "plugin-center.lock.json").write_text(json.dumps({"removed": ["official/browser", "official/team", "official/scheduler", "official/bots"]}), encoding="utf-8")
    for legacy in (state / "browser", state / "team", state / "bot-channels"):
        legacy.mkdir(parents=True, exist_ok=True)
    (state / "team" / "roster.json").write_text("{}", encoding="utf-8")
    (state / "heartbeat-tasks.json").write_text("{}", encoding="utf-8")
    tombstone = run_case("uninstalled-browser", base_config(True, str(fake_chrome)))
    def no_browser_result(r):
        text = (r["search_browser"] + "\n" + "\n".join(r["exposed_tools"])).lower()
        return "browser_" not in text and "browser navigate" not in text and "browser_" not in r["search_browser"].lower()
    def coding_result(r):
        return "code_index" in r["search_code_index"]
    checks = {
        "fresh_exit_zero": fresh["exit_zero"] and fresh["run_done_ok"],
        "fresh_requests_expected": fresh["requests"] == 3,
        "fresh_coding_capability_available": coding_result(fresh),
        "fresh_no_browser_capability": no_browser_result(fresh),
        "fresh_no_optional_module_state": not any(fresh["module_state_snapshot"].values()),
        "offline_base_functional": fresh["exit_zero"] and fresh["run_done_ok"] and "read_file" in fresh["exposed_tools"],
        "disabled_module_not_reenabled_by_config": disabled["exit_zero"] and disabled["run_done_ok"] and coding_result(disabled) and no_browser_result(disabled),
        "uninstalled_module_tombstone_not_revived": tombstone["exit_zero"] and tombstone["run_done_ok"] and coding_result(tombstone) and no_browser_result(tombstone),
        "no_fake_chrome_launched": not fresh["chrome_launched"] and not disabled["chrome_launched"] and not tombstone["chrome_launched"],
        "environment_unchanged": env == env_before,
    }
    result = {
        "scenario": "S8-fresh-install",
        "surface": "cli-empty-home-offline",
        "cases": [fresh, disabled, tombstone],
        "checks": checks,
        "note": "disabled/tombstone cases intentionally enable [browser] and point chrome_path at a fake marker script to detect any revival or external Chrome launch.",
    }
    (evidence / "result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    provider.shutdown()
    return 0 if all(checks.values()) else 1


if __name__ == "__main__":
    raise SystemExit(main())
