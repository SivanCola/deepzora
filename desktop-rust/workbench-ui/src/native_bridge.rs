//! Native stdio transport for the shared Web frame machine.
//!
//! The browser bridge and the desktop shell run the same request/reply state
//! machine (`web_bridge::handle_frame`). On native targets the JS WebSocket
//! wrappers are replaced by the functions below, which forward the same Web
//! command envelopes to the real Go desktop `--host-rpc` child process and
//! feed replies, events and a synthetic ready frame back into the UI thread.
#![cfg(not(target_arch = "wasm32"))]

use std::env;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{self, RecvTimeoutError};
use std::sync::{Arc, Mutex, OnceLock};
use std::thread;
use std::time::Duration;

use deepzora_host_client::native::NativeHost;
use deepzora_host_client::web::WebClient;
use deepzora_host_client::RpcError;
use deepzora_host_contract::{CONTRACT_DIGEST, PROTOCOL_VERSION};
use rune::AppHandle;
use serde_json::{Value, json};

use crate::UiState;

const WORKER_TICK: Duration = Duration::from_millis(16);

enum WorkerCommand {
    Request {
        web_id: u64,
        method: String,
        args: Vec<Value>,
    },
    Shutdown {
        done: mpsc::Sender<Result<NativeShutdown, String>>,
    },
}

/// Result of the native bridge's graceful `desktop/shutdown` request.
#[derive(Debug, Clone)]
pub struct NativeShutdown {
    pub shutdown: Value,
    pub exit_code: Option<i32>,
    pub stderr: String,
}

struct Shared {
    sender: Mutex<mpsc::Sender<WorkerCommand>>,
    active_tab: Mutex<String>,
    connected: AtomicBool,
    worker: Mutex<Option<thread::JoinHandle<()>>>,
    requests: AtomicU64,
    events: AtomicU64,
    errors: AtomicU64,
}

static BRIDGE: OnceLock<Mutex<Option<Arc<Shared>>>> = OnceLock::new();
static NEXT_WEB_ID: AtomicU64 = AtomicU64::new(1000);
static BLANK_SURFACE: OnceLock<Mutex<(String, String)>> = OnceLock::new();
static NOTIFICATION_HOOK: OnceLock<Mutex<Option<Arc<dyn Fn(&str, &str, &str) + Send + Sync>>>> = OnceLock::new();

/// Registers the platform notification sink used for real extension notifications.
pub fn set_notification_hook(hook: impl Fn(&str, &str, &str) + Send + Sync + 'static) {
    let slot = NOTIFICATION_HOOK.get_or_init(|| Mutex::new(None));
    if let Ok(mut guard) = slot.lock() {
        *guard = Some(Arc::new(hook));
    }
}

pub(crate) fn notify(id: &str, title: &str, body: &str) {
    if let Some(hook) = NOTIFICATION_HOOK
        .get()
        .and_then(|slot| slot.lock().ok().and_then(|guard| guard.clone()))
    {
        hook(id, title, body);
    }
}

/// Sets the scope and workspace root used when a fresh home has no open tab.
pub fn set_blank_surface(scope: &str, workspace_root: &str) {
    let slot = BLANK_SURFACE.get_or_init(|| Mutex::new(("global".to_string(), String::new())));
    if let Ok(mut config) = slot.lock() {
        *config = (scope.to_string(), workspace_root.to_string());
    }
}

fn blank_surface() -> (String, String) {
    BLANK_SURFACE
        .get()
        .and_then(|slot| slot.lock().ok().map(|config| config.clone()))
        .unwrap_or_else(|| {
            (
                env::var("DEEPZORA_SCOPE").unwrap_or_else(|_| "global".to_string()),
                env::var("DEEPZORA_WORKSPACE").unwrap_or_default(),
            )
        })
}

fn bridge_slot() -> &'static Mutex<Option<Arc<Shared>>> {
    BRIDGE.get_or_init(|| Mutex::new(None))
}

fn shared() -> Option<Arc<Shared>> {
    let guard = bridge_slot().lock().ok()?;
    let shared = guard.as_ref()?.clone();
    if shared.connected.load(Ordering::SeqCst) {
        Some(shared)
    } else {
        None
    }
}

fn deliver_frame(handle: &AppHandle<UiState>, client: &Arc<Mutex<WebClient>>, raw: String) {
    let handle_for_update = handle.clone();
    let client = Arc::clone(client);
    handle_for_update.update(move |state, tx| {
        crate::web_bridge::handle_frame(state, &raw, &client);
        tx.instant();
        tx.request_urgent_frame();
    });
    handle.wake();
}

fn deliver_error(handle: &AppHandle<UiState>, message: String) {
    let handle_for_update = handle.clone();
    handle_for_update.update(move |state, tx| {
        crate::web_bridge::apply_native_error(state, message);
        tx.instant();
        tx.request_urgent_frame();
    });
    handle.wake();
}

fn deliver_reply(
    handle: &AppHandle<UiState>,
    client: &Arc<Mutex<WebClient>>,
    web_id: u64,
    outcome: Result<Value, RpcError>,
) {
    let raw = match outcome {
        Ok(value) => json!({"id": web_id, "value": value}).to_string(),
        Err(error) => json!({"id": web_id, "error": error}).to_string(),
    };
    deliver_frame(handle, client, raw);
}

fn worker(mut host: NativeHost, handle: AppHandle<UiState>, client: Arc<Mutex<WebClient>>, rx: mpsc::Receiver<WorkerCommand>) {
    let mut applied_events = host.session().events().len();
    // Start the desktop service and announce the native renderer, matching the
    // Electron shell's hello -> start -> domReady lifecycle.
    let started = host
        .send("native-bridge-start", "desktop/start", json!({}))
        .and_then(|_| host.wait("native-bridge-start"));
    if let Err(error) = started {
        deliver_error(&handle, format!("Desktop host start failed: {error}"));
        return;
    }
    let dom_ready = host
        .send("native-bridge-dom-ready", "desktop/domReady", json!({}))
        .and_then(|_| host.wait("native-bridge-dom-ready"));
    if let Err(error) = dom_ready {
        deliver_error(&handle, format!("Desktop host domReady failed: {error}"));
        return;
    }
    // A fresh desktop home has no open runtime tab. Electron's shell ensures a
    // blank surface before the first page render; do the same so session-bound
    // commands (settings, terminal, workspace diff, send) have a real target.
    let runtime = host.call_desktop("native-bridge-runtime", "GetRuntimeStateSnapshot", json!([]));
    let has_open = runtime
        .as_ref()
        .ok()
        .and_then(|value| deepzora_host_client::web::parse_runtime_target(value, None).ok())
        .flatten()
        .is_some();
    if !has_open {
        let (scope, root) = blank_surface();
        if let Err(error) = host.call_desktop("native-bridge-blank", "EnsureBlankSurface", json!([scope, root])) {
            deliver_error(&handle, format!("Desktop host blank surface failed: {error}"));
            return;
        }
    }
    // Mark the transport connected before the UI thread can observe the
    // ready frame, otherwise the initial Version/Snapshot commands would race
    // and fail with "Web connection closed".
    if let Ok(shared) = bridge_slot().lock() {
        if let Some(existing) = shared.as_ref() {
            existing.connected.store(true, Ordering::SeqCst);
        }
    }
    deliver_frame(
        &handle,
        &client,
        json!({"ready": true, "protocolVersion": PROTOCOL_VERSION, "digest": CONTRACT_DIGEST}).to_string(),
    );
    let mut request_seq = 0u64;
    loop {
        match rx.recv_timeout(WORKER_TICK) {
            Ok(WorkerCommand::Request { web_id, method, args }) => {
                request_seq += 1;
                let rpc_id = format!("native-bridge-{request_seq}");
                let outcome = host.call_desktop_rpc(&rpc_id, &method, Value::Array(args));
                if let Ok(guard) = bridge_slot().lock() {
                    if let Some(shared) = guard.as_ref() {
                        shared.requests.fetch_add(1, Ordering::SeqCst);
                        if outcome.is_err() {
                            shared.errors.fetch_add(1, Ordering::SeqCst);
                        }
                    }
                }
                deliver_reply(&handle, &client, web_id, outcome);
            }
            Ok(WorkerCommand::Shutdown { done }) => {
                let report = host.shutdown("native-bridge-shutdown").map(|(shutdown, exit_code, stderr)| NativeShutdown {
                    shutdown,
                    exit_code,
                    stderr,
                });
                let _ = done.send(report);
                return;
            }
            Err(RecvTimeoutError::Timeout) => {
                if let Err(error) = host.drain() {
                    deliver_error(&handle, format!("Desktop host read failed: {error}"));
                }
            }
            Err(RecvTimeoutError::Disconnected) => {
                let _ = host.shutdown("native-bridge-shutdown");
                return;
            }
        }
        let events = host.session().events();
        while applied_events < events.len() {
            let event = &events[applied_events];
            applied_events += 1;
            if let Ok(guard) = bridge_slot().lock() {
                if let Some(shared) = guard.as_ref() {
                    shared.events.fetch_add(1, Ordering::SeqCst);
                }
            }
            let raw = json!({"event": event.name, "args": event.args}).to_string();
            deliver_frame(&handle, &client, raw);
        }
    }
}

fn spawn_worker(handle: AppHandle<UiState>, host: NativeHost) -> Result<Arc<Shared>, String> {
    let mut slot = bridge_slot().lock().map_err(|_| "native bridge lock poisoned".to_string())?;
    if slot.is_some() {
        return Err("native bridge already installed".to_string());
    }
    let (tx, rx) = mpsc::channel();
    let shared = Arc::new(Shared {
        sender: Mutex::new(tx),
        active_tab: Mutex::new(String::new()),
        connected: AtomicBool::new(false),
        worker: Mutex::new(None),
        requests: AtomicU64::new(0),
        events: AtomicU64::new(0),
        errors: AtomicU64::new(0),
    });
    let client = Arc::new(Mutex::new(WebClient::new()));
    let worker_handle = handle.clone();
    let join = thread::spawn(move || worker(host, worker_handle, client, rx));
    *shared.worker.lock().unwrap_or_else(|e| e.into_inner()) = Some(join);
    *slot = Some(shared);
    Ok(slot.as_ref().cloned().unwrap())
}

/// Installs an already-handshaked NativeHost as the shared workbench transport.
pub fn install_native_host(handle: AppHandle<UiState>, host: NativeHost) -> Result<(), String> {
    spawn_worker(handle, host).map(|_| ())
}

/// Starts a native host from environment configuration. Used when the shared
/// UI is launched without an explicit shell bootstrap.
pub fn start_from_env(handle: AppHandle<UiState>) {
    let Ok(binary) = env::var("DEEPZORA_HOST_BIN") else {
        deliver_error(
            &handle,
            "Native host binary is not configured (set DEEPZORA_HOST_BIN)".to_string(),
        );
        return;
    };
    let home = env::var("DEEPZORA_HOME").unwrap_or_default();
    let failure_handle = handle.clone();
    thread::spawn(move || {
        match NativeHost::start(&binary, &home) {
            Ok((host, _hello)) => {
                if let Err(error) = install_native_host(handle.clone(), host) {
                    deliver_error(&handle, format!("Native bridge install failed: {error}"));
                }
            }
            Err(error) => deliver_error(&failure_handle, format!("Native host connect failed: {error}")),
        }
    });
}

/// Returns whether a native host transport is installed.
pub fn native_connected() -> bool {
    shared().is_some()
}

/// Asks the native host to shut down and joins the bridge worker.
pub fn shutdown_native_host() -> Result<NativeShutdown, String> {
    let shared = {
        let mut slot = bridge_slot().lock().map_err(|_| "native bridge lock poisoned".to_string())?;
        slot.take().ok_or_else(|| "native bridge is not running".to_string())?
    };
    shared.connected.store(false, Ordering::SeqCst);
    let (done_tx, done_rx) = mpsc::channel();
    let send_result = shared
        .sender
        .lock()
        .map_err(|_| "native bridge sender poisoned".to_string())?
        .send(WorkerCommand::Shutdown { done: done_tx });
    if let Err(error) = send_result {
        return Err(format!("native bridge worker is not running: {error}"));
    }
    let report = done_rx
        .recv_timeout(Duration::from_secs(15))
        .map_err(|_| "native host shutdown timed out".to_string())?;
    if let Some(join) = shared.worker.lock().unwrap_or_else(|e| e.into_inner()).take() {
        let _ = join.join();
    }
    report
}

/// Counters for bridge integration evidence.
pub fn stats() -> Value {
    match bridge_slot().lock().ok().and_then(|guard| guard.as_ref().cloned()) {
        Some(shared) => json!({
            "connected": shared.connected.load(Ordering::SeqCst),
            "requests": shared.requests.load(Ordering::SeqCst),
            "events": shared.events.load(Ordering::SeqCst),
            "errors": shared.errors.load(Ordering::SeqCst),
        }),
        None => json!({"connected": false, "requests": 0, "events": 0, "errors": 0}),
    }
}

pub(crate) mod js {
    use super::*;

    fn active_tab() -> Option<String> {
        let shared = shared()?;
        let tab = shared.active_tab.lock().ok()?.clone();
        if tab.is_empty() { None } else { Some(tab) }
    }

    fn request(shared: &Arc<Shared>, method: &str, args: Vec<Value>) -> u32 {
        let web_id = NEXT_WEB_ID.fetch_add(1, Ordering::SeqCst);
        let sent = shared
            .sender
            .lock()
            .map(|sender| {
                sender
                    .send(WorkerCommand::Request {
                        web_id,
                        method: method.to_string(),
                        args,
                    })
                    .is_ok()
            })
            .unwrap_or(false);
        if sent { web_id as u32 } else { 0 }
    }

    fn request_if_connected(method: &str, args: Vec<Value>) -> u32 {
        let Some(shared) = shared() else {
            return 0;
        };
        request(&shared, method, args)
    }

    fn request_with_tab(method: &str, mut args: Vec<Value>) -> u32 {
        let Some(shared) = shared() else {
            return 0;
        };
        let Some(tab) = active_tab() else {
            return 0;
        };
        let mut all = vec![Value::String(tab)];
        all.append(&mut args);
        drop(args);
        request(&shared, method, all)
    }

    pub(crate) fn js_send(payload: &str) -> bool {
        let Some(shared) = shared() else {
            return false;
        };
        let Ok(value) = serde_json::from_str::<Value>(payload) else {
            return false;
        };
        let Some(web_id) = value.get("id").and_then(Value::as_u64) else {
            return false;
        };
        let Some(method) = value.get("method").and_then(Value::as_str) else {
            return false;
        };
        let args = value
            .get("args")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        shared
            .sender
            .lock()
            .map(|sender| {
                sender
                    .send(WorkerCommand::Request {
                        web_id,
                        method: method.to_string(),
                        args,
                    })
                    .is_ok()
            })
            .unwrap_or(false)
    }

    pub(crate) fn js_set_active_tab(tab_id: &str) {
        if let Ok(guard) = bridge_slot().lock() {
            if let Some(shared) = guard.as_ref() {
                if let Ok(mut active) = shared.active_tab.lock() {
                    *active = if tab_id.is_empty() { String::new() } else { tab_id.to_string() };
                }
            }
        }
    }

    pub(crate) fn js_invoke_extension_action(tab_id: &str, name: &str, args_json: &str) -> u32 {
        let Some(shared) = shared() else {
            return 0;
        };
        let Ok(args) = serde_json::from_str::<Value>(args_json) else {
            return 0;
        };
        let target = if tab_id.is_empty() {
            active_tab().unwrap_or_default()
        } else {
            tab_id.to_string()
        };
        request(&shared, "InvokeExtensionAction", vec![json!(target), json!(name), args])
    }

    pub(crate) fn js_submit_message(input: &str) -> bool {
        let Some(shared) = shared() else {
            return false;
        };
        let Some(tab) = active_tab() else {
            return false;
        };
        let web_id = NEXT_WEB_ID.fetch_add(1, Ordering::SeqCst);
        shared
            .sender
            .lock()
            .map(|sender| {
                sender
                    .send(WorkerCommand::Request {
                        web_id,
                        method: "SubmitToTabWithID".to_string(),
                        args: vec![json!(tab), json!(input), json!(format!("rust-web-{web_id}"))],
                    })
                    .is_ok()
            })
            .unwrap_or(false)
    }

    pub(crate) fn js_load_older_history(session_id: &str, cursor: &str) -> u32 {
        if session_id.is_empty() {
            return 0;
        }
        request_if_connected(
            "ReadSessionHistory",
            vec![json!({"hostId": "local", "sessionId": session_id}), json!(cursor), json!(32)],
        )
    }

    pub(crate) fn js_select_session(session_id: &str) -> u32 {
        if session_id.is_empty() {
            return 0;
        }
        request_if_connected(
            "ReadSessionHistory",
            vec![json!({"hostId": "local", "sessionId": session_id}), json!(""), json!(32)],
        )
    }

    pub(crate) fn js_new_session(tab_id: &str) -> u32 {
        if tab_id.is_empty() {
            return 0;
        }
        request_if_connected("NewSessionForTab", vec![json!(tab_id)])
    }

    pub(crate) fn js_runtime_state() -> u32 {
        request_if_connected("GetRuntimeStateSnapshot", vec![])
    }

    pub(crate) fn js_workspace_snapshot() -> u32 {
        request_if_connected("GetWorkspaceSnapshot", vec![])
    }

    pub(crate) fn js_workspace_changes() -> u32 {
        request_with_tab("WorkspaceChanges", vec![])
    }

    pub(crate) fn js_workspace_change_detail(path: &str) -> u32 {
        request_with_tab("WorkspaceChangeDetail", vec![json!(path)])
    }

    pub(crate) fn js_settings() -> u32 {
        if active_tab().is_none() {
            return 0;
        }
        request_if_connected("Settings", vec![])
    }

    pub(crate) fn js_check_update(channel: &str) -> u32 {
        request_if_connected("CheckUpdate", vec![json!(channel)])
    }

    pub(crate) fn js_plugins() -> u32 {
        request_if_connected("Plugins", vec![])
    }

    pub(crate) fn js_modules() -> u32 {
        request_if_connected("Modules", vec![])
    }

    pub(crate) fn js_extension_actions(tab_id: &str) -> u32 {
        let target = if tab_id.is_empty() {
            active_tab().unwrap_or_default()
        } else {
            tab_id.to_string()
        };
        request_if_connected("ExtensionActions", vec![json!(target)])
    }

    pub(crate) fn js_discover_official_plugins(source: &str) -> u32 {
        request_if_connected("DiscoverOfficialPlugins", vec![json!(source)])
    }

    pub(crate) fn js_plan_official_plugin(source: &str, plugin_id: &str, version: &str) -> u32 {
        request_if_connected(
            "PlanOfficialPlugin",
            vec![json!(source), json!(plugin_id), json!(version), json!(false), json!(false)],
        )
    }

    pub(crate) fn js_install_official_plugin(source: &str, plugin_id: &str, plan_id: &str, version: &str) -> u32 {
        request_if_connected(
            "InstallOfficialPlugin",
            vec![json!(source), json!(plugin_id), json!(plan_id), json!(version), json!(false), json!(false)],
        )
    }

    pub(crate) fn js_plan_plugin_install(source: &str) -> u32 {
        request_if_connected("PlanPluginInstall", vec![json!(source), json!({"dryRun": true})])
    }

    pub(crate) fn js_install_plugin(source: &str, plan_id: &str) -> u32 {
        request_if_connected(
            "InstallPlugin",
            vec![json!(source), json!({"dryRun": false, "planId": plan_id})],
        )
    }

    pub(crate) fn js_mcp_marketplace(query: &str) -> u32 {
        request_if_connected("MCPMarketplace", vec![json!(query)])
    }

    pub(crate) fn js_mcp_marketplace_resolve(registry_name: &str) -> u32 {
        request_if_connected("MCPMarketplaceResolve", vec![json!(registry_name)])
    }

    pub(crate) fn js_mcp_servers() -> u32 {
        request_if_connected("MCPServers", vec![])
    }

    pub(crate) fn js_set_mcp_server_enabled(name: &str, enabled: bool) -> u32 {
        request_if_connected("SetMCPServerEnabled", vec![json!(name), json!(enabled)])
    }

    pub(crate) fn js_reconnect_mcp_server(name: &str) -> u32 {
        request_if_connected("ReconnectMCPServer", vec![json!(name)])
    }

    pub(crate) fn js_remove_mcp_server(name: &str) -> u32 {
        request_if_connected("RemoveMCPServer", vec![json!(name)])
    }

    pub(super) fn parse_string_list(value: &str) -> Vec<String> {
        serde_json::from_str::<Value>(value)
            .ok()
            .and_then(|parsed| parsed.as_array().cloned())
            .map(|items| items.into_iter().map(|item| item.as_str().unwrap_or_default().to_string()).collect())
            .unwrap_or_default()
    }

    pub(super) fn parse_string_map(value: &str) -> Value {
        let Ok(parsed) = serde_json::from_str::<Value>(value) else {
            return Value::Null;
        };
        let Some(object) = parsed.as_object() else {
            return Value::Null;
        };
        let mut out = serde_json::Map::new();
        for (key, item) in object {
            out.insert(key.clone(), Value::String(item.as_str().unwrap_or_default().to_string()));
        }
        Value::Object(out)
    }

    fn mcp_server_value(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> Value {
        json!({
            "name": name,
            "transport": transport,
            "command": command,
            "args": parse_string_list(args_json),
            "url": url,
            "env": parse_string_map(env_json),
            "headers": parse_string_map(headers_json),
        })
    }

    pub(crate) fn js_install_mcp_server(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> u32 {
        request_if_connected(
            "InstallMCPServer",
            vec![mcp_server_value(name, transport, command, args_json, url, env_json, headers_json)],
        )
    }

    pub(crate) fn js_update_mcp_server(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> u32 {
        request_if_connected(
            "UpdateMCPServer",
            vec![
                json!(name),
                mcp_server_value(name, transport, command, args_json, url, env_json, headers_json),
            ],
        )
    }

    pub(crate) fn js_clear_mcp_server_auth(name: &str) -> u32 {
        request_if_connected("ClearMCPServerAuthentication", vec![json!(name)])
    }

    pub(crate) fn js_authenticate_mcp_server(name: &str) -> u32 {
        request_if_connected("AuthenticateMCPServer", vec![json!(name)])
    }

    pub(crate) fn js_set_plugin_enabled(name: &str, enabled: bool) -> u32 {
        request_if_connected("SetPluginEnabled", vec![json!(name), json!(enabled)])
    }

    pub(crate) fn js_remove_plugin(name: &str) -> u32 {
        request_if_connected("RemovePlugin", vec![json!(name)])
    }

    pub(crate) fn js_apply_model_default(reference: &str, fingerprint: &str) -> u32 {
        let Some(shared) = shared() else {
            return 0;
        };
        if active_tab().is_none() {
            return 0;
        }
        let web_id = NEXT_WEB_ID.fetch_add(1, Ordering::SeqCst);
        let sent = shared
            .sender
            .lock()
            .map(|sender| {
                sender
                    .send(WorkerCommand::Request {
                        web_id,
                        method: "ApplyModelSettings".to_string(),
                        args: vec![json!({
                            "kind": "preference",
                            "requestId": format!("rust-web-model-{web_id}"),
                            "expectedFingerprint": fingerprint,
                            "field": "default",
                            "ref": reference,
                        })],
                    })
                    .is_ok()
            })
            .unwrap_or(false);
        if sent { web_id as u32 } else { 0 }
    }

    pub(crate) fn js_set_default_tool_approval_mode(mode: &str) -> u32 {
        if active_tab().is_none() {
            return 0;
        }
        request_if_connected("SetDefaultToolApprovalMode", vec![json!(mode)])
    }

    pub(crate) fn js_set_desktop_appearance(theme: &str, style: &str) -> u32 {
        if active_tab().is_none() {
            return 0;
        }
        request_if_connected("SetDesktopAppearance", vec![json!(theme), json!(style)])
    }

    pub(crate) fn js_terminal_workspace() -> u32 {
        request_with_tab("TerminalWorkspaceForTab", vec![])
    }

    pub(crate) fn js_create_terminal(shell_id: &str) -> u32 {
        request_with_tab("CreateTerminalForTab", vec![json!("."), json!(shell_id)])
    }

    pub(crate) fn js_write_terminal(session_id: &str, data: &str) -> u32 {
        request_with_tab("WriteTerminalForTab", vec![json!(session_id), json!(data)])
    }

    pub(crate) fn js_terminal_output(session_id: &str) -> u32 {
        request_with_tab("TerminalOutputForTab", vec![json!(session_id)])
    }

    pub(crate) fn js_close_terminal(session_id: &str) -> u32 {
        request_with_tab("CloseTerminalForTab", vec![json!(session_id)])
    }

    pub(crate) fn js_run_shell_command(command: &str) -> u32 {
        request_with_tab("RunShellForTab", vec![json!(command)])
    }

    pub(crate) fn js_cancel_turn() -> u32 {
        request_with_tab("CancelSessionForTab", vec![])
    }

    fn resolve_with_tab(prompt_id: &str, turn_id: &str, runtime_epoch: &str, kind: &str, answer: Value) -> bool {
        let Some(shared) = shared() else {
            return false;
        };
        let Some(tab) = active_tab() else {
            return false;
        };
        let web_id = NEXT_WEB_ID.fetch_add(1, Ordering::SeqCst);
        shared
            .sender
            .lock()
            .map(|sender| {
                sender
                    .send(WorkerCommand::Request {
                        web_id,
                        method: "ResolvePromptForTab".to_string(),
                        args: vec![
                            json!(tab),
                            json!(prompt_id),
                            json!(turn_id),
                            json!(runtime_epoch),
                            json!(kind),
                            answer,
                        ],
                    })
                    .is_ok()
            })
            .unwrap_or(false)
    }

    pub(crate) fn js_resolve_prompt(prompt_id: &str, turn_id: &str, runtime_epoch: &str, kind: &str, allow: bool, session_wide: bool) -> bool {
        resolve_with_tab(prompt_id, turn_id, runtime_epoch, kind, json!({"allow": allow, "session": session_wide}))
    }

    pub(crate) fn js_resolve_ask(prompt_id: &str, turn_id: &str, runtime_epoch: &str, kind: &str, questions_json: &str) -> bool {
        let Ok(questions) = serde_json::from_str::<Value>(questions_json) else {
            return false;
        };
        if !questions.is_array() {
            return false;
        }
        resolve_with_tab(prompt_id, turn_id, runtime_epoch, kind, json!({"questions": questions}))
    }

    pub(crate) fn js_resolve_mcp(prompt_id: &str, turn_id: &str, runtime_epoch: &str, kind: &str, action: &str, content_json: &str) -> bool {
        let content = if content_json.is_empty() {
            Value::Null
        } else {
            match serde_json::from_str::<Value>(content_json) {
                Ok(value) => value,
                Err(_) => return false,
            }
        };
        resolve_with_tab(prompt_id, turn_id, runtime_epoch, kind, json!({"action": action, "content": content}))
    }

    pub(crate) fn js_close() {}

    pub(crate) fn js_reload() {}
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_string_map_matches_js_behavior() {
        assert_eq!(js::parse_string_map("{\"A\":\"1\"}"), json!({"A": "1"}));
        assert_eq!(js::parse_string_map("not json"), Value::Null);
        assert_eq!(js::parse_string_map("[1]"), Value::Null);
        assert_eq!(js::parse_string_list("[\"a\",\"b\"]"), vec!["a".to_string(), "b".to_string()]);
        assert!(js::parse_string_list("{}").is_empty());
    }
}
