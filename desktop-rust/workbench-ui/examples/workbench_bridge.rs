//! Headless Rune workbench driven through the real native stdio bridge.
//!
//! Usage: workbench_bridge <host-binary> <home>
#![forbid(unsafe_code)]

use std::env;
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use deepzora_host_client::host_calls::{dispatch_host_call, HostCallError};
use deepzora_host_client::native::NativeHost;
use deepzora_workbench_ui::{
    ServiceConnection, Surface, UiState, install_native_host, native_bridge_stats,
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

fn module_json(state: &UiState, id: &str) -> Value {
    state
        .plugins
        .modules
        .iter()
        .find(|module| module.id == id)
        .map(|module| {
            json!({
                "id": module.id,
                "installed": module.installed,
                "enabled": module.enabled,
                "source": module.source,
            })
        })
        .unwrap_or(Value::Null)
}

fn run(binary: &str, home: &str) -> Result<Value, String> {
    let (mut host, hello) = NativeHost::start(binary, home)?;
    let reverse_calls: Arc<Mutex<Vec<Value>>> = Arc::new(Mutex::new(Vec::new()));
    let reverse_log = Arc::clone(&reverse_calls);
    host.set_host_calls(move |method, params| {
        let baseline: Result<Value, HostCallError> = dispatch_host_call(method, params);
        if let Ok(mut log) = reverse_log.lock() {
            log.push(json!({"method": method, "ok": baseline.is_ok()}));
        }
        baseline
    });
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

    // 1. Handshake -> ready -> version -> workspace snapshot -> runtime target.
    let connected = pump(&mut rt, 20, |state| {
        matches!(&state.service, ServiceConnection::Ready { version: Some(v) } if v == "dev")
            && !state.active_tab_id.is_empty()
            && state.status.starts_with("Connected")
    })?;
    if !connected {
        return Err(format!(
            "bridge did not reach connected state: status={} service={:?} tab={:?} summary={:?} stats={}",
            rt.state.status,
            rt.state.service,
            rt.state.active_tab_id,
            rt.state.workspace_summary,
            native_bridge_stats()
        ));
    }
    let initial = json!({
        "status": rt.state.status,
        "service": "ready",
        "activeTabId": rt.state.active_tab_id,
        "workspaceSummary": rt.state.workspace_summary,
    });

    // 2. Plugins page loads real Plugins/Modules/ExtensionActions/MCPServers.
    click(&mut rt, "nav-plugins")?;
    let plugins_loaded = pump(&mut rt, 15, |state| {
        state.surface == Surface::Plugins
            && state.plugins.service_loaded
            && !state.plugins.items.is_empty()
            && state.plugins.modules.len() >= 2
            && state.plugins_request_id == 0
            && state.modules_request_id == 0
    })?;
    if !plugins_loaded {
        return Err(format!(
            "plugins did not load: plugins={} modules={} status={} req={} modreq={} stats={}",
            rt.state.plugins.items.len(),
            rt.state.plugins.modules.len(),
            rt.state.status,
            rt.state.plugins_request_id,
            rt.state.modules_request_id,
            native_bridge_stats()
        ));
    }
    let plugins_initial = json!({
        "plugins": rt.state.plugins.items.len(),
        "pluginNames": rt.state.plugins.items.iter().map(|p| p.name.clone()).collect::<Vec<_>>(),
        "modules": rt.state.plugins.modules.len(),
        "scheduler": module_json(&rt.state, "scheduler"),
        "status": rt.state.status,
    });

    // 3. Real module toggle through SetPluginEnabled.
    click(&mut rt, "module-toggle-scheduler")?;
    let disabled = pump(&mut rt, 15, |state| {
        module_json(state, "scheduler").get("enabled").and_then(Value::as_bool) == Some(false)
            && state.module_toggle_request_id == 0
    })?;
    if !disabled {
        return Err(format!(
            "scheduler module toggle failed: scheduler={} status={} req={} stats={}",
            module_json(&rt.state, "scheduler"),
            rt.state.status,
            rt.state.module_toggle_request_id,
            native_bridge_stats()
        ));
    }
    let after_disable = json!({
        "scheduler": module_json(&rt.state, "scheduler"),
        "pendingAction": rt.state.plugins.pending_action,
        "status": rt.state.status,
    });

    // 4. Two-step uninstall through RemovePlugin.
    click(&mut rt, "module-remove-scheduler")?;
    click(&mut rt, "module-remove-scheduler")?;
    let removed = pump(&mut rt, 15, |state| {
        module_json(state, "scheduler").get("installed").and_then(Value::as_bool) == Some(false)
            && state.module_remove_request_id == 0
    })?;
    if !removed {
        return Err(format!(
            "scheduler module removal failed: scheduler={} status={} req={} stats={}",
            module_json(&rt.state, "scheduler"),
            rt.state.status,
            rt.state.module_remove_request_id,
            native_bridge_stats()
        ));
    }
    let after_remove = json!({
        "scheduler": module_json(&rt.state, "scheduler"),
        "status": rt.state.status,
        "renderedModules": rt.find("modules-heading").is_some(),
    });

    // 5. Settings path through Settings RPC.
    click(&mut rt, "nav-settings")?;
    let settings_loaded = pump(&mut rt, 15, |state| {
        state.surface == Surface::Settings
            && state.settings_request_id == 0
            && !state.settings.model.is_empty()
            && state.settings.loaded_from_service
    })?;
    if !settings_loaded {
        return Err(format!(
            "settings did not load: model={:?} approval={:?} theme={:?} loaded={} status={} req={} summary={} stats={}",
            rt.state.settings.model,
            rt.state.settings.approval_mode,
            rt.state.settings.theme,
            rt.state.settings.loaded_from_service,
            rt.state.status,
            rt.state.settings_request_id,
            rt.state.workspace_summary,
            native_bridge_stats()
        ));
    }
    let settings_initial = json!({
        "model": rt.state.settings.model,
        "approvalMode": rt.state.settings.approval_mode,
        "theme": rt.state.settings.theme,
        "source": rt.state.settings.loaded_from_service,
        "models": rt.state.settings.models,
    });
    // Cycle theme through SetDesktopAppearance and wait for refreshed settings.
    click(&mut rt, "settings-theme-cycle")?;
    let theme_changed = pump(&mut rt, 15, |state| {
        state.settings_update_request_id == 0
            && state.settings_pending_theme.is_empty()
            && state.surface == Surface::Settings
            && state.settings.theme != settings_initial["theme"].as_str().unwrap_or_default()
            && state.settings.loaded_from_service
    })?;
    let settings_after = json!({
        "ok": theme_changed,
        "theme": rt.state.settings.theme,
        "status": rt.state.status,
        "surface": rt.state.surface == Surface::Settings,
    });

    // 6. Terminal workspace loads for the active tab.
    click(&mut rt, "nav-terminal")?;
    let terminal_loaded = pump(&mut rt, 15, |state| {
        state.surface == Surface::Terminal
            && state.terminal_workspace_request_id == 0
            && state.terminal.service_loaded
    })?;
    if !terminal_loaded {
        return Err(format!(
            "terminal workspace did not load: loaded={} shell_ids={:?} tabs={:?} status={} req={}",
            rt.state.terminal.service_loaded,
            rt.state.terminal.shell_ids,
            rt.state.terminal.tabs.len(),
            rt.state.status,
            rt.state.terminal_workspace_request_id
        ));
    }
    let terminal_initial = json!({
        "loaded": rt.state.terminal.service_loaded,
        "shellIds": rt.state.terminal.shell_ids,
        "tabs": rt.state.terminal.tabs.len(),
        "status": rt.state.status,
    });
    click(&mut rt, "terminal-new")?;
    let terminal_created = pump(&mut rt, 20, |state| {
        state.terminal_create_request_id == 0
            && state.terminal_output_request_id == 0
            && state
                .terminal
                .tabs
                .get(state.terminal.active)
                .is_some_and(|tab| tab.service_session && !tab.id.is_empty())
    })?;
    let created_tab = rt
        .state
        .terminal
        .tabs
        .get(rt.state.terminal.active)
        .map(|tab| json!({"id": tab.id, "title": tab.title, "running": tab.running}))
        .unwrap_or(Value::Null);
    let typed_terminal = rt.accessibility_action(
        "terminal-command",
        rune::a11y::Action::SetValue,
        Some(rune::a11y::ActionData::Value("echo BRIDGE_TERMINAL".into())),
    );
    rt.frame(FRAME_DT);
    let run_clicked = rt.accessibility_action("terminal-run", rune::a11y::Action::Click, None);
    rt.frame(FRAME_DT);
    let mut terminal_command_done = pump(&mut rt, 20, |state| {
        state.terminal_write_request_id == 0
            && state.terminal_output_request_id == 0
            && state
                .terminal
                .tabs
                .get(state.terminal.active)
                .is_some_and(|tab| tab.lines.iter().any(|line| line.contains("BRIDGE_TERMINAL")))
    })?;
    if !terminal_command_done {
        let refreshed = rt.accessibility_action("terminal-refresh", rune::a11y::Action::Click, None);
        rt.frame(FRAME_DT);
        terminal_command_done = pump(&mut rt, 15, |state| {
            state.terminal_output_request_id == 0
                && state
                    .terminal
                    .tabs
                    .get(state.terminal.active)
                    .is_some_and(|tab| tab.lines.iter().any(|line| line.contains("BRIDGE_TERMINAL")))
                && refreshed
        })?;
    }
    let terminal_lines: Vec<String> = rt
        .state
        .terminal
        .tabs
        .get(rt.state.terminal.active)
        .map(|tab| tab.lines.clone())
        .unwrap_or_default();
    let close_clicked = rt.accessibility_action("terminal-close", rune::a11y::Action::Click, None);
    rt.frame(FRAME_DT);
    let terminal_closed = pump(&mut rt, 15, |state| {
        state.terminal_close_request_id == 0
            && !state.terminal.tabs.iter().any(|tab| tab.service_session)
    })?;
    let terminal_state = json!({
        "initial": terminal_initial,
        "created": terminal_created,
        "createdTab": created_tab,
        "typed": typed_terminal,
        "runClicked": run_clicked,
        "commandDone": terminal_command_done,
        "lines": terminal_lines,
        "closeClicked": close_clicked,
        "closed": terminal_closed,
        "tabsAfterClose": rt.state.terminal.tabs.len(),
        "status": rt.state.status,
    });

    // 7. Diff path loads WorkspaceChanges.
    click(&mut rt, "nav-diff")?;
    let diff_loaded = pump(&mut rt, 15, |state| {
        state.surface == Surface::Diff
            && state.workspace_changes_request_id == 0
            && (state.status.starts_with("No workspace changes")
                || state.status.starts_with("Workspace changes:")
                || state.status.starts_with("Workspace changes unavailable"))
    })?;
    let diff_state = json!({
        "ok": diff_loaded,
        "files": rt.state.diff.files.len(),
        "status": rt.state.status,
    });

    // 8. Updater path CheckUpdate.
    click(&mut rt, "nav-updater")?;
    rt.frame(FRAME_DT);
    let updater_check = rt.find("updater-check");
    let mut pointer_clicked = false;
    let mut pointer_attempts: Vec<Value> = Vec::new();
    if let Some((x, y)) = updater_check {
        for (dx, dy) in [(0.0, 0.0), (0.0, -10.0), (0.0, 10.0), (-20.0, 0.0), (20.0, 0.0), (0.0, -18.0), (0.0, 18.0)] {
            rt.pointer_down(x + dx, y + dy);
            rt.pointer_up(x + dx, y + dy);
            rt.frame(FRAME_DT);
            let hit = rt.state.updater_request_id != 0;
            pointer_attempts.push(json!({"dx": dx, "dy": dy, "hit": hit}));
            if hit {
                pointer_clicked = true;
                break;
            }
        }
    }
    let pointer_status = rt.state.status.clone();
    let pointer_status_after = rt.state.updater.status.clone();
    let updater_clicked = if pointer_clicked {
        true
    } else {
        let clicked = rt.accessibility_action("updater-check", rune::a11y::Action::Click, None);
        rt.frame(FRAME_DT);
        clicked
    };
    let updater_after_click = json!({
        "surface": format!("{:?}", rt.state.surface),
        "checkButton": updater_check.is_some(),
        "checkPoint": updater_check.map(|(x, y)| json!([x, y])),
        "pointerClicked": pointer_clicked,
        "pointerAttempts": pointer_attempts,
        "pointerStatus": pointer_status,
        "pointerUpdaterStatus": pointer_status_after,
        "clicked": updater_clicked,
        "requestId": rt.state.updater_request_id,
        "pendingAction": rt.state.updater.pending_action,
        "status": rt.state.updater.status,
    });
    let updater_done = pump(&mut rt, 15, |state| {
        state.surface == Surface::Updater
            && state.updater_request_id == 0
            && state.updater.pending_action.is_none()
            && state.updater.status != "checking"
            && state.updater.status != "idle"
    })?;
    let updater_state = json!({
        "ok": updater_done,
        "afterClick": updater_after_click,
        "version": rt.state.updater.version,
        "status": rt.state.updater.status,
        "channel": rt.state.updater.channel,
        "latest": rt.state.updater.latest,
        "available": rt.state.updater.available,
    });

    // 9. Real user input: type into composer and send through SubmitToTabWithID.
    click(&mut rt, "nav-chat")?;
    click(&mut rt, "composer")?;
    let accepted = rt.accessibility_action(
        "composer",
        rune::a11y::Action::SetValue,
        Some(rune::a11y::ActionData::Value("bridge-native".into())),
    );
    rt.frame(FRAME_DT);
    let typed = rt.state.composer.text.clone();
    click(&mut rt, "send")?;
    let submitted = pump(&mut rt, 10, |state| {
        state.submitted.last().map(String::as_str) == Some("bridge-native")
            && state.composer.text.is_empty()
    })?;
    let input_state = json!({
        "accepted": accepted,
        "typed": typed,
        "submitted": rt.state.submitted,
        "composerAfterSend": rt.state.composer.text,
        "status": rt.state.status,
        "ok": submitted,
    });
    // Let the turn outcome/events settle briefly so host events are delivered.
    let _ = pump(&mut rt, 3, |state| {
        !state.status.contains("Queued for")
    })?;
    let post_turn = json!({
        "status": rt.state.status,
        "messages": rt.state.workbench.active_session().and_then(|id| rt.state.workbench.session(id)).map(|s| s.messages.len()),
        "notifications": rt.state.notifications.items.len(),
    });

    let stats = native_bridge_stats();
    let reverse = reverse_calls.lock().map(|log| log.clone()).unwrap_or_default();
    let shutdown = shutdown_native_host()?;
    Ok(json!({
        "ok": true,
        "hello": {
            "protocolVersion": hello.protocol_version,
            "contractDigest": hello.contract_digest,
            "runtimeGeneration": hello.runtime_generation,
        },
        "initial": initial,
        "pluginsInitial": plugins_initial,
        "afterDisable": after_disable,
        "afterRemove": after_remove,
        "settingsInitial": settings_initial,
        "settingsAfter": settings_after,
        "terminal": terminal_state,
        "diff": diff_state,
        "updater": updater_state,
        "input": input_state,
        "postTurn": post_turn,
        "stats": stats,
        "reverseCalls": reverse,
        "shutdown": shutdown.shutdown,
        "hostExitCode": shutdown.exit_code,
        "stderr": shutdown.stderr,
    }))
}

fn main() {
    let args: Vec<String> = env::args().skip(1).collect();
    if args.len() != 2 {
        eprintln!("usage: workbench_bridge <host-binary> <home>");
        std::process::exit(2);
    }
    match run(&args[0], &args[1]) {
        Ok(summary) => {
            println!("{}", serde_json::to_string(&summary).unwrap_or_else(|_| "{}".into()));
        }
        Err(error) => {
            eprintln!("workbench bridge failed: {error}");
            println!("{}", json!({"ok": false, "error": error}));
            std::process::exit(1);
        }
    }
}
