//! Native/WASM Rune workbench shell for the first WP-11 migration path:
//! sessions, drafts and approvals. Host credentials, approval decisions and
//! writes remain owned by Go; this view renders replayed display state and
//! records shell intent for the host transport.
#![forbid(unsafe_code)]

use deepzora_workbench_state::{Decision, MessageRole, WorkbenchState};
use rune::tok::{self, type_};
use rune::{AppSpec, Cx, El, ScrollSpec, TextEdit, Tx, col, el, row, text, text_input};
use rune_kit::{Kit, Markdown};

pub struct UiState {
    pub workbench: WorkbenchState,
    pub composer: TextEdit,
    pub decision: Option<Decision>,
    pub panel_assignment: Option<String>,
    pub submitted: Vec<String>,
    pub status: String,
}

impl Default for UiState {
    fn default() -> Self {
        Self {
            workbench: WorkbenchState::new(),
            composer: TextEdit::new(""),
            decision: None,
            panel_assignment: None,
            submitted: Vec::new(),
            status: "Ready".to_string(),
        }
    }
}

impl UiState {
    pub fn send(&mut self, tx: &mut Tx) {
        let Some(session) = self.workbench.active_session().map(str::to_string) else {
            return;
        };
        self.workbench.set_draft(&session, &self.composer.text);
        if let Some(text) = self.workbench.submit_draft(&session) {
            self.composer.clear();
            self.status = format!("Queued for {session}");
            self.submitted.push(text);
            tx.scroll_to_bottom("messages");
        }
    }
}

fn approve(state: &mut UiState, decision: Decision, tx: &mut Tx) {
    let Some(session) = state.workbench.active_session().map(str::to_string) else {
        return;
    };
    let Some(id) = state
        .workbench
        .session(&session)
        .and_then(|s| s.pending_approval.as_ref().map(|a| a.id.clone()))
    else {
        return;
    };
    if let Some(recorded) = state.workbench.decide_approval(&session, &id, decision) {
        state.decision = Some(recorded);
        state.status = match recorded {
            Decision::AllowOnce => "Approval queued: allow once".to_string(),
            Decision::AllowSession => "Approval queued: allow session".to_string(),
            Decision::Deny => "Approval queued: deny".to_string(),
        };
        tx.scroll_to_bottom("messages");
    }
}

fn header(state: &UiState, t: tok::Theme, dark: bool) -> El {
    let _ = dark;
    row()
        .key("header")
        .role("toolbar")
        .label("Workbench header")
        .w_full()
        .center_y()
        .gap(8.0)
        .child(
            text("Deepzora Workbench")
                .font(type_::TITLE)
                .color(t.text)
                .grow(1.0),
        )
        .child(
            text(state.status.clone())
                .font(type_::LABEL)
                .color(t.text_secondary),
        )
}

pub fn view(state: &UiState, cx: &mut Cx<UiState>) -> El {
    cx.press_on_return();
    let dark = cx.system_dark();
    let t = tok::theme(dark);
    let k = Kit::neutral(dark);

    let mut session_row = row().key("sessions").w_full().gap(8.0);
    for id in state.workbench.session_order() {
        let target = id.clone();
        let active = state.workbench.active_session() == Some(id.as_str());
        session_row = session_row.child(
            el().key(format!("session-{id}"))
                .role("button")
                .label(id)
                .focusable(true)
                .h(36.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(if active { t.control_off } else { t.card })
                .child(text(id.clone()).font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, tx: &mut Tx| {
                    if let Some(current) = s.workbench.active_session().map(str::to_string) {
                        s.workbench.set_draft(&current, &s.composer.text);
                    }
                    s.workbench.select_session(&target);
                    s.composer.text = s.workbench.draft(&target).to_string();
                    s.status = format!("Session {target}");
                    tx.scroll_to_bottom("messages");
                }),
        );
    }

    let active_id = state.workbench.active_session().map(str::to_string);
    let active = active_id
        .as_deref()
        .and_then(|id| state.workbench.session(id));
    let mut messages = col().w_full().gap(12.0).py(12.0);
    if let Some(session) = active {
        for (index, message) in session.messages.iter().enumerate() {
            let title = match message.role {
                MessageRole::User => "You",
                MessageRole::Assistant => "Deepzora",
                MessageRole::Notice => "Notice",
            };
            let body = if message.role == MessageRole::Assistant {
                Markdown::new(message.text.clone())
                    .selectable(true)
                    .build(&k)
            } else {
                text(message.text.clone()).font(type_::BODY).color(t.text)
            };
            messages = messages.child(
                col()
                    .key(format!("message-{index}"))
                    .w_full()
                    .gap(6.0)
                    .padding(14.0)
                    .radius(12.0)
                    .fill(t.card)
                    .child(text(title).font(type_::SECTION).color(t.text_secondary))
                    .child(body),
            );
        }
        if let Some(approval) = &session.pending_approval {
            let once = approval.id.clone();
            let always = approval.id.clone();
            let deny = approval.id.clone();
            messages = messages.child(
                col()
                    .key("approval")
                    .w_full()
                    .gap(8.0)
                    .padding(14.0)
                    .radius(12.0)
                    .fill(t.card)
                    .child(text("Approval required").font(type_::SECTION).color(t.text))
                    .child(
                        text(format!("{} · {}", approval.tool, approval.subject))
                            .font(type_::BODY)
                            .color(t.text),
                    )
                    .child(
                        row()
                            .w_full()
                            .gap(8.0)
                            .child(
                                el().key("approve-once")
                                    .role("button")
                                    .label("Allow once")
                                    .focusable(true)
                                    .h(34.0)
                                    .px(10.0)
                                    .center()
                                    .radius(8.0)
                                    .fill(t.card)
                                    .child(text("Allow once").font(type_::LABEL).color(t.text))
                                    .on_press(move |s: &mut UiState, tx: &mut Tx| {
                                        let _ = &once;
                                        approve(s, Decision::AllowOnce, tx);
                                    }),
                            )
                            .child(
                                el().key("approve-session")
                                    .role("button")
                                    .label("Allow session")
                                    .focusable(true)
                                    .h(34.0)
                                    .px(10.0)
                                    .center()
                                    .radius(8.0)
                                    .fill(t.card)
                                    .child(text("Allow session").font(type_::LABEL).color(t.text))
                                    .on_press(move |s: &mut UiState, tx: &mut Tx| {
                                        let _ = &always;
                                        approve(s, Decision::AllowSession, tx);
                                    }),
                            )
                            .child(
                                el().key("deny")
                                    .role("button")
                                    .label("Deny")
                                    .focusable(true)
                                    .h(34.0)
                                    .px(10.0)
                                    .center()
                                    .radius(8.0)
                                    .fill(t.card)
                                    .child(text("Deny").font(type_::LABEL).color(t.text))
                                    .on_press(move |s: &mut UiState, tx: &mut Tx| {
                                        let _ = &deny;
                                        approve(s, Decision::Deny, tx);
                                    }),
                            ),
                    ),
            );
        }
        for (key, panel) in &session.panels {
            let title = panel.panel.title.clone().unwrap_or_else(|| key.clone());
            let mut list = col()
                .key(format!("panel-{}", panel.surface_id))
                .w_full()
                .gap(4.0);
            for (index, item) in panel.panel.items.iter().enumerate() {
                let bucket = panel.assignments.get(&item.id).cloned().unwrap_or_default();
                list = list.child(
                    text(format!(
                        "{}. {} [{}]",
                        index + 1,
                        item.label.clone().unwrap_or_else(|| item.id.clone()),
                        bucket
                    ))
                    .font(type_::BODY)
                    .color(t.text),
                );
            }
            let apply = panel
                .panel
                .actions
                .as_ref()
                .and_then(|a| a.first().map(|x| x.action_id.clone()))
                .unwrap_or_else(|| "apply".to_string());
            messages = messages.child(
                col()
                    .key(format!("panel-card-{}", panel.surface_id))
                    .w_full()
                    .gap(6.0)
                    .padding(14.0)
                    .radius(12.0)
                    .fill(t.card)
                    .child(text(title).font(type_::SECTION).color(t.text))
                    .child(list)
                    .child(
                        el().key("panel-apply")
                            .role("button")
                            .label("Apply")
                            .focusable(true)
                            .h(34.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.card)
                            .child(text("Apply").font(type_::LABEL).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                s.panel_assignment = Some(apply.clone());
                            }),
                    ),
            );
        }
    } else {
        messages = messages.child(
            text("No session selected")
                .font(type_::BODY)
                .color(t.text_secondary),
        );
    }

    let composer = text_input(&state.composer, type_::BODY)
        .key("composer")
        .label("Message")
        .placeholder("Send a message", t.text_secondary)
        .color(t.text)
        .grow(1.0)
        .h(48.0)
        .padding(12.0)
        .radius(12.0)
        .fill(t.card)
        .on_edit(|s: &mut UiState| &mut s.composer)
        .on_submit(UiState::send);
    let send = el()
        .key("send")
        .role("button")
        .label("Send")
        .disabled(state.composer.text.trim().is_empty())
        .focusable(true)
        .h(48.0)
        .px(16.0)
        .center()
        .radius(12.0)
        .fill(t.card)
        .child(text("Send").font(type_::LABEL).color(t.text))
        .on_press(UiState::send);

    col()
        .w_full()
        .h_full()
        .padding(16.0)
        .gap(8.0)
        .fill(t.bg)
        .child(header(state, t, dark))
        .child(session_row)
        .child(
            col()
                .key("messages")
                .w_full()
                .grow(1.0)
                .shrink()
                .scroll(ScrollSpec { stick_bottom: true })
                .child(messages),
        )
        .child(row().w_full().gap(8.0).child(composer).child(send))
}

pub fn spec() -> AppSpec<UiState> {
    AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, view)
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
    use deepzora_host_contract::EventwireEvent;
    use rune::{Env, Runtime};

    fn seeded() -> UiState {
        let mut state = UiState::default();
        let events = [
            r#"{"kind":"user_message","sessionId":"s-a","seq":1,"messageId":"m1","text":"organize docs"}"#,
            r#"{"kind":"text","sessionId":"s-a","seq":2,"text":"Ready to write."}"#,
            r#"{"kind":"approval_request","sessionId":"s-a","seq":3,"approval":{"id":"ap1","tool":"write_file","subject":"write summary.md"}}"#,
        ];
        for raw in events {
            let event: EventwireEvent = serde_json::from_str(raw).unwrap();
            state.workbench.apply_event(&event);
        }
        state.workbench.select_session("s-a");
        state.workbench.ensure_session("s-b");
        state
    }

    fn runtime(state: UiState) -> Runtime<UiState> {
        let mut rt = Runtime::new(
            state,
            view,
            (960.0, 760.0),
            Env {
                system_dark: true,
                scale: 1.0,
            },
        );
        rt.frame(0.0);
        rt
    }

    fn click(rt: &mut Runtime<UiState>, key: &str) {
        let (x, y) = rt
            .find(key)
            .unwrap_or_else(|| panic!("missing element {key}"));
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(1.0 / 60.0);
    }

    #[test]
    fn approval_buttons_record_host_intent_and_clear_prompt() {
        for (key, expected) in [
            ("approve-once", Decision::AllowOnce),
            ("approve-session", Decision::AllowSession),
            ("deny", Decision::Deny),
        ] {
            let mut rt = runtime(seeded());
            assert!(
                rt.state
                    .workbench
                    .session("s-a")
                    .unwrap()
                    .pending_approval
                    .is_some()
            );
            click(&mut rt, key);
            assert_eq!(rt.state.decision, Some(expected));
            assert!(
                rt.state
                    .workbench
                    .session("s-a")
                    .unwrap()
                    .pending_approval
                    .is_none()
            );
        }
    }

    #[test]
    fn session_switch_preserves_per_session_drafts() {
        let mut rt = runtime(seeded());
        rt.update(|s, _tx| s.composer.text = "draft a".to_string());
        rt.frame(1.0 / 60.0);
        click(&mut rt, "session-s-b");
        assert_eq!(rt.state.workbench.active_session(), Some("s-b"));
        rt.update(|s, _tx| s.composer.text = "draft b".to_string());
        rt.frame(1.0 / 60.0);
        click(&mut rt, "session-s-a");
        assert_eq!(rt.state.composer.text, "draft a");
        click(&mut rt, "session-s-b");
        assert_eq!(rt.state.composer.text, "draft b");
    }

    #[test]
    fn send_clears_composer_and_queues_draft() {
        let mut rt = runtime(seeded());
        rt.update(|s, _tx| s.composer.text = "hello from rust".to_string());
        rt.frame(1.0 / 60.0);
        click(&mut rt, "send");
        assert_eq!(rt.state.submitted, vec!["hello from rust".to_string()]);
        assert!(rt.state.composer.text.is_empty());
        assert_eq!(rt.state.workbench.draft("s-a"), "");
    }

    #[test]
    fn panel_apply_button_uses_declared_action() {
        let panel_raw = include_str!("../../contract/tests/fixtures/event_panel.json")
            .replace("desktop-main-1", "s-a");
        let event: EventwireEvent = serde_json::from_str(&panel_raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&event);
        let mut rt = runtime(state);
        assert!(rt.find("panel-card-organizer-panel").is_some());
        click(&mut rt, "panel-apply");
        assert_eq!(rt.state.panel_assignment.as_deref(), Some("apply"));
    }
}
