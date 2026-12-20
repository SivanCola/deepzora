//! Native/WASM Rune workbench shell for WP-11 migration paths: sessions,
//! drafts, approvals, Markdown, diffs, terminal output and settings. Host
//! credentials, approval decisions, writes and processes remain owned by Go.
#![forbid(unsafe_code)]

#[cfg(target_arch = "wasm32")]
mod web_bridge;

use deepzora_workbench_state::{
    AskView, Decision, McpFieldKind, McpInteractionView, MessageRole, WorkbenchState,
};
#[cfg(test)]
use deepzora_workbench_state::ToolCard;
use rune::tok::{self, type_};
use rune::{AppSpec, Cx, El, ScrollSpec, TextEdit, Tx, col, el, row, text, text_input};
use rune_kit::{Kit, Markdown};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Surface {
    Chat,
    Diff,
    Terminal,
    Settings,
    Plugins,
    Updater,
    Notifications,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub enum ServiceConnection {
    #[default]
    Local,
    Connecting,
    Ready {
        version: Option<String>,
    },
    Failed(String),
}

impl ServiceConnection {
    pub fn label(&self) -> String {
        match self {
            Self::Local => "Local service".to_string(),
            Self::Connecting => "Connecting to Deepzora service".to_string(),
            Self::Ready { version: None } => "Connected to Deepzora service".to_string(),
            Self::Ready {
                version: Some(version),
            } => format!("Connected · Deepzora {version}"),
            Self::Failed(message) => format!("Web connection error: {message}"),
        }
    }

    pub fn failed(&self) -> bool {
        matches!(self, Self::Failed(_))
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DiffKind {
    Context,
    Added,
    Removed,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiffLine {
    pub kind: DiffKind,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiffFile {
    pub path: String,
    pub status: String,
    pub lines: Vec<DiffLine>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiffState {
    pub files: Vec<DiffFile>,
    pub selected: usize,
}

impl Default for DiffState {
    fn default() -> Self {
        Self {
            files: vec![DiffFile {
                path: "docs/summary.md".into(),
                status: "modified".into(),
                lines: vec![
                    DiffLine {
                        kind: DiffKind::Context,
                        text: "# Summary".into(),
                    },
                    DiffLine {
                        kind: DiffKind::Removed,
                        text: "-Old line".into(),
                    },
                    DiffLine {
                        kind: DiffKind::Added,
                        text: "+New line".into(),
                    },
                ],
            }],
            selected: 0,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TerminalTab {
    pub id: String,
    pub title: String,
    pub lines: Vec<String>,
    pub running: bool,
    pub service_session: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TerminalState {
    pub tabs: Vec<TerminalTab>,
    pub active: usize,
    pub service_loaded: bool,
    pub available: bool,
    pub read_only: bool,
    pub reason: String,
    pub shells: Vec<String>,
    pub shell_ids: Vec<String>,
}

impl Default for TerminalState {
    fn default() -> Self {
        Self {
            tabs: vec![TerminalTab {
                id: "shell-1".into(),
                title: "bash".into(),
                lines: vec!["$ printf 'ready'".into(), "ready".into()],
                running: false,
                service_session: false,
            }],
            active: 0,
            service_loaded: false,
            available: false,
            read_only: false,
            reason: String::new(),
            shells: Vec::new(),
            shell_ids: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SettingsState {
    pub model: String,
    pub approval_mode: String,
    pub theme: String,
    pub theme_style: String,
    pub fingerprint: String,
    pub models: Vec<String>,
    pub saved_revision: i64,
    pub loaded_from_service: bool,
}

impl Default for SettingsState {
    fn default() -> Self {
        Self {
            model: "deepseek-flash".into(),
            approval_mode: "workspace-write".into(),
            theme: "system".into(),
            theme_style: String::new(),
            fingerprint: String::new(),
            models: Vec::new(),
            saved_revision: 0,
            loaded_from_service: false,
        }
    }
}

pub struct PluginItem {
    pub id: String,
    pub name: String,
    pub version: String,
    pub enabled: bool,
    pub trust: String,
    pub capabilities: String,
    pub error: String,
}

pub struct ModuleItem {
    pub id: String,
    pub installed: bool,
    pub enabled: bool,
    pub source: String,
}

pub struct ExtensionActionItem {
    pub plugin: String,
    pub action: String,
    pub slash: String,
    pub description: String,
}

pub struct OfficialPluginItem {
    pub id: String,
    pub name: String,
    pub version: String,
    pub description: String,
    pub platform: String,
    pub arch: String,
}

pub struct McpToolItem {
    pub name: String,
    pub description: String,
    pub read_only: bool,
    pub destructive: bool,
    pub schema_error: String,
}

pub struct McpServerItem {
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
    pub tool_list: Vec<McpToolItem>,
}

pub struct McpMarketplaceItem {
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

pub struct PluginState {
    pub items: Vec<PluginItem>,
    pub modules: Vec<ModuleItem>,
    pub extension_actions: Vec<ExtensionActionItem>,
    pub install_open: bool,
    pub official_open: bool,
    pub official_source: TextEdit,
    pub official_plugins: Vec<OfficialPluginItem>,
    pub official_plan_id: String,
    pub official_plan_summary: String,
    pub official_status: String,
    pub official_discovered: bool,
    pub official_selected_id: String,
    pub official_selected_version: String,
    pub install_source: TextEdit,
    pub install_plan_id: String,
    pub install_summary: String,
    pub install_status: String,
    pub servers: Vec<McpServerItem>,
    pub marketplace: Vec<McpMarketplaceItem>,
    pub marketplace_warning: String,
    pub marketplace_open: bool,
    pub marketplace_query: TextEdit,
    pub pending_action: Option<String>,
    pub service_loaded: bool,
}

impl Default for PluginState {
    fn default() -> Self {
        Self {
            items: vec![
                PluginItem {
                    id: "docs-organizer".into(),
                    name: "Docs Organizer".into(),
                    version: String::new(),
                    enabled: true,
                    trust: "restricted".into(),
                    capabilities: String::new(),
                    error: String::new(),
                },
                PluginItem {
                    id: "legacy-runtime".into(),
                    name: "Legacy Runtime".into(),
                    version: String::new(),
                    enabled: false,
                    trust: "full".into(),
                    capabilities: String::new(),
                    error: String::new(),
                },
            ],
            modules: Vec::new(),
            extension_actions: Vec::new(),
            install_open: false,
            official_open: false,
            official_source: TextEdit::new(""),
            official_plugins: Vec::new(),
            official_plan_id: String::new(),
            official_plan_summary: String::new(),
            official_status: String::new(),
            official_discovered: false,
            official_selected_id: String::new(),
            official_selected_version: String::new(),
            install_source: TextEdit::new(""),
            install_plan_id: String::new(),
            install_summary: String::new(),
            install_status: String::new(),
            servers: Vec::new(),
            marketplace: Vec::new(),
            marketplace_warning: String::new(),
            marketplace_open: false,
            marketplace_query: TextEdit::new(""),
            pending_action: None,
            service_loaded: false,
        }
    }
}

pub struct NotificationItem {
    pub id: String,
    pub title: String,
    pub body: String,
    pub read: bool,
}

pub struct NotificationState {
    pub items: Vec<NotificationItem>,
}

impl Default for NotificationState {
    fn default() -> Self {
        Self {
            items: vec![
                NotificationItem {
                    id: "n1".into(),
                    title: "Approval required".into(),
                    body: "write summary.md".into(),
                    read: false,
                },
                NotificationItem {
                    id: "n2".into(),
                    title: "Update available".into(),
                    body: "v0.0.17".into(),
                    read: false,
                },
            ],
        }
    }
}

pub struct UpdaterState {
    pub status: String,
    pub version: String,
    pub latest: String,
    pub channel: String,
    pub available: bool,
    pub pending_action: Option<String>,
}

impl Default for UpdaterState {
    fn default() -> Self {
        Self {
            status: "idle".into(),
            version: String::new(),
            latest: String::new(),
            channel: String::new(),
            available: false,
            pending_action: None,
        }
    }
}

pub struct TrayState {
    pub visible: bool,
    pub last_action: Option<String>,
}

impl Default for TrayState {
    fn default() -> Self {
        Self {
            visible: true,
            last_action: None,
        }
    }
}

pub struct CrashRecoveryState {
    pub pending: Option<String>,
}

impl Default for CrashRecoveryState {
    fn default() -> Self {
        Self {
            pending: Some("Recovered unsent draft for session s-a".into()),
        }
    }
}

pub struct UiState {
    pub workbench: WorkbenchState,
    pub composer: TextEdit,
    pub decision: Option<Decision>,
    pub panel_assignment: Option<String>,
    pub panel_action_request_id: u64,
    pub panel_action_name: String,
    pub mcp_error: String,
    pub mcp_inputs: std::collections::BTreeMap<String, TextEdit>,
    pub submitted: Vec<String>,
    pub status: String,
    pub service: ServiceConnection,
    pub workspace_summary: String,
    pub active_tab_id: String,
    pub cancel_request_id: u64,
    pub history_start_turn: i64,
    pub history_has_older: bool,
    pub history_loading: bool,
    pub history_request_id: u64,
    pub session_select_request_id: u64,
    pub session_select_target: String,
    pub runtime_target_request_id: u64,
    pub workspace_snapshot_request_id: u64,
    pub new_session_request_id: u64,
    pub new_session_runtime_request_id: u64,
    pub new_session_tab_id: String,
    pub workspace_changes_request_id: u64,
    pub change_detail_request_id: u64,
    pub change_detail_path: String,
    pub settings_request_id: u64,
    pub settings_update_request_id: u64,
    pub settings_pending_theme: String,
    pub settings_approval_request_id: u64,
    pub settings_pending_approval: String,
    pub settings_model_request_id: u64,
    pub settings_pending_model: String,
    pub settings_refresh_status: String,
    pub plugins_request_id: u64,
    pub modules_request_id: u64,
    pub extension_actions_request_id: u64,
    pub plugin_install_plan_request_id: u64,
    pub plugin_install_apply_request_id: u64,
    pub plugin_remove_request_id: u64,
    pub plugin_remove_name: String,
    pub plugin_remove_confirm: String,
    pub official_discover_request_id: u64,
    pub official_plan_request_id: u64,
    pub official_install_request_id: u64,
    pub plugins_refresh_status: String,
    pub plugin_toggle_request_id: u64,
    pub plugin_toggle_name: String,
    pub marketplace_request_id: u64,
    pub marketplace_resolve_request_id: u64,
    pub marketplace_resolve_name: String,
    pub mcp_servers_request_id: u64,
    pub mcp_toggle_request_id: u64,
    pub mcp_toggle_name: String,
    pub mcp_toggle_enabled: bool,
    pub mcp_reconnect_request_id: u64,
    pub mcp_reconnect_name: String,
    pub mcp_remove_request_id: u64,
    pub mcp_remove_name: String,
    pub mcp_remove_confirm: String,
    pub mcp_add_request_id: u64,
    pub mcp_add_pending_name: String,
    pub mcp_update_request_id: u64,
    pub mcp_update_name: String,
    pub mcp_clear_auth_request_id: u64,
    pub mcp_clear_auth_name: String,
    pub mcp_auth_request_id: u64,
    pub mcp_auth_name: String,
    pub mcp_edit_name: String,
    pub mcp_tools_open: String,
    pub mcp_add_open: bool,
    pub mcp_add_name: TextEdit,
    pub mcp_add_transport: TextEdit,
    pub mcp_add_command: TextEdit,
    pub mcp_add_args: TextEdit,
    pub mcp_add_url: TextEdit,
    pub mcp_add_env: TextEdit,
    pub mcp_add_headers: TextEdit,
    pub module_toggle_request_id: u64,
    pub module_toggle_name: String,
    pub module_toggle_enabled: bool,
    pub module_remove_request_id: u64,
    pub module_remove_name: String,
    pub module_remove_confirm: String,
    pub updater_request_id: u64,
    pub terminal_workspace_request_id: u64,
    pub terminal_create_request_id: u64,
    pub terminal_write_request_id: u64,
    pub terminal_output_request_id: u64,
    pub terminal_close_request_id: u64,
    pub terminal_closing_session_id: String,
    pub terminal_command: TextEdit,
    pub terminal_output_buffer: String,
    pub shell_turn_active: bool,
    pub shell_request_id: u64,
    pub surface: Surface,
    pub diff: DiffState,
    pub terminal: TerminalState,
    pub settings: SettingsState,
    pub plugins: PluginState,
    pub notifications: NotificationState,
    pub updater: UpdaterState,
    pub tray: TrayState,
    pub crash_recovery: CrashRecoveryState,
}

impl Default for UiState {
    fn default() -> Self {
        Self {
            workbench: WorkbenchState::new(),
            composer: TextEdit::new(""),
            decision: None,
            panel_assignment: None,
            panel_action_request_id: 0,
            panel_action_name: String::new(),
            mcp_error: String::new(),
            mcp_inputs: std::collections::BTreeMap::new(),
            submitted: Vec::new(),
            status: "Ready".into(),
            service: ServiceConnection::Local,
            workspace_summary: String::new(),
            active_tab_id: String::new(),
            cancel_request_id: 0,
            history_start_turn: 0,
            history_has_older: false,
            history_loading: false,
            history_request_id: 0,
            session_select_request_id: 0,
            session_select_target: String::new(),
            runtime_target_request_id: 0,
            workspace_snapshot_request_id: 0,
            new_session_request_id: 0,
            new_session_runtime_request_id: 0,
            new_session_tab_id: String::new(),
            workspace_changes_request_id: 0,
            change_detail_request_id: 0,
            change_detail_path: String::new(),
            settings_request_id: 0,
            settings_update_request_id: 0,
            settings_pending_theme: String::new(),
            settings_approval_request_id: 0,
            settings_pending_approval: String::new(),
            settings_model_request_id: 0,
            settings_pending_model: String::new(),
            settings_refresh_status: String::new(),
            plugins_request_id: 0,
            modules_request_id: 0,
            extension_actions_request_id: 0,
            plugin_install_plan_request_id: 0,
            plugin_install_apply_request_id: 0,
            plugin_remove_request_id: 0,
            plugin_remove_name: String::new(),
            plugin_remove_confirm: String::new(),
            official_discover_request_id: 0,
            official_plan_request_id: 0,
            official_install_request_id: 0,
            plugins_refresh_status: String::new(),
            plugin_toggle_request_id: 0,
            plugin_toggle_name: String::new(),
            marketplace_request_id: 0,
            marketplace_resolve_request_id: 0,
            marketplace_resolve_name: String::new(),
            mcp_servers_request_id: 0,
            mcp_toggle_request_id: 0,
            mcp_toggle_name: String::new(),
            mcp_toggle_enabled: false,
            mcp_reconnect_request_id: 0,
            mcp_reconnect_name: String::new(),
            mcp_remove_request_id: 0,
            mcp_remove_name: String::new(),
            mcp_remove_confirm: String::new(),
            mcp_add_request_id: 0,
            mcp_add_pending_name: String::new(),
            mcp_update_request_id: 0,
            mcp_update_name: String::new(),
            mcp_clear_auth_request_id: 0,
            mcp_clear_auth_name: String::new(),
            mcp_auth_request_id: 0,
            mcp_auth_name: String::new(),
            mcp_edit_name: String::new(),
            mcp_tools_open: String::new(),
            mcp_add_open: false,
            mcp_add_name: TextEdit::new(""),
            mcp_add_transport: TextEdit::new(""),
            mcp_add_command: TextEdit::new(""),
            mcp_add_args: TextEdit::new(""),
            mcp_add_url: TextEdit::new(""),
            mcp_add_env: TextEdit::new(""),
            mcp_add_headers: TextEdit::new(""),
            module_toggle_request_id: 0,
            module_toggle_name: String::new(),
            module_toggle_enabled: false,
            module_remove_request_id: 0,
            module_remove_name: String::new(),
            module_remove_confirm: String::new(),
            updater_request_id: 0,
            terminal_workspace_request_id: 0,
            terminal_create_request_id: 0,
            terminal_write_request_id: 0,
            terminal_output_request_id: 0,
            terminal_close_request_id: 0,
            terminal_closing_session_id: String::new(),
            terminal_command: TextEdit::new(""),
            terminal_output_buffer: String::new(),
            shell_turn_active: false,
            shell_request_id: 0,
            surface: Surface::Chat,
            diff: DiffState::default(),
            terminal: TerminalState::default(),
            settings: SettingsState::default(),
            plugins: PluginState::default(),
            notifications: NotificationState::default(),
            updater: UpdaterState::default(),
            tray: TrayState::default(),
            crash_recovery: CrashRecoveryState::default(),
        }
    }
}

impl UiState {
    pub fn select_workbench_session(&mut self, target: &str, tx: &mut Tx) {
        if let Some(current) = self.workbench.active_session().map(str::to_string) {
            self.workbench.set_draft(&current, &self.composer.text);
        }
        self.workbench.select_session(target);
        self.composer.text = self.workbench.draft(target).to_string();
        #[cfg(target_arch = "wasm32")]
        if !matches!(self.service, ServiceConnection::Local) {
            self.history_has_older = false;
            self.history_start_turn = 0;
            self.history_loading = false;
            self.active_tab_id.clear();
            web_bridge::clear_active_tab();
            let request_id = web_bridge::select_session(target);
            if request_id == 0 {
                self.status = "Session history not requested: Web service target unavailable".into();
                return;
            }
            self.session_select_request_id = request_id;
            self.session_select_target = target.to_string();
            self.status = "Loading session history".into();
            tx.scroll_to_bottom("messages");
            return;
        }
        self.status = format!("Session {target}");
        tx.scroll_to_bottom("messages");
    }

    pub fn start_new_session(&mut self, _tx: &mut Tx) {
        #[cfg(target_arch = "wasm32")]
        if !matches!(self.service, ServiceConnection::Local) {
            if self.new_session_request_id != 0 || self.new_session_runtime_request_id != 0 {
                self.status = "New session already in progress".into();
                return;
            }
            let tab_id = self.active_tab_id.trim().to_string();
            if tab_id.is_empty() {
                self.status = "New session not requested: Web service target unavailable".into();
                return;
            }
            if let Some(current) = self.workbench.active_session().map(str::to_string) {
                self.workbench.set_draft(&current, &self.composer.text);
            }
            let request_id = web_bridge::new_session(&tab_id);
            if request_id == 0 {
                self.status = "New session not requested: Web service target unavailable".into();
                return;
            }
            self.new_session_request_id = request_id;
            self.new_session_tab_id = tab_id;
            self.status = "Creating new session".into();
            return;
        }
        self.status = "New session requires the connected service".into();
    }

    pub fn run_terminal_command(&mut self, tx: &mut Tx) {
        #[cfg(not(target_arch = "wasm32"))]
        let _ = tx;
        let command = self.terminal_command.text.trim().to_string();
        if command.is_empty() {
            return;
        }
        #[cfg(target_arch = "wasm32")]
        if !matches!(self.service, ServiceConnection::Local) {
            let interactive = self
                .terminal
                .tabs
                .get(self.terminal.active)
                .filter(|tab| tab.service_session && !tab.id.is_empty())
                .map(|tab| tab.id.clone());
            if let Some(session_id) = interactive {
                let request_id = web_bridge::write_terminal(&session_id, &format!("{command}\n"));
                if request_id == 0 {
                    self.status = "Terminal input not sent: Web service target unavailable".into();
                    return;
                }
                self.terminal_write_request_id = request_id;
                if let Some(tab) = self.terminal.tabs.get_mut(self.terminal.active) {
                    tab.lines.push(format!("$ {command}"));
                }
                self.terminal_command.clear();
                self.status = "Terminal command sent".into();
                tx.scroll_to_bottom("terminal-lines");
                return;
            }
        }
        #[cfg(target_arch = "wasm32")]
        if !matches!(self.service, ServiceConnection::Local) {
            let request_id = web_bridge::run_shell_command(&command);
            if request_id == 0 {
                self.status = "Shell command not sent: Web service target unavailable".into();
                return;
            }
            self.shell_request_id = request_id;
            self.shell_turn_active = true;
            self.terminal_output_buffer.clear();
            if let Some(tab) = self.terminal.tabs.get_mut(self.terminal.active) {
                tab.lines = vec![format!("$ {command}")];
                tab.running = true;
            } else {
                self.terminal.tabs.push(TerminalTab {
                    id: "shell".into(),
                    title: "bash".into(),
                    lines: vec![format!("$ {command}")],
                    running: true,
                    service_session: false,
                });
                self.terminal.active = self.terminal.tabs.len() - 1;
            }
            self.terminal_command.clear();
            self.status = "Running shell command".into();
            tx.scroll_to_bottom("terminal-lines");
            return;
        }
        self.terminal_command.clear();
        if let Some(tab) = self.terminal.tabs.get_mut(self.terminal.active) {
            tab.lines.push(format!("$ {command}"));
            tab.lines
                .push("Shell command is available from the connected service".into());
        }
        self.status = "Shell command requires the connected service".into();
    }

    pub fn send(&mut self, tx: &mut Tx) {
        let Some(session) = self.workbench.active_session().map(str::to_string) else {
            return;
        };
        self.workbench.set_draft(&session, &self.composer.text);
        if let Some(text) = self.workbench.submit_draft(&session) {
            #[cfg(target_arch = "wasm32")]
            if !matches!(self.service, ServiceConnection::Local)
                && !web_bridge::submit_message(&text)
            {
                self.workbench.restore_draft(&session, &text);
                self.status = "Message not sent: Web service target unavailable".into();
                return;
            }
            self.composer.clear();
            self.status = format!("Queued for {session}");
            self.submitted.push(text);
            tx.scroll_to_bottom("messages");
        }
    }
}

fn ask_answers_json(ask: &AskView) -> String {
    let answers: Vec<serde_json::Value> = ask
        .questions
        .iter()
        .enumerate()
        .map(|(index, question)| {
            serde_json::json!({
                "questionId": question.id,
                "selected": ask.selected.get(index).cloned().unwrap_or_default(),
            })
        })
        .collect();
    serde_json::to_string(&answers).unwrap_or_else(|_| "[]".to_string())
}

fn ask_ready(ask: &AskView) -> bool {
    ask.questions
        .iter()
        .enumerate()
        .all(|(index, _)| ask.selected.get(index).is_some_and(|selected| !selected.is_empty()))
}

fn submit_ask(state: &mut UiState, session_id: &str) {
    let Some(ask) = state
        .workbench
        .session(session_id)
        .and_then(|session| session.pending_ask.clone())
    else {
        return;
    };
    if !ask_ready(&ask) {
        state.status = "Answer every question before submitting".into();
        return;
    }
    let questions_json = ask_answers_json(&ask);
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        if state.active_tab_id.trim().is_empty()
            || !web_bridge::resolve_ask(
                &ask.prompt_id,
                &ask.turn_id,
                &ask.runtime_epoch,
                &ask.kind,
                &questions_json,
            )
        {
            state.status = "Answer not sent: Web service target unavailable".into();
            return;
        }
    }
    let _ = &questions_json;
    if let Some(session) = state.workbench.session_mut(session_id) {
        session.pending_ask = None;
    }
    state.status = "Answer submitted".into();
}

fn choose_ask_option(state: &mut UiState, session_id: &str, question_index: usize, label: &str) {
    let submit = {
        let Some(session) = state.workbench.session_mut(session_id) else {
            return;
        };
        let Some(ask) = session.pending_ask.as_mut() else {
            return;
        };
        let Some(question) = ask.questions.get(question_index) else {
            return;
        };
        if question.multi {
            let selected = &mut ask.selected[question_index];
            if let Some(position) = selected.iter().position(|item| item == label) {
                selected.remove(position);
            } else {
                selected.push(label.to_string());
            }
            false
        } else {
            ask.selected[question_index] = vec![label.to_string()];
            if question_index + 1 < ask.questions.len() {
                ask.active = question_index + 1;
                false
            } else {
                true
            }
        }
    };
    if submit {
        submit_ask(state, session_id);
    } else {
        state.status = "Answer selected".into();
    }
}

fn mcp_input_key(session_id: &str, prompt_id: &str, field_key: &str) -> String {
    format!("{session_id}:{prompt_id}:{field_key}")
}

#[cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]
fn sync_mcp_inputs(state: &mut UiState, session_id: &str) {
    let Some(mcp) = state
        .workbench
        .session(session_id)
        .and_then(|session| session.pending_mcp.clone())
    else {
        let prefix = format!("{session_id}:");
        state.mcp_inputs.retain(|key, _| !key.starts_with(&prefix));
        return;
    };
    for field in &mcp.fields {
        if matches!(
            &field.kind,
            McpFieldKind::Text | McpFieldKind::Number | McpFieldKind::Integer
        ) {
            let key = mcp_input_key(session_id, &mcp.prompt_id, &field.key);
            state
                .mcp_inputs
                .entry(key)
                .or_insert_with(|| TextEdit::new(field.text.clone()));
        }
    }
}

fn mcp_input_mut<'a>(
    state: &'a mut UiState,
    session_id: &str,
    field_key: &str,
) -> &'a mut TextEdit {
    let prompt_id = state
        .workbench
        .session(session_id)
        .and_then(|session| session.pending_mcp.as_ref())
        .map(|mcp| mcp.prompt_id.clone())
        .unwrap_or_default();
    let key = mcp_input_key(session_id, &prompt_id, field_key);
    state.mcp_inputs.entry(key).or_default()
}

fn toggle_mcp_boolean(state: &mut UiState, session_id: &str, field_index: usize) {
    let changed = state
        .workbench
        .session_mut(session_id)
        .and_then(|session| session.pending_mcp.as_mut())
        .and_then(|mcp| mcp.fields.get_mut(field_index))
        .map(|field| {
            field.checked = !field.checked;
        })
        .is_some();
    if changed {
        state.mcp_error.clear();
        state.status = "MCP form updated".into();
    }
}

fn choose_mcp_enum(state: &mut UiState, session_id: &str, field_index: usize, value: &str) {
    let changed = state
        .workbench
        .session_mut(session_id)
        .and_then(|session| session.pending_mcp.as_mut())
        .and_then(|mcp| mcp.fields.get_mut(field_index))
        .map(|field| {
            field.text = value.to_string();
        })
        .is_some();
    if changed {
        state.mcp_error.clear();
        state.status = "MCP form updated".into();
    }
}

fn toggle_mcp_multi(state: &mut UiState, session_id: &str, field_index: usize, value: &str) {
    let changed = state
        .workbench
        .session_mut(session_id)
        .and_then(|session| session.pending_mcp.as_mut())
        .and_then(|mcp| mcp.fields.get_mut(field_index))
        .map(|field| {
            if let Some(position) = field.selected.iter().position(|item| item == value) {
                field.selected.remove(position);
            } else {
                field.selected.push(value.to_string());
            }
        })
        .is_some();
    if changed {
        state.mcp_error.clear();
        state.status = "MCP form updated".into();
    }
}

#[cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]
fn mcp_with_inputs(
    state: &UiState,
    session_id: &str,
    mcp: &McpInteractionView,
) -> McpInteractionView {
    let mut merged = mcp.clone();
    for field in &mut merged.fields {
        if matches!(
            &field.kind,
            McpFieldKind::Text | McpFieldKind::Number | McpFieldKind::Integer
        ) {
            let key = mcp_input_key(session_id, &merged.prompt_id, &field.key);
            if let Some(edit) = state.mcp_inputs.get(&key) {
                field.text = edit.text.clone();
            }
        }
    }
    merged
}

fn submit_mcp(state: &mut UiState, session_id: &str, action: &str) {
    let Some(pending) = state
        .workbench
        .session(session_id)
        .and_then(|session| session.pending_mcp.clone())
    else {
        return;
    };
    let mcp = mcp_with_inputs(state, session_id, &pending);
    let prompt_id = mcp.prompt_id.clone();
    let content = if action == "accept" {
        match mcp.answer_content() {
            Ok(content) => content,
            Err(error) => {
                state.mcp_error = error.clone();
                state.status = error;
                return;
            }
        }
    } else {
        serde_json::Value::Null
    };
    let content_json = serde_json::to_string(&content).unwrap_or_else(|_| "null".to_string());
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        if state.active_tab_id.trim().is_empty()
            || !web_bridge::resolve_mcp(
                &mcp.prompt_id,
                &mcp.turn_id,
                &mcp.runtime_epoch,
                &mcp.kind,
                action,
                &content_json,
            )
        {
            state.status = "MCP response not sent: Web service target unavailable".into();
            return;
        }
    }
    let _ = &content_json;
    state.mcp_error.clear();
    let prefix = format!("{session_id}:{prompt_id}:");
    state.mcp_inputs.retain(|key, _| !key.starts_with(&prefix));
    if let Some(session) = state.workbench.session_mut(session_id) {
        session.pending_mcp = None;
    }
    let label = match action {
        "accept" => "accepted",
        "decline" => "declined",
        _ => "cancelled",
    };
    state.status = format!("MCP interaction {label}");
}

fn mcp_url_host(url: &str) -> String {
    let trimmed = url.trim();
    let rest = trimmed
        .split_once("://")
        .map(|(_, rest)| rest)
        .unwrap_or(trimmed);
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    let host = authority.rsplit('@').next().unwrap_or(authority);
    host.split(':').next().unwrap_or(host).to_string()
}

fn advance_ask(state: &mut UiState, session_id: &str) {
    let next = {
        let Some(session) = state.workbench.session_mut(session_id) else {
            return;
        };
        let Some(ask) = session.pending_ask.as_mut() else {
            return;
        };
        if ask.questions.is_empty() {
            return;
        }
        let index = ask.active.min(ask.questions.len() - 1);
        if ask.questions[index].multi && index + 1 < ask.questions.len() {
            if ask.selected.get(index).is_none_or(|selected| selected.is_empty()) {
                state.status = "Select at least one option".into();
                return;
            }
            ask.active = index + 1;
            None
        } else {
            Some(())
        }
    };
    if next.is_some() {
        submit_ask(state, session_id);
    } else {
        state.status = "Answer selected".into();
    }
}

fn invoke_card_action(state: &mut UiState, plugin_id: &str, action_id: &str) {
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let name = format!("/{plugin_id}:{action_id}");
        let request_id = if state.active_tab_id.trim().is_empty() {
            0
        } else {
            web_bridge::invoke_extension_action(&state.active_tab_id, &name, "{}")
        };
        if request_id == 0 {
            state.status = "Card action not sent: Web service target unavailable".into();
            return;
        }
        state.panel_action_request_id = request_id;
        state.panel_action_name = name;
        state.status = format!("Sending card action {action_id}");
        return;
    }
    let _ = plugin_id;
    state.status = format!("Card action {action_id} requested");
}

fn approve(state: &mut UiState, decision: Decision, tx: &mut Tx) {
    let Some(session) = state.workbench.active_session().map(str::to_string) else {
        return;
    };
    let Some(approval) = state
        .workbench
        .session(&session)
        .and_then(|s| s.pending_approval.clone())
    else {
        return;
    };
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let allow = decision != Decision::Deny;
        let session_wide = decision == Decision::AllowSession;
        if state.active_tab_id.trim().is_empty()
            || !web_bridge::resolve_prompt(
                &approval.prompt_id,
                &approval.turn_id,
                &approval.runtime_epoch,
                &approval.kind,
                allow,
                session_wide,
            )
        {
            state.status = "Approval not sent: Web service target unavailable".into();
            return;
        }
    }
    if let Some(recorded) = state.workbench.decide_approval(&session, &approval.id, decision) {
        state.decision = Some(recorded);
        state.status = match recorded {
            Decision::AllowOnce => "Approval queued: allow once".into(),
            Decision::AllowSession => "Approval queued: allow session".into(),
            Decision::Deny => "Approval queued: deny".into(),
        };
        tx.scroll_to_bottom("messages");
    }
}

#[cfg(target_arch = "wasm32")]
pub(crate) fn request_workspace_changes(state: &mut UiState) {
    let request_id = web_bridge::workspace_changes();
    if request_id == 0 {
        state.status = "Workspace changes not requested: Web service target unavailable".into();
        return;
    }
    state.workspace_changes_request_id = request_id;
    state.change_detail_request_id = 0;
    state.change_detail_path.clear();
    state.status = "Loading workspace changes".into();
}

#[cfg(target_arch = "wasm32")]
pub(crate) fn request_change_detail(state: &mut UiState, path: &str) {
    let request_id = web_bridge::workspace_change_detail(path);
    if request_id == 0 {
        state.status = "Change detail not requested: Web service target unavailable".into();
        return;
    }
    state.change_detail_request_id = request_id;
    state.change_detail_path = path.to_string();
    state.status = format!("Loading diff for {path}");
}

#[cfg(target_arch = "wasm32")]
fn request_terminal_workspace(state: &mut UiState) {
    let request_id = web_bridge::terminal_workspace();
    if request_id == 0 {
        state.status = "Terminal workspace not requested: Web service target unavailable".into();
        return;
    }
    state.terminal_workspace_request_id = request_id;
    state.status = "Loading terminal workspace".into();
}

#[cfg(target_arch = "wasm32")]
fn request_create_terminal(state: &mut UiState) {
    let shell_id = state
        .terminal
        .shell_ids
        .first()
        .cloned()
        .unwrap_or_else(|| "default".to_string());
    let request_id = web_bridge::create_terminal(&shell_id);
    if request_id == 0 {
        state.status = "Terminal session not created: Web service target unavailable".into();
        return;
    }
    state.terminal_create_request_id = request_id;
    state.status = "Creating terminal session".into();
}

#[cfg(target_arch = "wasm32")]
pub(crate) fn request_terminal_output(state: &mut UiState) {
    let Some(session_id) = state
        .terminal
        .tabs
        .get(state.terminal.active)
        .filter(|tab| tab.service_session && !tab.id.is_empty())
        .map(|tab| tab.id.clone())
    else {
        state.status = "No service terminal session selected".into();
        return;
    };
    let request_id = web_bridge::terminal_output(&session_id);
    if request_id == 0 {
        state.status = "Terminal output not requested: Web service target unavailable".into();
        return;
    }
    state.terminal_output_request_id = request_id;
    state.status = "Refreshing terminal output".into();
}

#[cfg(target_arch = "wasm32")]
fn request_close_terminal(state: &mut UiState) {
    let Some(session_id) = state
        .terminal
        .tabs
        .get(state.terminal.active)
        .filter(|tab| tab.service_session && !tab.id.is_empty())
        .map(|tab| tab.id.clone())
    else {
        state.status = "No service terminal session selected".into();
        return;
    };
    let request_id = web_bridge::close_terminal(&session_id);
    if request_id == 0 {
        state.status = "Terminal session not closed: Web service target unavailable".into();
        return;
    }
    state.terminal_close_request_id = request_id;
    state.terminal_closing_session_id = session_id;
    state.status = "Closing terminal session".into();
}

#[cfg(target_arch = "wasm32")]
fn request_settings(state: &mut UiState) {
    let request_id = web_bridge::settings();
    if request_id == 0 {
        state.status = "Settings not requested: Web service target unavailable".into();
        return;
    }
    state.settings_request_id = request_id;
    state.status = "Loading settings".into();
}

#[cfg(target_arch = "wasm32")]
fn request_plugins(state: &mut UiState) {
    let request_id = web_bridge::plugins();
    if request_id == 0 {
        state.status = "Plugins not requested: Web service target unavailable".into();
        return;
    }
    state.plugins_request_id = request_id;
    let modules_id = web_bridge::modules();
    if modules_id != 0 {
        state.modules_request_id = modules_id;
    }
    let actions_id = web_bridge::extension_actions(&state.active_tab_id);
    if actions_id != 0 {
        state.extension_actions_request_id = actions_id;
    }
    let servers_id = web_bridge::mcp_servers();
    if servers_id != 0 {
        state.mcp_servers_request_id = servers_id;
    }
    state.status = "Loading plugins".into();
}

fn remove_plugin_ui(state: &mut UiState, id: &str) {
    if state.plugin_remove_confirm != id {
        state.plugin_remove_confirm = id.to_string();
        state.status = format!("Confirm remove plugin {id}");
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::remove_plugin(id);
        if request_id == 0 {
            state.status = "Plugin removal not sent: Web service target unavailable".into();
            return;
        }
        state.plugin_remove_request_id = request_id;
        state.plugin_remove_name = id.to_string();
        state.plugins.pending_action = Some(format!("plugin-remove:{id}"));
        state.status = format!("Removing plugin {id}");
        return;
    }
    state.plugins.items.retain(|item| item.id != id);
    state.plugin_remove_confirm.clear();
    state.plugins.pending_action = Some(format!("plugin-remove:{id}"));
    state.status = format!("Plugin {id} remove requested");
}

fn discover_official_plugins(state: &mut UiState) {
    let source = state.plugins.official_source.text.trim().to_string();
    if source.is_empty() {
        state.plugins.official_status = "Enter an official plugin repository source first".into();
        state.status = state.plugins.official_status.clone();
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::discover_official_plugins(&source);
        if request_id == 0 {
            state.plugins.official_status =
                "Official plugin discovery not sent: Web service target unavailable".into();
            state.status = state.plugins.official_status.clone();
            return;
        }
        state.official_discover_request_id = request_id;
        state.plugins.official_plan_id.clear();
        state.plugins.official_plan_summary.clear();
        state.plugins.official_status = "Discovering official plugins".into();
        state.status = state.plugins.official_status.clone();
        return;
    }
    state.plugins.official_discovered = true;
    state.plugins.official_status = "Official plugin discovery requested".into();
    state.status = state.plugins.official_status.clone();
}

fn plan_official_plugin(state: &mut UiState, id: &str, version: &str) {
    let source = state.plugins.official_source.text.trim().to_string();
    if source.is_empty() {
        state.plugins.official_status = "Enter an official plugin repository source first".into();
        state.status = state.plugins.official_status.clone();
        return;
    }
    state.plugins.official_selected_id = id.to_string();
    state.plugins.official_selected_version.clear();
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::plan_official_plugin(&source, id, "");
        if request_id == 0 {
            state.plugins.official_status =
                "Official plugin plan not sent: Web service target unavailable".into();
            state.status = state.plugins.official_status.clone();
            return;
        }
        state.official_plan_request_id = request_id;
        state.plugins.official_plan_id.clear();
        state.plugins.official_plan_summary.clear();
        state.plugins.official_status = "Planning official plugin".into();
        state.status = state.plugins.official_status.clone();
        return;
    }
    state.plugins.official_plan_id = "local-official-plan".into();
    state.plugins.official_plan_summary = format!("Official plan requested for {id} {version}");
    state.plugins.official_status = "Official plugin plan requested".into();
    state.status = state.plugins.official_status.clone();
}

fn install_official_plugin(state: &mut UiState) {
    let source = state.plugins.official_source.text.trim().to_string();
    let id = state.plugins.official_selected_id.trim().to_string();
    let version = state.plugins.official_selected_version.trim().to_string();
    let plan_id = state.plugins.official_plan_id.trim().to_string();
    if source.is_empty() || id.is_empty() || plan_id.is_empty() {
        state.plugins.official_status = "Preview an official plugin plan before installing".into();
        state.status = state.plugins.official_status.clone();
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::install_official_plugin(&source, &id, &plan_id, &version);
        if request_id == 0 {
            state.plugins.official_status =
                "Official plugin install not sent: Web service target unavailable".into();
            state.status = state.plugins.official_status.clone();
            return;
        }
        state.official_install_request_id = request_id;
        state.plugins.official_status = "Installing official plugin".into();
        state.status = state.plugins.official_status.clone();
        return;
    }
    state.plugins.official_status = "Official plugin install requested".into();
    state.status = state.plugins.official_status.clone();
}

fn preview_plugin_install(state: &mut UiState) {
    let source = state.plugins.install_source.text.trim().to_string();
    if source.is_empty() {
        state.plugins.install_status = "Enter a plugin source path or URL first".into();
        state.status = state.plugins.install_status.clone();
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::plan_plugin_install(&source);
        if request_id == 0 {
            state.plugins.install_status =
                "Plugin install not previewed: Web service target unavailable".into();
            state.status = state.plugins.install_status.clone();
            return;
        }
        state.plugin_install_plan_request_id = request_id;
        state.plugins.install_plan_id.clear();
        state.plugins.install_summary.clear();
        state.plugins.install_status = "Previewing plugin install plan".into();
        state.status = state.plugins.install_status.clone();
        return;
    }
    state.plugins.install_plan_id = "local-plan".into();
    state.plugins.install_summary = format!("Preview requested for {source}");
    state.plugins.install_status = "Plugin install preview requested".into();
    state.status = state.plugins.install_status.clone();
}

fn apply_plugin_install(state: &mut UiState) {
    let source = state.plugins.install_source.text.trim().to_string();
    let plan_id = state.plugins.install_plan_id.trim().to_string();
    if source.is_empty() || plan_id.is_empty() {
        state.plugins.install_status = "Preview a plugin install plan before installing".into();
        state.status = state.plugins.install_status.clone();
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::install_plugin(&source, &plan_id);
        if request_id == 0 {
            state.plugins.install_status =
                "Plugin install not sent: Web service target unavailable".into();
            state.status = state.plugins.install_status.clone();
            return;
        }
        state.plugin_install_apply_request_id = request_id;
        state.plugins.install_status = "Installing plugin".into();
        state.status = state.plugins.install_status.clone();
        return;
    }
    state.plugins.install_status = "Plugin install requested".into();
    state.status = state.plugins.install_status.clone();
}

fn run_extension_action(state: &mut UiState, slash: &str) {
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::invoke_extension_action(&state.active_tab_id, slash, "{}");
        if request_id == 0 {
            state.status = "Extension action not sent: Web service target unavailable".into();
            return;
        }
        state.panel_action_request_id = request_id;
        state.panel_action_name = slash.to_string();
        state.status = format!("Sending extension action {slash}");
        return;
    }
    state.panel_assignment = Some(slash.to_string());
    state.status = format!("Extension action {slash} requested");
}

fn toggle_plugin(state: &mut UiState, id: &str) {
    let Some(target) = state.plugins.items.iter().find(|item| item.id == id) else {
        return;
    };
    let next = !target.enabled;
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::set_plugin_enabled(id, next);
        if request_id == 0 {
            state.status = "Plugin setting not sent: Web service target unavailable".into();
            return;
        }
        state.plugin_toggle_request_id = request_id;
        state.plugin_toggle_name = id.to_string();
        state.plugins.pending_action = Some(format!("toggle:{id}:{next}"));
        state.status = format!("Saving plugin {id}");
        return;
    }
    if let Some(target) = state.plugins.items.iter_mut().find(|item| item.id == id) {
        target.enabled = next;
    }
    state.plugins.pending_action = Some(format!("toggle:{id}:{next}"));
    state.status = format!(
        "Plugin {id} {}",
        if next {
            "enable requested"
        } else {
            "disable requested"
        }
    );
}

fn toggle_mcp_server(state: &mut UiState, name: &str) {
    let Some(target) = state.plugins.servers.iter().find(|server| server.name == name) else {
        return;
    };
    let next = !target.enabled;
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::set_mcp_server_enabled(name, next);
        if request_id == 0 {
            state.status = "MCP server setting not sent: Web service target unavailable".into();
            return;
        }
        state.mcp_toggle_request_id = request_id;
        state.mcp_toggle_name = name.to_string();
        state.mcp_toggle_enabled = next;
        state.plugins.pending_action = Some(format!("mcp-toggle:{name}:{next}"));
        state.status = format!("Saving MCP server {name}");
        return;
    }
    if let Some(target) = state
        .plugins
        .servers
        .iter_mut()
        .find(|server| server.name == name)
    {
        target.enabled = next;
    }
    state.plugins.pending_action = Some(format!("mcp-toggle:{name}:{next}"));
    state.status = format!(
        "MCP server {name} {}",
        if next { "enabled" } else { "disabled" }
    );
}

fn reconnect_mcp_server(state: &mut UiState, name: &str) {
    if !state.plugins.servers.iter().any(|server| server.name == name) {
        return;
    }
    state.mcp_remove_confirm.clear();
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::reconnect_mcp_server(name);
        if request_id == 0 {
            state.status = "MCP reconnect not sent: Web service target unavailable".into();
            return;
        }
        state.mcp_reconnect_request_id = request_id;
        state.mcp_reconnect_name = name.to_string();
        state.plugins.pending_action = Some(format!("mcp-reconnect:{name}"));
        state.status = format!("Reconnecting MCP server {name}");
        return;
    }
    state.plugins.pending_action = Some(format!("mcp-reconnect:{name}"));
    state.status = format!("MCP server {name} reconnect requested");
}

fn cancel_mcp_remove(state: &mut UiState) {
    state.mcp_remove_confirm.clear();
    state.status = "MCP server removal cancelled".into();
}

fn remove_mcp_server(state: &mut UiState, name: &str) {
    if !state.plugins.servers.iter().any(|server| server.name == name) {
        return;
    }
    if state.mcp_remove_confirm != name {
        state.mcp_remove_confirm = name.to_string();
        state.status = format!("Confirm remove MCP server {name}");
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::remove_mcp_server(name);
        if request_id == 0 {
            state.status = "MCP removal not sent: Web service target unavailable".into();
            return;
        }
        state.mcp_remove_request_id = request_id;
        state.mcp_remove_name = name.to_string();
        state.plugins.pending_action = Some(format!("mcp-remove:{name}"));
        state.status = format!("Removing MCP server {name}");
        return;
    }
    state.plugins.servers.retain(|server| server.name != name);
    state.mcp_remove_confirm.clear();
    state.plugins.pending_action = Some(format!("mcp-remove:{name}"));
    state.status = format!("MCP server {name} remove requested");
}

fn toggle_mcp_server_tools(state: &mut UiState, name: &str) {
    if state.mcp_tools_open == name {
        state.mcp_tools_open.clear();
        state.status = format!("Hid tools for MCP server {name}");
    } else {
        state.mcp_tools_open = name.to_string();
        state.status = format!("Showing tools for MCP server {name}");
    }
}

fn clear_mcp_form(state: &mut UiState) {
    state.mcp_edit_name.clear();
    state.mcp_add_name.clear();
    state.mcp_add_transport.clear();
    state.mcp_add_command.clear();
    state.mcp_add_args.clear();
    state.mcp_add_url.clear();
    state.mcp_add_env.clear();
    state.mcp_add_headers.clear();
}

fn toggle_mcp_add_form(state: &mut UiState) {
    if state.mcp_add_open {
        state.mcp_add_open = false;
        clear_mcp_form(state);
        state.status = "Add MCP server form closed".into();
    } else {
        state.mcp_add_open = true;
        state.mcp_edit_name.clear();
        state.status = "Add MCP server form opened".into();
    }
}

fn cancel_mcp_add_form(state: &mut UiState) {
    state.mcp_add_open = false;
    clear_mcp_form(state);
    state.status = "Add MCP server cancelled".into();
}

fn edit_mcp_server(state: &mut UiState, name: &str) {
    let Some((name, transport, command, args, url)) = state
        .plugins
        .servers
        .iter()
        .find(|server| server.name == name)
        .map(|server| {
            (
                server.name.clone(),
                server.transport.clone(),
                server.command.clone(),
                server.args.clone(),
                server.url.clone(),
            )
        })
    else {
        return;
    };
    state.mcp_remove_confirm.clear();
    state.mcp_edit_name = name.clone();
    state.mcp_add_open = true;
    state.mcp_add_name = TextEdit::new(name.clone());
    state.mcp_add_transport = TextEdit::new(transport);
    state.mcp_add_command = TextEdit::new(command);
    let args_text = if args.is_empty() {
        String::new()
    } else {
        serde_json::to_string(&args).unwrap_or_default()
    };
    state.mcp_add_args = TextEdit::new(args_text);
    state.mcp_add_url = TextEdit::new(url);
    state.mcp_add_env.clear();
    state.mcp_add_headers.clear();
    state.status = format!("Editing MCP server {name}");
}

fn parse_mcp_add_args(raw: &str) -> Vec<String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Vec::new();
    }
    if let Ok(serde_json::Value::Array(items)) =
        serde_json::from_str::<serde_json::Value>(trimmed)
    {
        return items
            .into_iter()
            .filter_map(|value| value.as_str().map(str::to_string))
            .collect();
    }
    trimmed.split_whitespace().map(str::to_string).collect()
}

fn parse_mcp_object_map(
    raw: &str,
) -> Result<Option<std::collections::BTreeMap<String, String>>, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Ok(None);
    }
    let value: serde_json::Value =
        serde_json::from_str(trimmed).map_err(|err| format!("is invalid JSON: {err}"))?;
    let Some(object) = value.as_object() else {
        return Err("must be a JSON object of string values".into());
    };
    let mut out = std::collections::BTreeMap::new();
    for (key, value) in object {
        if key.trim().is_empty() {
            return Err("must not contain an empty key".into());
        }
        let Some(text) = value.as_str() else {
            return Err(format!("value for {key} must be a string"));
        };
        out.insert(key.clone(), text.to_string());
    }
    Ok(Some(out))
}

fn add_mcp_server(state: &mut UiState) {
    let editing = state.mcp_edit_name.trim().to_string();
    let name = state.mcp_add_name.text.trim().to_string();
    if name.is_empty() {
        state.status = "MCP server name is required".into();
        return;
    }
    if !editing.is_empty() && name != editing {
        state.status = "Renaming MCP servers is not supported; remove and add a new server".into();
        return;
    }
    let transport_raw = state.mcp_add_transport.text.trim().to_lowercase();
    let transport = if transport_raw.is_empty() {
        "stdio".to_string()
    } else {
        transport_raw
    };
    if !matches!(transport.as_str(), "stdio" | "http" | "sse") {
        state.status = format!("Unsupported MCP transport: {transport}");
        return;
    }
    let command = state.mcp_add_command.text.trim().to_string();
    let url = state.mcp_add_url.text.trim().to_string();
    if transport == "stdio" && command.is_empty() {
        state.status = "MCP server command is required".into();
        return;
    }
    if transport != "stdio" && url.is_empty() {
        state.status = "MCP server URL is required".into();
        return;
    }
    if editing.is_empty()
        && state.plugins.servers.iter().any(|server| server.name == name)
    {
        state.status = format!("MCP server {name} is already configured");
        return;
    }
    let args = parse_mcp_add_args(&state.mcp_add_args.text);
    let env = match parse_mcp_object_map(&state.mcp_add_env.text) {
        Ok(value) => value,
        Err(error) => {
            state.status = format!("MCP server env {error}");
            return;
        }
    };
    let headers = match parse_mcp_object_map(&state.mcp_add_headers.text) {
        Ok(value) => value,
        Err(error) => {
            state.status = format!("MCP server headers {error}");
            return;
        }
    };
    state.mcp_remove_confirm.clear();
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let args_json = serde_json::to_string(&args).unwrap_or_else(|_| "[]".into());
        let env_json = env
            .as_ref()
            .and_then(|value| serde_json::to_string(value).ok())
            .unwrap_or_default();
        let headers_json = headers
            .as_ref()
            .and_then(|value| serde_json::to_string(value).ok())
            .unwrap_or_default();
        let request_id = if editing.is_empty() {
            web_bridge::install_mcp_server(
                &name,
                &transport,
                &command,
                &args_json,
                &url,
                &env_json,
                &headers_json,
            )
        } else {
            web_bridge::update_mcp_server(
                &editing,
                &transport,
                &command,
                &args_json,
                &url,
                &env_json,
                &headers_json,
            )
        };
        if request_id == 0 {
            state.status = if editing.is_empty() {
                "MCP server add not sent: Web service target unavailable".into()
            } else {
                "MCP server update not sent: Web service target unavailable".into()
            };
            return;
        }
        if editing.is_empty() {
            state.mcp_add_request_id = request_id;
            state.mcp_add_pending_name = name.clone();
            state.plugins.pending_action = Some(format!("mcp-add:{name}"));
            state.status = format!("Adding MCP server {name}");
        } else {
            state.mcp_update_request_id = request_id;
            state.mcp_update_name = editing.clone();
            state.plugins.pending_action = Some(format!("mcp-update:{editing}"));
            state.status = format!("Updating MCP server {editing}");
        }
        return;
    }
    if !editing.is_empty() {
        if let Some(server) = state
            .plugins
            .servers
            .iter_mut()
            .find(|server| server.name == editing)
        {
            server.transport = transport;
            server.status = "connected".into();
            server.enabled = true;
            server.error.clear();
            server.command = command;
            server.args = args;
            server.url = url;
            if let Some(values) = &env {
                server.env_keys = values.keys().cloned().collect();
            }
            if let Some(values) = &headers {
                server.header_keys = values.keys().cloned().collect();
            }
        }
        state.mcp_add_open = false;
        clear_mcp_form(state);
        state.plugins.pending_action = Some(format!("mcp-update:{editing}"));
        state.status = format!("MCP server {editing} update requested");
        return;
    }
    state.plugins.servers.push(McpServerItem {
        name: name.clone(),
        transport,
        status: "connected".into(),
        enabled: true,
        tools: 0,
        error: String::new(),
        configured: true,
        command,
        args,
        url,
        auth_status: String::new(),
        auth_url: String::new(),
        auth_configured: false,
        env_keys: env.map(|values| values.keys().cloned().collect()).unwrap_or_default(),
        header_keys: headers
            .map(|values| values.keys().cloned().collect())
            .unwrap_or_default(),
        tool_list: Vec::new(),
    });
    state.mcp_add_open = false;
    clear_mcp_form(state);
    state.plugins.pending_action = Some(format!("mcp-add:{name}"));
    state.status = format!("MCP server {name} add requested");
}

fn toggle_mcp_marketplace(state: &mut UiState) {
    state.plugins.marketplace_open = !state.plugins.marketplace_open;
    state.status = if state.plugins.marketplace_open {
        "MCP marketplace opened".into()
    } else {
        "MCP marketplace closed".into()
    };
}

fn search_mcp_marketplace(state: &mut UiState) {
    let query = state.plugins.marketplace_query.text.trim().to_string();
    state.plugins.marketplace_warning.clear();
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::mcp_marketplace(&query);
        if request_id == 0 {
            state.status = "MCP marketplace search not sent: Web service target unavailable".into();
            return;
        }
        state.marketplace_request_id = request_id;
        state.plugins.pending_action = Some(format!("mcp-marketplace:{query}"));
        state.status = "Searching MCP marketplace".into();
        return;
    }
    state.plugins.pending_action = Some(format!("mcp-marketplace:{query}"));
    state.status = "MCP marketplace search requires the connected service".into();
}

fn install_mcp_marketplace_server(state: &mut UiState, name: &str) {
    let Some((local_name, transport, command, args, url, installable, reason)) = state
        .plugins
        .marketplace
        .iter()
        .find(|entry| entry.name == name)
        .map(|entry| {
            let local = if entry.suggested_name.trim().is_empty() {
                entry.name.clone()
            } else {
                entry.suggested_name.clone()
            };
            (
                local,
                entry.transport.clone(),
                entry.command.clone(),
                entry.args.clone(),
                entry.url.clone(),
                entry.installable,
                entry.unavailable_reason.clone(),
            )
        })
    else {
        return;
    };
    if !installable {
        state.status = format!(
            "MCP server {local_name} cannot be installed: {}",
            if reason.trim().is_empty() {
                "registry entry is unavailable"
            } else {
                reason.trim()
            }
        );
        return;
    }
    if state
        .plugins
        .servers
        .iter()
        .any(|server| server.name == local_name)
    {
        state.status = format!("MCP server {local_name} is already configured");
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let _ = (&transport, &command, &args, &url);
        let request_id = web_bridge::mcp_marketplace_resolve(name);
        if request_id == 0 {
            state.status =
                "MCP marketplace resolve not sent: Web service target unavailable".into();
            return;
        }
        state.marketplace_resolve_request_id = request_id;
        state.marketplace_resolve_name = name.to_string();
        state.plugins.pending_action = Some(format!("mcp-marketplace-resolve:{name}"));
        state.status = format!("Resolving MCP marketplace server {local_name}");
        return;
    }
    state.plugins.servers.push(McpServerItem {
        name: local_name.clone(),
        transport,
        status: "connected".into(),
        enabled: true,
        tools: 0,
        error: String::new(),
        configured: true,
        command,
        args,
        url,
        auth_status: String::new(),
        auth_url: String::new(),
        auth_configured: false,
        env_keys: Vec::new(),
        header_keys: Vec::new(),
        tool_list: Vec::new(),
    });
    state.plugins.marketplace_open = false;
    state.plugins.marketplace.clear();
    state.plugins.marketplace_warning.clear();
    state.plugins.pending_action = Some(format!("mcp-add:{local_name}"));
    state.status = format!("MCP server {local_name} add requested");
}

fn mcp_can_clear_auth(server: &McpServerItem) -> bool {
    if !server.configured {
        return false;
    }
    if server.auth_configured
        || !server.auth_status.trim().is_empty()
    {
        return true;
    }
    matches!(
        server.transport.trim().to_lowercase().as_str(),
        "http" | "streamable-http" | "streamable_http"
    )
}

fn authenticate_mcp_server(state: &mut UiState, name: &str) {
    if !state.plugins.servers.iter().any(|server| server.name == name) {
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::authenticate_mcp_server(name);
        if request_id == 0 {
            state.status = "MCP authentication not sent: Web service target unavailable".into();
            return;
        }
        state.mcp_auth_request_id = request_id;
        state.mcp_auth_name = name.to_string();
        state.plugins.pending_action = Some(format!("mcp-auth:{name}"));
        state.status = format!("Authenticating MCP server {name}");
        return;
    }
    if let Some(server) = state.plugins.servers.iter_mut().find(|server| server.name == name) {
        server.auth_status.clear();
        server.auth_url.clear();
    }
    state.plugins.pending_action = Some(format!("mcp-auth:{name}"));
    state.status = format!("MCP server {name} authentication requested");
}

fn clear_mcp_server_auth(state: &mut UiState, name: &str) {
    if !state.plugins.servers.iter().any(|server| server.name == name) {
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::clear_mcp_server_auth(name);
        if request_id == 0 {
            state.status = "MCP auth clear not sent: Web service target unavailable".into();
            return;
        }
        state.mcp_clear_auth_request_id = request_id;
        state.mcp_clear_auth_name = name.to_string();
        state.plugins.pending_action = Some(format!("mcp-clear-auth:{name}"));
        state.status = format!("Clearing MCP server {name} authentication");
        return;
    }
    if let Some(server) = state.plugins.servers.iter_mut().find(|server| server.name == name) {
        server.auth_configured = false;
        server.auth_status.clear();
        server.auth_url.clear();
    }
    state.plugins.pending_action = Some(format!("mcp-clear-auth:{name}"));
    state.status = format!("MCP server {name} authentication cleared");
}

fn module_manageable(module: &ModuleItem) -> bool {
    module.installed && module.source.starts_with("plugincenter:")
}

fn toggle_module(state: &mut UiState, id: &str) {
    let Some(target) = state.plugins.modules.iter().find(|module| module.id == id) else {
        return;
    };
    if !module_manageable(target) {
        state.status = format!("Module {id} is read-only");
        return;
    }
    let next = !target.enabled;
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::set_plugin_enabled(id, next);
        if request_id == 0 {
            state.status = "Module setting not sent: Web service target unavailable".into();
            return;
        }
        state.module_toggle_request_id = request_id;
        state.module_toggle_name = id.to_string();
        state.module_toggle_enabled = next;
        state.plugins.pending_action = Some(format!("module-toggle:{id}:{next}"));
        state.status = format!("Saving module {id}");
        return;
    }
    if let Some(target) = state.plugins.modules.iter_mut().find(|module| module.id == id) {
        target.enabled = next;
    }
    state.module_remove_confirm.clear();
    state.plugins.pending_action = Some(format!("module-toggle:{id}:{next}"));
    state.status = format!(
        "Module {id} {} requested",
        if next { "enable" } else { "disable" }
    );
}

fn cancel_module_remove(state: &mut UiState) {
    state.module_remove_confirm.clear();
    state.status = "Module uninstall cancelled".into();
}

fn remove_module(state: &mut UiState, id: &str) {
    let Some(target) = state.plugins.modules.iter().find(|module| module.id == id) else {
        return;
    };
    if !module_manageable(target) {
        state.status = format!("Module {id} cannot be uninstalled");
        return;
    }
    if state.module_remove_confirm != id {
        state.module_remove_confirm = id.to_string();
        state.status = format!("Confirm uninstall module {id}");
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::remove_plugin(id);
        if request_id == 0 {
            state.status = "Module uninstall not sent: Web service target unavailable".into();
            return;
        }
        state.module_remove_request_id = request_id;
        state.module_remove_name = id.to_string();
        state.plugins.pending_action = Some(format!("module-remove:{id}"));
        state.status = format!("Removing module {id}");
        return;
    }
    state.plugins.modules.retain(|module| module.id != id);
    state.module_remove_confirm.clear();
    state.plugins.pending_action = Some(format!("module-remove:{id}"));
    state.status = format!("Module {id} remove requested");
}

#[cfg(target_arch = "wasm32")]
fn request_check_update(state: &mut UiState) {
    let channel = if state.updater.channel.trim().is_empty() {
        "stable"
    } else {
        state.updater.channel.trim()
    };
    let request_id = web_bridge::check_update(channel);
    if request_id == 0 {
        state.status = "Update check not sent: Web service target unavailable".into();
        return;
    }
    state.updater_request_id = request_id;
    state.updater.pending_action = Some("check".into());
    state.updater.status = "checking".into();
    state.status = "Update check requested".into();
}

fn check_update(state: &mut UiState) {
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        request_check_update(state);
        return;
    }
    state.updater.pending_action = Some("check".into());
    state.updater.status = "checking".into();
    state.status = "Update check requested".into();
}

#[cfg(target_arch = "wasm32")]
fn request_cycle_model(state: &mut UiState) {
    if state.settings.models.is_empty() {
        state.status = "No configured models available".into();
        return;
    }
    if state.settings.fingerprint.is_empty() {
        state.status = "Reload Settings before saving model configuration".into();
        return;
    }
    let index = state
        .settings
        .models
        .iter()
        .position(|model| model == &state.settings.model)
        .map(|index| (index + 1) % state.settings.models.len())
        .unwrap_or(0);
    let next = state.settings.models[index].clone();
    let request_id = web_bridge::apply_model_default(&next, &state.settings.fingerprint);
    if request_id == 0 {
        state.status = "Model setting not sent: Web service target unavailable".into();
        return;
    }
    state.settings_model_request_id = request_id;
    state.settings_pending_model = next;
    state.status = "Saving model setting".into();
}

#[cfg(target_arch = "wasm32")]
fn request_cycle_approval(state: &mut UiState) {
    let next = match state.settings.approval_mode.as_str() {
        "read-only" => "workspace-write",
        "workspace-write" => "danger-full-access",
        _ => "read-only",
    };
    let request_id = web_bridge::set_default_tool_approval_mode(next);
    if request_id == 0 {
        state.status = "Approval mode setting not sent: Web service target unavailable".into();
        return;
    }
    state.settings_approval_request_id = request_id;
    state.settings_pending_approval = next.to_string();
    state.status = "Saving approval mode setting".into();
}

#[cfg(target_arch = "wasm32")]
fn request_cycle_theme(state: &mut UiState) {
    let next = match state.settings.theme.as_str() {
        "auto" => "light",
        "light" => "dark",
        _ => "auto",
    };
    let request_id = web_bridge::set_desktop_appearance(next, &state.settings.theme_style);
    if request_id == 0 {
        state.status = "Theme setting not sent: Web service target unavailable".into();
        return;
    }
    state.settings_update_request_id = request_id;
    state.settings_pending_theme = next.to_string();
    state.status = "Saving theme setting".into();
}

fn load_older_history(state: &mut UiState, tx: &mut Tx) {
    if state.history_loading || !state.history_has_older {
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let Some(session) = state.workbench.active_session().map(str::to_string) else {
            return;
        };
        let cursor = state.history_start_turn.to_string();
        let request_id = web_bridge::load_older_history(&session, &cursor);
        if request_id == 0 {
            state.status = "Older history not requested: Web service target unavailable".into();
            return;
        }
        state.history_request_id = request_id;
        state.history_loading = true;
        state.status = "Loading older history".into();
        return;
    }
    state.status = "No older history".into();
    tx.scroll_to_bottom("messages");
}

fn stop_active(state: &mut UiState, tx: &mut Tx) {
    let Some(session) = state.workbench.active_session().map(str::to_string) else {
        return;
    };
    let running = state
        .workbench
        .session(&session)
        .is_some_and(|session| session.running);
    if !running {
        return;
    }
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let request_id = web_bridge::cancel_session();
        if request_id == 0 {
            state.status = "Stop not sent: Web service target unavailable".into();
            return;
        }
        state.cancel_request_id = request_id;
        state.status = "Stop requested".into();
        return;
    }
    state.workbench.stop_turn(&session, "Turn stopped");
    state.status = "Stopped".into();
    tx.scroll_to_bottom("messages");
}

fn header(state: &UiState, t: tok::Theme) -> El {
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
        .child(
            el().key("tray-toggle")
                .role("button")
                .label("Toggle tray")
                .focusable(true)
                .h(28.0)
                .px(8.0)
                .center()
                .radius(8.0)
                .fill(t.card)
                .child(
                    text(if state.tray.visible {
                        "Tray on"
                    } else {
                        "Tray off"
                    })
                    .font(type_::LABEL)
                    .color(t.text),
                )
                .on_press(|s: &mut UiState, _tx: &mut Tx| {
                    s.tray.visible = !s.tray.visible;
                    s.tray.last_action = Some(format!("tray:{}", s.tray.visible));
                    s.status = "Tray visibility toggled".into();
                }),
        )
}

fn nav_button(key: &str, label: &str, active: bool, surface: Surface, t: tok::Theme) -> El {
    el().key(key)
        .role("button")
        .label(label)
        .focusable(true)
        .h(32.0)
        .px(10.0)
        .center()
        .radius(8.0)
        .fill(if active { t.control_off } else { t.card })
        .child(text(label).font(type_::LABEL).color(t.text))
        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
            s.surface = surface;
            #[cfg(target_arch = "wasm32")]
            match surface {
                Surface::Diff => request_workspace_changes(s),
                Surface::Terminal => request_terminal_workspace(s),
                Surface::Settings => request_settings(s),
                Surface::Plugins => request_plugins(s),
                _ => {}
            }
        })
}

fn navigation(state: &UiState, t: tok::Theme) -> El {
    row()
        .key("nav")
        .w_full()
        .gap(8.0)
        .child(nav_button(
            "nav-chat",
            "Chat",
            state.surface == Surface::Chat,
            Surface::Chat,
            t,
        ))
        .child(nav_button(
            "nav-diff",
            "Diff",
            state.surface == Surface::Diff,
            Surface::Diff,
            t,
        ))
        .child(nav_button(
            "nav-terminal",
            "Terminal",
            state.surface == Surface::Terminal,
            Surface::Terminal,
            t,
        ))
        .child(nav_button(
            "nav-settings",
            "Settings",
            state.surface == Surface::Settings,
            Surface::Settings,
            t,
        ))
        .child(nav_button(
            "nav-plugins",
            "Plugins",
            state.surface == Surface::Plugins,
            Surface::Plugins,
            t,
        ))
        .child(nav_button(
            "nav-updater",
            "Updates",
            state.surface == Surface::Updater,
            Surface::Updater,
            t,
        ))
        .child(nav_button(
            "nav-notifications",
            &format!(
                "Inbox ({})",
                state.notifications.items.iter().filter(|n| !n.read).count()
            ),
            state.surface == Surface::Notifications,
            Surface::Notifications,
            t,
        ))
}

fn service_banner(state: &UiState, t: tok::Theme) -> El {
    let label = state.service.label();
    let mut content = col()
        .w_full()
        .grow(1.0)
        .gap(2.0)
        .child(
            text(label.clone())
                .key("service-connection-label")
                .font(type_::LABEL)
                .color(t.text),
        );
    if !state.workspace_summary.is_empty() {
        content = content.child(
            text(state.workspace_summary.clone())
                .key("workspace-summary")
                .font(type_::LABEL)
                .color(t.text_secondary),
        );
    }
    let mut banner = row()
        .key("service-connection")
        .role("status")
        .label(label)
        .w_full()
        .gap(8.0)
        .padding(10.0)
        .radius(8.0)
        .fill(t.card)
        .child(content);
    if state.service.failed() {
        banner = banner.child(
            el().key("service-reload")
                .role("button")
                .label("Reload")
                .focusable(true)
                .h(28.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Reload").font(type_::LABEL).color(t.text))
                .on_press(|state: &mut UiState, _tx: &mut Tx| {
                    state.status = "Reloading Web page".into();
                    #[cfg(target_arch = "wasm32")]
                    web_bridge::reload_page();
                }),
        );
    }
    banner
}

fn diff_view(state: &UiState, t: tok::Theme) -> El {
    let mut files = row().key("diff-files").w_full().gap(8.0);
    for (index, file) in state.diff.files.iter().enumerate() {
        let target = index;
        let label = file.path.clone();
        let active = state.diff.selected == index;
        files = files.child(
            el().key(format!("diff-file-{index}"))
                .role("button")
                .label(label.clone())
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(if active { t.control_off } else { t.card })
                .child(text(label).font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                    if target < s.diff.files.len() {
                        s.diff.selected = target;
                        #[cfg(target_arch = "wasm32")]
                        if !matches!(s.service, ServiceConnection::Local) {
                            let path = s.diff.files[target].path.clone();
                            request_change_detail(s, &path);
                        }
                    }
                }),
        );
    }
    let mut body = col()
        .key("diff-body")
        .w_full()
        .gap(4.0)
        .padding(12.0)
        .radius(10.0)
        .fill(t.card);
    if let Some(file) = state.diff.files.get(state.diff.selected) {
        body = body.child(
            text(format!("{} · {}", file.path, file.status))
                .font(type_::SECTION)
                .color(t.text),
        );
        for (index, line) in file.lines.iter().enumerate() {
            let color = match line.kind {
                DiffKind::Added => t.text,
                _ => t.text_secondary,
            };
            body = body.child(
                text(line.text.clone())
                    .key(format!("diff-line-{index}"))
                    .font(type_::BODY)
                    .color(color),
            );
        }
    } else {
        body = body.child(
            text("No workspace changes")
                .key("diff-empty")
                .font(type_::BODY)
                .color(t.text_secondary),
        );
    }
    col()
        .key("diff-surface")
        .w_full()
        .gap(8.0)
        .child(files)
        .child(body)
}

fn terminal_view(state: &UiState, t: tok::Theme) -> El {
    let terminal_status = if state.terminal.service_loaded {
        if state.terminal.available {
            if state.terminal.shells.is_empty() {
                "Terminal: available".to_string()
            } else {
                format!(
                    "Terminal: available · {}",
                    state.terminal.shells.join(", ")
                )
            }
        } else if state.terminal.reason.is_empty() {
            "Terminal: unavailable".to_string()
        } else {
            format!("Terminal: unavailable · {}", state.terminal.reason)
        }
    } else {
        "Terminal: local demo".to_string()
    };
    let mut tabs = row().key("terminal-tabs").w_full().gap(8.0);
    for (index, tab) in state.terminal.tabs.iter().enumerate() {
        let target = index;
        let label = tab.title.clone();
        let active = state.terminal.active == index;
        tabs = tabs.child(
            el().key(format!("terminal-tab-{index}"))
                .role("button")
                .label(label.clone())
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(if active { t.control_off } else { t.card })
                .child(text(label).font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                    if target < s.terminal.tabs.len() {
                        s.terminal.active = target;
                    }
                }),
        );
    }
    let mut lines = col()
        .key("terminal-lines")
        .w_full()
        .gap(2.0)
        .padding(12.0)
        .radius(10.0)
        .fill(t.card);
    if let Some(tab) = state.terminal.tabs.get(state.terminal.active) {
        lines = lines.child(
            text(format!(
                "{} {}",
                tab.title,
                if tab.running { "(running)" } else { "(idle)" }
            ))
            .font(type_::SECTION)
            .color(t.text),
        );
        for (index, line) in tab.lines.iter().enumerate() {
            lines = lines.child(
                text(line.clone())
                    .key(format!("terminal-line-{index}"))
                    .font(type_::BODY)
                    .color(t.text_secondary),
            );
        }
    }
    let clear = el()
        .key("terminal-clear")
        .role("button")
        .label("Clear terminal output")
        .focusable(true)
        .h(32.0)
        .px(10.0)
        .center()
        .radius(8.0)
        .fill(t.card)
        .child(text("Clear").font(type_::LABEL).color(t.text))
        .on_press(|s: &mut UiState, _tx: &mut Tx| {
            if let Some(tab) = s.terminal.tabs.get_mut(s.terminal.active) {
                tab.lines.clear();
            }
            s.terminal_output_buffer.clear();
            s.status = "Terminal output cleared".into();
        });
    let command_input = text_input(&state.terminal_command, type_::BODY)
        .key("terminal-command")
        .label("Terminal command")
        .placeholder("Run a shell command", t.text_secondary)
        .color(t.text)
        .grow(1.0)
        .h(44.0)
        .padding(10.0)
        .radius(10.0)
        .fill(t.card)
        .on_edit(|s: &mut UiState| &mut s.terminal_command)
        .on_submit(UiState::run_terminal_command);
    let run_button = el()
        .key("terminal-run")
        .role("button")
        .label("Run shell command")
        .disabled(state.terminal_command.text.trim().is_empty())
        .focusable(true)
        .h(44.0)
        .px(14.0)
        .center()
        .radius(10.0)
        .fill(t.card)
        .child(text("Run shell command").font(type_::LABEL).color(t.text))
        .on_press(|s: &mut UiState, tx: &mut Tx| s.run_terminal_command(tx));
    let new_terminal = el()
        .key("terminal-new")
        .role("button")
        .label("New terminal")
        .focusable(true)
        .h(32.0)
        .px(10.0)
        .center()
        .radius(8.0)
        .fill(t.card)
        .child(text("New terminal").font(type_::LABEL).color(t.text))
        .on_press(|s: &mut UiState, _tx: &mut Tx| {
            #[cfg(target_arch = "wasm32")]
            if !matches!(s.service, ServiceConnection::Local) {
                request_create_terminal(s);
                return;
            }
            s.status = "Terminal sessions require the connected service".into();
        });
    let refresh_terminal = el()
        .key("terminal-refresh")
        .role("button")
        .label("Refresh terminal output")
        .focusable(true)
        .h(32.0)
        .px(10.0)
        .center()
        .radius(8.0)
        .fill(t.card)
        .child(text("Refresh terminal output").font(type_::LABEL).color(t.text))
        .on_press(|s: &mut UiState, _tx: &mut Tx| {
            #[cfg(target_arch = "wasm32")]
            if !matches!(s.service, ServiceConnection::Local) {
                request_terminal_output(s);
                return;
            }
            s.status = "Terminal sessions require the connected service".into();
        });
    let close_terminal = el()
        .key("terminal-close")
        .role("button")
        .label("Close terminal")
        .focusable(true)
        .h(32.0)
        .px(10.0)
        .center()
        .radius(8.0)
        .fill(t.card)
        .child(text("Close terminal").font(type_::LABEL).color(t.text))
        .on_press(|s: &mut UiState, _tx: &mut Tx| {
            #[cfg(target_arch = "wasm32")]
            if !matches!(s.service, ServiceConnection::Local) {
                request_close_terminal(s);
                return;
            }
            s.status = "Terminal sessions require the connected service".into();
        });
    col()
        .key("terminal-surface")
        .w_full()
        .gap(8.0)
        .child(
            text(terminal_status)
                .key("terminal-status")
                .font(type_::BODY)
                .color(t.text),
        )
        .child(tabs)
        .child(lines)
        .child(
            row()
                .w_full()
                .gap(8.0)
                .child(clear)
                .child(new_terminal)
                .child(refresh_terminal)
                .child(close_terminal),
        )
        .child(
            row()
                .w_full()
                .gap(8.0)
                .child(command_input)
                .child(run_button),
        )
}

fn settings_view(state: &UiState, t: tok::Theme) -> El {
    col()
        .key("settings-surface")
        .w_full()
        .gap(10.0)
        .padding(14.0)
        .radius(10.0)
        .fill(t.card)
        .child(
            text(format!("Model: {}", state.settings.model))
                .key("settings-model")
                .font(type_::BODY)
                .color(t.text),
        )
        .child(
            text(format!("Approval mode: {}", state.settings.approval_mode))
                .key("settings-approval")
                .font(type_::BODY)
                .color(t.text),
        )
        .child(
            text(format!("Theme: {}", state.settings.theme))
                .key("settings-theme")
                .font(type_::BODY)
                .color(t.text),
        )
        .child(
            text(format!(
                "Source: {}",
                if state.settings.loaded_from_service {
                    "service"
                } else {
                    "local"
                }
            ))
            .key("settings-source")
            .font(type_::LABEL)
            .color(t.text_secondary),
        )
        .child(
            row()
                .w_full()
                .gap(8.0)
                .child(
                    el().key("settings-model-next")
                        .role("button")
                        .label("Next model")
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text("Next model").font(type_::LABEL).color(t.text))
                        .on_press(|s: &mut UiState, _tx: &mut Tx| {
                            #[cfg(target_arch = "wasm32")]
                            if !matches!(s.service, ServiceConnection::Local) {
                                request_cycle_model(s);
                                return;
                            }
                            s.settings.model = match s.settings.model.as_str() {
                                "deepseek-flash" => "deepseek-pro".into(),
                                _ => "deepseek-flash".into(),
                            };
                            s.settings.saved_revision += 1;
                            s.settings.loaded_from_service = false;
                            s.status = "Settings draft updated".into();
                        }),
                )
                .child(
                    el().key("settings-approval-cycle")
                        .role("button")
                        .label("Cycle approval")
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text("Cycle approval").font(type_::LABEL).color(t.text))
                        .on_press(|s: &mut UiState, _tx: &mut Tx| {
                            #[cfg(target_arch = "wasm32")]
                            if !matches!(s.service, ServiceConnection::Local) {
                                request_cycle_approval(s);
                                return;
                            }
                            s.settings.approval_mode = match s.settings.approval_mode.as_str() {
                                "read-only" => "workspace-write".into(),
                                "workspace-write" => "danger-full-access".into(),
                                _ => "read-only".into(),
                            };
                            s.settings.saved_revision += 1;
                            s.settings.loaded_from_service = false;
                            s.status = "Settings draft updated".into();
                        }),
                )
                .child(
                    el().key("settings-theme-cycle")
                        .role("button")
                        .label("Cycle theme")
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text("Cycle theme").font(type_::LABEL).color(t.text))
                        .on_press(|s: &mut UiState, _tx: &mut Tx| {
                            #[cfg(target_arch = "wasm32")]
                            if !matches!(s.service, ServiceConnection::Local) {
                                request_cycle_theme(s);
                                return;
                            }
                            s.settings.theme = match s.settings.theme.as_str() {
                                "system" => "dark".into(),
                                "dark" => "light".into(),
                                _ => "system".into(),
                            };
                            s.settings.saved_revision += 1;
                            s.settings.loaded_from_service = false;
                            s.status = "Settings draft updated".into();
                        }),
                ),
        )
        .child(
            text(format!("Revision: {}", state.settings.saved_revision))
                .key("settings-revision")
                .font(type_::LABEL)
                .color(t.text_secondary),
        )
}

fn cycle_panel_bucket(state: &mut UiState, session_id: &str, surface_key: &str, item_id: &str) {
    let Some(session) = state.workbench.session_mut(session_id) else {
        return;
    };
    let Some(panel) = session.panels.get_mut(surface_key) else {
        return;
    };
    if panel.panel.draggable == Some(false) {
        return;
    }
    let Some(buckets) = panel.panel.buckets.as_ref() else {
        return;
    };
    if buckets.len() < 2 {
        return;
    }
    let current = panel
        .assignments
        .get(item_id)
        .cloned()
        .or_else(|| {
            panel
                .panel
                .items
                .iter()
                .find(|item| item.id == item_id)
                .and_then(|item| item.bucket.clone())
        })
        .unwrap_or_default();
    let index = buckets
        .iter()
        .position(|bucket| bucket.id == current)
        .map(|position| (position + 1) % buckets.len())
        .unwrap_or(0);
    let bucket_id = buckets[index].id.clone();
    let label = buckets[index]
        .label
        .clone()
        .filter(|label| !label.trim().is_empty())
        .unwrap_or_else(|| bucket_id.clone());
    panel.assignments.insert(item_id.to_string(), bucket_id);
    state.status = format!("Panel item bucket: {label}");
}

fn panel_action_args_for(state: &UiState, session_id: &str, surface_key: &str) -> Option<String> {
    let panel = state
        .workbench
        .session(session_id)?
        .panels
        .get(surface_key)?;
    let items: Vec<serde_json::Value> = panel
        .panel
        .items
        .iter()
        .map(|item| {
            let bucket = panel
                .assignments
                .get(&item.id)
                .cloned()
                .or_else(|| item.bucket.clone())
                .unwrap_or_default();
            serde_json::json!({"id": item.id, "bucket": bucket})
        })
        .collect();
    let items = serde_json::to_string(&items).ok()?;
    Some(serde_json::json!({"surfaceId": panel.surface_id, "items": items}).to_string())
}

fn invoke_panel_action(
    state: &mut UiState,
    session_id: &str,
    surface_key: &str,
    plugin_id: &str,
    action_id: &str,
) {
    state.panel_assignment = Some(action_id.to_string());
    let Some(args) = panel_action_args_for(state, session_id, surface_key) else {
        state.status = "Panel unavailable".into();
        return;
    };
    #[cfg(target_arch = "wasm32")]
    if !matches!(state.service, ServiceConnection::Local) {
        let name = format!("/{plugin_id}:{action_id}");
        let request_id = web_bridge::invoke_extension_action(&state.active_tab_id, &name, &args);
        if request_id == 0 {
            state.status = "Panel action not sent: Web service target unavailable".into();
            return;
        }
        state.panel_action_request_id = request_id;
        state.panel_action_name = name;
        state.status = format!("Sending panel action {action_id}");
        return;
    }
    let _ = (args, plugin_id);
    state.status = format!("Panel action {action_id} requested");
}

fn chat_view(state: &UiState, t: tok::Theme, k: Kit) -> El {
    let mut session_row = row().key("sessions").w_full().gap(8.0);
    for (index, id) in state.workbench.session_order().iter().enumerate() {
        let target = id.clone();
        let display = state
            .workbench
            .session(id)
            .map(|session| session.title.trim())
            .filter(|title| !title.is_empty())
            .map(str::to_string)
            .unwrap_or_else(|| format!("Session {}", index + 1));
        let active = state.workbench.active_session() == Some(id.as_str());
        session_row = session_row.child(
            el().key(format!("session-{id}"))
                .role("button")
                .label(display.clone())
                .focusable(true)
                .h(36.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(if active { t.control_off } else { t.card })
                .child(text(display).font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, tx: &mut Tx| {
                    s.select_workbench_session(&target, tx);
                }),
        );
    }
    session_row = session_row.child(
        el().key("new-session")
            .role("button")
            .label("New session")
            .focusable(true)
            .h(36.0)
            .px(10.0)
            .center()
            .radius(8.0)
            .fill(t.card)
            .child(text("New session").font(type_::LABEL).color(t.text))
            .on_press(|s: &mut UiState, tx: &mut Tx| {
                s.start_new_session(tx);
            }),
    );
    let active_id = state.workbench.active_session().map(str::to_string);
    let active = active_id
        .as_deref()
        .and_then(|id| state.workbench.session(id));
    let mut messages = col().w_full().gap(12.0).py(12.0);
    let active_session_id = active_id.clone().unwrap_or_default();
    if let Some(session) = active {
        for (index, message) in session.messages.iter().enumerate() {
            if let Some(tool) = &message.tool {
                let status = if tool.status.is_empty() {
                    "pending"
                } else {
                    tool.status.as_str()
                };
                let mut card = col()
                    .key(format!("tool-card-{index}"))
                    .w_full()
                    .gap(6.0)
                    .padding(14.0)
                    .radius(12.0)
                    .fill(t.card)
                    .child(
                        text(format!("Tool {} · {}", tool.name, status))
                            .key(format!("tool-card-title-{index}"))
                            .font(type_::SECTION)
                            .color(t.text),
                    );
                if !tool.args.is_empty() {
                    card = card.child(
                        text(format!("Args: {}", tool.args))
                            .key(format!("tool-card-args-{index}"))
                            .font(type_::LABEL)
                            .color(t.text_secondary),
                    );
                }
                if !tool.output.is_empty() {
                    card = card.child(
                        text(tool.output.clone())
                            .key(format!("tool-card-output-{index}"))
                            .font(type_::BODY)
                            .color(t.text),
                    );
                }
                if !tool.error.is_empty() {
                    card = card.child(
                        text(format!("Error: {}", tool.error))
                            .key(format!("tool-card-error-{index}"))
                            .font(type_::LABEL)
                            .color(t.text),
                    );
                }
                messages = messages.child(card);
                continue;
            }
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
                                    .on_press(|s: &mut UiState, tx: &mut Tx| {
                                        approve(s, Decision::AllowOnce, tx)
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
                                    .on_press(|s: &mut UiState, tx: &mut Tx| {
                                        approve(s, Decision::AllowSession, tx)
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
                                    .on_press(|s: &mut UiState, tx: &mut Tx| {
                                        approve(s, Decision::Deny, tx)
                                    }),
                            ),
                    ),
            );
        }
        if let Some(ask) = &session.pending_ask {
            if !ask.questions.is_empty() {
                let index = ask.active.min(ask.questions.len() - 1);
                let question = &ask.questions[index];
                let title = question
                    .header
                    .clone()
                    .filter(|header| !header.trim().is_empty())
                    .unwrap_or_else(|| format!("Question {} of {}", index + 1, ask.questions.len()));
                let mut card = col()
                    .key("ask-card")
                    .w_full()
                    .gap(8.0)
                    .padding(14.0)
                    .radius(12.0)
                    .fill(t.card)
                    .child(text(title).font(type_::SECTION).color(t.text))
                    .child(text(question.prompt.clone()).font(type_::BODY).color(t.text));
                let selected = ask.selected.get(index).cloned().unwrap_or_default();
                for (option_index, option) in question.options.iter().enumerate() {
                    let label = option.label.clone();
                    let is_selected = selected.iter().any(|item| item == &label);
                    let text_label = if is_selected {
                        format!("✓ {}", option.label)
                    } else {
                        option.label.clone()
                    };
                    let session_id = active_session_id.clone();
                    card = card.child(
                        el().key(format!("ask-option-{index}-{option_index}"))
                            .role("button")
                            .label(label.clone())
                            .focusable(true)
                            .w_full()
                            .h(32.0)
                            .px(10.0)
                            .radius(8.0)
                            .fill(if is_selected { t.control_off } else { t.card })
                            .child(text(text_label).font(type_::LABEL).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                choose_ask_option(s, &session_id, index, &label);
                            }),
                    );
                    if let Some(description) = option
                        .description
                        .clone()
                        .filter(|description| !description.trim().is_empty())
                    {
                        card = card.child(
                            text(description)
                                .font(type_::LABEL)
                                .color(t.text_secondary),
                        );
                    }
                }
                let needs_confirm = question.multi || ask.questions.len() > 1;
                if needs_confirm {
                    let session_id = active_session_id.clone();
                    let last = index + 1 >= ask.questions.len();
                    let label = if question.multi && !last {
                        "Next question"
                    } else {
                        "Submit answer"
                    };
                    let key = if question.multi && !last {
                        "ask-next"
                    } else {
                        "ask-submit"
                    };
                    card = card.child(
                        el().key(key)
                            .role("button")
                            .label(label)
                            .focusable(true)
                            .h(34.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.card)
                            .child(text(label).font(type_::LABEL).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                advance_ask(s, &session_id);
                            }),
                    );
                }
                messages = messages.child(card);
            }
        }
        if let Some(mcp) = &session.pending_mcp {
            let session_id = active_session_id.clone();
            let mode_label = if mcp.mode == "url" { "URL" } else { "Form" };
            let mut card = col()
                .key("mcp-card")
                .w_full()
                .gap(8.0)
                .padding(14.0)
                .radius(12.0)
                .fill(t.card)
                .child(text("MCP interaction").key("mcp-title").font(type_::SECTION).color(t.text))
                .child(
                    text(format!("{} · {}", mcp.server, mode_label))
                        .key("mcp-mode")
                        .font(type_::LABEL)
                        .color(t.text_secondary),
                )
                .child(
                    text(mcp.message.clone())
                        .key("mcp-message")
                        .font(type_::BODY)
                        .color(t.text),
                );
            if mcp.mode == "url" {
                let target = mcp
                    .url
                    .as_deref()
                    .map(mcp_url_host)
                    .filter(|host| !host.is_empty())
                    .unwrap_or_else(|| "unknown host".to_string());
                card = card.child(
                    text(format!("{} → {}", mcp.server, target))
                        .key("mcp-url-host")
                        .font(type_::BODY)
                        .color(t.text),
                );
                if let Some(url) = mcp.url.clone().filter(|url| !url.trim().is_empty()) {
                    card = card.child(
                        text(url)
                            .key("mcp-url")
                            .font(type_::LABEL)
                            .color(t.text_secondary),
                    );
                }
            } else if mcp.unsupported {
                card = card.child(
                    text("Unsupported MCP form schema")
                        .key("mcp-unsupported")
                        .font(type_::LABEL)
                        .color(t.text),
                );
            } else if mcp.fields.is_empty() {
                card = card.child(
                    text("Confirm to continue.")
                        .key("mcp-confirm-only")
                        .font(type_::LABEL)
                        .color(t.text_secondary),
                );
            } else {
                for (field_index, field) in mcp.fields.iter().enumerate() {
                    let required_mark = if field.required { " *" } else { "" };
                    card = card.child(
                        text(format!("{}{}", field.label, required_mark))
                            .key(format!("mcp-field-label-{field_index}"))
                            .font(type_::LABEL)
                            .color(t.text),
                    );
                    if let Some(description) = field
                        .description
                        .clone()
                        .filter(|description| !description.trim().is_empty())
                    {
                        card = card.child(
                            text(description)
                                .key(format!("mcp-field-description-{field_index}"))
                                .font(type_::LABEL)
                                .color(t.text_secondary),
                        );
                    }
                    let option_set = match &field.kind {
                        McpFieldKind::Enum(options) => Some((options, false)),
                        McpFieldKind::MultiEnum(options) => Some((options, true)),
                        _ => None,
                    };
                    if let Some((options, is_multi)) = option_set {
                        for (option_index, option) in options.iter().enumerate() {
                            let selected = if is_multi {
                                field.selected.iter().any(|value| value == &option.value)
                            } else {
                                field.text == option.value
                            };
                            let text_label = if selected {
                                format!("✓ {}", option.label)
                            } else {
                                option.label.clone()
                            };
                            let key = if is_multi {
                                format!("mcp-multi-{}-{}", field.key, option_index)
                            } else {
                                format!("mcp-enum-{}-{}", field.key, option_index)
                            };
                            let sid = session_id.clone();
                            let value = option.value.clone();
                            let accessible_label = if selected {
                                format!("{}: {} (selected)", field.label, option.label)
                            } else {
                                format!("{}: {}", field.label, option.label)
                            };
                            card = card.child(
                                el().key(key)
                                    .role("button")
                                    .label(accessible_label)
                                    .focusable(true)
                                    .w_full()
                                    .h(30.0)
                                    .px(10.0)
                                    .radius(8.0)
                                    .fill(if selected { t.control_off } else { t.card })
                                    .child(text(text_label).font(type_::LABEL).color(t.text))
                                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                        if is_multi {
                                            toggle_mcp_multi(s, &sid, field_index, &value);
                                        } else {
                                            choose_mcp_enum(s, &sid, field_index, &value);
                                        }
                                    }),
                            );
                        }
                    } else if matches!(&field.kind, McpFieldKind::Boolean) {
                        let checked = field.checked;
                        let label = format!(
                            "{}: {}",
                            field.label,
                            if checked { "Yes" } else { "No" }
                        );
                        let sid = session_id.clone();
                        card = card.child(
                            el().key(format!("mcp-bool-{}-{}", field.key, field_index))
                                .role("button")
                                .label(label.clone())
                                .focusable(true)
                                .h(32.0)
                                .px(10.0)
                                .radius(8.0)
                                .fill(if checked { t.control_off } else { t.card })
                                .child(text(label).font(type_::LABEL).color(t.text))
                                .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                    toggle_mcp_boolean(s, &sid, field_index);
                                }),
                        );
                    } else if matches!(&field.kind, McpFieldKind::Unsupported) {
                        card = card.child(
                            text("Unsupported field")
                                .key(format!("mcp-field-unsupported-{field_index}"))
                                .font(type_::LABEL)
                                .color(t.text),
                        );
                    } else {
                        let input_key = mcp_input_key(&session_id, &mcp.prompt_id, &field.key);
                        if let Some(edit) = state.mcp_inputs.get(&input_key) {
                            let sid = session_id.clone();
                            let field_key = field.key.clone();
                            card = card.child(
                                text_input(edit, type_::BODY)
                                    .key(format!("mcp-input-{}-{}", field.key, field_index))
                                    .label(field.label.clone())
                                    .placeholder(
                                        if field.required { "Required" } else { "Optional" },
                                        t.text_secondary,
                                    )
                                    .color(t.text)
                                    .grow(1.0)
                                    .h(38.0)
                                    .padding(10.0)
                                    .radius(8.0)
                                    .fill(t.card)
                                    .on_edit(move |s: &mut UiState| {
                                        mcp_input_mut(s, &sid, &field_key)
                                    }),
                            );
                        } else {
                            card = card.child(
                                text(field.text.clone())
                                    .key(format!("mcp-field-fallback-{field_index}"))
                                    .font(type_::BODY)
                                    .color(t.text),
                            );
                        }
                    }
                }
            }
            if !state.mcp_error.trim().is_empty() {
                card = card.child(
                    text(state.mcp_error.clone())
                        .key("mcp-error")
                        .font(type_::LABEL)
                        .color(t.text),
                );
            }
            let submit_label = if mcp.mode == "url" { "Accept" } else { "Submit" };
            let sid_submit = session_id.clone();
            let sid_decline = session_id.clone();
            let sid_cancel = session_id.clone();
            card = card.child(
                row()
                    .key("mcp-actions")
                    .w_full()
                    .gap(8.0)
                    .child(
                        el().key("mcp-submit")
                            .role("button")
                            .label(submit_label)
                            .focusable(true)
                            .h(34.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.card)
                            .child(text(submit_label).font(type_::LABEL).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                submit_mcp(s, &sid_submit, "accept")
                            }),
                    )
                    .child(
                        el().key("mcp-decline")
                            .role("button")
                            .label("Decline")
                            .focusable(true)
                            .h(34.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.card)
                            .child(text("Decline").font(type_::LABEL).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                submit_mcp(s, &sid_decline, "decline")
                            }),
                    )
                    .child(
                        el().key("mcp-cancel")
                            .role("button")
                            .label("Cancel")
                            .focusable(true)
                            .h(34.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.card)
                            .child(text("Cancel").font(type_::LABEL).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                submit_mcp(s, &sid_cancel, "cancel")
                            }),
                    ),
            );
            messages = messages.child(card);
        }
        for (key, panel) in &session.panels {
            let surface_key = key.clone();
            let surface_id = panel.surface_id.clone();
            let plugin_id = panel.plugin_id.clone();
            let title = panel.panel.title.clone().unwrap_or_else(|| key.clone());
            let buckets = panel.panel.buckets.clone().unwrap_or_default();
            let draggable = panel.panel.draggable.unwrap_or(false);
            let bucket_label = |id: &str| -> String {
                buckets
                    .iter()
                    .find(|bucket| bucket.id == id)
                    .and_then(|bucket| bucket.label.clone())
                    .filter(|label| !label.trim().is_empty())
                    .unwrap_or_else(|| id.to_string())
            };
            let mut list = col()
                .key(format!("panel-{}", surface_id))
                .w_full()
                .gap(4.0);
            for (index, item) in panel.panel.items.iter().enumerate() {
                let bucket = panel
                    .assignments
                    .get(&item.id)
                    .cloned()
                    .or_else(|| item.bucket.clone())
                    .unwrap_or_default();
                let row_text = format!(
                    "{}. {} [{}]",
                    index + 1,
                    item.label.clone().unwrap_or_else(|| item.id.clone()),
                    bucket_label(&bucket)
                );
                if draggable && buckets.len() > 1 {
                    let session_id = active_session_id.clone();
                    let surface_key = surface_key.clone();
                    let item_id = item.id.clone();
                    list = list.child(
                        el().key(format!("panel-item-{surface_id}-{index}"))
                            .role("button")
                            .label(row_text.clone())
                            .focusable(true)
                            .w_full()
                            .h(30.0)
                            .px(8.0)
                            .radius(6.0)
                            .fill(t.card)
                            .child(text(row_text).font(type_::BODY).color(t.text))
                            .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                                cycle_panel_bucket(s, &session_id, &surface_key, &item_id);
                            }),
                    );
                } else {
                    list = list.child(text(row_text).font(type_::BODY).color(t.text));
                }
            }
            let actions: Vec<(String, String)> = match &panel.panel.actions {
                Some(list) if !list.is_empty() => list
                    .iter()
                    .map(|action| {
                        let label = if action.label.trim().is_empty() {
                            action.action_id.clone()
                        } else {
                            action.label.clone()
                        };
                        (action.action_id.clone(), label)
                    })
                    .collect(),
                _ => vec![("apply".to_string(), "Apply".to_string())],
            };
            let mut buttons = col().w_full().gap(6.0);
            for (action_id, label) in actions {
                let session_id = active_session_id.clone();
                let surface_key = surface_key.clone();
                let plugin_id = plugin_id.clone();
                let key = if action_id == "apply" {
                    "panel-apply".to_string()
                } else {
                    format!("panel-action-{surface_id}-{action_id}")
                };
                buttons = buttons.child(
                    el().key(key)
                        .role("button")
                        .label(label.clone())
                        .focusable(true)
                        .h(34.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.card)
                        .child(text(label).font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            invoke_panel_action(s, &session_id, &surface_key, &plugin_id, &action_id);
                        }),
                );
            }
            messages = messages.child(
                col()
                    .key(format!("panel-card-{}", surface_id))
                    .w_full()
                    .gap(6.0)
                    .padding(14.0)
                    .radius(12.0)
                    .fill(t.card)
                    .child(text(title).font(type_::SECTION).color(t.text))
                    .child(list)
                    .child(buttons),
            );
        }
        for (key, card) in &session.extension_cards {
            let surface_id = card.surface_id.clone();
            let plugin_id = card.plugin_id.clone();
            let title = card
                .card
                .title
                .clone()
                .filter(|title| !title.trim().is_empty())
                .unwrap_or_else(|| key.clone());
            let mut body = col()
                .key(format!("extension-card-{}", surface_id))
                .w_full()
                .gap(6.0)
                .padding(14.0)
                .radius(12.0)
                .fill(t.card)
                .child(text(title).font(type_::SECTION).color(t.text));
            if let Some(markdown) = card
                .card
                .markdown
                .clone()
                .filter(|markdown| !markdown.trim().is_empty())
            {
                body = body.child(text(markdown).font(type_::BODY).color(t.text));
            } else if let Some(text_body) = card
                .card
                .text
                .clone()
                .filter(|text_body| !text_body.trim().is_empty())
            {
                body = body.child(text(text_body).font(type_::BODY).color(t.text));
            }
            if let Some(fields) = &card.card.fields {
                for field in fields {
                    body = body.child(
                        text(format!("{}: {}", field.key, field.value))
                            .font(type_::LABEL)
                            .color(t.text_secondary),
                    );
                }
            }
            if let Some(actions) = &card.card.actions {
                for action in actions {
                    let plugin_id = plugin_id.clone();
                    let action_id = action.action_id.clone();
                    let label = if action.label.trim().is_empty() {
                        action.action_id.clone()
                    } else {
                        action.label.clone()
                    };
                    body = body.child(
                        el().key(format!(
                            "extension-card-action-{surface_id}-{}",
                            action.action_id
                        ))
                        .role("button")
                        .label(label.clone())
                        .focusable(true)
                        .h(34.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.card)
                        .child(text(label).font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            invoke_card_action(s, &plugin_id, &action_id);
                        }),
                    );
                }
            }
            messages = messages.child(body);
        }
    } else {
        messages = messages.child(
            text("No session selected")
                .font(type_::BODY)
                .color(t.text_secondary),
        );
    }
    let mut chat_body = col()
        .key("chat-body")
        .w_full()
        .grow(1.0)
        .shrink()
        .gap(8.0)
        .child(session_row);
    if state.history_has_older {
        let load_label = if state.history_loading {
            "Loading older history"
        } else {
            "Load older history"
        };
        chat_body = chat_body.child(
            row()
                .key("history-controls")
                .w_full()
                .gap(8.0)
                .child(
                    el()
                        .key("load-older")
                        .role("button")
                        .label(load_label)
                        .disabled(state.history_loading)
                        .focusable(true)
                        .h(34.0)
                        .px(12.0)
                        .center()
                        .radius(8.0)
                        .fill(t.card)
                        .child(text(load_label).font(type_::LABEL).color(t.text))
                        .on_press(|s: &mut UiState, tx: &mut Tx| load_older_history(s, tx)),
                ),
        );
    }
    chat_body.child(
        col()
            .key("messages")
            .w_full()
            .grow(1.0)
            .shrink()
            .scroll(ScrollSpec { stick_bottom: true })
            .child(messages),
    )
}

fn plugins_view(state: &UiState, t: tok::Theme) -> El {
    let mut list = col().key("plugins-surface").w_full().gap(8.0);
    if state.plugins.items.is_empty() {
        list = list.child(
            text("No installed plugins")
                .font(type_::BODY)
                .color(t.text_secondary),
        );
    }
    for item in &state.plugins.items {
        let id = item.id.clone();
        let label = if item.enabled { "Disable" } else { "Enable" };
        let status = if item.enabled { "enabled" } else { "disabled" };
        let version = if item.version.trim().is_empty() {
            String::new()
        } else {
            format!(" v{}", item.version.trim())
        };
        let detail = if item.capabilities.trim().is_empty() {
            item.trust.clone()
        } else {
            item.capabilities.clone()
        };
        let mut line = format!("{}{} · {} · {}", item.name, version, status, detail);
        if !item.error.trim().is_empty() {
            line.push_str(&format!(" · Error: {}", item.error.trim()));
        }
        let confirming = state.plugin_remove_confirm == item.id;
        let remove_label = if confirming { "Confirm remove" } else { "Remove" };
        let mut plugin_row = row()
            .key(format!("plugin-row-{}", item.id))
            .w_full()
            .gap(8.0)
            .padding(10.0)
            .radius(8.0)
            .fill(t.card)
            .child(text(line).font(type_::BODY).color(t.text).grow(1.0))
            .child(
                el().key(format!("plugin-toggle-{}", item.id))
                    .role("button")
                    .label(label)
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(label).font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        toggle_plugin(s, &id);
                    }),
            )
            .child({
                let remove_id = item.id.clone();
                el().key(format!("plugin-remove-{}", item.id))
                    .role("button")
                    .label(if confirming {
                        format!("Confirm remove plugin {}", item.id)
                    } else {
                        format!("Remove plugin {}", item.id)
                    })
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(remove_label).font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        remove_plugin_ui(s, &remove_id);
                    })
            });
        let _ = confirming;
        list = list.child(plugin_row);
    }
    let marketplace_toggle_label = if state.plugins.marketplace_open {
        "Close MCP marketplace"
    } else {
        "Open MCP marketplace"
    };
    let marketplace_toggle_text = if state.plugins.marketplace_open {
        "Close marketplace"
    } else {
        "Marketplace"
    };
    let add_toggle_label = if state.mcp_add_open {
        "Close add MCP server form"
    } else {
        "Open add MCP server form"
    };
    let add_toggle_text = if state.mcp_add_open { "Close" } else { "Add MCP server" };
    list = list.child(
        row()
            .key("mcp-servers-heading-row")
            .w_full()
            .gap(8.0)
            .child(
                text("MCP servers")
                    .key("mcp-servers-heading")
                    .font(type_::LABEL)
                    .color(t.text_secondary)
                    .grow(1.0),
            )
            .child(
                el().key("mcp-marketplace-toggle")
                    .role("button")
                    .label(marketplace_toggle_label)
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(marketplace_toggle_text).font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| {
                        toggle_mcp_marketplace(s);
                    }),
            )
            .child(
                el().key("mcp-add-toggle")
                    .role("button")
                    .label(add_toggle_label)
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(add_toggle_text).font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| {
                        toggle_mcp_add_form(s);
                    }),
            )
            .child(
                el().key("plugin-install-toggle")
                    .role("button")
                    .label(if state.plugins.install_open { "Close plugin install form" } else { "Open plugin install form" })
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(if state.plugins.install_open { "Close install" } else { "Install plugin" }).font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| {
                        s.plugins.install_open = !s.plugins.install_open;
                    }),
            )
            .child(
                el().key("official-plugins-toggle")
                    .role("button")
                    .label(if state.plugins.official_open { "Close official plugin center" } else { "Open official plugin center" })
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(if state.plugins.official_open { "Close official" } else { "Official center" }).font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| {
                        s.plugins.official_open = !s.plugins.official_open;
                    }),
            ),
    );
    if state.plugins.marketplace_open {
        let mut market = col()
            .key("mcp-marketplace")
            .w_full()
            .gap(6.0)
            .padding(10.0)
            .radius(8.0)
            .fill(t.card)
            .child(
                row()
                    .key("mcp-marketplace-search-row")
                    .w_full()
                    .gap(8.0)
                    .child(
                        text_input(&state.plugins.marketplace_query, type_::BODY)
                            .key("mcp-marketplace-query")
                            .label("MCP marketplace search")
                            .placeholder("Search official MCP Registry", t.text_secondary)
                            .color(t.text)
                            .grow(1.0)
                            .h(36.0)
                            .padding(8.0)
                            .radius(8.0)
                            .fill(t.control_off)
                            .on_edit(|s: &mut UiState| &mut s.plugins.marketplace_query),
                    )
                    .child(
                        el().key("mcp-marketplace-search")
                            .role("button")
                            .label("Search MCP marketplace")
                            .focusable(true)
                            .h(36.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.control_off)
                            .child(text("Search").font(type_::LABEL).color(t.text))
                            .on_press(|s: &mut UiState, _tx: &mut Tx| {
                                search_mcp_marketplace(s);
                            }),
                    ),
            );
        if !state.plugins.marketplace_warning.trim().is_empty() {
            market = market.child(
                text(format!(
                    "Marketplace warning: {}",
                    state.plugins.marketplace_warning.trim()
                ))
                .key("mcp-marketplace-warning")
                .font(type_::LABEL)
                .color(t.text_secondary),
            );
        }
        if state.plugins.marketplace.is_empty() {
            market = market.child(
                text("Search the official MCP Registry to browse installable servers.")
                    .key("mcp-marketplace-empty")
                    .font(type_::LABEL)
                    .color(t.text_secondary),
            );
        }
        for entry in &state.plugins.marketplace {
            let local_name = if entry.suggested_name.trim().is_empty() {
                entry.name.clone()
            } else {
                entry.suggested_name.clone()
            };
            let state_label = if entry.installable {
                "installable"
            } else {
                "unavailable"
            };
            let mut line = format!("{} · {} · {}", entry.name, entry.transport, state_label);
            if !entry.title.trim().is_empty() {
                line.push_str(&format!(" · {}", entry.title.trim()));
            }
            if !entry.version.trim().is_empty() {
                line.push_str(&format!(" · v{}", entry.version.trim()));
            }
            let mut item_row = col()
                .key(format!("mcp-marketplace-row-{}", entry.name))
                .w_full()
                .gap(4.0)
                .padding(8.0)
                .radius(6.0)
                .fill(t.control_off)
                .child(text(line).font(type_::BODY).color(t.text));
            if !entry.description.trim().is_empty() {
                item_row = item_row.child(
                    text(entry.description.trim())
                        .font(type_::LABEL)
                        .color(t.text_secondary),
                );
            }
            if entry.installable {
                let install_name = entry.name.clone();
                item_row = item_row.child(
                    el().key(format!("mcp-marketplace-install-{}", local_name))
                        .role("button")
                        .label(format!("Install marketplace {}", local_name))
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.card)
                        .child(text("Install").font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            install_mcp_marketplace_server(s, &install_name);
                        }),
                );
            } else if !entry.unavailable_reason.trim().is_empty() {
                item_row = item_row.child(
                    text(format!("Unavailable: {}", entry.unavailable_reason.trim()))
                        .key(format!("mcp-marketplace-reason-{}", entry.name))
                        .font(type_::LABEL)
                        .color(t.text_secondary),
                );
            }
            market = market.child(item_row);
        }
        list = list.child(market);
    }
    for server in &state.plugins.servers {
        let status = if server.status.trim().is_empty() {
            if server.enabled { "enabled" } else { "disabled" }
        } else {
            server.status.trim()
        };
        let mut line = format!(
            "{} · {} · {} · tools {}",
            server.name, server.transport, status, server.tools
        );
        if !server.auth_status.trim().is_empty() {
            line.push_str(&format!(" · Auth: {}", server.auth_status.trim()));
        } else if server.auth_configured {
            line.push_str(" · Auth: configured");
        }
        if !server.env_keys.is_empty() {
            line.push_str(&format!(" · Env: {}", server.env_keys.join(",")));
        }
        if !server.header_keys.is_empty() {
            line.push_str(&format!(" · Headers: {}", server.header_keys.join(",")));
        }
        if !server.error.trim().is_empty() {
            line.push_str(&format!(" · Error: {}", server.error.trim()));
        }
        let mut actions = row()
            .key(format!("mcp-server-actions-{}", server.name))
            .w_full()
            .gap(8.0);
        let toggle_id = server.name.clone();
        let label = if server.enabled { "Disable" } else { "Enable" };
        let accessible = format!("{label} {}", server.name);
        actions = actions.child(
            el().key(format!("mcp-server-toggle-{}", server.name))
                .role("button")
                .label(accessible)
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text(label).font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                    toggle_mcp_server(s, &toggle_id);
                }),
        );
        if !server.tool_list.is_empty() {
            let tools_id = server.name.clone();
            let expanded = state.mcp_tools_open == server.name;
            let tools_accessible = if expanded {
                format!("Hide tools {}", server.name)
            } else {
                format!("Show tools {}", server.name)
            };
            let tools_label = if expanded { "Hide tools" } else { "Tools" };
            actions = actions.child(
                el().key(format!("mcp-server-tools-{}", server.name))
                    .role("button")
                    .label(tools_accessible)
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(tools_label).font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        toggle_mcp_server_tools(s, &tools_id);
                    }),
            );
        }
        let reconnect_id = server.name.clone();
        actions = actions.child(
            el().key(format!("mcp-server-reconnect-{}", server.name))
                .role("button")
                .label(format!("Reconnect {}", server.name))
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Reconnect").font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                    reconnect_mcp_server(s, &reconnect_id);
                }),
        );
        if server.auth_status.trim() == "required" {
            let auth_id = server.name.clone();
            actions = actions.child(
                el().key(format!("mcp-server-auth-{}", server.name))
                    .role("button")
                    .label(format!("Sign in {}", server.name))
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text("Sign in").font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        authenticate_mcp_server(s, &auth_id);
                    }),
            );
        }
        if mcp_can_clear_auth(server) {
            let clear_auth_id = server.name.clone();
            actions = actions.child(
                el().key(format!("mcp-server-clear-auth-{}", server.name))
                    .role("button")
                    .label(format!("Clear auth {}", server.name))
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text("Clear auth").font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        clear_mcp_server_auth(s, &clear_auth_id);
                    }),
            );
        }
        if server.configured {
            let edit_id = server.name.clone();
            actions = actions.child(
                el().key(format!("mcp-server-edit-{}", server.name))
                    .role("button")
                    .label(format!("Edit {}", server.name))
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text("Edit").font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        edit_mcp_server(s, &edit_id);
                    }),
            );
        }
        let remove_id = server.name.clone();
        let confirming = state.mcp_remove_confirm == server.name;
        let remove_label = if confirming { "Confirm remove" } else { "Remove" };
        let remove_accessible = format!("{remove_label} {}", server.name);
        actions = actions.child(
            el().key(format!("mcp-server-remove-{}", server.name))
                .role("button")
                .label(remove_accessible)
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text(remove_label).font(type_::LABEL).color(t.text))
                .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                    remove_mcp_server(s, &remove_id);
                }),
        );
        if confirming {
            actions = actions.child(
                el().key(format!("mcp-server-cancel-remove-{}", server.name))
                    .role("button")
                    .label(format!("Cancel remove {}", server.name))
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text("Cancel").font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| {
                        cancel_mcp_remove(s);
                    }),
            );
        }
        let mut card = col()
            .key(format!("mcp-server-row-{}", server.name))
            .w_full()
            .gap(6.0)
            .padding(10.0)
            .radius(8.0)
            .fill(t.card)
            .child(text(line).font(type_::BODY).color(t.text))
            .child(actions);
        if state.mcp_tools_open == server.name && !server.tool_list.is_empty() {
            let mut tools_col = col()
                .key(format!("mcp-server-tools-list-{}", server.name))
                .w_full()
                .gap(4.0);
            for (index, tool) in server.tool_list.iter().enumerate() {
                let mut detail = if tool.description.trim().is_empty() {
                    tool.name.clone()
                } else {
                    format!("{} — {}", tool.name, tool.description.trim())
                };
                if tool.read_only {
                    detail.push_str(" [read-only]");
                }
                if tool.destructive {
                    detail.push_str(" [destructive]");
                }
                if !tool.schema_error.trim().is_empty() {
                    detail.push_str(&format!(" [schema error: {}]", tool.schema_error.trim()));
                }
                tools_col = tools_col.child(
                    text(detail)
                        .key(format!("mcp-server-tool-{}-{}", server.name, index))
                        .font(type_::LABEL)
                        .color(t.text_secondary),
                );
            }
            card = card.child(tools_col);
        }
        list = list.child(card);
    }
    if state.mcp_add_open {
        let mut form = col()
            .key("mcp-add-form")
            .w_full()
            .gap(6.0)
            .padding(10.0)
            .radius(8.0)
            .fill(t.card)
            .child(
                row()
                    .key("mcp-add-row-identity")
                    .w_full()
                    .gap(8.0)
                    .child(
                        text_input(&state.mcp_add_name, type_::BODY)
                            .key("mcp-add-name")
                            .label("MCP server name")
                            .placeholder("Server name", t.text_secondary)
                            .color(t.text)
                            .grow(1.0)
                            .h(36.0)
                            .padding(8.0)
                            .radius(8.0)
                            .fill(t.control_off)
                            .on_edit(|s: &mut UiState| &mut s.mcp_add_name),
                    )
                    .child(
                        text_input(&state.mcp_add_transport, type_::BODY)
                            .key("mcp-add-transport")
                            .label("MCP server transport")
                            .placeholder("stdio or http", t.text_secondary)
                            .color(t.text)
                            .grow(1.0)
                            .h(36.0)
                            .padding(8.0)
                            .radius(8.0)
                            .fill(t.control_off)
                            .on_edit(|s: &mut UiState| &mut s.mcp_add_transport),
                    ),
            )
            .child(
                row()
                    .key("mcp-add-row-command")
                    .w_full()
                    .gap(8.0)
                    .child(
                        text_input(&state.mcp_add_command, type_::BODY)
                            .key("mcp-add-command")
                            .label("MCP server command")
                            .placeholder("Executable path", t.text_secondary)
                            .color(t.text)
                            .grow(1.0)
                            .h(36.0)
                            .padding(8.0)
                            .radius(8.0)
                            .fill(t.control_off)
                            .on_edit(|s: &mut UiState| &mut s.mcp_add_command),
                    )
                    .child(
                        text_input(&state.mcp_add_args, type_::BODY)
                            .key("mcp-add-args")
                            .label("MCP server args")
                            .placeholder("Args space/JSON", t.text_secondary)
                            .color(t.text)
                            .grow(1.0)
                            .h(36.0)
                            .padding(8.0)
                            .radius(8.0)
                            .fill(t.control_off)
                            .on_edit(|s: &mut UiState| &mut s.mcp_add_args),
                    ),
            )
            .child(
                row()
                    .key("mcp-add-row-url")
                    .w_full()
                    .gap(8.0)
                    .child(
                        text_input(&state.mcp_add_url, type_::BODY)
                            .key("mcp-add-url")
                            .label("MCP server URL")
                            .placeholder("https://example.test/mcp", t.text_secondary)
                            .color(t.text)
                            .grow(1.0)
                            .h(36.0)
                            .padding(8.0)
                            .radius(8.0)
                            .fill(t.control_off)
                            .on_edit(|s: &mut UiState| &mut s.mcp_add_url),
                    )
                    .child(
                        el().key("mcp-add-submit")
                            .role("button")
                            .label("Save MCP server")
                            .focusable(true)
                            .h(36.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.control_off)
                            .child(text("Save MCP server").font(type_::LABEL).color(t.text))
                            .on_press(|s: &mut UiState, _tx: &mut Tx| {
                                add_mcp_server(s);
                            }),
                    )
                    .child(
                        el().key("mcp-add-cancel")
                            .role("button")
                            .label("Cancel add MCP server")
                            .focusable(true)
                            .h(36.0)
                            .px(10.0)
                            .center()
                            .radius(8.0)
                            .fill(t.control_off)
                            .child(text("Cancel").font(type_::LABEL).color(t.text))
                            .on_press(|s: &mut UiState, _tx: &mut Tx| {
                                cancel_mcp_add_form(s);
                            }),
                    ),
            );
        form = form.child(
            row()
                .key("mcp-add-row-maps")
                .w_full()
                .gap(8.0)
                .child(
                    text_input(&state.mcp_add_env, type_::BODY)
                        .key("mcp-add-env")
                        .label("MCP server env")
                        .placeholder("Env JSON object", t.text_secondary)
                        .color(t.text)
                        .grow(1.0)
                        .h(36.0)
                        .padding(8.0)
                        .radius(8.0)
                        .fill(t.control_off)
                        .on_edit(|s: &mut UiState| &mut s.mcp_add_env),
                )
                .child(
                    text_input(&state.mcp_add_headers, type_::BODY)
                        .key("mcp-add-headers")
                        .label("MCP server headers")
                        .placeholder("Headers JSON object", t.text_secondary)
                        .color(t.text)
                        .grow(1.0)
                        .h(36.0)
                        .padding(8.0)
                        .radius(8.0)
                        .fill(t.control_off)
                        .on_edit(|s: &mut UiState| &mut s.mcp_add_headers),
                ),
        );
        form = form.child(
            text("Use Command+Args for stdio or URL for http/sse; blank Env/Headers keeps existing on edit.")
                .font(type_::LABEL)
                .color(t.text_secondary),
        );
        list = list.child(form);
    }
    if !state.plugins.modules.is_empty() {
        list = list.child(
            text("Modules")
                .key("modules-heading")
                .font(type_::LABEL)
                .color(t.text_secondary),
        );
    }
    for module in &state.plugins.modules {
        let installed = if module.installed { "installed" } else { "not installed" };
        let enabled = if module.enabled { "enabled" } else { "disabled" };
        let line = format!("{} · {} · {} · {}", module.id, installed, enabled, module.source);
        let mut card = col()
            .key(format!("module-row-{}", module.id))
            .w_full()
            .gap(6.0)
            .padding(10.0)
            .radius(8.0)
            .fill(t.card)
            .child(text(line).font(type_::BODY).color(t.text));
        if module_manageable(module) {
            let toggle_id = module.id.clone();
            let toggle_label = if module.enabled { "Disable" } else { "Enable" };
            let mut actions = row()
                .key(format!("module-actions-{}", module.id))
                .w_full()
                .gap(8.0)
                .child(
                    el().key(format!("module-toggle-{}", module.id))
                        .role("button")
                        .label(format!("{toggle_label} module {}", module.id))
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text(toggle_label).font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            toggle_module(s, &toggle_id);
                        }),
                );
            let remove_id = module.id.clone();
            let confirming = state.module_remove_confirm == module.id;
            let remove_label = if confirming { "Confirm uninstall" } else { "Uninstall" };
            actions = actions.child(
                el().key(format!("module-remove-{}", module.id))
                    .role("button")
                    .label(remove_label)
                    .focusable(true)
                    .h(32.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text(remove_label).font(type_::LABEL).color(t.text))
                    .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                        remove_module(s, &remove_id);
                    }),
            );
            if confirming {
                actions = actions.child(
                    el().key(format!("module-cancel-remove-{}", module.id))
                        .role("button")
                        .label("Cancel")
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text("Cancel").font(type_::LABEL).color(t.text))
                        .on_press(|s: &mut UiState, _tx: &mut Tx| {
                            cancel_module_remove(s);
                        }),
                );
            }
            card = card.child(actions);
        }
        list = list.child(card);
    }
    if !state.plugins.extension_actions.is_empty() {
        list = list.child(
            text("Extension actions")
                .key("extension-actions-heading")
                .font(type_::LABEL)
                .color(t.text_secondary),
        );
    }
    for action in &state.plugins.extension_actions {
        let plugin = action.plugin.clone();
        let action_id = action.action.clone();
        let slash = action.slash.clone();
        let subtitle = if action.description.trim().is_empty() {
            action.slash.clone()
        } else {
            format!("{} · {}", action.slash, action.description.trim())
        };
        let button_key = format!("extension-action-{plugin}-{action_id}");
        let button_label = format!("Run {}", action.slash);
        list = list.child(
            col()
                .key(format!("extension-action-row-{plugin}-{action_id}"))
                .w_full()
                .gap(6.0)
                .padding(10.0)
                .radius(8.0)
                .fill(t.card)
                .child(text(subtitle).font(type_::BODY).color(t.text))
                .child(
                    el().key(button_key)
                        .role("button")
                        .label(button_label)
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text("Run action").font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            run_extension_action(s, &slash);
                        }),
                ),
        );
    }
    if state.plugins.install_open {
    list = list.child(
        text("Install plugin")
            .key("plugin-install-heading")
            .font(type_::LABEL)
            .color(t.text_secondary),
    );
    list = list.child(
        row()
            .key("plugin-install-row")
            .w_full()
            .gap(8.0)
            .child(
                text_input(&state.plugins.install_source, type_::BODY)
                    .key("plugin-install-source")
                    .label("Plugin source")
                    .placeholder("Local plugin folder or git source", t.text_secondary)
                    .color(t.text)
                    .grow(1.0)
                    .h(36.0)
                    .padding(8.0)
                    .radius(8.0)
                    .fill(t.control_off)
                    .on_edit(|s: &mut UiState| &mut s.plugins.install_source),
            )
            .child(
                el().key("plugin-install-preview")
                    .role("button")
                    .label("Preview plugin install")
                    .focusable(true)
                    .h(36.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text("Preview").font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| preview_plugin_install(s)),
            ),
    );
    if !state.plugins.install_summary.is_empty() {
        list = list.child(
            text(state.plugins.install_summary.clone())
                .key("plugin-install-plan")
                .font(type_::LABEL)
                .color(t.text),
        );
    }
    if !state.plugins.install_plan_id.is_empty() {
        list = list.child(
            el().key("plugin-install-apply")
                .role("button")
                .label("Install plugin plan")
                .focusable(true)
                .h(34.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Install plan").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, _tx: &mut Tx| apply_plugin_install(s)),
        );
    }
    if !state.plugins.install_status.is_empty() {
        list = list.child(
            text(state.plugins.install_status.clone())
                .key("plugin-install-status")
                .font(type_::LABEL)
                .color(t.text_secondary),
        );
    }
    }
    if state.plugins.official_open {
    list = list.child(
        text("Official plugin center")
            .key("official-plugins-heading")
            .font(type_::LABEL)
            .color(t.text_secondary),
    );
    list = list.child(
        row()
            .key("official-plugins-row")
            .w_full()
            .gap(8.0)
            .child(
                text_input(&state.plugins.official_source, type_::BODY)
                    .key("official-plugin-source")
                    .label("Official plugin source")
                    .placeholder("Signed index URL or offline repository directory", t.text_secondary)
                    .color(t.text)
                    .grow(1.0)
                    .h(36.0)
                    .padding(8.0)
                    .radius(8.0)
                    .fill(t.control_off)
                    .on_edit(|s: &mut UiState| &mut s.plugins.official_source),
            )
            .child(
                el().key("official-plugins-discover")
                    .role("button")
                    .label("Discover official plugins")
                    .focusable(true)
                    .h(36.0)
                    .px(10.0)
                    .center()
                    .radius(8.0)
                    .fill(t.control_off)
                    .child(text("Discover").font(type_::LABEL).color(t.text))
                    .on_press(|s: &mut UiState, _tx: &mut Tx| discover_official_plugins(s)),
            ),
    );
    for plugin in &state.plugins.official_plugins {
        let id = plugin.id.clone();
        let version = plugin.version.clone();
        let detail = format!(
            "{} {} · {}/{} · {}",
            plugin.name, plugin.version, plugin.platform, plugin.arch, plugin.description
        );
        list = list.child(
            row()
                .key(format!("official-plugin-row-{}", plugin.id))
                .w_full()
                .gap(8.0)
                .padding(8.0)
                .radius(8.0)
                .fill(t.card)
                .child(text(detail).font(type_::BODY).color(t.text).grow(1.0))
                .child(
                    el().key(format!("official-plugin-plan-{}", plugin.id))
                        .role("button")
                        .label(format!("Plan official plugin {}", plugin.id))
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text("Plan").font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            plan_official_plugin(s, &id, &version);
                        }),
                ),
        );
    }
    if !state.plugins.official_plan_summary.is_empty() {
        list = list.child(
            text(state.plugins.official_plan_summary.clone())
                .key("official-plan-summary")
                .font(type_::LABEL)
                .color(t.text),
        );
    }
    if !state.plugins.official_plan_id.is_empty() {
        list = list.child(
            el().key("official-plugin-install")
                .role("button")
                .label("Install official plugin plan")
                .focusable(true)
                .h(34.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Install official plan").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, _tx: &mut Tx| install_official_plugin(s)),
        );
    }
    if !state.plugins.official_status.is_empty() {
        list = list.child(
            text(state.plugins.official_status.clone())
                .key("official-plugin-status")
                .font(type_::LABEL)
                .color(t.text_secondary),
        );
    }
    }
    list
}

fn updater_view(state: &UiState, t: tok::Theme) -> El {
    let version = if state.updater.version.trim().is_empty() {
        "unknown"
    } else {
        state.updater.version.trim()
    };
    let mut surface = col()
        .key("updater-surface")
        .w_full()
        .gap(8.0)
        .padding(12.0)
        .radius(10.0)
        .fill(t.card)
        .child(
            text(format!("Version: {version}"))
                .key("updater-version")
                .font(type_::BODY)
                .color(t.text),
        )
        .child(
            text(format!("Status: {}", state.updater.status))
                .key("updater-status")
                .font(type_::BODY)
                .color(t.text),
        );
    if !state.updater.channel.trim().is_empty() {
        surface = surface.child(
            text(format!("Channel: {}", state.updater.channel.trim()))
                .key("updater-channel")
                .font(type_::BODY)
                .color(t.text),
        );
    }
    if !state.updater.latest.trim().is_empty() {
        surface = surface.child(
            text(format!("Latest: {}", state.updater.latest.trim()))
                .key("updater-latest")
                .font(type_::BODY)
                .color(t.text),
        );
    }
    let mut actions = row().w_full().gap(8.0).child(
        el().key("updater-check")
            .role("button")
            .label("Check for updates")
            .focusable(true)
            .h(32.0)
            .px(10.0)
            .center()
            .radius(8.0)
            .fill(t.control_off)
            .child(text("Check for updates").font(type_::LABEL).color(t.text))
            .on_press(|s: &mut UiState, _tx: &mut Tx| {
                check_update(s);
            }),
    );
    if state.updater.available {
        actions = actions.child(
            el().key("updater-install")
                .role("button")
                .label("Install update")
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Install update").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, _tx: &mut Tx| {
                    s.updater.pending_action = Some("install".into());
                    s.updater.status = "install-requested".into();
                    s.status = "Update install requested".into();
                }),
        );
    }
    surface.child(actions)
}

fn notifications_view(state: &UiState, t: tok::Theme) -> El {
    let mut list = col().key("notifications-surface").w_full().gap(8.0);
    for item in &state.notifications.items {
        let id = item.id.clone();
        let title = format!("{} — {}", item.title, item.body);
        let label = if item.read { "Dismissed" } else { "Dismiss" };
        list = list.child(
            row()
                .key(format!("notification-{}", item.id))
                .w_full()
                .gap(8.0)
                .padding(10.0)
                .radius(8.0)
                .fill(t.card)
                .child(
                    text(title)
                        .font(type_::BODY)
                        .color(t.text)
                        .grow(1.0)
                        .truncate(),
                )
                .child(
                    el().key(format!("notification-dismiss-{}", item.id))
                        .role("button")
                        .label(label)
                        .focusable(true)
                        .h(32.0)
                        .px(10.0)
                        .center()
                        .radius(8.0)
                        .fill(t.control_off)
                        .child(text(label).font(type_::LABEL).color(t.text))
                        .on_press(move |s: &mut UiState, _tx: &mut Tx| {
                            if let Some(target) =
                                s.notifications.items.iter_mut().find(|n| n.id == id)
                            {
                                target.read = true;
                                s.status = "Notification dismissed".into();
                            }
                        }),
                ),
        );
    }
    list.child(
        row().w_full().child(
            el().key("notifications-clear")
                .role("button")
                .label("Mark all read")
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Mark all read").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, _tx: &mut Tx| {
                    for item in &mut s.notifications.items {
                        item.read = true;
                    }
                    s.status = "All notifications read".into();
                }),
        ),
    )
}

fn crash_banner(state: &UiState, t: tok::Theme) -> El {
    let Some(message) = state.crash_recovery.pending.clone() else {
        return row().key("crash-banner-empty");
    };
    row()
        .key("crash-banner")
        .w_full()
        .gap(8.0)
        .padding(10.0)
        .radius(8.0)
        .fill(t.card)
        .child(text(message).font(type_::BODY).color(t.text).grow(1.0))
        .child(
            el().key("crash-recover")
                .role("button")
                .label("Recover")
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Recover").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, _tx: &mut Tx| {
                    s.crash_recovery.pending = None;
                    s.status = "Crash recovery resumed".into();
                }),
        )
        .child(
            el().key("crash-discard")
                .role("button")
                .label("Discard")
                .focusable(true)
                .h(32.0)
                .px(10.0)
                .center()
                .radius(8.0)
                .fill(t.control_off)
                .child(text("Discard").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, _tx: &mut Tx| {
                    s.crash_recovery.pending = None;
                    s.status = "Crash recovery discarded".into();
                }),
        )
}

pub fn view(state: &UiState, cx: &mut Cx<UiState>) -> El {
    cx.press_on_return();
    let dark = cx.system_dark();
    let t = tok::theme(dark);
    let k = Kit::neutral(dark);
    let content = match state.surface {
        Surface::Chat => chat_view(state, t, k),
        Surface::Diff => diff_view(state, t),
        Surface::Terminal => terminal_view(state, t),
        Surface::Settings => settings_view(state, t),
        Surface::Plugins => plugins_view(state, t),
        Surface::Updater => updater_view(state, t),
        Surface::Notifications => notifications_view(state, t),
    };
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
    let running = state
        .workbench
        .active_session()
        .and_then(|id| state.workbench.session(id))
        .is_some_and(|session| session.running);
    let mut composer_row = row().w_full().gap(8.0).child(composer);
    if running {
        composer_row = composer_row.child(
            el()
                .key("stop-turn")
                .role("button")
                .label("Stop")
                .focusable(true)
                .h(48.0)
                .px(14.0)
                .center()
                .radius(12.0)
                .fill(t.card)
                .child(text("Stop").font(type_::LABEL).color(t.text))
                .on_press(|s: &mut UiState, tx: &mut Tx| stop_active(s, tx)),
        );
    }
    composer_row = composer_row.child(send);
    col()
        .w_full()
        .h_full()
        .padding(16.0)
        .gap(8.0)
        .fill(t.bg)
        .child(header(state, t))
        .child(navigation(state, t))
        .child(service_banner(state, t))
        .child(crash_banner(state, t))
        .child(content)
        .child(composer_row)
}

pub fn spec() -> AppSpec<UiState> {
    AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, view)
}

pub fn start() {
    #[cfg(target_arch = "wasm32")]
    {
        let app = rune::App::new(spec());
        let handle = app.handle();
        app.on_ready(move |_| {
            let handle = handle.clone();
            web_bridge::start(handle);
        })
        .run();
    }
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
        rt.update(|s, _tx| s.composer.text = "draft a".into());
        rt.frame(1.0 / 60.0);
        click(&mut rt, "session-s-b");
        assert_eq!(rt.state.workbench.active_session(), Some("s-b"));
        rt.update(|s, _tx| s.composer.text = "draft b".into());
        rt.frame(1.0 / 60.0);
        click(&mut rt, "session-s-a");
        assert_eq!(rt.state.composer.text, "draft a");
        click(&mut rt, "session-s-b");
        assert_eq!(rt.state.composer.text, "draft b");
    }

    #[test]
    fn send_clears_composer_and_queues_draft() {
        let mut rt = runtime(seeded());
        rt.update(|s, _tx| s.composer.text = "hello from rust".into());
        rt.frame(1.0 / 60.0);
        click(&mut rt, "send");
        assert_eq!(rt.state.submitted, vec!["hello from rust".to_string()]);
        assert!(rt.state.composer.text.is_empty());
        assert_eq!(rt.state.workbench.draft("s-a"), "");
    }


    #[test]
    fn ask_prompt_options_select_and_submit() {
        let raw = r#"{"kind":"ask_request","sessionId":"s-a","seq":5,"promptId":"ask-1","turnId":"turn-1","runtimeEpoch":"epoch-1","promptKind":"ask","ask":{"id":"ask-1","questions":[{"id":"q1","header":"Bucket","prompt":"Where should notes go?","multi":true,"options":[{"label":"Guides","description":"Guides bucket"},{"label":"Archive"}]}]}}"#;
        let event: EventwireEvent = serde_json::from_str(raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&event);
        let mut rt = runtime(state);
        assert!(rt.find("ask-card").is_some());
        assert!(rt.find("ask-option-0-0").is_some());
        assert!(rt.find("ask-submit").is_some());
        click(&mut rt, "ask-option-0-0");
        click(&mut rt, "ask-option-0-1");
        let ask = rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_ask.clone())
            .expect("pending ask");
        assert_eq!(ask.selected[0], vec!["Guides".to_string(), "Archive".to_string()]);
        let answers = ask_answers_json(&ask);
        assert!(answers.contains("\"questionId\":\"q1\""));
        assert!(answers.contains("Guides") && answers.contains("Archive"));
        click(&mut rt, "ask-submit");
        assert!(rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_ask.as_ref())
            .is_none());
        assert_eq!(rt.state.status, "Answer submitted");
    }



    fn mcp_field_index(state: &UiState, key: &str) -> usize {
        state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .and_then(|mcp| mcp.fields.iter().position(|field| field.key == key))
            .unwrap_or_else(|| panic!("missing MCP field {key}"))
    }

    #[test]
    fn mcp_interaction_form_options_validate_and_submit() {
        let raw = r#"{"kind":"mcp_interaction","sessionId":"s-a","seq":7,"promptId":"mcp-1","turnId":"turn-1","runtimeEpoch":"epoch-1","promptKind":"mcp","mcpInteraction":{"id":"mcp-1","server":"docs","mode":"form","message":"Save metadata?","requestedSchema":{"type":"object","properties":{"title":{"type":"string","title":"Title"},"count":{"type":"integer","title":"Count","minimum":1},"archived":{"type":"boolean","title":"Archived","default":false},"bucket":{"type":"string","title":"Bucket","oneOf":[{"const":"guides","title":"Guides"},{"const":"archive","title":"Archive"}]},"tags":{"type":"array","title":"Tags","items":{"anyOf":[{"const":"a","title":"A"},{"const":"b","title":"B"}]}}},"required":["title","bucket"]}}}"#;
        let event: EventwireEvent = serde_json::from_str(raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&event);
        sync_mcp_inputs(&mut state, "s-a");
        let mut rt = runtime(state);
        assert!(rt.find("mcp-card").is_some());
        assert!(rt.find("mcp-submit").is_some());
        assert!(rt.find("mcp-decline").is_some());
        assert!(rt.find("mcp-cancel").is_some());

        // Submitting the untouched form must fail closed on required fields.
        click(&mut rt, "mcp-submit");
        assert!(rt.state.status.contains("required"));
        assert!(rt.state.mcp_error.contains("required"));
        assert!(rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .is_some());

        let archived = mcp_field_index(&rt.state, "archived");
        mcp_field_index(&rt.state, "bucket");
        let count = mcp_field_index(&rt.state, "count");
        let title = mcp_field_index(&rt.state, "title");
        let title_key = format!("mcp-input-title-{title}");
        let count_key = format!("mcp-input-count-{count}");
        assert!(rt.find(&title_key).is_some());
        assert!(rt.find(&count_key).is_some());
        click(&mut rt, &format!("mcp-bool-archived-{archived}"));
        click(&mut rt, "mcp-enum-bucket-1");
        click(&mut rt, "mcp-multi-tags-0");
        rt.update(|s, _tx| {
            mcp_input_mut(s, "s-a", "title").text = "Notes".into();
            mcp_input_mut(s, "s-a", "count").text = "2".into();
            s.mcp_error.clear();
        });
        rt.frame(1.0 / 60.0);
        let mcp = rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.clone())
            .expect("pending MCP interaction");
        let content = mcp_with_inputs(&rt.state, "s-a", &mcp)
            .answer_content()
            .expect("valid MCP form");
        assert_eq!(content["title"], "Notes");
        assert_eq!(content["count"], 2);
        assert_eq!(content["archived"], true);
        assert_eq!(content["bucket"], "archive");
        assert_eq!(content["tags"], serde_json::json!(["a"]));
        click(&mut rt, "mcp-submit");
        assert!(rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .is_none());
        assert_eq!(rt.state.status, "MCP interaction accepted");
    }

    #[test]
    fn mcp_interaction_url_and_unsupported_schema_paths_fail_closed() {
        let url_raw = r#"{"kind":"mcp_interaction","sessionId":"s-a","seq":8,"promptId":"mcp-url","turnId":"turn-2","runtimeEpoch":"epoch-1","promptKind":"mcp","mcpInteraction":{"id":"mcp-url","server":"github","mode":"url","message":"Authorize the app","url":"https://example.com/authorize?state=1"}}"#;
        let url_event: EventwireEvent = serde_json::from_str(url_raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&url_event);
        let mut rt = runtime(state);
        assert!(rt.find("mcp-card").is_some());
        click(&mut rt, "mcp-decline");
        assert_eq!(rt.state.status, "MCP interaction declined");
        assert!(rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .is_none());

        let unsupported_raw = r#"{"kind":"mcp_interaction","sessionId":"s-a","seq":9,"promptId":"mcp-bad","turnId":"turn-3","runtimeEpoch":"epoch-1","promptKind":"mcp","mcpInteraction":{"id":"mcp-bad","server":"docs","mode":"form","message":"Legacy enum form","requestedSchema":{"type":"object","properties":{"kind":{"type":"string","enum":["a","b"]}}}}}"#;
        let unsupported_event: EventwireEvent = serde_json::from_str(unsupported_raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&unsupported_event);
        sync_mcp_inputs(&mut state, "s-a");
        let mut rt = runtime(state);
        assert!(rt.find("mcp-card").is_some());
        click(&mut rt, "mcp-submit");
        assert!(rt.state.status.contains("unsupported"));
        assert!(rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .is_some());
        click(&mut rt, "mcp-cancel");
        assert_eq!(rt.state.status, "MCP interaction cancelled");
        assert!(rt
            .state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .is_none());

        let mut state = seeded();
        state.workbench.apply_event(&url_event);
        let answered: EventwireEvent = serde_json::from_str(
            r#"{"kind":"prompt_answered","sessionId":"s-a","seq":10,"promptId":"mcp-url","interactionState":"cancelled"}"#,
        )
        .unwrap();
        state.workbench.apply_event(&answered);
        assert!(state
            .workbench
            .session("s-a")
            .and_then(|session| session.pending_mcp.as_ref())
            .is_none());
    }

    #[test]
    fn extension_card_renders_and_invokes_declared_action() {
        let raw = r#"{"kind":"extension_surface","sessionId":"s-a","seq":6,"extension":{"pluginId":"alpha","surfaceId":"card-1","generation":2,"kind":"card","card":{"title":"Alpha status","markdown":"Ready to review","fields":[{"key":"mode","value":"safe"}],"actions":[{"actionId":"refresh","label":"Refresh"}]}}}"#;
        let event: EventwireEvent = serde_json::from_str(raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&event);
        let mut rt = runtime(state);
        assert!(rt.find("extension-card-card-1").is_some());
        assert!(rt.find("extension-card-action-card-1-refresh").is_some());
        click(&mut rt, "extension-card-action-card-1-refresh");
        assert_eq!(rt.state.status, "Card action refresh requested");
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

    #[test]
    fn panel_items_cycle_buckets_and_action_args_carry_assignments() {
        let raw = r#"{"kind":"extension_surface","sessionId":"s-a","seq":4,"extension":{"pluginId":"docs-organizer","surfaceId":"p1","generation":2,"kind":"panel","panel":{"title":"Organize","draggable":true,"buckets":[{"id":"guides","label":"Guides"},{"id":"reference","label":"Reference"},{"id":"archive","label":"Archive"}],"items":[{"id":"docs/intro.md","label":"intro.md","bucket":"guides"},{"id":"misc/notes.md","label":"notes.md","bucket":"archive"}],"actions":[{"actionId":"apply","label":"Apply"},{"actionId":"cancel","label":"Cancel"}]}}}"#;
        let event: EventwireEvent = serde_json::from_str(raw).unwrap();
        let mut state = seeded();
        state.workbench.apply_event(&event);
        let mut rt = runtime(state);
        assert!(rt.find("panel-card-p1").is_some());
        assert!(rt.find("panel-action-p1-cancel").is_some());
        click(&mut rt, "panel-item-p1-1");
        let session = rt.state.workbench.session("s-a").unwrap();
        let panel = session.panels.get("docs-organizer:p1").unwrap();
        assert_eq!(
            panel.assignments.get("misc/notes.md").map(String::as_str),
            Some("guides")
        );
        let args = panel_action_args_for(&rt.state, "s-a", "docs-organizer:p1").unwrap();
        let parsed: serde_json::Value = serde_json::from_str(&args).unwrap();
        assert_eq!(parsed["surfaceId"], "p1");
        let items: Vec<serde_json::Value> =
            serde_json::from_str(parsed["items"].as_str().unwrap()).unwrap();
        assert_eq!(items[1]["id"], "misc/notes.md");
        assert_eq!(items[1]["bucket"], "guides");
        click(&mut rt, "panel-action-p1-cancel");
        assert_eq!(rt.state.panel_assignment.as_deref(), Some("cancel"));
        assert!(rt.state.status.contains("cancel"));
    }

    #[test]
    fn mcp_servers_render_and_toggle_through_plugins_page() {
        let mut state = seeded();
        state.plugins.servers = vec![McpServerItem {
            name: "wp14elicit".into(),
            transport: "stdio".into(),
            status: "connected".into(),
            enabled: true,
            tools: 3,
            error: String::new(),
            configured: true,
            command: "/usr/bin/python3".into(),
            args: vec!["server.py".into()],
            url: String::new(),
            auth_status: String::new(),
            auth_url: String::new(),
            auth_configured: false,
            env_keys: Vec::new(),
            header_keys: Vec::new(),
            tool_list: Vec::new(),
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        assert!(rt.find("mcp-servers-heading").is_some());
        assert!(rt.find("mcp-server-row-wp14elicit").is_some());
        assert!(rt.find("mcp-server-toggle-wp14elicit").is_some());
        click(&mut rt, "mcp-server-toggle-wp14elicit");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-toggle:wp14elicit:false")
        );
        assert!(!rt.state.plugins.servers[0].enabled);
        assert_eq!(rt.state.status, "MCP server wp14elicit disabled");
        click(&mut rt, "mcp-server-toggle-wp14elicit");
        assert!(rt.state.plugins.servers[0].enabled);
        assert_eq!(rt.state.status, "MCP server wp14elicit enabled");
    }

    #[test]
    fn mcp_servers_reconnect_and_confirm_remove() {
        let mut state = seeded();
        state.plugins.servers = vec![McpServerItem {
            name: "wp14elicit".into(),
            transport: "stdio".into(),
            status: "connected".into(),
            enabled: true,
            tools: 3,
            error: String::new(),
            configured: true,
            command: "/usr/bin/python3".into(),
            args: vec!["server.py".into()],
            url: String::new(),
            auth_status: String::new(),
            auth_url: String::new(),
            auth_configured: false,
            env_keys: Vec::new(),
            header_keys: Vec::new(),
            tool_list: Vec::new(),
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        click(&mut rt, "mcp-server-reconnect-wp14elicit");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-reconnect:wp14elicit")
        );
        assert_eq!(rt.state.status, "MCP server wp14elicit reconnect requested");
        click(&mut rt, "mcp-server-remove-wp14elicit");
        assert_eq!(rt.state.mcp_remove_confirm, "wp14elicit");
        assert_eq!(rt.state.plugins.servers.len(), 1);
        assert!(rt.find("mcp-server-cancel-remove-wp14elicit").is_some());
        click(&mut rt, "mcp-server-cancel-remove-wp14elicit");
        assert!(rt.state.mcp_remove_confirm.is_empty());
        assert_eq!(rt.state.status, "MCP server removal cancelled");
        click(&mut rt, "mcp-server-reconnect-wp14elicit");
        click(&mut rt, "mcp-server-remove-wp14elicit");
        assert_eq!(rt.state.mcp_remove_confirm, "wp14elicit");
        click(&mut rt, "mcp-server-remove-wp14elicit");
        assert!(rt.find("mcp-server-row-wp14elicit").is_none());
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-remove:wp14elicit")
        );
        assert_eq!(rt.state.status, "MCP server wp14elicit remove requested");
    }

    #[test]
    fn mcp_add_form_validates_and_creates_server_locally() {
        let mut rt = runtime(seeded());
        click(&mut rt, "nav-plugins");
        assert!(rt.find("mcp-add-form").is_none());
        click(&mut rt, "mcp-add-toggle");
        assert!(rt.find("mcp-add-form").is_some());
        click(&mut rt, "mcp-add-submit");
        assert_eq!(rt.state.status, "MCP server name is required");
        rt.state.mcp_add_name = TextEdit::new("wp14added");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(rt.state.status, "MCP server command is required");
        rt.state.mcp_add_transport = TextEdit::new("grpc");
        rt.state.mcp_add_command = TextEdit::new("/usr/bin/python3");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(rt.state.status, "Unsupported MCP transport: grpc");
        rt.state.mcp_add_transport = TextEdit::new("stdio");
        rt.state.mcp_add_args = TextEdit::new("-u server.py");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-add:wp14added")
        );
        assert_eq!(rt.state.status, "MCP server wp14added add requested");
        assert!(rt.state.plugins.servers.iter().any(|server| server.name == "wp14added"));
        assert!(!rt.state.mcp_add_open);
        assert!(rt.state.mcp_add_name.text.is_empty());
        click(&mut rt, "mcp-add-toggle");
        rt.state.mcp_add_name = TextEdit::new("bad");
        rt.state.mcp_add_url = TextEdit::new("https://example.test/mcp");
        rt.state.mcp_add_transport = TextEdit::new("http");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-add:bad")
        );
        assert!(rt.state.plugins.servers.iter().any(|server| server.name == "bad"));
        assert_eq!(parse_mcp_add_args("[\"-u\", \"server.py\"]"), vec!["-u", "server.py"]);
        assert_eq!(parse_mcp_add_args("-u server.py"), vec!["-u", "server.py"]);
    }

    #[test]
    fn mcp_env_headers_json_validation_and_keys_locally() {
        let mut rt = runtime(seeded());
        click(&mut rt, "nav-plugins");
        click(&mut rt, "mcp-add-toggle");
        rt.state.mcp_add_name = TextEdit::new("wp14env");
        rt.state.mcp_add_command = TextEdit::new("/usr/bin/python3");
        rt.state.mcp_add_env = TextEdit::new("[]");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(rt.state.status, "MCP server env must be a JSON object of string values");
        rt.state.mcp_add_env = TextEdit::new(r#"{"API_KEY":"one"}"#);
        rt.state.mcp_add_headers = TextEdit::new(r#"{"Authorization":"Bearer token"}"#);
        click(&mut rt, "mcp-add-submit");
        let server = rt
            .state
            .plugins
            .servers
            .iter()
            .find(|server| server.name == "wp14env")
            .expect("added server");
        assert_eq!(server.env_keys, vec!["API_KEY".to_string()]);
        assert_eq!(server.header_keys, vec!["Authorization".to_string()]);
        assert!(rt.find("mcp-server-row-wp14env").is_some());
    }

    #[test]
    fn mcp_marketplace_renders_and_installs_locally() {
        let mut state = seeded();
        state.plugins.marketplace = vec![
            McpMarketplaceItem {
                name: "io.example/wp14market".into(),
                suggested_name: "wp14market".into(),
                title: "WP14 Market".into(),
                description: "Fixture server".into(),
                version: "1.0.0".into(),
                repository_url: String::new(),
                installable: true,
                unavailable_reason: String::new(),
                transport: "stdio".into(),
                command: "/usr/bin/python3".into(),
                args: vec!["server.py".into()],
                url: String::new(),
            },
            McpMarketplaceItem {
                name: "io.example/needs-secret".into(),
                suggested_name: "needs-secret".into(),
                title: String::new(),
                description: String::new(),
                version: String::new(),
                repository_url: String::new(),
                installable: false,
                unavailable_reason: "requires environment variables".into(),
                transport: "stdio".into(),
                command: String::new(),
                args: Vec::new(),
                url: String::new(),
            },
        ];
        state.plugins.marketplace_warning = "offline cache".into();
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        assert!(rt.find("mcp-marketplace").is_none());
        click(&mut rt, "mcp-marketplace-toggle");
        assert!(rt.find("mcp-marketplace").is_some());
        assert!(rt.find("mcp-marketplace-warning").is_some());
        assert!(rt.find("mcp-marketplace-row-io.example/wp14market").is_some());
        assert!(rt.find("mcp-marketplace-install-wp14market").is_some());
        assert!(rt.find("mcp-marketplace-reason-io.example/needs-secret").is_some());
        click(&mut rt, "mcp-marketplace-install-wp14market");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-add:wp14market")
        );
        assert_eq!(rt.state.status, "MCP server wp14market add requested");
        let server = rt
            .state
            .plugins
            .servers
            .iter()
            .find(|server| server.name == "wp14market")
            .expect("marketplace server");
        assert_eq!(server.command, "/usr/bin/python3");
        assert_eq!(server.args, vec!["server.py"]);
        assert!(!rt.state.plugins.marketplace_open);
    }

    #[test]
    fn mcp_edit_form_prefills_and_updates_locally() {
        let mut state = seeded();
        state.plugins.servers = vec![McpServerItem {
            name: "wp14added".into(),
            transport: "stdio".into(),
            status: "connected".into(),
            enabled: true,
            tools: 3,
            error: String::new(),
            configured: true,
            command: "/usr/bin/python3".into(),
            args: vec!["-u".into(), "server.py".into()],
            url: String::new(),
            auth_status: String::new(),
            auth_url: String::new(),
            auth_configured: false,
            env_keys: Vec::new(),
            header_keys: Vec::new(),
            tool_list: Vec::new(),
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        click(&mut rt, "mcp-server-edit-wp14added");
        assert_eq!(rt.state.mcp_edit_name, "wp14added");
        assert!(rt.state.mcp_add_open);
        assert_eq!(rt.state.mcp_add_name.text, "wp14added");
        assert_eq!(rt.state.mcp_add_command.text, "/usr/bin/python3");
        assert_eq!(rt.state.mcp_add_args.text, "[\"-u\",\"server.py\"]");
        assert_eq!(rt.state.status, "Editing MCP server wp14added");
        rt.state.mcp_add_name = TextEdit::new("renamed");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(
            rt.state.status,
            "Renaming MCP servers is not supported; remove and add a new server"
        );
        rt.state.mcp_add_name = TextEdit::new("wp14added");
        rt.state.mcp_add_args = TextEdit::new("-u server2.py");
        click(&mut rt, "mcp-add-submit");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-update:wp14added")
        );
        assert_eq!(rt.state.status, "MCP server wp14added update requested");
        assert!(!rt.state.mcp_add_open);
        assert!(rt.state.mcp_edit_name.is_empty());
        assert_eq!(
            rt.state.plugins.servers[0].args,
            vec!["-u".to_string(), "server2.py".to_string()]
        );
        click(&mut rt, "mcp-server-edit-wp14added");
        assert_eq!(rt.state.mcp_edit_name, "wp14added");
        click(&mut rt, "mcp-add-cancel");
        assert!(rt.state.mcp_edit_name.is_empty());
        assert!(!rt.state.mcp_add_open);
    }

    #[test]
    fn mcp_server_tools_details_toggle_locally() {
        let mut state = seeded();
        state.plugins.servers = vec![McpServerItem {
            name: "wp14added".into(),
            transport: "stdio".into(),
            status: "connected".into(),
            enabled: true,
            tools: 2,
            error: String::new(),
            configured: true,
            command: "/usr/bin/python3".into(),
            args: Vec::new(),
            url: String::new(),
            auth_status: String::new(),
            auth_url: String::new(),
            auth_configured: false,
            env_keys: Vec::new(),
            header_keys: Vec::new(),
            tool_list: vec![
                McpToolItem {
                    name: "ask_metadata".into(),
                    description: "Ask the user for document metadata".into(),
                    read_only: true,
                    destructive: false,
                    schema_error: String::new(),
                },
                McpToolItem {
                    name: "write_doc".into(),
                    description: "Write a document".into(),
                    read_only: false,
                    destructive: true,
                    schema_error: "bad schema".into(),
                },
            ],
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        assert!(rt.find("mcp-server-tools-wp14added").is_some());
        assert!(rt.find("mcp-server-tools-list-wp14added").is_none());
        click(&mut rt, "mcp-server-tools-wp14added");
        assert_eq!(rt.state.mcp_tools_open, "wp14added");
        assert!(rt.find("mcp-server-tools-list-wp14added").is_some());
        assert!(rt.find("mcp-server-tool-wp14added-0").is_some());
        assert!(rt.find("mcp-server-tool-wp14added-1").is_some());
        assert_eq!(rt.state.status, "Showing tools for MCP server wp14added");
        click(&mut rt, "mcp-server-tools-wp14added");
        assert!(rt.state.mcp_tools_open.is_empty());
        assert!(rt.find("mcp-server-tools-list-wp14added").is_none());
        assert_eq!(rt.state.status, "Hid tools for MCP server wp14added");
    }

    #[test]
    fn mcp_authentication_actions_update_locally() {
        let mut state = seeded();
        state.plugins.servers = vec![McpServerItem {
            name: "wp14auth".into(),
            transport: "http".into(),
            status: "failed".into(),
            enabled: true,
            tools: 0,
            error: "401 unauthorized".into(),
            configured: true,
            command: String::new(),
            args: Vec::new(),
            url: "http://127.0.0.1:8787/mcp".into(),
            auth_status: "required".into(),
            auth_url: "http://127.0.0.1:8787/mcp".into(),
            auth_configured: true,
            env_keys: Vec::new(),
            header_keys: Vec::new(),
            tool_list: Vec::new(),
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        assert!(rt.find("mcp-server-auth-wp14auth").is_some());
        assert!(rt.find("mcp-server-clear-auth-wp14auth").is_some());
        click(&mut rt, "mcp-server-auth-wp14auth");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-auth:wp14auth")
        );
        assert_eq!(rt.state.status, "MCP server wp14auth authentication requested");
        assert!(rt.state.plugins.servers[0].auth_status.is_empty());
        assert!(rt.find("mcp-server-auth-wp14auth").is_none());
        click(&mut rt, "mcp-server-clear-auth-wp14auth");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("mcp-clear-auth:wp14auth")
        );
        assert_eq!(rt.state.status, "MCP server wp14auth authentication cleared");
        assert!(!rt.state.plugins.servers[0].auth_configured);
        assert!(!mcp_can_clear_auth(&rt.state.plugins.servers[0]) || rt.state.plugins.servers[0].transport == "http");
    }

    #[test]
    fn diff_terminal_and_settings_paths_are_interactive() {
        let mut rt = runtime(seeded());
        click(&mut rt, "nav-diff");
        assert_eq!(rt.state.surface, Surface::Diff);
        assert!(rt.find("diff-surface").is_some());
        assert_eq!(
            rt.state.diff.files[rt.state.diff.selected].path,
            "docs/summary.md"
        );
        click(&mut rt, "nav-terminal");
        assert_eq!(rt.state.surface, Surface::Terminal);
        assert!(rt.find("terminal-line-0").is_some());
        click(&mut rt, "terminal-clear");
        assert!(
            rt.state.terminal.tabs[rt.state.terminal.active]
                .lines
                .is_empty()
        );
        click(&mut rt, "nav-settings");
        assert_eq!(rt.state.surface, Surface::Settings);
        click(&mut rt, "settings-model-next");
        assert_eq!(rt.state.settings.model, "deepseek-pro");
        click(&mut rt, "settings-approval-cycle");
        assert_eq!(rt.state.settings.approval_mode, "danger-full-access");
        click(&mut rt, "settings-theme-cycle");
        assert_eq!(rt.state.settings.theme, "dark");
        assert_eq!(rt.state.settings.saved_revision, 3);
    }

    #[test]
    fn plugin_updater_notifications_tray_and_crash_recovery_are_interactive() {
        let mut rt = runtime(seeded());
        assert!(rt.find("crash-banner").is_some());
        click(&mut rt, "crash-recover");
        assert!(rt.state.crash_recovery.pending.is_none());
        click(&mut rt, "tray-toggle");
        assert!(!rt.state.tray.visible);
        assert_eq!(rt.state.tray.last_action.as_deref(), Some("tray:false"));
        click(&mut rt, "nav-plugins");
        assert_eq!(rt.state.surface, Surface::Plugins);
        click(&mut rt, "plugin-toggle-docs-organizer");
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("toggle:docs-organizer:false")
        );
        click(&mut rt, "nav-updater");
        click(&mut rt, "updater-check");
        assert_eq!(rt.state.updater.pending_action.as_deref(), Some("check"));
        assert_eq!(rt.state.updater.status, "checking");
        click(&mut rt, "nav-notifications");
        click(&mut rt, "notification-dismiss-n1");
        assert!(rt.state.notifications.items[0].read);
        click(&mut rt, "notifications-clear");
        assert!(rt.state.notifications.items.iter().all(|n| n.read));
    }

    #[test]
    fn official_module_actions_toggle_and_confirm_uninstall() {
        let mut state = seeded();
        state.plugins.modules = vec![
            ModuleItem {
                id: "coding".into(),
                installed: true,
                enabled: true,
                source: "builtin".into(),
            },
            ModuleItem {
                id: "browser".into(),
                installed: true,
                enabled: true,
                source: "plugincenter:official/browser".into(),
            },
        ];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        assert!(
            rt.state
                .plugins
                .modules
                .iter()
                .find(|module| module.id == "browser")
                .unwrap()
                .enabled
        );
        click(&mut rt, "module-toggle-browser");
        assert!(
            !rt.state
                .plugins
                .modules
                .iter()
                .find(|module| module.id == "browser")
                .unwrap()
                .enabled
        );
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("module-toggle:browser:false")
        );
        assert_eq!(rt.state.status, "Module browser disable requested");
        click(&mut rt, "module-remove-browser");
        assert_eq!(rt.state.module_remove_confirm, "browser");
        assert_eq!(rt.state.plugins.modules.len(), 2);
        assert!(rt.find("module-cancel-remove-browser").is_some());
        click(&mut rt, "module-cancel-remove-browser");
        assert!(rt.state.module_remove_confirm.is_empty());
        click(&mut rt, "module-remove-browser");
        click(&mut rt, "module-remove-browser");
        assert!(
            rt.state
                .plugins
                .modules
                .iter()
                .all(|module| module.id != "browser")
        );
        assert_eq!(
            rt.state.plugins.pending_action.as_deref(),
            Some("module-remove:browser")
        );
        assert_eq!(rt.state.status, "Module browser remove requested");
        assert!(!rt.state.plugins.modules.iter().any(|module| module.id == "coding" && !module.enabled));
    }

    #[test]
    fn extension_actions_render_and_invoke_locally() {
        let mut state = seeded();
        state.plugins.extension_actions = vec![ExtensionActionItem {
            plugin: "docs-organizer".into(),
            action: "organize".into(),
            slash: "/docs-organizer:organize".into(),
            description: "Organize documents".into(),
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        assert!(rt.find("extension-actions-heading").is_some());
        assert!(rt.find("extension-action-docs-organizer-organize").is_some());
        click(&mut rt, "extension-action-docs-organizer-organize");
        assert_eq!(
            rt.state.panel_assignment.as_deref(),
            Some("/docs-organizer:organize")
        );
        assert_eq!(
            rt.state.status,
            "Extension action /docs-organizer:organize requested"
        );
    }

    #[test]
    fn plugin_remove_requires_confirmation_and_updates_locally() {
        let mut rt = runtime(seeded());
        click(&mut rt, "nav-plugins");
        click(&mut rt, "plugin-remove-docs-organizer");
        assert_eq!(rt.state.plugin_remove_confirm, "docs-organizer");
        assert_eq!(rt.state.status, "Confirm remove plugin docs-organizer");
        assert!(rt.state.plugins.items.iter().any(|item| item.id == "docs-organizer"));
        click(&mut rt, "plugin-remove-docs-organizer");
        assert!(rt.state.plugins.items.iter().all(|item| item.id != "docs-organizer"));
        assert_eq!(rt.state.plugins.pending_action.as_deref(), Some("plugin-remove:docs-organizer"));
        assert_eq!(rt.state.status, "Plugin docs-organizer remove requested");
        assert!(rt.state.plugin_remove_confirm.is_empty());
    }

    #[test]
    fn official_plugin_center_plans_and_installs_locally() {
        let mut state = seeded();
        state.plugins.official_open = true;
        state.plugins.official_source = TextEdit::new("/tmp/official-repo");
        state.plugins.official_plugins = vec![OfficialPluginItem {
            id: "official/demo".into(),
            name: "official-demo".into(),
            version: "1.0.0".into(),
            description: "Demo".into(),
            platform: "darwin".into(),
            arch: "arm64".into(),
        }];
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        click(&mut rt, "official-plugins-discover");
        assert_eq!(rt.state.plugins.official_status, "Official plugin discovery requested");
        click(&mut rt, "official-plugin-plan-official/demo");
        assert_eq!(rt.state.plugins.official_plan_id, "local-official-plan");
        assert_eq!(rt.state.plugins.official_status, "Official plugin plan requested");
        assert_eq!(rt.state.plugins.official_selected_id, "official/demo");
        click(&mut rt, "official-plugin-install");
        assert_eq!(rt.state.plugins.official_status, "Official plugin install requested");
    }

    #[test]
    fn plugin_install_preview_and_apply_update_locally() {
        let mut state = seeded();
        state.plugins.install_source = TextEdit::new("/tmp/local-plugin");
        let mut rt = runtime(state);
        click(&mut rt, "nav-plugins");
        click(&mut rt, "plugin-install-toggle");
        click(&mut rt, "plugin-install-preview");
        assert_eq!(rt.state.plugins.install_plan_id, "local-plan");
        assert_eq!(rt.state.plugins.install_status, "Plugin install preview requested");
        assert!(rt.find("plugin-install-plan").is_some());
        click(&mut rt, "plugin-install-apply");
        assert_eq!(rt.state.plugins.install_status, "Plugin install requested");
    }

    #[test]
    fn stop_button_appears_while_running_and_stops_local_turn() {
        let mut state = seeded();
        let started: EventwireEvent = serde_json::from_str(
            r#"{"kind":"turn_started","sessionId":"s-a","seq":4,"status":"in_progress"}"#,
        )
        .unwrap();
        state.workbench.apply_event(&started);
        assert!(state.workbench.session("s-a").unwrap().running);
        let mut rt = runtime(state);
        assert!(rt.find("stop-turn").is_some());
        click(&mut rt, "stop-turn");
        let session = rt.state.workbench.session("s-a").unwrap();
        assert!(!session.running);
        assert!(rt.find("stop-turn").is_none());
        assert!(session.messages.iter().any(|m| m.text == "Turn stopped"));
        assert_eq!(rt.state.status, "Stopped");
    }

    #[test]
    fn tool_cards_render_arguments_output_and_blocked_state() {
        let mut state = UiState::default();
        state.workbench.select_session("s-a");
        for raw in [
            r#"{"kind":"tool_dispatch","sessionId":"s-a","seq":1,"tool":{"id":"call-1","name":"write_file","args":"{\"path\":\"a.txt\"}","todos":[],"readOnly":false,"runState":"pending"}}"#,
            r#"{"kind":"tool_started","sessionId":"s-a","seq":2,"tool":{"id":"call-1","name":"write_file","todos":[],"readOnly":false,"runState":"started"}}"#,
            r#"{"kind":"tool_result","sessionId":"s-a","seq":3,"tool":{"id":"call-1","name":"write_file","args":"{\"path\":\"a.txt\"}","todos":[],"readOnly":false,"runState":"completed","output":"wrote 5 bytes","durationMs":12}}"#,
            r#"{"kind":"tool_result","sessionId":"s-a","seq":4,"tool":{"id":"call-2","name":"write_file","args":"{\"path\":\"b.txt\"}","todos":[],"readOnly":false,"runState":"not_started","output":"blocked: declined","err":"blocked by permission policy"}}"#,
        ] {
            let event: EventwireEvent = serde_json::from_str(raw).unwrap();
            state.workbench.apply_event(&event);
        }
        let cards: Vec<ToolCard> = state
            .workbench
            .session("s-a")
            .unwrap()
            .messages
            .iter()
            .filter_map(|message| message.tool.clone())
            .collect();
        assert_eq!(cards.len(), 2);
        assert_eq!(cards[0].status, "completed");
        assert_eq!(cards[0].output, "wrote 5 bytes");
        assert!(cards[0].args.contains("a.txt"));
        assert_eq!(cards[0].duration_ms, Some(12));
        assert_eq!(cards[1].status, "blocked");
        assert_eq!(cards[1].error, "blocked by permission policy");
        let mut rt = runtime(state);
        assert!(rt.find("tool-card-0").is_some());
        assert!(rt.find("tool-card-output-0").is_some());
        assert!(rt.find("tool-card-error-1").is_some());
    }

    #[test]
    fn new_session_button_requires_connected_service_locally() {
        let state = seeded();
        let mut rt = runtime(state);
        assert!(rt.find("new-session").is_some());
        click(&mut rt, "new-session");
        assert_eq!(rt.state.status, "New session requires the connected service");
        assert_eq!(rt.state.workbench.active_session(), Some("s-a"));
    }

    #[test]
    fn turn_done_surfaces_failure_and_cancellation_notices() {
        for (raw, expected) in [
            (
                r#"{"kind":"turn_done","sessionId":"s-a","seq":4,"status":"failed","err":"mock provider failure"}"#,
                "Turn failed: mock provider failure",
            ),
            (
                r#"{"kind":"turn_done","sessionId":"s-a","seq":4,"status":"interrupted"}"#,
                "Turn stopped",
            ),
        ] {
            let mut state = seeded();
            let event: EventwireEvent = serde_json::from_str(raw).unwrap();
            state.workbench.apply_event(&event);
            let session = state.workbench.session("s-a").unwrap();
            assert!(!session.running);
            assert!(
                session.messages.iter().any(|m| m.text == expected),
                "missing notice {expected}"
            );
        }
    }
}
