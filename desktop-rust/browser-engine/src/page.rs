//! Deterministic windowless page renderer used by the browser sidecar prototype.
//!
//! The engine speaks the same frame contract a CEF \`RenderHandler::OnPaint\`
//! backend would hand over: packed BGRA pixels plus damage state and input
//! events over the sidecar socket. Replacing this renderer with CEF means
//! wiring \`OnPaint\` into \`Page::render\`'s output slot and forwarding input
//! through \`CefBrowserHost::SendMouseEvent/SendKeyEvent\`; the protocol and Rune
//! surface path stay unchanged.

use serde_json::{Value, json};

pub const CHROME_HEIGHT: i32 = 44;
const BUTTON_X: i32 = 32;
const BUTTON_Y: i32 = 112;
const BUTTON_W: i32 = 176;
const BUTTON_H: i32 = 44;
const TEXT_Y: i32 = 176;
const MAX_TEXT: usize = 120;
const MAX_SCROLL: i32 = 160;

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
                self.text.push(ch);
                changed = true;
            }
        }
        changed
    }

    pub fn key(&mut self, key: &str) -> bool {
        match key {
            "Backspace" => self.text.pop().is_some(),
            "Escape" => {
                let changed = !self.text.is_empty();
                self.text.clear();
                changed
            }
            _ => false,
        }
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

    pub fn snapshot(&self) -> Value {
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
            "lastClick": self.last_click.map(|(x, y)| json!([x, y])),
            "lastPointer": self.last_pointer.map(|(x, y)| json!([x, y])),
            "framesSent": self.frames_sent,
            "lastSeq": self.frame_seq,
        })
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
        if !self.text.is_empty() {
            let shown = format!("{}_", self.text.to_uppercase());
            blit_text(
                &mut buf,
                width,
                height,
                32,
                TEXT_Y - self.scroll_y,
                &shown,
                COLOR_TEXT,
                2,
                width - 64,
            );
        }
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
