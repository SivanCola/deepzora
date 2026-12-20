//! Pure Rust display state reduced from recorded host events. Go remains the
//! owner of credentials, approval decisions and write results; this layer only
//! keeps input drafts, selection and re-playable presentation state.
use deepzora_host_contract::{
    EventwireApproval, EventwireAsk, EventwireEvent, EventwireExtensionCard,
    EventwireExtensionPanel, EventwireExtensionSurface,
};
use std::collections::BTreeMap;

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum MessageRole {
    User,
    Assistant,
    Notice,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ToolCard {
    pub id: String,
    pub name: String,
    pub status: String,
    pub args: String,
    pub output: String,
    pub error: String,
    pub duration_ms: Option<i64>,
}

impl ToolCard {
    fn new(id: &str, name: &str) -> Self {
        Self {
            id: id.to_string(),
            name: name.to_string(),
            status: "pending".to_string(),
            args: String::new(),
            output: String::new(),
            error: String::new(),
            duration_ms: None,
        }
    }

    fn active(&self) -> bool {
        self.status == "pending" || self.status == "running"
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Message {
    pub id: String,
    pub role: MessageRole,
    pub text: String,
    pub reasoning: String,
    pub tool: Option<ToolCard>,
    pub streaming: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ApprovalView {
    pub id: String,
    pub prompt_id: String,
    pub turn_id: String,
    pub runtime_epoch: String,
    pub kind: String,
    pub tool: String,
    pub subject: String,
    pub reason: Option<String>,
    pub fresh: bool,
}

impl From<&EventwireApproval> for ApprovalView {
    fn from(value: &EventwireApproval) -> Self {
        Self {
            id: value.id.clone(),
            prompt_id: value.id.clone(),
            turn_id: String::new(),
            runtime_epoch: String::new(),
            kind: "approval".to_string(),
            tool: value.tool.clone(),
            subject: value.subject.clone(),
            reason: value.reason.clone(),
            fresh: value.fresh.unwrap_or(false),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AskOptionView {
    pub label: String,
    pub description: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AskQuestionView {
    pub id: String,
    pub header: Option<String>,
    pub prompt: String,
    pub options: Vec<AskOptionView>,
    pub multi: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AskView {
    pub id: String,
    pub prompt_id: String,
    pub turn_id: String,
    pub runtime_epoch: String,
    pub kind: String,
    pub questions: Vec<AskQuestionView>,
    pub selected: Vec<Vec<String>>,
    pub active: usize,
}

impl AskView {
    fn from_wire(ask: &EventwireAsk, event: &EventwireEvent) -> Self {
        let questions: Vec<AskQuestionView> = ask
            .questions
            .iter()
            .map(|question| AskQuestionView {
                id: question.id.clone(),
                header: question.header.clone(),
                prompt: question.prompt.clone(),
                options: question
                    .options
                    .iter()
                    .map(|option| AskOptionView {
                        label: option.label.clone(),
                        description: option.description.clone(),
                    })
                    .collect(),
                multi: question.multi.unwrap_or(false),
            })
            .collect();
        let selected = vec![Vec::new(); questions.len()];
        Self {
            id: ask.id.clone(),
            prompt_id: event
                .prompt_id
                .clone()
                .map(|id| id.trim().to_string())
                .filter(|id| !id.is_empty())
                .unwrap_or_else(|| ask.id.clone()),
            turn_id: event
                .turn_id
                .clone()
                .or_else(|| ask.turn_id.clone())
                .unwrap_or_default(),
            runtime_epoch: event.runtime_epoch.clone().unwrap_or_default(),
            kind: event
                .prompt_kind
                .clone()
                .map(|kind| kind.trim().to_string())
                .filter(|kind| !kind.is_empty())
                .unwrap_or_else(|| "ask".to_string()),
            questions,
            selected,
            active: 0,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Decision {
    AllowOnce,
    AllowSession,
    Deny,
}

#[derive(Debug, Clone, PartialEq)]
pub struct ExtensionCardState {
    pub plugin_id: String,
    pub surface_id: String,
    pub generation: i64,
    pub card: EventwireExtensionCard,
}

#[derive(Debug, Clone, PartialEq)]
pub struct ExtensionPanelState {
    pub plugin_id: String,
    pub surface_id: String,
    pub generation: i64,
    pub panel: EventwireExtensionPanel,
    pub assignments: BTreeMap<String, String>,
}

#[derive(Debug, Default, Clone, PartialEq)]
pub struct SessionState {
    pub id: String,
    pub title: String,
    pub messages: Vec<Message>,
    pub pending_approval: Option<ApprovalView>,
    pub pending_ask: Option<AskView>,
    pub panels: BTreeMap<String, ExtensionPanelState>,
    pub extension_cards: BTreeMap<String, ExtensionCardState>,
    pub running: bool,
    pub last_sequence: i64,
}

#[derive(Debug, Default, Clone, PartialEq)]
pub struct WorkbenchState {
    sessions: Vec<String>,
    by_id: BTreeMap<String, SessionState>,
    drafts: BTreeMap<String, String>,
    active: Option<String>,
    pub selected_items: BTreeMap<String, Vec<String>>,
}

impl WorkbenchState {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn session_order(&self) -> &[String] {
        &self.sessions
    }

    pub fn ensure_session(&mut self, id: &str) -> &mut SessionState {
        if !self.by_id.contains_key(id) {
            self.sessions.push(id.to_string());
            self.by_id.insert(
                id.to_string(),
                SessionState {
                    id: id.to_string(),
                    ..SessionState::default()
                },
            );
            if self.active.is_none() {
                self.active = Some(id.to_string());
            }
        }
        self.by_id.get_mut(id).expect("session inserted")
    }

/// Replace the visible session index from a host snapshot while preserving
    /// replay state and drafts for sessions that still exist.
    pub fn replace_sessions(&mut self, sessions: &[(String, String)]) {
        let old_by_id = std::mem::take(&mut self.by_id);
        let old_drafts = std::mem::take(&mut self.drafts);
        let old_active = self.active.take();
        self.sessions.clear();
        for (id, title) in sessions {
            let id = id.trim();
            if id.is_empty() || self.by_id.contains_key(id) {
                continue;
            }
            let mut state = old_by_id.get(id).cloned().unwrap_or_else(|| SessionState {
                id: id.to_string(),
                ..SessionState::default()
            });
            if !title.trim().is_empty() {
                state.title = title.trim().to_string();
            }
            self.sessions.push(id.to_string());
            self.by_id.insert(id.to_string(), state);
            if let Some(draft) = old_drafts.get(id) {
                self.drafts.insert(id.to_string(), draft.clone());
            }
        }
        self.selected_items
            .retain(|session, _| self.by_id.contains_key(session));
        self.active = old_active
            .filter(|id| self.by_id.contains_key(id))
            .or_else(|| self.sessions.first().cloned());
    }

/// Replace a session's displayed messages from a host history page.
    pub fn replace_messages(&mut self, id: &str, messages: Vec<Message>) -> bool {
        let Some(session) = self.by_id.get_mut(id) else {
            return false;
        };
        session.messages = messages;
        true
    }

    /// Prepend an older history page, skipping messages already displayed.
    pub fn prepend_messages(&mut self, id: &str, older: Vec<Message>) -> bool {
        let Some(session) = self.by_id.get_mut(id) else {
            return false;
        };
        let existing: std::collections::HashSet<&str> =
            session.messages.iter().map(|m| m.id.as_str()).collect();
        let mut prefix: Vec<Message> = older
            .into_iter()
            .filter(|m| !existing.contains(m.id.as_str()))
            .collect();
        if prefix.is_empty() {
            return false;
        }
        prefix.append(&mut session.messages);
        session.messages = prefix;
        true
    }

    pub fn set_session_title(&mut self, id: &str, title: &str) {
        let title = title.trim();
        if title.is_empty() {
            return;
        }
        if let Some(session) = self.by_id.get_mut(id) {
            session.title = title.to_string();
        }
    }


    pub fn select_session(&mut self, id: &str) {
        self.ensure_session(id);
        self.active = Some(id.to_string());
    }

    /// Reset one session to an empty transcript and make it active. Used when
    /// the host rotates a tab onto a fresh (possibly reused) session id.
    pub fn reset_session(&mut self, id: &str) {
        self.ensure_session(id);
        if let Some(session) = self.by_id.get_mut(id) {
            *session = SessionState {
                id: id.to_string(),
                ..SessionState::default()
            };
        }
        self.drafts.remove(id);
        self.selected_items.remove(id);
        self.active = Some(id.to_string());
    }

    pub fn active_session(&self) -> Option<&str> {
        self.active.as_deref()
    }

    pub fn session(&self, id: &str) -> Option<&SessionState> {
        self.by_id.get(id)
    }

    pub fn session_mut(&mut self, id: &str) -> Option<&mut SessionState> {
        self.by_id.get_mut(id)
    }

    pub fn draft(&self, id: &str) -> &str {
        self.drafts.get(id).map(String::as_str).unwrap_or("")
    }

    pub fn set_draft(&mut self, id: &str, text: &str) {
        self.ensure_session(id);
        self.drafts.insert(id.to_string(), text.to_string());
    }

    /// Submit only clears the shell draft; the host remains the write/accept
    /// authority and a rejection/recovery event can restore the draft.
    pub fn submit_draft(&mut self, id: &str) -> Option<String> {
        let draft = self.drafts.remove(id)?;
        if draft.trim().is_empty() {
            return None;
        }
        self.ensure_session(id);
        Some(draft)
    }

    pub fn restore_draft(&mut self, id: &str, text: &str) {
        self.ensure_session(id);
        self.drafts.insert(id.to_string(), text.to_string());
    }

    pub fn set_selection(&mut self, session: &str, items: Vec<String>) {
        self.selected_items.insert(session.to_string(), items);
    }

    pub fn selection(&self, session: &str) -> &[String] {
        self.selected_items
            .get(session)
            .map(Vec::as_slice)
            .unwrap_or(&[])
    }

    /// Record the shell's approval intent and clear the pending prompt. The
    /// host's accepted/rejected result still arrives as an event.
    pub fn decide_approval(
        &mut self,
        session: &str,
        id: &str,
        decision: Decision,
    ) -> Option<Decision> {
        let state = self.by_id.get_mut(session)?;
        let pending = state.pending_approval.as_ref()?;
        if pending.id != id {
            return None;
        }
        state.pending_approval = None;
        Some(decision)
    }

    /// Marks a session's active turn stopped without waiting for a host event.
    pub fn stop_turn(&mut self, session: &str, notice: &str) {
        let Some(state) = self.by_id.get_mut(session) else {
            return;
        };
        state.running = false;
        for message in state.messages.iter_mut().rev() {
            if message.role == MessageRole::Assistant && message.streaming {
                message.streaming = false;
                break;
            }
        }
        let notice = notice.trim();
        if !notice.is_empty() {
            state.messages.push(Message {
                id: format!("n-{}", state.messages.len()),
                role: MessageRole::Notice,
                text: notice.to_string(),
                reasoning: String::new(),
                tool: None,
                streaming: false,
            });
        }
    }

    pub fn apply_event(&mut self, event: &EventwireEvent) {
        let session_id = event.session_id.clone().unwrap_or_default();
        if session_id.is_empty() {
            return;
        }
        let state = self.ensure_session(&session_id).clone();
        // Ignore late/replayed events from an older sequence in the same session.
        if let Some(seq) = event.seq {
            if seq < state.last_sequence {
                return;
            }
        }
        let state = self.ensure_session(&session_id);
        if let Some(seq) = event.seq {
            state.last_sequence = state.last_sequence.max(seq);
        }
        match event.kind.as_str() {
            "turn_started" => {
                state.running = true;
            }
            "user_message" => {
                state.running = true;
                if let Some(text) = &event.text {
                    let id = event
                        .message_id
                        .clone()
                        .unwrap_or_else(|| format!("u-{}", state.messages.len()));
                    if !state.messages.iter().any(|m| m.id == id) {
                        state.messages.push(Message {
                            id,
                            role: MessageRole::User,
                            text: text.clone(),
                            reasoning: String::new(),
                            tool: None,
                            streaming: false,
                        });
                    }
                }
            }
            "text" => {
                if let Some(text) = &event.text {
                    match state.messages.last_mut() {
                        Some(last) if last.role == MessageRole::Assistant && last.streaming => {
                            last.text.push_str(text);
                        }
                        _ => state.messages.push(Message {
                            id: format!("a-{}", state.messages.len()),
                            role: MessageRole::Assistant,
                            text: text.clone(),
                            reasoning: String::new(),
                            tool: None,
                            streaming: true,
                        }),
                    }
                }
            }
            "reasoning" => {
                if let Some(reasoning) = &event.reasoning {
                    if let Some(last) = state
                        .messages
                        .last_mut()
                        .filter(|m| m.role == MessageRole::Assistant)
                    {
                        last.reasoning.push_str(reasoning);
                    }
                }
            }
            "tool_dispatch" | "tool_started" | "tool_progress" | "tool_result" => {
                apply_tool_event(state, event);
            }
            "approval_request" => {
                if let Some(approval) = &event.approval {
                    let mut view = ApprovalView::from(approval);
                    view.prompt_id = event
                        .prompt_id
                        .clone()
                        .map(|id| id.trim().to_string())
                        .filter(|id| !id.is_empty())
                        .unwrap_or_else(|| view.id.clone());
                    view.turn_id = event.turn_id.clone().unwrap_or_default();
                    view.runtime_epoch = event.runtime_epoch.clone().unwrap_or_default();
                    view.kind = event
                        .prompt_kind
                        .clone()
                        .map(|kind| kind.trim().to_string())
                        .filter(|kind| !kind.is_empty())
                        .unwrap_or_else(|| "approval".to_string());
                    state.pending_approval = Some(view);
                    state.running = true;
                }
            }
            "ask_request" => {
                if let Some(ask) = &event.ask {
                    state.pending_ask = Some(AskView::from_wire(ask, event));
                    state.running = true;
                }
            }
            "prompt_answered" => {
                if let Some(id) = &event.prompt_id {
                    if state.pending_approval.as_ref().is_some_and(|a| &a.id == id) {
                        state.pending_approval = None;
                    }
                    if state
                        .pending_ask
                        .as_ref()
                        .is_some_and(|a| &a.id == id || &a.prompt_id == id)
                    {
                        state.pending_ask = None;
                    }
                }
            }
            "notice" => {
                if let Some(text) = &event.text {
                    state.messages.push(Message {
                        id: format!("n-{}", state.messages.len()),
                        role: MessageRole::Notice,
                        text: text.clone(),
                        reasoning: String::new(),
                        tool: None,
                        streaming: false,
                    });
                }
            }
            "extension_surface" | "extension_status" => {
                if let Some(extension) = &event.extension {
                    apply_extension_surface(state, extension);
                }
            }
            "turn_done" => {
                state.running = false;
                state.pending_ask = None;
                for message in state.messages.iter_mut().rev() {
                    if message.role == MessageRole::Assistant && message.streaming {
                        message.streaming = false;
                        break;
                    }
                }
                if let Some(err) = event
                    .err
                    .as_deref()
                    .map(str::trim)
                    .filter(|err| !err.is_empty())
                {
                    state.messages.push(Message {
                        id: format!("n-{}", state.messages.len()),
                        role: MessageRole::Notice,
                        text: format!("Turn failed: {err}"),
                        reasoning: String::new(),
                        tool: None,
                        streaming: false,
                    });
                } else if event.status.as_deref() == Some("interrupted") {
                    state.messages.push(Message {
                        id: format!("n-{}", state.messages.len()),
                        role: MessageRole::Notice,
                        text: "Turn stopped".to_string(),
                        reasoning: String::new(),
                        tool: None,
                        streaming: false,
                    });
                }
            }
            _ => {}
        }
    }
}

fn apply_tool_event(state: &mut SessionState, event: &EventwireEvent) {
    let Some(tool) = event.tool.as_ref() else {
        return;
    };
    let name = tool.name.trim();
    if name.is_empty() {
        return;
    }
    let tool_id = tool.id.as_deref().map(str::trim).unwrap_or("");
    let message_id = if tool_id.is_empty() {
        state
            .messages
            .iter()
            .rev()
            .find(|message| {
                message
                    .tool
                    .as_ref()
                    .is_some_and(|card| card.name == name && card.active())
            })
            .map(|message| message.id.clone())
    } else {
        Some(format!("t-{tool_id}"))
    };
    let index = match message_id
        .as_deref()
        .and_then(|id| state.messages.iter().position(|message| message.id == id))
    {
        Some(index) => index,
        None => {
            let id =
                message_id.unwrap_or_else(|| format!("t-{}-{}", name, state.messages.len()));
            state.messages.push(Message {
                id,
                role: MessageRole::Notice,
                text: String::new(),
                reasoning: String::new(),
                tool: Some(ToolCard::new(tool_id, name)),
                streaming: true,
            });
            state.messages.len() - 1
        }
    };
    let active = {
        let card = state.messages[index]
            .tool
            .get_or_insert_with(|| ToolCard::new(tool_id, name));
        if card.name.is_empty() {
            card.name = name.to_string();
        }
        if card.id.is_empty() && !tool_id.is_empty() {
            card.id = tool_id.to_string();
        }
        if let Some(args) = tool
            .args
            .as_deref()
            .map(str::trim)
            .filter(|args| !args.is_empty())
        {
            card.args = args.to_string();
        }
        let run_state = tool.run_state.as_deref().map(str::trim).unwrap_or("");
        match event.kind.as_str() {
            "tool_dispatch" => {
                if card.status.is_empty() {
                    card.status = "pending".to_string();
                }
                if !run_state.is_empty() && run_state != "pending" {
                    card.status = run_state.to_string();
                }
            }
            "tool_started" => {
                card.status = "running".to_string();
            }
            "tool_progress" => {
                if card.status == "pending" {
                    card.status = "running".to_string();
                }
                if let Some(chunk) = tool.output.as_deref() {
                    card.output.push_str(chunk);
                }
            }
            "tool_result" => {
                card.duration_ms = tool.duration_ms;
                if let Some(output) = tool.output.as_deref() {
                    card.output = output.to_string();
                }
                if let Some(error) = tool
                    .err
                    .as_deref()
                    .map(str::trim)
                    .filter(|error| !error.is_empty())
                {
                    card.error = error.to_string();
                }
                let blocked = run_state == "not_started"
                    || card.output.starts_with("blocked:")
                    || card.error.to_lowercase().contains("blocked");
                card.status = if blocked {
                    "blocked".to_string()
                } else if !card.error.is_empty() || run_state == "failed" {
                    "failed".to_string()
                } else if run_state.is_empty() || run_state == "completed" {
                    "completed".to_string()
                } else {
                    run_state.to_string()
                };
            }
            _ => {}
        }
        card.active()
    };
    state.messages[index].streaming = active;
}

fn apply_extension_surface(state: &mut SessionState, surface: &EventwireExtensionSurface) {
    let key = format!("{}:{}", surface.plugin_id, surface.surface_id);
    if let Some(generation) = surface.generation {
        let existing = state
            .panels
            .get(&key)
            .map(|panel| panel.generation)
            .or_else(|| state.extension_cards.get(&key).map(|card| card.generation));
        if existing.is_some_and(|existing| generation < existing) {
            return;
        }
    }
    if let Some(panel) = &surface.panel {
        let generation = surface.generation.unwrap_or(0);
        let assignments = panel
            .items
            .iter()
            .map(|item| (item.id.clone(), item.bucket.clone().unwrap_or_default()))
            .collect();
        state.panels.insert(
            key.clone(),
            ExtensionPanelState {
                plugin_id: surface.plugin_id.clone(),
                surface_id: surface.surface_id.clone(),
                generation,
                panel: panel.clone(),
                assignments,
            },
        );
        state.extension_cards.remove(&key);
    } else if let Some(card) = &surface.card {
        state.extension_cards.insert(
            key,
            ExtensionCardState {
                plugin_id: surface.plugin_id.clone(),
                surface_id: surface.surface_id.clone(),
                generation: surface.generation.unwrap_or(0),
                card: card.clone(),
            },
        );
    } else {
        state.panels.remove(&key);
        state.extension_cards.remove(&key);
    }
}
