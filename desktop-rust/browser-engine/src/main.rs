//! Minimal out-of-process browser engine sidecar for the WP-11 prototype.
//!
//! Mirrors OpenCode's Rune browser architecture: the UI process stays thin and
//! talks line-delimited JSON over a private AF_UNIX socket to this sidecar;
//! frames are BGRA paints (the CEF windowless fallback transport) delivered as
//! \`frame\` events. A CEF backend replaces \`Page\` in \`dispatch\` while keeping
//! the handshake, command names and frame/input wire contract unchanged.
#![cfg_attr(not(feature = "cef"), forbid(unsafe_code))]

#[cfg(feature = "cef")]
mod cef_backend;
mod page;

use std::collections::BTreeMap;
use std::env;
use std::io::{BufRead, BufReader, Write};
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::PathBuf;
use std::process::ExitCode;

use base64::Engine as _;
use page::{Page, normalize_url};
use serde_json::{Value, json};

const PROTOCOL_VERSION: i64 = 1;
const ENGINE_NAME: &str = "deepzora-browser-engine";
const BACKEND_NAME: &str = "synthetic-windowless";

struct Engine {
    tabs: BTreeMap<String, Page>,
    next_tab: u32,
}

fn send_line(stream: &mut UnixStream, value: &Value) -> std::io::Result<()> {
    let mut line = serde_json::to_string(value).map_err(std::io::Error::other)?;
    line.push('\n');
    stream.write_all(line.as_bytes())?;
    stream.flush()
}

fn frame_event(tab_id: &str, page: &mut Page) -> Value {
    let pixels = page.render();
    page.frame_seq += 1;
    page.frames_sent += 1;
    let encoded = base64::engine::general_purpose::STANDARD.encode(&pixels);
    json!({
        "event": "frame",
        "tabId": tab_id,
        "seq": page.frame_seq,
        "width": page.width,
        "height": page.height,
        "format": "bgra8",
        "encoding": "base64",
        "bytes": pixels.len(),
        "data": encoded,
    })
}

fn screenshot_result(tab_id: &str, page: &Page, ref_id: &str) -> Result<Value, (i64, String)> {
    let pixels = page.render();
    let width = page.width as i32;
    let height = page.height as i32;
    let (out_w, out_h, data) = if ref_id.is_empty() {
        (width, height, pixels)
    } else {
        let Some((x0, y0, x1, y1)) = page.element_rect_by_ref(ref_id) else {
            return Err((-32010, format!("stale reference: unknown ref {ref_id}")));
        };
        let x0 = x0.clamp(0, width);
        let y0 = y0.clamp(0, height);
        let x1 = x1.clamp(0, width);
        let y1 = y1.clamp(0, height);
        if x1 <= x0 || y1 <= y0 {
            return Err((-32013, "element is outside the viewport".to_string()));
        }
        let mut cropped = Vec::with_capacity(((x1 - x0) * (y1 - y0) * 4) as usize);
        for y in y0..y1 {
            let start = ((y * width + x0) * 4) as usize;
            let end = ((y * width + x1) * 4) as usize;
            cropped.extend_from_slice(&pixels[start..end]);
        }
        (x1 - x0, y1 - y0, cropped)
    };
    let encoded = base64::engine::general_purpose::STANDARD.encode(&data);
    Ok(json!({
        "tabId": tab_id,
        "url": page.url,
        "title": page.title,
        "width": out_w,
        "height": out_h,
        "format": "bgra8",
        "encoding": "base64",
        "bytes": data.len(),
        "data": encoded,
    }))
}

fn page_event(tab_id: &str, page: &Page) -> Value {
    json!({
        "event": "page",
        "tabId": tab_id,
        "url": page.url,
        "title": page.title,
    })
}

type DispatchResult = Result<(Value, Vec<Value>, bool), (i64, String)>;

fn dispatch(engine: &mut Engine, method: &str, params: &Value) -> DispatchResult {
    match method {
        "hello" => Ok((
            json!({
                "protocolVersion": PROTOCOL_VERSION,
                "server": ENGINE_NAME,
                "backend": BACKEND_NAME,
                "capabilities": [
                    "windowless-bgra",
                    "input",
                    "snapshot",
                    "navigation",
                    "resize",
                    "multi-tab",
                    "dom-snapshot",
                    "dom-actions",
                    "downloads",
                    "screenshot",
                ],
            }),
            Vec::new(),
            false,
        )),
        "open" => {
            let url = params.get("url").and_then(Value::as_str).unwrap_or_default();
            let width = params.get("width").and_then(Value::as_u64).unwrap_or(480) as u32;
            let height = params.get("height").and_then(Value::as_u64).unwrap_or(320) as u32;
            normalize_url(url).map_err(|message| (-32602, message))?;
            engine.next_tab += 1;
            let tab_id = format!("tab-{}", engine.next_tab);
            let mut page = Page::new(tab_id.clone(), url, width, height)
                .map_err(|message| (-32602, message))?;
            let reply = json!({
                "tabId": tab_id,
                "url": page.url,
                "title": page.title,
                "width": page.width,
                "height": page.height,
            });
            let page_ev = page_event(&tab_id, &page);
            let frame_ev = frame_event(&tab_id, &mut page);
            engine.tabs.insert(tab_id, page);
            Ok((reply, vec![page_ev, frame_ev], false))
        }
        "navigate" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let url = params.get("url").and_then(Value::as_str).unwrap_or_default();
            let Some(page) = engine.tabs.get_mut(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            page.navigate(url).map_err(|message| (-32602, message))?;
            let reply = json!({"tabId": tab_id, "url": page.url, "title": page.title});
            let page_ev = page_event(tab_id, page);
            let frame_ev = frame_event(tab_id, page);
            Ok((reply, vec![page_ev, frame_ev], false))
        }
        "resize" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let width = params.get("width").and_then(Value::as_u64).unwrap_or(0) as u32;
            let height = params.get("height").and_then(Value::as_u64).unwrap_or(0) as u32;
            if width == 0 || height == 0 {
                return Err((-32602, "resize requires positive width and height".to_string()));
            }
            let Some(page) = engine.tabs.get_mut(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            page.resize(width, height);
            let reply = json!({"tabId": tab_id, "width": page.width, "height": page.height});
            let frame_ev = frame_event(tab_id, page);
            Ok((reply, vec![frame_ev], false))
        }
        "input" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let kind = params.get("kind").and_then(Value::as_str).unwrap_or_default();
            let Some(page) = engine.tabs.get_mut(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            let changed = match kind {
                "pointer_move" => {
                    let x = params.get("x").and_then(Value::as_f64).unwrap_or(0.0) as f32;
                    let y = params.get("y").and_then(Value::as_f64).unwrap_or(0.0) as f32;
                    page.pointer_move(x, y)
                }
                "pointer_click" => {
                    let x = params.get("x").and_then(Value::as_f64).unwrap_or(0.0) as f32;
                    let y = params.get("y").and_then(Value::as_f64).unwrap_or(0.0) as f32;
                    page.click(x, y)
                }
                "text" => {
                    let text = params.get("text").and_then(Value::as_str).unwrap_or_default();
                    page.type_text(text)
                }
                "key" => {
                    let key = params.get("key").and_then(Value::as_str).unwrap_or_default();
                    page.key(key)
                }
                "scroll" => {
                    let dy = params.get("dy").and_then(Value::as_f64).unwrap_or(0.0) as f32;
                    page.scroll(dy)
                }
                other => return Err((-32602, format!("unknown input kind: {other}"))),
            };
            let reply = json!({"tabId": tab_id, "kind": kind, "handled": true, "changed": changed});
            let events = if changed { vec![frame_event(tab_id, page)] } else { Vec::new() };
            Ok((reply, events, false))
        }
        "snapshot" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let selector = params.get("selector").and_then(Value::as_str).unwrap_or_default();
            let Some(page) = engine.tabs.get(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            let snapshot = if selector.trim().is_empty() {
                page.snapshot()
            } else {
                page.snapshot_with_selector(selector)
            };
            Ok((snapshot, Vec::new(), false))
        }
        "act" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let action = params.get("action").and_then(Value::as_str).unwrap_or_default();
            let Some(page) = engine.tabs.get_mut(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            let outcome = page.act(action, params);
            let reply = json!({
                "tabId": tab_id,
                "action": action,
                "executed": outcome.executed,
                "reason": outcome.reason,
            });
            let events = if outcome.changed {
                vec![frame_event(tab_id, page)]
            } else {
                Vec::new()
            };
            Ok((reply, events, false))
        }
        "downloads" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let wait_for_ms = params.get("waitForMs").and_then(Value::as_u64).unwrap_or(0);
            let Some(page) = engine.tabs.get_mut(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            let downloads = page.downloads(wait_for_ms);
            Ok((json!({"tabId": tab_id, "downloads": downloads}), Vec::new(), false))
        }
        "screenshot" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let ref_id = params.get("ref").and_then(Value::as_str).unwrap_or_default();
            let Some(page) = engine.tabs.get(tab_id) else {
                return Err((-32602, format!("unknown tab: {tab_id}")));
            };
            Ok((screenshot_result(tab_id, page, ref_id)?, Vec::new(), false))
        }
        "close" => {
            let tab_id = params.get("tabId").and_then(Value::as_str).unwrap_or_default();
            let closed = engine.tabs.remove(tab_id).is_some();
            Ok((json!({"tabId": tab_id, "closed": closed}), Vec::new(), false))
        }
        "shutdown" => Ok((json!({"shutdown": true}), Vec::new(), true)),
        other => Err((-32601, format!("unknown method: {other}"))),
    }
}

fn serve_connection(engine: &mut Engine, stream: UnixStream) -> bool {
    let Ok(mut writer) = stream.try_clone() else {
        return true;
    };
    let mut reader = BufReader::new(stream);
    let greeting = json!({
        "event": "ready",
        "protocolVersion": PROTOCOL_VERSION,
        "engine": ENGINE_NAME,
        "backend": BACKEND_NAME,
        "pid": std::process::id(),
    });
    if send_line(&mut writer, &greeting).is_err() {
        return true;
    }
    loop {
        let mut line = String::new();
        match reader.read_line(&mut line) {
            Ok(0) | Err(_) => return true,
            Ok(_) => {}
        }
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let request: Value = match serde_json::from_str(trimmed) {
            Ok(value) => value,
            Err(error) => {
                let reply = json!({"id": null, "error": {"code": -32700, "message": format!("invalid JSON: {error}")}});
                if send_line(&mut writer, &reply).is_err() {
                    return true;
                }
                continue;
            }
        };
        let id = request.get("id").cloned().unwrap_or(Value::Null);
        let method = request.get("method").and_then(Value::as_str).unwrap_or_default();
        let params = request.get("params").cloned().unwrap_or_else(|| json!({}));
        let (reply, events, shutdown) = match dispatch(engine, method, &params) {
            Ok(outcome) => outcome,
            Err((code, message)) => {
                let reply = json!({"id": id, "error": {"code": code, "message": message}});
                if send_line(&mut writer, &reply).is_err() {
                    return true;
                }
                continue;
            }
        };
        let response = json!({"id": id, "result": reply});
        if send_line(&mut writer, &response).is_err() {
            return true;
        }
        for event in events {
            if send_line(&mut writer, &event).is_err() {
                return true;
            }
        }
        if shutdown {
            return true;
        }
    }
}

fn main() -> ExitCode {
    let mut socket: Option<PathBuf> = env::var_os("DEEPZORA_BROWSER_SOCKET").map(PathBuf::from);
    let mut backend_arg: Option<String> = env::var("DEEPZORA_BROWSER_BACKEND").ok();
    let mut args = env::args().skip(1);
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--socket" => {
                let Some(value) = args.next() else {
                    eprintln!("--socket requires a path");
                    return ExitCode::from(2);
                };
                socket = Some(PathBuf::from(value));
            }
            "--backend" => {
                let Some(value) = args.next() else {
                    eprintln!("--backend requires synthetic or cef");
                    return ExitCode::from(2);
                };
                backend_arg = Some(value);
            }
            "--help" | "-h" => {
                println!("usage: deepzora-browser-engine [--backend synthetic|cef] --socket <unix-socket-path>");
                return ExitCode::SUCCESS;
            }
            other => {
                eprintln!("unknown argument {other}");
                return ExitCode::from(2);
            }
        }
    }
    let Some(socket) = socket else {
        eprintln!("browser engine requires --socket <path> or DEEPZORA_BROWSER_SOCKET");
        return ExitCode::from(2);
    };
    match backend_arg.as_deref() {
        None | Some("synthetic") | Some("cef") => {}
        Some(other) => {
            eprintln!("unknown backend {other}");
            return ExitCode::from(2);
        }
    }
    #[cfg(feature = "cef")]
    if backend_arg.as_deref() != Some("synthetic") {
        return match cef_backend::run_engine(&socket) {
            Ok(()) => ExitCode::SUCCESS,
            Err(error) => {
                eprintln!("cef browser engine: {error}");
                ExitCode::from(1)
            }
        };
    }
    #[cfg(not(feature = "cef"))]
    if backend_arg.as_deref() == Some("cef") {
        eprintln!("browser engine was built without the cef feature");
        return ExitCode::from(2);
    }
    let _ = std::fs::remove_file(&socket);
    let listener = match UnixListener::bind(&socket) {
        Ok(listener) => listener,
        Err(error) => {
            eprintln!("bind browser socket {}: {error}", socket.display());
            return ExitCode::from(1);
        }
    };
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
    let mut engine = Engine {
        tabs: BTreeMap::new(),
        next_tab: 0,
    };
    for incoming in listener.incoming() {
        match incoming {
            Ok(stream) => {
                if serve_connection(&mut engine, stream) {
                    break;
                }
            }
            Err(_) => break,
        }
    }
    let _ = std::fs::remove_file(&socket);
    ExitCode::SUCCESS
}
