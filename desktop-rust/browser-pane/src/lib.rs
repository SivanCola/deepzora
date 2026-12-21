//! Pure-Rust Rune client for the out-of-process browser engine sidecar.
//!
//! Mirrors OpenCode's \`browser-pane\`: the Rune UI stays thin and receives
//! packed BGRA frames over a private AF_UNIX socket, pushes them into a
//! \`rune::NativeSurface\`, and forwards pointer/keyboard input back to the
//! engine. The prototype uses the portable base64 BGRA paint transport; GPU
//! zero-copy transports (IOSurface / D3D11 shared texture / dmabuf) can be
//! added behind the same \`frame\` event without changing the UI.
#![forbid(unsafe_code)]

pub mod host_calls;
mod png;

use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read, Write};
use std::os::unix::net::UnixStream;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Condvar, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use base64::Engine as _;
use rune::native_surface::{ByteFrame, ColorInfo, Format};
use rune::{NativeSurface, SurfaceFit};
use serde_json::{Value, json};

pub const PROTOCOL_VERSION: i64 = 1;
const CALL_TIMEOUT: Duration = Duration::from_secs(15);

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum BrowserError {
    Io(String),
    Protocol(String),
    Rpc { code: i64, message: String },
    Engine(String),
    Timeout(String),
}

impl std::fmt::Display for BrowserError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Io(message) => write!(f, "browser io error: {message}"),
            Self::Protocol(message) => write!(f, "browser protocol error: {message}"),
            Self::Rpc { code, message } => write!(f, "browser rpc error {code}: {message}"),
            Self::Engine(message) => write!(f, "browser engine error: {message}"),
            Self::Timeout(message) => write!(f, "browser timeout: {message}"),
        }
    }
}

impl std::error::Error for BrowserError {}

fn io_error(error: std::io::Error) -> BrowserError {
    BrowserError::Io(error.to_string())
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EngineInfo {
    pub protocol_version: i64,
    pub engine: String,
    pub backend: String,
    pub pid: u32,
    pub socket: PathBuf,
    pub capabilities: Vec<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TabInfo {
    pub tab_id: String,
    pub url: String,
    pub title: String,
    pub width: u32,
    pub height: u32,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FrameSummary {
    pub width: u32,
    pub height: u32,
    pub chrome: [u8; 4],
    pub background: [u8; 4],
    pub button: [u8; 4],
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BrowserStatus {
    pub tab_id: String,
    pub url: String,
    pub title: String,
    pub width: u32,
    pub height: u32,
    pub frames: u64,
    pub last_seq: u64,
    pub last_frame_bytes: usize,
    pub last_frame_hash: String,
    pub last_frame: Option<FrameSummary>,
    pub last_error: Option<String>,
}

impl Default for BrowserStatus {
    fn default() -> Self {
        Self {
            tab_id: String::new(),
            url: String::new(),
            title: String::new(),
            width: 0,
            height: 0,
            frames: 0,
            last_seq: 0,
            last_frame_bytes: 0,
            last_frame_hash: String::new(),
            last_frame: None,
            last_error: None,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ShutdownReport {
    pub completed: bool,
    pub exit_code: Option<i32>,
    pub killed: bool,
    pub stderr: String,
}

struct StatusCell {
    status: Mutex<BrowserStatus>,
    changed: Condvar,
}

type PendingMap = Arc<Mutex<HashMap<u64, std::sync::mpsc::Sender<Result<Value, BrowserError>>>>>;
type WakeHook = Arc<dyn Fn() + Send + Sync>;

/// Rune-facing browser pane: owns the sidecar child, the frame surface and
/// the request/response channel.
pub struct BrowserPane {
    info: EngineInfo,
    surface: NativeSurface,
    status_cell: Arc<StatusCell>,
    pending: PendingMap,
    writer: Mutex<Option<UnixStream>>,
    next_id: AtomicU64,
    child: Mutex<Option<Child>>,
    reader: Mutex<Option<JoinHandle<()>>>,
    stderr_reader: Mutex<Option<JoinHandle<()>>>,
    stderr_text: Arc<Mutex<String>>,
    stderr_done: Arc<AtomicBool>,
    wake: Arc<Mutex<Option<WakeHook>>>,
}

fn fnv1a_hex(bytes: &[u8]) -> String {
    let mut hash: u64 = 0xcbf29ce484222325;
    for byte in bytes {
        hash ^= u64::from(*byte);
        hash = hash.wrapping_mul(0x100000001b3);
    }
    format!("{hash:016x}")
}

fn parse_ready(value: &Value) -> Result<(i64, String, String, u32), BrowserError> {
    let protocol = value
        .get("protocolVersion")
        .and_then(Value::as_i64)
        .ok_or_else(|| BrowserError::Protocol("ready frame missing protocolVersion".to_string()))?;
    if protocol != PROTOCOL_VERSION {
        return Err(BrowserError::Protocol(format!(
            "browser engine protocol {protocol} does not match {PROTOCOL_VERSION}"
        )));
    }
    let engine = value
        .get("engine")
        .and_then(Value::as_str)
        .unwrap_or("unknown")
        .to_string();
    let backend = value
        .get("backend")
        .and_then(Value::as_str)
        .unwrap_or("unknown")
        .to_string();
    let pid = value.get("pid").and_then(Value::as_u64).unwrap_or(0) as u32;
    Ok((protocol, engine, backend, pid))
}

impl BrowserPane {
    /// Spawns the sidecar binary on a private socket and connects to it.
    pub fn launch(engine_bin: &Path, socket: &Path) -> Result<Self, BrowserError> {
        if socket.exists() {
            let _ = std::fs::remove_file(socket);
        }
        let mut child = Command::new(engine_bin)
            .arg("--socket")
            .arg(socket)
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|error| BrowserError::Engine(format!("spawn {}: {error}", engine_bin.display())))?;
        let stderr_pipe = child.stderr.take();
        let stderr_text = Arc::new(Mutex::new(String::new()));
        let stderr_done = Arc::new(AtomicBool::new(false));
        let stderr_reader = stderr_pipe.map(|pipe| {
            let text = Arc::clone(&stderr_text);
            let done = Arc::clone(&stderr_done);
            thread::spawn(move || {
                let mut reader = BufReader::new(pipe);
                let mut buffer = [0u8; 4096];
                loop {
                    match reader.read(&mut buffer) {
                        Ok(0) | Err(_) => break,
                        Ok(count) => {
                            if let Ok(mut guard) = text.lock() {
                                guard.push_str(&String::from_utf8_lossy(&buffer[..count]));
                            }
                        }
                    }
                }
                done.store(true, Ordering::SeqCst);
            })
        });
        let fail_cleanup = |mut child: Child| {
            let _ = child.kill();
            let _ = child.wait();
        };
        let mut stdout = match child.stdout.take() {
            Some(stdout) => BufReader::new(stdout),
            None => {
                fail_cleanup(child);
                return Err(BrowserError::Engine("sidecar stdout unavailable".to_string()));
            }
        };
        let mut ready_line = String::new();
        let read = stdout.read_line(&mut ready_line).map_err(io_error);
        let ready_value: Value = match read.and_then(|n| {
            if n == 0 {
                Err(BrowserError::Engine(
                    "sidecar exited before printing ready".to_string(),
                ))
            } else {
                serde_json::from_str(ready_line.trim())
                    .map_err(|error| BrowserError::Protocol(format!("invalid sidecar ready line: {error}")))
            }
        }) {
            Ok(value) => value,
            Err(error) => {
                fail_cleanup(child);
                return Err(error);
            }
        };
        let stdout_pid = ready_value.get("pid").and_then(Value::as_u64).unwrap_or(0) as u32;
        let _stdout_drain = thread::spawn(move || {
            let mut sink = String::new();
            let _ = stdout.read_to_string(&mut sink);
        });
        let stream = match connect_socket(socket) {
            Ok(stream) => stream,
            Err(error) => {
                fail_cleanup(child);
                return Err(error);
            }
        };
        let writer = match stream.try_clone() {
            Ok(writer) => writer,
            Err(error) => {
                fail_cleanup(child);
                return Err(io_error(error));
            }
        };
        let mut reader = BufReader::new(stream);
        let mut greeting_line = String::new();
        if let Err(error) = reader.read_line(&mut greeting_line).map_err(io_error) {
            fail_cleanup(child);
            return Err(error);
        }
        let greeting: Value = match serde_json::from_str(greeting_line.trim()) {
            Ok(value) => value,
            Err(error) => {
                fail_cleanup(child);
                return Err(BrowserError::Protocol(format!("invalid sidecar greeting: {error}")));
            }
        };
        let (protocol_version, engine, backend, greeting_pid) = match parse_ready(&greeting) {
            Ok(parsed) => parsed,
            Err(error) => {
                fail_cleanup(child);
                return Err(error);
            }
        };
        let pid = if greeting_pid != 0 { greeting_pid } else { stdout_pid };
        let info = EngineInfo {
            protocol_version,
            engine,
            backend,
            pid,
            socket: socket.to_path_buf(),
            capabilities: Vec::new(),
        };
        let surface = NativeSurface::new();
        let status_cell = Arc::new(StatusCell {
            status: Mutex::new(BrowserStatus::default()),
            changed: Condvar::new(),
        });
        let pending: PendingMap = Arc::new(Mutex::new(HashMap::new()));
        let reader_pending = Arc::clone(&pending);
        let reader_cell = Arc::clone(&status_cell);
        let reader_surface = surface.clone();
        let wake: Arc<Mutex<Option<WakeHook>>> = Arc::new(Mutex::new(None));
        let reader_wake = Arc::clone(&wake);
        let reader_thread = thread::spawn(move || {
            let notify = || {
                let hook = reader_wake
                    .lock()
                    .ok()
                    .and_then(|guard| guard.clone());
                if let Some(hook) = hook {
                    hook();
                }
            };
            let mut line = String::new();
            loop {
                line.clear();
                match reader.read_line(&mut line) {
                    Ok(0) | Err(_) => break,
                    Ok(_) => {}
                }
                let trimmed = line.trim();
                if trimmed.is_empty() {
                    continue;
                }
                let Ok(value) = serde_json::from_str::<Value>(trimmed) else {
                    continue;
                };
                if let Some(event) = value.get("event").and_then(Value::as_str) {
                    match event {
                        "frame" => {
                            handle_frame_event(&value, &reader_surface, &reader_cell);
                            notify();
                        }
                        "page" => {
                            {
                                let mut status = reader_cell.status.lock().unwrap_or_else(|e| e.into_inner());
                                if let Some(tab_id) = value.get("tabId").and_then(Value::as_str) {
                                    status.tab_id = tab_id.to_string();
                                }
                                if let Some(url) = value.get("url").and_then(Value::as_str) {
                                    status.url = url.to_string();
                                }
                                if let Some(title) = value.get("title").and_then(Value::as_str) {
                                    status.title = title.to_string();
                                }
                            }
                            notify();
                        }
                        _ => {}
                    }
                    continue;
                }
                let Some(id) = value.get("id").and_then(Value::as_u64) else {
                    continue;
                };
                let sender = reader_pending
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .remove(&id);
                if let Some(sender) = sender {
                    let outcome = if let Some(error) = value.get("error") {
                        Err(BrowserError::Rpc {
                            code: error.get("code").and_then(Value::as_i64).unwrap_or(-32000),
                            message: error
                                .get("message")
                                .and_then(Value::as_str)
                                .unwrap_or("unknown rpc error")
                                .to_string(),
                        })
                    } else {
                        Ok(value.get("result").cloned().unwrap_or(Value::Null))
                    };
                    let _ = sender.send(outcome);
                }
            }
        });
        let mut pane = Self {
            info,
            surface,
            status_cell,
            pending,
            writer: Mutex::new(Some(writer)),
            next_id: AtomicU64::new(1),
            child: Mutex::new(Some(child)),
            reader: Mutex::new(Some(reader_thread)),
            stderr_reader: Mutex::new(stderr_reader),
            stderr_text,
            stderr_done,
            wake,
        };
        if let Ok(hello) = pane.call("hello", json!({})) {
            if let Some(capabilities) = hello.get("capabilities").and_then(Value::as_array) {
                pane.info.capabilities = capabilities
                    .iter()
                    .filter_map(Value::as_str)
                    .map(str::to_string)
                    .collect();
            }
            if let Some(backend) = hello.get("backend").and_then(Value::as_str) {
                if !backend.is_empty() {
                    pane.info.backend = backend.to_string();
                }
            }
        }
        Ok(pane)
    }

    pub fn engine_info(&self) -> &EngineInfo {
        &self.info
    }

    pub fn capabilities(&self) -> &[String] {
        &self.info.capabilities
    }

    pub fn supports(&self, capability: &str) -> bool {
        self.info.capabilities.iter().any(|item| item == capability)
    }

    pub fn surface(&self) -> &NativeSurface {
        &self.surface
    }

    pub fn set_wake_hook(&self, hook: impl Fn() + Send + Sync + 'static) {
        *self.wake.lock().unwrap_or_else(|e| e.into_inner()) = Some(Arc::new(hook));
    }

    pub fn status(&self) -> BrowserStatus {
        self.status_cell
            .status
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .clone()
    }

    pub fn wait_for_frames(&self, min_frames: u64, timeout: Duration) -> Result<BrowserStatus, BrowserError> {
        let deadline = Instant::now() + timeout;
        let mut status = self.status_cell.status.lock().unwrap_or_else(|e| e.into_inner());
        loop {
            if status.frames >= min_frames {
                return Ok(status.clone());
            }
            let Some(remaining) = deadline.checked_duration_since(Instant::now()) else {
                return Err(BrowserError::Timeout(format!(
                    "waiting for {min_frames} frame(s); got {} (last error: {:?})",
                    status.frames, status.last_error
                )));
            };
            let (guard, _) = self
                .status_cell
                .changed
                .wait_timeout(status, remaining)
                .unwrap_or_else(|e| e.into_inner());
            status = guard;
        }
    }

    pub fn call(&self, method: &str, params: Value) -> Result<Value, BrowserError> {
        let id = self.next_id.fetch_add(1, Ordering::SeqCst);
        let (sender, receiver) = std::sync::mpsc::channel();
        self.pending
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .insert(id, sender);
        let mut line = serde_json::to_string(&json!({"id": id, "method": method, "params": params}))
            .map_err(|error| BrowserError::Protocol(error.to_string()))?;
        line.push('\n');
        let write_result = {
            let mut guard = self.writer.lock().unwrap_or_else(|e| e.into_inner());
            match guard.as_mut() {
                Some(writer) => writer
                    .write_all(line.as_bytes())
                    .and_then(|_| writer.flush())
                    .map_err(io_error),
                None => Err(BrowserError::Engine("browser sidecar is closed".to_string())),
            }
        };
        if let Err(error) = write_result {
            self.pending.lock().unwrap_or_else(|e| e.into_inner()).remove(&id);
            return Err(error);
        }
        match receiver.recv_timeout(CALL_TIMEOUT) {
            Ok(outcome) => outcome,
            Err(_) => {
                self.pending.lock().unwrap_or_else(|e| e.into_inner()).remove(&id);
                Err(BrowserError::Timeout(format!("waiting for reply to {method}")))
            }
        }
    }

    pub fn open(&self, url: &str, width: u32, height: u32) -> Result<TabInfo, BrowserError> {
        let value = self.call("open", json!({"url": url, "width": width, "height": height}))?;
        let info = TabInfo {
            tab_id: value.get("tabId").and_then(Value::as_str).unwrap_or_default().to_string(),
            url: value.get("url").and_then(Value::as_str).unwrap_or_default().to_string(),
            title: value.get("title").and_then(Value::as_str).unwrap_or_default().to_string(),
            width: value.get("width").and_then(Value::as_u64).unwrap_or(0) as u32,
            height: value.get("height").and_then(Value::as_u64).unwrap_or(0) as u32,
        };
        let mut status = self.status_cell.status.lock().unwrap_or_else(|e| e.into_inner());
        status.tab_id = info.tab_id.clone();
        status.url = info.url.clone();
        status.title = info.title.clone();
        status.width = info.width;
        status.height = info.height;
        drop(status);
        Ok(info)
    }

    pub fn navigate(&self, tab_id: &str, url: &str) -> Result<Value, BrowserError> {
        self.call("navigate", json!({"tabId": tab_id, "url": url}))
    }

    pub fn resize(&self, tab_id: &str, width: u32, height: u32) -> Result<Value, BrowserError> {
        self.call("resize", json!({"tabId": tab_id, "width": width, "height": height}))
    }

    pub fn pointer_move(&self, tab_id: &str, x: f32, y: f32) -> Result<Value, BrowserError> {
        self.call("input", json!({"tabId": tab_id, "kind": "pointer_move", "x": x, "y": y}))
    }

    pub fn pointer_click(&self, tab_id: &str, x: f32, y: f32) -> Result<Value, BrowserError> {
        self.call("input", json!({"tabId": tab_id, "kind": "pointer_click", "x": x, "y": y}))
    }

    pub fn type_text(&self, tab_id: &str, text: &str) -> Result<Value, BrowserError> {
        self.call("input", json!({"tabId": tab_id, "kind": "text", "text": text}))
    }

    pub fn key(&self, tab_id: &str, key: &str) -> Result<Value, BrowserError> {
        self.call("input", json!({"tabId": tab_id, "kind": "key", "key": key}))
    }

    pub fn scroll(&self, tab_id: &str, dy: f32) -> Result<Value, BrowserError> {
        self.call("input", json!({"tabId": tab_id, "kind": "scroll", "dy": dy}))
    }

    pub fn snapshot(&self, tab_id: &str) -> Result<Value, BrowserError> {
        self.call("snapshot", json!({"tabId": tab_id}))
    }

    pub fn close_tab(&self, tab_id: &str) -> Result<Value, BrowserError> {
        self.call("close", json!({"tabId": tab_id}))
    }

    /// Sends the shutdown command, waits for the sidecar to exit and collects
    /// its stderr for verification evidence.
    pub fn shutdown(&self) -> Result<ShutdownReport, BrowserError> {
        let mut completed = self.call("shutdown", json!({})).is_ok();
        self.writer.lock().unwrap_or_else(|e| e.into_inner()).take();
        if let Some(reader) = self.reader.lock().unwrap_or_else(|e| e.into_inner()).take() {
            let _ = reader.join();
        }
        let child = self.child.lock().unwrap_or_else(|e| e.into_inner()).take();
        let mut exit_code = None;
        let mut killed = false;
        if let Some(mut child) = child {
            let deadline = Instant::now() + Duration::from_secs(3);
            loop {
                match child.try_wait() {
                    Ok(Some(status)) => {
                        exit_code = status.code();
                        break;
                    }
                    Ok(None) if Instant::now() < deadline => thread::sleep(Duration::from_millis(20)),
                    _ => {
                        let _ = child.kill();
                        killed = true;
                        if let Ok(status) = child.wait() {
                            exit_code = status.code();
                        }
                        break;
                    }
                }
            }
        }
        // CEF helper processes can inherit the sidecar stderr pipe and keep
        // its write end open after the main process exits. Wait briefly for
        // the drain thread, then detach it instead of blocking shutdown on a
        // helper that is still tearing down.
        let drain_deadline = Instant::now() + Duration::from_millis(300);
        while !self.stderr_done.load(Ordering::SeqCst) && Instant::now() < drain_deadline {
            thread::sleep(Duration::from_millis(5));
        }
        if let Some(reader) = self
            .stderr_reader
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .take()
        {
            if self.stderr_done.load(Ordering::SeqCst) {
                let _ = reader.join();
            }
        }
        let stderr = self
            .stderr_text
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .clone();
        if exit_code != Some(0) || killed {
            completed = false;
        }
        Ok(ShutdownReport {
            completed,
            exit_code,
            killed,
            stderr,
        })
    }
}

fn connect_socket(socket: &Path) -> Result<UnixStream, BrowserError> {
    let deadline = Instant::now() + Duration::from_secs(5);
    loop {
        match UnixStream::connect(socket) {
            Ok(stream) => return Ok(stream),
            Err(error) if Instant::now() < deadline => {
                let _ = error;
                thread::sleep(Duration::from_millis(20));
            }
            Err(error) => {
                return Err(BrowserError::Io(format!(
                    "connect sidecar socket {}: {error}",
                    socket.display()
                )));
            }
        }
    }
}

fn handle_frame_event(value: &Value, surface: &NativeSurface, cell: &StatusCell) {
    let tab_id = value.get("tabId").and_then(Value::as_str).unwrap_or_default();
    let seq = value.get("seq").and_then(Value::as_u64).unwrap_or(0);
    let width = value.get("width").and_then(Value::as_u64).unwrap_or(0) as u32;
    let height = value.get("height").and_then(Value::as_u64).unwrap_or(0) as u32;
    let format = value.get("format").and_then(Value::as_str).unwrap_or_default();
    let encoding = value.get("encoding").and_then(Value::as_str).unwrap_or_default();
    let data = value.get("data").and_then(Value::as_str).unwrap_or_default();
    let mut error = None;
    let mut hash = String::new();
    let mut bytes_len = 0usize;
    let mut summary: Option<FrameSummary> = None;
    if format != "bgra8" || encoding != "base64" {
        error = Some(format!("unsupported frame format {format}/{encoding}"));
    } else {
        match base64::engine::general_purpose::STANDARD.decode(data) {
            Ok(pixels) => {
                bytes_len = pixels.len();
                let expected = width as usize * height as usize * 4;
                if pixels.len() != expected {
                    error = Some(format!(
                        "frame size mismatch: got {} bytes, expected {expected}",
                        pixels.len()
                    ));
                } else {
                    hash = fnv1a_hex(&pixels);
                    let rgba_at = |x: u32, y: u32| -> [u8; 4] {
                        if x >= width || y >= height {
                            return [0, 0, 0, 0];
                        }
                        let i = ((y * width + x) * 4) as usize;
                        [pixels[i + 2], pixels[i + 1], pixels[i], pixels[i + 3]]
                    };
                    summary = Some(FrameSummary {
                        width,
                        height,
                        chrome: rgba_at(4.min(width.saturating_sub(1)), 4.min(height.saturating_sub(1))),
                        background: rgba_at(width.saturating_sub(20), height.saturating_sub(20)),
                        button: rgba_at(180.min(width.saturating_sub(1)), 134.min(height.saturating_sub(1))),
                    });
                    let frame = ByteFrame {
                        width,
                        height,
                        format: Format::Bgra,
                        color: ColorInfo::default(),
                        planes: [pixels, Vec::new()],
                    };
                    if let Err(message) = surface.push_bytes(frame, seq) {
                        error = Some(format!("native surface push failed: {message}"));
                    }
                }
            }
            Err(decode) => error = Some(format!("invalid base64 frame: {decode}")),
        }
    }
    let mut status = cell.status.lock().unwrap_or_else(|e| e.into_inner());
    if !tab_id.is_empty() {
        status.tab_id = tab_id.to_string();
    }
    status.width = width;
    status.height = height;
    status.last_seq = seq;
    status.last_frame_bytes = bytes_len;
    status.last_frame_hash = hash;
    if summary.is_some() {
        status.last_frame = summary;
    }
    if let Some(message) = error {
        status.last_error = Some(message);
    } else {
        status.frames += 1;
        status.last_error = None;
    }
    drop(status);
    cell.changed.notify_all();
}

impl Drop for BrowserPane {
    fn drop(&mut self) {
        let _ = self.surface.clear();
        if let Some(child) = self.child.lock().unwrap_or_else(|e| e.into_inner()).as_mut() {
            let _ = child.kill();
            let _ = child.wait();
        }
    }
}

/// Builds the Rune element that displays the pane's NativeSurface.
pub fn surface_element(surface: &NativeSurface) -> rune::El {
    rune::el()
        .key("browser-surface")
        .w_full()
        .h_full()
        .native_surface(surface, SurfaceFit::Fill)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ready_frame_validates_protocol_version() {
        let ok = parse_ready(&json!({
            "protocolVersion": 1,
            "engine": "deepzora-browser-engine",
            "backend": "synthetic-windowless",
            "pid": 7,
        }))
        .unwrap();
        assert_eq!(ok.0, 1);
        assert_eq!(ok.1, "deepzora-browser-engine");
        assert_eq!(ok.2, "synthetic-windowless");
        assert_eq!(ok.3, 7);
        assert!(parse_ready(&json!({"protocolVersion": 2})).is_err());
        assert!(parse_ready(&json!({})).is_err());
    }

    #[test]
    fn fnv_hash_is_stable() {
        assert_eq!(fnv1a_hex(b""), "cbf29ce484222325");
        assert_eq!(fnv1a_hex(b"hello"), "a430d84680aabd0b");
    }
}
