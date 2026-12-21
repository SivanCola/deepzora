//! Deepzora native Rune desktop shell.
//!
//! Replaces the Electron main process: opens the real Rune window, starts the
//! Go desktop service over `--host-rpc`, routes every shared workbench action
//! through the native bridge and maps `host/*` reverse requests to real
//! platform window, dialog, tray, screen and external-link effects.
#![forbid(unsafe_code)]

use std::env;
use std::path::PathBuf;
use std::process::ExitCode;
use std::sync::mpsc;
use std::thread;
use std::time::{Duration, Instant};

use browser_pane::BrowserPane;
use browser_pane::host_calls::{BrowserHost, is_browser_host_method};
use deepzora_host_client::host_calls::HostCallError;
use deepzora_host_client::native::NativeHost;
use deepzora_workbench_ui::{
    ServiceConnection, UiState, install_native_host, native_bridge_stats, native_shell,
    set_blank_surface, set_notification_hook, shutdown_native_host, view,
};
use rune_notify::{Identity, Notification};
use serde_json::json;
use std::sync::{Arc, Mutex};

struct Options {
    host: Option<PathBuf>,
    home: PathBuf,
    workspace: Option<String>,
    browser_engine: Option<PathBuf>,
    smoke: bool,
    smoke_timeout: u64,
}

enum BrowserRoute {
    Ready(BrowserHost),
    Unavailable(String),
}

fn parse_args() -> Result<Options, String> {
    let mut host = env::var_os("DEEPZORA_HOST_BIN").map(PathBuf::from);
    let mut home = env::var_os("DEEPZORA_HOME")
        .map(PathBuf::from)
        .or_else(|| env::var_os("HOME").map(|value| PathBuf::from(value).join(".deepzora")))
        .unwrap_or_else(|| PathBuf::from(".deepzora"));
    let mut workspace: Option<String> = None;
    let mut browser_engine = env::var_os("DEEPZORA_BROWSER_ENGINE").map(PathBuf::from);
    let mut smoke = false;
    let mut smoke_timeout = 20u64;
    let mut args = env::args().skip(1);
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--host" => host = Some(PathBuf::from(args.next().ok_or("--host requires a path")?)),
            "--home" => home = PathBuf::from(args.next().ok_or("--home requires a path")?),
            "--workspace" => workspace = Some(args.next().ok_or("--workspace requires a path")?),
            "--browser-engine" => {
                browser_engine = Some(PathBuf::from(args.next().ok_or("--browser-engine requires a path")?))
            }
            "--smoke" => smoke = true,
            "--smoke-timeout" => {
                let value = args.next().ok_or("--smoke-timeout requires seconds")?;
                smoke_timeout = value.parse().map_err(|_| "invalid --smoke-timeout")?;
            }
            "--help" | "-h" => {
                println!("usage: deepzora-native [--host <host-rpc-binary>] [--home <dir>] [--workspace <dir>] [--browser-engine <engine-binary>] [--smoke] [--smoke-timeout <secs>]");
                std::process::exit(0);
            }
            other => return Err(format!("unknown argument {other}")),
        }
    }
    Ok(Options {
        host,
        home,
        workspace,
        browser_engine,
        smoke,
        smoke_timeout,
    })
}

fn discover_host() -> Option<PathBuf> {
    let exe = env::current_exe().ok()?;
    let dir = exe.parent()?;
    let candidates = [
        dir.join("deepzora-desktop"),
        dir.join("deepzora-desktop-service"),
        dir.join("../Resources/service/deepzora-desktop"),
        dir.join("../Resources/service/deepzora-desktop-service"),
        dir.join("../../Resources/service/deepzora-desktop"),
    ];
    candidates.into_iter().find(|path| path.is_file())
}

struct SmokeProbe {
    ready: bool,
    snapshot: serde_json::Value,
}

fn probe_state(handle: &rune::AppHandle<UiState>) -> Option<SmokeProbe> {
    let (done, waited) = mpsc::channel();
    handle.update(move |state: &mut UiState, tx: &mut rune::Tx| {
        let ready = matches!(&state.service, ServiceConnection::Ready { version: Some(_) })
            && !state.active_tab_id.is_empty();
        let snapshot = json!({
            "status": state.status,
            "workspaceSummary": state.workspace_summary,
            "activeTabId": state.active_tab_id,
            "workspaceSessions": state.workbench.session_order().len(),
            "selectedSession": state.workbench.active_session(),
            "surface": format!("{:?}", state.surface),
        });
        let _ = done.send(SmokeProbe { ready, snapshot });
        tx.instant();
    });
    handle.wake();
    waited.recv_timeout(Duration::from_secs(2)).ok()
}

fn main() -> ExitCode {
    let options = match parse_args() {
        Ok(options) => options,
        Err(error) => {
            eprintln!("{error}");
            return ExitCode::from(2);
        }
    };
    let host = match options.host.clone().or_else(discover_host) {
        Some(host) => host,
        None => {
            eprintln!("no Go desktop host binary found; pass --host <path> or set DEEPZORA_HOST_BIN");
            return ExitCode::from(2);
        }
    };
    if !host.is_file() {
        eprintln!("host binary does not exist: {}", host.display());
        return ExitCode::from(2);
    }
    let home = options.home.to_string_lossy().into_owned();
    let host_text = host.to_string_lossy().into_owned();
    let browser_engine = options.browser_engine.clone();
    if let Some(workspace) = options.workspace.as_deref() {
        set_blank_surface("project", workspace);
    }
    rune::set_app_id("com.deepzora.desktop");
    let _ = rune_notify::register(&Identity::new("com.deepzora.desktop", "Deepzora"));

    let spec = rune::AppSpec::new("Deepzora", (960.0, 760.0), UiState::default, view);
    let app = rune::App::new(spec);
    let handle = app.handle();
    let click_handle = handle.clone();
    rune_notify::on_click(move |_click| {
        click_handle.open();
    });
    set_notification_hook(|id, title, body| {
        let note = Notification::new(id, title).body(body);
        let _ = rune_notify::post(&note);
    });
    let reverse_calls: Arc<Mutex<Vec<serde_json::Value>>> = Arc::new(Mutex::new(Vec::new()));
    let reverse_log = Arc::clone(&reverse_calls);
    let ready_handle = handle.clone();
    let smoke = options.smoke;
    let smoke_timeout = options.smoke_timeout;
    let app = app
        .init(move || {
            let mut state = UiState::default();
            state.service = ServiceConnection::Connecting;
            state.status = "Connecting to Deepzora host".into();
            state.crash_recovery.pending = None;
            state
        })
        .on_ready(move |_| {
            let handle = ready_handle.clone();
            let host_text = host_text.clone();
            let home = home.clone();
            let browser_engine = browser_engine.clone();
            let reverse_log = Arc::clone(&reverse_log);
            let reverse_calls = Arc::clone(&reverse_calls);
            thread::spawn(move || {
                let fail = |handle: &rune::AppHandle<UiState>, message: String| {
                    let handle = handle.clone();
                    handle.update(move |state: &mut UiState, tx: &mut rune::Tx| {
                        state.status = format!("Native host failed: {message}");
                        state.service = ServiceConnection::Failed(message.clone());
                        tx.instant();
                    });
                    handle.wake();
                };
                match NativeHost::start(&host_text, &home) {
                    Ok((mut host, _hello)) => {
                        let mut browser_route = match browser_engine {
                            Some(path) if path.is_file() => {
                                let socket_root = if PathBuf::from("/tmp").is_dir() {
                                    PathBuf::from("/tmp")
                                } else {
                                    env::temp_dir()
                                };
                                let socket = socket_root.join(format!("deepzora-browser-{}.sock", std::process::id()));
                                match BrowserPane::launch(&path, &socket) {
                                    Ok(pane) => BrowserRoute::Ready(BrowserHost::new(Arc::new(pane))),
                                    Err(error) => BrowserRoute::Unavailable(format!(
                                        "launch {}: {error}",
                                        path.display()
                                    )),
                                }
                            }
                            Some(path) => BrowserRoute::Unavailable(format!(
                                "browser engine does not exist: {}",
                                path.display()
                            )),
                            None => BrowserRoute::Unavailable(
                                "no browser engine configured (--browser-engine or DEEPZORA_BROWSER_ENGINE)"
                                    .to_string(),
                            ),
                        };
                        let mut base_calls = native_shell::host_calls(handle.clone(), !smoke);
                        let log = Arc::clone(&reverse_log);
                        host.set_host_calls(move |method, params| {
                            let outcome = if is_browser_host_method(method) {
                                match &mut browser_route {
                                    BrowserRoute::Ready(browser) => browser.dispatch(method, params),
                                    BrowserRoute::Unavailable(reason) => Err(HostCallError::internal(format!(
                                        "browser engine unavailable: {reason}"
                                    ))),
                                }
                            } else {
                                base_calls(method, params)
                            };
                            if let Ok(mut entries) = log.lock() {
                                entries.push(json!({"method": method, "ok": outcome.is_ok()}));
                            }
                            outcome
                        });
                        if let Err(error) = install_native_host(handle.clone(), host) {
                            fail(&handle, format!("bridge install: {error}"));
                            return;
                        }
                        if smoke {
                            let deadline = Instant::now() + Duration::from_secs(smoke_timeout);
                            let mut last = None;
                            let mut ready = false;
                            loop {
                                if let Some(probe) = probe_state(&handle) {
                                    last = Some(probe.snapshot);
                                    if probe.ready {
                                        ready = true;
                                        break;
                                    }
                                }
                                if Instant::now() >= deadline {
                                    break;
                                }
                                thread::sleep(Duration::from_millis(100));
                            }
                            thread::sleep(Duration::from_millis(300));
                            let calls = reverse_calls.lock().map(|entries| entries.clone()).unwrap_or_default();
                            println!(
                                "{}",
                                json!({
                                    "ok": ready,
                                    "mode": "smoke",
                                    "state": last,
                                    "bridge": native_bridge_stats(),
                                    "reverseCalls": calls,
                                })
                            );
                            handle.quit();
                        }
                    }
                    Err(error) => fail(&handle, format!("connect host: {error}")),
                }
            });
        });
    app.run();
    match shutdown_native_host() {
        Ok(report) => {
            if !options.smoke {
                println!(
                    "{}",
                    json!({
                        "ok": true,
                        "mode": "interactive",
                        "shutdown": report.shutdown,
                        "hostExitCode": report.exit_code,
                        "bridge": native_bridge_stats(),
                    })
                );
            }
            ExitCode::SUCCESS
        }
        Err(error) => {
            if options.smoke {
                println!("{}", json!({"ok": false, "mode": "smoke", "error": error}));
            } else {
                eprintln!("shutdown host: {error}");
            }
            ExitCode::from(1)
        }
    }
}
