//! Real native Rune window backed by a live Go desktop --host-rpc process.
//!
//! Usage:
//!   workbench_window <host-binary> <home> [--self-test] [--snapshot-out <html>]
//!
//! --self-test opens the real native window, updates shared UiState from a
//! background thread after a real Modules RPC, captures Rune's laid-out static
//! snapshot, shuts the host down and exits with a JSON summary.
#![forbid(unsafe_code)]

use std::env;
use std::io::Write;
use std::process::ExitCode;
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

use deepzora_host_client::native::NativeHost;
use deepzora_host_client::web::{parse_modules, parse_plugins};
use deepzora_host_contract::EventwireEvent;
use deepzora_workbench_state::WorkbenchState;
use deepzora_workbench_ui::native_shell::host_calls;
use deepzora_workbench_ui::{ModuleItem, PluginItem, ServiceConnection, Surface, UiState, view};
use serde_json::{Value, json};
use std::sync::atomic::{AtomicUsize, Ordering};

static VIEW_CALLS: AtomicUsize = AtomicUsize::new(0);

fn counted_view(state: &UiState, cx: &mut rune::Cx<UiState>) -> rune::El {
    VIEW_CALLS.fetch_add(1, Ordering::SeqCst);
    view(state, cx)
}

fn module_items(value: &Value) -> Result<Vec<ModuleItem>, String> {
    parse_modules(value).map(|items| {
        items
            .into_iter()
            .map(|module| ModuleItem {
                id: module.id,
                installed: module.installed,
                enabled: module.enabled,
                source: module.source,
            })
            .collect()
    })
}

fn plugin_items(value: &Value) -> Result<Vec<PluginItem>, String> {
    parse_plugins(value).map(|plugins| {
        plugins
            .into_iter()
            .map(|plugin| PluginItem {
                id: plugin.name.clone(),
                name: plugin.name,
                version: plugin.version,
                enabled: plugin.enabled,
                trust: String::new(),
                capabilities: format!("skills {}", plugin.skills),
                error: plugin.error,
            })
            .collect()
    })
}

struct Initial {
    state: UiState,
    hello: deepzora_host_client::HelloResult,
    version: String,
    host: NativeHost,
    organizer: Option<Value>,
    installed_plugin: Value,
}

fn drain_organizer_events(
    host: &NativeHost,
    applied: &mut usize,
    workbench: &mut WorkbenchState,
    tab_id: &str,
    session_id: &str,
) {
    let events = host.session().events();
    while *applied < events.len() {
        let event = &events[*applied];
        *applied += 1;
        if event.name != "agent:event" {
            continue;
        }
        let Some(payload) = event.args.first() else {
            continue;
        };
        let event_tab = payload.get("tabId").and_then(Value::as_str);
        if event_tab.is_some_and(|tab| tab != tab_id) {
            continue;
        }
        if let Ok(mut wire) = serde_json::from_value::<EventwireEvent>(payload.clone()) {
            if event_tab.is_some() {
                wire.session_id = Some(session_id.to_string());
            }
            workbench.apply_event(&wire);
        }
    }
}

fn connect_organizer(
    host: &mut NativeHost,
    workspace: &str,
) -> Result<(String, String, WorkbenchState, Value), String> {
    host.send("native-window-dom-ready", "desktop/domReady", json!({}))?;
    host.wait("native-window-dom-ready")?;
    let operation_id = "wp10-native-window-organizer";
    host.call_desktop(
        "native-window-organizer-create",
        "BeginManualSessionCreation",
        json!([{
            "operationId": operation_id,
            "scope": "project",
            "workspaceRoot": workspace,
        }]),
    )?;
    let mut creation = Value::Null;
    for attempt in 0..600 {
        creation = host.call_desktop(
            &format!("native-window-organizer-create-poll-{attempt}"),
            "GetManualSessionCreation",
            json!([operation_id]),
        )?;
        match creation.get("phase").and_then(Value::as_str) {
            Some("ready") => break,
            Some("failed") => {
                return Err(format!(
                    "manual session creation failed: {}",
                    creation.get("error").and_then(Value::as_str).unwrap_or("")
                ))
            }
            _ => thread::sleep(Duration::from_millis(100)),
        }
    }
    if creation.get("phase").and_then(Value::as_str) != Some("ready") {
        return Err(format!("manual session creation did not become ready: {creation}"));
    }
    let session_id = creation
        .pointer("/ref/sessionId")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if session_id.is_empty() {
        return Err(format!("creation missing session id: {creation}"));
    }
    let tabs = host.call_desktop("native-window-organizer-tabs", "ListTabs", json!([]))?;
    let tab_id = tabs
        .as_array()
        .into_iter()
        .flatten()
        .find(|tab| tab.get("sessionId").and_then(Value::as_str) == Some(session_id.as_str()))
        .and_then(|tab| tab.get("id").and_then(Value::as_str))
        .unwrap_or("")
        .to_string();
    if tab_id.is_empty() {
        return Err(format!("tab missing for organizer session {session_id}"));
    }
    host.call_desktop("native-window-organizer-tab", "SetActiveTab", json!([tab_id]))?;
    let mut workbench = WorkbenchState::new();
    workbench.select_session(&session_id);
    let mut applied = 0usize;
    let mut request_counter = 0usize;
    let mut registered = false;
    for _ in 0..600 {
        request_counter += 1;
        let actions = host.call_desktop(
            &format!("native-window-organizer-actions-{request_counter}"),
            "ExtensionActions",
            json!([tab_id]),
        )?;
        drain_organizer_events(host, &mut applied, &mut workbench, &tab_id, &session_id);
        if actions.as_array().is_some_and(|items| {
            items.iter().any(|item| {
                item.get("slash")
                    .and_then(Value::as_str)
                    .is_some_and(|slash| slash.contains("docs-organizer:organize"))
            })
        }) {
            registered = true;
            break;
        }
        thread::sleep(Duration::from_millis(100));
    }
    if !registered {
        return Err("organizer ui action was not registered".to_string());
    }
    let organize_message = host
        .call_desktop(
            "native-window-organizer-organize",
            "InvokeExtensionAction",
            json!([tab_id, "/docs-organizer:organize", {}]),
        )?
        .as_str()
        .unwrap_or("")
        .to_string();
    if !organize_message.contains("Organizer panel ready with 3 documents") {
        return Err(format!("unexpected organize message: {organize_message}"));
    }
    let mut panel = Value::Null;
    for _ in 0..300 {
        request_counter += 1;
        let _ = host.call_desktop(
            &format!("native-window-organizer-pull-{request_counter}"),
            "ExtensionActions",
            json!([tab_id]),
        )?;
        drain_organizer_events(host, &mut applied, &mut workbench, &tab_id, &session_id);
        if let Some(state) = workbench
            .session(&session_id)
            .and_then(|session| session.panels.get("docs-organizer:organizer-panel"))
        {
            let items: Vec<Value> = state
                .panel
                .items
                .iter()
                .map(|item| {
                    let bucket = state
                        .assignments
                        .get(&item.id)
                        .cloned()
                        .or_else(|| item.bucket.clone())
                        .unwrap_or_default();
                    json!({"id": item.id, "label": item.label, "bucket": bucket})
                })
                .collect();
            let actions: Vec<Value> = state
                .panel
                .actions
                .clone()
                .unwrap_or_default()
                .into_iter()
                .map(|action| json!({"actionId": action.action_id, "label": action.label}))
                .collect();
            panel = json!({
                "surfaceId": state.surface_id,
                "title": state.panel.title,
                "items": items,
                "actions": actions,
                "organizeMessage": organize_message,
            });
            break;
        }
        thread::sleep(Duration::from_millis(100));
    }
    if panel.is_null() {
        return Err("organizer panel event did not reach shared workbench state".to_string());
    }
    Ok((session_id, tab_id, workbench, panel))
}

fn connect(binary: &str, home: &str, organizer_workspace: Option<&str>, plugin_source: Option<&str>) -> Result<Initial, String> {
    let (mut host, hello) = NativeHost::start(binary, home)?;
    host.send("native-window-start", "desktop/start", json!({}))?;
    host.wait("native-window-start")?;
    let version_value = host.call_desktop("native-window-version", "Version", json!([]))?;
    let version = version_value
        .as_str()
        .unwrap_or("dev")
        .to_string();
    let mut installed_plugin = Value::Null;
    if let Some(source) = plugin_source {
        let plan_raw = host.call_desktop(
            "native-window-plugin-plan",
            "PlanPluginInstall",
            json!([source, {"dryRun": true}]),
        )?;
        let plan_text = plan_raw
            .as_str()
            .ok_or_else(|| format!("plugin install plan is not a JSON string: {plan_raw}"))?;
        let plan: Value = serde_json::from_str(plan_text)
            .map_err(|error| format!("parse plugin install plan: {error}: {plan_text}"))?;
        let plan_id = plan.get("planId").and_then(Value::as_str).unwrap_or("").to_string();
        if plan_id.is_empty() {
            return Err(format!("plugin install plan missing planId: {plan_text}"));
        }
        let install_raw = host.call_desktop(
            "native-window-plugin-install",
            "InstallPlugin",
            json!([source, {"dryRun": false, "planId": plan_id}]),
        )?;
        let install: Value = install_raw
            .as_str()
            .and_then(|text| serde_json::from_str(text).ok())
            .unwrap_or_else(|| install_raw.clone());
        installed_plugin = json!({"planId": plan_id, "install": install});
    }
    let plugins_result = host.call_desktop("native-window-plugins", "Plugins", json!([]))?;
    if !installed_plugin.is_null() {
        installed_plugin["plugins"] = plugins_result.clone();
    }
    let modules_result = host.call_desktop("native-window-modules-initial", "Modules", json!([]))?;
    let mut state = UiState::default();
    state.status = format!("Connected · Deepzora {version}");
    state.service = ServiceConnection::Ready {
        version: Some(version.clone()),
    };
    state.workspace_summary = "Workspace · native window".into();
    state.plugins.items = plugin_items(&plugins_result)?;
    state.plugins.modules = module_items(&modules_result)?;
    state.plugins.service_loaded = true;
    state.workbench.ensure_session("native-window");
    state.workbench.select_session("native-window");
    state.surface = Surface::Plugins;
    state.crash_recovery.pending = None;
    let mut organizer = None;
    if let Some(workspace) = organizer_workspace {
        let (session_id, tab_id, workbench, panel) = connect_organizer(&mut host, workspace)?;
        state.workbench = workbench;
        state.workbench.select_session(&session_id);
        state.active_tab_id = tab_id;
        state.workspace_summary = "Workspace · organizer".into();
        state.surface = Surface::Chat;
        state.status = format!("Connected · Deepzora {version}");
        state.crash_recovery.pending = None;
        organizer = Some(panel);
    }
    Ok(Initial {
        state,
        hello,
        version,
        host,
        organizer,
        installed_plugin,
    })
}

fn capture_static(
    handle: &rune::AppHandle<UiState>,
) -> Result<(String, usize, (f32, f32), bool, bool, bool), String> {
    let (snap_tx, snap_rx) = mpsc::channel();
    handle.snapshot_static_html(rune::StaticHtmlOptions::default(), move |state: &mut UiState, result, _tx: &mut rune::Tx| {
        let state_scheduler_enabled = state
            .plugins
            .modules
            .iter()
            .find(|module| module.id == "scheduler")
            .map(|module| module.enabled)
            .unwrap_or(true);
        let state_surface_plugins = state.surface == Surface::Plugins;
        let state_surface_chat = state.surface == Surface::Chat;
        let outcome = match result {
            Ok(snapshot) => Ok((snapshot.to_fragment(), snapshot.element_count, snapshot.viewport, state_scheduler_enabled, state_surface_plugins, state_surface_chat)),
            Err(error) => Err(format!("{error:?}")),
        };
        let _ = snap_tx.send(outcome);
    });
    snap_rx
        .recv_timeout(Duration::from_secs(10))
        .map_err(|_| "native static snapshot timed out".to_string())?
}

fn self_test_summary(
    hello: &deepzora_host_client::HelloResult,
    version: &str,
    initial_modules: usize,
    initial_scheduler_enabled: bool,
    handle: &rune::AppHandle<UiState>,
    mut host: NativeHost,
    snapshot_out: Option<&str>,
    organizer: Option<Value>,
    installed_plugin: Value,
) -> Result<Value, String> {
    let organizer_mode = organizer.is_some();
    thread::sleep(Duration::from_millis(800));
    handle.open();
    thread::sleep(Duration::from_millis(500));
    let view_calls_before = VIEW_CALLS.load(Ordering::SeqCst);
    let window_visible = handle.is_visible();
    let window_error = handle.window_error();
    let modules_result = host.call_desktop("native-window-modules-live", "Modules", json!([]))?;
    let modules = module_items(&modules_result)?;
    let updated_modules = modules.len();
    let scheduler = modules.iter().find(|module| module.id == "scheduler");
    let scheduler_source = scheduler.map(|module| module.source.clone()).unwrap_or_default();
    let scheduler_enabled = scheduler.map(|module| module.enabled).unwrap_or(true);
    let updated = std::sync::Arc::new(std::sync::atomic::AtomicBool::new(false));
    let updated_flag = updated.clone();
    handle.update(move |state, tx| {
        state.plugins.modules = modules;
        if !organizer_mode {
            state.surface = Surface::Plugins;
        }
        state.status = "Native window live host update".into();
        state.crash_recovery.pending = None;
        updated_flag.store(true, std::sync::atomic::Ordering::SeqCst);
        tx.instant();
        tx.request_urgent_frame();
    });
    let _warm = capture_static(handle)?;
    thread::sleep(Duration::from_millis(500));
    let (fragment, elements, viewport, state_scheduler_enabled, state_surface_plugins, state_surface_chat) = capture_static(handle)?;
    if let Some(path) = snapshot_out {
        std::fs::write(path, &fragment).map_err(|e| format!("write snapshot: {e}"))?;
    }
    let contains_modules = fragment.contains("Modules");
    let contains_coding = fragment.contains("coding · installed · enabled · builtin");
    let contains_scheduler = fragment.contains("scheduler · installed · enabled · plugincenter:official/scheduler");
    let contains_plugin = fragment.contains("wp11-live-plugin v0.1.0 · enabled · skills 1");
    let contains_organizer = fragment.contains("Organize documents")
        && fragment.contains("intro.md [Guides]")
        && fragment.contains("notes.md [Archive]")
        && fragment.contains("api.md [Reference]")
        && fragment.contains("Apply")
        && fragment.contains("Cancel");
    let snapshot_bytes = fragment.len();
    let update_ran = updated.load(std::sync::atomic::Ordering::SeqCst);
    let view_calls_after = VIEW_CALLS.load(Ordering::SeqCst);
    // Exercise one real host/* reverse request through the installed native
    // platform dispatcher: ConfirmAction asks the shell for a message dialog.
    let confirm_action = host.call_desktop(
        "native-window-confirm",
        "ConfirmAction",
        json!([{
            "title": "Native host check",
            "message": "Native host check",
            "confirmLabel": "OK",
            "cancelLabel": "Cancel"
        }]),
    )?;
    let host_events: Vec<Value> = host
        .session()
        .events()
        .iter()
        .map(|event| json!({"seq": event.seq, "generation": event.generation, "name": event.name}))
        .collect();
    let reverse_calls: Vec<Value> = host
        .reverse_calls()
        .iter()
        .map(|call| json!({"method": call.method, "ok": call.ok, "code": call.code}))
        .collect();
    let (shutdown, exit_code, stderr) = host.shutdown("native-window-shutdown")?;
    let mode_ok = if organizer_mode {
        state_surface_chat
            && contains_organizer
            && organizer
                .as_ref()
                .and_then(|panel| panel.get("title"))
                .and_then(Value::as_str)
                == Some("Organize documents")
    } else {
        contains_modules
            && contains_coding
            && contains_scheduler
            && updated_modules == 2
            && scheduler_source == "plugincenter:official/scheduler"
            && initial_scheduler_enabled
            && scheduler_enabled
            && state_scheduler_enabled
            && state_surface_plugins
    };
    let plugin_ok = installed_plugin.is_null() || contains_plugin;
    Ok(json!({
        "ok": window_visible && window_error.is_none() && update_ran && mode_ok && plugin_ok,
        "organizerMode": organizer_mode,
        "organizerPanel": organizer,
        "installedPlugin": installed_plugin,
        "containsPlugin": contains_plugin,
        "hello": {
            "protocolVersion": hello.protocol_version,
            "contractDigest": hello.contract_digest,
            "runtimeGeneration": hello.runtime_generation,
        },
        "version": version,
        "window": {"visible": window_visible, "error": window_error},
        "initialModules": initial_modules,
        "initialSchedulerEnabled": initial_scheduler_enabled,
        "updatedModules": updated_modules,
        "schedulerSource": scheduler_source,
        "schedulerEnabledAfterUpdate": scheduler_enabled,
        "updateRan": update_ran,
        "viewCallsBeforeUpdate": view_calls_before,
        "viewCallsAfterUpdate": view_calls_after,
        "snapshotStateSchedulerEnabled": state_scheduler_enabled,
        "snapshotStateSurfacePlugins": state_surface_plugins,
        "snapshotStateSurfaceChat": state_surface_chat,
        "snapshot": {
            "bytes": snapshot_bytes,
            "elements": elements,
            "viewport": [viewport.0, viewport.1],
            "containsModules": contains_modules,
            "containsCoding": contains_coding,
            "containsScheduler": contains_scheduler,
            "containsOrganizer": contains_organizer,
        },
        "confirmAction": confirm_action,
        "hostEvents": host_events,
        "reverseCalls": reverse_calls,
        "shutdown": shutdown,
        "hostExitCode": exit_code,
        "stderr": stderr,
    }))
}

fn run_interactive(binary: &str, home: &str) -> ExitCode {
    let spec = rune::AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, counted_view);
    let app = rune::App::new(spec);
    let handle = app.handle();
    let init = move || {
        let mut state = UiState::default();
        state.service = ServiceConnection::Connecting;
        state.status = "Connecting to Deepzora host".into();
        state.crash_recovery.pending = None;
        state
    };
    let ready_handle = handle.clone();
    let binary = binary.to_string();
    let home = home.to_string();
    let app = app.init(init).on_ready(move |_| {
        let handle = ready_handle.clone();
        let binary = binary.clone();
        let home = home.clone();
        thread::spawn(move || {
            let fail = |handle: &rune::AppHandle<UiState>, message: String| {
                let handle = handle.clone();
                handle.update(move |state, _tx| {
                    state.status = format!("Native host failed: {message}");
                    state.service = ServiceConnection::Failed(message.clone());
                });
                handle.wake();
            };
            match NativeHost::start(&binary, &home) {
                Ok((mut host, _hello)) => {
                    host.set_host_calls(host_calls(handle.clone(), true));
                    if let Err(error) = deepzora_workbench_ui::install_native_host(handle.clone(), host) {
                        fail(&handle, format!("bridge install: {error}"));
                    }
                }
                Err(error) => fail(&handle, format!("connect host: {error}")),
            }
        });
    });
    app.run();
    match deepzora_workbench_ui::shutdown_native_host() {
        Ok(report) => {
            println!(
                "{}",
                json!({
                    "ok": true,
                    "mode": "interactive",
                    "shutdown": report.shutdown,
                    "hostExitCode": report.exit_code,
                    "stderr": report.stderr,
                })
            );
            ExitCode::SUCCESS
        }
        Err(error) => {
            eprintln!("shutdown host: {error}");
            ExitCode::from(1)
        }
    }
}

fn main() -> ExitCode {
    let mut args = env::args().skip(1);
    let Some(binary) = args.next() else {
        eprintln!("usage: workbench_window <host-binary> <home> [--self-test] [--snapshot-out <html>]");
        return ExitCode::from(2);
    };
    let Some(home) = args.next() else {
        eprintln!("usage: workbench_window <host-binary> <home> [--self-test] [--snapshot-out <html>]");
        return ExitCode::from(2);
    };
    let mut self_test = false;
    let mut snapshot_out: Option<String> = None;
    let mut organizer_workspace: Option<String> = None;
    let mut plugin_source: Option<String> = None;
    let remaining: Vec<String> = args.collect();
    let mut i = 0;
    while i < remaining.len() {
        match remaining[i].as_str() {
            "--self-test" => self_test = true,
            "--organizer-workspace" => {
                i += 1;
                if i >= remaining.len() {
                    eprintln!("--organizer-workspace requires a path");
                    return ExitCode::from(2);
                }
                organizer_workspace = Some(remaining[i].clone());
            }
            "--snapshot-out" => {
                i += 1;
                if i >= remaining.len() {
                    eprintln!("--snapshot-out requires a path");
                    return ExitCode::from(2);
                }
                snapshot_out = Some(remaining[i].clone());
            }
            "--plugin-source" => {
                i += 1;
                if i >= remaining.len() {
                    eprintln!("--plugin-source requires a path");
                    return ExitCode::from(2);
                }
                plugin_source = Some(remaining[i].clone());
            }
            other => {
                eprintln!("unknown argument {other}");
                return ExitCode::from(2);
            }
        }
        i += 1;
    }
    if !self_test {
        return run_interactive(&binary, &home);
    }
    let initial = match connect(&binary, &home, organizer_workspace.as_deref(), plugin_source.as_deref()) {
        Ok(initial) => initial,
        Err(error) => {
            eprintln!("connect host: {error}");
            return ExitCode::from(1);
        }
    };
    let Initial {
        state,
        hello,
        version,
        mut host,
        organizer,
        installed_plugin,
    } = initial;
    let initial_modules = state.plugins.modules.len();
    let initial_scheduler_enabled = state
        .plugins
        .modules
        .iter()
        .find(|module| module.id == "scheduler")
        .map(|module| module.enabled)
        .unwrap_or(false);
    let spec = rune::AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, counted_view);
    let app = rune::App::new(spec);
    let handle = app.handle();
    // The automated self-test triggers ConfirmAction to verify the reverse-call
    // pipeline; a native modal alert cannot be clicked on a locked screen, so the
    // interactive NSAlert/TaskDialog path is enabled for real runs only.
    host.set_host_calls(host_calls(handle.clone(), !self_test));
    let app = app.init(move || state);
    if self_test {
        let ready_handle = handle.clone();
        let resources: Arc<Mutex<Option<(deepzora_host_client::HelloResult, String, NativeHost, Option<String>, Option<Value>, Value)>>> =
            Arc::new(Mutex::new(Some((hello, version, host, snapshot_out.clone(), organizer, installed_plugin))));
        let app = app.on_ready(move |_| {
            let taken = resources.lock().ok().and_then(|mut slot| slot.take());
            let Some((hello, version, host, snapshot_path, organizer, installed_plugin)) = taken else {
                return;
            };
            let handle = ready_handle.clone();
            thread::spawn(move || {
                let outcome = self_test_summary(&hello, &version, initial_modules, initial_scheduler_enabled, &handle, host, snapshot_path.as_deref(), organizer, installed_plugin);
                let summary = match outcome {
                    Ok(summary) => summary,
                    Err(error) => json!({"ok": false, "error": error}),
                };
                println!("{}", serde_json::to_string(&summary).unwrap_or_else(|_| "{}".into()));
                let _ = std::io::stdout().flush();
                handle.quit();
            });
        });
        app.run();
        return ExitCode::from(1);
    }
    app.run();
    match host.shutdown("native-window-shutdown") {
        Ok((shutdown, exit_code, stderr)) => {
            println!(
                "{}",
                json!({
                    "ok": true,
                    "windowTitle": "Deepzora Workbench",
                    "version": version,
                    "shutdown": shutdown,
                    "hostExitCode": exit_code,
                    "stderr": stderr,
                })
            );
            ExitCode::SUCCESS
        }
        Err(error) => {
            eprintln!("shutdown host: {error}");
            ExitCode::from(1)
        }
    }
}
