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
}

fn connect(binary: &str, home: &str) -> Result<Initial, String> {
    let (mut host, hello) = NativeHost::start(binary, home)?;
    host.send("native-window-start", "desktop/start", json!({}))?;
    host.wait("native-window-start")?;
    let version_value = host.call_desktop("native-window-version", "Version", json!([]))?;
    let version = version_value
        .as_str()
        .unwrap_or("dev")
        .to_string();
    let plugins_result = host.call_desktop("native-window-plugins", "Plugins", json!([]))?;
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
    Ok(Initial {
        state,
        hello,
        version,
        host,
    })
}

fn capture_static(
    handle: &rune::AppHandle<UiState>,
) -> Result<(String, usize, (f32, f32), bool, bool), String> {
    let (snap_tx, snap_rx) = mpsc::channel();
    handle.snapshot_static_html(rune::StaticHtmlOptions::default(), move |state: &mut UiState, result, _tx: &mut rune::Tx| {
        let state_browser_enabled = state
            .plugins
            .modules
            .iter()
            .find(|module| module.id == "browser")
            .map(|module| module.enabled)
            .unwrap_or(true);
        let state_surface_plugins = state.surface == Surface::Plugins;
        let outcome = match result {
            Ok(snapshot) => Ok((snapshot.to_fragment(), snapshot.element_count, snapshot.viewport, state_browser_enabled, state_surface_plugins)),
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
    initial_browser_enabled: bool,
    handle: &rune::AppHandle<UiState>,
    mut host: NativeHost,
    snapshot_out: Option<&str>,
) -> Result<Value, String> {
    thread::sleep(Duration::from_millis(800));
    handle.open();
    thread::sleep(Duration::from_millis(500));
    let view_calls_before = VIEW_CALLS.load(Ordering::SeqCst);
    let window_visible = handle.is_visible();
    let window_error = handle.window_error();
    let modules_result = host.call_desktop("native-window-modules-live", "Modules", json!([]))?;
    let modules = module_items(&modules_result)?;
    let updated_modules = modules.len();
    let browser = modules.iter().find(|module| module.id == "browser");
    let browser_source = browser.map(|module| module.source.clone()).unwrap_or_default();
    let browser_enabled = browser.map(|module| module.enabled).unwrap_or(true);
    let updated = std::sync::Arc::new(std::sync::atomic::AtomicBool::new(false));
    let updated_flag = updated.clone();
    handle.update(move |state, tx| {
        state.plugins.modules = modules;
        state.surface = Surface::Plugins;
        state.status = "Native window live host update".into();
        state.crash_recovery.pending = None;
        updated_flag.store(true, std::sync::atomic::Ordering::SeqCst);
        tx.instant();
        tx.request_urgent_frame();
    });
    let _warm = capture_static(handle)?;
    thread::sleep(Duration::from_millis(500));
    let (fragment, elements, viewport, state_browser_enabled, state_surface_plugins) = capture_static(handle)?;
    if let Some(path) = snapshot_out {
        std::fs::write(path, &fragment).map_err(|e| format!("write snapshot: {e}"))?;
    }
    let contains_modules = fragment.contains("Modules");
    let contains_coding = fragment.contains("coding · installed · enabled · builtin");
    let contains_browser = fragment.contains("browser · installed · enabled · plugincenter:official/browser");
    let snapshot_bytes = fragment.len();
    let update_ran = updated.load(std::sync::atomic::Ordering::SeqCst);
    let view_calls_after = VIEW_CALLS.load(Ordering::SeqCst);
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
    Ok(json!({
        "ok": window_visible && window_error.is_none() && update_ran && contains_modules && contains_coding && contains_browser && updated_modules == 5 && browser_source == "plugincenter:official/browser" && initial_browser_enabled && browser_enabled && state_browser_enabled && state_surface_plugins,
        "hello": {
            "protocolVersion": hello.protocol_version,
            "contractDigest": hello.contract_digest,
            "runtimeGeneration": hello.runtime_generation,
        },
        "version": version,
        "window": {"visible": window_visible, "error": window_error},
        "initialModules": initial_modules,
        "initialBrowserEnabled": initial_browser_enabled,
        "updatedModules": updated_modules,
        "browserSource": browser_source,
        "browserEnabledAfterUpdate": browser_enabled,
        "updateRan": update_ran,
        "viewCallsBeforeUpdate": view_calls_before,
        "viewCallsAfterUpdate": view_calls_after,
        "snapshotStateBrowserEnabled": state_browser_enabled,
        "snapshotStateSurfacePlugins": state_surface_plugins,
        "snapshot": {
            "bytes": snapshot_bytes,
            "elements": elements,
            "viewport": [viewport.0, viewport.1],
            "containsModules": contains_modules,
            "containsCoding": contains_coding,
            "containsBrowser": contains_browser,
        },
        "hostEvents": host_events,
        "reverseCalls": reverse_calls,
        "shutdown": shutdown,
        "hostExitCode": exit_code,
        "stderr": stderr,
    }))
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
    let remaining: Vec<String> = args.collect();
    let mut i = 0;
    while i < remaining.len() {
        match remaining[i].as_str() {
            "--self-test" => self_test = true,
            "--snapshot-out" => {
                i += 1;
                if i >= remaining.len() {
                    eprintln!("--snapshot-out requires a path");
                    return ExitCode::from(2);
                }
                snapshot_out = Some(remaining[i].clone());
            }
            other => {
                eprintln!("unknown argument {other}");
                return ExitCode::from(2);
            }
        }
        i += 1;
    }
    let initial = match connect(&binary, &home) {
        Ok(initial) => initial,
        Err(error) => {
            eprintln!("connect host: {error}");
            return ExitCode::from(1);
        }
    };
    let Initial { state, hello, version, host } = initial;
    let initial_modules = state.plugins.modules.len();
    let initial_browser_enabled = state
        .plugins
        .modules
        .iter()
        .find(|module| module.id == "browser")
        .map(|module| module.enabled)
        .unwrap_or(false);
    let spec = rune::AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, counted_view);
    let app = rune::App::new(spec);
    let handle = app.handle();
    let app = app.init(move || state);
    if self_test {
        let ready_handle = handle.clone();
        let resources: Arc<Mutex<Option<(deepzora_host_client::HelloResult, String, NativeHost, Option<String>)>>> =
            Arc::new(Mutex::new(Some((hello, version, host, snapshot_out.clone()))));
        let app = app.on_ready(move |_| {
            let taken = resources.lock().ok().and_then(|mut slot| slot.take());
            let Some((hello, version, host, snapshot_path)) = taken else {
                return;
            };
            let handle = ready_handle.clone();
            thread::spawn(move || {
                let outcome = self_test_summary(&hello, &version, initial_modules, initial_browser_enabled, &handle, host, snapshot_path.as_deref());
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
