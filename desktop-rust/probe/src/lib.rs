//! WP-02 probe: one Rune message component rendered on the desktop and compiled to WASM.
//!
//! It deliberately covers the capabilities WP-02 asks about first: Chinese text, a Markdown
//! table, streaming append, a composer with IME input, and copying the last message.
#![forbid(unsafe_code)]

use rune::tok::{self, type_};
use rune::{AppSpec, Cx, El, ScrollSpec, TextEdit, Tx, col, el, row, text, text_input};
use rune_kit::{Kit, Markdown};

pub const STREAM_CHUNK: &str = "流式片段：追加的中文与 `inline code` 保持在同一行。";

const ASSISTANT_MARKDOWN: &str = "## 会议记录摘要\n\n- 资料检索完成，未修改源文件。\n- 写入前会请求批准。\n\n| 项目 | 状态 | 说明 |\n| --- | --- | --- |\n| 检索 | 完成 | 两份会议记录 |\n| 写入 | 待批准 | 仅生成摘要 |\n| 复制 | 可验证 | 选中后可复制表格 |\n";

pub struct State {
    pub messages: Vec<String>,
    pub draft: TextEdit,
    pub streamed: u32,
}

impl Default for State {
    fn default() -> Self {
        Self {
            messages: vec![
                "你好，我是 Deepzora 通用助手。请选择要整理的会议记录。".to_string(),
                ASSISTANT_MARKDOWN.to_string(),
            ],
            draft: TextEdit::new(""),
            streamed: 0,
        }
    }
}

pub fn send(state: &mut State, tx: &mut Tx) {
    if state.draft.text.trim().is_empty() {
        return;
    }
    state.messages.push(state.draft.text.clone());
    state.draft.clear();
    tx.scroll_to_bottom("messages");
}

pub fn append_stream_chunk(state: &mut State, tx: &mut Tx) {
    if let Some(last) = state.messages.last_mut() {
        last.push('\n');
        last.push_str(STREAM_CHUNK);
        state.streamed += 1;
        tx.scroll_to_bottom("messages");
    }
}

fn header(t: tok::Theme, dark: bool) -> El {
    let _ = dark;
    row()
        .key("header")
        .role("toolbar")
        .label("会话操作")
        .w_full()
        .center_y()
        .gap(8.0)
        .child(text("Deepzora · 通用助手").font(type_::TITLE).color(t.text).grow(1.0))
        .child(
            el().key("copy-last")
                .role("button")
                .label("复制最后一条")
                .focusable(true)
                .h(36.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.card)
                .child(text("复制最后一条").font(type_::LABEL).color(t.text_secondary))
                .on_press(|s: &mut State, tx: &mut Tx| {
                    if let Some(message) = s.messages.last() {
                        tx.copy(message.clone());
                    }
                }),
        )
}

pub fn view(state: &State, cx: &mut Cx<State>) -> El {
    // Make Enter activate a focused button (keyboard path alongside pointer presses).
    cx.press_on_return();
    let dark = cx.system_dark();
    let t = tok::theme(dark);
    let k = Kit::neutral(dark);

    let mut messages = col().w_full().gap(12.0).py(12.0);
    for (i, message) in state.messages.iter().enumerate() {
        let body = Markdown::new(message.clone()).selectable(true).build(&k);
        messages = messages.child(
            col().key(format!("message-{i}")).w_full().gap(6.0).padding(14.0).radius(12.0).fill(t.card)
                .child(text(format!("消息 {}", i + 1)).font(type_::SECTION).color(t.text_secondary))
                .child(body),
        );
    }

    let composer = text_input(&state.draft, type_::BODY)
        .key("composer")
        .label("消息")
        .placeholder("给 Deepzora 发消息（支持中文输入法）", t.text_secondary)
        .color(t.text)
        .grow(1.0)
        .h(48.0)
        .padding(12.0)
        .radius(12.0)
        .fill(t.card)
        .on_edit(|s: &mut State| &mut s.draft)
        .on_submit(send);
    let send_button = el().key("send")
        .role("button")
        .label("发送")
        .disabled(state.draft.text.trim().is_empty())
        .h(48.0)
        .px(16.0)
        .center()
        .radius(12.0)
        .fill(t.control_off)
        .child(text("发送").font(type_::LABEL).color(t.text))
        .on_press(send);
    let stream_button = el().key("stream-next")
        .role("button")
        .label("追加流式片段")
        .focusable(true)
        .h(36.0)
        .px(10.0)
        .center()
        .radius(8.0)
        .fill(t.control_off)
        .child(text("追加流式片段").font(type_::LABEL).color(t.text))
        .on_press(append_stream_chunk);

    col().w_full().h_full().padding(16.0).gap(8.0).fill(t.bg)
        .child(header(t, dark))
        .child(
            col().key("messages")
                .w_full()
                .grow(1.0)
                .shrink()
                .scroll(ScrollSpec { stick_bottom: true })
                .child(messages),
        )
        .child(row().w_full().gap(8.0).center_y().child(stream_button))
        .child(row().w_full().gap(8.0).child(composer).child(send_button))
}

pub fn spec() -> AppSpec<State> {
    AppSpec::new("Deepzora UI Probe", (720.0, 760.0), State::default, view)
}

pub fn start() {
    #[cfg(target_arch = "wasm32")]
    rune::App::new(spec()).run();
    #[cfg(not(target_arch = "wasm32"))]
    rune::run(spec());
}

#[cfg(target_arch = "wasm32")]
#[wasm_bindgen::prelude::wasm_bindgen(start)]
pub fn wasm_start() {
    start();
}

#[cfg(test)]
mod tests {
    use super::*;
    use rune::{Env, Ime, Key, KeyEvent, Mods, Runtime};

    fn runtime_with(state: State) -> Runtime<State> {
        let mut rt = Runtime::new(
            state,
            view,
            (720.0, 760.0),
            Env { system_dark: true, scale: 1.0 },
        );
        rt.frame(0.0);
        rt
    }

    fn runtime() -> Runtime<State> {
        runtime_with(State::default())
    }

    #[test]
    fn stream_button_appends_markdown_chunk_and_keeps_table() {
        let mut rt = runtime();
        assert_eq!(rt.state.messages.len(), 2);
        let before = rt.state.messages.last().unwrap().len();
        let (x, y) = rt.find("stream-next").expect("stream button is present");
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(1.0 / 60.0);
        let after = rt.state.messages.last().unwrap();
        assert_eq!(rt.state.streamed, 1);
        assert!(after.len() > before);
        assert!(after.contains(STREAM_CHUNK));
        assert!(after.contains("| 项目 | 状态 | 说明 |"), "markdown table source stays intact");
    }

    #[test]
    fn copy_button_writes_last_message_to_clipboard() {
        let mut rt = runtime();
        let board = rune::clipboard::memory();
        rt.use_clipboard(&board);
        let (x, y) = rt.find("copy-last").expect("copy button is present");
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(1.0 / 60.0);
        let copied = board.content().expect("clipboard has content");
        assert_eq!(copied.text(), rt.state.messages.last().unwrap().as_str());
        assert!(copied.text().contains("| 项目 | 状态 | 说明 |"));
    }

    #[test]
    fn cross_block_drag_selection_copies_markdown_blocks() {
        let mut rt = runtime();
        let board = rune::clipboard::memory();
        rt.use_clipboard(&board);
        let elements = rt.elements();
        let heading = elements
            .iter()
            .find(|info| info.text.as_deref().is_some_and(|text| text.contains("会议记录摘要")))
            .unwrap_or_else(|| panic!("heading text element missing; texts={:?}", elements.iter().filter_map(|info| info.text.as_deref()).collect::<Vec<_>>()));
        let table_cell = elements
            .iter()
            .find(|info| info.text.as_deref().is_some_and(|text| text.contains("仅生成摘要")))
            .unwrap_or_else(|| panic!("table cell text element missing; texts={:?}", elements.iter().filter_map(|info| info.text.as_deref()).collect::<Vec<_>>()));
        let [hx, hy, _hw, hh] = heading.rect;
        let [lx, ly, lw, lh] = table_cell.rect;
        rt.pointer_down(hx + 2.0, hy + hh / 2.0);
        rt.pointer_move(hx + 12.0, hy + hh / 2.0);
        rt.pointer_move(lx + lw - 2.0, ly + lh / 2.0);
        rt.pointer_up(lx + lw - 2.0, ly + lh / 2.0);
        rt.frame(1.0 / 60.0);
        let cmd = Mods { cmd: true, ..Mods::default() };
        rt.key(KeyEvent { key: Key::Command('c'), mods: cmd });
        rt.frame(1.0 / 60.0);
        let copied = board.content().expect("cross-block selection produced clipboard content");
        let text = copied.text();
        assert!(text.contains("会议记录摘要"), "copied selection missing heading: {text:?}");
        assert!(text.contains("资料检索完成"), "copied selection missing list block: {text:?}");
        assert!(text.contains("仅生成摘要"), "copied selection missing table row: {text:?}");
    }

    #[test]
    fn focused_stream_button_activates_from_keyboard() {
        let mut rt = runtime();
        rt.update(|_, tx| tx.focus("stream-next", true));
        rt.frame(1.0 / 60.0);
        rt.key(KeyEvent { key: Key::Enter, mods: Mods::default() });
        rt.frame(1.0 / 60.0);
        assert_eq!(rt.state.streamed, 1, "Enter activates the focused button");
    }

    #[test]
    fn long_conversation_wheel_scroll_moves_messages() {
        let mut state = State::default();
        for i in 0..80 {
            state.messages.push(format!("第 {i} 条跟进消息：长会话滚动验证，保留中文与 Markdown **强调**。"));
        }
        let mut rt = runtime_with(state);
        let (_, before_y) = rt.find("message-81").expect("last message is laid out");
        for _ in 0..4 {
            rt.wheel(360.0, 380.0, 120.0);
            rt.frame(1.0 / 60.0);
        }
        let (_, after_y) = rt.find("message-81").expect("last message remains laid out");
        assert!(after_y > before_y, "wheel up should move content down: {before_y} -> {after_y}");
    }

    #[test]
    fn long_conversation_input_and_scroll_replay_p95() {
        use std::time::Instant;

        let mut state = State::default();
        for i in 0..120 {
            state.messages.push(format!(
                "第 {i} 条跟进消息：长会话性能回放，保留中文与 Markdown **强调**，并附带较长的说明文字模拟真实会话。"
            ));
        }
        let mut rt = runtime_with(state);
        let (cx, cy) = rt.find("composer").expect("composer is present");
        rt.pointer_down(cx, cy);
        rt.pointer_up(cx, cy);
        rt.frame(1.0 / 60.0);

        let mut input_ms = Vec::with_capacity(100);
        for _ in 0..100 {
            let started = Instant::now();
            rt.key(KeyEvent { key: Key::Text("a".to_string()), mods: Mods::default() });
            rt.frame(1.0 / 60.0);
            input_ms.push(started.elapsed().as_secs_f64() * 1000.0);
        }
        assert_eq!(rt.state.draft.text.len(), 100, "all replayed input events reached the composer");

        let mut scroll_ms = Vec::with_capacity(100);
        for i in 0..100 {
            let started = Instant::now();
            let dy = if i % 2 == 0 { 120.0 } else { -120.0 };
            rt.wheel(360.0, 380.0, dy);
            rt.frame(1.0 / 60.0);
            scroll_ms.push(started.elapsed().as_secs_f64() * 1000.0);
        }

        let percentile = |mut values: Vec<f64>, p: f64| {
            values.sort_by(f64::total_cmp);
            let index = ((values.len() as f64 * p).ceil() as usize).clamp(1, values.len()) - 1;
            values[index]
        };
        let input_p95 = percentile(input_ms.clone(), 0.95);
        let scroll_p95 = percentile(scroll_ms.clone(), 0.95);
        let input_max = input_ms.iter().copied().fold(0.0_f64, f64::max);
        let scroll_max = scroll_ms.iter().copied().fold(0.0_f64, f64::max);
        println!(
            "wp02-long-conversation-p95 messages={} input_events=100 scroll_events=100 input_p95_ms={:.2} scroll_p95_ms={:.2} input_max_ms={:.2} scroll_max_ms={:.2}",
            rt.state.messages.len(),
            input_p95,
            scroll_p95,
            input_max,
            scroll_max,
        );
        assert!(input_p95 < 250.0, "input p95 {input_p95:.2} ms exceeds 250 ms budget");
        assert!(scroll_p95 < 250.0, "scroll p95 {scroll_p95:.2} ms exceeds 250 ms budget");
    }

    #[test]
    fn long_conversation_stream_append_follows_bottom() {
        let mut state = State::default();
        for i in 0..120 {
            state.messages.push(format!("第 {i} 条长会话消息：验证边缘跟随与滚动回到底部。"));
        }
        let mut rt = runtime_with(state);
        let (_, initial_y) = rt.find("message-121").expect("last message is laid out");
        for _ in 0..4 {
            rt.wheel(360.0, 380.0, 120.0);
            rt.frame(1.0 / 60.0);
        }
        let (_, scrolled_y) = rt.find("message-121").expect("last message remains laid out after wheel");
        assert!(scrolled_y > initial_y, "wheel up should move content down: {initial_y} -> {scrolled_y}");

        rt.update(append_stream_chunk);
        for _ in 0..30 {
            rt.frame(1.0 / 60.0);
        }
        let (_, followed_y) = rt.find("message-121").expect("last message remains laid out after stream append");
        println!("wp02-edge-follow initial_y={initial_y:.2} scrolled_y={scrolled_y:.2} followed_y={followed_y:.2}");
        assert!(followed_y < scrolled_y, "stream append should scroll back toward bottom: {scrolled_y} -> {followed_y}");
        assert!(followed_y >= 0.0 && followed_y < 760.0, "last message should return inside the viewport: y={followed_y}");
        let last = rt.state.messages.last().expect("last message exists");
        assert!(last.ends_with(STREAM_CHUNK), "streamed chunk reaches the last message");
    }

    #[test]
    fn tab_focus_order_reaches_copy_stream_and_composer() {
        let mut rt = runtime();
        let pressed = |rt: &mut Runtime<State>, key: Key| {
            rt.key(KeyEvent { key, mods: Mods::default() });
            rt.frame(1.0 / 60.0);
        };
        let mut order: Vec<String> = Vec::new();
        for _ in 0..12 {
            pressed(&mut rt, Key::Tab);
            if let Some(key) = rt.elements().into_iter().find(|e| e.focused).and_then(|e| e.key) {
                if order.last().map(String::as_str) != Some(key.as_str()) {
                    order.push(key);
                }
            }
        }
        let pos = |name: &str| order.iter().position(|key| key == name);
        let copy = pos("copy-last").unwrap_or_else(|| panic!("copy-last missing from Tab order {order:?}"));
        let stream = pos("stream-next").unwrap_or_else(|| panic!("stream-next missing from Tab order {order:?}"));
        let composer = pos("composer").unwrap_or_else(|| panic!("composer missing from Tab order {order:?}"));
        assert!(copy < stream && stream < composer, "unexpected Tab order {order:?}");

        // Reach stream-next again through Tab and activate it with Enter.
        for _ in 0..12 {
            pressed(&mut rt, Key::Tab);
            let focused = rt.elements().into_iter().find(|e| e.focused).and_then(|e| e.key);
            if focused.as_deref() == Some("stream-next") {
                break;
            }
        }
        let focused = rt.elements().into_iter().find(|e| e.focused).and_then(|e| e.key);
        assert_eq!(focused.as_deref(), Some("stream-next"));
        pressed(&mut rt, Key::Enter);
        assert_eq!(rt.state.streamed, 1);
    }

    #[test]
    fn chinese_ime_composition_commits_into_composer() {
        let mut rt = runtime();
        let (x, y) = rt.find("composer").expect("composer is present");
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(1.0 / 60.0);
        rt.ime(Ime::Preedit("hui yi".into(), Some((0, 6)), Vec::new()));
        rt.frame(1.0 / 60.0);
        assert!(rt.state.draft.text.is_empty(), "preedit stays out of committed text");
        rt.ime(Ime::Commit("会议".into()));
        rt.frame(1.0 / 60.0);
        assert_eq!(rt.state.draft.text, "会议");
        let (sx, sy) = rt.find("send").expect("send button is present");
        rt.pointer_down(sx, sy);
        rt.pointer_up(sx, sy);
        rt.frame(1.0 / 60.0);
        assert_eq!(rt.state.messages.last().unwrap(), "会议");
    }

    #[test]
    fn accessibility_tree_exposes_chinese_labels_and_table_text() {
        let mut rt = runtime();
        rt.frame(1.0 / 60.0);
        let tree = rt.accessibility_json().to_string();
        for needle in ["Deepzora · 通用助手", "复制最后一条", "追加流式片段", "项目", "状态", "说明", "两份会议记录"] {
            assert!(tree.contains(needle), "a11y tree is missing {needle:?}: {tree:.400}");
        }
    }

    #[test]
    fn many_stream_chunks_keep_appending_to_last_message() {
        let mut rt = runtime();
        let before = rt.state.messages.last().unwrap().len();
        for _ in 0..40 {
            rt.update(append_stream_chunk);
        }
        rt.frame(1.0 / 60.0);
        assert_eq!(rt.state.streamed, 40);
        let last = rt.state.messages.last().unwrap();
        assert_eq!(last.matches(STREAM_CHUNK).count(), 40);
        assert!(last.len() > before + STREAM_CHUNK.len() * 40);
        assert!(last.starts_with("## 会议记录摘要"));
    }

    #[test]
    fn send_button_appends_draft_and_clears_composer() {
        let mut rt = runtime_with(State {
            draft: TextEdit::new("整理这两份会议记录"),
            ..State::default()
        });
        let (x, y) = rt.find("send").expect("send button is present");
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(1.0 / 60.0);
        assert_eq!(rt.state.messages.len(), 3);
        assert_eq!(rt.state.messages[2], "整理这两份会议记录");
        assert!(rt.state.draft.text.is_empty());
    }
}
