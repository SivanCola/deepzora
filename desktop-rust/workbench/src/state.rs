//! Pure Rust display state reduced from recorded host events. Go remains the
//! owner of credentials, approval decisions and write results; this layer only
//! keeps input drafts, selection and re-playable presentation state.
use deepzora_host_contract::{
    EventwireApproval, EventwireAsk, EventwireEvent, EventwireExtensionCard,
    EventwireExtensionPanel, EventwireExtensionSurface, EventwireMCPInteraction,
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

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct McpOptionView {
    pub value: String,
    pub label: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum McpFieldKind {
    Text,
    Number,
    Integer,
    Boolean,
    Enum(Vec<McpOptionView>),
    MultiEnum(Vec<McpOptionView>),
    Unsupported,
}

#[derive(Debug, Clone, PartialEq)]
pub struct McpFieldView {
    pub key: String,
    pub label: String,
    pub description: Option<String>,
    pub required: bool,
    pub kind: McpFieldKind,
    pub text: String,
    pub checked: bool,
    pub selected: Vec<String>,
    pub format: Option<String>,
    pub min_length: Option<usize>,
    pub max_length: Option<usize>,
    pub minimum: Option<f64>,
    pub maximum: Option<f64>,
    pub min_items: Option<usize>,
    pub max_items: Option<usize>,
}

impl McpFieldView {
    pub fn issue(&self) -> Option<String> {
        match &self.kind {
            McpFieldKind::Unsupported => return Some("unsupported field".to_string()),
            McpFieldKind::Boolean => return None,
            _ => {}
        }
        let empty = match &self.kind {
            McpFieldKind::Text | McpFieldKind::Enum(_) => self.text.is_empty(),
            McpFieldKind::Number | McpFieldKind::Integer => self.text.trim().is_empty(),
            McpFieldKind::MultiEnum(_) => self.selected.is_empty(),
            McpFieldKind::Boolean | McpFieldKind::Unsupported => false,
        };
        if empty {
            return self.required.then(|| "required".to_string());
        }
        match &self.kind {
            McpFieldKind::Text => {
                let len = self.text.chars().count();
                if let Some(min) = self.min_length {
                    if len < min {
                        return Some(format!("must be at least {min} characters"));
                    }
                }
                if let Some(max) = self.max_length {
                    if len > max {
                        return Some(format!("must be at most {max} characters"));
                    }
                }
                if let Some(format) = &self.format {
                    if !matches_mcp_format(format, &self.text) {
                        return Some("invalid format".to_string());
                    }
                }
                None
            }
            McpFieldKind::Number | McpFieldKind::Integer => {
                let Ok(value) = self.text.trim().parse::<f64>() else {
                    return Some("invalid number".to_string());
                };
                if !value.is_finite() {
                    return Some("invalid number".to_string());
                }
                if matches!(&self.kind, McpFieldKind::Integer) && value.fract() != 0.0 {
                    return Some("must be an integer".to_string());
                }
                if let Some(min) = self.minimum {
                    if value < min {
                        return Some(format!("must be at least {min}"));
                    }
                }
                if let Some(max) = self.maximum {
                    if value > max {
                        return Some(format!("must be at most {max}"));
                    }
                }
                None
            }
            McpFieldKind::Enum(options) => {
                if options.iter().any(|option| option.value == self.text) {
                    None
                } else {
                    Some("choose a listed option".to_string())
                }
            }
            McpFieldKind::MultiEnum(options) => {
                if let Some(min) = self.min_items {
                    if self.selected.len() < min {
                        return Some(format!("select at least {min} options"));
                    }
                }
                if let Some(max) = self.max_items {
                    if self.selected.len() > max {
                        return Some(format!("select at most {max} options"));
                    }
                }
                if self
                    .selected
                    .iter()
                    .any(|value| !options.iter().any(|option| &option.value == value))
                {
                    return Some("invalid selection".to_string());
                }
                None
            }
            McpFieldKind::Boolean | McpFieldKind::Unsupported => None,
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct McpInteractionView {
    pub id: String,
    pub prompt_id: String,
    pub turn_id: String,
    pub runtime_epoch: String,
    pub kind: String,
    pub server: String,
    pub mode: String,
    pub message: String,
    pub url: Option<String>,
    pub fields: Vec<McpFieldView>,
    pub unsupported: bool,
}

impl McpInteractionView {
    fn from_wire(interaction: &EventwireMCPInteraction, event: &EventwireEvent) -> Self {
        let (fields, unsupported) = parse_mcp_fields(interaction.requested_schema.as_ref());
        let mode = if interaction.mode.trim() == "url" {
            "url"
        } else {
            "form"
        }
        .to_string();
        Self {
            id: interaction.id.clone(),
            prompt_id: event
                .prompt_id
                .clone()
                .map(|id| id.trim().to_string())
                .filter(|id| !id.is_empty())
                .unwrap_or_else(|| interaction.id.clone()),
            turn_id: event
                .turn_id
                .clone()
                .or_else(|| interaction.turn_id.clone())
                .unwrap_or_default(),
            runtime_epoch: event.runtime_epoch.clone().unwrap_or_default(),
            kind: event
                .prompt_kind
                .clone()
                .map(|kind| kind.trim().to_string())
                .filter(|kind| !kind.is_empty())
                .unwrap_or_else(|| "mcp".to_string()),
            server: interaction.server.clone(),
            mode,
            message: interaction.message.clone(),
            url: interaction.url.clone(),
            fields,
            unsupported,
        }
    }

    pub fn validation_error(&self) -> Option<String> {
        if self.unsupported {
            return Some("MCP form schema is unsupported".to_string());
        }
        self.fields
            .iter()
            .find_map(|field| field.issue().map(|issue| format!("{}: {issue}", field.label)))
    }

    pub fn answer_content(&self) -> Result<serde_json::Value, String> {
        if self.unsupported {
            return Err("MCP form schema is unsupported".to_string());
        }
        let mut map = serde_json::Map::new();
        for field in &self.fields {
            if let Some(issue) = field.issue() {
                return Err(format!("{}: {issue}", field.label));
            }
            match &field.kind {
                McpFieldKind::Text | McpFieldKind::Enum(_) => {
                    if !field.text.is_empty() {
                        map.insert(
                            field.key.clone(),
                            serde_json::Value::String(field.text.clone()),
                        );
                    }
                }
                McpFieldKind::Number => {
                    if !field.text.trim().is_empty() {
                        let value: f64 = field
                            .text
                            .trim()
                            .parse()
                            .map_err(|_| format!("{}: invalid number", field.label))?;
                        let number = serde_json::Number::from_f64(value)
                            .ok_or_else(|| format!("{}: invalid number", field.label))?;
                        map.insert(field.key.clone(), serde_json::Value::Number(number));
                    }
                }
                McpFieldKind::Integer => {
                    if !field.text.trim().is_empty() {
                        let value: f64 = field
                            .text
                            .trim()
                            .parse()
                            .map_err(|_| format!("{}: invalid integer", field.label))?;
                        if value.fract() != 0.0
                            || value < i64::MIN as f64
                            || value > i64::MAX as f64
                        {
                            return Err(format!("{}: invalid integer", field.label));
                        }
                        map.insert(
                            field.key.clone(),
                            serde_json::Value::Number(serde_json::Number::from(value as i64)),
                        );
                    }
                }
                McpFieldKind::Boolean => {
                    map.insert(field.key.clone(), serde_json::Value::Bool(field.checked));
                }
                McpFieldKind::MultiEnum(_) => {
                    if !field.selected.is_empty() {
                        map.insert(
                            field.key.clone(),
                            serde_json::Value::Array(
                                field
                                    .selected
                                    .iter()
                                    .cloned()
                                    .map(serde_json::Value::String)
                                    .collect(),
                            ),
                        );
                    }
                }
                McpFieldKind::Unsupported => {
                    return Err(format!("{}: unsupported field", field.label));
                }
            }
        }
        Ok(serde_json::Value::Object(map))
    }
}

fn mcp_titled_options(
    raw: &serde_json::Map<String, serde_json::Value>,
    keyword: &str,
) -> Option<Vec<McpOptionView>> {
    let choices = raw.get(keyword)?.as_array()?;
    if choices.is_empty() {
        return None;
    }
    let mut options = Vec::with_capacity(choices.len());
    for choice in choices {
        let value = choice.get("const")?.as_str()?;
        let label = choice
            .get("title")
            .and_then(serde_json::Value::as_str)
            .filter(|title| !title.is_empty())
            .unwrap_or(value);
        options.push(McpOptionView {
            value: value.to_string(),
            label: label.to_string(),
        });
    }
    Some(options)
}

fn mcp_optional_usize(value: Option<&serde_json::Value>) -> Option<usize> {
    value
        .and_then(serde_json::Value::as_u64)
        .and_then(|value| usize::try_from(value).ok())
}

fn mcp_optional_number(value: Option<&serde_json::Value>) -> Option<f64> {
    value
        .and_then(serde_json::Value::as_f64)
        .filter(|number| number.is_finite())
}

// Bounded flat JSON-Schema subset matching the React MCPInteractionCard: oneOf
// const/title selects, primitive fields, and array items.anyOf multi-selects.
// Unknown shapes and patterns (which this shell cannot validate) fail closed.
fn parse_mcp_fields(schema: Option<&serde_json::Value>) -> (Vec<McpFieldView>, bool) {
    let Some(schema) = schema else {
        return (Vec::new(), false);
    };
    if schema.is_null() {
        return (Vec::new(), false);
    }
    let Some(root) = schema.as_object() else {
        return (Vec::new(), true);
    };
    let Some(properties) = root.get("properties").and_then(serde_json::Value::as_object) else {
        return (Vec::new(), true);
    };
    let required: Vec<&str> = root
        .get("required")
        .and_then(serde_json::Value::as_array)
        .map(|items| items.iter().filter_map(serde_json::Value::as_str).collect())
        .unwrap_or_default();
    let mut unsupported = false;
    let mut fields = Vec::with_capacity(properties.len());
    for (key, raw) in properties {
        let Some(prop) = raw.as_object() else {
            unsupported = true;
            continue;
        };
        let label = prop
            .get("title")
            .and_then(serde_json::Value::as_str)
            .filter(|title| !title.is_empty())
            .unwrap_or(key);
        let description = prop
            .get("description")
            .and_then(serde_json::Value::as_str)
            .map(str::to_string);
        let pattern = prop
            .get("pattern")
            .and_then(serde_json::Value::as_str)
            .filter(|pattern| !pattern.is_empty());
        let single_options = mcp_titled_options(prop, "oneOf");
        let item_schema = prop.get("items").and_then(serde_json::Value::as_object);
        let multi_options = item_schema.and_then(|items| mcp_titled_options(items, "anyOf"));
        let has_enum = prop.contains_key("enum")
            || prop.contains_key("enumNames")
            || item_schema.is_some_and(|items| {
                items.contains_key("enum") || items.contains_key("enumNames")
            });
        let type_name = prop
            .get("type")
            .and_then(serde_json::Value::as_str)
            .unwrap_or("");
        let mut kind = if has_enum {
            unsupported = true;
            McpFieldKind::Unsupported
        } else if type_name == "array" && multi_options.is_some() {
            McpFieldKind::MultiEnum(multi_options.unwrap_or_default())
        } else if let Some(options) = single_options {
            McpFieldKind::Enum(options)
        } else {
            match type_name {
                "string" => McpFieldKind::Text,
                "number" => McpFieldKind::Number,
                "integer" => McpFieldKind::Integer,
                "boolean" => McpFieldKind::Boolean,
                _ => {
                    unsupported = true;
                    McpFieldKind::Unsupported
                }
            }
        };
        let format = match &kind {
            McpFieldKind::Text => prop
                .get("format")
                .and_then(serde_json::Value::as_str)
                .filter(|format| {
                    matches!(*format, "email" | "uri" | "date" | "date-time")
                })
                .map(str::to_string),
            _ => None,
        };
        if pattern.is_some() {
            unsupported = true;
            kind = McpFieldKind::Unsupported;
        }
        let mut text = String::new();
        let mut checked = false;
        let mut selected = Vec::new();
        match (&kind, prop.get("default")) {
            (McpFieldKind::Boolean, Some(serde_json::Value::Bool(value))) => {
                checked = *value;
            }
            (McpFieldKind::Number | McpFieldKind::Integer, Some(value))
                if value.is_number() =>
            {
                text = value.to_string();
            }
            (McpFieldKind::Text | McpFieldKind::Enum(_), Some(serde_json::Value::String(value))) => {
                text = value.clone();
            }
            (McpFieldKind::MultiEnum(_), Some(serde_json::Value::Array(values)))
                if values.iter().all(serde_json::Value::is_string) =>
            {
                selected = values
                    .iter()
                    .filter_map(serde_json::Value::as_str)
                    .map(str::to_string)
                    .collect();
            }
            _ => {}
        }
        fields.push(McpFieldView {
            key: key.clone(),
            label: label.to_string(),
            description,
            required: required.iter().any(|entry| *entry == key.as_str()),
            kind,
            text,
            checked,
            selected,
            format,
            min_length: mcp_optional_usize(prop.get("minLength")),
            max_length: mcp_optional_usize(prop.get("maxLength")),
            minimum: mcp_optional_number(prop.get("minimum")),
            maximum: mcp_optional_number(prop.get("maximum")),
            min_items: mcp_optional_usize(prop.get("minItems")),
            max_items: mcp_optional_usize(prop.get("maxItems")),
        });
    }
    (fields, unsupported)
}

fn matches_mcp_format(format: &str, value: &str) -> bool {
    match format {
        "email" => {
            let mut parts = value.split('@');
            let local = parts.next().unwrap_or("");
            let domain = parts.next().unwrap_or("");
            parts.next().is_none()
                && !local.is_empty()
                && !domain.is_empty()
                && !value.chars().any(char::is_whitespace)
                && domain.contains('.')
        }
        "uri" => {
            let Some((scheme, rest)) = value.split_once(':') else {
                return false;
            };
            !scheme.is_empty()
                && scheme
                    .chars()
                    .all(|c| c.is_ascii_alphanumeric() || matches!(c, '+' | '-' | '.'))
                && !rest.is_empty()
        }
        "date" => {
            let bytes = value.as_bytes();
            bytes.len() == 10
                && bytes[4] == b'-'
                && bytes[7] == b'-'
                && bytes
                    .iter()
                    .enumerate()
                    .all(|(index, byte)| index == 4 || index == 7 || byte.is_ascii_digit())
        }
        "date-time" => {
            value.len() >= 16
                && value.contains('T')
                && value.is_char_boundary(10)
                && matches_mcp_format("date", &value[..10])
        }
        _ => true,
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
    pub pending_mcp: Option<McpInteractionView>,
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
        // Real host extension publications carry the session id on the
        // extension surface itself while the top-level event session id is
        // empty; fall back to it so extension-only events are not dropped.
        let session_id = event
            .session_id
            .clone()
            .filter(|id| !id.trim().is_empty())
            .or_else(|| {
                event
                    .extension
                    .as_ref()
                    .and_then(|extension| extension.session_id.clone())
                    .filter(|id| !id.trim().is_empty())
            })
            .unwrap_or_default();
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
            "mcp_interaction" => {
                if let Some(interaction) = &event.mcp_interaction {
                    state.pending_mcp = Some(McpInteractionView::from_wire(interaction, event));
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
                    if state
                        .pending_mcp
                        .as_ref()
                        .is_some_and(|m| &m.id == id || &m.prompt_id == id)
                    {
                        state.pending_mcp = None;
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
                state.pending_mcp = None;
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
