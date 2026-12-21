//! Go host/browser.* reverse-call dispatcher for the WP-11 browser prototype.
//!
//! The Go BrowserExecutor reserves operations and then sends host/browser.*
//! requests to the shell. This module implements the shell half on top of the
//! out-of-process \`BrowserPane\` sidecar: grants bind desktop task tabs to
//! browser tabs, document tokens bind refs to a page epoch, writes rotate the
//! token after dispatch, and screenshots/downloads are written to task-owned
//! directories and returned only as paths.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::path::PathBuf;
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use base64::Engine as _;
use deepzora_host_client::host_calls::HostCallError;
use serde_json::{Value, json};

use crate::png::encode_bgra_png;
use crate::{BrowserError, BrowserPane, ShutdownReport};

pub const BROWSER_ERR_STALE_REFERENCE: i64 = -32010;
pub const BROWSER_ERR_TAKEN_OVER: i64 = -32011;
pub const BROWSER_ERR_NO_GRANT: i64 = -32012;
pub const BROWSER_ERR_FAILURE: i64 = -32013;

const DEFAULT_WIDTH: u32 = 480;
const DEFAULT_HEIGHT: u32 = 320;
const MAX_TRACE_ENTRIES: usize = 512;

fn invalid(message: impl Into<String>) -> HostCallError {
    HostCallError {
        code: -32602,
        message: message.into(),
    }
}

fn no_grant(message: impl Into<String>) -> HostCallError {
    HostCallError {
        code: BROWSER_ERR_NO_GRANT,
        message: format!("no browser grant: {}", message.into()),
    }
}

fn stale(message: impl Into<String>) -> HostCallError {
    HostCallError {
        code: BROWSER_ERR_STALE_REFERENCE,
        message: format!("stale reference: {}", message.into()),
    }
}

fn failure(kind: &str, detail: impl Into<String>) -> HostCallError {
    HostCallError {
        code: BROWSER_ERR_FAILURE,
        message: format!("{kind}: {}", detail.into()),
    }
}

fn require_object(params: &Value) -> Result<(), HostCallError> {
    if params.is_object() || params.is_null() {
        Ok(())
    } else {
        Err(invalid("host call params must be an object"))
    }
}

fn string_param(params: &Value, key: &str) -> Result<String, HostCallError> {
    match params.get(key) {
        Some(Value::String(value)) => Ok(value.clone()),
        Some(_) => Err(invalid(format!("host call param {key} must be a string"))),
        None => Err(invalid(format!("host call param {key} is required"))),
    }
}

fn opt_string(params: &Value, key: &str) -> Result<String, HostCallError> {
    match params.get(key) {
        Some(Value::String(value)) => Ok(value.clone()),
        Some(Value::Null) | None => Ok(String::new()),
        Some(_) => Err(invalid(format!("host call param {key} must be a string"))),
    }
}

fn opt_bool(params: &Value, key: &str, fallback: bool) -> Result<bool, HostCallError> {
    match params.get(key) {
        Some(Value::Bool(value)) => Ok(*value),
        Some(Value::Null) | None => Ok(fallback),
        Some(_) => Err(invalid(format!("host call param {key} must be a boolean"))),
    }
}

fn opt_number(params: &Value, key: &str, fallback: f64) -> Result<f64, HostCallError> {
    match params.get(key) {
        Some(Value::Number(value)) => value
            .as_f64()
            .ok_or_else(|| invalid(format!("host call param {key} must be a number"))),
        Some(Value::Null) | None => Ok(fallback),
        Some(_) => Err(invalid(format!("host call param {key} must be a number"))),
    }
}

fn opt_string_list(params: &Value, key: &str) -> Result<Vec<String>, HostCallError> {
    match params.get(key) {
        None | Some(Value::Null) => Ok(Vec::new()),
        Some(Value::Array(items)) => items
            .iter()
            .map(|item| {
                item.as_str()
                    .map(str::to_string)
                    .ok_or_else(|| invalid(format!("host call param {key} must contain strings")))
            })
            .collect(),
        Some(_) => Err(invalid(format!("host call param {key} must be a string list"))),
    }
}

fn now_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_millis() as u64)
        .unwrap_or(0)
}

fn valid_team_agent_id(value: &str) -> bool {
    value.len() == 18
        && value.starts_with("a-")
        && value[2..].chars().all(|ch| ch.is_ascii_hexdigit() && !ch.is_ascii_uppercase())
}

pub fn is_browser_host_method(method: &str) -> bool {
    method.starts_with("host/browser.")
}

#[derive(Debug, Clone)]
struct Grant {
    task_id: String,
    session_id: String,
    diagnostic_scope: String,
    generation: String,
}

#[derive(Debug, Clone)]
struct BoundTab {
    tab_id: String,
    task_id: String,
    session_id: String,
    url: String,
    title: String,
    temporary: bool,
    epoch: u64,
    width: u32,
    height: u32,
    default_width: u32,
    default_height: u32,
    viewport: Option<(u32, u32)>,
    viewport_revision: u64,
    history: Vec<String>,
    history_index: usize,
    current_token: Option<String>,
    refs: HashSet<String>,
    file_reference: Option<Value>,
}

#[derive(Debug, Clone)]
struct DocumentBinding {
    tab_id: String,
    epoch: u64,
    refs: HashSet<String>,
}

#[derive(Debug, Clone)]
struct Observation {
    tab_id: String,
    epoch: u64,
    viewport_revision: u64,
    css_width: u32,
    css_height: u32,
}

/// Shell-side implementation of \`host/browser.*\` for the WP-11 prototype.
pub struct BrowserHost {
    pane: Arc<BrowserPane>,
    multi_tab: bool,
    grants: HashMap<String, Grant>,
    tabs: BTreeMap<String, BoundTab>,
    documents: HashMap<String, DocumentBinding>,
    observations: HashMap<String, Observation>,
    requests: HashMap<String, String>,
    diagnostics: HashMap<String, Vec<Value>>,
    generation: String,
    counter: u64,
    png_sequence: u64,
    scratch_root: Option<PathBuf>,
    shutdown_report: Option<ShutdownReport>,
}

impl BrowserHost {
    pub fn new(pane: Arc<BrowserPane>) -> Self {
        let multi_tab = pane.supports("multi-tab");
        Self {
            pane,
            multi_tab,
            grants: HashMap::new(),
            tabs: BTreeMap::new(),
            documents: HashMap::new(),
            observations: HashMap::new(),
            requests: HashMap::new(),
            diagnostics: HashMap::new(),
            generation: format!("wp11-browser-host-{}", std::process::id()),
            counter: 0,
            png_sequence: 0,
            scratch_root: None,
            shutdown_report: None,
        }
    }

    pub fn with_scratch_root(mut self, root: impl Into<PathBuf>) -> Self {
        self.scratch_root = Some(root.into());
        self
    }

    pub fn pane(&self) -> &Arc<BrowserPane> {
        &self.pane
    }

    pub fn shutdown(&mut self) -> Result<ShutdownReport, BrowserError> {
        if let Some(report) = &self.shutdown_report {
            return Ok(report.clone());
        }
        let report = self.pane.shutdown()?;
        self.shutdown_report = Some(report.clone());
        Ok(report)
    }

    fn mint(&mut self, prefix: &str) -> String {
        self.counter += 1;
        format!("{prefix}-{}-{}", std::process::id(), self.counter)
    }

    fn engine_call(&self, method: &str, params: Value) -> Result<Value, HostCallError> {
        self.pane.call(method, params).map_err(|error| match error {
            BrowserError::Rpc { code, message } => HostCallError {
                code: match code {
                    BROWSER_ERR_STALE_REFERENCE
                    | BROWSER_ERR_TAKEN_OVER
                    | BROWSER_ERR_NO_GRANT
                    | BROWSER_ERR_FAILURE
                    | -32601
                    | -32602 => code,
                    _ => -32603,
                },
                message,
            },
            other => HostCallError::internal(other.to_string()),
        })
    }

    fn verify_grant(&self, grant_id: &str) -> Result<Grant, HostCallError> {
        let grant = self
            .grants
            .get(grant_id)
            .cloned()
            .ok_or_else(|| no_grant(format!("unknown grant {}", if grant_id.is_empty() { "(empty)" } else { grant_id })))?;
        if grant.generation != self.generation {
            return Err(no_grant("grant belongs to an earlier browser host generation"));
        }
        Ok(grant)
    }

    fn verify_tab(&self, grant_id: &str, tab_id: &str) -> Result<(Grant, BoundTab), HostCallError> {
        let grant = self.verify_grant(grant_id)?;
        let tab = self
            .tabs
            .get(tab_id)
            .cloned()
            .ok_or_else(|| no_grant("unknown browser tab"))?;
        if tab.task_id != grant.task_id {
            return Err(no_grant("browser tab belongs to another task"));
        }
        if tab.session_id != grant.session_id {
            return Err(no_grant("browser tab belongs to another session"));
        }
        Ok((grant, tab))
    }

    fn invalidate_tab_documents(&mut self, tab_id: &str) {
        let tokens: Vec<String> = self
            .documents
            .iter()
            .filter(|(_, binding)| binding.tab_id == tab_id)
            .map(|(token, _)| token.clone())
            .collect();
        for token in tokens {
            self.documents.remove(&token);
        }
        if let Some(tab) = self.tabs.get_mut(tab_id) {
            tab.current_token = None;
            tab.refs.clear();
        }
        self.observations.retain(|_, observation| observation.tab_id != tab_id);
    }

    fn issue_document(&mut self, tab_id: &str, epoch: u64, refs: HashSet<String>) -> String {
        self.invalidate_tab_documents(tab_id);
        let token = self.mint("doc");
        self.documents.insert(
            token.clone(),
            DocumentBinding {
                tab_id: tab_id.to_string(),
                epoch,
                refs: refs.clone(),
            },
        );
        if let Some(tab) = self.tabs.get_mut(tab_id) {
            tab.current_token = Some(token.clone());
            tab.refs = refs;
        }
        token
    }

    fn rotate_document(&mut self, old_token: &str) -> Option<String> {
        let binding = self.documents.get(old_token).cloned()?;
        let new_token = self.mint("doc");
        self.documents.remove(old_token);
        self.documents.insert(new_token.clone(), binding.clone());
        if let Some(tab) = self.tabs.get_mut(&binding.tab_id) {
            tab.current_token = Some(new_token.clone());
            tab.refs = binding.refs;
        }
        Some(new_token)
    }

    fn verify_document(&self, token: &str, tab: &BoundTab) -> Result<DocumentBinding, HostCallError> {
        let binding = self
            .documents
            .get(token)
            .cloned()
            .ok_or_else(|| stale("documentToken is not current for this tab"))?;
        if binding.tab_id != tab.tab_id {
            return Err(stale("documentToken is not current for this tab"));
        }
        if binding.epoch != tab.epoch {
            return Err(stale("documentToken predates the current document epoch"));
        }
        Ok(binding)
    }

    fn refresh_tab(&mut self, tab_id: &str) -> Result<BoundTab, HostCallError> {
        let value = self.engine_call("snapshot", json!({"tabId": tab_id}))?;
        let url = value.get("url").and_then(Value::as_str).map(str::to_string);
        let title = value.get("title").and_then(Value::as_str).map(str::to_string);
        let Some(tab) = self.tabs.get_mut(tab_id) else {
            return Err(no_grant("unknown browser tab"));
        };
        if let Some(url) = url {
            tab.url = url;
        }
        if let Some(title) = title {
            tab.title = title;
        }
        Ok(tab.clone())
    }

    fn task_directory(&self, task_id: &str) -> PathBuf {
        match &self.scratch_root {
            Some(root) => root.join(task_id),
            None => std::env::temp_dir().join("deepzora-browser").join(task_id),
        }
    }

    fn ensure_directory(&self, path: &std::path::Path) -> Result<(), HostCallError> {
        std::fs::create_dir_all(path)
            .map_err(|error| HostCallError::internal(format!("create browser task directory {}: {error}", path.display())))
    }

    fn tab_json(tab: &BoundTab) -> Value {
        json!({
            "id": tab.tab_id,
            "url": tab.url,
            "title": tab.title,
            "loading": false,
            "temporary": tab.temporary,
        })
    }

    fn record_diagnostics(
        &mut self,
        method: &str,
        params: &Value,
        outcome: &Result<Value, HostCallError>,
        elapsed: Duration,
    ) {
        if method == "host/browser.exportDiagnostics" {
            return;
        }
        let grant_id = params.get("grantId").and_then(Value::as_str).unwrap_or_default();
        let scope = self
            .grants
            .get(grant_id)
            .map(|grant| grant.diagnostic_scope.clone())
            .unwrap_or_default();
        if scope.is_empty() {
            return;
        }
        let entry = json!({
            "requestId": params.get("requestId").and_then(Value::as_str).unwrap_or_default(),
            "operationId": params.get("operationId").and_then(Value::as_str).unwrap_or_default(),
            "tabId": params.get("tabId").and_then(Value::as_str).unwrap_or_default(),
            "method": method,
            "phase": if outcome.is_ok() { "completed" } else { "failed" },
            "elapsedMs": elapsed.as_millis() as u64,
            "errorKind": outcome.as_ref().err().map(|error| error.code.to_string()).unwrap_or_default(),
        });
        let entries = self.diagnostics.entry(scope).or_default();
        if entries.len() < MAX_TRACE_ENTRIES {
            entries.push(entry);
        }
    }

    pub fn dispatch(&mut self, method: &str, params: &Value) -> Result<Value, HostCallError> {
        require_object(params)?;
        let started = Instant::now();
        let outcome = self.dispatch_inner(method, params);
        self.record_diagnostics(method, params, &outcome, started.elapsed());
        outcome
    }

    fn dispatch_inner(&mut self, method: &str, params: &Value) -> Result<Value, HostCallError> {
        match method {
            "host/browser.grant" => {
                let grant_id = string_param(params, "grantId")?;
                let task_id = string_param(params, "tabId")?;
                let session_id = opt_string(params, "sessionId")?;
                let diagnostic_scope = opt_string(params, "diagnosticScope")?;
                let team_agent_id = opt_string(params, "teamAgentId")?;
                if grant_id.is_empty() || task_id.is_empty() {
                    return Err(no_grant("grantId and tabId are required"));
                }
                if !team_agent_id.is_empty() && !valid_team_agent_id(&team_agent_id) {
                    return Err(no_grant("invalid team member identity"));
                }
                self.grants.insert(
                    grant_id,
                    Grant {
                        task_id,
                        session_id,
                        diagnostic_scope,
                        generation: self.generation.clone(),
                    },
                );
                Ok(json!({}))
            }
            "host/browser.revoke" => {
                let grant_id = string_param(params, "grantId")?;
                if let Some(grant) = self.grants.remove(&grant_id) {
                    let tab_ids: Vec<String> = self
                        .tabs
                        .values()
                        .filter(|tab| tab.task_id == grant.task_id && tab.session_id == grant.session_id)
                        .map(|tab| tab.tab_id.clone())
                        .collect();
                    for tab_id in tab_ids {
                        self.invalidate_tab_documents(&tab_id);
                    }
                }
                Ok(json!({}))
            }
            "host/browser.cancel" => {
                let grant_id = string_param(params, "grantId")?;
                let request_id = opt_string(params, "requestId")?;
                if !request_id.is_empty() {
                    if self.requests.get(&request_id).map(String::as_str) == Some(grant_id.as_str()) {
                        self.requests.remove(&request_id);
                    }
                }
                Ok(json!({}))
            }
            "host/browser.tabs.list" => {
                let grant_id = string_param(params, "grantId")?;
                let grant = self.verify_grant(&grant_id)?;
                let tab_ids: Vec<String> = self
                    .tabs
                    .values()
                    .filter(|tab| tab.task_id == grant.task_id && tab.session_id == grant.session_id)
                    .map(|tab| tab.tab_id.clone())
                    .collect();
                let mut tabs = Vec::new();
                for tab_id in tab_ids {
                    let tab = self.refresh_tab(&tab_id)?;
                    tabs.push(Self::tab_json(&tab));
                }
                Ok(json!({"tabs": tabs}))
            }
            "host/browser.tabs.open" => {
                let grant_id = string_param(params, "grantId")?;
                let url = string_param(params, "url")?;
                let temporary = opt_bool(params, "temporary", false)?;
                let grant = self.verify_grant(&grant_id)?;
                if url.trim().is_empty() {
                    return Err(invalid("host call param url is required"));
                }
                if !self.multi_tab && !self.tabs.is_empty() {
                    return Err(failure(
                        "capability_unsupported",
                        "the CEF prototype backend supports one browser tab at a time; close the current tab first",
                    ));
                }
                let request_id = opt_string(params, "requestId")?;
                if !request_id.is_empty() {
                    if self.requests.contains_key(&request_id) {
                        return Err(failure("cancelled", "duplicate request identity"));
                    }
                    self.requests.insert(request_id.clone(), grant_id.clone());
                }
                let outcome = self.pane.open(&url, DEFAULT_WIDTH, DEFAULT_HEIGHT);
                if !request_id.is_empty() {
                    self.requests.remove(&request_id);
                }
                let info = outcome.map_err(|error| match error {
                    BrowserError::Rpc { code, message } if code == -32602 => HostCallError { code: -32602, message },
                    other => HostCallError::internal(other.to_string()),
                })?;
                let tab = BoundTab {
                    tab_id: info.tab_id.clone(),
                    task_id: grant.task_id,
                    session_id: grant.session_id,
                    url: info.url.clone(),
                    title: info.title,
                    temporary,
                    epoch: 1,
                    width: info.width,
                    height: info.height,
                    default_width: DEFAULT_WIDTH,
                    default_height: DEFAULT_HEIGHT,
                    viewport: Some((info.width, info.height)),
                    viewport_revision: 0,
                    history: vec![info.url],
                    history_index: 0,
                    current_token: None,
                    refs: HashSet::new(),
                    file_reference: None,
                };
                let value = Self::tab_json(&tab);
                self.tabs.insert(tab.tab_id.clone(), tab);
                Ok(value)
            }
            "host/browser.tabs.navigate" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                let action = match params.get("action").and_then(Value::as_str) {
                    Some(value) if !value.is_empty() => value.to_string(),
                    _ => "url".to_string(),
                };
                let requested_url = opt_string(params, "url")?;
                let (target, next_index) = match action.as_str() {
                    "url" => {
                        if requested_url.trim().is_empty() {
                            return Err(invalid("host call param url is required when action is url"));
                        }
                        (requested_url, None)
                    }
                    "back" => {
                        if tab.history_index == 0 {
                            return Ok(Self::tab_json(&tab));
                        }
                        let index = tab.history_index - 1;
                        (tab.history[index].clone(), Some(index))
                    }
                    "forward" => {
                        if tab.history_index + 1 >= tab.history.len() {
                            return Ok(Self::tab_json(&tab));
                        }
                        let index = tab.history_index + 1;
                        (tab.history[index].clone(), Some(index))
                    }
                    "reload" => (tab.url.clone(), None),
                    other => return Err(invalid(format!("unsupported navigate action: {other}"))),
                };
                let reply = self.engine_call("navigate", json!({"tabId": tab_id, "url": target}))?;
                let url = reply.get("url").and_then(Value::as_str).map(str::to_string).unwrap_or_else(|| target.clone());
                let title = reply.get("title").and_then(Value::as_str).map(str::to_string).unwrap_or_default();
                if let Some(entry) = self.tabs.get_mut(&tab_id) {
                    entry.url = url.clone();
                    if !title.is_empty() {
                        entry.title = title;
                    }
                    entry.epoch += 1;
                    if action == "url" {
                        entry.history.truncate(entry.history_index + 1);
                        entry.history.push(url);
                        entry.history_index = entry.history.len() - 1;
                    } else if let Some(index) = next_index {
                        entry.history_index = index;
                    }
                }
                self.invalidate_tab_documents(&tab_id);
                let refreshed = self.tabs.get(&tab_id).cloned().ok_or_else(|| no_grant("unknown browser tab"))?;
                Ok(Self::tab_json(&refreshed))
            }
            "host/browser.tabs.close" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                self.verify_tab(&grant_id, &tab_id)?;
                let reply = self.engine_call("close", json!({"tabId": tab_id}))?;
                if reply.get("closed").and_then(Value::as_bool) != Some(true) {
                    return Err(HostCallError::internal("browser sidecar did not close the tab"));
                }
                self.invalidate_tab_documents(&tab_id);
                self.tabs.remove(&tab_id);
                Ok(json!({}))
            }
            "host/browser.snapshot" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let selector = opt_string(params, "selector")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                let reply = self.engine_call("snapshot", json!({"tabId": tab_id, "selector": selector}))?;
                let url = reply.get("url").and_then(Value::as_str).unwrap_or(&tab.url).to_string();
                let title = reply.get("title").and_then(Value::as_str).unwrap_or(&tab.title).to_string();
                let tree = reply.get("tree").and_then(Value::as_str).unwrap_or_default().to_string();
                let refs = reply.get("refs").and_then(Value::as_u64).unwrap_or(0);
                let width = reply.get("width").and_then(Value::as_u64).unwrap_or(tab.width as u64) as u32;
                let height = reply.get("height").and_then(Value::as_u64).unwrap_or(tab.height as u64) as u32;
                let ref_set: HashSet<String> = reply
                    .get("elements")
                    .and_then(Value::as_array)
                    .map(|elements| {
                        elements
                            .iter()
                            .filter_map(|element| element.get("ref").and_then(Value::as_str).map(str::to_string))
                            .collect()
                    })
                    .unwrap_or_default();
                let token = self.issue_document(&tab_id, tab.epoch, ref_set);
                if let Some(entry) = self.tabs.get_mut(&tab_id) {
                    entry.url = url.clone();
                    entry.title = title.clone();
                    entry.width = width;
                    entry.height = height;
                }
                let observation = json!({
                    "url": url,
                    "timeMs": now_ms(),
                    "documentEpoch": tab.epoch,
                    "viewportRevision": tab.viewport_revision,
                    "cssWidth": width,
                    "cssHeight": height,
                });
                Ok(json!({
                    "documentToken": token,
                    "url": url,
                    "title": title,
                    "tree": tree,
                    "refs": refs,
                    "observation": observation,
                }))
            }
            "host/browser.act" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let document_token = string_param(params, "documentToken")?;
                let action = string_param(params, "action")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                let binding = self.verify_document(&document_token, &tab)?;
                let ref_id = opt_string(params, "ref")?;
                let text = opt_string(params, "text")?;
                let keys = opt_string(params, "keys")?;
                let options = opt_string_list(params, "options")?;
                let files = opt_string_list(params, "files")?;
                let submit = opt_bool(params, "submit", false)?;
                let delta_x = opt_number(params, "deltaX", 0.0)?;
                let delta_y = opt_number(params, "deltaY", 0.0)?;
                let directory = opt_string(params, "directory")?;
                let dom_actions = self.pane.supports("dom-actions");
                if dom_actions && !ref_id.is_empty() && !binding.refs.contains(&ref_id) {
                    return Ok(json!({
                        "executed": false,
                        "reason": format!("element not found: {ref_id}"),
                        "documentToken": document_token,
                    }));
                }
                if dom_actions && action == "upload" {
                    for file in &files {
                        let path = std::path::Path::new(file);
                        if !path.is_absolute() {
                            return Ok(json!({
                                "executed": false,
                                "reason": format!("file path must be absolute: {file}"),
                                "documentToken": document_token,
                            }));
                        }
                        if !path.is_file() {
                            return Ok(json!({
                                "executed": false,
                                "reason": format!("file not found: {file}"),
                                "documentToken": document_token,
                            }));
                        }
                    }
                }
                let dir = if directory.is_empty() {
                    self.task_directory(&tab.task_id)
                } else {
                    PathBuf::from(directory)
                };
                self.ensure_directory(&dir)?;
                let reply = self.engine_call(
                    "act",
                    json!({
                        "tabId": tab_id,
                        "action": action,
                        "ref": ref_id,
                        "text": text,
                        "keys": keys,
                        "options": options,
                        "files": files,
                        "submit": submit,
                        "deltaX": delta_x,
                        "deltaY": delta_y,
                        "directory": dir.to_string_lossy(),
                    }),
                )?;
                let executed = reply.get("executed").and_then(Value::as_bool).unwrap_or(false);
                if executed {
                    let rotated = self.rotate_document(&document_token).unwrap_or(document_token);
                    Ok(json!({"executed": true, "documentToken": rotated}))
                } else {
                    let reason = reply
                        .get("reason")
                        .and_then(Value::as_str)
                        .filter(|value| !value.is_empty())
                        .unwrap_or("action was not executed")
                        .to_string();
                    Ok(json!({
                        "executed": false,
                        "reason": reason,
                        "documentToken": document_token,
                    }))
                }
            }
            "host/browser.screenshot" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let ref_id = opt_string(params, "ref")?;
                let full_page = opt_bool(params, "fullPage", false)?;
                let directory = string_param(params, "directory")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                let directory_path = std::path::Path::new(&directory);
                if !directory_path.is_absolute() || !directory_path.is_dir() {
                    return Err(HostCallError::internal(
                        "screenshot directory must be an existing absolute path",
                    ));
                }
                if !ref_id.is_empty() {
                    let token = tab
                        .current_token
                        .clone()
                        .ok_or_else(|| stale("element screenshots need a snapshot first"))?;
                    let binding = self.verify_document(&token, &tab)?;
                    if !binding.refs.contains(&ref_id) {
                        return Err(stale(format!("unknown element ref {ref_id}")));
                    }
                }
                let reply = self.engine_call(
                    "screenshot",
                    json!({"tabId": tab_id, "ref": ref_id, "fullPage": full_page}),
                )?;
                let width = reply.get("width").and_then(Value::as_u64).unwrap_or(0) as u32;
                let height = reply.get("height").and_then(Value::as_u64).unwrap_or(0) as u32;
                let format = reply.get("format").and_then(Value::as_str).unwrap_or_default();
                let encoding = reply.get("encoding").and_then(Value::as_str).unwrap_or_default();
                let data = reply.get("data").and_then(Value::as_str).unwrap_or_default();
                if format != "bgra8" || encoding != "base64" {
                    return Err(HostCallError::internal(format!(
                        "unsupported screenshot frame {format}/{encoding}"
                    )));
                }
                let pixels = base64::engine::general_purpose::STANDARD
                    .decode(data)
                    .map_err(|error| HostCallError::internal(format!("invalid screenshot base64: {error}")))?;
                let png = encode_bgra_png(width, height, &pixels).map_err(HostCallError::internal)?;
                self.png_sequence += 1;
                let timestamp = now_ms();
                let sequence = self.png_sequence;
                let target = directory_path.join(format!("shot-{timestamp}-{sequence}.png"));
                let temporary = directory_path.join(format!(".shot-{timestamp}-{sequence}.png.tmp"));
                std::fs::write(&temporary, &png).map_err(|error| {
                    HostCallError::internal(format!("write screenshot {}: {error}", temporary.display()))
                })?;
                if let Err(error) = std::fs::rename(&temporary, &target) {
                    let _ = std::fs::remove_file(&temporary);
                    return Err(HostCallError::internal(format!(
                        "publish screenshot {}: {error}",
                        target.display()
                    )));
                }
                #[cfg(unix)]
                {
                    use std::os::unix::fs::PermissionsExt;
                    let _ = std::fs::set_permissions(&target, std::fs::Permissions::from_mode(0o600));
                }
                let observation = json!({
                    "url": tab.url,
                    "timeMs": now_ms(),
                    "documentEpoch": tab.epoch,
                    "viewportRevision": tab.viewport_revision,
                    "cssWidth": tab.width,
                    "cssHeight": tab.height,
                });
                let mut result = json!({
                    "path": target.to_string_lossy(),
                    "mime": "image/png",
                    "width": width,
                    "height": height,
                    "observation": observation,
                });
                if ref_id.is_empty() && !full_page {
                    let observation_token = self.mint("obs");
                    self.observations.insert(
                        observation_token.clone(),
                        Observation {
                            tab_id: tab.tab_id.clone(),
                            epoch: tab.epoch,
                            viewport_revision: tab.viewport_revision,
                            css_width: tab.width,
                            css_height: tab.height,
                        },
                    );
                    if let Some(object) = result.as_object_mut() {
                        object.insert("observationToken".to_string(), json!(observation_token));
                        object.insert("cssWidth".to_string(), json!(tab.width));
                        object.insert("cssHeight".to_string(), json!(tab.height));
                    }
                }
                Ok(result)
            }
            "host/browser.downloads" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let wait_for_ms = opt_number(params, "waitForMs", 0.0)?.max(0.0) as u64;
                self.verify_tab(&grant_id, &tab_id)?;
                let reply = self.engine_call(
                    "downloads",
                    json!({"tabId": tab_id, "waitForMs": wait_for_ms}),
                )?;
                let downloads = reply.get("downloads").cloned().unwrap_or_else(|| json!([]));
                Ok(json!({"downloads": downloads}))
            }
            "host/browser.capabilities" => {
                let grant_id = string_param(params, "grantId")?;
                self.verify_grant(&grant_id)?;
                let dom = self.pane.supports("dom-snapshot");
                let actions = self.pane.supports("dom-actions");
                Ok(json!({
                    "capabilities": {
                        "query": dom,
                        "wait": dom,
                        "viewport": true,
                        "pointer": dom && actions,
                        "diagnostics": false,
                        "record": false,
                    }
                }))
            }
            "host/browser.viewport" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let action = string_param(params, "action")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                match action.as_str() {
                    "get" => {}
                    "set" => {
                        let width = opt_number(params, "width", 0.0)?;
                        let height = opt_number(params, "height", 0.0)?;
                        if width <= 0.0 || height <= 0.0 {
                            return Err(invalid("viewport set requires positive width and height"));
                        }
                        let width = width.round() as u32;
                        let height = height.round() as u32;
                        self.engine_call("resize", json!({"tabId": tab_id, "width": width, "height": height}))?;
                        if let Some(entry) = self.tabs.get_mut(&tab_id) {
                            entry.width = width;
                            entry.height = height;
                            entry.viewport = Some((width, height));
                            entry.viewport_revision += 1;
                        }
                        self.observations.retain(|_, observation| observation.tab_id != tab_id);
                    }
                    "reset" => {
                        self.engine_call(
                            "resize",
                            json!({"tabId": tab_id, "width": tab.default_width, "height": tab.default_height}),
                        )?;
                        if let Some(entry) = self.tabs.get_mut(&tab_id) {
                            entry.width = tab.default_width;
                            entry.height = tab.default_height;
                            entry.viewport = None;
                            entry.viewport_revision += 1;
                        }
                        self.observations.retain(|_, observation| observation.tab_id != tab_id);
                    }
                    other => return Err(invalid(format!("invalid viewport action: {other}"))),
                }
                let tab = self.tabs.get(&tab_id).cloned().ok_or_else(|| no_grant("unknown browser tab"))?;
                let viewport = tab
                    .viewport
                    .map(|(width, height)| json!({"width": width, "height": height, "scale": "fit"}));
                Ok(json!({
                    "viewport": viewport,
                    "revision": tab.viewport_revision,
                    "documentEpoch": tab.epoch,
                }))
            }
            "host/browser.query" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let document_token = string_param(params, "documentToken")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                self.verify_document(&document_token, &tab)?;
                if !self.pane.supports("dom-snapshot") {
                    return Err(failure("capability_unsupported", "query requires DOM snapshot support"));
                }
                let result = self.query_elements(&tab_id, params)?;
                Ok(result)
            }
            "host/browser.wait" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                self.verify_tab(&grant_id, &tab_id)?;
                if !self.pane.supports("dom-snapshot") {
                    return Err(failure("capability_unsupported", "wait requires DOM snapshot support"));
                }
                let timeout_ms = opt_number(params, "timeoutMs", 3000.0)?.clamp(1.0, 8000.0) as u64;
                let deadline = Instant::now() + Duration::from_millis(timeout_ms);
                let target_url = opt_string(params, "url")?;
                let state = opt_string(params, "state")?;
                let has_element_criteria = ["role", "name", "text", "testId"]
                    .iter()
                    .any(|key| params.get(*key).and_then(Value::as_str).is_some_and(|value| !value.is_empty()));
                loop {
                    let snapshot = self.engine_call("snapshot", json!({"tabId": tab_id, "selector": ""}))?;
                    let url = snapshot.get("url").and_then(Value::as_str).unwrap_or_default().to_string();
                    if has_element_criteria {
                        let result = self.query_elements_from_snapshot(&snapshot, params, &state)?;
                        let count = result.get("count").and_then(Value::as_u64).unwrap_or(0);
                        if (state == "hidden" && count == 0) || (state != "hidden" && count > 0) {
                            return Ok(json!({
                                "ready": true,
                                "url": url,
                                "count": count,
                                "refs": result.get("refs").cloned().unwrap_or_else(|| json!([])),
                                "ambiguous": result.get("ambiguous").cloned().unwrap_or(json!(false)),
                            }));
                        }
                    } else if target_url.is_empty() || target_url == url {
                        return Ok(json!({"ready": true, "url": url}));
                    }
                    if Instant::now() >= deadline {
                        return Err(failure(
                            "page_not_ready",
                            "wait condition did not become true before its deadline",
                        ));
                    }
                    std::thread::sleep(Duration::from_millis(25));
                }
            }
            "host/browser.pointer" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let document_token = string_param(params, "documentToken")?;
                let action = string_param(params, "action")?;
                let (_grant, tab) = self.verify_tab(&grant_id, &tab_id)?;
                self.verify_document(&document_token, &tab)?;
                if !self.pane.supports("dom-actions") {
                    return Err(failure("capability_unsupported", "pointer requires DOM action support"));
                }
                if !matches!(action.as_str(), "click" | "hover" | "drag") {
                    return Err(invalid(format!("invalid pointer action: {action}")));
                }
                let snapshot = self.engine_call("snapshot", json!({"tabId": tab_id, "selector": ""}))?;
                let rect_for = |ref_id: &str| -> Option<(f64, f64)> {
                    snapshot
                        .get("elements")
                        .and_then(Value::as_array)
                        .and_then(|elements| {
                            elements.iter().find(|element| {
                                element.get("ref").and_then(Value::as_str) == Some(ref_id)
                            })
                        })
                        .and_then(|element| element.get("rect"))
                        .and_then(|rect| {
                            let x = rect.get("x").and_then(Value::as_f64)?;
                            let y = rect.get("y").and_then(Value::as_f64)?;
                            let w = rect.get("width").and_then(Value::as_f64)?;
                            let h = rect.get("height").and_then(Value::as_f64)?;
                            Some((x + w / 2.0, y + h / 2.0))
                        })
                };
                let ref_id = opt_string(params, "ref")?;
                let (from_x, from_y) = if !ref_id.is_empty() {
                    rect_for(&ref_id).ok_or_else(|| stale(format!("pointer ref not found: {ref_id}")))?
                } else {
                    let observation_token = opt_string(params, "observationToken")?;
                    let observation = self
                        .observations
                        .get(&observation_token)
                        .cloned()
                        .ok_or_else(|| stale("coordinate observation expired; take a new viewport screenshot"))?;
                    if observation.tab_id != tab.tab_id
                        || observation.epoch != tab.epoch
                        || observation.viewport_revision != tab.viewport_revision
                    {
                        return Err(stale("coordinate observation expired; take a new viewport screenshot"));
                    }
                    let x = opt_number(params, "x", -1.0)?;
                    let y = opt_number(params, "y", -1.0)?;
                    if x < 0.0 || y < 0.0 || x >= observation.css_width as f64 || y >= observation.css_height as f64 {
                        return Err(invalid("coordinates fall outside the observed CSS viewport"));
                    }
                    (x, y)
                };
                let (to_x, to_y) = if action == "drag" {
                    let target_ref = opt_string(params, "targetRef")?;
                    if target_ref.is_empty() {
                        return Err(invalid("drag needs targetRef"));
                    }
                    rect_for(&target_ref).ok_or_else(|| stale(format!("pointer targetRef not found: {target_ref}")))?
                } else {
                    (from_x, from_y)
                };
                self.engine_call(
                    "input",
                    json!({"tabId": tab_id, "kind": "pointer_move", "x": from_x, "y": from_y}),
                )?;
                if action != "hover" {
                    self.engine_call(
                        "input",
                        json!({"tabId": tab_id, "kind": "pointer_click", "x": to_x, "y": to_y}),
                    )?;
                }
                let rotated = self.rotate_document(&document_token).unwrap_or(document_token);
                Ok(json!({"executed": true, "documentToken": rotated}))
            }
            "host/browser.diagnostics" => Err(failure(
                "capability_unsupported",
                "page diagnostic collection is unavailable",
            )),
            "host/browser.record" => Err(failure("capability_unsupported", "recording is unavailable")),
            "host/browser.exportDiagnostics" => {
                let scope = string_param(params, "scope")?;
                let traces = self.diagnostics.get(&scope).cloned().unwrap_or_default();
                Ok(json!({
                    "scope": scope,
                    "available": true,
                    "traces": traces,
                    "coverage": "WP-11 browser prototype: bounded host RPC trace; page content and URLs are not logged.",
                }))
            }
            "host/browser.preview.remember" => {
                let grant_id = string_param(params, "grantId")?;
                let tab_id = string_param(params, "tabId")?;
                let source = opt_string(params, "source")?;
                let path = opt_string(params, "path")?;
                let tool_call_id = opt_string(params, "toolCallId")?;
                self.verify_tab(&grant_id, &tab_id)?;
                if path.is_empty() {
                    return Err(invalid("host call param path is required"));
                }
                if let Some(tab) = self.tabs.get_mut(&tab_id) {
                    tab.file_reference = Some(json!({
                        "source": source,
                        "path": path,
                        "toolCallId": tool_call_id,
                    }));
                }
                Ok(json!({}))
            }
            other => Err(HostCallError {
                code: -32601,
                message: format!("unknown host method: {other}"),
            }),
        }
    }

    fn query_elements(&mut self, tab_id: &str, params: &Value) -> Result<Value, HostCallError> {
        let snapshot = self.engine_call("snapshot", json!({"tabId": tab_id, "selector": ""}))?;
        self.query_elements_from_snapshot(&snapshot, params, &opt_string(params, "state")?)
    }

    fn query_elements_from_snapshot(
        &self,
        snapshot: &Value,
        params: &Value,
        state: &str,
    ) -> Result<Value, HostCallError> {
        let role = opt_string(params, "role")?;
        let name = opt_string(params, "name")?;
        let text = opt_string(params, "text")?;
        let test_id = opt_string(params, "testId")?;
        let elements = snapshot
            .get("elements")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let mut refs = Vec::new();
        for element in &elements {
            if !role.is_empty() && element.get("role").and_then(Value::as_str) != Some(role.as_str()) {
                continue;
            }
            if !name.is_empty() && element.get("name").and_then(Value::as_str) != Some(name.as_str()) {
                continue;
            }
            if !test_id.is_empty() && element.get("id").and_then(Value::as_str) != Some(test_id.as_str()) {
                continue;
            }
            if !text.is_empty() {
                let matches_name = element.get("name").and_then(Value::as_str) == Some(text.as_str());
                let matches_value = element.get("value").and_then(Value::as_str) == Some(text.as_str());
                if !matches_name && !matches_value {
                    continue;
                }
            }
            if !state.is_empty() {
                let matches_state = match state {
                    "visible" => true,
                    "hidden" => false,
                    "enabled" => true,
                    "disabled" => false,
                    "checked" => element.get("pressed").and_then(Value::as_bool).unwrap_or(false),
                    "editable" => element.get("editable").and_then(Value::as_bool).unwrap_or(false),
                    _ => false,
                };
                if !matches_state {
                    continue;
                }
            }
            if let Some(ref_id) = element.get("ref").and_then(Value::as_str) {
                refs.push(ref_id.to_string());
            }
        }
        let count = refs.len();
        Ok(json!({
            "count": count,
            "refs": refs,
            "ambiguous": count > 1,
            "state": if state.is_empty() { Value::Null } else { json!(count > 0) },
        }))
    }
}

impl Drop for BrowserHost {
    fn drop(&mut self) {
        if self.shutdown_report.is_none() {
            let _ = self.pane.shutdown();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn validates_team_agent_identity_and_errors() {
        assert!(valid_team_agent_id("a-0123456789abcdef"));
        assert!(!valid_team_agent_id("a-xyz"));
        assert!(!valid_team_agent_id("../../browser"));
        assert!(!valid_team_agent_id(""));
        let error = no_grant("missing");
        assert_eq!(error.code, BROWSER_ERR_NO_GRANT);
        assert_eq!(stale("old").code, BROWSER_ERR_STALE_REFERENCE);
        assert_eq!(failure("page_not_ready", "x").code, BROWSER_ERR_FAILURE);
    }

    #[test]
    fn param_helpers_match_host_contract() {
        let params = json!({"grantId": "g", "temporary": true, "waitForMs": 12, "files": ["/a"]});
        assert_eq!(string_param(&params, "grantId").unwrap(), "g");
        assert_eq!(opt_bool(&params, "temporary", false).unwrap(), true);
        assert_eq!(opt_number(&params, "waitForMs", 0.0).unwrap(), 12.0);
        assert_eq!(opt_string_list(&params, "files").unwrap(), vec!["/a".to_string()]);
        assert!(string_param(&params, "missing").is_err());
        assert!(require_object(&json!(["not", "object"])).is_err());
    }
}
