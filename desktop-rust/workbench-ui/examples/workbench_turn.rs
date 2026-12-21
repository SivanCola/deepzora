//! Native Rune workbench drives real Go host turns and approval responses.
//!
//! Usage:
//!   workbench_turn <host-binary> <home> <workspace> <summary-path> <denied-path> [--snap out.png]
#![forbid(unsafe_code)]

use std::collections::BTreeMap;
use std::env;
use std::io::{BufRead, BufReader, Read, Write};
use std::process::{Child, ChildStdin, ChildStdout, Command, Stdio};
use std::thread::sleep;
use std::time::{Duration, Instant};

use deepzora_host_client::host_calls::{dispatch_host_call, HostCallError};
use deepzora_host_client::{Frame, HelloParams, HelloResult, HostSession, Inbound, RpcError};
use deepzora_host_contract::EventwireEvent;
use deepzora_workbench_state::WorkbenchState;
use deepzora_workbench_ui::{CrashRecoveryState, ServiceConnection, Surface, UiState, view};
use serde_json::{json, Value};

const TURN_TIMEOUT: Duration = Duration::from_secs(60);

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
            }) => {
                match dispatch_host_call(&method, &params) {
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
                }
            }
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
    let deadline = Instant::now() + TURN_TIMEOUT;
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
        match serde_json::from_value::<EventwireEvent>(payload.clone()) {
            Ok(wire) => {
                *kinds.entry(wire.kind.clone()).or_insert(0) += 1;
                workbench.apply_event(&wire);
            }
            Err(err) => parse_errors.push(format!("{}: {err}", event.seq)),
        }
    }
}

fn main() -> Result<(), String> {
    let args: Vec<String> = env::args().collect();
    if args.len() < 6 {
        return Err(
            "usage: workbench_turn <host-binary> <home> <workspace> <summary-path> <denied-path> [--snap out.png]"
                .to_string(),
        );
    }
    let binary = &args[1];
    let home = &args[2];
    let workspace = &args[3];
    let summary_path = &args[4];
    let denied_path = &args[5];

    let (mut host, accepted) = LiveHost::start(binary, home)?;
    let version_result = host.invoke_desktop("wb-turn-1", "Version", json!([]))?;
    let version = version_result
        .as_str()
        .ok_or_else(|| format!("Version did not return a string: {version_result}"))?
        .to_string();
    host.invoke("wb-turn-2", "desktop/start", json!({}))?;
    host.invoke("wb-turn-3", "desktop/domReady", json!({}))?;
    host.invoke_desktop("wb-turn-4", "SetDesktopLanguage", json!(["en"]))?;
    let modules_result = host.invoke_desktop("wb-turn-4m", "Modules", json!([]))?;
    if !modules_result.is_array() {
        return Err(format!("Modules did not return an array: {modules_result}"));
    }
    let operation_id = "wp11-workbench-turn";
    host.invoke_desktop(
        "wb-turn-5",
        "BeginManualSessionCreation",
        json!([{
            "operationId": operation_id,
            "scope": "project",
            "workspaceRoot": workspace,
        }]),
    )?;
    let creation = wait_until("manual session creation", || {
        let creation = host.invoke_desktop(
            "wb-turn-6",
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
    let tabs = host.invoke_desktop("wb-turn-7", "ListTabs", json!([]))?;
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
    host.invoke_desktop("wb-turn-8", "SetActiveTab", json!([tab_id]))?;

    let mut workbench = WorkbenchState::new();
    workbench.select_session(&session_id);
    let mut applied_events = 0usize;
    let mut kind_counts: BTreeMap<String, usize> = BTreeMap::new();
    let mut parse_errors: Vec<String> = Vec::new();
    let mut prompt_records: Vec<Value> = Vec::new();
    let mut turn_records: Vec<Value> = Vec::new();

    let turns: [(&str, &str, &str, bool, bool); 2] = [
        (
            "WP11_ALLOW_TURN: write the summary file through the approval prompt",
            "wp11-turn-allow",
            "WP11_TURN_DONE",
            true,
            false,
        ),
        (
            "WP11_DENY_TURN: attempt a write that must be denied",
            "wp11-turn-deny",
            "WP11_TURN_DONE",
            false,
            true,
        ),
    ];

    let mut request_counter = 20usize;
    for (index, (prompt, submission_id, reply, allow, denied)) in turns.iter().enumerate() {
        request_counter += 1;
        host.invoke_desktop(
            &format!("wb-turn-{request_counter}"),
            "SubmitToTabWithID",
            json!([tab_id, prompt, submission_id]),
        )?;
        drain_host_events(
            &host.session,
            &mut applied_events,
            &mut workbench,
            &mut kind_counts,
            &mut parse_errors,
        );
        let identity = wait_until("pending approval prompt", || {
            request_counter += 1;
            let identities = host.invoke_desktop(
                &format!("wb-turn-{request_counter}"),
                "PendingPromptIdentitiesForTab",
                json!([tab_id]),
            )?;
            drain_host_events(
                &host.session,
                &mut applied_events,
                &mut workbench,
                &mut kind_counts,
                &mut parse_errors,
            );
            Ok(identities
                .as_array()
                .into_iter()
                .flatten()
                .find(|identity| {
                    identity.get("kind").and_then(Value::as_str) == Some("approval")
                        && identity
                            .get("promptId")
                            .and_then(Value::as_str)
                            .is_some_and(|id| !id.is_empty())
                })
                .cloned())
        })?;
        let prompt_id = identity
            .get("promptId")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let turn_id = identity
            .get("turnId")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let runtime_epoch = identity
            .get("runtimeEpoch")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let kind = identity
            .get("kind")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let answer = if *allow {
            json!({"allow": true, "session": false, "persist": false})
        } else {
            json!({"allow": false, "session": false, "persist": false})
        };
        request_counter += 1;
        host.invoke_desktop(
            &format!("wb-turn-{request_counter}"),
            "ResolvePromptForTab",
            json!([
                tab_id,
                prompt_id,
                turn_id,
                runtime_epoch,
                kind,
                answer
            ]),
        )?;
        prompt_records.push(json!({
            "turn": index + 1,
            "promptId": prompt_id,
            "turnId": turn_id,
            "runtimeEpoch": runtime_epoch,
            "kind": kind,
            "answer": answer,
        }));
        drain_host_events(
            &host.session,
            &mut applied_events,
            &mut workbench,
            &mut kind_counts,
            &mut parse_errors,
        );

        let history_text = wait_until("turn reply", || {
            request_counter += 1;
            let history = host.invoke_desktop(
                &format!("wb-turn-{request_counter}"),
                "ReadSessionHistory",
                json!([{"hostId": "local", "sessionId": session_id}, "", 32]),
            )?;
            drain_host_events(
                &host.session,
                &mut applied_events,
                &mut workbench,
                &mut kind_counts,
                &mut parse_errors,
            );
            let text = serde_json::to_string(&history).map_err(|e| e.to_string())?;
            let reply_seen = text.contains(reply);
            request_counter += 1;
            let tabs = host.invoke_desktop(
                &format!("wb-turn-{request_counter}"),
                "ListTabs",
                json!([]),
            )?;
            drain_host_events(
                &host.session,
                &mut applied_events,
                &mut workbench,
                &mut kind_counts,
                &mut parse_errors,
            );
            let running = tabs
                .as_array()
                .into_iter()
                .flatten()
                .find(|tab| tab.get("id").and_then(Value::as_str) == Some(tab_id.as_str()))
                .and_then(|tab| tab.get("running").and_then(Value::as_bool))
                .unwrap_or(false);
            if reply_seen && !running {
                return Ok(Some(text));
            }
            Ok(None)
        })?;
        turn_records.push(json!({
            "turn": index + 1,
            "prompt": prompt,
            "submissionId": submission_id,
            "allowed": allow,
            "deniedWrite": denied,
            "replySeen": history_text.contains(reply),
            "historyBytes": history_text.len(),
        }));
    }
    drain_host_events(
        &host.session,
        &mut applied_events,
        &mut workbench,
        &mut kind_counts,
        &mut parse_errors,
    );
    let workbench_session = workbench.session(&session_id).cloned();
    let messages: Vec<Value> = workbench_session
        .as_ref()
        .map(|session| {
            session
                .messages
                .iter()
                .map(|message| {
                    json!({
                        "id": message.id,
                        "role": format!("{:?}", message.role),
                        "text": message.text,
                        "tool": message.tool.as_ref().map(|tool| json!({
                            "id": tool.id,
                            "name": tool.name,
                            "status": tool.status,
                            "args": tool.args,
                            "output": tool.output,
                            "error": tool.error,
                        })),
                    })
                })
                .collect()
        })
        .unwrap_or_default();
    let pending_approval = workbench_session
        .as_ref()
        .and_then(|session| session.pending_approval.as_ref())
        .map(|approval| {
            json!({
                "id": approval.id,
                "promptId": approval.prompt_id,
                "turnId": approval.turn_id,
                "kind": approval.kind,
                "tool": approval.tool,
                "subject": approval.subject,
            })
        });
    let session_running = workbench_session
        .as_ref()
        .map(|session| session.running)
        .unwrap_or(true);
    let last_sequence = workbench_session
        .as_ref()
        .map(|session| session.last_sequence)
        .unwrap_or(0);

    let mut ui_state = UiState::default();
    ui_state.workbench = workbench;
    ui_state.status = format!("Connected · Deepzora {version}");
    ui_state.service = ServiceConnection::Ready {
        version: Some(version.clone()),
    };
    ui_state.surface = Surface::Chat;
    ui_state.active_tab_id = tab_id.clone();
    ui_state.crash_recovery = CrashRecoveryState { pending: None };
    let ui_status = ui_state.status.clone();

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
    let spec = rune::AppSpec::new(
        "Deepzora Workbench",
        (960.0, 760.0),
        UiState::default,
        view,
    );
    rune::App::new(spec).init(move || ui_state).run();

    let (shutdown, exit_code, stderr) = host.shutdown("wb-turn-shutdown", "wb-turn-1")?;
    let summary = json!({
        "hello": {
            "protocolVersion": accepted.protocol_version,
            "contractDigest": accepted.contract_digest,
            "runtimeGeneration": accepted.runtime_generation,
        },
        "versionInvoke": version,
        "modulesInvoke": modules_result,
        "sessionId": session_id,
        "tabId": tab_id,
        "promptRecords": prompt_records,
        "turnRecords": turn_records,
        "workbench": {
            "activeSession": session_id,
            "messages": messages,
            "pendingApproval": pending_approval,
            "running": session_running,
            "lastSequence": last_sequence,
        },
        "eventKinds": kind_counts,
        "parseErrors": parse_errors,
        "hostEvents": host_events,
        "reverseResponses": reverse_responses,
        "ui": {
            "serviceStatus": ui_status,
            "surface": "Chat",
            "activeTabId": tab_id,
        },
        "paths": {
            "summary": summary_path,
            "denied": denied_path,
        },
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
