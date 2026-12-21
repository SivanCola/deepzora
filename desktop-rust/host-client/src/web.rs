//! Browser WebSocket protocol used by the shared Rust workbench.
//!
//! The Go service keeps execution, credentials, writes and approval decisions.
//! This module only validates the transport handshake and frames the UI sends.
#![forbid(unsafe_code)]

use deepzora_host_contract::{CONTRACT_DIGEST, PROTOCOL_VERSION};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use crate::RpcError;

pub const AUTH_PATH: &str = "/web/auth";
pub const SOCKET_PATH: &str = "/web/socket";
pub const SOCKET_PROTOCOL: &str = "deepzora-web";
pub const SOCKET_KEY_PREFIX: &str = "deepzora-web-key.";
pub const SESSION_STORAGE_KEY: &str = "deepzora-web-socket-key";

#[derive(Debug, Clone, PartialEq)]
pub enum WebFrame {
    Ready {
        protocol_version: i64,
        digest: String,
    },
    Event {
        event: String,
        args: Vec<Value>,
    },
    Reply {
        id: u64,
        result: Result<Value, RpcError>,
    },
    Other,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct WebReady {
    #[serde(rename = "protocolVersion")]
    pub protocol_version: i64,
    pub digest: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WebReadyError {
    ProtocolMismatch { expected: i64, got: i64 },
    ContractMismatch,
}

impl std::fmt::Display for WebReadyError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::ProtocolMismatch { expected, got } => {
                write!(f, "Web protocol {got} does not match expected {expected}")
            }
            Self::ContractMismatch => f.write_str("Web contract digest does not match the UI"),
        }
    }
}

impl std::error::Error for WebReadyError {}

/// Validate the service's ready frame against the generated desktop contract.
///
/// The browser bundle and the Go service are versioned together; a mismatch
/// must fail closed instead of dispatching commands against a different schema.
pub fn validate_ready(ready: &WebReady) -> Result<(), WebReadyError> {
    if ready.protocol_version != PROTOCOL_VERSION {
        return Err(WebReadyError::ProtocolMismatch {
            expected: PROTOCOL_VERSION,
            got: ready.protocol_version,
        });
    }
    if ready.digest != CONTRACT_DIGEST {
        return Err(WebReadyError::ContractMismatch);
    }
    Ok(())
}

pub fn parse_frame(raw: &str) -> Result<WebFrame, String> {
    let value: Value = serde_json::from_str(raw).map_err(|e| format!("invalid Web frame: {e}"))?;
    if value.get("ready").and_then(Value::as_bool) == Some(true) {
        let ready: WebReady = serde_json::from_value(value)
            .map_err(|e| format!("invalid Web ready frame: {e}"))?;
        return Ok(WebFrame::Ready {
            protocol_version: ready.protocol_version,
            digest: ready.digest,
        });
    }
    if let Some(event) = value.get("event").and_then(Value::as_str) {
        let args = value
            .get("args")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        return Ok(WebFrame::Event {
            event: event.to_string(),
            args,
        });
    }
    if let Some(id) = value.get("id").and_then(Value::as_u64) {
        if let Some(error) = value.get("error") {
            let error: RpcError = serde_json::from_value(error.clone())
                .map_err(|e| format!("invalid Web RPC error: {e}"))?;
            return Ok(WebFrame::Reply {
                id,
                result: Err(error),
            });
        }
        return Ok(WebFrame::Reply {
            id,
            result: Ok(value.get("value").cloned().unwrap_or(Value::Null)),
        });
    }
    Ok(WebFrame::Other)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct WorkspaceIndex {
    pub title: String,
    pub session_ids: Vec<String>,
}

/// Project the real GetWorkspaceSnapshot response into workspace title and
/// ordered session IDs. Unknown additive fields are ignored.
pub fn parse_workspace_snapshot(value: &Value) -> Result<WorkspaceIndex, String> {
    let workspaces = value
        .get("workspaces")
        .and_then(Value::as_array)
        .ok_or_else(|| "workspace snapshot missing workspaces".to_string())?;
    let mut index = WorkspaceIndex::default();
    for workspace in workspaces {
        if index.title.is_empty() {
            if let Some(title) = workspace
                .get("title")
                .and_then(Value::as_str)
                .map(str::trim)
                .filter(|title| !title.is_empty())
            {
                index.title = title.to_string();
            }
        }
        let Some(ids) = workspace.get("sessionIds").and_then(Value::as_array) else {
            continue;
        };
        for id in ids {
            let Some(id) = id
                .as_str()
                .map(str::trim)
                .filter(|id| !id.is_empty())
            else {
                continue;
            };
            if !index.session_ids.iter().any(|existing| existing == id) {
                index.session_ids.push(id.to_string());
            }
        }
    }
    Ok(index)
}

/// Project ListSessions into ordered (sessionId, display title) entries.
/// User titles win over previews; entries without either keep an empty title.
pub fn parse_session_list(value: &Value) -> Result<Vec<(String, String)>, String> {
    let sessions = value
        .as_array()
        .ok_or_else(|| "session list is not an array".to_string())?;
    let mut entries = Vec::with_capacity(sessions.len());
    let mut seen = std::collections::HashSet::new();
    for session in sessions {
        if session
            .get("deletedAt")
            .and_then(Value::as_i64)
            .unwrap_or(0)
            != 0
        {
            continue;
        }
        let Some(id) = session
            .get("sessionId")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|id| !id.is_empty())
        else {
            continue;
        };
        if !seen.insert(id.to_string()) {
            continue;
        }
        let title = session
            .get("title")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|title| !title.is_empty())
            .or_else(|| {
                session
                    .get("preview")
                    .and_then(Value::as_str)
                    .map(str::trim)
                    .filter(|preview| !preview.is_empty())
            })
            .unwrap_or("")
            .to_string();
        entries.push((id.to_string(), title));
    }
    Ok(entries)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HistoryEntry {
    pub role: String,
    pub content: String,
    pub reasoning: String,
}

/// Page metadata and display entries from a ReadSessionHistory response.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct SessionHistoryPage {
    pub entries: Vec<HistoryEntry>,
    pub start_turn: i64,
    pub end_turn: i64,
    pub total_turns: i64,
    pub has_older: bool,
}

/// Project a ReadSessionHistory page including its numeric turn cursor.
pub fn parse_session_history_page(value: &Value) -> Result<SessionHistoryPage, String> {
    let entries = parse_session_history(value)?;
    let turn = |name: &str| value.get(name).and_then(Value::as_i64).unwrap_or(0);
    Ok(SessionHistoryPage {
        entries,
        start_turn: turn("startTurn"),
        end_turn: turn("endTurn"),
        total_turns: turn("totalTurns"),
        has_older: value
            .get("hasOlder")
            .and_then(Value::as_bool)
            .unwrap_or(false),
    })
}

/// Project a ReadSessionHistory page into display messages. Additive fields
/// such as tool cards or usage metadata are intentionally ignored here.
pub fn parse_session_history(value: &Value) -> Result<Vec<HistoryEntry>, String> {
    let messages = value
        .get("messages")
        .and_then(Value::as_array)
        .ok_or_else(|| "session history missing messages".to_string())?;
    let mut entries = Vec::with_capacity(messages.len());
    for message in messages {
        let role = message
            .get("role")
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("notice")
            .to_string();
        let content = message
            .get("content")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let reasoning = message
            .get("reasoning")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        entries.push(HistoryEntry {
            role,
            content,
            reasoning,
        });
    }
    Ok(entries)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WorkspaceChangeFile {
    pub path: String,
    pub status: String,
}

/// Parse WorkspaceChanges files into path/status rows.
pub fn parse_workspace_changes(value: &Value) -> Result<Vec<WorkspaceChangeFile>, String> {
    let files = value
        .get("files")
        .and_then(Value::as_array)
        .ok_or_else(|| "workspace changes missing files".to_string())?;
    let mut out = Vec::with_capacity(files.len());
    for file in files {
        let Some(path) = file
            .get("path")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|path| !path.is_empty())
        else {
            continue;
        };
        let status = file
            .get("gitStatus")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|status| !status.is_empty())
            .map(str::to_string)
            .or_else(|| {
                let sources: Vec<&str> = file
                    .get("sources")
                    .and_then(Value::as_array)?
                    .iter()
                    .filter_map(Value::as_str)
                    .map(str::trim)
                    .filter(|source| !source.is_empty())
                    .collect();
                if sources.is_empty() {
                    None
                } else {
                    Some(sources.join(", "))
                }
            })
            .unwrap_or_else(|| "changed".to_string());
        out.push(WorkspaceChangeFile {
            path: path.to_string(),
            status,
        });
    }
    Ok(out)
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiffLineEntry {
    pub kind: String,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct WorkspaceChangeDetail {
    pub lines: Vec<DiffLineEntry>,
    pub source: String,
    pub binary: bool,
    pub truncated: bool,
}

/// Parse a WorkspaceChangeDetail unified diff into display rows.
pub fn parse_workspace_change_detail(value: &Value) -> Result<WorkspaceChangeDetail, String> {
    let binary = value
        .get("binary")
        .and_then(Value::as_bool)
        .unwrap_or(false);
    let truncated = value
        .get("truncated")
        .and_then(Value::as_bool)
        .unwrap_or(false);
    let source = value
        .get("source")
        .and_then(Value::as_str)
        .map(str::trim)
        .unwrap_or("")
        .to_string();
    let mut lines = Vec::new();
    if truncated {
        lines.push(DiffLineEntry {
            kind: "context".to_string(),
            text: "Diff truncated".to_string(),
        });
    } else if binary {
        lines.push(DiffLineEntry {
            kind: "context".to_string(),
            text: "Binary file".to_string(),
        });
    } else if let Some(diff) = value.get("diff").and_then(Value::as_str) {
        for raw in diff.lines() {
            if raw.starts_with("diff --git ")
                || raw.starts_with("index ")
                || raw.starts_with("--- ")
                || raw.starts_with("+++ ")
                || raw.starts_with("new file mode")
                || raw.starts_with("deleted file mode")
                || raw.starts_with("similarity index")
                || raw.starts_with("rename from")
                || raw.starts_with("rename to")
            {
                continue;
            }
            let kind = if raw.starts_with('+') {
                "added"
            } else if raw.starts_with('-') {
                "removed"
            } else {
                "context"
            };
            lines.push(DiffLineEntry {
                kind: kind.to_string(),
                text: raw.to_string(),
            });
        }
    }
    Ok(WorkspaceChangeDetail {
        lines,
        source,
        binary,
        truncated,
    })
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct SettingsSummary {
    pub default_model: String,
    pub approval_mode: String,
    pub theme: String,
    pub theme_style: String,
    pub fingerprint: String,
    pub models: Vec<String>,
}

/// Project the real Settings panel payload into the shared settings state.
pub fn parse_settings_summary(value: &Value) -> Result<SettingsSummary, String> {
    let field = |name: &str| {
        value
            .get(name)
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string()
    };
    let mut models = Vec::new();
    if let Some(providers) = value.get("providers").and_then(Value::as_array) {
        for provider in providers {
            let Some(name) = provider
                .get("name")
                .and_then(Value::as_str)
                .map(str::trim)
                .filter(|name| !name.is_empty())
            else {
                continue;
            };
            let Some(entries) = provider.get("models").and_then(Value::as_array) else {
                continue;
            };
            for model in entries {
                let Some(model) = model
                    .as_str()
                    .map(str::trim)
                    .filter(|model| !model.is_empty())
                else {
                    continue;
                };
                let reference = format!("{name}/{model}");
                if !models.contains(&reference) {
                    models.push(reference);
                }
            }
        }
    }
    let default_model = field("defaultModel");
    if models.is_empty() && !default_model.is_empty() {
        models.push(default_model.clone());
    }
    let summary = SettingsSummary {
        default_model,
        approval_mode: field("defaultToolApprovalMode"),
        theme: field("desktopTheme"),
        theme_style: field("desktopThemeStyle"),
        fingerprint: field("modelSettingsFingerprint"),
        models,
    };
    if summary.default_model.is_empty()
        && summary.approval_mode.is_empty()
        && summary.theme.is_empty()
    {
        return Err("settings response missing fields".to_string());
    }
    Ok(summary)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct PluginSummary {
    pub name: String,
    pub version: String,
    pub description: String,
    pub enabled: bool,
    pub skills: u64,
    pub commands: u64,
    pub hooks: u64,
    pub mcp_servers: u64,
    pub agents: u64,
    pub error: String,
}

/// Parse the Plugins command response into renderer-safe plugin summaries.
/// Entries without a name are skipped; an error-only placeholder fails closed.
pub fn parse_plugins(value: &Value) -> Result<Vec<PluginSummary>, String> {
    let items = value
        .as_array()
        .ok_or_else(|| "plugin list is not an array".to_string())?;
    let mut out = Vec::with_capacity(items.len());
    let mut placeholder_error = String::new();
    for item in items {
        let Some(name) = item
            .get("name")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|name| !name.is_empty())
        else {
            if let Some(error) = item
                .get("error")
                .and_then(Value::as_str)
                .map(str::trim)
                .filter(|error| !error.is_empty())
            {
                placeholder_error = error.to_string();
            }
            continue;
        };
        let text = |key: &str| {
            item.get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string()
        };
        let count = |key: &str| item.get(key).and_then(Value::as_u64).unwrap_or(0);
        out.push(PluginSummary {
            name: name.to_string(),
            version: text("version"),
            description: text("description"),
            enabled: item
                .get("enabled")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            skills: count("skills"),
            commands: count("commands"),
            hooks: count("hooks"),
            mcp_servers: count("mcpServers"),
            agents: count("agents"),
            error: text("error"),
        });
    }
    if out.is_empty() && !placeholder_error.is_empty() {
        return Err(placeholder_error);
    }
    Ok(out)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ModuleSummary {
    pub id: String,
    pub installed: bool,
    pub enabled: bool,
    pub source: String,
}

/// Parse the read-only Modules command response into renderer-safe module rows.
pub fn parse_modules(value: &Value) -> Result<Vec<ModuleSummary>, String> {
    let items = value
        .as_array()
        .ok_or_else(|| "module list is not an array".to_string())?;
    let mut out = Vec::with_capacity(items.len());
    for item in items {
        let Some(id) = item
            .get("id")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|id| !id.is_empty())
        else {
            continue;
        };
        out.push(ModuleSummary {
            id: id.to_string(),
            installed: item
                .get("installed")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            enabled: item
                .get("enabled")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            source: item
                .get("source")
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string(),
        });
    }
    Ok(out)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ExtensionActionSummary {
    pub plugin: String,
    pub action: String,
    pub slash: String,
    pub description: String,
}

/// Parse the ExtensionActions command response into palette-safe action rows.
/// Entries without a slash name are skipped; a non-array response fails closed.
pub fn parse_extension_actions(value: &Value) -> Result<Vec<ExtensionActionSummary>, String> {
    let items = value
        .as_array()
        .ok_or_else(|| "extension action list is not an array".to_string())?;
    let mut out = Vec::with_capacity(items.len());
    for item in items {
        let Some(slash) = item
            .get("slash")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|slash| !slash.is_empty())
        else {
            continue;
        };
        let text = |key: &str| {
            item.get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string()
        };
        out.push(ExtensionActionSummary {
            plugin: text("plugin"),
            action: text("action"),
            slash: slash.to_string(),
            description: text("description"),
        });
    }
    Ok(out)
}

fn string_or_json_value(value: &Value) -> Result<Value, String> {
    match value {
        Value::String(raw) => {
            serde_json::from_str(raw).map_err(|e| format!("invalid JSON response: {e}"))
        }
        other => Ok(other.clone()),
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct OfficialPluginSummary {
    pub id: String,
    pub name: String,
    pub version: String,
    pub description: String,
    pub platform: String,
    pub arch: String,
}

pub fn parse_official_plugins(value: &Value) -> Result<Vec<OfficialPluginSummary>, String> {
    let parsed = string_or_json_value(value)?;
    let items = parsed
        .as_array()
        .ok_or_else(|| "official plugin list is not an array".to_string())?;
    let mut out = Vec::with_capacity(items.len());
    for item in items {
        let text = |key: &str| {
            item.get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string()
        };
        let id = text("id");
        if id.is_empty() {
            continue;
        }
        out.push(OfficialPluginSummary {
            id,
            name: text("name"),
            version: text("version"),
            description: text("description"),
            platform: text("platform"),
            arch: text("arch"),
        });
    }
    Ok(out)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct OfficialPluginPlanSummary {
    pub plan_id: String,
    pub root_id: String,
    pub action_count: usize,
    pub warning_count: usize,
}

pub fn parse_official_plugin_plan(value: &Value) -> Result<OfficialPluginPlanSummary, String> {
    let parsed = string_or_json_value(value)?;
    let object = parsed
        .as_object()
        .ok_or_else(|| "official plugin plan is not an object".to_string())?;
    let text = |key: &str| {
        object
            .get(key)
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string()
    };
    Ok(OfficialPluginPlanSummary {
        plan_id: text("planId"),
        root_id: text("rootId"),
        action_count: object
            .get("actions")
            .and_then(Value::as_array)
            .map(|items| items.len())
            .unwrap_or(0),
        warning_count: object
            .get("warnings")
            .and_then(Value::as_array)
            .map(|items| items.len())
            .unwrap_or(0),
    })
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct PluginInstallPlanSummary {
    pub plan_id: String,
    pub ok: bool,
    pub applied: bool,
    pub error: String,
    pub action_count: usize,
    pub warning_count: usize,
}

/// Parse a PlanPluginInstall / InstallPlugin JSON string or object response.
pub fn parse_plugin_install_plan_response(value: &Value) -> Result<PluginInstallPlanSummary, String> {
    let parsed: Value = match value {
        Value::String(raw) => serde_json::from_str(raw)
            .map_err(|e| format!("invalid plugin install plan JSON: {e}"))?,
        other => other.clone(),
    };
    let Some(object) = parsed.as_object() else {
        return Err("plugin install plan is not an object".to_string());
    };
    let text = |key: &str| {
        object
            .get(key)
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string()
    };
    Ok(PluginInstallPlanSummary {
        plan_id: text("planId"),
        ok: object.get("ok").and_then(Value::as_bool).unwrap_or(false),
        applied: object.get("applied").and_then(Value::as_bool).unwrap_or(false),
        error: text("error"),
        action_count: object
            .get("actions")
            .and_then(Value::as_array)
            .map(|items| items.len())
            .unwrap_or(0),
        warning_count: object
            .get("warnings")
            .and_then(Value::as_array)
            .map(|items| items.len())
            .unwrap_or(0),
    })
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct McpToolSummary {
    pub name: String,
    pub description: String,
    pub read_only: bool,
    pub destructive: bool,
    pub schema_error: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct McpServerSummary {
    pub name: String,
    pub transport: String,
    pub status: String,
    pub enabled: bool,
    pub tools: u64,
    pub error: String,
    pub configured: bool,
    pub command: String,
    pub args: Vec<String>,
    pub url: String,
    pub auth_status: String,
    pub auth_url: String,
    pub auth_configured: bool,
    pub env_keys: Vec<String>,
    pub header_keys: Vec<String>,
    pub tool_list: Vec<McpToolSummary>,
}

/// Parse the MCPServers command response into renderer-safe server rows.
/// Entries without a name are skipped; a non-array response fails closed.
pub fn parse_mcp_servers(value: &Value) -> Result<Vec<McpServerSummary>, String> {
    let items = value
        .as_array()
        .ok_or_else(|| "MCP server list is not an array".to_string())?;
    let mut out = Vec::with_capacity(items.len());
    for item in items {
        let Some(name) = item
            .get("name")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|name| !name.is_empty())
        else {
            continue;
        };
        let text = |key: &str| {
            item.get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string()
        };
        out.push(McpServerSummary {
            name: name.to_string(),
            transport: text("transport"),
            status: text("status"),
            enabled: item
                .get("enabled")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            tools: item.get("tools").and_then(Value::as_u64).unwrap_or(0),
            error: text("error"),
            configured: item
                .get("configured")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            command: text("command"),
            args: item
                .get("args")
                .and_then(Value::as_array)
                .map(|items| {
                    items
                        .iter()
                        .filter_map(Value::as_str)
                        .map(str::to_string)
                        .collect()
                })
                .unwrap_or_default(),
            url: text("url"),
            auth_status: text("authStatus"),
            auth_url: text("authUrl"),
            auth_configured: item
                .get("authConfigured")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            env_keys: item
                .get("envKeys")
                .and_then(Value::as_array)
                .map(|keys| keys.iter().filter_map(Value::as_str).map(str::to_string).collect())
                .unwrap_or_default(),
            header_keys: item
                .get("headerKeys")
                .and_then(Value::as_array)
                .map(|keys| keys.iter().filter_map(Value::as_str).map(str::to_string).collect())
                .unwrap_or_default(),
            tool_list: item
                .get("toolList")
                .and_then(Value::as_array)
                .map(|tools| {
                    tools
                        .iter()
                        .filter_map(|tool| {
                            let name = tool
                                .get("name")
                                .and_then(Value::as_str)
                                .map(str::trim)
                                .filter(|name| !name.is_empty())?;
                            let text = |key: &str| {
                                tool.get(key)
                                    .and_then(Value::as_str)
                                    .map(str::trim)
                                    .unwrap_or("")
                                    .to_string()
                            };
                            Some(McpToolSummary {
                                name: name.to_string(),
                                description: text("description"),
                                read_only: tool
                                    .get("readOnlyHint")
                                    .and_then(Value::as_bool)
                                    .unwrap_or(false),
                                destructive: tool
                                    .get("destructiveHint")
                                    .and_then(Value::as_bool)
                                    .unwrap_or(false),
                                schema_error: text("schemaError"),
                            })
                        })
                        .collect()
                })
                .unwrap_or_default(),
        });
    }
    Ok(out)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct McpMarketplaceEntry {
    pub name: String,
    pub suggested_name: String,
    pub title: String,
    pub description: String,
    pub version: String,
    pub repository_url: String,
    pub installable: bool,
    pub unavailable_reason: String,
    pub transport: String,
    pub command: String,
    pub args: Vec<String>,
    pub url: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct McpMarketplaceView {
    pub servers: Vec<McpMarketplaceEntry>,
    pub cached: bool,
    pub warning: String,
}

/// Parse the MCPMarketplace command response. Entries without a name are
/// skipped; non-object responses and non-array servers fail closed.
pub fn parse_mcp_marketplace(value: &Value) -> Result<McpMarketplaceView, String> {
    if !value.is_object() {
        return Err("MCP marketplace response is not an object".to_string());
    }
    let servers = value
        .get("servers")
        .and_then(Value::as_array)
        .ok_or_else(|| "MCP marketplace servers are not an array".to_string())?;
    let mut out = Vec::with_capacity(servers.len());
    for item in servers {
        let Some(name) = item
            .get("name")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|name| !name.is_empty())
        else {
            continue;
        };
        let text = |key: &str| {
            item.get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string()
        };
        out.push(McpMarketplaceEntry {
            name: name.to_string(),
            suggested_name: text("suggestedName"),
            title: text("title"),
            description: text("description"),
            version: text("version"),
            repository_url: text("repositoryUrl"),
            installable: item
                .get("installable")
                .and_then(Value::as_bool)
                .unwrap_or(false),
            unavailable_reason: text("unavailableReason"),
            transport: text("transport"),
            command: text("command"),
            args: item
                .get("args")
                .and_then(Value::as_array)
                .map(|items| items.iter().filter_map(Value::as_str).map(str::to_string).collect())
                .unwrap_or_default(),
            url: text("url"),
        });
    }
    Ok(McpMarketplaceView {
        servers: out,
        cached: value
            .get("cached")
            .and_then(Value::as_bool)
            .unwrap_or(false),
        warning: value
            .get("warning")
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string(),
    })
}

/// Parse one MCPMarketplaceResolve entry object. Non-objects and entries
/// without a name fail closed.
pub fn parse_mcp_marketplace_entry(value: &Value) -> Result<McpMarketplaceEntry, String> {
    if !value.is_object() {
        return Err("MCP marketplace entry is not an object".to_string());
    }
    let wrapped = serde_json::json!({"servers": [value]});
    parse_mcp_marketplace(&wrapped)?
        .servers
        .into_iter()
        .next()
        .ok_or_else(|| "MCP marketplace entry is missing name".to_string())
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct McpInstallOutcome {
    pub name: String,
    pub state: String,
    pub action: String,
    pub message: String,
    pub tool_count: u64,
}

/// Parse the InstallMCPServer outcome. Only a well-formed object with a name
/// and state is accepted; callers treat any non-ready state as a failure.
pub fn parse_mcp_install_result(value: &Value) -> Result<McpInstallOutcome, String> {
    if !value.is_object() {
        return Err("MCP install response is not an object".to_string());
    }
    let text = |key: &str| {
        value
            .get(key)
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string()
    };
    let name = text("name");
    let state = text("state");
    if name.is_empty() || state.is_empty() {
        return Err("MCP install response is missing name or state".to_string());
    }
    Ok(McpInstallOutcome {
        name,
        state,
        action: text("action"),
        message: text("message"),
        tool_count: value.get("toolCount").and_then(Value::as_u64).unwrap_or(0),
    })
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct UpdateSummary {
    pub available: bool,
    pub current: String,
    pub latest: String,
    pub channel: String,
    pub error: String,
}

/// Parse a CheckUpdate response into the shared updater state.
pub fn parse_update_info(value: &Value) -> Result<UpdateSummary, String> {
    if !value.is_object() {
        return Err("update check response is not an object".to_string());
    }
    let text = |key: &str| {
        value
            .get(key)
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string()
    };
    let summary = UpdateSummary {
        available: value
            .get("available")
            .and_then(Value::as_bool)
            .unwrap_or(false),
        current: text("current"),
        latest: text("latest"),
        channel: text("channel"),
        error: text("err"),
    };
    if summary.current.is_empty() && summary.latest.is_empty() && summary.channel.is_empty() && summary.error.is_empty() {
        return Err("update check response missing fields".to_string());
    }
    Ok(summary)
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct TerminalShell {
    pub id: String,
    pub label: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct TerminalSession {
    pub id: String,
    pub title: String,
    pub shell: String,
    pub running: bool,
    pub exit_code: Option<i64>,
}

/// Parse the TerminalSessionView returned by CreateTerminalForTab.
pub fn parse_terminal_session(value: &Value) -> Result<TerminalSession, String> {
    let id = value
        .get("id")
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|id| !id.is_empty())
        .ok_or_else(|| "terminal session response missing id".to_string())?;
    Ok(TerminalSession {
        id: id.to_string(),
        title: value
            .get("title")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string(),
        shell: value
            .get("shell")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string(),
        running: value
            .get("running")
            .and_then(Value::as_bool)
            .unwrap_or(true),
        exit_code: value.get("exitCode").and_then(Value::as_i64),
    })
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct TerminalWorkspace {
    pub available: bool,
    pub read_only: bool,
    pub reason: String,
    pub shells: Vec<TerminalShell>,
    pub sessions: Vec<TerminalSession>,
}

/// Parse TerminalWorkspaceForTab into renderer-safe shells and sessions.
pub fn parse_terminal_workspace(value: &Value) -> Result<TerminalWorkspace, String> {
    if !value.is_object() {
        return Err("terminal workspace response is not an object".to_string());
    }
    let shells = value
        .get("shells")
        .and_then(Value::as_array)
        .map(|items| {
            items
                .iter()
                .filter_map(|item| {
                    let id = item.get("id").and_then(Value::as_str)?.trim();
                    if id.is_empty() {
                        return None;
                    }
                    let label = item
                        .get("label")
                        .and_then(Value::as_str)
                        .map(str::trim)
                        .filter(|label| !label.is_empty())
                        .unwrap_or(id);
                    Some(TerminalShell {
                        id: id.to_string(),
                        label: label.to_string(),
                    })
                })
                .collect()
        })
        .unwrap_or_default();
    let sessions = value
        .get("sessions")
        .and_then(Value::as_array)
        .map(|items| {
            items
                .iter()
                .filter_map(|item| {
                    let id = item.get("id").and_then(Value::as_str)?.trim();
                    if id.is_empty() {
                        return None;
                    }
                    Some(TerminalSession {
                        id: id.to_string(),
                        title: item
                            .get("title")
                            .and_then(Value::as_str)
                            .unwrap_or("")
                            .to_string(),
                        shell: item
                            .get("shell")
                            .and_then(Value::as_str)
                            .unwrap_or("")
                            .to_string(),
                        running: item
                            .get("running")
                            .and_then(Value::as_bool)
                            .unwrap_or(false),
                        exit_code: item.get("exitCode").and_then(Value::as_i64),
                    })
                })
                .collect()
        })
        .unwrap_or_default();
    Ok(TerminalWorkspace {
        available: value
            .get("available")
            .and_then(Value::as_bool)
            .unwrap_or(false),
        read_only: value
            .get("readOnly")
            .and_then(Value::as_bool)
            .unwrap_or(false),
        reason: value
            .get("reason")
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string(),
        shells,
        sessions,
    })
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuntimeTarget {
    pub tab_id: String,
    pub session_id: String,
}

/// Select the open runtime tab for a preferred session, falling back to the
/// first open tab when the preferred session is not bound.
pub fn parse_runtime_target(
    value: &Value,
    preferred_session: Option<&str>,
) -> Result<Option<RuntimeTarget>, String> {
    let sessions = value
        .get("sessions")
        .and_then(Value::as_array)
        .ok_or_else(|| "runtime state missing sessions".to_string())?;
    let preferred = preferred_session.map(str::trim).unwrap_or("");
    let mut fallback = None;
    for session in sessions {
        if session.get("open").and_then(Value::as_bool) != Some(true) {
            continue;
        }
        let Some(tab_id) = session
            .get("tabId")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|tab_id| !tab_id.is_empty())
        else {
            continue;
        };
        let session_id = session
            .get("sessionId")
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string();
        if !preferred.is_empty() && session_id == preferred {
            return Ok(Some(RuntimeTarget {
                tab_id: tab_id.to_string(),
                session_id,
            }));
        }
        if fallback.is_none() {
            fallback = Some(RuntimeTarget {
                tab_id: tab_id.to_string(),
                session_id,
            });
        }
    }
    Ok(fallback)
}

/// Select the open runtime tab with an exact tab id. Used after host commands
/// that rotate a tab to a new session id the client did not know in advance.
pub fn parse_runtime_target_for_tab(
    value: &Value,
    tab_id: &str,
) -> Result<Option<RuntimeTarget>, String> {
    let sessions = value
        .get("sessions")
        .and_then(Value::as_array)
        .ok_or_else(|| "runtime state missing sessions".to_string())?;
    let tab = tab_id.trim();
    if tab.is_empty() {
        return Ok(None);
    }
    for session in sessions {
        if session.get("open").and_then(Value::as_bool) != Some(true) {
            continue;
        }
        if session
            .get("tabId")
            .and_then(Value::as_str)
            .map(str::trim)
            != Some(tab)
        {
            continue;
        }
        let session_id = session
            .get("sessionId")
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string();
        return Ok(Some(RuntimeTarget {
            tab_id: tab.to_string(),
            session_id,
        }));
    }
    Ok(None)
}

#[derive(Debug, Default, Clone)]
pub struct WebClient {
    next_id: u64,
}

impl WebClient {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn command(&mut self, method: &str, args: &[Value]) -> Result<Value, String> {
        if method.is_empty() {
            return Err("Web command method is empty".to_string());
        }
        self.next_id = self.next_id.wrapping_add(1);
        if self.next_id == 0 {
            // The Go socket treats id 0 as unaddressable and never replies.
            self.next_id = 1;
        }
        Ok(json!({"id": self.next_id, "method": method, "args": args}))
    }

    pub fn command_text(&mut self, method: &str, args: &[Value]) -> Result<String, String> {
        let frame = self.command(method, args)?;
        serde_json::to_string(&frame).map_err(|e| format!("encode Web command: {e}"))
    }

    pub fn last_id(&self) -> u64 {
        self.next_id
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_session_history_entries() {
        let history = parse_session_history(&json!({
            "messages": [
                {"role": "user", "content": "hello"},
                {"role": "assistant", "content": "hi there", "reasoning": "thought"},
                {"role": "tool", "content": "", "toolName": "read_file"}
            ],
            "startTurn": 0,
            "totalTurns": 1
        }))
        .unwrap();
        assert_eq!(
            history,
            vec![
                HistoryEntry {
                    role: "user".to_string(),
                    content: "hello".to_string(),
                    reasoning: String::new(),
                },
                HistoryEntry {
                    role: "assistant".to_string(),
                    content: "hi there".to_string(),
                    reasoning: "thought".to_string(),
                },
                HistoryEntry {
                    role: "tool".to_string(),
                    content: String::new(),
                    reasoning: String::new(),
                },
            ]
        );
        assert!(parse_session_history(&json!({})).is_err());
    }

    #[test]
    fn parses_history_page_turn_window() {
        let page = parse_session_history_page(&json!({
            "messages": [{"role": "user", "content": "older"}],
            "startTurn": 2,
            "endTurn": 34,
            "totalTurns": 34,
            "hasOlder": true
        }))
        .unwrap();
        assert_eq!(page.start_turn, 2);
        assert_eq!(page.end_turn, 34);
        assert_eq!(page.total_turns, 34);
        assert!(page.has_older);
        assert_eq!(page.entries.len(), 1);
        let last = parse_session_history_page(&json!({
            "messages": [],
            "startTurn": 0,
            "endTurn": 2,
            "totalTurns": 34,
            "hasOlder": false
        }))
        .unwrap();
        assert_eq!(last.start_turn, 0);
        assert!(!last.has_older);
    }

    #[test]
    fn parses_workspace_changes_detail_and_settings() {
        let files = parse_workspace_changes(&json!({
            "files": [
                {"path": "rust-approval.txt", "sources": ["session"]},
                {"path": "session-one.txt", "gitStatus": "??"},
                {"path": " "}
            ]
        }))
        .unwrap();
        assert_eq!(
            files,
            vec![
                WorkspaceChangeFile {
                    path: "rust-approval.txt".to_string(),
                    status: "session".to_string(),
                },
                WorkspaceChangeFile {
                    path: "session-one.txt".to_string(),
                    status: "??".to_string(),
                },
            ]
        );
        assert!(parse_workspace_changes(&json!({})).is_err());

        let detail = parse_workspace_change_detail(&json!({
            "diff": "diff --git a/x b/x\nnew file mode 100644\n--- /dev/null\n+++ b/x\n@@ -0,0 +1,2 @@\n+first\n+second\n",
            "source": "session"
        }))
        .unwrap();
        assert_eq!(detail.source, "session");
        assert!(detail.lines.iter().any(|line| line.kind == "added" && line.text == "+first"));
        assert!(detail.lines.iter().all(|line| !line.text.starts_with("+++")));
        assert_eq!(
            parse_workspace_change_detail(&json!({"binary": true}))
                .unwrap()
                .lines[0]
                .text,
            "Binary file"
        );

        let settings = parse_settings_summary(&json!({
            "defaultModel": "wp14/model",
            "defaultToolApprovalMode": "workspace-write",
            "desktopTheme": "system",
            "desktopThemeStyle": "aurora",
            "modelSettingsFingerprint": "fp-1",
            "providers": [{"name": "wp14", "models": ["model", "model2"]}]
        }))
        .unwrap();
        assert_eq!(settings.default_model, "wp14/model");
        assert_eq!(settings.approval_mode, "workspace-write");
        assert_eq!(settings.theme, "system");
        assert_eq!(settings.theme_style, "aurora");
        assert_eq!(settings.fingerprint, "fp-1");
        assert_eq!(settings.models, vec!["wp14/model", "wp14/model2"]);
        assert!(parse_settings_summary(&json!({})).is_err());
    }

    #[test]
    fn parses_update_check_response() {
        let up_to_date = parse_update_info(&json!({
            "current": "v0.0.16",
            "channel": "stable"
        }))
        .unwrap();
        assert!(!up_to_date.available);
        assert_eq!(up_to_date.current, "v0.0.16");
        assert_eq!(up_to_date.channel, "stable");
        assert!(up_to_date.error.is_empty());
        let update = parse_update_info(&json!({
            "available": true,
            "current": "v0.0.16",
            "latest": "v0.0.17",
            "channel": "stable",
            "err": ""
        }))
        .unwrap();
        assert!(update.available);
        assert_eq!(update.latest, "v0.0.17");
        assert_eq!(parse_update_info(&json!({})).unwrap_err(), "update check response missing fields");
        assert!(parse_update_info(&json!([])).is_err());
        assert_eq!(
            parse_update_info(&json!({"current": "v1", "channel": "stable", "err": "offline"}))
                .unwrap()
                .error,
            "offline"
        );
    }

    #[test]
    fn parses_plugin_list_and_error_placeholder() {
        let plugins = parse_plugins(&json!([
            {
                "name": "wp14-demo",
                "version": "1.2.0",
                "description": "plugin fixture",
                "enabled": true,
                "skills": 2,
                "commands": 1,
                "hooks": 0,
                "mcpServers": 1,
                "agents": 3,
                "root": "/tmp/plugins/wp14-demo"
            },
            {"error": "broken entry"},
            {"name": " "}
        ]))
        .unwrap();
        assert_eq!(plugins.len(), 1);
        assert_eq!(plugins[0].name, "wp14-demo");
        assert_eq!(plugins[0].version, "1.2.0");
        assert_eq!(plugins[0].description, "plugin fixture");
        assert!(plugins[0].enabled);
        assert_eq!(plugins[0].skills, 2);
        assert_eq!(plugins[0].commands, 1);
        assert_eq!(plugins[0].mcp_servers, 1);
        assert_eq!(plugins[0].agents, 3);
        assert!(parse_plugins(&json!([])).unwrap().is_empty());
        assert_eq!(
            parse_plugins(&json!([{"error": "state unreadable"}])).unwrap_err(),
            "state unreadable"
        );
        assert!(parse_plugins(&json!({})).is_err());
    }

    #[test]
    fn parses_modules_shape() {
        let modules = parse_modules(&json!([
            {"id": "coding", "installed": true, "enabled": true, "source": "builtin"},
            {"id": "scheduler", "installed": false, "enabled": false, "source": "missing"},
            {"id": " "},
            {"source": "missing"}
        ]))
        .unwrap();
        assert_eq!(modules.len(), 2);
        assert_eq!(modules[0].id, "coding");
        assert!(modules[0].installed && modules[0].enabled);
        assert_eq!(modules[0].source, "builtin");
        assert!(!modules[1].installed && !modules[1].enabled);
        assert!(parse_modules(&json!([])).unwrap().is_empty());
        assert!(parse_modules(&json!({})).is_err());

        let actions = parse_extension_actions(&json!([
            {"plugin": "docs-organizer", "action": "organize", "slash": "/docs-organizer:organize", "description": "Organize documents"},
            {"plugin": "docs-organizer", "action": "apply", "slash": " "},
            {"action": "missing"}
        ]))
        .unwrap();
        assert_eq!(actions.len(), 1);
        assert_eq!(actions[0].plugin, "docs-organizer");
        assert_eq!(actions[0].action, "organize");
        assert_eq!(actions[0].slash, "/docs-organizer:organize");
        assert_eq!(actions[0].description, "Organize documents");
        assert!(parse_extension_actions(&json!([])).unwrap().is_empty());
        assert!(parse_extension_actions(&json!({})).is_err());

        let plan = parse_plugin_install_plan_response(&Value::String(
            json!({"ok": true, "applied": false, "planId": "hmac-v1:abc", "actions": [{"name": "docs-organizer"}], "warnings": ["w"]}).to_string(),
        ))
        .unwrap();
        assert_eq!(plan.plan_id, "hmac-v1:abc");
        assert!(plan.ok && !plan.applied);
        assert_eq!(plan.action_count, 1);
        assert_eq!(plan.warning_count, 1);
        let installed = parse_plugin_install_plan_response(&json!({"ok": true, "applied": true, "planId": "hmac-v1:abc"})).unwrap();
        assert!(installed.applied);
        assert!(parse_plugin_install_plan_response(&json!("not json")).is_err());
        assert!(parse_plugin_install_plan_response(&json!([])).is_err());

        let official = parse_official_plugins(&Value::String(
            json!([{"id": "official/demo", "name": "official-demo", "version": "1.0.0", "description": "Demo", "platform": "darwin", "arch": "arm64"}, {"id": " "}]).to_string(),
        ))
        .unwrap();
        assert_eq!(official.len(), 1);
        assert_eq!(official[0].id, "official/demo");
        assert_eq!(official[0].version, "1.0.0");
        assert_eq!(official[0].platform, "darwin");
        assert!(parse_official_plugins(&json!("{}")).is_err());
        let official_plan = parse_official_plugin_plan(&Value::String(
            json!({"planId": "hmac-v1:def", "rootId": "official/demo", "actions": [{}, {}], "warnings": ["w"]}).to_string(),
        ))
        .unwrap();
        assert_eq!(official_plan.plan_id, "hmac-v1:def");
        assert_eq!(official_plan.root_id, "official/demo");
        assert_eq!(official_plan.action_count, 2);
        assert_eq!(official_plan.warning_count, 1);
        assert!(parse_official_plugin_plan(&json!("bad")).is_err());

        let servers = parse_mcp_servers(&json!([
            {"name": " docs ", "transport": "stdio", "status": "connected", "enabled": true, "tools": 3, "configured": true, "command": "/usr/bin/python3", "args": ["-u", "server.py", 7], "url": "", "authStatus": "required", "authUrl": "https://auth.example.test", "authConfigured": true, "envKeys": ["API_KEY"], "headerKeys": ["Authorization"], "toolList": [{"name": "ask", "description": "Ask user", "readOnlyHint": true}, {"name": "", "description": "skip"}, {"name": "write", "description": "Write doc", "destructiveHint": true, "schemaError": "bad schema"}]},
            {"transport": "http", "enabled": false},
            {"name": "remote", "transport": "http", "status": "failed", "enabled": false, "tools": 0, "error": "offline", "url": "https://example.test/mcp"}
        ]))
        .unwrap();
        assert_eq!(servers.len(), 2);
        assert_eq!(servers[0].name, "docs");
        assert_eq!(servers[0].transport, "stdio");
        assert_eq!(servers[0].status, "connected");
        assert!(servers[0].enabled);
        assert_eq!(servers[0].tools, 3);
        assert!(servers[0].configured);
        assert_eq!(servers[0].command, "/usr/bin/python3");
        assert_eq!(servers[0].args, vec!["-u", "server.py"]);
        assert_eq!(servers[0].auth_status, "required");
        assert_eq!(servers[0].auth_url, "https://auth.example.test");
        assert!(servers[0].auth_configured);
        assert_eq!(servers[0].env_keys, vec!["API_KEY"]);
        assert_eq!(servers[0].header_keys, vec!["Authorization"]);
        assert_eq!(servers[0].tool_list.len(), 2);
        assert_eq!(servers[0].tool_list[0].name, "ask");
        assert!(servers[0].tool_list[0].read_only);
        assert_eq!(servers[0].tool_list[1].name, "write");
        assert!(servers[0].tool_list[1].destructive);
        assert_eq!(servers[0].tool_list[1].schema_error, "bad schema");
        assert_eq!(servers[1].name, "remote");
        assert_eq!(servers[1].error, "offline");
        assert!(!servers[1].configured);
        assert_eq!(servers[1].url, "https://example.test/mcp");
        assert!(parse_mcp_servers(&json!([])).unwrap().is_empty());
        assert!(parse_mcp_servers(&json!({})).is_err());

        let marketplace = parse_mcp_marketplace(&json!({
            "cached": true,
            "warning": "offline",
            "servers": [
                {"name": "io.example/wp14market", "suggestedName": "wp14market", "title": "WP14 Market", "description": "Fixture", "installable": true, "transport": "stdio", "command": "/usr/bin/python3", "args": ["server.py", 5]},
                {"suggestedName": "skip"},
                {"name": "io.example/unavailable", "installable": false, "unavailableReason": "requires secrets"}
            ]
        }))
        .unwrap();
        assert!(marketplace.cached);
        assert_eq!(marketplace.warning, "offline");
        assert_eq!(marketplace.servers.len(), 2);
        assert_eq!(marketplace.servers[0].suggested_name, "wp14market");
        assert_eq!(marketplace.servers[0].args, vec!["server.py"]);
        assert!(marketplace.servers[0].installable);
        assert!(!marketplace.servers[1].installable);
        assert_eq!(marketplace.servers[1].unavailable_reason, "requires secrets");
        assert!(parse_mcp_marketplace(&json!({"servers": {}})).is_err());
        assert!(parse_mcp_marketplace(&json!([])).is_err());
        let resolved = parse_mcp_marketplace_entry(&json!({
            "name": "io.example/wp14market", "suggestedName": "wp14market", "installable": true,
            "transport": "http", "url": "http://127.0.0.1:8787/mcp"
        }))
        .unwrap();
        assert_eq!(resolved.suggested_name, "wp14market");
        assert_eq!(resolved.transport, "http");
        assert!(parse_mcp_marketplace_entry(&json!({"suggestedName": "missing"})).is_err());
        assert!(parse_mcp_marketplace_entry(&json!([])).is_err());

        let installed = parse_mcp_install_result(&json!({
            "name": " docs ",
            "state": "ready",
            "action": "none",
            "message": "ready",
            "toolCount": 3
        }))
        .unwrap();
        assert_eq!(installed.name, "docs");
        assert_eq!(installed.state, "ready");
        assert_eq!(installed.tool_count, 3);
        let issue = parse_mcp_install_result(&json!({"name": "bad", "state": "issue", "message": "offline"})).unwrap();
        assert_eq!(issue.state, "issue");
        assert_eq!(issue.message, "offline");
        assert!(parse_mcp_install_result(&json!([])).is_err());
        assert!(parse_mcp_install_result(&json!({"name": "missing-state"})).is_err());
    }

    #[test]
    fn parses_terminal_workspace_shape() {
        let workspace = parse_terminal_workspace(&json!({
            "available": true,
            "readOnly": false,
            "shells": [{"id": "bash", "label": "bash"}],
            "sessions": [
                {"id": "term-1", "title": "bash", "shell": "bash", "running": true},
                {"id": " "}
            ]
        }))
        .unwrap();
        assert!(workspace.available);
        assert!(!workspace.read_only);
        assert_eq!(
            workspace.shells,
            vec![TerminalShell {
                id: "bash".to_string(),
                label: "bash".to_string(),
            }]
        );
        assert_eq!(workspace.sessions.len(), 1);
        assert_eq!(workspace.sessions[0].id, "term-1");
        assert!(workspace.sessions[0].running);
        assert!(parse_terminal_workspace(&json!([])).is_err());
        let session = parse_terminal_session(&json!({
            "id": "term-2",
            "title": "bash",
            "shell": "bash",
            "running": true
        }))
        .unwrap();
        assert_eq!(session.id, "term-2");
        assert!(session.running);
        assert!(parse_terminal_session(&json!({})).is_err());
    }

    #[test]
    fn ready_matches_generated_contract() {
        let ready = WebReady {
            protocol_version: PROTOCOL_VERSION,
            digest: CONTRACT_DIGEST.to_string(),
        };
        assert_eq!(validate_ready(&ready), Ok(()));
    }

    #[test]
    fn ready_rejects_protocol_and_digest_mismatch() {
        let wrong_protocol = WebReady {
            protocol_version: PROTOCOL_VERSION + 1,
            digest: CONTRACT_DIGEST.to_string(),
        };
        assert_eq!(
            validate_ready(&wrong_protocol),
            Err(WebReadyError::ProtocolMismatch {
                expected: PROTOCOL_VERSION,
                got: PROTOCOL_VERSION + 1,
            })
        );
        let wrong_digest = WebReady {
            protocol_version: PROTOCOL_VERSION,
            digest: "sha256:0000".to_string(),
        };
        assert_eq!(
            validate_ready(&wrong_digest),
            Err(WebReadyError::ContractMismatch)
        );
    }

    #[test]
    fn parses_ready_event_and_reply_frames() {
        let ready = parse_frame(
            &json!({
                "ready": true,
                "protocolVersion": PROTOCOL_VERSION,
                "digest": CONTRACT_DIGEST,
            })
            .to_string(),
        )
        .unwrap();
        assert_eq!(
            ready,
            WebFrame::Ready {
                protocol_version: PROTOCOL_VERSION,
                digest: CONTRACT_DIGEST.to_string(),
            }
        );

        let event = parse_frame(
            &json!({"event": "agent:event", "args": [{"kind": "text"}]}).to_string(),
        )
        .unwrap();
        assert_eq!(
            event,
            WebFrame::Event {
                event: "agent:event".to_string(),
                args: vec![json!({"kind": "text"})],
            }
        );

        let reply = parse_frame(&json!({"id": 7, "value": "1.2.3"}).to_string()).unwrap();
        assert_eq!(
            reply,
            WebFrame::Reply {
                id: 7,
                result: Ok(json!("1.2.3")),
            }
        );

        let failed = parse_frame(
            &json!({"id": 8, "error": {"code": -32601, "message": "unknown"}}).to_string(),
        )
        .unwrap();
        assert_eq!(
            failed,
            WebFrame::Reply {
                id: 8,
                result: Err(RpcError {
                    code: -32601,
                    message: "unknown".to_string(),
                    data: None,
                }),
            }
        );
        assert_eq!(parse_frame(r#"{"unexpected":true}"#).unwrap(), WebFrame::Other);
        assert!(parse_frame("{").is_err());
    }

#[test]
    fn parses_real_workspace_and_session_shapes() {
        let snapshot = parse_workspace_snapshot(&json!({
            "generation": 5,
            "workspaces": [{
                "id": "project-1",
                "root": "/tmp/wp14-real-workspace",
                "title": "wp14-real-workspace",
                "sessionIds": ["desktop-abc", "desktop-abc", "desktop-def"],
                "visible": true,
                "createdAt": 1,
                "updatedAt": 2
            }],
            "archivedSessionIds": [],
            "pendingCreates": []
        }))
        .unwrap();
        assert_eq!(
            snapshot,
            WorkspaceIndex {
                title: "wp14-real-workspace".to_string(),
                session_ids: vec!["desktop-abc".to_string(), "desktop-def".to_string()],
            }
        );
        let sessions = parse_session_list(&json!([
            {"sessionId": "desktop-abc", "title": "", "preview": "", "turns": 0},
            {"sessionId": "desktop-def", "title": "Named", "preview": "preview text"},
            {"sessionId": "desktop-ghi", "preview": "preview only"},
            {"sessionId": "desktop-abc", "title": "duplicate"},
            {"path": "missing-id", "preview": "skip"}
        ]))
        .unwrap();
        assert_eq!(
            sessions,
            vec![
                ("desktop-abc".to_string(), String::new()),
                ("desktop-def".to_string(), "Named".to_string()),
                ("desktop-ghi".to_string(), "preview only".to_string()),
            ]
        );
        assert!(parse_workspace_snapshot(&json!({})).is_err());
        assert!(parse_session_list(&json!({})).is_err());
    }

    #[test]
    fn parses_open_runtime_target_by_preferred_session_or_fallback() {
        let value = json!({
            "sessions": [
                {"tabId": "tab-closed", "sessionId": "s-closed", "open": false},
                {"tabId": "tab-1", "sessionId": "s-1", "open": true},
                {"tabId": "tab-2", "sessionId": "s-2", "open": true}
            ]
        });
        assert_eq!(
            parse_runtime_target(&value, Some("s-2")).unwrap(),
            Some(RuntimeTarget {
                tab_id: "tab-2".to_string(),
                session_id: "s-2".to_string(),
            })
        );
        assert_eq!(
            parse_runtime_target(&value, Some("missing")).unwrap(),
            Some(RuntimeTarget {
                tab_id: "tab-1".to_string(),
                session_id: "s-1".to_string(),
            })
        );
        assert_eq!(
            parse_runtime_target(&json!({"sessions": []}), None).unwrap(),
            None
        );
        assert!(parse_runtime_target(&json!({}), None).is_err());
        assert_eq!(
            parse_runtime_target_for_tab(&value, "tab-2").unwrap(),
            Some(RuntimeTarget {
                tab_id: "tab-2".to_string(),
                session_id: "s-2".to_string(),
            })
        );
        assert_eq!(
            parse_runtime_target_for_tab(&value, "tab-closed").unwrap(),
            None
        );
        assert_eq!(parse_runtime_target_for_tab(&value, " ").unwrap(), None);
        assert!(parse_runtime_target_for_tab(&json!({}), "tab-1").is_err());
    }

    #[test]
    fn commands_use_positive_ids_and_keep_argument_shapes() {
        let mut client = WebClient::new();
        let frame = client.command("Version", &[]).unwrap();
        assert_eq!(frame, json!({"id": 1, "method": "Version", "args": []}));
        let text = client
            .command_text("desktop/invoke", &[json!("Version"), json!([])])
            .unwrap();
        assert!(text.contains(r#""id":2"#));
        assert_eq!(client.last_id(), 2);
        assert!(client.command("", &[]).is_err());
    }
}
