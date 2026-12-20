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
use std::path::PathBuf;
use std::process::ExitCode;
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

use deepzora_host_client::host_calls::{dispatch_host_call, HostCallError};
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

fn query_maximized(handle: &rune::AppHandle<UiState>) -> bool {
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
        let _ = done.send(tx.window_maximized());
        tx.instant();
    });
    handle.wake();
    waited.recv_timeout(Duration::from_secs(2)).unwrap_or(false)
}

fn set_maximized(handle: &rune::AppHandle<UiState>, maximized: bool) {
    handle.update(move |_, tx| {
        if tx.window_maximized() != maximized {
            tx.toggle_maximized();
        }
        tx.instant();
    });
    handle.wake();
}

fn center_window(handle: &rune::AppHandle<UiState>) {
    handle.update(|_, tx| {
        tx.center_window();
        tx.instant();
    });
    handle.wake();
}

fn set_title(handle: &rune::AppHandle<UiState>, title: String) {
    handle.update(move |_, tx| {
        tx.set_title(title);
        tx.instant();
    });
    handle.wake();
}

fn dialog_options(params: &Value) -> rune::FileDialogOptions {
    let title = params
        .get("title")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    let directory = params
        .get("defaultDirectory")
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(PathBuf::from);
    let file_name = params
        .get("defaultFilename")
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .map(str::to_string);
    let mut filters = Vec::new();
    if let Some(items) = params.get("filters").and_then(Value::as_array) {
        for item in items {
            let label = item
                .get("displayName")
                .and_then(Value::as_str)
                .unwrap_or_default()
                .to_string();
            let pattern = item.get("pattern").and_then(Value::as_str).unwrap_or_default();
            let extensions: Vec<String> = pattern
                .split(';')
                .map(str::trim)
                .filter(|value| !value.is_empty())
                .map(str::to_string)
                .collect();
            if !extensions.is_empty() {
                filters.push((label, extensions));
            }
        }
    }
    rune::FileDialogOptions {
        title,
        directory,
        file_name,
        filters,
        ..Default::default()
    }
}

type DialogOutcome = Result<Vec<String>, String>;

fn wait_dialog(waited: mpsc::Receiver<DialogOutcome>) -> Result<Vec<String>, HostCallError> {
    match waited.recv() {
        Ok(Ok(paths)) => Ok(paths),
        Ok(Err(message)) => Err(HostCallError::internal(format!(
            "native dialog failed: {message}"
        ))),
        Err(_) => Err(HostCallError::internal(
            "native dialog window closed before answering",
        )),
    }
}

fn open_directory_dialog(
    handle: &rune::AppHandle<UiState>,
    params: &Value,
) -> Result<Value, HostCallError> {
    let options = dialog_options(params);
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
        tx.open_folder(
            options,
            move |_state: &mut UiState, result, _tx| {
                let outcome = match result {
                    Ok(Some(path)) => Ok(vec![path.to_string_lossy().into_owned()]),
                    Ok(None) => Ok(Vec::new()),
                    Err(error) => Err(error.to_string()),
                };
                let _ = done.send(outcome);
            },
        );
        tx.instant();
    });
    handle.wake();
    let paths = wait_dialog(waited)?;
    Ok(json!({"path": paths.into_iter().next().unwrap_or_default()}))
}

fn open_file_dialog(
    handle: &rune::AppHandle<UiState>,
    params: &Value,
) -> Result<Value, HostCallError> {
    let options = dialog_options(params);
    let multiple = params
        .get("multiple")
        .and_then(Value::as_bool)
        .unwrap_or(false);
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
        let done_for_answer = done.clone();
        if multiple {
            tx.open_files(
                options,
                move |_state: &mut UiState, result, _tx| {
                    let outcome = match result {
                        Ok(Some(paths)) => Ok(paths
                            .into_iter()
                            .map(|path| path.to_string_lossy().into_owned())
                            .collect()),
                        Ok(None) => Ok(Vec::new()),
                        Err(error) => Err(error.to_string()),
                    };
                    let _ = done_for_answer.send(outcome);
                },
            );
        } else {
            tx.open_file(
                options,
                move |_state: &mut UiState, result, _tx| {
                    let outcome = match result {
                        Ok(Some(path)) => Ok(vec![path.to_string_lossy().into_owned()]),
                        Ok(None) => Ok(Vec::new()),
                        Err(error) => Err(error.to_string()),
                    };
                    let _ = done_for_answer.send(outcome);
                },
            );
        }
        tx.instant();
    });
    handle.wake();
    Ok(json!({"paths": wait_dialog(waited)?}))
}

fn save_file_dialog(
    handle: &rune::AppHandle<UiState>,
    params: &Value,
) -> Result<Value, HostCallError> {
    let options = dialog_options(params);
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
        tx.save_file(
            options,
            move |_state: &mut UiState, result, _tx| {
                let outcome = match result {
                    Ok(Some(path)) => Ok(vec![path.to_string_lossy().into_owned()]),
                    Ok(None) => Ok(Vec::new()),
                    Err(error) => Err(error.to_string()),
                };
                let _ = done.send(outcome);
            },
        );
        tx.instant();
    });
    handle.wake();
    let paths = wait_dialog(waited)?;
    Ok(json!({"path": paths.into_iter().next().unwrap_or_default()}))
}

fn message_dialog(
    handle: &rune::AppHandle<UiState>,
    params: &Value,
) -> Result<Value, HostCallError> {
    let mut labels: Vec<String> = params
        .get("buttons")
        .and_then(Value::as_array)
        .map(|items| {
            items
                .iter()
                .filter_map(Value::as_str)
                .map(str::to_string)
                .collect()
        })
        .unwrap_or_default();
    if labels.is_empty() {
        labels.push("OK".to_string());
    }
    let default_button = params
        .get("defaultButton")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    let cancel_button = params
        .get("cancelButton")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    let kind = match params.get("type").and_then(Value::as_str).unwrap_or_default() {
        "warning" => rune::MessageKind::Warning,
        "error" => rune::MessageKind::Error,
        _ => rune::MessageKind::Info,
    };
    let title = params
        .get("title")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    let message = params
        .get("message")
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string();
    let cancel_label = labels
        .iter()
        .find(|label| !cancel_button.is_empty() && **label == cancel_button)
        .cloned();
    let buttons: Vec<rune::MessageButton> = labels
        .iter()
        .map(|label| {
            if !default_button.is_empty() && *label == default_button {
                rune::MessageButton::default_action(label.clone())
            } else if !cancel_button.is_empty() && *label == cancel_button {
                rune::MessageButton::cancel(label.clone())
            } else {
                rune::MessageButton::new(label.clone())
            }
        })
        .collect();
    let dialog = rune::MessageDialog::new(message)
        .title(title)
        .kind(kind)
        .buttons(buttons);
    let labels_for_answer = labels;
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
        let clicked = dialog.show();
        let button = clicked
            .and_then(|index| labels_for_answer.get(index).cloned())
            .or(cancel_label.clone())
            .unwrap_or_default();
        let _ = done.send(button);
        tx.instant();
    });
    handle.wake();
    match waited.recv() {
        Ok(button) => Ok(json!({"button": button})),
        Err(_) => Err(HostCallError::internal(
            "native message dialog closed before answering",
        )),
    }
}

fn tray_icon() -> rune::TrayIcon {
    const SIZE: i32 = 32;
    let mut pixels = vec![0u8; (SIZE * SIZE * 4) as usize];
    let center = (SIZE as f32 - 1.0) * 0.5;
    for y in 0..SIZE {
        for x in 0..SIZE {
            let radius = ((x as f32 - center).powi(2) + (y as f32 - center).powi(2)).sqrt();
            if (9.0..=12.0).contains(&radius) {
                let index = ((y * SIZE + x) * 4) as usize;
                pixels[index] = 255;
                pixels[index + 1] = 255;
                pixels[index + 2] = 255;
                pixels[index + 3] = 255;
            }
        }
    }
    rune::TrayIcon::rgba(SIZE as u32, SIZE as u32, pixels).template(true)
}

fn tray_menu(open_title: &str, quit_title: &str) -> Vec<rune::TrayItem> {
    vec![
        rune::TrayItem::action("open", open_title),
        rune::TrayItem::Separator,
        rune::TrayItem::action("quit", quit_title),
    ]
}

fn ensure_tray(
    handle: &rune::AppHandle<UiState>,
    slot: &Arc<Mutex<Option<rune::Tray>>>,
    params: &Value,
) -> Result<Value, HostCallError> {
    let string_param = |key: &str, fallback: &str| {
        params
            .get(key)
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|value| !value.is_empty())
            .unwrap_or(fallback)
            .to_string()
    };
    let open_title = string_param("openTitle", "Open Deepzora");
    let quit_title = string_param("quitTitle", "Quit Deepzora");
    let tooltip = string_param("tooltip", "Deepzora");
    let slot = Arc::clone(slot);
    let tray_host = handle.clone();
    let update_handle = handle.clone();
    let (done, waited) = mpsc::channel();
    // macOS requires Tray::new on the main thread; AppHandle::update runs the
    // tray creation on the UI thread on every platform.
    update_handle.update(move |_, tx| {
        let mut guard = slot.lock().unwrap_or_else(|e| e.into_inner());
        let result = if let Some(tray) = guard.as_ref() {
            tray.set_tooltip(tooltip);
            tray.set_menu(tray_menu(&open_title, &quit_title));
            json!({"ready": true, "reason": ""})
        } else {
            let tray_handle = tray_host.clone();
            let spec = rune::TraySpec::new("com.deepzora.workbench", "Deepzora", tray_icon())
                .tooltip(tooltip)
                .menu(tray_menu(&open_title, &quit_title));
            match rune::Tray::new(spec, move |event| match event {
                rune::TrayEvent::Activate { token } => {
                    if let Some(token) = token {
                        tray_handle.activate(token);
                    } else {
                        tray_handle.open();
                    }
                }
                rune::TrayEvent::Menu(id) => match id.as_str() {
                    "open" => tray_handle.open(),
                    "quit" => tray_handle.quit(),
                    _ => {}
                },
                _ => {}
            }) {
                Ok(tray) => {
                    *guard = Some(tray);
                    json!({"ready": true, "reason": ""})
                }
                Err(error) => json!({"ready": false, "reason": error.to_string()}),
            }
        };
        let _ = done.send(result);
        tx.instant();
    });
    handle.wake();
    match waited.recv() {
        Ok(result) => Ok(result),
        Err(_) => Err(HostCallError::internal(
            "native tray request dropped before the UI thread answered",
        )),
    }
}

fn screen_list(handle: &rune::AppHandle<UiState>) -> Result<Value, HostCallError> {
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
      let screens: Vec<Value> = rune::displays()
        .into_iter()
        .map(|display| {
          json!({
            "x": display.position.0,
            "y": display.position.1,
            "width": display.size.0,
            "height": display.size.1,
            "scale": display.scale,
            "primary": display.primary,
          })
        })
        .collect();
      let _ = done.send(json!({"screens": screens}));
      tx.instant();
    });
    handle.wake();
    match waited.recv() {
      Ok(result) => Ok(result),
      Err(_) => Err(HostCallError::internal(
        "screen list request dropped before the UI thread answered",
      )),
    }
}

fn open_external(handle: &rune::AppHandle<UiState>, url: String) -> Result<(), HostCallError> {
    let (done, waited) = mpsc::channel();
    handle.update(move |_, tx| {
        let outcome = tx.open_url(&url).map_err(|error| format!("{error:?}"));
        let _ = done.send(outcome);
        tx.instant();
    });
    handle.wake();
    match waited.recv_timeout(Duration::from_secs(2)) {
        Ok(Ok(())) => Ok(()),
        Ok(Err(message)) => Err(HostCallError::internal(format!(
            "open external URL failed: {message}"
        ))),
        Err(_) => Err(HostCallError::internal("open external URL timed out")),
    }
}

fn rune_host_calls(
    handle: rune::AppHandle<UiState>,
    native_message_dialog: bool,
) -> impl FnMut(&str, &Value) -> Result<Value, HostCallError> + Send + 'static {
    let tray_slot: Arc<Mutex<Option<rune::Tray>>> = Arc::new(Mutex::new(None));
    move |method, params| {
        // Keep the headless validator as the parameter/response contract and
        // apply real platform effects for the methods Rune can drive.
        let baseline = dispatch_host_call(method, params)?;
        match method {
            "host/window.show" => {
                handle.show();
                handle.focus();
                Ok(baseline)
            }
            "host/window.hide" => {
                handle.hide();
                Ok(baseline)
            }
            "host/app.hide" => {
                handle.hide_app();
                Ok(baseline)
            }
            "host/window.minimise" => {
                handle.minimize();
                Ok(baseline)
            }
            "host/window.unminimise" => {
                handle.open();
                Ok(baseline)
            }
            "host/window.maximise" => {
                set_maximized(&handle, true);
                Ok(baseline)
            }
            "host/window.unmaximise" => {
                set_maximized(&handle, false);
                Ok(baseline)
            }
            "host/window.toggleMaximise" => {
                let maximized = query_maximized(&handle);
                set_maximized(&handle, !maximized);
                Ok(baseline)
            }
            "host/window.center" => {
                center_window(&handle);
                Ok(baseline)
            }
            "host/window.isMaximised" => Ok(json!({"value": query_maximized(&handle)})),
            "host/window.isMinimised" => {
                Ok(json!({"value": handle.is_minimized().unwrap_or(false)}))
            }
            "host/window.setPosition" => {
                let x = params.get("x").and_then(Value::as_f64).unwrap_or(0.0).round() as i32;
                let y = params.get("y").and_then(Value::as_f64).unwrap_or(0.0).round() as i32;
                handle.set_position((x, y));
                Ok(baseline)
            }
            "host/window.setTitle" => {
                let title = params
                    .get("title")
                    .and_then(Value::as_str)
                    .unwrap_or_default()
                    .to_string();
                set_title(&handle, title);
                Ok(baseline)
            }
            "host/shell.openExternal" => {
                let url = params
                    .get("url")
                    .and_then(Value::as_str)
                    .unwrap_or_default()
                    .to_string();
                open_external(&handle, url)?;
                Ok(baseline)
            }
            "host/dialog.message" if native_message_dialog => message_dialog(&handle, params),
            "host/dialog.openDirectory" => open_directory_dialog(&handle, params),
            "host/dialog.openFile" => open_file_dialog(&handle, params),
            "host/dialog.saveFile" => save_file_dialog(&handle, params),
            "host/tray.ensure" => ensure_tray(&handle, &tray_slot, params),
            "host/tray.destroy" => {
                let mut guard = tray_slot.lock().unwrap_or_else(|e| e.into_inner());
                guard.take();
                Ok(baseline)
            }
            "host/screen.list" => screen_list(&handle),
            "host/app.quit" => {
                handle.quit();
                Ok(baseline)
            }
            "host/app.relaunch" => {
                handle.relaunch();
                Ok(baseline)
            }
            _ => Ok(baseline),
        }
    }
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
        "confirmAction": confirm_action,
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
    let Initial {
        state,
        hello,
        version,
        mut host,
    } = initial;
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
    // The automated self-test triggers ConfirmAction to verify the reverse-call
    // pipeline; a native modal alert cannot be clicked on a locked screen, so the
    // interactive NSAlert/TaskDialog path is enabled for real runs only.
    host.set_host_calls(rune_host_calls(handle.clone(), !self_test));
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
