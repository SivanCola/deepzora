//! Browser host/browser.* reverse-interface self-test and Go-host bridge.
//!
//! Usage:
//!   browser_host --self-test <engine-binary> <socket-path>
//!   browser_host --bridge <host-binary> <home> <workspace> <engine-binary> <socket-path> <prompt>
#![forbid(unsafe_code)]

use std::collections::BTreeMap;
use std::env;
use std::fs;
use std::path::Path;
use std::process::ExitCode;
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use browser_pane::host_calls::{BrowserHost, is_browser_host_method};
use browser_pane::{BrowserPane, BrowserStatus, ShutdownReport};
use deepzora_host_client::host_calls::dispatch_host_call;
use deepzora_host_client::native::NativeHost;
use serde_json::{Value, json};

fn record(checks: &mut Vec<(String, bool, Value)>, name: &str, ok: bool, detail: Value) {
    checks.push((name.to_string(), ok, detail));
}

fn ok_call(
    host: &mut BrowserHost,
    name: &str,
    method: &str,
    params: Value,
) -> Result<Value, String> {
    host.dispatch(method, &params)
        .map_err(|error| format!("{name}: {} (code {})", error.message, error.code))
}

fn err_call(host: &mut BrowserHost, method: &str, params: Value) -> (i64, String) {
    match host.dispatch(method, &params) {
        Ok(value) => (-1, format!("unexpected success: {value}")),
        Err(error) => (error.code, error.message),
    }
}

fn png_size(data: &[u8]) -> Option<(u32, u32)> {
    if data.len() < 24 || &data[..8] != b"\x89PNG\r\n\x1a\n" {
        return None;
    }
    let width = u32::from_be_bytes(data[16..20].try_into().ok()?);
    let height = u32::from_be_bytes(data[20..24].try_into().ok()?);
    Some((width, height))
}

fn shutdown_json(report: &ShutdownReport) -> Value {
    json!({
        "completed": report.completed,
        "exitCode": report.exit_code,
        "killed": report.killed,
        "stderr": report.stderr,
    })
}

fn status_json(status: &BrowserStatus) -> Value {
    json!({
        "tabId": status.tab_id,
        "url": status.url,
        "title": status.title,
        "width": status.width,
        "height": status.height,
        "frames": status.frames,
        "lastSeq": status.last_seq,
        "lastFrameBytes": status.last_frame_bytes,
        "lastFrameHash": status.last_frame_hash,
        "lastError": status.last_error,
    })
}

fn run_self_test(engine: &Path, socket: &Path) -> Result<Value, String> {
    let pane = Arc::new(BrowserPane::launch(engine, socket).map_err(|error| error.to_string())?);
    let info = pane.engine_info().clone();
    let synthetic = pane.supports("dom-actions");
    let work_dir = socket
        .parent()
        .unwrap_or_else(|| Path::new("/tmp"))
        .join(format!("browser-host-self-test-{}", std::process::id()));
    let shots = work_dir.join("shots");
    fs::create_dir_all(&shots).map_err(|error| format!("create shots dir: {error}"))?;
    let mut host = BrowserHost::new(Arc::clone(&pane)).with_scratch_root(work_dir.join("scratch"));
    let mut checks: Vec<(String, bool, Value)> = Vec::new();
    let mut artifacts = serde_json::Map::new();
    let scope = "a".repeat(64);

    let (code, message) = err_call(&mut host, "host/browser.unknown", json!({}));
    record(&mut checks, "unknown-method", code == -32601, json!({"code": code, "message": message}));
    let (code, message) = err_call(&mut host, "host/browser.grant", json!(["bad"]));
    record(&mut checks, "invalid-params", code == -32602, json!({"code": code, "message": message}));
    let (code, message) = err_call(&mut host, "host/browser.grant", json!({"grantId": "", "tabId": "task-1"}));
    record(&mut checks, "empty-grant-rejected", code == -32012, json!({"code": code, "message": message}));

    let grant_params = json!({
        "grantId": "grant-1",
        "tabId": "task-1",
        "sessionId": "session-1",
        "diagnosticScope": scope,
        "teamAgentId": "a-0123456789abcdef",
    });
    let value = ok_call(&mut host, "grant", "host/browser.grant", grant_params.clone())?;
    record(&mut checks, "grant", value == json!({}), value.clone());
    let list = ok_call(&mut host, "tabs-list-empty", "host/browser.tabs.list", json!({"grantId": "grant-1"}))?;
    record(&mut checks, "tabs-list-empty", list.get("tabs") == Some(&json!([])), list.clone());

    let tab = ok_call(
        &mut host,
        "tabs-open",
        "host/browser.tabs.open",
        json!({"grantId": "grant-1", "url": "https://deepzora.test/docs", "temporary": true, "requestId": "req-open-1"}),
    )?;
    let tab_id = tab.get("id").and_then(Value::as_str).unwrap_or_default().to_string();
    let expected_title = if synthetic { "deepzora.test" } else { "WP11 CEF First" };
    record(
        &mut checks,
        "tabs-open",
        tab_id == "tab-1"
            && tab.get("url").and_then(Value::as_str) == Some("https://deepzora.test/docs")
            && tab.get("loading").and_then(Value::as_bool) == Some(false)
            && tab.get("temporary").and_then(Value::as_bool) == Some(true)
            && tab.get("title").and_then(Value::as_str).is_some_and(|title| title.contains(expected_title)),
        tab.clone(),
    );
    pane.wait_for_frames(1, Duration::from_secs(20))
        .map_err(|error| format!("waiting for first sidecar frame: {error}"))?;
    let list = ok_call(&mut host, "tabs-list-one", "host/browser.tabs.list", json!({"grantId": "grant-1"}))?;
    record(
        &mut checks,
        "tabs-list-one",
        list.pointer("/tabs/0/id").and_then(Value::as_str) == Some(tab_id.as_str()),
        list.clone(),
    );

    let _ = ok_call(
        &mut host,
        "grant-cross-session",
        "host/browser.grant",
        json!({"grantId": "grant-2", "tabId": "task-1", "sessionId": "session-2"}),
    )?;
    let list = ok_call(&mut host, "cross-session-list", "host/browser.tabs.list", json!({"grantId": "grant-2"}))?;
    record(&mut checks, "cross-session-list-empty", list.get("tabs") == Some(&json!([])), list.clone());
    let (code, message) = err_call(
        &mut host,
        "host/browser.snapshot",
        json!({"grantId": "grant-2", "tabId": tab_id}),
    );
    record(&mut checks, "cross-session-tab-rejected", code == -32012, json!({"code": code, "message": message}));
    let _ = ok_call(&mut host, "revoke-grant-2", "host/browser.revoke", json!({"grantId": "grant-2"}))?;

    let snapshot = ok_call(
        &mut host,
        "snapshot",
        "host/browser.snapshot",
        json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}),
    )?;
    let token1 = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
    let tree1 = snapshot.get("tree").and_then(Value::as_str).unwrap_or_default().to_string();
    let refs_expected = if synthetic { 5 } else { 0 };
    record(
        &mut checks,
        "snapshot",
        !token1.is_empty()
            && snapshot.get("refs").and_then(Value::as_u64) == Some(refs_expected)
            && snapshot.get("url").and_then(Value::as_str) == Some("https://deepzora.test/docs")
            && snapshot.pointer("/observation/cssWidth").and_then(Value::as_u64) == Some(480)
            && snapshot.pointer("/observation/cssHeight").and_then(Value::as_u64) == Some(320)
            && if synthetic {
                tree1.contains("button \"Click me\"") && tree1.contains("ref=e1") && tree1.contains("textbox \"Search\"")
            } else {
                tree1.is_empty()
            },
        json!({"refs": snapshot.get("refs"), "tree": tree1, "observation": snapshot.get("observation")}),
    );

    let selector_snapshot = ok_call(
        &mut host,
        "snapshot-selector",
        "host/browser.snapshot",
        json!({"grantId": "grant-1", "tabId": tab_id, "selector": "#btn"}),
    )?;
    record(
        &mut checks,
        "snapshot-selector",
        if synthetic {
            selector_snapshot.get("refs").and_then(Value::as_u64) == Some(1)
                && selector_snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("Click me") && !tree.contains("heading"))
        } else {
            selector_snapshot.get("refs").and_then(Value::as_u64) == Some(0)
                && selector_snapshot.get("tree").and_then(Value::as_str) == Some("")
        },
        selector_snapshot.clone(),
    );
    let snapshot = ok_call(
        &mut host,
        "snapshot-2",
        "host/browser.snapshot",
        json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}),
    )?;
    let token2 = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
    record(&mut checks, "snapshot-rotates-token", !token2.is_empty() && token2 != token1, json!({"first": token1, "second": token2}));
    let (code, message) = err_call(
        &mut host,
        "host/browser.act",
        json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token1, "action": "click", "ref": "e1"}),
    );
    record(&mut checks, "old-token-stale", code == -32010, json!({"code": code, "message": message}));

    if synthetic {
        let act = ok_call(
            &mut host,
            "act-click",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token2, "operationId": "op-click", "action": "click", "ref": "e1"}),
        )?;
        let token3 = act.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        record(
            &mut checks,
            "act-click",
            act.get("executed").and_then(Value::as_bool) == Some(true) && !token3.is_empty() && token3 != token2,
            act.clone(),
        );
        let snapshot = ok_call(&mut host, "snapshot-click", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-click",
            snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("[pressed]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| {
                    value.get("clicks").and_then(Value::as_u64) == Some(1)
                        && value.get("buttonHighlighted").and_then(Value::as_bool) == Some(true)
                }),
            json!({"tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let act = ok_call(
            &mut host,
            "act-type",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-type", "action": "type", "ref": "e2", "text": "hello", "submit": true}),
        )?;
        record(&mut checks, "act-type", act.get("executed").and_then(Value::as_bool) == Some(true), act.clone());
        let snapshot = ok_call(&mut host, "snapshot-type", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-type",
            snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("[value=\"hello\"]") && tree.contains("[submitted]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| {
                    value.get("text").and_then(Value::as_str) == Some("hello")
                        && value.get("submitted").and_then(Value::as_bool) == Some(true)
                }),
            json!({"tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let act = ok_call(
            &mut host,
            "act-select",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-select", "action": "select", "ref": "e3", "options": ["Beta"]}),
        )?;
        record(&mut checks, "act-select", act.get("executed").and_then(Value::as_bool) == Some(true), act.clone());
        let snapshot = ok_call(&mut host, "snapshot-select", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-select",
            snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("[value=\"Beta\"]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| value.get("selectedOption").and_then(Value::as_str) == Some("Beta")),
            json!({"tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let upload_path = work_dir.join("upload.txt");
        fs::write(&upload_path, b"wp11 upload fixture\n").map_err(|error| error.to_string())?;
        let act = ok_call(
            &mut host,
            "act-upload",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-upload", "action": "upload", "ref": "e4", "files": [upload_path.to_string_lossy()]}),
        )?;
        record(&mut checks, "act-upload", act.get("executed").and_then(Value::as_bool) == Some(true), act.clone());
        let snapshot = ok_call(&mut host, "snapshot-upload", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-upload",
            snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("[files=1]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| {
                    value.pointer("/uploadedFiles/0").and_then(Value::as_str) == Some(upload_path.to_string_lossy().as_ref())
                }),
            json!({"tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let bad = ok_call(
            &mut host,
            "act-upload-relative",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-upload-bad", "action": "upload", "ref": "e4", "files": ["relative.txt"]}),
        )?;
        record(
            &mut checks,
            "act-upload-validates-paths",
            bad.get("executed").and_then(Value::as_bool) == Some(false)
                && bad.get("reason").and_then(Value::as_str).is_some_and(|reason| reason.contains("absolute")),
            bad.clone(),
        );
        let act = ok_call(
            &mut host,
            "act-press-escape",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-escape", "action": "press", "keys": "Escape"}),
        )?;
        record(&mut checks, "act-press-escape", act.get("executed").and_then(Value::as_bool) == Some(true), act.clone());
        let snapshot = ok_call(&mut host, "snapshot-escape", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-escape",
            snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("[value=\"\"]") && !tree.contains("[submitted]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| {
                    value.get("text").and_then(Value::as_str) == Some("")
                        && value.get("submitted").and_then(Value::as_bool) == Some(false)
                }),
            json!({"tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let act = ok_call(
            &mut host,
            "act-scroll",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-scroll", "action": "scroll", "deltaX": 0, "deltaY": 100}),
        )?;
        record(&mut checks, "act-scroll", act.get("executed").and_then(Value::as_bool) == Some(true), act.clone());
        let snapshot = ok_call(&mut host, "snapshot-scroll", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-scroll",
            pane.snapshot(&tab_id).is_ok_and(|value| value.get("scrollY").and_then(Value::as_i64) == Some(100)),
            json!({"engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let unknown_action = ok_call(
            &mut host,
            "act-unknown",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-unknown", "action": "fly", "ref": "e1"}),
        )?;
        record(
            &mut checks,
            "act-unknown-not-executed",
            unknown_action.get("executed").and_then(Value::as_bool) == Some(false)
                && unknown_action.get("reason").and_then(Value::as_str).is_some_and(|reason| reason.contains("unsupported action")),
            unknown_action.clone(),
        );
        let act = ok_call(
            &mut host,
            "act-download",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-download", "action": "click", "ref": "e5"}),
        )?;
        record(&mut checks, "act-download", act.get("executed").and_then(Value::as_bool) == Some(true), act.clone());
        let downloads = ok_call(
            &mut host,
            "downloads",
            "host/browser.downloads",
            json!({"grantId": "grant-1", "tabId": tab_id, "waitForMs": 1000}),
        )?;
        let download = downloads.pointer("/downloads/0").cloned().unwrap_or(Value::Null);
        let download_path = download.get("path").and_then(Value::as_str).unwrap_or_default().to_string();
        let download_bytes = download.get("bytes").and_then(Value::as_u64).unwrap_or(0);
        let download_content = fs::read_to_string(&download_path).unwrap_or_default();
        record(
            &mut checks,
            "downloads-completed",
            download.get("state").and_then(Value::as_str) == Some("completed")
                && download.get("id").and_then(Value::as_str) == Some("dl-1")
                && download_bytes > 0
                && !download_path.is_empty()
                && download_content == "WP11 browser download 1 from https://deepzora.test/docs\n",
            json!({"downloads": downloads.get("downloads"), "path": download_path, "content": download_content}),
        );
        artifacts.insert("download".to_string(), download.clone());

        let screenshot = ok_call(
            &mut host,
            "screenshot",
            "host/browser.screenshot",
            json!({"grantId": "grant-1", "tabId": tab_id, "ref": "", "fullPage": false, "directory": shots.to_string_lossy()}),
        )?;
        let shot_path = screenshot.get("path").and_then(Value::as_str).unwrap_or_default().to_string();
        let shot_data = fs::read(&shot_path).unwrap_or_default();
        let shot_size = png_size(&shot_data);
        record(
            &mut checks,
            "screenshot-viewport",
            screenshot.get("mime").and_then(Value::as_str) == Some("image/png")
                && screenshot.get("width").and_then(Value::as_u64) == Some(480)
                && screenshot.get("height").and_then(Value::as_u64) == Some(320)
                && screenshot.get("observationToken").and_then(Value::as_str).is_some_and(|value| !value.is_empty())
                && screenshot.get("cssWidth").and_then(Value::as_u64) == Some(480)
                && screenshot.get("cssHeight").and_then(Value::as_u64) == Some(320)
                && shot_size == Some((480, 320))
                && shot_data.len() > 100,
            json!({"screenshot": screenshot, "pngSize": shot_size, "bytes": shot_data.len()}),
        );
        artifacts.insert("screenshotViewport".to_string(), screenshot.clone());

        let snapshot = ok_call(&mut host, "snapshot-before-ref-shot", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        let ref_shot = ok_call(
            &mut host,
            "screenshot-ref",
            "host/browser.screenshot",
            json!({"grantId": "grant-1", "tabId": tab_id, "ref": "e1", "fullPage": false, "directory": shots.to_string_lossy()}),
        )?;
        let ref_path = ref_shot.get("path").and_then(Value::as_str).unwrap_or_default().to_string();
        let ref_data = fs::read(&ref_path).unwrap_or_default();
        let ref_size = png_size(&ref_data);
        record(
            &mut checks,
            "screenshot-element",
            ref_shot.get("width").and_then(Value::as_u64) == Some(176)
                && ref_shot.get("height").and_then(Value::as_u64) == Some(44)
                && ref_shot.get("observationToken").is_none()
                && ref_size == Some((176, 44)),
            json!({"screenshot": ref_shot, "pngSize": ref_size, "token": snapshot.get("documentToken")}),
        );
        artifacts.insert("screenshotElement".to_string(), ref_shot.clone());

        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let capabilities = ok_call(&mut host, "capabilities", "host/browser.capabilities", json!({"grantId": "grant-1"}))?;
        record(
            &mut checks,
            "capabilities",
            capabilities.pointer("/capabilities/query").and_then(Value::as_bool) == Some(true)
                && capabilities.pointer("/capabilities/wait").and_then(Value::as_bool) == Some(true)
                && capabilities.pointer("/capabilities/viewport").and_then(Value::as_bool) == Some(true)
                && capabilities.pointer("/capabilities/pointer").and_then(Value::as_bool) == Some(true)
                && capabilities.pointer("/capabilities/diagnostics").and_then(Value::as_bool) == Some(false)
                && capabilities.pointer("/capabilities/record").and_then(Value::as_bool) == Some(false),
            capabilities.clone(),
        );
        let query = ok_call(
            &mut host,
            "query-buttons",
            "host/browser.query",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "role": "button"}),
        )?;
        record(
            &mut checks,
            "query-ambiguous-buttons",
            query.get("count").and_then(Value::as_u64) == Some(2)
                && query.get("ambiguous").and_then(Value::as_bool) == Some(true)
                && query.get("refs") == Some(&json!(["e1", "e4"])),
            query.clone(),
        );
        let query = ok_call(
            &mut host,
            "query-textbox",
            "host/browser.query",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "role": "textbox", "name": "Search"}),
        )?;
        record(
            &mut checks,
            "query-single-textbox",
            query.get("count").and_then(Value::as_u64) == Some(1)
                && query.get("ambiguous").and_then(Value::as_bool) == Some(false)
                && query.get("refs") == Some(&json!(["e2"])),
            query.clone(),
        );
        let (code, message) = err_call(
            &mut host,
            "host/browser.query",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token1, "role": "button"}),
        );
        record(&mut checks, "query-stale-token", code == -32010, json!({"code": code, "message": message}));
        let wait = ok_call(
            &mut host,
            "wait-link",
            "host/browser.wait",
            json!({"grantId": "grant-1", "tabId": tab_id, "role": "link", "timeoutMs": 500}),
        )?;
        record(
            &mut checks,
            "wait-found",
            wait.get("ready").and_then(Value::as_bool) == Some(true) && wait.get("count").and_then(Value::as_u64) == Some(1),
            wait.clone(),
        );
        let (code, message) = err_call(
            &mut host,
            "host/browser.wait",
            json!({"grantId": "grant-1", "tabId": tab_id, "role": "slider", "timeoutMs": 100}),
        );
        record(
            &mut checks,
            "wait-timeout",
            code == -32013 && message.contains("page_not_ready"),
            json!({"code": code, "message": message}),
        );
        let wait = ok_call(
            &mut host,
            "wait-url",
            "host/browser.wait",
            json!({"grantId": "grant-1", "tabId": tab_id, "url": "https://deepzora.test/docs", "timeoutMs": 500}),
        )?;
        record(&mut checks, "wait-url", wait.get("ready").and_then(Value::as_bool) == Some(true), wait.clone());

        let viewport = ok_call(&mut host, "viewport-get", "host/browser.viewport", json!({"grantId": "grant-1", "tabId": tab_id, "action": "get"}))?;
        record(
            &mut checks,
            "viewport-get",
            viewport.pointer("/viewport/width").and_then(Value::as_u64) == Some(480)
                && viewport.pointer("/viewport/height").and_then(Value::as_u64) == Some(320)
                && viewport.get("revision").and_then(Value::as_u64) == Some(0),
            viewport.clone(),
        );
        let viewport = ok_call(
            &mut host,
            "viewport-set",
            "host/browser.viewport",
            json!({"grantId": "grant-1", "tabId": tab_id, "action": "set", "width": 640, "height": 400}),
        )?;
        record(
            &mut checks,
            "viewport-set",
            viewport.pointer("/viewport/width").and_then(Value::as_u64) == Some(640)
                && viewport.get("revision").and_then(Value::as_u64) == Some(1),
            viewport.clone(),
        );
        let snapshot_resized = ok_call(&mut host, "snapshot-resized", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-resized",
            snapshot_resized.pointer("/observation/cssWidth").and_then(Value::as_u64) == Some(640)
                && snapshot_resized.pointer("/observation/cssHeight").and_then(Value::as_u64) == Some(400)
                && snapshot_resized.pointer("/observation/viewportRevision").and_then(Value::as_u64) == Some(1),
            json!({"observation": snapshot_resized.get("observation")}),
        );
        let resized_shot = ok_call(
            &mut host,
            "screenshot-resized",
            "host/browser.screenshot",
            json!({"grantId": "grant-1", "tabId": tab_id, "ref": "", "fullPage": false, "directory": shots.to_string_lossy()}),
        )?;
        let resized_data = fs::read(resized_shot.get("path").and_then(Value::as_str).unwrap_or_default()).unwrap_or_default();
        let obs_token = resized_shot.get("observationToken").and_then(Value::as_str).unwrap_or_default().to_string();
        record(
            &mut checks,
            "screenshot-after-resize",
            resized_shot.get("width").and_then(Value::as_u64) == Some(640)
                && resized_shot.get("height").and_then(Value::as_u64) == Some(400)
                && png_size(&resized_data) == Some((640, 400)),
            json!({"screenshot": resized_shot, "pngSize": png_size(&resized_data)}),
        );
        let viewport = ok_call(&mut host, "viewport-reset", "host/browser.viewport", json!({"grantId": "grant-1", "tabId": tab_id, "action": "reset"}))?;
        record(
            &mut checks,
            "viewport-reset",
            viewport.get("viewport").is_some_and(Value::is_null) && viewport.get("revision").and_then(Value::as_u64) == Some(2),
            viewport.clone(),
        );
        let snapshot_reset = ok_call(&mut host, "snapshot-reset", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-after-reset",
            snapshot_reset.pointer("/observation/cssWidth").and_then(Value::as_u64) == Some(480)
                && snapshot_reset.pointer("/observation/cssHeight").and_then(Value::as_u64) == Some(320)
                && snapshot_reset.pointer("/observation/viewportRevision").and_then(Value::as_u64) == Some(2),
            json!({"observation": snapshot_reset.get("observation")}),
        );
        let token = snapshot_reset.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let (code, message) = err_call(
            &mut host,
            "host/browser.pointer",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "action": "click", "observationToken": obs_token, "x": 100, "y": 130}),
        );
        record(&mut checks, "pointer-stale-observation", code == -32010, json!({"code": code, "message": message}));
        let pointer = ok_call(
            &mut host,
            "pointer-ref",
            "host/browser.pointer",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-pointer-ref", "action": "click", "ref": "e1"}),
        )?;
        let snapshot = ok_call(&mut host, "snapshot-pointer", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "pointer-ref-click",
            pointer.get("executed").and_then(Value::as_bool) == Some(true)
                && snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| !tree.contains("[pressed]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| {
                    value.get("clicks").and_then(Value::as_u64) == Some(2)
                        && value.get("buttonHighlighted").and_then(Value::as_bool) == Some(false)
                }),
            json!({"pointer": pointer, "tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let shot = ok_call(
            &mut host,
            "screenshot-coords",
            "host/browser.screenshot",
            json!({"grantId": "grant-1", "tabId": tab_id, "ref": "", "fullPage": false, "directory": shots.to_string_lossy()}),
        )?;
        let obs_token = shot.get("observationToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let pointer = ok_call(
            &mut host,
            "pointer-coords",
            "host/browser.pointer",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-pointer-coords", "action": "click", "observationToken": obs_token, "x": 100, "y": 34}),
        )?;
        let token = pointer.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let snapshot = ok_call(&mut host, "snapshot-pointer-coords", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "pointer-coordinate-click",
            pointer.get("executed").and_then(Value::as_bool) == Some(true)
                && snapshot.get("tree").and_then(Value::as_str).is_some_and(|tree| tree.contains("[pressed]"))
                && pane.snapshot(&tab_id).is_ok_and(|value| {
                    value.get("clicks").and_then(Value::as_u64) == Some(3)
                        && value.get("buttonHighlighted").and_then(Value::as_bool) == Some(true)
                }),
            json!({"pointer": pointer, "tree": snapshot.get("tree"), "engine": pane.snapshot(&tab_id).ok()}),
        );
        let (code, message) = err_call(
            &mut host,
            "host/browser.pointer",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "action": "click"}),
        );
        record(&mut checks, "pointer-without-observation", code == -32010, json!({"code": code, "message": message}));

        let token = snapshot.get("documentToken").and_then(Value::as_str).unwrap_or_default().to_string();
        let nav = ok_call(
            &mut host,
            "navigate-url",
            "host/browser.tabs.navigate",
            json!({"grantId": "grant-1", "tabId": tab_id, "action": "url", "url": "https://deepzora.test/second", "operationId": "op-nav"}),
        )?;
        record(
            &mut checks,
            "navigate-url",
            nav.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second") && nav.get("id").and_then(Value::as_str) == Some(tab_id.as_str()),
            nav.clone(),
        );
        let (code, message) = err_call(
            &mut host,
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token, "operationId": "op-stale-after-nav", "action": "click", "ref": "e1"}),
        );
        record(&mut checks, "navigation-invalidates-token", code == -32010, json!({"code": code, "message": message}));
        let back = ok_call(&mut host, "navigate-back", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "back", "operationId": "op-back"}))?;
        let forward = ok_call(&mut host, "navigate-forward", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "forward", "operationId": "op-forward"}))?;
        let reload = ok_call(&mut host, "navigate-reload", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "reload", "operationId": "op-reload"}))?;
        record(
            &mut checks,
            "navigate-history",
            back.get("url").and_then(Value::as_str) == Some("https://deepzora.test/docs")
                && forward.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second")
                && reload.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second"),
            json!({"back": back.get("url"), "forward": forward.get("url"), "reload": reload.get("url")}),
        );
        let (code, message) = err_call(
            &mut host,
            "host/browser.tabs.navigate",
            json!({"grantId": "grant-1", "tabId": tab_id, "action": "jump", "operationId": "op-jump"}),
        );
        record(&mut checks, "navigate-invalid-action", code == -32602, json!({"code": code, "message": message}));
        let snapshot = ok_call(&mut host, "snapshot-second", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-second-page",
            snapshot.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second"),
            json!({"url": snapshot.get("url"), "title": snapshot.get("title")}),
        );
    } else {
        let act = ok_call(
            &mut host,
            "act-cef-not-executed",
            "host/browser.act",
            json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token2, "operationId": "op-cef-click", "action": "click", "ref": "e1"}),
        )?;
        record(
            &mut checks,
            "cef-act-not-executed",
            act.get("executed").and_then(Value::as_bool) == Some(false)
                && act.get("reason").and_then(Value::as_str).is_some_and(|reason| reason.contains("CEF prototype backend")),
            act.clone(),
        );
        let capabilities = ok_call(&mut host, "capabilities", "host/browser.capabilities", json!({"grantId": "grant-1"}))?;
        record(
            &mut checks,
            "cef-capabilities",
            capabilities.pointer("/capabilities/query").and_then(Value::as_bool) == Some(false)
                && capabilities.pointer("/capabilities/wait").and_then(Value::as_bool) == Some(false)
                && capabilities.pointer("/capabilities/viewport").and_then(Value::as_bool) == Some(true)
                && capabilities.pointer("/capabilities/pointer").and_then(Value::as_bool) == Some(false),
            capabilities.clone(),
        );
        let (code, message) = err_call(&mut host, "host/browser.query", json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token2}));
        record(&mut checks, "cef-query-unsupported", code == -32013 && message.contains("capability_unsupported"), json!({"code": code, "message": message}));
        let (code, message) = err_call(&mut host, "host/browser.wait", json!({"grantId": "grant-1", "tabId": tab_id, "role": "button"}));
        record(&mut checks, "cef-wait-unsupported", code == -32013 && message.contains("capability_unsupported"), json!({"code": code, "message": message}));
        let (code, message) = err_call(&mut host, "host/browser.pointer", json!({"grantId": "grant-1", "tabId": tab_id, "documentToken": token2, "action": "click", "ref": "e1"}));
        record(&mut checks, "cef-pointer-unsupported", code == -32013 && message.contains("capability_unsupported"), json!({"code": code, "message": message}));
        let downloads = ok_call(&mut host, "downloads", "host/browser.downloads", json!({"grantId": "grant-1", "tabId": tab_id, "waitForMs": 0}))?;
        record(&mut checks, "cef-downloads-empty", downloads.get("downloads") == Some(&json!([])), downloads.clone());

        let screenshot = ok_call(
            &mut host,
            "screenshot",
            "host/browser.screenshot",
            json!({"grantId": "grant-1", "tabId": tab_id, "ref": "", "fullPage": false, "directory": shots.to_string_lossy()}),
        )?;
        let shot_path = screenshot.get("path").and_then(Value::as_str).unwrap_or_default().to_string();
        let shot_data = fs::read(&shot_path).unwrap_or_default();
        let shot_size = png_size(&shot_data);
        record(
            &mut checks,
            "screenshot-viewport",
            screenshot.get("mime").and_then(Value::as_str) == Some("image/png")
                && screenshot.get("width").and_then(Value::as_u64) == Some(480)
                && screenshot.get("height").and_then(Value::as_u64) == Some(320)
                && screenshot.get("observationToken").and_then(Value::as_str).is_some_and(|value| !value.is_empty())
                && shot_size == Some((480, 320))
                && shot_data.len() > 100,
            json!({"screenshot": screenshot, "pngSize": shot_size, "bytes": shot_data.len()}),
        );
        artifacts.insert("screenshotViewport".to_string(), screenshot.clone());
        let (code, message) = err_call(
            &mut host,
            "host/browser.screenshot",
            json!({"grantId": "grant-1", "tabId": tab_id, "ref": "e1", "fullPage": false, "directory": shots.to_string_lossy()}),
        );
        record(&mut checks, "cef-element-screenshot-stale", code == -32010, json!({"code": code, "message": message}));

        let viewport = ok_call(&mut host, "viewport-set", "host/browser.viewport", json!({"grantId": "grant-1", "tabId": tab_id, "action": "set", "width": 640, "height": 400}))?;
        record(
            &mut checks,
            "viewport-set",
            viewport.pointer("/viewport/width").and_then(Value::as_u64) == Some(640) && viewport.get("revision").and_then(Value::as_u64) == Some(1),
            viewport.clone(),
        );
        let snapshot_resized = ok_call(&mut host, "snapshot-resized", "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id, "selector": ""}))?;
        record(
            &mut checks,
            "snapshot-resized",
            snapshot_resized.pointer("/observation/cssWidth").and_then(Value::as_u64) == Some(640)
                && snapshot_resized.pointer("/observation/cssHeight").and_then(Value::as_u64) == Some(400),
            json!({"observation": snapshot_resized.get("observation")}),
        );
        let viewport = ok_call(&mut host, "viewport-reset", "host/browser.viewport", json!({"grantId": "grant-1", "tabId": tab_id, "action": "reset"}))?;
        record(
            &mut checks,
            "viewport-reset",
            viewport.get("viewport").is_some_and(Value::is_null) && viewport.get("revision").and_then(Value::as_u64) == Some(2),
            viewport.clone(),
        );
        let nav = ok_call(&mut host, "navigate-url", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "url", "url": "https://deepzora.test/second", "operationId": "op-nav"}))?;
        let back = ok_call(&mut host, "navigate-back", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "back", "operationId": "op-back"}))?;
        let forward = ok_call(&mut host, "navigate-forward", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "forward", "operationId": "op-forward"}))?;
        let reload = ok_call(&mut host, "navigate-reload", "host/browser.tabs.navigate", json!({"grantId": "grant-1", "tabId": tab_id, "action": "reload", "operationId": "op-reload"}))?;
        record(
            &mut checks,
            "navigate-history",
            nav.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second")
                && back.get("url").and_then(Value::as_str) == Some("https://deepzora.test/docs")
                && forward.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second")
                && reload.get("url").and_then(Value::as_str) == Some("https://deepzora.test/second"),
            json!({"nav": nav.get("url"), "back": back.get("url"), "forward": forward.get("url"), "reload": reload.get("url")}),
        );
        let _ = ok_call(&mut host, "grant-single-tab-block", "host/browser.grant", json!({"grantId": "grant-3", "tabId": "task-2", "sessionId": "session-3"}))?;
        let (code, message) = err_call(&mut host, "host/browser.tabs.open", json!({"grantId": "grant-3", "url": "https://deepzora.test/third"}));
        record(
            &mut checks,
            "cef-single-tab-limit",
            code == -32013 && message.contains("one browser tab"),
            json!({"code": code, "message": message}),
        );
    }

    let export = ok_call(&mut host, "export-diagnostics", "host/browser.exportDiagnostics", json!({"scope": scope}))?;
    let traces = export.get("traces").and_then(Value::as_array).cloned().unwrap_or_default();
    record(
        &mut checks,
        "export-diagnostics",
        export.get("available").and_then(Value::as_bool) == Some(true)
            && export.get("scope").and_then(Value::as_str) == Some(scope.as_str())
            && traces.iter().any(|entry| entry.get("method").and_then(Value::as_str) == Some("host/browser.snapshot"))
            && !export.to_string().contains("deepzora.test/docs"),
        json!({"scope": export.get("scope"), "available": export.get("available"), "entries": traces.len()}),
    );
    let preview = ok_call(
        &mut host,
        "preview-remember",
        "host/browser.preview.remember",
        json!({"grantId": "grant-1", "tabId": tab_id, "source": "workspace", "path": "docs/report.html", "toolCallId": "call-1"}),
    )?;
    record(&mut checks, "preview-remember", preview == json!({}), preview.clone());
    let (code, message) = err_call(&mut host, "host/browser.diagnostics", json!({"grantId": "grant-1", "tabId": tab_id}));
    record(&mut checks, "diagnostics-unsupported", code == -32013 && message.contains("capability_unsupported"), json!({"code": code, "message": message}));
    let (code, message) = err_call(&mut host, "host/browser.record", json!({"grantId": "grant-1", "tabId": tab_id, "action": "start"}));
    record(&mut checks, "record-unsupported", code == -32013 && message.contains("capability_unsupported"), json!({"code": code, "message": message}));

    let _ = ok_call(&mut host, "revoke-grant-1", "host/browser.revoke", json!({"grantId": "grant-1"}))?;
    let (code, message) = err_call(&mut host, "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id}));
    record(&mut checks, "revoked-grant-rejected", code == -32012, json!({"code": code, "message": message}));
    let _ = ok_call(&mut host, "regrant", "host/browser.grant", json!({"grantId": "grant-1", "tabId": "task-1", "sessionId": "session-1"}))?;
    let list = ok_call(&mut host, "tabs-list-regrant", "host/browser.tabs.list", json!({"grantId": "grant-1"}))?;
    record(
        &mut checks,
        "tabs-survive-regrant",
        list.pointer("/tabs/0/id").and_then(Value::as_str) == Some(tab_id.as_str()),
        list.clone(),
    );
    let close = ok_call(&mut host, "tabs-close", "host/browser.tabs.close", json!({"grantId": "grant-1", "tabId": tab_id}))?;
    let list = ok_call(&mut host, "tabs-list-closed", "host/browser.tabs.list", json!({"grantId": "grant-1"}))?;
    record(
        &mut checks,
        "tabs-close",
        close == json!({}) && list.get("tabs") == Some(&json!([])),
        json!({"close": close, "list": list}),
    );
    let (code, message) = err_call(&mut host, "host/browser.snapshot", json!({"grantId": "grant-1", "tabId": tab_id}));
    record(&mut checks, "closed-tab-rejected", code == -32012, json!({"code": code, "message": message}));

    let report = host.shutdown().map_err(|error| error.to_string())?;
    record(
        &mut checks,
        "shutdown-clean",
        report.completed
            && report.exit_code == Some(0)
            && !report.killed
            && !report.stderr.to_lowercase().contains("panic"),
        shutdown_json(&report),
    );
    let pane_status = status_json(&pane.status());
    let ok = checks.iter().all(|(_, ok, _)| *ok);
    let check_map: serde_json::Map<String, Value> = checks
        .iter()
        .map(|(name, ok, detail)| (name.clone(), json!({"ok": ok, "detail": detail})))
        .collect();
    let failed: Vec<String> = checks.iter().filter(|(_, ok, _)| !ok).map(|(name, _, _)| name.clone()).collect();
    let _ = work_dir;
    Ok(json!({
        "ok": ok,
        "mode": "self-test",
        "clientPid": std::process::id(),
        "backend": info.backend,
        "protocolVersion": info.protocol_version,
        "enginePid": info.pid,
        "capabilities": info.capabilities,
        "checks": check_map,
        "failed": failed,
        "artifacts": artifacts,
        "surface": pane_status,
        "shutdown": shutdown_json(&report),
    }))
}

fn run_bridge(
    host_binary: &str,
    home: &str,
    workspace: &str,
    engine: &Path,
    socket: &Path,
    prompt: &str,
    reply: &str,
) -> Result<Value, String> {
    let pane = Arc::new(BrowserPane::launch(engine, socket).map_err(|error| error.to_string())?);
    let info = pane.engine_info().clone();
    let work_dir = socket
        .parent()
        .unwrap_or_else(|| Path::new("/tmp"))
        .join(format!("browser-host-bridge-{}", std::process::id()));
    let scratch_root = work_dir.join("scratch");
    fs::create_dir_all(&scratch_root).map_err(|error| format!("create scratch root: {error}"))?;
    let (mut host, accepted) = NativeHost::start(host_binary, home)?;
    let browser_calls: Arc<Mutex<Vec<Value>>> = Arc::new(Mutex::new(Vec::new()));
    let browser_log = Arc::clone(&browser_calls);
    let mut browser = BrowserHost::new(Arc::clone(&pane)).with_scratch_root(scratch_root);
    host.set_host_calls(move |method, params| {
        if is_browser_host_method(method) {
            let started = Instant::now();
            let outcome = browser.dispatch(method, params);
            if let Ok(mut log) = browser_log.lock() {
                let (ok, code, message) = match &outcome {
                    Ok(_) => (true, Value::Null, String::new()),
                    Err(error) => (false, json!(error.code), error.message.clone()),
                };
                log.push(json!({
                    "method": method,
                    "ok": ok,
                    "code": code,
                    "message": message,
                    "elapsedMs": started.elapsed().as_millis() as u64,
                }));
            }
            outcome
        } else {
            dispatch_host_call(method, params)
        }
    });

    let version = host.call_desktop("bh-1", "Version", json!([]))?;
    host.send("bh-2", "desktop/start", json!({}))?;
    let _ = host.wait("bh-2")?;
    host.send("bh-3", "desktop/domReady", json!({}))?;
    let _ = host.wait("bh-3")?;
    let _ = host.call_desktop("bh-4", "SetDesktopLanguage", json!(["en"]))?;
    let modules = host.call_desktop("bh-4m", "Modules", json!([]))?;
    let operation_id = "wp11-browser-host-bridge";
    host.call_desktop(
        "bh-5",
        "BeginManualSessionCreation",
        json!([{
            "operationId": operation_id,
            "scope": "project",
            "workspaceRoot": workspace,
        }]),
    )?;
    let mut poll = 0usize;
    let creation = loop {
        poll += 1;
        let value = host.call_desktop(
            &format!("bh-create-{poll}"),
            "GetManualSessionCreation",
            json!([operation_id]),
        )?;
        let phase = value.get("phase").and_then(Value::as_str).unwrap_or_default();
        if phase == "failed" {
            return Err(format!(
                "manual session creation failed: {}",
                value.get("error").and_then(Value::as_str).unwrap_or("")
            ));
        }
        if phase == "ready" {
            break value;
        }
        if poll > 600 {
            return Err(format!("manual session creation timed out: {value}"));
        }
        thread::sleep(Duration::from_millis(50));
    };
    let session_id = creation
        .pointer("/ref/sessionId")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    if session_id.is_empty() {
        return Err(format!("manual session creation missing sessionId: {creation}"));
    }
    let tabs = host.call_desktop("bh-6", "ListTabs", json!([]))?;
    let tab_id = tabs
        .as_array()
        .into_iter()
        .flatten()
        .find(|tab| tab.get("sessionId").and_then(Value::as_str) == Some(session_id.as_str()))
        .or_else(|| tabs.as_array().and_then(|items| items.first()))
        .and_then(|tab| tab.get("id").and_then(Value::as_str))
        .unwrap_or_default()
        .to_string();
    if tab_id.is_empty() {
        return Err(format!("no desktop tab for session {session_id}: {tabs}"));
    }
    let _ = host.call_desktop("bh-7", "SetActiveTab", json!([tab_id]))?;
    let approval = host.call_desktop(
        "bh-8",
        "SetToolApprovalModeForTab",
        json!([tab_id, "danger-full-access"]),
    );
    host.call_desktop(
        "bh-9",
        "SubmitToTabWithID",
        json!([tab_id, prompt, "wp11-browser-host-turn"]),
    )?;

    let started = Instant::now();
    let deadline = started + Duration::from_secs(180);
    let mut prompt_records = Vec::new();
    let mut running_seen = false;
    let mut reply_seen: bool;
    let mut final_tabs: Value;
    let mut history_bytes: usize;
    let mut turn_loop = 0usize;
    let mut idle_not_running = 0usize;
    loop {
        turn_loop += 1;
        let prompts = host
            .call_desktop(
                &format!("bh-prompts-{turn_loop}"),
                "PendingPromptIdentitiesForTab",
                json!([tab_id]),
            )
            .unwrap_or_else(|_| json!([]));
        for identity in prompts.as_array().cloned().unwrap_or_default() {
            let prompt_id = identity.get("promptId").and_then(Value::as_str).unwrap_or_default();
            let turn_id = identity.get("turnId").and_then(Value::as_str).unwrap_or_default();
            let runtime_epoch = identity.get("runtimeEpoch").and_then(Value::as_str).unwrap_or_default();
            let kind = identity.get("kind").and_then(Value::as_str).unwrap_or_default();
            if prompt_id.is_empty() || turn_id.is_empty() {
                continue;
            }
            let answer = json!({"allow": true, "session": false, "persist": false});
            let _ = host.call_desktop(
                &format!("bh-resolve-{turn_loop}"),
                "ResolvePromptForTab",
                json!([tab_id, prompt_id, turn_id, runtime_epoch, kind, answer]),
            )?;
            prompt_records.push(json!({
                "promptId": prompt_id,
                "turnId": turn_id,
                "runtimeEpoch": runtime_epoch,
                "kind": kind,
                "answer": answer,
            }));
        }
        let tabs_value = host.call_desktop(&format!("bh-tabs-{turn_loop}"), "ListTabs", json!([]))?;
        let running = tabs_value
            .as_array()
            .into_iter()
            .flatten()
            .find(|tab| tab.get("id").and_then(Value::as_str) == Some(tab_id.as_str()))
            .and_then(|tab| tab.get("running").and_then(Value::as_bool))
            .unwrap_or(false);
        if running {
            running_seen = true;
        }
        let history = host.call_desktop(
            &format!("bh-history-{turn_loop}"),
            "ReadSessionHistory",
            json!([{"hostId": "local", "sessionId": session_id}, "", 32]),
        )?;
        let history_text = serde_json::to_string(&history).unwrap_or_default();
        history_bytes = history_text.len();
        reply_seen = history_text.contains(reply);
        final_tabs = tabs_value;
        if reply_seen && !running {
            break;
        }
        if !running && (running_seen || started.elapsed() > Duration::from_secs(5)) {
            idle_not_running += 1;
            if idle_not_running >= 10 {
                let snippet: String = history_text.chars().take(400).collect();
                return Err(format!(
                    "turn ended without expected reply: reply_seen={reply_seen} history_bytes={history_bytes} history_head={snippet}"
                ));
            }
        } else {
            idle_not_running = 0;
        }
        if Instant::now() >= deadline {
            let snippet: String = history_text.chars().take(400).collect();
            return Err(format!(
                "turn timed out: reply_seen={reply_seen} running={running} history_bytes={history_bytes} history_head={snippet}"
            ));
        }
        thread::sleep(Duration::from_millis(100));
    }

    let event_counts: BTreeMap<String, usize> = host
        .session()
        .events()
        .iter()
        .fold(BTreeMap::new(), |mut counts, event| {
            *counts.entry(event.name.clone()).or_insert(0) += 1;
            counts
        });
    let reverse_json: Vec<Value> = host
        .reverse_calls()
        .iter()
        .map(|call| {
            json!({
                "method": call.method,
                "ok": call.ok,
                "response": call.response,
                "code": call.code,
                "message": call.message,
            })
        })
        .collect();
    let browser_log_snapshot = browser_calls.lock().map(|log| log.clone()).unwrap_or_default();
    let browser_call_counts: BTreeMap<String, usize> =
        browser_log_snapshot
            .iter()
            .fold(BTreeMap::new(), |mut counts, call| {
                if let Some(method) = call.get("method").and_then(Value::as_str) {
                    *counts.entry(method.to_string()).or_insert(0) += 1;
                }
                counts
            });
    let (shutdown_result, host_exit, host_stderr) = host.shutdown("bh-shutdown")?;
    let status = status_json(&pane.status());
    let ok = reply_seen
        && !host_stderr.to_lowercase().contains("panic")
        && browser_log_snapshot.iter().all(|call| call.get("ok").and_then(Value::as_bool) == Some(true));
    Ok(json!({
        "ok": ok,
        "mode": "bridge",
        "clientPid": std::process::id(),
        "engine": {
            "protocolVersion": info.protocol_version,
            "engine": info.engine,
            "backend": info.backend,
            "pid": info.pid,
            "socket": info.socket,
            "capabilities": info.capabilities,
        },
        "hello": {
            "protocolVersion": accepted.protocol_version,
            "contractDigest": accepted.contract_digest,
            "runtimeGeneration": accepted.runtime_generation,
        },
        "version": version,
        "modules": modules,
        "sessionId": session_id,
        "tabId": tab_id,
        "approvalMode": match approval {
            Ok(value) => json!({"ok": true, "result": value}),
            Err(error) => json!({"ok": false, "error": error}),
        },
        "turn": {
            "prompt": prompt,
            "reply": reply,
            "replySeen": reply_seen,
            "runningSeen": running_seen,
            "historyBytes": history_bytes,
            "promptsResolved": prompt_records,
            "finalTabs": final_tabs,
        },
        "eventCounts": event_counts,
        "reverseCalls": reverse_json,
        "browserCalls": browser_log_snapshot,
        "browserCallCounts": browser_call_counts,
        "surface": status,
        "hostShutdown": {
            "result": shutdown_result,
            "exitCode": host_exit,
            "stderr": host_stderr,
        },
    }))
}

fn main() -> ExitCode {
    let args: Vec<String> = env::args().skip(1).collect();
    let result: Result<Value, String> = match args.as_slice() {
        [mode, engine, socket] if mode == "--self-test" => run_self_test(Path::new(engine), Path::new(socket)),
        [mode, host, home, workspace, engine, socket, prompt, reply] if mode == "--bridge" => run_bridge(
            host,
            home,
            workspace,
            Path::new(engine),
            Path::new(socket),
            prompt,
            reply,
        ),
        _ => {
            eprintln!("usage: browser_host --self-test <engine-binary> <socket-path> | browser_host --bridge <host-binary> <home> <workspace> <engine-binary> <socket-path> <prompt> <reply>");
            return ExitCode::from(2);
        }
    };
    match result {
        Ok(summary) => {
            println!("{}", serde_json::to_string(&summary).unwrap_or_else(|_| "{}".into()));
            ExitCode::SUCCESS
        }
        Err(error) => {
            eprintln!("browser host failed: {error}");
            println!("{}", json!({"ok": false, "mode": "self-test", "error": error}));
            ExitCode::from(1)
        }
    }
}
