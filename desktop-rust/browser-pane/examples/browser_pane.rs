//! Minimal Rune window displaying live sidecar frames through NativeSurface.
//!
//! Usage:
//!   browser_pane --self-test <engine-binary> <socket-path>
//!   browser_pane --window-smoke <engine-binary> <socket-path>
//!   browser_pane <engine-binary> <socket-path> [url]
#![forbid(unsafe_code)]

use std::env;
use std::path::Path;
use std::process::ExitCode;
use std::sync::Arc;
use std::thread;
use std::time::{Duration, Instant};

use browser_pane::{BrowserError, BrowserPane, BrowserStatus};
use rune::{Runtime, Tx};
use serde_json::{Value, json};

const FRAME_DT: f64 = 1.0 / 60.0;
const PANE_WIDTH: u32 = 480;
const PANE_HEIGHT: u32 = 320;
const INITIAL_URL: &str = "https://deepzora.test/docs";
const SECOND_URL: &str = "https://deepzora.test/second";
const CEF_SECOND_BG_RGBA: [u8; 4] = [244, 236, 228, 255];

struct BrowserApp {
    pane: Arc<BrowserPane>,
    tab_id: String,
    hover: (f32, f32),
    pointer_moves: u64,
    clicks_sent: u64,
}

fn placeholder_state() -> BrowserApp {
    panic!("BrowserApp state is provided by App::init");
}

fn view(state: &BrowserApp, _cx: &mut rune::Cx<BrowserApp>) -> rune::El {
    rune::el()
        .key("browser-root")
        .w_full()
        .h_full()
        .fill(rune::Color::BLACK)
        .child(
            rune::el()
                .key("browser-surface")
                .w_full()
                .h_full()
                .native_surface(state.pane.surface(), rune::SurfaceFit::Fill)
                .on_pointer_move_local(|state: &mut BrowserApp, event, _tx| {
                    state.hover = (event.x, event.y);
                    state.pointer_moves += 1;
                    let _ = state.pane.pointer_move(&state.tab_id, event.x, event.y);
                })
                .on_press(|state: &mut BrowserApp, _tx: &mut Tx| {
                    state.clicks_sent += 1;
                    let (x, y) = state.hover;
                    let _ = state.pane.pointer_click(&state.tab_id, x, y);
                }),
        )
}

fn pump(rt: &mut Runtime<BrowserApp>, rendered: &mut u32) {
    rt.frame(FRAME_DT);
    *rendered += 1;
    thread::sleep(Duration::from_millis(4));
}

fn wait_for_frames(
    rt: &mut Runtime<BrowserApp>,
    pane: &BrowserPane,
    min_frames: u64,
    timeout: Duration,
    rendered: &mut u32,
) -> Result<(), String> {
    let deadline = Instant::now() + timeout;
    loop {
        pump(rt, rendered);
        let status = pane.status();
        if status.frames >= min_frames && status.last_error.is_none() {
            return Ok(());
        }
        if Instant::now() >= deadline {
            return Err(format!(
                "timed out waiting for frame {min_frames}; status={status:?}"
            ));
        }
    }
}

fn surface_summary(pane: &BrowserPane) -> Value {
    let status = pane.status();
    let latest = pane.surface().latest();
    json!({
        "frames": status.frames,
        "lastSeq": status.last_seq,
        "lastFrameBytes": status.last_frame_bytes,
        "lastFrameHash": status.last_frame_hash,
        "lastError": status.last_error,
        "latestId": latest.as_ref().map(|frame| frame.id),
        "latestSize": latest.as_ref().map(|frame| frame.size),
        "latestFormat": latest.as_ref().map(|frame| format!("{:?}", frame.format)),
        "samples": status.last_frame.as_ref().map(|frame| json!({
            "width": frame.width,
            "height": frame.height,
            "chrome": frame.chrome,
            "background": frame.background,
            "button": frame.button,
        })),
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

fn launch_state(
    engine: &Path,
    socket: &Path,
) -> Result<(Arc<BrowserPane>, browser_pane::TabInfo), String> {
    let pane = Arc::new(BrowserPane::launch(engine, socket).map_err(|error| error.to_string())?);
    let tab = pane
        .open(INITIAL_URL, PANE_WIDTH, PANE_HEIGHT)
        .map_err(|error| error.to_string())?;
    pane.wait_for_frames(1, Duration::from_secs(20))
        .map_err(|error| error.to_string())?;
    Ok((pane, tab))
}

fn run_self_test(engine: &Path, socket: &Path) -> Result<Value, String> {
    let (pane, tab) = launch_state(engine, socket)?;
    let engine_info = pane.engine_info().clone();
    let is_synthetic = engine_info.backend == "synthetic-windowless";
    let tab_id = tab.tab_id.clone();
    let frames_before_rune = pane.status().frames;
    let state = BrowserApp {
        pane: Arc::clone(&pane),
        tab_id: tab_id.clone(),
        hover: (0.0, 0.0),
        pointer_moves: 0,
        clicks_sent: 0,
    };
    let spec = rune::AppSpec::new(
        "Deepzora Browser Pane",
        (PANE_WIDTH as f32, PANE_HEIGHT as f32),
        placeholder_state,
        view,
    );
    let app = rune::App::new(spec).init(move || state);
    let handle = app.handle();
    {
        let wake_handle = handle.clone();
        pane.set_wake_hook(move || {
            let handle = wake_handle.clone();
            handle.update(|_state: &mut BrowserApp, tx: &mut Tx| {
                tx.request_urgent_frame();
                tx.instant();
            });
            handle.wake();
        });
    }
    let mut rt = app.headless_runtime(
        (PANE_WIDTH as f32, PANE_HEIGHT as f32),
        rune::Env {
            system_dark: true,
            scale: 1.0,
        },
    );
    let mut rendered = 0u32;
    for _ in 0..3 {
        pump(&mut rt, &mut rendered);
    }
    let surface_key = pane.surface().key();
    let rune_surface = json!({
        "foundElement": rt.find("browser-surface").is_some(),
        "registeredSurfaces": rt.surfaces.len(),
        "matchesPaneSurface": rt.surfaces.iter().any(|surface| surface.surface.key() == surface_key),
    });
    let surface_initial = surface_summary(&pane);
    let snapshot_initial = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;

    // Rune pointer events -> on_pointer_move_local/on_press -> sidecar input.
    let frames_before_click = pane.status().frames;
    rt.pointer_move(100.0, 130.0);
    pump(&mut rt, &mut rendered);
    rt.pointer_down(100.0, 130.0);
    pump(&mut rt, &mut rendered);
    rt.pointer_up(100.0, 130.0);
    pump(&mut rt, &mut rendered);
    let rune_input = json!({
        "pointerMoves": rt.state.pointer_moves,
        "clicksSent": rt.state.clicks_sent,
        "hover": [rt.state.hover.0, rt.state.hover.1],
    });
    let snapshot_after_click = if is_synthetic {
        let deadline = Instant::now() + Duration::from_secs(5);
        loop {
            pump(&mut rt, &mut rendered);
            let snapshot = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;
            if snapshot.get("clicks").and_then(Value::as_u64) == Some(1) {
                break snapshot;
            }
            if Instant::now() >= deadline {
                return Err(format!(
                    "Rune pointer click did not reach sidecar: rune_input={rune_input} snapshot={snapshot}"
                ));
            }
        }
    } else {
        wait_for_frames(
            &mut rt,
            &pane,
            frames_before_click + 1,
            Duration::from_secs(10),
            &mut rendered,
        )?;
        let deadline = Instant::now() + Duration::from_secs(3);
        loop {
            pump(&mut rt, &mut rendered);
            let snapshot = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;
            if snapshot
                .get("title")
                .and_then(Value::as_str)
                .is_some_and(|title| title.contains("Clicked"))
                || Instant::now() >= deadline
            {
                break snapshot;
            }
        }
    };
    if is_synthetic {
        wait_for_frames(
            &mut rt,
            &pane,
            frames_before_click + 2,
            Duration::from_secs(5),
            &mut rendered,
        )?;
    }
    for _ in 0..3 {
        pump(&mut rt, &mut rendered);
    }
    let surface_after_click = surface_summary(&pane);

    let frames_before_text = pane.status().frames;
    pane.type_text(&tab_id, "hello").map_err(|error| error.to_string())?;
    if is_synthetic {
        pane.wait_for_frames(frames_before_text + 1, Duration::from_secs(5))
            .map_err(|error| error.to_string())?;
    } else {
        for _ in 0..10 {
            pump(&mut rt, &mut rendered);
        }
    }
    let snapshot_text = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;

    let frames_before_nav = pane.status().frames;
    pane.navigate(&tab_id, SECOND_URL).map_err(|error| error.to_string())?;
    if is_synthetic {
        pane.wait_for_frames(frames_before_nav + 1, Duration::from_secs(5))
            .map_err(|error| error.to_string())?;
    } else {
        let deadline = Instant::now() + Duration::from_secs(10);
        loop {
            pump(&mut rt, &mut rendered);
            let snapshot = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;
            let second_painted = pane
                .status()
                .last_frame
                .as_ref()
                .is_some_and(|frame| frame.background == CEF_SECOND_BG_RGBA);
            if snapshot.get("url").and_then(Value::as_str) == Some(SECOND_URL)
                && snapshot
                    .get("title")
                    .and_then(Value::as_str)
                    .is_some_and(|title| title.contains("Second"))
                && pane.status().frames > frames_before_nav
                && second_painted
            {
                break;
            }
            if Instant::now() >= deadline {
                return Err(format!("CEF navigate did not repaint: snapshot={snapshot} status={:?}", pane.status()));
            }
        }
    }
    for _ in 0..3 {
        pump(&mut rt, &mut rendered);
    }
    let surface_navigate = surface_summary(&pane);
    let snapshot_navigate = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;

    let frames_before_resize = pane.status().frames;
    pane.resize(&tab_id, 640, 400).map_err(|error| error.to_string())?;
    pane.wait_for_frames(frames_before_resize + 1, Duration::from_secs(10))
        .map_err(|error| error.to_string())?;
    let snapshot_resize = pane.snapshot(&tab_id).map_err(|error| error.to_string())?;
    let surface_resize = surface_summary(&pane);

    let invalid_url = match pane.navigate(&tab_id, "file:///etc/passwd") {
        Err(BrowserError::Rpc { code, message }) => json!({"rejected": true, "code": code, "message": message}),
        Ok(value) => json!({"rejected": false, "value": value}),
        Err(error) => json!({"rejected": false, "error": error.to_string()}),
    };
    let close = pane.close_tab(&tab_id).map_err(|error| error.to_string())?;
    let shutdown = pane.shutdown().map_err(|error| error.to_string())?;
    drop(rt);
    Ok(json!({
        "ok": true,
        "clientPid": std::process::id(),
        "engine": {
            "protocolVersion": engine_info.protocol_version,
            "engine": engine_info.engine,
            "backend": engine_info.backend,
            "pid": engine_info.pid,
            "socket": engine_info.socket,
        },
        "tab": {
            "tabId": tab.tab_id,
            "url": tab.url,
            "title": tab.title,
            "width": tab.width,
            "height": tab.height,
        },
        "renderedRuneFrames": rendered,
        "framesBeforeRune": frames_before_rune,
        "runeSurface": rune_surface,
        "snapshotInitial": snapshot_initial,
        "surfaceInitial": surface_initial,
        "runeInput": rune_input,
        "snapshotAfterClick": snapshot_after_click,
        "surfaceAfterClick": surface_after_click,
        "snapshotText": snapshot_text,
        "snapshotNavigate": snapshot_navigate,
        "surfaceNavigate": surface_navigate,
        "snapshotResize": snapshot_resize,
        "surfaceResize": surface_resize,
        "invalidUrl": invalid_url,
        "close": close,
        "shutdown": {
            "completed": shutdown.completed,
            "exitCode": shutdown.exit_code,
            "killed": shutdown.killed,
            "stderr": shutdown.stderr,
        },
    }))
}

fn run_window(engine: &Path, socket: &Path, smoke: bool, url: &str) -> Result<(), String> {
    let pane = Arc::new(BrowserPane::launch(engine, socket).map_err(|error| error.to_string())?);
    let tab = pane
        .open(url, PANE_WIDTH, PANE_HEIGHT)
        .map_err(|error| error.to_string())?;
    let tab_id = tab.tab_id.clone();
    let state = BrowserApp {
        pane: Arc::clone(&pane),
        tab_id,
        hover: (0.0, 0.0),
        pointer_moves: 0,
        clicks_sent: 0,
    };
    let spec = rune::AppSpec::new("Deepzora Browser Pane", (960.0, 600.0), placeholder_state, view);
    let app = rune::App::new(spec).init(move || state);
    let handle = app.handle();
    let ready_handle = handle.clone();
    let ready_pane = Arc::clone(&pane);
    let app = app.on_ready(move |_| {
        let wake_handle = ready_handle.clone();
        ready_pane.set_wake_hook(move || {
            let handle = wake_handle.clone();
            handle.update(|_state: &mut BrowserApp, tx: &mut Tx| {
                tx.request_urgent_frame();
                tx.instant();
            });
            handle.wake();
        });
        if smoke {
            let quit_handle = ready_handle.clone();
            let smoke_pane = Arc::clone(&ready_pane);
            thread::spawn(move || {
                let deadline = Instant::now() + Duration::from_secs(15);
                loop {
                    if smoke_pane.status().frames >= 1 || Instant::now() >= deadline {
                        break;
                    }
                    thread::sleep(Duration::from_millis(50));
                }
                thread::sleep(Duration::from_millis(300));
                let status = smoke_pane.status();
                let report = smoke_pane.shutdown();
                let engine_info = smoke_pane.engine_info().clone();
                let (shutdown_completed, exit_code, killed, stderr) = match report {
                    Ok(report) => (report.completed, report.exit_code, report.killed, report.stderr),
                    Err(error) => (false, None, false, error.to_string()),
                };
                println!(
                    "{}",
                    json!({
                        "ok": status.frames >= 1 && shutdown_completed,
                        "mode": "window-smoke",
                        "clientPid": std::process::id(),
                        "enginePid": engine_info.pid,
                        "backend": engine_info.backend,
                        "status": status_json(&status),
                        "shutdown": {
                            "completed": shutdown_completed,
                            "exitCode": exit_code,
                            "killed": killed,
                            "stderr": stderr,
                        },
                    })
                );
                let _ = std::io::Write::flush(&mut std::io::stdout());
                quit_handle.quit();
            });
        }
    });
    app.run();
    // Rune may terminate the process from the window loop; the smoke path above
    // performs its shutdown and output before quitting. Interactive runs clean up
    // when the loop returns normally.
    if !smoke {
        let status = pane.status();
        let report = pane.shutdown().map_err(|error| error.to_string())?;
        let engine_info = pane.engine_info().clone();
        println!(
            "{}",
            json!({
                "ok": report.completed,
                "mode": "window",
                "clientPid": std::process::id(),
                "enginePid": engine_info.pid,
                "backend": engine_info.backend,
                "status": status_json(&status),
                "shutdown": {
                    "completed": report.completed,
                    "exitCode": report.exit_code,
                    "killed": report.killed,
                    "stderr": report.stderr,
                },
            })
        );
    }
    Ok(())
}

fn main() -> ExitCode {
    let args: Vec<String> = env::args().skip(1).collect();
    let result: Result<Value, String> = match args.as_slice() {
        [mode, engine, socket] if mode == "--self-test" => run_self_test(Path::new(engine), Path::new(socket)),
        [mode, engine, socket] if mode == "--window-smoke" => {
            run_window(Path::new(engine), Path::new(socket), true, INITIAL_URL).map(|_| Value::Null)
        }
        [engine, socket] => {
            run_window(Path::new(engine), Path::new(socket), false, INITIAL_URL).map(|_| Value::Null)
        }
        [engine, socket, url] if !engine.starts_with('-') => {
            run_window(Path::new(engine), Path::new(socket), false, url).map(|_| Value::Null)
        }
        _ => {
            eprintln!("usage: browser_pane --self-test <engine-binary> <socket-path> | --window-smoke <engine-binary> <socket-path> | <engine-binary> <socket-path> [url]");
            return ExitCode::from(2);
        }
    };
    match result {
        Ok(summary) => {
            if !summary.is_null() {
                println!("{}", serde_json::to_string(&summary).unwrap_or_else(|_| "{}".into()));
            }
            ExitCode::SUCCESS
        }
        Err(error) => {
            eprintln!("browser pane failed: {error}");
            println!("{}", json!({"ok": false, "error": error}));
            ExitCode::from(1)
        }
    }
}
