//! Deterministic windowless page renderer used by the browser sidecar prototype.
//!
//! The engine speaks the same frame contract a CEF \`RenderHandler::OnPaint\`
//! backend would hand over: packed BGRA pixels plus damage state and input
//! events over the sidecar socket. Replacing this renderer with CEF means
//! wiring \`OnPaint\` into \`Page::render\`'s output slot and forwarding input
//! through \`CefBrowserHost::SendMouseEvent/SendKeyEvent\`; the protocol and Rune
//! surface path stay unchanged.

use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use serde_json::{Value, json};

pub const CHROME_HEIGHT: i32 = 44;
const BUTTON_X: i32 = 32;
const BUTTON_Y: i32 = 112;
const BUTTON_W: i32 = 176;
const BUTTON_H: i32 = 44;
const MAX_TEXT: usize = 120;
const MAX_SCROLL: i32 = 160;
pub const SELECT_OPTIONS: [&str; 3] = ["Alpha", "Beta", "Gamma"];
const TEXTBOX_X: i32 = 32;
const TEXTBOX_Y: i32 = 176;
const TEXTBOX_W: i32 = 220;
const TEXTBOX_H: i32 = 30;
const SELECT_X: i32 = 32;
const SELECT_Y: i32 = 216;
const SELECT_W: i32 = 180;
const SELECT_H: i32 = 32;
const UPLOAD_X: i32 = 32;
const UPLOAD_Y: i32 = 252;
const UPLOAD_W: i32 = 120;
const UPLOAD_H: i32 = 32;
const DOWNLOAD_X: i32 = 32;
const DOWNLOAD_Y: i32 = 288;
const DOWNLOAD_W: i32 = 200;
const DOWNLOAD_H: i32 = 24;
const DOWNLOAD_DELAY: Duration = Duration::from_millis(120);

pub const COLOR_CHROME: [u8; 3] = [28, 32, 40];
pub const COLOR_ADDRESS: [u8; 3] = [55, 62, 74];
pub const COLOR_BUTTON: [u8; 3] = [37, 99, 235];
pub const COLOR_BUTTON_HIGHLIGHT: [u8; 3] = [234, 88, 12];
pub const COLOR_MARKER: [u8; 3] = [220, 38, 38];
pub const COLOR_POINTER: [u8; 3] = [147, 51, 234];
pub const COLOR_TEXT: [u8; 3] = [20, 24, 32];
pub const COLOR_LIGHT_TEXT: [u8; 3] = [240, 244, 250];
pub const BACKGROUNDS: [[u8; 3]; 4] = [
    [232, 240, 246],
    [244, 236, 228],
    [232, 245, 236],
    [240, 234, 246],
];

#[derive(Debug, Clone)]
pub struct DownloadRecord {
    pub id: String,
    pub url: String,
    pub filename: String,
    pub directory: PathBuf,
    pub state: String,
    pub bytes: u64,
    pub path: Option<PathBuf>,
    pub content: String,
    pub ready_at: Instant,
}

#[derive(Debug, Clone)]
pub struct Element {
    pub id: &'static str,
    pub ref_id: &'static str,
    pub role: &'static str,
    pub name: &'static str,
    pub x: i32,
    pub y: i32,
    pub width: i32,
    pub height: i32,
}

#[derive(Debug, Clone)]
pub struct ActOutcome {
    pub executed: bool,
    pub reason: String,
    pub changed: bool,
}

#[derive(Debug, Clone)]
pub struct Page {
    pub tab_id: String,
    pub url: String,
    pub title: String,
    pub width: u32,
    pub height: u32,
    pub scroll_y: i32,
    pub clicks: u32,
    pub button_highlighted: bool,
    pub text: String,
    pub submitted: bool,
    pub selected_option: String,
    pub uploaded_files: Vec<String>,
    pub downloads: Vec<DownloadRecord>,
    pub next_download: u32,
    pub last_pointer: Option<(f32, f32)>,
    pub last_click: Option<(f32, f32)>,
    pub frame_seq: u64,
    pub frames_sent: u64,
}

pub fn normalize_url(raw: &str) -> Result<String, String> {
    let url = raw.trim();
    if url.is_empty() {
        return Err("url is empty".to_string());
    }
    if url.len() > 512 {
        return Err("url is too long".to_string());
    }
    if url.chars().any(|ch| ch.is_control() || ch.is_whitespace()) {
        return Err("url contains whitespace or control characters".to_string());
    }
    let lower = url.to_ascii_lowercase();
    if lower.starts_with("https://") || lower.starts_with("http://") || lower.starts_with("about:") {
        Ok(url.to_string())
    } else {
        Err("url scheme is not allowed; only http, https and about are supported".to_string())
    }
}

fn title_for(url: &str) -> String {
    let rest = url
        .split_once("://")
        .map(|(_, rest)| rest)
        .unwrap_or(url);
    let host = rest.split('/').next().unwrap_or(rest);
    if host.is_empty() {
        "Deepzora Test Page".to_string()
    } else {
        format!("Deepzora Test Page - {host}")
    }
}

fn palette_index(url: &str) -> usize {
    let mut hash: u64 = 0xcbf29ce484222325;
    for byte in url.as_bytes() {
        hash ^= u64::from(*byte);
        hash = hash.wrapping_mul(0x100000001b3);
    }
    (hash % BACKGROUNDS.len() as u64) as usize
}

impl Page {
    pub fn new(tab_id: String, url: &str, width: u32, height: u32) -> Result<Self, String> {
        let url = normalize_url(url)?;
        Ok(Self {
            tab_id,
            title: title_for(&url),
            url,
            width: width.clamp(64, 4096),
            height: height.clamp(64, 4096),
            scroll_y: 0,
            clicks: 0,
            button_highlighted: false,
            text: String::new(),
            submitted: false,
            selected_option: SELECT_OPTIONS[0].to_string(),
            uploaded_files: Vec::new(),
            downloads: Vec::new(),
            next_download: 0,
            last_pointer: None,
            last_click: None,
            frame_seq: 0,
            frames_sent: 0,
        })
    }

    pub fn background_rgb(&self) -> [u8; 3] {
        BACKGROUNDS[palette_index(&self.url)]
    }

    pub fn button_rect(&self) -> (i32, i32, i32, i32) {
        (
            BUTTON_X,
            BUTTON_Y - self.scroll_y,
            BUTTON_X + BUTTON_W,
            BUTTON_Y - self.scroll_y + BUTTON_H,
        )
    }

    pub fn button_color_rgb(&self) -> [u8; 3] {
        if self.button_highlighted {
            COLOR_BUTTON_HIGHLIGHT
        } else {
            COLOR_BUTTON
        }
    }

    pub fn navigate(&mut self, url: &str) -> Result<(), String> {
        let next = normalize_url(url)?;
        self.url = next;
        self.title = title_for(&self.url);
        self.scroll_y = 0;
        self.last_click = None;
        Ok(())
    }

    pub fn resize(&mut self, width: u32, height: u32) {
        self.width = width.clamp(64, 4096);
        self.height = height.clamp(64, 4096);
    }

    pub fn pointer_move(&mut self, x: f32, y: f32) -> bool {
        let next = (x.clamp(0.0, self.width as f32), y.clamp(0.0, self.height as f32));
        let changed = self
            .last_pointer
            .map(|(px, py)| (px - next.0).abs() > 0.25 || (py - next.1).abs() > 0.25)
            .unwrap_or(true);
        self.last_pointer = Some(next);
        changed
    }

    pub fn click(&mut self, x: f32, y: f32) -> bool {
        let (x0, y0, x1, y1) = self.button_rect();
        let inside = x >= x0 as f32 && x < x1 as f32 && y >= y0 as f32 && y < y1 as f32;
        self.last_click = Some((x.clamp(0.0, self.width as f32), y.clamp(0.0, self.height as f32)));
        if inside {
            self.clicks += 1;
            self.button_highlighted = !self.button_highlighted;
        }
        true
    }

    pub fn type_text(&mut self, text: &str) -> bool {
        let mut changed = false;
        for ch in text.chars() {
            if ch.is_control() {
                continue;
            }
            if self.text.chars().count() < MAX_TEXT {
                if !changed {
                    self.submitted = false;
                }
                self.text.push(ch);
                changed = true;
            }
        }
        changed
    }

    pub fn key(&mut self, key: &str) -> bool {
        match key {
            "Backspace" => self.text.pop().is_some(),
            "Enter" => {
                let changed = !self.text.is_empty() && !self.submitted;
                if !self.text.is_empty() {
                    self.submitted = true;
                }
                changed
            }
            "Escape" => {
                let changed = !self.text.is_empty() || self.submitted;
                self.text.clear();
                self.submitted = false;
                changed
            }
            "Control+a" | "Meta+a" | "Cmd+a" => {
                let changed = !self.text.is_empty();
                self.text.clear();
                self.submitted = false;
                changed
            }
            "Tab" => true,
            _ => false,
        }
    }

    pub fn elements(&self) -> Vec<Element> {
        let scroll = self.scroll_y;
        vec![
            Element {
                id: "btn",
                ref_id: "e1",
                role: "button",
                name: "Click me",
                x: BUTTON_X,
                y: BUTTON_Y - scroll,
                width: BUTTON_W,
                height: BUTTON_H,
            },
            Element {
                id: "txt",
                ref_id: "e2",
                role: "textbox",
                name: "Search",
                x: TEXTBOX_X,
                y: TEXTBOX_Y - scroll,
                width: TEXTBOX_W,
                height: TEXTBOX_H,
            },
            Element {
                id: "sel",
                ref_id: "e3",
                role: "combobox",
                name: "Mode",
                x: SELECT_X,
                y: SELECT_Y - scroll,
                width: SELECT_W,
                height: SELECT_H,
            },
            Element {
                id: "upload",
                ref_id: "e4",
                role: "button",
                name: "Upload",
                x: UPLOAD_X,
                y: UPLOAD_Y - scroll,
                width: UPLOAD_W,
                height: UPLOAD_H,
            },
            Element {
                id: "download",
                ref_id: "e5",
                role: "link",
                name: "Download report",
                x: DOWNLOAD_X,
                y: DOWNLOAD_Y - scroll,
                width: DOWNLOAD_W,
                height: DOWNLOAD_H,
            },
        ]
    }

    pub fn element_by_ref(&self, ref_id: &str) -> Option<Element> {
        self.elements().into_iter().find(|element| element.ref_id == ref_id)
    }

    pub fn element_rect_by_ref(&self, ref_id: &str) -> Option<(i32, i32, i32, i32)> {
        self.element_by_ref(ref_id)
            .map(|element| (element.x, element.y, element.x + element.width, element.y + element.height))
    }

    fn element_json(&self, element: &Element) -> Value {
        let mut value = json!({
            "id": element.id,
            "ref": element.ref_id,
            "role": element.role,
            "name": element.name,
            "rect": {"x": element.x, "y": element.y, "width": element.width, "height": element.height},
        });
        let object = value.as_object_mut().expect("element object");
        match element.id {
            "btn" => {
                object.insert("pressed".to_string(), json!(self.button_highlighted));
                object.insert("clicks".to_string(), json!(self.clicks));
            }
            "txt" => {
                object.insert("value".to_string(), json!(self.text));
                object.insert("editable".to_string(), json!(true));
                object.insert("submitted".to_string(), json!(self.submitted));
            }
            "sel" => {
                object.insert("value".to_string(), json!(self.selected_option));
                object.insert("options".to_string(), json!(SELECT_OPTIONS));
            }
            "upload" => {
                object.insert("files".to_string(), json!(self.uploaded_files));
            }
            "download" => {
                object.insert("download".to_string(), json!(true));
            }
            _ => {}
        }
        value
    }

    fn selector_matches(selector: &str, element: &Element) -> bool {
        let selector = selector.trim();
        if selector.is_empty() {
            return true;
        }
        if let Some(rest) = selector.strip_prefix("ref=") {
            return element.ref_id == rest;
        }
        if let Some(rest) = selector.strip_prefix('#') {
            return element.id == rest;
        }
        if let Some(rest) = selector.strip_prefix("[role=") {
            return rest.trim_end_matches(']') == element.role;
        }
        element.id == selector || element.ref_id == selector
    }

    fn tree_for(&self, elements: &[Element], include_heading: bool) -> String {
        let mut lines: Vec<String> = Vec::new();
        if include_heading {
            lines.push("heading \"Deepzora Browser\"".to_string());
        }
        for element in elements {
            let mut line = format!("{} \"{}\"", element.role, element.name);
            match element.id {
                "btn" => {
                    if self.button_highlighted {
                        line.push_str(" [pressed]");
                    }
                }
                "txt" => {
                    line.push_str(&format!(" [value=\"{}\"]", self.text.replace('"', "\\\"")));
                    if self.submitted {
                        line.push_str(" [submitted]");
                    }
                }
                "sel" => {
                    line.push_str(&format!(" [value=\"{}\"] [options={}]", self.selected_option, SELECT_OPTIONS.join(",")));
                }
                "upload" => {
                    if !self.uploaded_files.is_empty() {
                        line.push_str(&format!(" [files={}]", self.uploaded_files.len()));
                    }
                }
                _ => {}
            }
            line.push_str(&format!(" ref={}", element.ref_id));
            lines.push(line);
        }
        lines.join("\n")
    }

    pub fn snapshot(&self) -> Value {
        self.snapshot_with_selector("")
    }

    pub fn snapshot_with_selector(&self, selector: &str) -> Value {
        let all = self.elements();
        let elements: Vec<Element> = all
            .into_iter()
            .filter(|element| Self::selector_matches(selector, element))
            .collect();
        let include_heading = selector.trim().is_empty();
        let tree = self.tree_for(&elements, include_heading);
        let refs = elements.iter().filter(|element| !element.ref_id.is_empty()).count();
        let elements_json: Vec<Value> = elements.iter().map(|element| self.element_json(element)).collect();
        json!({
            "tabId": self.tab_id,
            "url": self.url,
            "title": self.title,
            "width": self.width,
            "height": self.height,
            "scrollY": self.scroll_y,
            "clicks": self.clicks,
            "buttonHighlighted": self.button_highlighted,
            "buttonColor": self.button_color_rgb(),
            "background": self.background_rgb(),
            "text": self.text,
            "submitted": self.submitted,
            "selectedOption": self.selected_option,
            "uploadedFiles": self.uploaded_files,
            "lastClick": self.last_click.map(|(x, y)| json!([x, y])),
            "lastPointer": self.last_pointer.map(|(x, y)| json!([x, y])),
            "framesSent": self.frames_sent,
            "lastSeq": self.frame_seq,
            "tree": tree,
            "refs": refs,
            "elements": elements_json,
            "downloads": self.downloads_json(),
        })
    }

    pub fn act(&mut self, action: &str, params: &Value) -> ActOutcome {
        let ref_id = params.get("ref").and_then(Value::as_str).unwrap_or_default();
        let text = params.get("text").and_then(Value::as_str).unwrap_or_default();
        let keys = params.get("keys").and_then(Value::as_str).unwrap_or_default();
        let submit = params.get("submit").and_then(Value::as_bool).unwrap_or(false);
        let options: Vec<String> = params
            .get("options")
            .and_then(Value::as_array)
            .map(|items| items.iter().filter_map(Value::as_str).map(str::to_string).collect())
            .unwrap_or_default();
        let files: Vec<String> = params
            .get("files")
            .and_then(Value::as_array)
            .map(|items| items.iter().filter_map(Value::as_str).map(str::to_string).collect())
            .unwrap_or_default();
        let delta_x = params.get("deltaX").and_then(Value::as_f64).unwrap_or(0.0);
        let delta_y = params.get("deltaY").and_then(Value::as_f64).unwrap_or(0.0);
        let directory = params.get("directory").and_then(Value::as_str);
        let fail = |reason: String| ActOutcome { executed: false, reason, changed: false };
        match action {
            "click" => {
                let Some(element) = self.element_by_ref(ref_id) else {
                    return fail(if ref_id.is_empty() { "this action needs a ref".to_string() } else { format!("element not found: {ref_id}") });
                };
                let cx = (element.x + element.width / 2) as f32;
                let cy = (element.y + element.height / 2) as f32;
                self.click(cx, cy);
                if element.id == "download" {
                    self.create_download(directory);
                }
                ActOutcome { executed: true, reason: String::new(), changed: true }
            }
            "type" => {
                if ref_id != "e2" {
                    return fail(if ref_id.is_empty() { "this action needs a ref".to_string() } else { "element is not editable".to_string() });
                }
                let mut changed = self.type_text(text);
                if submit {
                    if !self.submitted {
                        self.submitted = true;
                        changed = true;
                    }
                }
                ActOutcome { executed: true, reason: String::new(), changed }
            }
            "press" => {
                let trimmed = keys.trim();
                if trimmed.is_empty() {
                    return fail("press needs keys".to_string());
                }
                match trimmed {
                    "Enter" | "Escape" | "Backspace" | "Tab" | "Control+a" | "Meta+a" | "Cmd+a" => {
                        let changed = self.key(trimmed);
                        ActOutcome { executed: true, reason: String::new(), changed }
                    }
                    other => fail(format!("unsupported key: {other}")),
                }
            }
            "scroll" => {
                if delta_x == 0.0 && delta_y == 0.0 {
                    return fail("scroll deltas are both zero".to_string());
                }
                let changed = if delta_y != 0.0 { self.scroll(delta_y as f32) } else { false };
                ActOutcome { executed: true, reason: String::new(), changed }
            }
            "select" => {
                if ref_id != "e3" {
                    return fail(if ref_id.is_empty() { "this action needs a ref".to_string() } else { "element is not a select".to_string() });
                }
                if options.is_empty() {
                    return fail("select needs options".to_string());
                }
                if options.len() != 1 {
                    return fail("single select accepts one option".to_string());
                }
                let option = &options[0];
                if !SELECT_OPTIONS.contains(&option.as_str()) {
                    return fail(format!("option not found: {option}"));
                }
                let changed = self.selected_option != *option;
                self.selected_option = option.clone();
                ActOutcome { executed: true, reason: String::new(), changed }
            }
            "upload" => {
                if ref_id != "e4" {
                    return fail(if ref_id.is_empty() { "upload needs a ref".to_string() } else { "element is not a file input".to_string() });
                }
                if files.is_empty() {
                    return fail("upload needs files".to_string());
                }
                let changed = self.uploaded_files != files;
                self.uploaded_files = files;
                ActOutcome { executed: true, reason: String::new(), changed }
            }
            other => fail(format!("unsupported action: {other}")),
        }
    }

    fn create_download(&mut self, directory: Option<&str>) {
        self.next_download += 1;
        let sequence = self.next_download;
        let filename = format!("deepzora-report-{sequence}.txt");
        let origin = self
            .url
            .split_once("://")
            .map(|(scheme, rest)| format!("{scheme}://{}", rest.split('/').next().unwrap_or(rest)))
            .filter(|origin| origin.len() > 3)
            .unwrap_or_else(|| "https://deepzora.test".to_string());
        let url = format!("{origin}/download/{filename}");
        let directory = directory
            .map(PathBuf::from)
            .unwrap_or_else(|| std::env::temp_dir().join("deepzora-browser").join(&self.tab_id));
        let content = format!("WP11 browser download {sequence} from {}\n", self.url);
        self.downloads.push(DownloadRecord {
            id: format!("dl-{sequence}"),
            url,
            filename,
            directory,
            state: "progressing".to_string(),
            bytes: 0,
            path: None,
            content,
            ready_at: Instant::now() + DOWNLOAD_DELAY,
        });
    }

    fn finalize_due_downloads(&mut self) {
        let now = Instant::now();
        for download in &mut self.downloads {
            if download.state != "progressing" || now < download.ready_at {
                continue;
            }
            let directory = download.directory.clone();
            if std::fs::create_dir_all(&directory).is_err() {
                download.state = "interrupted".to_string();
                continue;
            }
            let target = unique_download_path(&directory, &download.filename);
            match std::fs::write(&target, download.content.as_bytes()) {
                Ok(()) => {
                    download.path = Some(target);
                    download.bytes = download.content.len() as u64;
                    download.state = "completed".to_string();
                }
                Err(_) => {
                    download.state = "interrupted".to_string();
                }
            }
        }
    }

    pub fn downloads_json(&self) -> Vec<Value> {
        self.downloads
            .iter()
            .map(|download| {
                json!({
                    "id": download.id,
                    "url": download.url,
                    "path": download.path.as_ref().map(|path| path.to_string_lossy().into_owned()).unwrap_or_default(),
                    "state": download.state,
                    "bytes": download.bytes,
                })
            })
            .collect()
    }

    pub fn downloads(&mut self, wait_for_ms: u64) -> Vec<Value> {
        self.finalize_due_downloads();
        if wait_for_ms > 0 {
            let deadline = Instant::now() + Duration::from_millis(wait_for_ms.min(60_000));
            loop {
                let next_due = self
                    .downloads
                    .iter()
                    .filter(|download| download.state == "progressing")
                    .map(|download| download.ready_at)
                    .min();
                let Some(next_due) = next_due else { break };
                let now = Instant::now();
                if now >= deadline {
                    break;
                }
                let sleep_for = next_due.saturating_duration_since(now).min(Duration::from_millis(10));
                std::thread::sleep(sleep_for.max(Duration::from_millis(1)));
                self.finalize_due_downloads();
            }
        }
        self.downloads_json()
    }

    pub fn scroll(&mut self, dy: f32) -> bool {
        let next = (self.scroll_y + dy.round() as i32).clamp(0, MAX_SCROLL);
        if next != self.scroll_y {
            self.scroll_y = next;
            true
        } else {
            false
        }
    }

    /// Renders the current page into packed BGRA pixels (CEF OnPaint layout).
    pub fn render(&self) -> Vec<u8> {
        let width = self.width as i32;
        let height = self.height as i32;
        let mut buf = vec![0u8; (width * height * 4) as usize];
        let background = self.background_rgb();
        for pixel in buf.chunks_exact_mut(4) {
            pixel[0] = background[2];
            pixel[1] = background[1];
            pixel[2] = background[0];
            pixel[3] = 255;
        }
        // Browser chrome + address field.
        fill_rect(&mut buf, width, height, 0, 0, width, CHROME_HEIGHT, COLOR_CHROME);
        fill_rect(&mut buf, width, height, 14, 9, width - 28, CHROME_HEIGHT - 18, COLOR_ADDRESS);
        let url_text = self.url.to_uppercase();
        blit_text(&mut buf, width, height, 22, 14, &url_text, COLOR_LIGHT_TEXT, 2, width - 44);
        // Heading and scrollable content.
        blit_text(
            &mut buf,
            width,
            height,
            32,
            (62 - self.scroll_y).max(CHROME_HEIGHT + 4),
            "DEEPZORA BROWSER",
            COLOR_TEXT,
            2,
            width - 64,
        );
        let (bx0, by0, bx1, by1) = self.button_rect();
        fill_rect(&mut buf, width, height, bx0, by0, bx1, by1, self.button_color_rgb());
        blit_text(
            &mut buf,
            width,
            height,
            bx0 + 16,
            by0 + 15,
            "CLICK ME",
            COLOR_LIGHT_TEXT,
            2,
            BUTTON_W - 32,
        );
        // Textbox, select, upload and download link (same rects as Page::elements).
        let tb_y = TEXTBOX_Y - self.scroll_y;
        fill_rect(&mut buf, width, height, TEXTBOX_X, tb_y, TEXTBOX_X + TEXTBOX_W, tb_y + TEXTBOX_H, [250, 250, 252]);
        fill_rect(&mut buf, width, height, TEXTBOX_X, tb_y, TEXTBOX_X + TEXTBOX_W, tb_y + 2, [100, 110, 125]);
        fill_rect(&mut buf, width, height, TEXTBOX_X, tb_y + TEXTBOX_H - 2, TEXTBOX_X + TEXTBOX_W, tb_y + TEXTBOX_H, [100, 110, 125]);
        let shown = format!("{}_", self.text.to_uppercase());
        blit_text(&mut buf, width, height, TEXTBOX_X + 6, tb_y + 8, &shown, COLOR_TEXT, 2, TEXTBOX_W - 12);
        let sel_y = SELECT_Y - self.scroll_y;
        fill_rect(&mut buf, width, height, SELECT_X, sel_y, SELECT_X + SELECT_W, sel_y + SELECT_H, [245, 245, 250]);
        blit_text(&mut buf, width, height, SELECT_X + 6, sel_y + 9, &self.selected_option.to_uppercase(), COLOR_TEXT, 2, SELECT_W - 12);
        let up_y = UPLOAD_Y - self.scroll_y;
        fill_rect(&mut buf, width, height, UPLOAD_X, up_y, UPLOAD_X + UPLOAD_W, up_y + UPLOAD_H, [230, 235, 245]);
        let upload_label = if self.uploaded_files.is_empty() { "UPLOAD".to_string() } else { format!("UPLOAD {}", self.uploaded_files.len()) };
        blit_text(&mut buf, width, height, UPLOAD_X + 6, up_y + 9, &upload_label, COLOR_TEXT, 2, UPLOAD_W - 12);
        blit_text(&mut buf, width, height, DOWNLOAD_X, DOWNLOAD_Y - self.scroll_y, "DOWNLOAD REPORT", COLOR_BUTTON, 2, DOWNLOAD_W);
        if let Some((x, y)) = self.last_click {
            let cx = x.round() as i32;
            let cy = y.round() as i32;
            fill_rect(&mut buf, width, height, cx - 4, cy - 4, cx + 4, cy - 2, COLOR_MARKER);
            fill_rect(&mut buf, width, height, cx - 4, cy + 2, cx + 4, cy + 4, COLOR_MARKER);
            fill_rect(&mut buf, width, height, cx - 4, cy - 2, cx - 2, cy + 2, COLOR_MARKER);
            fill_rect(&mut buf, width, height, cx + 2, cy - 2, cx + 4, cy + 2, COLOR_MARKER);
        }
        if let Some((x, y)) = self.last_pointer {
            let px = x.round() as i32;
            let py = y.round() as i32;
            fill_rect(&mut buf, width, height, px - 2, py - 2, px + 2, py + 2, COLOR_POINTER);
        }
        buf
    }
}

fn unique_download_path(directory: &Path, filename: &str) -> PathBuf {
    let candidate = directory.join(filename);
    if !candidate.exists() {
        return candidate;
    }
    let path = Path::new(filename);
    let stem = path.file_stem().and_then(|value| value.to_str()).unwrap_or("download");
    let extension = path.extension().and_then(|value| value.to_str()).unwrap_or("");
    for index in 1..10_000 {
        let name = if extension.is_empty() {
            format!("{stem}-{index}")
        } else {
            format!("{stem}-{index}.{extension}")
        };
        let candidate = directory.join(name);
        if !candidate.exists() {
            return candidate;
        }
    }
    directory.join(format!("{stem}-overflow"))
}

fn fill_rect(
    buf: &mut [u8],
    width: i32,
    height: i32,
    x0: i32,
    y0: i32,
    x1: i32,
    y1: i32,
    rgb: [u8; 3],
) {
    let x0 = x0.clamp(0, width);
    let x1 = x1.clamp(0, width);
    let y0 = y0.clamp(0, height);
    let y1 = y1.clamp(0, height);
    if x1 <= x0 || y1 <= y0 {
        return;
    }
    for y in y0..y1 {
        for x in x0..x1 {
            let index = ((y * width + x) * 4) as usize;
            buf[index] = rgb[2];
            buf[index + 1] = rgb[1];
            buf[index + 2] = rgb[0];
            buf[index + 3] = 255;
        }
    }
}

fn glyph(ch: char) -> [u8; 7] {
    match ch {
        'A' => [0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11],
        'B' => [0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E],
        'C' => [0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E],
        'D' => [0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E],
        'E' => [0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F],
        'F' => [0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10],
        'G' => [0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0E],
        'H' => [0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11],
        'I' => [0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E],
        'J' => [0x07, 0x02, 0x02, 0x02, 0x02, 0x12, 0x0C],
        'K' => [0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11],
        'L' => [0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F],
        'M' => [0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11],
        'N' => [0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11],
        'O' => [0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E],
        'P' => [0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10],
        'Q' => [0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D],
        'R' => [0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11],
        'S' => [0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E],
        'T' => [0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04],
        'U' => [0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E],
        'V' => [0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04],
        'W' => [0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11],
        'X' => [0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11],
        'Y' => [0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04],
        'Z' => [0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F],
        '0' => [0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E],
        '1' => [0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E],
        '2' => [0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F],
        '3' => [0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E],
        '4' => [0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02],
        '5' => [0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E],
        '6' => [0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E],
        '7' => [0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08],
        '8' => [0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E],
        '9' => [0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C],
        ':' => [0x00, 0x04, 0x04, 0x00, 0x04, 0x04, 0x00],
        '/' => [0x00, 0x01, 0x02, 0x04, 0x08, 0x10, 0x00],
        '.' => [0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C],
        '-' => [0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00],
        '_' => [0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x1F],
        '?' => [0x0E, 0x11, 0x01, 0x02, 0x04, 0x00, 0x04],
        '=' => [0x00, 0x00, 0x1F, 0x00, 0x1F, 0x00, 0x00],
        '+' => [0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00],
        _ => [0x00; 7],
    }
}

fn blit_text(
    buf: &mut [u8],
    width: i32,
    height: i32,
    x: i32,
    y: i32,
    text: &str,
    rgb: [u8; 3],
    scale: i32,
    max_width: i32,
) {
    let advance = 6 * scale;
    let max_chars = (max_width / advance).max(0) as usize;
    for (index, ch) in text.chars().take(max_chars).enumerate() {
        let rows = glyph(ch.to_ascii_uppercase());
        let gx = x + index as i32 * advance;
        for (row, bits) in rows.iter().enumerate() {
            for col in 0..5 {
                if bits & (1 << (4 - col)) != 0 {
                    fill_rect(
                        buf,
                        width,
                        height,
                        gx + col * scale,
                        y + row as i32 * scale,
                        gx + (col + 1) * scale,
                        y + (row as i32 + 1) * scale,
                        rgb,
                    );
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn url_policy_rejects_local_and_script_schemes() {
        assert!(normalize_url("https://deepzora.test/docs").is_ok());
        assert!(normalize_url("http://127.0.0.1:8080/").is_ok());
        assert!(normalize_url("about:blank").is_ok());
        assert!(normalize_url("file:///etc/passwd").is_err());
        assert!(normalize_url("javascript:alert(1)").is_err());
        assert!(normalize_url("data:text/html,hi").is_err());
        assert!(normalize_url("").is_err());
    }

    #[test]
    fn snapshot_actions_and_downloads_roundtrip() {
        let mut page = Page::new("tab-1".into(), "https://deepzora.test/docs", 480, 320).unwrap();
        let snapshot = page.snapshot();
        assert_eq!(snapshot.get("refs").and_then(Value::as_u64), Some(5));
        let tree = snapshot.get("tree").and_then(Value::as_str).unwrap();
        assert!(tree.contains("heading \"Deepzora Browser\""));
        assert!(tree.contains("button \"Click me\" ref=e1"));
        assert!(tree.contains("link \"Download report\" ref=e5"));
        assert_eq!(page.snapshot_with_selector("#btn").get("refs").and_then(Value::as_u64), Some(1));

        assert!(page.act("click", &json!({"ref": "e1"})).executed);
        assert!(page.button_highlighted);
        assert!(page.act("type", &json!({"ref": "e2", "text": "abc", "submit": true})).executed);
        assert_eq!(page.text, "abc");
        assert!(page.submitted);
        assert!(page.act("select", &json!({"ref": "e3", "options": ["Gamma"]})).executed);
        assert_eq!(page.selected_option, "Gamma");
        assert!(page.act("upload", &json!({"ref": "e4", "files": ["/tmp/a.txt"]})).executed);
        assert_eq!(page.uploaded_files, vec!["/tmp/a.txt".to_string()]);
        assert!(page.act("scroll", &json!({"deltaY": 100})).executed);
        assert_eq!(page.scroll_y, 100);
        assert!(!page.act("scroll", &json!({"deltaX": 0, "deltaY": 0})).executed);

        let dir = std::env::temp_dir().join(format!("wp11b-page-test-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        let outcome = page.act("click", &json!({"ref": "e5", "directory": dir.to_string_lossy()}));
        assert!(outcome.executed);
        let downloads = page.downloads(1000);
        assert_eq!(downloads.len(), 1);
        assert_eq!(downloads[0].get("state").and_then(Value::as_str), Some("completed"));
        let path = downloads[0].get("path").and_then(Value::as_str).unwrap();
        let content = std::fs::read_to_string(path).unwrap();
        assert_eq!(content, "WP11 browser download 1 from https://deepzora.test/docs\n");
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn click_toggles_button_and_renders_bgra_pixels() {
        let mut page = Page::new("tab-1".into(), "https://deepzora.test/docs", 480, 320).unwrap();
        let before = page.render();
        let pixel = |buf: &[u8], x: i32, y: i32| -> [u8; 4] {
            let i = ((y * 480 + x) * 4) as usize;
            [buf[i], buf[i + 1], buf[i + 2], buf[i + 3]]
        };
        assert_eq!(pixel(&before, 180, 134), [235, 99, 37, 255]);
        assert!(page.click(100.0, 130.0));
        assert_eq!(page.clicks, 1);
        assert!(page.button_highlighted);
        let after = page.render();
        assert_eq!(pixel(&after, 180, 134), [12, 88, 234, 255]);
    }
}
