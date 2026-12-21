//! Headless Rune workbench drives the portable docs-organizer extension
//! through a real Go desktop host and sidecar.
//!
//! Usage: workbench_organizer <host-binary> <home> <workspace>
#![forbid(unsafe_code)]

use std::collections::BTreeMap;
use std::env;
use std::fs;
use std::io::{BufRead, BufReader, Read, Write};
use std::path::Path;
use std::process::{Child, ChildStdin, ChildStdout, Command, Stdio};
use std::thread::sleep;
use std::time::{Duration, Instant};

use deepzora_host_client::host_calls::{dispatch_host_call, HostCallError};
use deepzora_host_client::{Frame, HelloParams, HelloResult, HostSession, Inbound, RpcError};
use deepzora_host_contract::EventwireEvent;
use deepzora_workbench_state::WorkbenchState;
use deepzora_workbench_ui::{CrashRecoveryState, ServiceConnection, Surface, UiState, view};
use serde_json::{json, Value};

const FRAME_DT: f64 = 1.0 / 60.0;
const WAIT_TIMEOUT: Duration = Duration::from_secs(60);

struct LiveHost {
    child: Child,
    stdin: ChildStdin,
    reader: BufReader<ChildStdout>,
    session: HostSession,
    reverse_responses: Vec<Value>,
}

fn write_frame(stdin: &mut impl Write, frame: &Frame) -> Result<(), String> {
    let line = serde_json::to_string(frame).map_err(|e| e.to_string())?;
    stdin
        .write_all(line.as_bytes())
        .and_then(|_| stdin.write_all(b"\n"))
        .and_then(|_| stdin.flush())
        .map_err(|e| e.to_string())
}

fn request(id: &str, method: &str, params: Value) -> Frame {
    Frame {
        jsonrpc: "2.0".to_string(),
        id: Some(Value::String(id.to_string())),
        method: Some(method.to_string()),
        params: Some(params),
        result: None,
        error: None,
    }
}

fn response(id: Value, result: Value) -> Frame {
    Frame {
        jsonrpc: "2.0".to_string(),
        id: Some(id),
        method: None,
        params: None,
        result: Some(result),
        error: None,
    }
}

fn error_response(id: Value, error: &HostCallError) -> Frame {
    Frame {
        jsonrpc: "2.0".to_string(),
        id: Some(id),
        method: None,
        params: None,
        result: None,
        error: Some(RpcError {
            code: error.code,
            message: error.message.clone(),
            data: None,
        }),
    }
}

fn wait_response(
    reader: &mut impl BufRead,
    stdin: &mut impl Write,
    session: &mut HostSession,
    reverse_responses: &mut Vec<Value>,
    id: &str,
) -> Result<Value, String> {
    let mut line = String::new();
    loop {
        line.clear();
        let read = reader.read_line(&mut line).map_err(|e| e.to_string())?;
        if read == 0 {
            return Err("host closed stdout before response".to_string());
        }
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let frame: Frame =
            serde_json::from_str(trimmed).map_err(|e| format!("bad frame: {e}: {trimmed}"))?;
        let inbound = session.ingest(frame)?;
        match inbound {
            Some(Inbound::Response {
                id: got,
                result,
                error,
            }) => {
                if got.as_str() == Some(id) {
                    if let Some(err) = error {
                        return Err(format!("rpc error {}: {}", err.code, err.message));
                    }
                    return Ok(result.unwrap_or(Value::Null));
                }
            }
            Some(Inbound::ReverseRequest {
                id: req_id,
                method,
                params,
            }) => match dispatch_host_call(&method, &params) {
                Ok(result) => {
                    reverse_responses.push(json!({
                        "method": method,
                        "ok": true,
                        "response": result,
                    }));
                    write_frame(stdin, &response(req_id, result))?;
                }
                Err(error) => {
                    reverse_responses.push(json!({
                        "method": method,
                        "ok": false,
                        "code": error.code,
                        "message": error.message,
                    }));
                    write_frame(stdin, &error_response(req_id, &error))?;
                }
            },
            _ => {}
        }
    }
}

impl LiveHost {
    fn start(binary: &str, home: &str) -> Result<(Self, HelloResult), String> {
        let mut child = Command::new(binary)
            .arg("--host-rpc")
            .env("DEEPZORA_HOME", home)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| format!("spawn host: {e}"))?;
        let stdin = child.stdin.take().ok_or("missing host stdin")?;
        let stdout = child.stdout.take().ok_or("missing host stdout")?;
        let mut live = Self {
            child,
            stdin,
            reader: BufReader::new(stdout),
            session: HostSession::new(),
            reverse_responses: Vec::new(),
        };
        let params = HelloParams::shell(
            "dev",
            "",
            home,
            env::consts::OS,
            env::consts::ARCH,
            true,
        );
        let hello = live.session.hello_request(&params);
        let hello_id = hello.id.clone().ok_or("hello id missing")?;
        write_frame(&mut live.stdin, &hello)?;
        let hello_name = hello_id
            .as_str()
            .ok_or("hello id is not a string")?
            .to_string();
        let hello_result = wait_response(
            &mut live.reader,
            &mut live.stdin,
            &mut live.session,
            &mut live.reverse_responses,
            &hello_name,
        )?;
        live.session
            .accept_hello(&hello_id, &hello_result)
            .map_err(|e| format!("hello rejected: {e:?}"))?;
        let accepted = live.session.hello().cloned().ok_or("hello result missing")?;
        Ok((live, accepted))
    }

    fn invoke(&mut self, id: &str, method: &str, params: Value) -> Result<Value, String> {
        write_frame(&mut self.stdin, &request(id, method, params))?;
        wait_response(
            &mut self.reader,
            &mut self.stdin,
            &mut self.session,
            &mut self.reverse_responses,
            id,
        )
    }

    fn invoke_desktop(&mut self, id: &str, method: &str, args: Value) -> Result<Value, String> {
        self.invoke(id, "desktop/invoke", json!({"method": method, "args": args}))
    }

    fn shutdown(mut self, id: &str, request_id: &str) -> Result<(Value, Option<i32>, String), String> {
        let result = self.invoke(
            id,
            "desktop/shutdown",
            json!({"requestId": request_id, "reason": "user_quit"}),
        )?;
        drop(self.stdin);
        let status = self.child.wait().map_err(|e| format!("wait host: {e}"))?;
        let mut stderr = String::new();
        if let Some(mut err) = self.child.stderr.take() {
            let _ = err.read_to_string(&mut stderr);
        }
        Ok((result, status.code(), stderr))
    }
}

fn wait_until<T>(
    label: &str,
    mut poll: impl FnMut() -> Result<Option<T>, String>,
) -> Result<T, String> {
    let deadline = Instant::now() + WAIT_TIMEOUT;
    loop {
        if let Some(value) = poll()? {
            return Ok(value);
        }
        if Instant::now() >= deadline {
            return Err(format!("timed out waiting for {label}"));
        }
        sleep(Duration::from_millis(100));
    }
}

fn drain_host_events(
    session: &HostSession,
    applied: &mut usize,
    workbench: &mut WorkbenchState,
    kinds: &mut BTreeMap<String, usize>,
    parse_errors: &mut Vec<String>,
    expected_tab_id: &str,
    expected_session_id: &str,
) {
    let events = session.events();
    while *applied < events.len() {
        let event = &events[*applied];
        *applied += 1;
        if event.name != "agent:event" {
            continue;
        }
        let Some(payload) = event.args.first() else {
            parse_errors.push("agent:event missing payload".to_string());
            continue;
        };
        let event_tab = payload.get("tabId").and_then(Value::as_str);
        if event_tab.is_some_and(|tab| tab != expected_tab_id) {
            continue;
        }
        match serde_json::from_value::<EventwireEvent>(payload.clone()) {
            Ok(mut wire) => {
                // The desktop host routes runtime events by tabId. Extension
                // publications carry the hub's boot session id internally, so
                // the authoritative session comes from the tab binding.
                if event_tab.is_some() {
                    wire.session_id = Some(expected_session_id.to_string());
                }
                *kinds.entry(wire.kind.clone()).or_insert(0) += 1;
                workbench.apply_event(&wire);
            }
            Err(err) => parse_errors.push(format!("{}: {err}", event.seq)),
        }
    }
}

fn click(rt: &mut rune::Runtime<UiState>, key: &str) -> Result<(), String> {
    let (x, y) = rt.find(key).ok_or_else(|| format!("missing element {key}"))?;
    rt.pointer_down(x, y);
    rt.pointer_up(x, y);
    rt.frame(FRAME_DT);
    Ok(())
}

fn panel_key() -> &'static str {
    "docs-organizer:organizer-panel"
}

fn panel_json(state: &WorkbenchState, session_id: &str) -> Value {
    let Some(panel) = state
        .session(session_id)
        .and_then(|session| session.panels.get(panel_key()))
    else {
        return Value::Null;
    };
    let items: Vec<Value> = panel
        .panel
        .items
        .iter()
        .map(|item| {
            let bucket = panel
                .assignments
                .get(&item.id)
                .cloned()
                .or_else(|| item.bucket.clone())
                .unwrap_or_default();
            json!({
                "id": item.id,
                "label": item.label,
                "bucket": bucket,
            })
        })
        .collect();
    let actions: Vec<Value> = panel
        .panel
        .actions
        .clone()
        .unwrap_or_default()
        .into_iter()
        .map(|action| json!({"actionId": action.action_id, "label": action.label}))
        .collect();
    json!({
        "pluginId": panel.plugin_id,
        "surfaceId": panel.surface_id,
        "title": panel.panel.title,
        "draggable": panel.panel.draggable,
        "items": items,
        "actions": actions,
    })
}

fn panel_action_args(state: &UiState, session_id: &str) -> Result<Value, String> {
    let panel = state
        .workbench
        .session(session_id)
        .and_then(|session| session.panels.get(panel_key()))
        .ok_or("organizer panel missing before action")?;
    let items: Vec<Value> = panel
        .panel
        .items
        .iter()
        .map(|item| {
            let bucket = panel
                .assignments
                .get(&item.id)
                .cloned()
                .or_else(|| item.bucket.clone())
                .unwrap_or_default();
            json!({"id": item.id, "bucket": bucket})
        })
        .collect();
    let items = serde_json::to_string(&items).map_err(|e| e.to_string())?;
    Ok(json!({
        "surfaceId": panel.surface_id,
        "items": items,
    }))
}

const EXPECTED_SUMMARY: &str = "# Document organization summary\n\n## Guides\n- guides/intro.md\n- misc/notes.md\n\n## Reference\n- reference/api.md\n\n## Archive\n\n";

fn main() -> Result<(), String> {
    let args: Vec<String> = env::args().collect();
    if args.len() < 4 {
        return Err("usage: workbench_organizer <host-binary> <home> <workspace>".to_string());
    }
    let binary = &args[1];
    let home = &args[2];
    let workspace = &args[3];
    let summary_path = Path::new(workspace).join("organize-summary.md");

    let (mut host, accepted) = LiveHost::start(binary, home)?;
    let version = host
        .invoke_desktop("wb-org-1", "Version", json!([]))?
        .as_str()
        .unwrap_or("dev")
        .to_string();
    host.invoke("wb-org-2", "desktop/start", json!({}))?;
    host.invoke("wb-org-3", "desktop/domReady", json!({}))?;
    host.invoke_desktop("wb-org-4", "SetDesktopLanguage", json!(["en"]))?;
    let modules = host.invoke_desktop("wb-org-4m", "Modules", json!([]))?;
    if !modules.is_array() {
        return Err(format!("Modules did not return an array: {modules}"));
    }
    let operation_id = "wp10-rust-organizer";
    host.invoke_desktop(
        "wb-org-5",
        "BeginManualSessionCreation",
        json!([{
            "operationId": operation_id,
            "scope": "project",
            "workspaceRoot": workspace,
        }]),
    )?;
    let creation = wait_until("manual session creation", || {
        let creation = host.invoke_desktop(
            "wb-org-6",
            "GetManualSessionCreation",
            json!([operation_id]),
        )?;
        if creation.get("phase").and_then(Value::as_str) == Some("failed") {
            return Err(format!(
                "manual session creation failed: {}",
                creation.get("error").and_then(Value::as_str).unwrap_or("")
            ));
        }
        if creation.get("phase").and_then(Value::as_str) == Some("ready") {
            return Ok(Some(creation));
        }
        Ok(None)
    })?;
    let session_id = creation
        .pointer("/ref/sessionId")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if session_id.is_empty() {
        return Err(format!("creation missing session id: {creation}"));
    }
    let tabs = host.invoke_desktop("wb-org-7", "ListTabs", json!([]))?;
    let tab_id = tabs
        .as_array()
        .into_iter()
        .flatten()
        .find(|tab| tab.get("sessionId").and_then(Value::as_str) == Some(session_id.as_str()))
        .and_then(|tab| tab.get("id").and_then(Value::as_str))
        .unwrap_or("")
        .to_string();
    if tab_id.is_empty() {
        return Err(format!("tab missing for session {session_id}: {tabs}"));
    }
    host.invoke_desktop("wb-org-8", "SetActiveTab", json!([tab_id]))?;

    let mut workbench = WorkbenchState::new();
    workbench.select_session(&session_id);
    let mut applied_events = 0usize;
    let mut kind_counts: BTreeMap<String, usize> = BTreeMap::new();
    let mut parse_errors: Vec<String> = Vec::new();

    let mut action_counter = 10usize;
    let extension_actions = wait_until("organizer ui action registration", || {
        action_counter += 1;
        let actions = host.invoke_desktop(
            &format!("wb-org-{action_counter}"),
            "ExtensionActions",
            json!([tab_id]),
        )?;
        drain_host_events(
            &host.session,
            &mut applied_events,
            &mut workbench,
            &mut kind_counts,
            &mut parse_errors,
            &tab_id,
            &session_id,
        );
        let registered = actions.as_array().is_some_and(|items| {
            items.iter().any(|item| {
                item.get("slash")
                    .and_then(Value::as_str)
                    .is_some_and(|slash| slash.contains("docs-organizer:organize"))
            })
        });
        Ok(registered.then_some(actions))
    })?;

    let organize_message = host
        .invoke_desktop(
            "wb-org-organize",
            "InvokeExtensionAction",
            json!([tab_id, "/docs-organizer:organize", {}]),
        )?
        .as_str()
        .unwrap_or("")
        .to_string();
    if !organize_message.contains("Organizer panel ready with 3 documents") {
        return Err(format!("unexpected organize message: {organize_message}"));
    }
    let panel_wait = wait_until("organizer panel event", || {
        action_counter += 1;
        let _ = host.invoke_desktop(
            &format!("wb-org-{action_counter}"),
            "ExtensionActions",
            json!([tab_id]),
        )?;
        drain_host_events(
            &host.session,
            &mut applied_events,
            &mut workbench,
            &mut kind_counts,
            &mut parse_errors,
            &tab_id,
            &session_id,
        );
        let value = panel_json(&workbench, &session_id);
        Ok((!value.is_null()).then_some(value))
    });
    let mut panel = match panel_wait {
        Ok(value) => value,
        Err(err) => {
            let session_panels: Vec<Value> = workbench
                .session_order()
                .iter()
                .map(|sid| {
                    json!({
                        "sessionId": sid,
                        "panels": workbench.session(sid).map(|session| session.panels.keys().cloned().collect::<Vec<_>>()).unwrap_or_default(),
                    })
                })
                .collect();
            let extension_args: Vec<String> = host
                .session
                .events()
                .iter()
                .filter(|event| event.name == "agent:event")
                .filter_map(|event| event.args.first())
                .filter(|arg| arg.to_string().contains("extension_surface"))
                .map(|arg| arg.to_string())
                .collect();
            return Err(format!(
                "{err}; session={session_id}; kinds={kind_counts:?}; parse_errors={parse_errors:?}; session_panels={}; extension_args={}",
                serde_json::to_string(&session_panels).unwrap_or_default(),
                serde_json::to_string(&extension_args).unwrap_or_default()
            ));
        }
    };
    let initial_panel = panel.clone();
    let expected_initial = [
        ("guides/intro.md", "guides"),
        ("misc/notes.md", "archive"),
        ("reference/api.md", "reference"),
    ];
    let panel_items = panel.get("items").and_then(Value::as_array).cloned().unwrap_or_default();
    if panel_items.len() != 3
        || expected_initial.iter().any(|(id, bucket)| {
            !panel_items.iter().any(|item| {
                item.get("id").and_then(Value::as_str) == Some(*id)
                    && item.get("bucket").and_then(Value::as_str) == Some(*bucket)
            })
        })
    {
        return Err(format!("unexpected initial panel items: {panel}"));
    }

    let mut ui_state = UiState::default();
    ui_state.workbench = workbench;
    ui_state.status = format!("Connected · Deepzora {version}");
    ui_state.service = ServiceConnection::Ready {
        version: Some(version.clone()),
    };
    ui_state.surface = Surface::Chat;
    ui_state.active_tab_id = tab_id.clone();
    ui_state.crash_recovery = CrashRecoveryState { pending: None };
    let spec = rune::AppSpec::new(
        "Deepzora Workbench",
        (960.0, 760.0),
        UiState::default,
        view,
    );
    let app = rune::App::new(spec).init(move || ui_state);
    let mut rt = app.headless_runtime((960.0, 760.0), rune::Env { system_dark: true, scale: 1.0 });
    let mut frames = 0u32;
    rt.frame(FRAME_DT);
    frames += 1;
    let render_probe = json!({
        "card": rt.find("panel-card-organizer-panel").is_some(),
        "item": rt.find("panel-item-organizer-panel-1").is_some(),
        "apply": rt.find("panel-apply").is_some(),
        "cancel": rt.find("panel-action-organizer-panel-cancel").is_some(),
    });
    if rt.find("panel-card-organizer-panel").is_none()
        || rt.find("panel-item-organizer-panel-1").is_none()
        || rt.find("panel-apply").is_none()
        || rt.find("panel-action-organizer-panel-cancel").is_none()
    {
        return Err(format!("organizer panel did not render: {render_probe}"));
    }

    click(&mut rt, "panel-item-organizer-panel-1")?;
    frames += 1;
    let click_status = rt.state.status.clone();
    let after_click = panel_json(&rt.state.workbench, &session_id);
    let moved_bucket = after_click
        .pointer("/items/1/bucket")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if moved_bucket != "guides" || click_status != "Panel item bucket: Guides" {
        return Err(format!(
            "panel item bucket did not cycle to guides: status={click_status} panel={after_click}"
        ));
    }

    click(&mut rt, "panel-apply")?;
    frames += 1;
    let apply_click_status = rt.state.status.clone();
    let apply_assignment = rt.state.panel_assignment.clone().unwrap_or_default();
    if apply_assignment != "apply" || apply_click_status != "Panel action apply requested" {
        return Err(format!(
            "apply click did not queue action: assignment={apply_assignment} status={apply_click_status}"
        ));
    }
    let action_args = panel_action_args(&rt.state, &session_id)?;
    let apply_message = host
        .invoke_desktop(
            "wb-org-apply",
            "InvokeExtensionAction",
            json!([tab_id, "/docs-organizer:apply", action_args]),
        )?
        .as_str()
        .unwrap_or("")
        .to_string();
    let summary_after_apply = fs::read_to_string(&summary_path).unwrap_or_default();
    if apply_message != "Summary written once to organize-summary.md."
        || summary_after_apply != EXPECTED_SUMMARY
    {
        return Err(format!(
            "organizer apply did not write the expected summary: message={apply_message} summary={summary_after_apply:?}"
        ));
    }

    let repeat_message = host
        .invoke_desktop(
            "wb-org-apply-repeat",
            "InvokeExtensionAction",
            json!([tab_id, "/docs-organizer:apply", action_args]),
        )?
        .as_str()
        .unwrap_or("")
        .to_string();
    let summary_after_repeat = fs::read_to_string(&summary_path).unwrap_or_default();
    if repeat_message != "Summary already exists; no duplicate write."
        || summary_after_repeat != summary_after_apply
    {
        return Err(format!(
            "repeat apply changed the summary or message: message={repeat_message} summary={summary_after_repeat:?}"
        ));
    }

    click(&mut rt, "panel-action-organizer-panel-cancel")?;
    frames += 1;
    let cancel_click_status = rt.state.status.clone();
    let cancel_assignment = rt.state.panel_assignment.clone().unwrap_or_default();
    if cancel_assignment != "cancel" || cancel_click_status != "Panel action cancel requested" {
        return Err(format!(
            "cancel click did not queue action: assignment={cancel_assignment} status={cancel_click_status}"
        ));
    }
    let cancel_message = host
        .invoke_desktop(
            "wb-org-cancel",
            "InvokeExtensionAction",
            json!([tab_id, "/docs-organizer:cancel", action_args]),
        )?
        .as_str()
        .unwrap_or("")
        .to_string();
    let summary_after_cancel = fs::read_to_string(&summary_path).unwrap_or_default();
    if cancel_message != "Cancelled; no files written."
        || summary_after_cancel != summary_after_repeat
    {
        return Err(format!(
            "cancel changed the summary or returned an unexpected message: message={cancel_message} summary={summary_after_cancel:?}"
        ));
    }
    panel = panel_json(&rt.state.workbench, &session_id);
    drain_host_events(
        &host.session,
        &mut applied_events,
        &mut rt.state.workbench,
        &mut kind_counts,
        &mut parse_errors,
        &tab_id,
        &session_id,
    );

    let host_events: Vec<Value> = host
        .session
        .events()
        .iter()
        .map(|event| {
            json!({
                "seq": event.seq,
                "generation": event.generation,
                "name": event.name,
                "args": event.args.len(),
            })
        })
        .collect();
    let reverse_responses = host.reverse_responses.clone();
    let status_after_actions = rt.state.status.clone();
    let (shutdown, exit_code, stderr) = host.shutdown("wb-org-shutdown", "wb-org-1")?;
    let summary = json!({
        "hello": {
            "protocolVersion": accepted.protocol_version,
            "contractDigest": accepted.contract_digest,
            "runtimeGeneration": accepted.runtime_generation,
        },
        "versionInvoke": version,
        "modulesInvoke": modules,
        "sessionId": session_id,
        "tabId": tab_id,
        "extensionActions": extension_actions,
        "organizeMessage": organize_message,
        "panelInitial": initial_panel,
        "panelAfterActions": panel,
        "panelItemClickStatus": click_status,
        "panelAfterClick": after_click,
        "applyClick": {
            "status": apply_click_status,
            "assignment": apply_assignment,
        },
        "applyMessage": apply_message,
        "summaryAfterApply": summary_after_apply,
        "summaryPath": summary_path.to_string_lossy(),
        "repeatApplyMessage": repeat_message,
        "summaryAfterRepeatApply": summary_after_repeat,
        "cancelClick": {
            "status": cancel_click_status,
            "assignment": cancel_assignment,
        },
        "cancelMessage": cancel_message,
        "summaryAfterCancel": summary_after_cancel,
        "frames": frames,
        "renderProbe": render_probe,
        "statusAfterActions": status_after_actions,
        "eventKinds": kind_counts,
        "parseErrors": parse_errors,
        "hostEvents": host_events,
        "reverseResponses": reverse_responses,
        "shutdown": shutdown,
        "hostExitCode": exit_code,
        "stderr": stderr,
    });
    println!(
        "{}",
        serde_json::to_string(&summary).map_err(|e| e.to_string())?
    );
    if exit_code != Some(0) {
        return Err(format!("host exited with code {exit_code:?}"));
    }
    Ok(())
}
