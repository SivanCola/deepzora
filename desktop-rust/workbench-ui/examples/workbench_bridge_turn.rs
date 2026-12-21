//! Headless Rune workbench real turn + approval writeback through the native bridge.
//!
//! Usage: workbench_bridge_turn <host-binary> <home> <workspace>
#![forbid(unsafe_code)]

use std::env;
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use deepzora_host_client::native::NativeHost;
use deepzora_workbench_ui::{
    ServiceConnection, UiState, install_native_host, native_bridge_stats, set_blank_surface,
    shutdown_native_host, view,
};
use serde_json::{Value, json};

const FRAME_DT: f64 = 1.0 / 60.0;

fn click(rt: &mut rune::Runtime<UiState>, key: &str) -> Result<(), String> {
    let (x, y) = rt.find(key).ok_or_else(|| format!("missing element {key}"))?;
    rt.pointer_down(x, y);
    rt.pointer_up(x, y);
    rt.frame(FRAME_DT);
    Ok(())
}

fn pump<F>(rt: &mut rune::Runtime<UiState>, seconds: u64, mut ready: F) -> Result<bool, String>
where
    F: FnMut(&UiState) -> bool,
{
    let deadline = Instant::now() + Duration::from_secs(seconds);
    loop {
        rt.frame(FRAME_DT);
        if ready(&rt.state) {
            return Ok(true);
        }
        if Instant::now() >= deadline {
            return Ok(false);
        }
        thread::sleep(Duration::from_millis(5));
    }
}

fn pending_approval(state: &UiState) -> Option<Value> {
    let session_id = state.workbench.active_session()?;
    let session = state.workbench.session(session_id)?;
    let approval = session.pending_approval.as_ref()?;
    Some(json!({
        "id": approval.id,
        "promptId": approval.prompt_id,
        "turnId": approval.turn_id,
        "runtimeEpoch": approval.runtime_epoch,
        "kind": approval.kind,
        "tool": approval.tool,
        "subject": approval.subject,
    }))
}

fn session_summary(state: &UiState) -> Value {
    let Some(session_id) = state.workbench.active_session() else {
        return json!({"session": null});
    };
    let Some(session) = state.workbench.session(session_id) else {
        return json!({"session": session_id, "messages": []});
    };
    let messages: Vec<Value> = session
        .messages
        .iter()
        .map(|message| {
            json!({
                "role": format!("{:?}", message.role),
                "text": message.text,
                "streaming": message.streaming,
                "tool": message.tool.as_ref().map(|tool| json!({
                    "name": tool.name,
                    "status": tool.status,
                })),
            })
        })
        .collect();
    json!({
        "session": session_id,
        "running": session.running,
        "pendingApproval": session.pending_approval.is_some(),
        "messages": messages,
    })
}

fn type_and_send(rt: &mut rune::Runtime<UiState>, text: &str) -> Result<bool, String> {
    click(rt, "nav-chat")?;
    click(rt, "composer")?;
    let accepted = rt.accessibility_action(
        "composer",
        rune::a11y::Action::SetValue,
        Some(rune::a11y::ActionData::Value(text.into())),
    );
    rt.frame(FRAME_DT);
    let typed = rt.state.composer.text.clone();
    if !accepted || typed != text {
        return Err(format!("composer did not accept text: accepted={accepted} typed={typed:?}"));
    }
    click(rt, "send")?;
    pump(rt, 10, |state| {
        state.submitted.last().map(String::as_str) == Some(text) && state.composer.text.is_empty()
    })
}

fn run(binary: &str, home: &str, workspace: &str) -> Result<Value, String> {
    set_blank_surface("project", workspace);
    let (host, hello) = NativeHost::start(binary, home)?;
    let host_slot = Arc::new(Mutex::new(Some(host)));
    let spec = rune::AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, view);
    let app = rune::App::new(spec);
    let handle = app.handle();
    let ready_slot = Arc::clone(&host_slot);
    let install_handle = handle.clone();
    let app = app.on_ready(move |_| {
        let host = ready_slot.lock().ok().and_then(|mut slot| slot.take());
        if let Some(host) = host {
            if let Err(error) = install_native_host(install_handle.clone(), host) {
                let handle = install_handle.clone();
                handle.update(move |state, _tx| {
                    state.status = format!("Native bridge install failed: {error}");
                    state.service = ServiceConnection::Failed(error.clone());
                });
                handle.wake();
            }
        }
    });
    let mut rt = app.headless_runtime_with_on_ready((960.0, 760.0), rune::Env { system_dark: true, scale: 1.0 });
    let connected = pump(&mut rt, 20, |state| {
        matches!(&state.service, ServiceConnection::Ready { version: Some(v) } if v == "dev")
            && !state.active_tab_id.is_empty()
    })?;
    if !connected {
        return Err(format!(
            "bridge did not connect: status={} summary={} stats={}",
            rt.state.status,
            rt.state.workspace_summary,
            native_bridge_stats()
        ));
    }

    // Turn 1: allow once -> host writes summary.md.
    if !type_and_send(&mut rt, "Please create the summary file")? {
        return Err(format!("turn 1 submission not queued: {}", rt.state.status));
    }
    let approval_1 = pump(&mut rt, 30, |state| pending_approval(state).is_some())?;
    if !approval_1 {
        return Err(format!(
            "turn 1 approval did not arrive: status={} summary={} session={} stats={}",
            rt.state.status,
            rt.state.workspace_summary,
            session_summary(&rt.state),
            native_bridge_stats()
        ));
    }
    let first_approval = pending_approval(&rt.state).unwrap_or(Value::Null);
    click(&mut rt, "approve-once")?;
    let turn_1_done = pump(&mut rt, 30, |state| {
        pending_approval(state).is_none()
            && state
                .workbench
                .active_session()
                .and_then(|id| state.workbench.session(id))
                .map(|session| {
                    !session.running
                        && session
                            .messages
                            .iter()
                            .any(|message| message.text.contains("WP11_TURN_DONE"))
                })
                .unwrap_or(false)
    })?;
    let turn_1 = json!({
        "ok": turn_1_done,
        "approval": first_approval,
        "status": rt.state.status,
        "session": session_summary(&rt.state),
    });

    // Turn 2: deny -> host must not write denied.md.
    if !type_and_send(&mut rt, "DENY: do not write denied.md")? {
        return Err(format!("turn 2 submission not queued: {}", rt.state.status));
    }
    let approval_2 = pump(&mut rt, 30, |state| pending_approval(state).is_some())?;
    if !approval_2 {
        return Err(format!(
            "turn 2 approval did not arrive: status={} summary={} session={} stats={}",
            rt.state.status,
            rt.state.workspace_summary,
            session_summary(&rt.state),
            native_bridge_stats()
        ));
    }
    let second_approval = pending_approval(&rt.state).unwrap_or(Value::Null);
    click(&mut rt, "deny")?;
    let turn_2_done = pump(&mut rt, 30, |state| {
        pending_approval(state).is_none()
            && state
                .workbench
                .active_session()
                .and_then(|id| state.workbench.session(id))
                .map(|session| {
                    !session.running
                        && session.messages.iter().filter(|message| message.text.contains("WP11_TURN_DONE")).count() >= 2
                })
                .unwrap_or(false)
    })?;
    let turn_2 = json!({
        "ok": turn_2_done,
        "approval": second_approval,
        "status": rt.state.status,
        "session": session_summary(&rt.state),
    });

    let stats = native_bridge_stats();
    let shutdown = shutdown_native_host()?;
    Ok(json!({
        "ok": turn_1_done && turn_2_done,
        "hello": {
            "protocolVersion": hello.protocol_version,
            "contractDigest": hello.contract_digest,
            "runtimeGeneration": hello.runtime_generation,
        },
        "activeTabId": rt.state.active_tab_id,
        "turn1": turn_1,
        "turn2": turn_2,
        "stats": stats,
        "shutdown": shutdown.shutdown,
        "hostExitCode": shutdown.exit_code,
        "stderr": shutdown.stderr,
    }))
}

fn main() {
    let args: Vec<String> = env::args().skip(1).collect();
    if args.len() != 3 {
        eprintln!("usage: workbench_bridge_turn <host-binary> <home> <workspace>");
        std::process::exit(2);
    }
    match run(&args[0], &args[1], &args[2]) {
        Ok(summary) => {
            println!("{}", serde_json::to_string(&summary).unwrap_or_else(|_| "{}".into()));
        }
        Err(error) => {
            eprintln!("workbench bridge turn failed: {error}");
            println!("{}", json!({"ok": false, "error": error}));
            std::process::exit(1);
        }
    }
}
