//! Minimal CEF windowless sidecar backend.
//!
//! Mirrors OpenCode's CEF sidecar path: a real Chromium Embedded Framework
//! windowless browser runs in this process, \`RenderHandler::on_paint\` streams
//! packed BGRA frames over the same AF_UNIX line protocol as the synthetic
//! prototype, and input commands drive \`BrowserHost::send_mouse_* / ime_* / key\`
//! APIs. The portable base64 paint transport is used here; the wire contract
//! leaves room for IOSurface / D3D11 shared-texture / dmabuf transports later.

use std::io::{BufRead, BufReader, Write};
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::{self, Sender};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

use base64::Engine as _;
use cef::rc::Rc as _;
use cef::{
    App, Browser, BrowserSettings, CefString, Client, DisplayHandler, ImplApp, ImplBrowser,
    ImplBrowserHost, ImplClient, ImplDisplayHandler, ImplFrame, ImplRenderHandler, MouseButtonType,
    MouseEvent, PaintElementType, Range, Rect, RenderHandler, ScreenInfo, Settings, WindowInfo,
    WrapApp, WrapClient, WrapDisplayHandler, WrapRenderHandler, api_hash, args,
    browser_host_create_browser_sync, do_message_loop_work, initialize, sys, wrap_app,
    wrap_client, wrap_display_handler, wrap_render_handler,
};
#[cfg(target_os = "macos")]
use cef::library_loader::LibraryLoader;
use serde_json::{Value, json};

use crate::page::normalize_url;

pub const BACKEND_NAME: &str = "cef-windowless";
const PROTOCOL_VERSION: i64 = 1;
const ENGINE_NAME: &str = "deepzora-browser-engine";
const TAB_ID: &str = "tab-1";

struct CefStatus {
    url: String,
    title: String,
    width: u32,
    height: u32,
    frames: u64,
    last_seq: u64,
}

struct CefShared {
    writer: Mutex<Option<UnixStream>>,
    view: Mutex<(i32, i32)>,
    frame_seq: AtomicU64,
    status: Mutex<CefStatus>,
    last_pixels: Mutex<Vec<u8>>,
}

fn send_line(stream: &mut UnixStream, value: &Value) -> std::io::Result<()> {
    let mut line = serde_json::to_string(value).map_err(std::io::Error::other)?;
    line.push('\n');
    stream.write_all(line.as_bytes())?;
    stream.flush()
}

fn send_event(shared: &CefShared, value: &Value) {
    let mut guard = shared.writer.lock().unwrap_or_else(|e| e.into_inner());
    if let Some(writer) = guard.as_mut() {
        let _ = send_line(writer, value);
    }
}

fn fixture_page(logical: &str) -> (String, String) {
    let (background, title, second) = if logical.contains("/second") {
        ("rgb(244,236,228)", "WP11 CEF Second", true)
    } else {
        ("rgb(232,245,236)", "WP11 CEF First", false)
    };
    let html = format!(
        "<!doctype html><html><head><meta charset=\"utf-8\"><title>{title}</title><style>\
         html,body{{margin:0;padding:0;width:100%;height:100%;background:{background};overflow:hidden}}\
         #bar{{position:absolute;left:0;top:0;width:100%;height:44px;background:rgb(28,32,40)}}\
         #btn{{position:absolute;left:32px;top:112px;width:176px;height:44px;border:0;background:rgb(37,99,235);color:#fff;font:14px sans-serif}}\
         #txt{{position:absolute;left:32px;top:176px;width:220px;height:30px}}\
         </style></head><body><div id=\"bar\"></div><button id=\"btn\">CLICK ME</button>\
         <input id=\"txt\" autocomplete=\"off\"/>\
         <script>let clicks=0;document.getElementById('btn').addEventListener('click',()=>{{clicks++;document.getElementById('btn').style.background='rgb(234,88,12)';document.title='WP11 CEF Clicked '+clicks;}});document.getElementById('txt').addEventListener('input',e=>{{document.title='WP11 CEF Text '+e.target.value;}});window.addEventListener('load',()=>document.getElementById('txt').focus());</script>\
         </body></html>{second_marker}",
        second_marker = if second { "<!-- second -->" } else { "" }
    );
    let data = format!(
        "data:text/html;base64,{}",
        base64::engine::general_purpose::STANDARD.encode(html.as_bytes())
    );
    (title.to_string(), data)
}

fn initial_title(logical: &str) -> String {
    if logical.starts_with("https://deepzora.test/") {
        if logical.contains("/second") {
            "WP11 CEF Second".to_string()
        } else {
            "WP11 CEF First".to_string()
        }
    } else {
        let rest = logical.split_once("://").map(|(_, r)| r).unwrap_or(logical);
        let host = rest.split('/').next().unwrap_or(rest);
        if host.is_empty() {
            "Deepzora Browser Page".to_string()
        } else {
            format!("Deepzora Browser Page - {host}")
        }
    }
}

wrap_render_handler! {
    struct CefRenderHandler { shared: Arc<CefShared> }
    impl RenderHandler {
        fn view_rect(&self, _browser: Option<&mut Browser>, rect: Option<&mut Rect>) {
            if let Some(rect) = rect {
                let view = self.shared.view.lock().unwrap_or_else(|e| e.into_inner());
                rect.x = 0;
                rect.y = 0;
                rect.width = view.0.max(1);
                rect.height = view.1.max(1);
            }
        }
        fn screen_info(&self, _browser: Option<&mut Browser>, info: Option<&mut ScreenInfo>) -> i32 {
            let Some(info) = info else { return 0 };
            let view = self.shared.view.lock().unwrap_or_else(|e| e.into_inner());
            let rect = Rect { x: 0, y: 0, width: view.0.max(1), height: view.1.max(1) };
            info.device_scale_factor = 1.0;
            info.depth = 32;
            info.depth_per_component = 8;
            info.is_monochrome = 0;
            info.rect = rect.clone();
            info.available_rect = rect;
            1
        }
        fn on_paint(
            &self,
            _browser: Option<&mut Browser>,
            type_: PaintElementType,
            _dirty: Option<&[Rect]>,
            buffer: *const u8,
            width: i32,
            height: i32,
        ) {
            if type_ != PaintElementType::VIEW || buffer.is_null() || width <= 0 || height <= 0 {
                return;
            }
            let w = width as u32;
            let h = height as u32;
            let Some(len) = (w as usize).checked_mul(h as usize).and_then(|n| n.checked_mul(4)) else {
                return;
            };
            let pixels = unsafe { std::slice::from_raw_parts(buffer, len) };
            *self.shared.last_pixels.lock().unwrap_or_else(|e| e.into_inner()) = pixels.to_vec();
            let seq = self.shared.frame_seq.fetch_add(1, Ordering::SeqCst) + 1;
            {
                let mut status = self.shared.status.lock().unwrap_or_else(|e| e.into_inner());
                status.width = w;
                status.height = h;
                status.frames += 1;
                status.last_seq = seq;
            }
            let data = base64::engine::general_purpose::STANDARD.encode(pixels);
            send_event(
                &self.shared,
                &json!({
                    "event": "frame",
                    "tabId": TAB_ID,
                    "seq": seq,
                    "width": w,
                    "height": h,
                    "format": "bgra8",
                    "encoding": "base64",
                    "bytes": len,
                    "data": data,
                }),
            );
        }
    }
}

wrap_display_handler! {
    struct CefDisplayHandler { shared: Arc<CefShared> }
    impl DisplayHandler {
        fn on_title_change(&self, _browser: Option<&mut Browser>, title: Option<&CefString>) {
            if let Some(title) = title {
                let mut status = self.shared.status.lock().unwrap_or_else(|e| e.into_inner());
                status.title = title.to_string();
            }
        }
    }
}

wrap_client! {
    struct CefPaneClient { render: RenderHandler, display: DisplayHandler }
    impl Client {
        fn render_handler(&self) -> Option<RenderHandler> { Some(self.render.clone()) }
        fn display_handler(&self) -> Option<DisplayHandler> { Some(self.display.clone()) }
    }
}

wrap_app! {
    struct CefEngineApp;
    impl App {}
}

#[cfg(target_os = "macos")]
struct KeepLoader(LibraryLoader);

#[cfg(not(target_os = "macos"))]
struct KeepLoader;

fn initialize_cef(profile: &Path) -> Result<KeepLoader, String> {
    std::fs::create_dir_all(profile).map_err(|e| format!("create CEF profile: {e}"))?;
    #[cfg(target_os = "macos")]
    let loader = {
        let exe = std::env::current_exe().map_err(|e| format!("current_exe: {e}"))?;
        let loader = LibraryLoader::new(&exe, false);
        if !loader.load() {
            return Err(format!(
                "load Chromium Embedded Framework next to {} (expected ../Frameworks/Chromium Embedded Framework.framework)",
                exe.display()
            ));
        }
        KeepLoader(loader)
    };
    #[cfg(not(target_os = "macos"))]
    let loader = KeepLoader;
    let _ = api_hash(sys::CEF_API_VERSION_LAST, 0);
    let args = args::Args::new();
    let log_file = profile.join("debug.log");
    let settings = Settings {
        windowless_rendering_enabled: 1,
        no_sandbox: 1,
        root_cache_path: CefString::from(profile.to_string_lossy().as_ref()),
        log_file: CefString::from(log_file.to_string_lossy().as_ref()),
        log_severity: sys::cef_log_severity_t::LOGSEVERITY_WARNING.into(),
        ..Default::default()
    };
    let mut app = CefEngineApp::new();
    let ok = initialize(
        Some(args.as_main_args()),
        Some(&settings),
        Some(&mut app),
        std::ptr::null_mut(),
    );
    if ok != 1 {
        return Err(format!("cef::initialize failed ({ok})"));
    }
    Ok(loader)
}

#[derive(Default)]
struct CefEngine {
    browser: Option<Browser>,
}

fn dispatch(
    engine: &mut CefEngine,
    shared: &Arc<CefShared>,
    method: &str,
    params: &Value,
) -> Result<Value, (i64, String)> {
    match method {
        "hello" => Ok(json!({
            "protocolVersion": PROTOCOL_VERSION,
            "server": ENGINE_NAME,
            "backend": BACKEND_NAME,
            "capabilities": ["windowless-bgra", "input", "snapshot", "navigation", "resize", "cef", "screenshot"],
        })),
        "open" => {
            if engine.browser.is_some() {
                return Err((
                    -32013,
                    "single-tab CEF prototype backend: close the current tab before opening another".to_string(),
                ));
            }
            let url = params.get("url").and_then(Value::as_str).unwrap_or_default();
            let logical = normalize_url(url).map_err(|message| (-32602, message))?;
            let width = params.get("width").and_then(Value::as_u64).unwrap_or(480).clamp(64, 4096) as u32;
            let height = params.get("height").and_then(Value::as_u64).unwrap_or(320).clamp(64, 4096) as u32;
            *shared.view.lock().unwrap_or_else(|e| e.into_inner()) = (width as i32, height as i32);
            let (title, target) = if logical.starts_with("https://deepzora.test/") {
                fixture_page(&logical)
            } else {
                (initial_title(&logical), logical.clone())
            };
            {
                let mut status = shared.status.lock().unwrap_or_else(|e| e.into_inner());
                status.url = logical.clone();
                status.title = title.clone();
                status.width = width;
                status.height = height;
            }
            let render = CefRenderHandler::new(Arc::clone(shared));
            let display = CefDisplayHandler::new(Arc::clone(shared));
            let mut client = CefPaneClient::new(render, display);
            let window_info = WindowInfo::default().set_as_windowless(Default::default());
            let browser = browser_host_create_browser_sync(
                Some(&window_info),
                Some(&mut client),
                Some(&CefString::from(target.as_str())),
                Some(&BrowserSettings::default()),
                None,
                None,
            )
            .ok_or_else(|| (-32603, "cef browser_host_create_browser_sync returned null".to_string()))?;
            if let Some(host) = browser.host() {
                host.set_focus(1);
            }
            engine.browser = Some(browser);
            Ok(json!({
                "tabId": TAB_ID,
                "url": logical,
                "title": title,
                "width": width,
                "height": height,
            }))
        }
        "navigate" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            let url = params.get("url").and_then(Value::as_str).unwrap_or_default();
            let logical = normalize_url(url).map_err(|message| (-32602, message))?;
            let Some(browser) = engine.browser.as_ref() else {
                return Err((-32602, "no browser open".to_string()));
            };
            let (title, target) = if logical.starts_with("https://deepzora.test/") {
                fixture_page(&logical)
            } else {
                (initial_title(&logical), logical.clone())
            };
            if let Some(frame) = browser.main_frame() {
                frame.load_url(Some(&CefString::from(target.as_str())));
            }
            {
                let mut status = shared.status.lock().unwrap_or_else(|e| e.into_inner());
                status.url = logical.clone();
                status.title = title.clone();
            }
            Ok(json!({"tabId": TAB_ID, "url": logical, "title": title}))
        }
        "resize" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            let width = params.get("width").and_then(Value::as_u64).unwrap_or(0).clamp(64, 4096) as u32;
            let height = params.get("height").and_then(Value::as_u64).unwrap_or(0).clamp(64, 4096) as u32;
            if !params.get("width").and_then(Value::as_u64).is_some_and(|v| v > 0)
                || !params.get("height").and_then(Value::as_u64).is_some_and(|v| v > 0)
            {
                return Err((-32602, "resize requires positive width and height".to_string()));
            }
            *shared.view.lock().unwrap_or_else(|e| e.into_inner()) = (width as i32, height as i32);
            {
                let mut status = shared.status.lock().unwrap_or_else(|e| e.into_inner());
                status.width = width;
                status.height = height;
            }
            if let Some(host) = engine.browser.as_ref().and_then(|browser| browser.host()) {
                host.was_resized();
            }
            Ok(json!({"tabId": TAB_ID, "width": width, "height": height}))
        }
        "input" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            let Some(browser) = engine.browser.as_ref() else {
                return Err((-32602, "no browser open".to_string()));
            };
            let Some(host) = browser.host() else {
                return Err((-32603, "browser host unavailable".to_string()));
            };
            let kind = params.get("kind").and_then(Value::as_str).unwrap_or_default();
            match kind {
                "pointer_move" => {
                    let ev = MouseEvent {
                        x: params.get("x").and_then(Value::as_f64).unwrap_or(0.0).round() as i32,
                        y: params.get("y").and_then(Value::as_f64).unwrap_or(0.0).round() as i32,
                        modifiers: 0,
                    };
                    host.send_mouse_move_event(Some(&ev), 0);
                }
                "pointer_click" => {
                    let ev = MouseEvent {
                        x: params.get("x").and_then(Value::as_f64).unwrap_or(0.0).round() as i32,
                        y: params.get("y").and_then(Value::as_f64).unwrap_or(0.0).round() as i32,
                        modifiers: 0,
                    };
                    let button = MouseButtonType::from(sys::cef_mouse_button_type_t::MBT_LEFT);
                    host.set_focus(1);
                    host.send_mouse_move_event(Some(&ev), 0);
                    host.send_mouse_click_event(Some(&ev), button, 0, 1);
                    host.send_mouse_click_event(Some(&ev), button, 1, 1);
                }
                "text" => {
                    let text = params.get("text").and_then(Value::as_str).unwrap_or_default();
                    if !text.is_empty() {
                        let range = Range { from: 0, to: 0 };
                        host.ime_commit_text(Some(&CefString::from(text)), Some(&range), 0);
                    }
                }
                "key" => {
                    return Ok(json!({
                        "tabId": TAB_ID,
                        "kind": kind,
                        "handled": false,
                        "changed": false,
                        "reason": "key input is not supported by the CEF prototype backend",
                    }));
                }
                "scroll" => {
                    let ev = MouseEvent {
                        x: 100,
                        y: 100,
                        modifiers: 0,
                    };
                    let dy = params.get("dy").and_then(Value::as_f64).unwrap_or(0.0).round() as i32;
                    host.send_mouse_wheel_event(Some(&ev), 0, dy);
                }
                other => return Err((-32602, format!("unknown input kind: {other}"))),
            }
            Ok(json!({"tabId": TAB_ID, "kind": kind, "handled": true, "changed": true}))
        }
        "snapshot" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            let status = shared.status.lock().unwrap_or_else(|e| e.into_inner());
            Ok(json!({
                "tabId": TAB_ID,
                "url": status.url,
                "title": status.title,
                "width": status.width,
                "height": status.height,
                "scrollY": 0,
                "clicks": 0,
                "buttonHighlighted": false,
                "buttonColor": [0, 0, 0],
                "background": [0, 0, 0],
                "text": "",
                "lastClick": null,
                "lastPointer": null,
                "framesSent": status.frames,
                "lastSeq": status.last_seq,
                "cefDomInspector": false,
                "tree": "",
                "refs": 0,
                "elements": [],
            }))
        }
        "act" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            if engine.browser.is_none() {
                return Err((-32602, "no browser open".to_string()));
            }
            Ok(json!({
                "tabId": TAB_ID,
                "action": params.get("action").and_then(Value::as_str).unwrap_or_default(),
                "executed": false,
                "reason": "element actions are not supported by the CEF prototype backend (no DOM snapshot/ref binding)",
            }))
        }
        "downloads" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            Ok(json!({"tabId": TAB_ID, "downloads": []}))
        }
        "screenshot" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if tab_id != TAB_ID {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            }
            if engine.browser.is_none() {
                return Err((-32602, "no browser open".to_string()));
            }
            let ref_id = params.get("ref").and_then(Value::as_str).unwrap_or_default();
            if !ref_id.is_empty() {
                return Err((
                    -32010,
                    "stale reference: element screenshots require DOM snapshot support".to_string(),
                ));
            }
            let (width, height) = {
                let status = shared.status.lock().unwrap_or_else(|e| e.into_inner());
                (status.width, status.height)
            };
            let pixels = shared.last_pixels.lock().unwrap_or_else(|e| e.into_inner()).clone();
            if pixels.is_empty() || width == 0 || height == 0 {
                return Err((-32013, "page_not_ready: no CEF frame captured yet".to_string()));
            }
            let expected = width as usize * height as usize * 4;
            if pixels.len() != expected {
                return Err((-32013, format!("invalid_image: frame is {} bytes, expected {expected}", pixels.len())));
            }
            let encoded = base64::engine::general_purpose::STANDARD.encode(&pixels);
            Ok(json!({
                "tabId": TAB_ID,
                "url": shared.status.lock().unwrap_or_else(|e| e.into_inner()).url,
                "title": shared.status.lock().unwrap_or_else(|e| e.into_inner()).title,
                "width": width,
                "height": height,
                "format": "bgra8",
                "encoding": "base64",
                "bytes": pixels.len(),
                "data": encoded,
            }))
        }
        "close" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            if let Some(browser) = engine.browser.take() {
                if let Some(host) = browser.host() {
                    host.close_browser(1);
                }
            }
            Ok(json!({"tabId": tab_id, "closed": true}))
        }
        other => Err((-32601, format!("unknown method: {other}"))),
    }
}

enum CefCommand {
    Request {
        id: Value,
        method: String,
        params: Value,
        respond: Sender<String>,
    },
    Exit,
}

fn socket_loop(listener: UnixListener, shared: Arc<CefShared>, commands: Sender<CefCommand>) {
    let Ok((stream, _)) = listener.accept() else {
        let _ = commands.send(CefCommand::Exit);
        return;
    };
    let Ok(mut writer) = stream.try_clone() else {
        let _ = commands.send(CefCommand::Exit);
        return;
    };
    let greeting = json!({
        "event": "ready",
        "protocolVersion": PROTOCOL_VERSION,
        "engine": ENGINE_NAME,
        "backend": BACKEND_NAME,
        "pid": std::process::id(),
    });
    if send_line(&mut writer, &greeting).is_err() {
        let _ = commands.send(CefCommand::Exit);
        return;
    }
    *shared.writer.lock().unwrap_or_else(|e| e.into_inner()) = Some(writer.try_clone().unwrap_or_else(|_| stream.try_clone().expect("dup stream")));
    let mut reader = BufReader::new(stream);
    loop {
        let mut line = String::new();
        match reader.read_line(&mut line) {
            Ok(0) | Err(_) => {
                let _ = commands.send(CefCommand::Exit);
                break;
            }
            Ok(_) => {}
        }
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let Ok(request) = serde_json::from_str::<Value>(trimmed) else {
            let _ = send_line(&mut writer, &json!({"id": null, "error": {"code": -32700, "message": "invalid JSON"}}));
            continue;
        };
        let id = request.get("id").cloned().unwrap_or(Value::Null);
        let method = request.get("method").and_then(Value::as_str).unwrap_or_default().to_string();
        let params = request.get("params").cloned().unwrap_or_else(|| json!({}));
        if method == "shutdown" {
            let _ = send_line(&mut writer, &json!({"id": id, "result": {"shutdown": true}}));
            let _ = commands.send(CefCommand::Exit);
            break;
        }
        let (respond, response) = mpsc::channel();
        if commands
            .send(CefCommand::Request { id, method, params, respond })
            .is_err()
        {
            break;
        }
        match response.recv() {
            Ok(line) => {
                if writer.write_all(line.as_bytes()).and_then(|_| writer.write_all(b"\n")).and_then(|_| writer.flush()).is_err() {
                    let _ = commands.send(CefCommand::Exit);
                    break;
                }
            }
            Err(_) => {
                let _ = commands.send(CefCommand::Exit);
                break;
            }
        }
    }
}

/// Runs the CEF windowless engine on the calling thread (CEF requires the
/// browser process main thread). Returns process exit code 0 on shutdown.
pub fn run_engine(socket: &Path) -> Result<(), String> {
    let profile = socket
        .parent()
        .unwrap_or_else(|| Path::new("."))
        .join(format!("deepzora-cef-profile-{}", std::process::id()));
    let _loader = initialize_cef(&profile)?;
    let _ = std::fs::remove_file(socket);
    let listener = UnixListener::bind(socket).map_err(|e| format!("bind {}: {e}", socket.display()))?;
    let shared = Arc::new(CefShared {
        writer: Mutex::new(None),
        view: Mutex::new((480, 320)),
        frame_seq: AtomicU64::new(0),
        status: Mutex::new(CefStatus {
            url: String::new(),
            title: String::new(),
            width: 0,
            height: 0,
            frames: 0,
            last_seq: 0,
        }),
        last_pixels: Mutex::new(Vec::new()),
    });
    let ready = json!({
        "ready": true,
        "socket": socket,
        "engine": ENGINE_NAME,
        "backend": BACKEND_NAME,
        "protocolVersion": PROTOCOL_VERSION,
        "pid": std::process::id(),
    });
    println!("{ready}");
    let _ = std::io::stdout().flush();
    let (cmd_tx, cmd_rx) = mpsc::channel();
    let socket_shared = Arc::clone(&shared);
    let socket_thread = thread::spawn(move || socket_loop(listener, socket_shared, cmd_tx));
    let mut engine = CefEngine::default();
    let mut exiting = false;
    while !exiting {
        loop {
            match cmd_rx.try_recv() {
                Ok(CefCommand::Request { id, method, params, respond }) => {
                    let line = match dispatch(&mut engine, &shared, &method, &params) {
                        Ok(result) => json!({"id": id, "result": result}).to_string(),
                        Err((code, message)) => json!({"id": id, "error": {"code": code, "message": message}}).to_string(),
                    };
                    let _ = respond.send(line);
                }
                Ok(CefCommand::Exit) => {
                    exiting = true;
                    break;
                }
                Err(mpsc::TryRecvError::Empty) => break,
                Err(mpsc::TryRecvError::Disconnected) => {
                    exiting = true;
                    break;
                }
            }
        }
        do_message_loop_work();
        if !exiting {
            thread::sleep(Duration::from_millis(2));
        }
    }
    if let Some(browser) = engine.browser.take() {
        if let Some(host) = browser.host() {
            host.close_browser(1);
        }
    }
    for _ in 0..50 {
        do_message_loop_work();
        thread::sleep(Duration::from_millis(2));
    }
    // The prototype exits without cef::shutdown(); explicitly reap direct CEF
    // helper children after closing the browser so none are orphaned as
    // launchd children when this process exits.
    let self_pid = std::process::id().to_string();
    let _ = std::process::Command::new("pkill")
        .args(["-TERM", "-P", &self_pid])
        .status();
    thread::sleep(Duration::from_millis(100));
    let _ = std::process::Command::new("pkill")
        .args(["-KILL", "-P", &self_pid])
        .status();
    thread::sleep(Duration::from_millis(50));
    let _ = socket_thread.join();
    let _ = std::fs::remove_file(socket);
    // The prototype exits without cef::shutdown(): CEF's teardown watchdog in
    // the minimal bundled distribution waits for browser/helper state that
    // only matters for hot-reload persistence; exiting after close_browser
    // keeps the sidecar lifecycle deterministic (helpers exit with us).
    let _ = &_loader;
    std::process::exit(0);
}

/// Helper command used by verification to print the expected backend name.
pub fn backend_name() -> &'static str {
    BACKEND_NAME
}
