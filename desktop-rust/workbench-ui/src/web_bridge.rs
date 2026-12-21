use std::sync::{Arc, Mutex};

use deepzora_host_client::web::{
    SessionHistoryPage, WebClient, WebFrame, WebReady, parse_frame, parse_mcp_install_result,
    parse_extension_actions, parse_mcp_marketplace, parse_mcp_marketplace_entry,
    parse_mcp_servers, parse_modules, parse_official_plugin_plan, parse_official_plugins,
    parse_plugin_install_plan_response, parse_plugins,
    parse_runtime_target, parse_runtime_target_for_tab, parse_session_history_page,
    parse_session_list,
    parse_settings_summary, parse_terminal_session, parse_terminal_workspace, parse_update_info,
    parse_workspace_change_detail, parse_workspace_changes, parse_workspace_snapshot,
    validate_ready,
};
use deepzora_host_contract::EventwireEvent;
use deepzora_workbench_state::{Message, MessageRole};
use rune::AppHandle;
use serde_json::{Value, json};
#[cfg(target_arch = "wasm32")]
use wasm_bindgen::JsCast;
#[cfg(target_arch = "wasm32")]
use wasm_bindgen::prelude::*;
#[cfg(not(target_arch = "wasm32"))]
use crate::native_bridge::js::*;

use crate::{
    DiffFile, DiffKind, DiffLine, ExtensionActionItem, McpServerItem, ModuleItem,
    OfficialPluginItem, PluginItem, ServiceConnection, TerminalTab, UiState,
};

#[cfg(target_arch = "wasm32")]
#[wasm_bindgen(inline_js = r#"
const keyName = "deepzora-web-socket-key";
let socket = null;
let failed = false;
let timer = null;
let readyTimer = null;
let errorTimer = null;
let activeTabId = null;
let nextTurnRequestId = 1000;
const historyPageLimit = 32;

export function webStart(onFrame, onClose, onError) {
  let token = null;
  try {
    token = new URLSearchParams(window.location.hash.slice(1)).get("token");
    if (token) history.replaceState(null, "", window.location.pathname + window.location.search);
  } catch {}
  failed = false;
  activeTabId = null;
  if (timer !== null) { clearTimeout(timer); timer = null; }
  if (readyTimer !== null) { clearInterval(readyTimer); readyTimer = null; }
  if (errorTimer !== null) { clearTimeout(errorTimer); errorTimer = null; }

  const finishError = (message) => {
    if (failed) return;
    failed = true;
    if (timer !== null) { clearTimeout(timer); timer = null; }
    if (readyTimer !== null) { clearInterval(readyTimer); readyTimer = null; }
    if (errorTimer !== null) { clearTimeout(errorTimer); errorTimer = null; }
    if (socket) { try { socket.close(); } catch {} socket = null; }
    onError(String(message));
  };
  const finishClose = (code) => {
    if (failed) return;
    failed = true;
    if (timer !== null) { clearTimeout(timer); timer = null; }
    if (readyTimer !== null) { clearInterval(readyTimer); readyTimer = null; }
    if (errorTimer !== null) { clearTimeout(errorTimer); errorTimer = null; }
    socket = null;
    onClose(Number(code) || 0);
  };

  (async () => {
    let key = null;
    if (token) {
      const response = await fetch("/web/auth", {
        method: "POST",
        headers: { Authorization: `Bearer ${token}` },
        credentials: "same-origin",
      });
      if (!response.ok) throw new Error("Access URL rejected. Open the current URL from the terminal.");
      const body = await response.json();
      key = body && typeof body.socketKey === "string" ? body.socketKey : null;
      if (!key) throw new Error("Access URL rejected. Open the current URL from the terminal.");
      try { window.sessionStorage.setItem(keyName, key); }
      catch { throw new Error("Deepzora Web needs session storage. Allow it for this page and reopen the access URL."); }
    } else {
      try { key = window.sessionStorage.getItem(keyName); } catch {}
      if (!key) throw new Error("Open the access URL printed in the terminal.");
    }
    const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
    socket = new WebSocket(`${scheme}//${window.location.host}/web/socket`, ["deepzora-web", `deepzora-web-key.${key}`]);
    timer = setTimeout(() => finishError("Web connection timed out. Reload this page."), 15000);
    socket.onmessage = (event) => {
      if (timer !== null) { clearTimeout(timer); timer = null; }
      onFrame(String(event.data));
    };
    socket.onclose = (event) => finishClose(event.code);
    socket.onerror = () => {
      if (errorTimer !== null) return;
      errorTimer = setTimeout(() => {
        errorTimer = null;
        finishError("Cannot connect to Deepzora Web. Keep deepzora web running and open the access URL printed in the terminal.");
      }, 250);
    };
    if (readyTimer !== null) clearInterval(readyTimer);
    readyTimer = setInterval(() => {
      if (failed) return;
      if (socket && socket.readyState === WebSocket.CLOSED) {
        finishClose(1006);
      }
    }, 1000);
  })().catch((error) => finishError(error instanceof Error ? error.message : error));
}

export function webSend(payload) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return false;
  try { socket.send(payload); return true; } catch { return false; }
}

export function webSetActiveTab(tabId) {
  activeTabId = typeof tabId === "string" && tabId ? tabId : null;
}

export function webInvokeExtensionAction(tabId, name, argsJson) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  let args = {};
  try { args = JSON.parse(String(argsJson)); } catch { return 0; }
  const id = nextTurnRequestId++;
  const target = String(tabId || activeTabId || "");
  try {
    socket.send(JSON.stringify({
      id,
      method: "InvokeExtensionAction",
      args: [target, String(name), args],
    }));
    return id;
  } catch { return 0; }
}

export function webSubmitMessage(input) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return false;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "SubmitToTabWithID",
      args: [activeTabId, String(input), `rust-web-${id}`],
    }));
    return true;
  } catch { return false; }
}

export function webLoadOlderHistory(sessionId, cursor) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !sessionId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ReadSessionHistory",
      args: [{ hostId: "local", sessionId: String(sessionId) }, String(cursor), historyPageLimit],
    }));
    return id;
  } catch { return 0; }
}

export function webWorkspaceChanges() {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "WorkspaceChanges",
      args: [activeTabId],
    }));
    return id;
  } catch { return 0; }
}

export function webWorkspaceChangeDetail(path) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "WorkspaceChangeDetail",
      args: [activeTabId, String(path)],
    }));
    return id;
  } catch { return 0; }
}

export function webSettings() {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "Settings",
      args: [],
    }));
    return id;
  } catch { return 0; }
}

export function webCheckUpdate(channel) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "CheckUpdate",
      args: [String(channel)],
    }));
    return id;
  } catch { return 0; }
}

export function webPlugins() {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "Plugins", args: [] }));
    return id;
  } catch { return 0; }
}

export function webModules() {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "Modules", args: [] }));
    return id;
  } catch { return 0; }
}

export function webDiscoverOfficialPlugins(source) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "DiscoverOfficialPlugins", args: [String(source)] }));
    return id;
  } catch { return 0; }
}

export function webPlanOfficialPlugin(source, pluginId, version) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "PlanOfficialPlugin",
      args: [String(source), String(pluginId), String(version), false, false],
    }));
    return id;
  } catch { return 0; }
}

export function webInstallOfficialPlugin(source, pluginId, planId, version) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "InstallOfficialPlugin",
      args: [String(source), String(pluginId), String(planId), String(version), false, false],
    }));
    return id;
  } catch { return 0; }
}

export function webPlanPluginInstall(source) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "PlanPluginInstall",
      args: [String(source), { dryRun: true }],
    }));
    return id;
  } catch { return 0; }
}

export function webInstallPlugin(source, planId) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "InstallPlugin",
      args: [String(source), { dryRun: false, planId: String(planId) }],
    }));
    return id;
  } catch { return 0; }
}

export function webExtensionActions(tabId) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  const target = String(tabId || activeTabId || "");
  try {
    socket.send(JSON.stringify({
      id,
      method: "ExtensionActions",
      args: [target],
    }));
    return id;
  } catch { return 0; }
}

export function webMcpMarketplace(query) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "MCPMarketplace", args: [String(query)] }));
    return id;
  } catch { return 0; }
}

export function webMcpMarketplaceResolve(registryName) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "MCPMarketplaceResolve",
      args: [String(registryName)],
    }));
    return id;
  } catch { return 0; }
}

export function webMcpServers() {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "MCPServers", args: [] }));
    return id;
  } catch { return 0; }
}

export function webSetMcpServerEnabled(name, enabled) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "SetMCPServerEnabled",
      args: [String(name), Boolean(enabled)],
    }));
    return id;
  } catch { return 0; }
}

export function webReconnectMcpServer(name) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ReconnectMCPServer",
      args: [String(name)],
    }));
    return id;
  } catch { return 0; }
}

export function webRemoveMcpServer(name) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "RemoveMCPServer",
      args: [String(name)],
    }));
    return id;
  } catch { return 0; }
}

function parseMcpStringMap(value) {
  try {
    const parsed = JSON.parse(String(value));
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      const out = {};
      for (const [key, item] of Object.entries(parsed)) out[String(key)] = String(item);
      return out;
    }
  } catch {}
  return null;
}

export function webInstallMcpServer(name, transport, command, argsJson, url, envJson, headersJson) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  let args = [];
  try {
    const parsed = JSON.parse(String(argsJson));
    if (Array.isArray(parsed)) args = parsed.map(String);
  } catch {}
  try {
    socket.send(JSON.stringify({
      id,
      method: "InstallMCPServer",
      args: [{
        name: String(name),
        transport: String(transport),
        command: String(command),
        args,
        url: String(url),
        env: parseMcpStringMap(envJson),
        headers: parseMcpStringMap(headersJson),
      }],
    }));
    return id;
  } catch { return 0; }
}

export function webClearMcpServerAuth(name) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ClearMCPServerAuthentication",
      args: [String(name)],
    }));
    return id;
  } catch { return 0; }
}

export function webAuthenticateMcpServer(name) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "AuthenticateMCPServer",
      args: [String(name)],
    }));
    return id;
  } catch { return 0; }
}

export function webUpdateMcpServer(name, transport, command, argsJson, url, envJson, headersJson) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  let args = [];
  try {
    const parsed = JSON.parse(String(argsJson));
    if (Array.isArray(parsed)) args = parsed.map(String);
  } catch {}
  try {
    socket.send(JSON.stringify({
      id,
      method: "UpdateMCPServer",
      args: [String(name), {
        name: String(name),
        transport: String(transport),
        command: String(command),
        args,
        url: String(url),
        env: parseMcpStringMap(envJson),
        headers: parseMcpStringMap(headersJson),
      }],
    }));
    return id;
  } catch { return 0; }
}

export function webSetPluginEnabled(name, enabled) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "SetPluginEnabled",
      args: [String(name), Boolean(enabled)],
    }));
    return id;
  } catch { return 0; }
}

export function webRemovePlugin(name) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "RemovePlugin", args: [String(name)] }));
    return id;
  } catch { return 0; }
}

export function webApplyModelDefault(ref, fingerprint) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ApplyModelSettings",
      args: [{
        kind: "preference",
        requestId: "rust-web-model-" + id,
        expectedFingerprint: String(fingerprint),
        field: "default",
        ref: String(ref),
      }],
    }));
    return id;
  } catch { return 0; }
}

export function webSetDefaultToolApprovalMode(mode) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "SetDefaultToolApprovalMode",
      args: [String(mode)],
    }));
    return id;
  } catch { return 0; }
}

export function webSetDesktopAppearance(theme, style) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "SetDesktopAppearance",
      args: [String(theme), String(style)],
    }));
    return id;
  } catch { return 0; }
}

export function webTerminalWorkspace() {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "TerminalWorkspaceForTab",
      args: [activeTabId],
    }));
    return id;
  } catch { return 0; }
}

export function webCreateTerminal(shellId) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "CreateTerminalForTab",
      args: [activeTabId, ".", String(shellId)],
    }));
    return id;
  } catch { return 0; }
}

export function webWriteTerminal(sessionId, data) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "WriteTerminalForTab",
      args: [activeTabId, String(sessionId), String(data)],
    }));
    return id;
  } catch { return 0; }
}

export function webTerminalOutput(sessionId) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "TerminalOutputForTab",
      args: [activeTabId, String(sessionId)],
    }));
    return id;
  } catch { return 0; }
}

export function webCloseTerminal(sessionId) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "CloseTerminalForTab",
      args: [activeTabId, String(sessionId)],
    }));
    return id;
  } catch { return 0; }
}

export function webRunShellCommand(command) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "RunShellForTab",
      args: [activeTabId, String(command)],
    }));
    return id;
  } catch { return 0; }
}

export function webCancelTurn() {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "CancelSessionForTab",
      args: [activeTabId],
    }));
    return id;
  } catch { return 0; }
}

export function webResolvePrompt(promptId, turnId, runtimeEpoch, kind, allow, sessionWide) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return false;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ResolvePromptForTab",
      args: [activeTabId, String(promptId), String(turnId), String(runtimeEpoch), String(kind), {
        allow: Boolean(allow),
        session: Boolean(sessionWide),
      }],
    }));
    return true;
  } catch { return false; }
}

export function webResolveAsk(promptId, turnId, runtimeEpoch, kind, questionsJson) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return false;
  let questions = [];
  try { questions = JSON.parse(String(questionsJson)); } catch { return false; }
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ResolvePromptForTab",
      args: [activeTabId, String(promptId), String(turnId), String(runtimeEpoch), String(kind), { questions }],
    }));
    return true;
  } catch { return false; }
}

export function webResolveMcp(promptId, turnId, runtimeEpoch, kind, action, contentJson) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !activeTabId) return false;
  let content = null;
  try {
    content = contentJson === null || contentJson === undefined || contentJson === ""
      ? null
      : JSON.parse(String(contentJson));
  } catch { return false; }
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ResolvePromptForTab",
      args: [
        activeTabId,
        String(promptId),
        String(turnId),
        String(runtimeEpoch),
        String(kind),
        { action: String(action), content },
      ],
    }));
    return true;
  } catch { return false; }
}

export function webSelectSession(sessionId) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !sessionId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "ReadSessionHistory",
      args: [{ hostId: "local", sessionId: String(sessionId) }, "", historyPageLimit],
    }));
    return id;
  } catch { return 0; }
}

export function webNewSession(tabId) {
  if (!socket || socket.readyState !== WebSocket.OPEN || !tabId) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({
      id,
      method: "NewSessionForTab",
      args: [String(tabId)],
    }));
    return id;
  } catch { return 0; }
}

export function webRuntimeState() {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "GetRuntimeStateSnapshot", args: [] }));
    return id;
  } catch { return 0; }
}

export function webWorkspaceSnapshot() {
  if (!socket || socket.readyState !== WebSocket.OPEN) return 0;
  const id = nextTurnRequestId++;
  try {
    socket.send(JSON.stringify({ id, method: "GetWorkspaceSnapshot", args: [] }));
    return id;
  } catch { return 0; }
}

export function webClose() {
  if (socket) { try { socket.close(); } catch {} }
}

export function webReload() {
  window.location.reload();
}
"#)]
extern "C" {
    #[wasm_bindgen(js_name = webStart)]
    fn js_start(
        on_frame: &js_sys::Function,
        on_close: &js_sys::Function,
        on_error: &js_sys::Function,
    );
    #[wasm_bindgen(js_name = webSend)]
    fn js_send(payload: &str) -> bool;
    #[wasm_bindgen(js_name = webSetActiveTab)]
    fn js_set_active_tab(tab_id: &str);
    #[wasm_bindgen(js_name = webInvokeExtensionAction)]
    fn js_invoke_extension_action(tab_id: &str, name: &str, args_json: &str) -> u32;
    #[wasm_bindgen(js_name = webSubmitMessage)]
    fn js_submit_message(input: &str) -> bool;
    #[wasm_bindgen(js_name = webLoadOlderHistory)]
    fn js_load_older_history(session_id: &str, cursor: &str) -> u32;
    #[wasm_bindgen(js_name = webSelectSession)]
    fn js_select_session(session_id: &str) -> u32;
    #[wasm_bindgen(js_name = webNewSession)]
    fn js_new_session(tab_id: &str) -> u32;
    #[wasm_bindgen(js_name = webRuntimeState)]
    fn js_runtime_state() -> u32;
    #[wasm_bindgen(js_name = webWorkspaceSnapshot)]
    fn js_workspace_snapshot() -> u32;
    #[wasm_bindgen(js_name = webWorkspaceChanges)]
    fn js_workspace_changes() -> u32;
    #[wasm_bindgen(js_name = webWorkspaceChangeDetail)]
    fn js_workspace_change_detail(path: &str) -> u32;
    #[wasm_bindgen(js_name = webSettings)]
    fn js_settings() -> u32;
    #[wasm_bindgen(js_name = webCheckUpdate)]
    fn js_check_update(channel: &str) -> u32;
    #[wasm_bindgen(js_name = webPlugins)]
    fn js_plugins() -> u32;
    #[wasm_bindgen(js_name = webModules)]
    fn js_modules() -> u32;
    #[wasm_bindgen(js_name = webExtensionActions)]
    fn js_extension_actions(tab_id: &str) -> u32;
    #[wasm_bindgen(js_name = webDiscoverOfficialPlugins)]
    fn js_discover_official_plugins(source: &str) -> u32;
    #[wasm_bindgen(js_name = webPlanOfficialPlugin)]
    fn js_plan_official_plugin(source: &str, plugin_id: &str, version: &str) -> u32;
    #[wasm_bindgen(js_name = webInstallOfficialPlugin)]
    fn js_install_official_plugin(source: &str, plugin_id: &str, plan_id: &str, version: &str) -> u32;
    #[wasm_bindgen(js_name = webPlanPluginInstall)]
    fn js_plan_plugin_install(source: &str) -> u32;
    #[wasm_bindgen(js_name = webInstallPlugin)]
    fn js_install_plugin(source: &str, plan_id: &str) -> u32;
    #[wasm_bindgen(js_name = webMcpMarketplace)]
    fn js_mcp_marketplace(query: &str) -> u32;
    #[wasm_bindgen(js_name = webMcpMarketplaceResolve)]
    fn js_mcp_marketplace_resolve(registry_name: &str) -> u32;
    #[wasm_bindgen(js_name = webMcpServers)]
    fn js_mcp_servers() -> u32;
    #[wasm_bindgen(js_name = webSetMcpServerEnabled)]
    fn js_set_mcp_server_enabled(name: &str, enabled: bool) -> u32;
    #[wasm_bindgen(js_name = webReconnectMcpServer)]
    fn js_reconnect_mcp_server(name: &str) -> u32;
    #[wasm_bindgen(js_name = webRemoveMcpServer)]
    fn js_remove_mcp_server(name: &str) -> u32;
    #[wasm_bindgen(js_name = webInstallMcpServer)]
    fn js_install_mcp_server(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> u32;
    #[wasm_bindgen(js_name = webUpdateMcpServer)]
    fn js_update_mcp_server(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> u32;
    #[wasm_bindgen(js_name = webClearMcpServerAuth)]
    fn js_clear_mcp_server_auth(name: &str) -> u32;
    #[wasm_bindgen(js_name = webAuthenticateMcpServer)]
    fn js_authenticate_mcp_server(name: &str) -> u32;
    #[wasm_bindgen(js_name = webSetPluginEnabled)]
    fn js_set_plugin_enabled(name: &str, enabled: bool) -> u32;
    #[wasm_bindgen(js_name = webRemovePlugin)]
    fn js_remove_plugin(name: &str) -> u32;
    #[wasm_bindgen(js_name = webApplyModelDefault)]
    fn js_apply_model_default(reference: &str, fingerprint: &str) -> u32;
    #[wasm_bindgen(js_name = webSetDefaultToolApprovalMode)]
    fn js_set_default_tool_approval_mode(mode: &str) -> u32;
    #[wasm_bindgen(js_name = webSetDesktopAppearance)]
    fn js_set_desktop_appearance(theme: &str, style: &str) -> u32;
    #[wasm_bindgen(js_name = webTerminalWorkspace)]
    fn js_terminal_workspace() -> u32;
    #[wasm_bindgen(js_name = webRunShellCommand)]
    fn js_run_shell_command(command: &str) -> u32;
    #[wasm_bindgen(js_name = webCreateTerminal)]
    fn js_create_terminal(shell_id: &str) -> u32;
    #[wasm_bindgen(js_name = webWriteTerminal)]
    fn js_write_terminal(session_id: &str, data: &str) -> u32;
    #[wasm_bindgen(js_name = webTerminalOutput)]
    fn js_terminal_output(session_id: &str) -> u32;
    #[wasm_bindgen(js_name = webCloseTerminal)]
    fn js_close_terminal(session_id: &str) -> u32;
    #[wasm_bindgen(js_name = webCancelTurn)]
    fn js_cancel_turn() -> u32;
    #[wasm_bindgen(js_name = webResolvePrompt)]
    fn js_resolve_prompt(
        prompt_id: &str,
        turn_id: &str,
        runtime_epoch: &str,
        kind: &str,
        allow: bool,
        session_wide: bool,
    ) -> bool;
    #[wasm_bindgen(js_name = webResolveAsk)]
    fn js_resolve_ask(
        prompt_id: &str,
        turn_id: &str,
        runtime_epoch: &str,
        kind: &str,
        questions_json: &str,
    ) -> bool;
    #[wasm_bindgen(js_name = webResolveMcp)]
    fn js_resolve_mcp(
        prompt_id: &str,
        turn_id: &str,
        runtime_epoch: &str,
        kind: &str,
        action: &str,
        content_json: &str,
    ) -> bool;
    #[wasm_bindgen(js_name = webClose)]
    fn js_close();
    #[wasm_bindgen(js_name = webReload)]
    fn js_reload();
}

fn close_message(code: i32) -> String {
    if code == 1013 {
        "This page fell behind the live event stream. Tasks remain on the server. Reload this page to catch up.".to_string()
    } else {
        "Web connection closed. Tasks remain on the server. Reload this page to reconnect; only one page can control this workspace.".to_string()
    }
}

fn history_messages(page: &SessionHistoryPage) -> Vec<Message> {
    page.entries
        .iter()
        .enumerate()
        .filter_map(|(index, entry)| {
            if entry.role == "system" {
                return None;
            }
            let text = entry.content.trim().to_string();
            if text.is_empty() {
                return None;
            }
            let role = match entry.role.as_str() {
                "user" => MessageRole::User,
                "assistant" => MessageRole::Assistant,
                _ => MessageRole::Notice,
            };
            Some(Message {
                id: format!("h-{}-{index}", page.start_turn),
                role,
                text,
                reasoning: entry.reasoning.clone(),
                tool: None,
                streaming: false,
            })
        })
        .collect()
}

fn push_notification(state: &mut UiState, id: String, title: &str, body: String) {
    if state.notifications.items.iter().any(|item| item.id == id) {
        return;
    }
    #[cfg(not(target_arch = "wasm32"))]
    crate::native_bridge::notify(&id, title, &body);
    state.notifications.items.push(crate::NotificationItem {
        id,
        title: title.to_string(),
        body,
        read: false,
    });
}

fn fail(state: &mut UiState, message: String) {
    state.status = "Web connection error".to_string();
    state.service = ServiceConnection::Failed(message);
}

pub(crate) fn apply_native_error(state: &mut UiState, message: String) {
    fail(state, message);
}

fn apply_runtime_snapshot_reply(state: &mut UiState, result: Result<Value, deepzora_host_client::RpcError>) {
    match result {
        Ok(value) => {
            let preferred = state.workbench.active_session().map(str::to_string);
            match parse_runtime_target(&value, preferred.as_deref()) {
                Ok(Some(target)) => {
                    state.active_tab_id = target.tab_id.clone();
                    js_set_active_tab(&target.tab_id);
                    if preferred.is_none() && !target.session_id.is_empty() {
                        state.workbench.select_session(&target.session_id);
                    }
                }
                Ok(None) => {
                    state.active_tab_id.clear();
                    js_set_active_tab("");
                }
                Err(error) => {
                    state.workspace_summary = format!("Runtime target unavailable: {error}");
                }
            }
        }
        Err(error) => {
            state.active_tab_id.clear();
            js_set_active_tab("");
            state.workspace_summary = format!("Runtime target unavailable: {}", error.message);
        }
    }
}

fn sanitize_terminal_output(raw: &str) -> String {
    let mut out = String::new();
    let mut chars = raw.chars().peekable();
    while let Some(ch) = chars.next() {
        if ch == '\u{1b}' {
            match chars.peek().copied() {
                Some('[') => {
                    chars.next();
                    for next in chars.by_ref() {
                        if ('@'..='~').contains(&next) {
                            break;
                        }
                    }
                }
                Some(']') => {
                    chars.next();
                    for next in chars.by_ref() {
                        if next == '\u{7}' || next == '\u{1b}' {
                            break;
                        }
                    }
                }
                _ => {
                    chars.next();
                }
            }
            continue;
        }
        if ch == '\r' || ch == '\u{7}' || ch == '\0' {
            continue;
        }
        if ch == '\u{8}' {
            out.pop();
            continue;
        }
        out.push(ch);
    }
    out
}

fn refresh_terminal_output(state: &mut UiState) {
    let Some(tab) = state.terminal.tabs.get_mut(state.terminal.active) else {
        return;
    };
    let header = tab.lines.first().cloned().unwrap_or_default();
    tab.lines.clear();
    if !header.is_empty() {
        tab.lines.push(header);
    }
    for line in state.terminal_output_buffer.lines() {
        tab.lines.push(line.to_string());
    }
}

fn append_terminal_output(state: &mut UiState, chunk: &str) {
    state.terminal_output_buffer.push_str(chunk);
    refresh_terminal_output(state);
}

fn finish_terminal_command(state: &mut UiState) {
    state.shell_turn_active = false;
    if let Some(tab) = state.terminal.tabs.get_mut(state.terminal.active) {
        tab.running = false;
    }
}

fn apply_agent_event(state: &mut UiState, payload: &Value) {
    let mut value = payload.clone();
    let missing_session = value
        .get("sessionId")
        .and_then(Value::as_str)
        .map(str::trim)
        .unwrap_or("")
        .is_empty();
    if missing_session {
        if let Some(active) = state.workbench.active_session().map(str::to_string) {
            if let Some(object) = value.as_object_mut() {
                object.insert("sessionId".to_string(), Value::String(active));
            }
        }
    }
    if let Ok(event) = serde_json::from_value::<EventwireEvent>(value) {
        if state.shell_turn_active {
            match event.kind.as_str() {
                "tool_dispatch" => {
                    if let Some(tab) = state.terminal.tabs.get_mut(state.terminal.active) {
                        tab.running = true;
                    }
                }
                "tool_progress" => {
                    if let Some(chunk) = event
                        .tool
                        .as_ref()
                        .and_then(|tool| tool.output.as_deref())
                    {
                        append_terminal_output(state, chunk);
                    }
                }
                "tool_result" => {
                    if let Some(output) = event
                        .tool
                        .as_ref()
                        .and_then(|tool| tool.output.as_deref())
                    {
                        state.terminal_output_buffer.clear();
                        append_terminal_output(state, output);
                    }
                    finish_terminal_command(state);
                    state.status = "Shell command finished".to_string();
                }
                "notice" => {
                    if let Some(text) = event.text.as_deref() {
                        let chunk = if text.ends_with('\n') {
                            text.to_string()
                        } else {
                            format!("{text}\n")
                        };
                        append_terminal_output(state, &chunk);
                    }
                    finish_terminal_command(state);
                    state.status = "Shell command ended without output".to_string();
                }
                "turn_done" => finish_terminal_command(state),
                _ => {}
            }
        }
        if event.kind == "turn_done" {
            if event
                .err
                .as_deref()
                .is_some_and(|err| !err.trim().is_empty())
            {
                state.status = "Turn failed".to_string();
            } else if event.status.as_deref() == Some("interrupted") {
                state.status = "Stopped".to_string();
            }
        }
        state.workbench.apply_event(&event);
        if let Some(session_id) = event.session_id.clone().filter(|id| !id.trim().is_empty()) {
            crate::sync_mcp_inputs(state, &session_id);
        }
        let seq = event.seq.unwrap_or_default();
        match event.kind.as_str() {
            "approval_request" => {
                if let Some(approval) = &event.approval {
                    let key = event
                        .prompt_id
                        .as_deref()
                        .map(str::trim)
                        .filter(|id| !id.is_empty())
                        .unwrap_or(approval.id.as_str());
                    push_notification(
                        state,
                        format!("approval-{key}"),
                        "Approval required",
                        format!("{} · {}", approval.tool, approval.subject),
                    );
                }
            }
            "mcp_interaction" => {
                if let Some(interaction) = event.mcp_interaction.as_ref() {
                    push_notification(
                        state,
                        format!("mcp-interaction-{}", interaction.id),
                        "MCP interaction",
                        format!("{} · {}", interaction.server, interaction.message),
                    );
                }
            }
            "turn_done" => {
                if let Some(err) = event
                    .err
                    .as_deref()
                    .map(str::trim)
                    .filter(|err| !err.is_empty())
                {
                    push_notification(
                        state,
                        format!("turn-failed-{seq}"),
                        "Turn failed",
                        err.to_string(),
                    );
                } else if event.status.as_deref() == Some("interrupted") {
                    push_notification(
                        state,
                        format!("turn-stopped-{seq}"),
                        "Turn stopped",
                        "Turn stopped".to_string(),
                    );
                }
            }
            "extension_surface" => {
                if let Some(extension) = event.extension.as_ref() {
                    if let Some(notification) = extension.notification.as_ref() {
                        let title = if notification.title.trim().is_empty() {
                            format!("{} notification", extension.plugin_id)
                        } else {
                            notification.title.clone()
                        };
                        let body = notification
                            .body
                            .clone()
                            .map(|body| body.trim().to_string())
                            .filter(|body| !body.is_empty())
                            .unwrap_or_else(|| {
                                format!("{} · {}", extension.plugin_id, extension.surface_id)
                            });
                        push_notification(
                            state,
                            format!(
                                "extension-{}-{}",
                                extension.plugin_id, extension.surface_id
                            ),
                            &title,
                            body,
                        );
                    }
                    if let Some(card) = extension.card.as_ref() {
                        let title = card
                            .title
                            .as_deref()
                            .map(str::trim)
                            .filter(|title| !title.is_empty())
                            .map(str::to_string)
                            .unwrap_or_else(|| format!("{} card", extension.plugin_id));
                        if let Some(text) = card
                            .markdown
                            .as_deref()
                            .or(card.text.as_deref())
                            .map(str::trim)
                            .filter(|text| !text.is_empty())
                        {
                            push_notification(
                                state,
                                format!(
                                    "extension-card-{}-{}",
                                    extension.plugin_id, extension.surface_id
                                ),
                                &title,
                                text.to_string(),
                            );
                        }
                    }
                }
            }
            "extension_status" => {
                if let Some(status) = event
                    .extension
                    .as_ref()
                    .and_then(|extension| extension.status.as_ref())
                {
                    let detail = status
                        .detail
                        .as_deref()
                        .map(str::trim)
                        .filter(|detail| !detail.is_empty());
                    state.status = match detail {
                        Some(detail) => format!("{} · {}", status.label, detail),
                        None => status.label.clone(),
                    };
                }
            }
            _ => {}
        }
    }
}

pub(crate) fn handle_frame(state: &mut UiState, raw: &str, client: &Arc<Mutex<WebClient>>) {
    let frame = match parse_frame(raw) {
        Ok(frame) => frame,
        Err(_) => {
            fail(state, "Invalid Web service response. Reload this page.".to_string());
            js_close();
            return;
        }
    };
    match frame {
        WebFrame::Ready {
            protocol_version,
            digest,
        } => {
            let ready = WebReady {
                protocol_version,
                digest,
            };
            if validate_ready(&ready).is_err() {
                fail(
                    state,
                    "Web UI and service versions differ. Restart deepzora web and reload.".to_string(),
                );
                js_close();
                return;
            }
            state.service = ServiceConnection::Ready { version: None };
            state.status = "Connected to Deepzora service".to_string();
            let payloads = client.lock().ok().and_then(|mut client| {
                Some(vec![
                    client.command_text("Version", &[]).ok()?,
                    client.command_text("GetWorkspaceSnapshot", &[]).ok()?,
                ])
            });
            let Some(payloads) = payloads else {
                fail(state, "Could not encode Web command.".to_string());
                js_close();
                return;
            };
            for payload in payloads {
                if !js_send(&payload) {
                    fail(state, "Web connection closed before commands could be sent.".to_string());
                    return;
                }
            }
        }
        WebFrame::Reply { id: 1, result } => match result {
            Ok(Value::String(version)) => {
                state.status = format!("Connected · Deepzora {version}");
                state.notifications.items.clear();
                state.crash_recovery.pending = None;
                state.updater.version = version.clone();
                state.service = ServiceConnection::Ready {
                    version: Some(version),
                };
            }
            Ok(_) => {
                fail(
                    state,
                    "Invalid Version response from the Web service.".to_string(),
                );
                js_close();
            }
            Err(error) => {
                fail(state, format!("Web service error: {}", error.message));
                js_close();
            }
        },
        WebFrame::Reply { id: 2, result } => {
            match result {
                Ok(value) => match parse_workspace_snapshot(&value) {
                    Ok(index) => {
                        let entries: Vec<(String, String)> = index
                            .session_ids
                            .iter()
                            .map(|id| (id.clone(), String::new()))
                            .collect();
                        state.workbench.replace_sessions(&entries);
                        state.workspace_summary = if index.title.is_empty() {
                            format!("Workspace · {} session(s)", index.session_ids.len())
                        } else {
                            format!(
                                "Workspace · {} · {} session(s)",
                                index.title,
                                index.session_ids.len()
                            )
                        };
                    }
                    Err(error) => {
                        state.workspace_summary = format!("Workspace unavailable: {error}")
                    }
                },
                Err(error) => {
                    state.workspace_summary = format!("Workspace unavailable: {}", error.message);
                }
            }
            let next = client
                .lock()
                .ok()
                .and_then(|mut client| client.command_text("ListSessions", &[]).ok());
            if let Some(payload) = next {
                let _ = js_send(&payload);
            } else {
                state.workspace_summary = "Sessions unavailable: command encoding failed".to_string();
            }
        }
        WebFrame::Reply { id: 3, result } => {
            match result {
                Ok(value) => match parse_session_list(&value) {
                    Ok(sessions) => {
                        for (id, title) in sessions {
                            state.workbench.set_session_title(&id, &title);
                        }
                    }
                    Err(error) => state.workspace_summary = format!("Sessions unavailable: {error}"),
                },
                Err(error) => {
                    state.workspace_summary = format!("Sessions unavailable: {}", error.message);
                }
            }
            if let Some(session_id) = state.workbench.active_session().map(str::to_string) {
                let args = vec![
                    json!({"hostId": "local", "sessionId": session_id}),
                    Value::String(String::new()),
                    json!(32),
                ];
                let next = client
                    .lock()
                    .ok()
                    .and_then(|mut client| client.command_text("ReadSessionHistory", &args).ok());
                if let Some(payload) = next {
                    let _ = js_send(&payload);
                } else {
                    state.workspace_summary =
                        "History unavailable: command encoding failed".to_string();
                }
            } else {
                // An empty workspace still has a runtime target (for example a
                // newly ensured blank surface); resolve it before user input.
                let next = client
                    .lock()
                    .ok()
                    .and_then(|mut client| client.command_text("GetRuntimeStateSnapshot", &[]).ok());
                if let Some(payload) = next {
                    let _ = js_send(&payload);
                }
            }
        }
        WebFrame::Reply { id: 4, result } => {
            if state.workbench.active_session().is_none() {
                apply_runtime_snapshot_reply(state, result);
                return;
            }
            state.history_request_id = 0;
            state.history_loading = false;
            match result {
                Ok(value) => match parse_session_history_page(&value) {
                    Ok(page) => {
                        if let Some(session_id) = state.workbench.active_session().map(str::to_string) {
                            let messages = history_messages(&page);
                            state.workbench.replace_messages(&session_id, messages);
                        }
                        state.history_start_turn = page.start_turn;
                        state.history_has_older = page.has_older;
                    }
                    Err(error) => {
                        state.history_has_older = false;
                        state.workspace_summary = format!("History unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.history_has_older = false;
                    state.workspace_summary = format!("History unavailable: {}", error.message);
                }
            }
            let next = client
                .lock()
                .ok()
                .and_then(|mut client| client.command_text("GetRuntimeStateSnapshot", &[]).ok());
            if let Some(payload) = next {
                let _ = js_send(&payload);
            }
        }
        WebFrame::Reply { id: 5, result } => apply_runtime_snapshot_reply(state, result),
        WebFrame::Reply { id, result } if id != 0 && id == state.workspace_snapshot_request_id => {
            state.workspace_snapshot_request_id = 0;
            match result {
                Ok(value) => match parse_workspace_snapshot(&value) {
                    Ok(index) => {
                        let mut entries: Vec<(String, String)> = index
                            .session_ids
                            .iter()
                            .map(|id| (id.clone(), String::new()))
                            .collect();
                        if let Some(active) = state.workbench.active_session().map(str::to_string) {
                            if !entries.iter().any(|(id, _)| id == &active) {
                                entries.push((active, String::new()));
                            }
                        }
                        state.workbench.replace_sessions(&entries);
                        state.workspace_summary = if index.title.is_empty() {
                            format!("Workspace · {} session(s)", entries.len())
                        } else {
                            format!("Workspace · {} · {} session(s)", index.title, entries.len())
                        };
                    }
                    Err(error) => {
                        state.workspace_summary = format!("Workspace unavailable: {error}")
                    }
                },
                Err(error) => {
                    state.workspace_summary = format!("Workspace unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.session_select_request_id => {
            state.session_select_request_id = 0;
            let target = std::mem::take(&mut state.session_select_target);
            let active = state.workbench.active_session() == Some(target.as_str());
            match result {
                Ok(value) => match parse_session_history_page(&value) {
                    Ok(page) => {
                        let messages = history_messages(&page);
                        state.workbench.replace_messages(&target, messages);
                        if active {
                            state.history_start_turn = page.start_turn;
                            state.history_has_older = page.has_older;
                        }
                        state.status = format!("Session {target}");
                    }
                    Err(error) => {
                        state.status = "Session history unavailable".to_string();
                        state.workspace_summary = format!("History unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Session history unavailable".to_string();
                    state.workspace_summary = format!("History unavailable: {}", error.message);
                }
            }
            let runtime_request = runtime_state();
            if runtime_request != 0 {
                state.runtime_target_request_id = runtime_request;
            } else if active {
                state.active_tab_id.clear();
                js_set_active_tab("");
                state.status = format!("Session {target}: runtime target unavailable");
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.runtime_target_request_id => {
            state.runtime_target_request_id = 0;
            let preferred = state.workbench.active_session().map(str::to_string);
            match result {
                Ok(value) => match parse_runtime_target(&value, preferred.as_deref()) {
                    Ok(Some(target)) if preferred.as_deref() == Some(target.session_id.as_str()) => {
                        state.active_tab_id = target.tab_id.clone();
                        js_set_active_tab(&target.tab_id);
                        state.status = format!("Session {}", target.session_id);
                    }
                    Ok(Some(_)) => {
                        state.active_tab_id.clear();
                        js_set_active_tab("");
                        if let Some(session_id) = preferred {
                            state.status = format!("Session {session_id} has no open runtime tab");
                        }
                    }
                    Ok(None) => {
                        state.active_tab_id.clear();
                        js_set_active_tab("");
                    }
                    Err(error) => {
                        state.active_tab_id.clear();
                        js_set_active_tab("");
                        state.workspace_summary = format!("Runtime target unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.active_tab_id.clear();
                    js_set_active_tab("");
                    state.workspace_summary = format!("Runtime target unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.new_session_request_id => {
            state.new_session_request_id = 0;
            match result {
                Ok(_) => {
                    let request_id = runtime_state();
                    if request_id == 0 {
                        state.new_session_tab_id.clear();
                        state.active_tab_id.clear();
                        js_set_active_tab("");
                        state.status = "New session created: runtime target unavailable".to_string();
                    } else {
                        state.new_session_runtime_request_id = request_id;
                        state.status = "Binding new session".to_string();
                    }
                }
                Err(error) => {
                    state.new_session_tab_id.clear();
                    state.status = format!("New session failed: {}", error.message);
                    state.workspace_summary = format!("New session failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.new_session_runtime_request_id => {
            state.new_session_runtime_request_id = 0;
            let tab_id = std::mem::take(&mut state.new_session_tab_id);
            match result {
                Ok(value) => match parse_runtime_target_for_tab(&value, &tab_id) {
                    Ok(Some(target)) if !target.session_id.is_empty() => {
                        state.workbench.reset_session(&target.session_id);
                        state.composer.clear();
                        state.history_has_older = false;
                        state.history_start_turn = 0;
                        state.history_loading = false;
                        state.active_tab_id = target.tab_id.clone();
                        js_set_active_tab(&target.tab_id);
                        let workspace_request = workspace_snapshot();
                        if workspace_request != 0 {
                            state.workspace_snapshot_request_id = workspace_request;
                        }
                        let request_id = select_session(&target.session_id);
                        if request_id != 0 {
                            state.session_select_request_id = request_id;
                            state.session_select_target = target.session_id.clone();
                            state.status = "Loading new session history".to_string();
                        } else {
                            state.status = format!("New session {}", target.session_id);
                        }
                    }
                    Ok(_) => {
                        state.active_tab_id.clear();
                        js_set_active_tab("");
                        state.status = "New session created: open runtime tab unavailable".to_string();
                    }
                    Err(error) => {
                        state.active_tab_id.clear();
                        js_set_active_tab("");
                        state.workspace_summary = format!("Runtime target unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.active_tab_id.clear();
                    js_set_active_tab("");
                    state.workspace_summary =
                        format!("Runtime target unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.cancel_request_id => {
            state.cancel_request_id = 0;
            match result {
                Ok(value) => {
                    let already_idle = value
                        .get("alreadyIdle")
                        .and_then(Value::as_bool)
                        .unwrap_or(false);
                    let accepted = value
                        .get("accepted")
                        .and_then(Value::as_bool)
                        .unwrap_or(false);
                    let recovery = value
                        .get("recoveryRequired")
                        .and_then(Value::as_bool)
                        .unwrap_or(false);
                    if already_idle {
                        if let Some(session) = state.workbench.active_session().map(str::to_string) {
                            state.workbench.stop_turn(&session, "Turn already idle");
                        }
                        state.status = "Stop settled: turn already idle".to_string();
                    } else if recovery {
                        state.status = "Stop requested; recovery required".to_string();
                    } else if accepted {
                        state.status = "Stop requested".to_string();
                    } else {
                        state.status = "Stop not accepted".to_string();
                    }
                }
                Err(error) => {
                    state.status = format!("Stop failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.history_request_id => {
            state.history_request_id = 0;
            state.history_loading = false;
            match result {
                Ok(value) => match parse_session_history_page(&value) {
                    Ok(page) => {
                        if let Some(session_id) = state.workbench.active_session().map(str::to_string) {
                            let older = history_messages(&page);
                            let added = state.workbench.prepend_messages(&session_id, older);
                            state.history_start_turn = page.start_turn;
                            state.history_has_older = page.has_older;
                            state.status = if added {
                                "Older history loaded".to_string()
                            } else {
                                "No older history".to_string()
                            };
                        }
                    }
                    Err(error) => {
                        state.status = "Older history unavailable".to_string();
                        state.workspace_summary = format!("History unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Older history unavailable".to_string();
                    state.workspace_summary = format!("History unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.workspace_changes_request_id => {
            state.workspace_changes_request_id = 0;
            match result {
                Ok(value) => match parse_workspace_changes(&value) {
                    Ok(files) => {
                        state.diff.files = files
                            .iter()
                            .map(|file| DiffFile {
                                path: file.path.clone(),
                                status: file.status.clone(),
                                lines: Vec::new(),
                            })
                            .collect();
                        state.diff.selected = 0;
                        if let Some(first) = files.first() {
                            let path = first.path.clone();
                            state.status = format!("Workspace changes: {} file(s)", files.len());
                            crate::request_change_detail(state, &path);
                        } else {
                            state.status = "No workspace changes".to_string();
                        }
                    }
                    Err(error) => {
                        state.status = "Workspace changes unavailable".to_string();
                        state.workspace_summary =
                            format!("Workspace changes unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Workspace changes unavailable".to_string();
                    state.workspace_summary =
                        format!("Workspace changes unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.change_detail_request_id => {
            state.change_detail_request_id = 0;
            let path = std::mem::take(&mut state.change_detail_path);
            match result {
                Ok(value) => match parse_workspace_change_detail(&value) {
                    Ok(detail) => {
                        if let Some(file) =
                            state.diff.files.iter_mut().find(|file| file.path == path)
                        {
                            file.lines = detail
                                .lines
                                .iter()
                                .map(|line| DiffLine {
                                    kind: match line.kind.as_str() {
                                        "added" => DiffKind::Added,
                                        "removed" => DiffKind::Removed,
                                        _ => DiffKind::Context,
                                    },
                                    text: line.text.clone(),
                                })
                                .collect();
                            if !detail.source.is_empty() {
                                file.status = detail.source;
                            }
                        }
                        state.status = format!("Diff loaded for {path}");
                    }
                    Err(error) => {
                        state.status = "Change detail unavailable".to_string();
                        state.workspace_summary = format!("Change detail unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Change detail unavailable".to_string();
                    state.workspace_summary =
                        format!("Change detail unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.settings_request_id => {
            state.settings_request_id = 0;
            match result {
                Ok(value) => match parse_settings_summary(&value) {
                    Ok(summary) => {
                        if !summary.default_model.is_empty() {
                            state.settings.model = summary.default_model;
                        }
                        if !summary.approval_mode.is_empty() {
                            state.settings.approval_mode = summary.approval_mode;
                        }
                        if !summary.theme.is_empty() {
                            state.settings.theme = summary.theme;
                        }
                        state.settings.theme_style = summary.theme_style;
                        state.settings.fingerprint = summary.fingerprint;
                        state.settings.models = summary.models;
                        state.settings.loaded_from_service = true;
                        let preserved = std::mem::take(&mut state.settings_refresh_status);
                        state.status = if preserved.is_empty() {
                            "Settings loaded from service".to_string()
                        } else {
                            preserved
                        };
                    }
                    Err(error) => {
                        state.status = "Settings unavailable".to_string();
                        state.workspace_summary = format!("Settings unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Settings unavailable".to_string();
                    state.workspace_summary = format!("Settings unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.settings_update_request_id => {
            state.settings_update_request_id = 0;
            let pending = std::mem::take(&mut state.settings_pending_theme);
            match result {
                Ok(_) => {
                    if !pending.is_empty() {
                        state.settings.theme = pending;
                    }
                    state.settings.saved_revision += 1;
                    state.settings.loaded_from_service = true;
                    state.status = "Theme setting saved".to_string();
                }
                Err(error) => {
                    state.status = format!("Theme setting failed: {}", error.message);
                    state.workspace_summary = format!("Theme setting failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.settings_model_request_id => {
            state.settings_model_request_id = 0;
            let pending = std::mem::take(&mut state.settings_pending_model);
            match result {
                Ok(value) => {
                    let persisted = value
                        .get("persisted")
                        .and_then(Value::as_bool)
                        .unwrap_or(false);
                    if persisted {
                        if !pending.is_empty() {
                            state.settings.model = pending;
                        }
                        state.settings.saved_revision += 1;
                        state.settings.loaded_from_service = true;
                        let refresh_id = crate::web_bridge::settings();
                        if refresh_id != 0 {
                            state.settings_request_id = refresh_id;
                            state.settings_refresh_status = "Model setting saved".to_string();
                        }
                        state.status = "Model setting saved".to_string();
                    } else {
                        let issues: Vec<String> = value
                            .get("issues")
                            .and_then(Value::as_array)
                            .map(|items| {
                                items
                                    .iter()
                                    .filter_map(|issue| {
                                        issue.get("message").and_then(Value::as_str)
                                    })
                                    .map(str::trim)
                                    .filter(|message| !message.is_empty())
                                    .map(str::to_string)
                                    .collect()
                            })
                            .unwrap_or_default();
                        state.status = "Model setting failed".to_string();
                        if !issues.is_empty() {
                            state.workspace_summary =
                                format!("Model setting failed: {}", issues.join("; "));
                        }
                    }
                }
                Err(error) => {
                    state.status = format!("Model setting failed: {}", error.message);
                    state.workspace_summary = format!("Model setting failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.settings_approval_request_id => {
            state.settings_approval_request_id = 0;
            let pending = std::mem::take(&mut state.settings_pending_approval);
            match result {
                Ok(_) => {
                    if !pending.is_empty() {
                        state.settings.approval_mode = pending;
                    }
                    state.settings.saved_revision += 1;
                    state.settings.loaded_from_service = true;
                    state.status = "Approval mode setting saved".to_string();
                }
                Err(error) => {
                    state.status = format!("Approval mode setting failed: {}", error.message);
                    state.workspace_summary =
                        format!("Approval mode setting failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.updater_request_id => {
            state.updater_request_id = 0;
            state.updater.pending_action = None;
            match result {
                Ok(value) => match parse_update_info(&value) {
                    Ok(summary) => {
                        if !summary.current.is_empty() {
                            state.updater.version = summary.current;
                        }
                        if !summary.channel.is_empty() {
                            state.updater.channel = summary.channel;
                        }
                        if !summary.latest.is_empty() {
                            state.updater.latest = summary.latest;
                        }
                        state.updater.available = summary.available;
                        if !summary.error.is_empty() {
                            state.updater.status = format!("error: {}", summary.error);
                            state.status = "Update check failed".to_string();
                            state.workspace_summary =
                                format!("Update check failed: {}", summary.error);
                        } else if summary.available {
                            state.updater.status = "update available".to_string();
                            state.status = "Update available".to_string();
                        } else {
                            state.updater.status = "up-to-date".to_string();
                            state.status = "Up to date".to_string();
                        }
                    }
                    Err(error) => {
                        state.updater.status = "invalid response".to_string();
                        state.status = "Update check failed".to_string();
                        state.workspace_summary = format!("Update check failed: {error}");
                    }
                },
                Err(error) => {
                    state.updater.status = format!("error: {}", error.message);
                    state.status = "Update check failed".to_string();
                    state.workspace_summary = format!("Update check failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.modules_request_id => {
            state.modules_request_id = 0;
            match result {
                Ok(value) => match parse_modules(&value) {
                    Ok(modules) => {
                        state.plugins.modules = modules
                            .into_iter()
                            .map(|module| ModuleItem {
                                id: module.id,
                                installed: module.installed,
                                enabled: module.enabled,
                                source: module.source,
                            })
                            .collect();
                    }
                    Err(error) => {
                        state.plugins.modules.clear();
                        state.workspace_summary = format!("Modules unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.plugins.modules.clear();
                    state.workspace_summary =
                        format!("Modules unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.official_discover_request_id => {
            state.official_discover_request_id = 0;
            match result {
                Ok(value) => match parse_official_plugins(&value) {
                    Ok(plugins) => {
                        let count = plugins.len();
                        state.plugins.official_plugins = plugins
                            .into_iter()
                            .map(|plugin| OfficialPluginItem {
                                id: plugin.id,
                                name: plugin.name,
                                version: plugin.version,
                                description: plugin.description,
                                platform: plugin.platform,
                                arch: plugin.arch,
                            })
                            .collect();
                        state.plugins.official_discovered = true;
                        state.plugins.official_status =
                            format!("Official plugins discovered: {count}");
                        state.status = state.plugins.official_status.clone();
                    }
                    Err(error) => {
                        state.plugins.official_plugins.clear();
                        state.plugins.official_discovered = true;
                        state.plugins.official_status =
                            format!("Official plugin discovery failed: {error}");
                        state.status = state.plugins.official_status.clone();
                    }
                },
                Err(error) => {
                    state.plugins.official_plugins.clear();
                    state.plugins.official_discovered = true;
                    state.plugins.official_status =
                        format!("Official plugin discovery failed: {}", error.message);
                    state.status = state.plugins.official_status.clone();
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.official_plan_request_id => {
            state.official_plan_request_id = 0;
            match result {
                Ok(value) => match parse_official_plugin_plan(&value) {
                    Ok(plan) if !plan.plan_id.is_empty() => {
                        state.plugins.official_plan_id = plan.plan_id.clone();
                        state.plugins.official_plan_summary = format!(
                            "Official plan {} · root {} · {} action(s) · {} warning(s)",
                            plan.plan_id, plan.root_id, plan.action_count, plan.warning_count
                        );
                        state.plugins.official_status = "Official plugin plan ready".to_string();
                        state.status = state.plugins.official_status.clone();
                    }
                    Ok(_) => {
                        state.plugins.official_plan_id.clear();
                        state.plugins.official_plan_summary.clear();
                        state.plugins.official_status =
                            "Official plugin plan unavailable".to_string();
                        state.status = state.plugins.official_status.clone();
                    }
                    Err(error) => {
                        state.plugins.official_plan_id.clear();
                        state.plugins.official_plan_summary.clear();
                        state.plugins.official_status =
                            format!("Official plugin plan failed: {error}");
                        state.status = state.plugins.official_status.clone();
                    }
                },
                Err(error) => {
                    state.plugins.official_plan_id.clear();
                    state.plugins.official_plan_summary.clear();
                    state.plugins.official_status =
                        format!("Official plugin plan failed: {}", error.message);
                    state.status = state.plugins.official_status.clone();
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.official_install_request_id => {
            state.official_install_request_id = 0;
            match result {
                Ok(_) => {
                    state.plugins.official_status = "Official plugin installed".to_string();
                    state.plugins.official_plan_id.clear();
                    state.plugins.official_plan_summary.clear();
                    state.status = state.plugins.official_status.clone();
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                    }
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                    let actions_id = crate::web_bridge::extension_actions(&state.active_tab_id);
                    if actions_id != 0 {
                        state.extension_actions_request_id = actions_id;
                    }
                }
                Err(error) => {
                    state.plugins.official_status =
                        format!("Official plugin install failed: {}", error.message);
                    state.status = state.plugins.official_status.clone();
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.plugin_remove_request_id => {
            state.plugin_remove_request_id = 0;
            state.plugin_remove_confirm.clear();
            let name = std::mem::take(&mut state.plugin_remove_name);
            match result {
                Ok(_) => {
                    state.plugins.items.retain(|item| item.id != name);
                    state.plugins.pending_action = None;
                    state.status = format!("Removed plugin {name}");
                    state.workspace_summary = state.status.clone();
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                    }
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                    let actions_id = crate::web_bridge::extension_actions(&state.active_tab_id);
                    if actions_id != 0 {
                        state.extension_actions_request_id = actions_id;
                    }
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("Plugin removal failed: {}", error.message);
                    state.workspace_summary = state.status.clone();
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                    }
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.plugin_install_plan_request_id => {
            state.plugin_install_plan_request_id = 0;
            match result {
                Ok(value) => match parse_plugin_install_plan_response(&value) {
                    Ok(plan) if plan.ok => {
                        state.plugins.install_plan_id = plan.plan_id.clone();
                        state.plugins.install_summary = format!(
                            "Plan {} · {} action(s) · {} warning(s)",
                            plan.plan_id, plan.action_count, plan.warning_count
                        );
                        state.plugins.install_status = if plan.applied {
                            "Plugin already installed".to_string()
                        } else {
                            "Plugin install plan ready".to_string()
                        };
                        state.status = state.plugins.install_status.clone();
                    }
                    Ok(plan) => {
                        state.plugins.install_plan_id.clear();
                        state.plugins.install_summary.clear();
                        state.plugins.install_status = if plan.error.is_empty() {
                            "Plugin install plan unavailable".to_string()
                        } else {
                            format!("Plugin install plan failed: {}", plan.error)
                        };
                        state.status = state.plugins.install_status.clone();
                    }
                    Err(error) => {
                        state.plugins.install_plan_id.clear();
                        state.plugins.install_summary.clear();
                        state.plugins.install_status = format!("Plugin install plan failed: {error}");
                        state.status = state.plugins.install_status.clone();
                    }
                },
                Err(error) => {
                    state.plugins.install_plan_id.clear();
                    state.plugins.install_summary.clear();
                    state.plugins.install_status =
                        format!("Plugin install plan failed: {}", error.message);
                    state.status = state.plugins.install_status.clone();
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.plugin_install_apply_request_id => {
            state.plugin_install_apply_request_id = 0;
            match result {
                Ok(value) => match parse_plugin_install_plan_response(&value) {
                    Ok(plan) if plan.ok && plan.applied => {
                        state.plugins.install_status = "Plugin installed".to_string();
                        state.plugins.install_plan_id.clear();
                        state.plugins.install_summary.clear();
                        state.plugins.install_source.clear();
                        let refresh_id = crate::web_bridge::plugins();
                        if refresh_id != 0 {
                            state.plugins_request_id = refresh_id;
                        }
                        let modules_id = crate::web_bridge::modules();
                        if modules_id != 0 {
                            state.modules_request_id = modules_id;
                        }
                        let actions_id = crate::web_bridge::extension_actions(&state.active_tab_id);
                        if actions_id != 0 {
                            state.extension_actions_request_id = actions_id;
                        }
                        state.status = state.plugins.install_status.clone();
                    }
                    Ok(plan) => {
                        state.plugins.install_status = if plan.error.is_empty() {
                            "Plugin install failed".to_string()
                        } else {
                            format!("Plugin install failed: {}", plan.error)
                        };
                        state.status = state.plugins.install_status.clone();
                    }
                    Err(error) => {
                        state.plugins.install_status = format!("Plugin install failed: {error}");
                        state.status = state.plugins.install_status.clone();
                    }
                },
                Err(error) => {
                    state.plugins.install_status =
                        format!("Plugin install failed: {}", error.message);
                    state.status = state.plugins.install_status.clone();
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.extension_actions_request_id => {
            state.extension_actions_request_id = 0;
            match result {
                Ok(value) => match parse_extension_actions(&value) {
                    Ok(actions) => {
                        state.plugins.extension_actions = actions
                            .into_iter()
                            .map(|action| ExtensionActionItem {
                                plugin: action.plugin,
                                action: action.action,
                                slash: action.slash,
                                description: action.description,
                            })
                            .collect();
                    }
                    Err(error) => {
                        state.plugins.extension_actions.clear();
                        state.workspace_summary =
                            format!("Extension actions unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.plugins.extension_actions.clear();
                    state.workspace_summary =
                        format!("Extension actions unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.marketplace_resolve_request_id => {
            state.marketplace_resolve_request_id = 0;
            let requested_name = std::mem::take(&mut state.marketplace_resolve_name);
            match result {
                Ok(value) => match parse_mcp_marketplace_entry(&value) {
                    Ok(entry) => {
                        if !entry.installable {
                            state.plugins.pending_action = None;
                            let reason = if entry.unavailable_reason.trim().is_empty() {
                                "registry entry is unavailable".to_string()
                            } else {
                                entry.unavailable_reason.trim().to_string()
                            };
                            state.status = format!("MCP server {} cannot be installed: {reason}", entry.name);
                            state.workspace_summary = state.status.clone();
                        } else {
                            let local_name = if entry.suggested_name.trim().is_empty() {
                                entry.name.clone()
                            } else {
                                entry.suggested_name.clone()
                            };
                            let args_json = serde_json::to_string(&entry.args)
                                .unwrap_or_else(|_| "[]".into());
                            let request_id = crate::web_bridge::install_mcp_server(
                                &local_name,
                                &entry.transport,
                                &entry.command,
                                &args_json,
                                &entry.url,
                                "",
                                "",
                            );
                            if request_id == 0 {
                                state.plugins.pending_action = None;
                                state.status = "MCP server install not sent: Web service target unavailable".into();
                            } else {
                                state.mcp_add_request_id = request_id;
                                state.mcp_add_pending_name = local_name.clone();
                                state.plugins.pending_action =
                                    Some(format!("mcp-add:{local_name}"));
                                state.status = format!("Adding MCP server {local_name}");
                            }
                        }
                    }
                    Err(error) => {
                        state.plugins.pending_action = None;
                        state.status = format!("MCP marketplace resolve failed: {error}");
                        state.workspace_summary = state.status.clone();
                    }
                },
                Err(error) => {
                    state.plugins.pending_action = None;
                    let label = if requested_name.is_empty() {
                        "MCP marketplace".to_string()
                    } else {
                        format!("MCP marketplace {requested_name}")
                    };
                    state.status = format!("{label} resolve failed: {}", error.message);
                    state.workspace_summary = state.status.clone();
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.marketplace_request_id => {
            state.marketplace_request_id = 0;
            match result {
                Ok(value) => match parse_mcp_marketplace(&value) {
                    Ok(view) => {
                        state.plugins.pending_action = None;
                        state.plugins.marketplace = view
                            .servers
                            .into_iter()
                            .map(|entry| crate::McpMarketplaceItem {
                                name: entry.name,
                                suggested_name: entry.suggested_name,
                                title: entry.title,
                                description: entry.description,
                                version: entry.version,
                                repository_url: entry.repository_url,
                                installable: entry.installable,
                                unavailable_reason: entry.unavailable_reason,
                                transport: entry.transport,
                                command: entry.command,
                                args: entry.args,
                                url: entry.url,
                            })
                            .collect();
                        state.plugins.marketplace_warning = view.warning;
                        let mut status = format!(
                            "MCP marketplace: {} server(s)",
                            state.plugins.marketplace.len()
                        );
                        if view.cached {
                            status.push_str(" (cached)");
                        }
                        state.status = status;
                    }
                    Err(error) => {
                        state.plugins.pending_action = None;
                        state.plugins.marketplace.clear();
                        state.plugins.marketplace_warning.clear();
                        state.status = format!("MCP marketplace failed: {error}");
                        state.workspace_summary = format!("MCP marketplace failed: {error}");
                    }
                },
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.plugins.marketplace.clear();
                    state.plugins.marketplace_warning.clear();
                    state.status = format!("MCP marketplace failed: {}", error.message);
                    state.workspace_summary = format!("MCP marketplace failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_servers_request_id => {
            state.mcp_servers_request_id = 0;
            match result {
                Ok(value) => match parse_mcp_servers(&value) {
                    Ok(servers) => {
                        state.plugins.servers = servers
                            .into_iter()
                            .map(|server| McpServerItem {
                                name: server.name,
                                transport: server.transport,
                                status: server.status,
                                enabled: server.enabled,
                                tools: server.tools,
                                error: server.error,
                                configured: server.configured,
                                command: server.command,
                                args: server.args,
                                url: server.url,
                                auth_status: server.auth_status,
                                auth_url: server.auth_url,
                                auth_configured: server.auth_configured,
                                env_keys: server.env_keys,
                                header_keys: server.header_keys,
                                tool_list: server
                                    .tool_list
                                    .into_iter()
                                    .map(|tool| crate::McpToolItem {
                                        name: tool.name,
                                        description: tool.description,
                                        read_only: tool.read_only,
                                        destructive: tool.destructive,
                                        schema_error: tool.schema_error,
                                    })
                                    .collect(),
                            })
                            .collect();
                    }
                    Err(error) => {
                        state.plugins.servers.clear();
                        state.workspace_summary = format!("MCP servers unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.plugins.servers.clear();
                    state.workspace_summary =
                        format!("MCP servers unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_toggle_request_id => {
            state.mcp_toggle_request_id = 0;
            let name = std::mem::take(&mut state.mcp_toggle_name);
            let enabled = state.mcp_toggle_enabled;
            match result {
                Ok(_) => {
                    state.plugins.pending_action = None;
                    state.status = format!(
                        "MCP server {name} {}",
                        if enabled { "enabled" } else { "disabled" }
                    );
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server update failed: {}", error.message);
                    state.workspace_summary =
                        format!("MCP server update failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_clear_auth_request_id => {
            state.mcp_clear_auth_request_id = 0;
            let name = std::mem::take(&mut state.mcp_clear_auth_name);
            match result {
                Ok(_) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server {name} authentication cleared");
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server auth clear failed: {}", error.message);
                    state.workspace_summary =
                        format!("MCP server auth clear failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_auth_request_id => {
            state.mcp_auth_request_id = 0;
            let name = std::mem::take(&mut state.mcp_auth_name);
            match result {
                Ok(_) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server {name} authenticated");
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server authentication failed: {}", error.message);
                    state.workspace_summary =
                        format!("MCP server authentication failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_update_request_id => {
            state.mcp_update_request_id = 0;
            let name = std::mem::take(&mut state.mcp_update_name);
            match result {
                Ok(_) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server {name} updated");
                    state.mcp_edit_name.clear();
                    state.mcp_add_open = false;
                    state.mcp_add_name.clear();
                    state.mcp_add_transport.clear();
                    state.mcp_add_command.clear();
                    state.mcp_add_args.clear();
                    state.mcp_add_url.clear();
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server update failed: {}", error.message);
                    state.workspace_summary =
                        format!("MCP server update failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_add_request_id => {
            state.mcp_add_request_id = 0;
            let pending_name = std::mem::take(&mut state.mcp_add_pending_name);
            match result {
                Ok(value) => match parse_mcp_install_result(&value) {
                    Ok(outcome) if outcome.state == "ready" => {
                        state.plugins.pending_action = None;
                        state.status = format!("MCP server {} added", outcome.name);
                        state.workspace_summary = format!(
                            "MCP server {} ready with {} tools",
                            outcome.name, outcome.tool_count
                        );
                        state.mcp_add_name.clear();
                        state.mcp_add_transport.clear();
                        state.mcp_add_command.clear();
                        state.mcp_add_args.clear();
                        state.mcp_add_url.clear();
                        state.mcp_add_env.clear();
                        state.mcp_add_headers.clear();
                        state.mcp_add_open = false;
                        state.plugins.marketplace_open = false;
                        state.plugins.marketplace.clear();
                        state.plugins.marketplace_warning.clear();
                    }
                    Ok(outcome) => {
                        state.plugins.pending_action = None;
                        let message = if outcome.message.is_empty() {
                            outcome.state
                        } else {
                            outcome.message
                        };
                        state.status = format!("MCP server add failed: {message}");
                        state.workspace_summary =
                            format!("MCP server add failed: {message}");
                    }
                    Err(error) => {
                        state.plugins.pending_action = None;
                        state.status = format!("MCP server add failed: {error}");
                        state.workspace_summary =
                            format!("MCP server add failed: {error}");
                    }
                },
                Err(error) => {
                    state.plugins.pending_action = None;
                    let label = if pending_name.is_empty() {
                        "MCP server".to_string()
                    } else {
                        format!("MCP server {pending_name}")
                    };
                    state.status = format!("{label} add failed: {}", error.message);
                    state.workspace_summary =
                        format!("{label} add failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_reconnect_request_id => {
            state.mcp_reconnect_request_id = 0;
            let name = std::mem::take(&mut state.mcp_reconnect_name);
            match result {
                Ok(_) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server {name} reconnected");
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server reconnect failed: {}", error.message);
                    state.workspace_summary =
                        format!("MCP server reconnect failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.mcp_remove_request_id => {
            state.mcp_remove_request_id = 0;
            state.mcp_remove_confirm.clear();
            let name = std::mem::take(&mut state.mcp_remove_name);
            match result {
                Ok(_) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server {name} removed");
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("MCP server remove failed: {}", error.message);
                    state.workspace_summary =
                        format!("MCP server remove failed: {}", error.message);
                }
            }
            let refresh_id = crate::web_bridge::mcp_servers();
            if refresh_id != 0 {
                state.mcp_servers_request_id = refresh_id;
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.plugins_request_id => {
            state.plugins_request_id = 0;
            let preserved = std::mem::take(&mut state.plugins_refresh_status);
            match result {
                Ok(value) => match parse_plugins(&value) {
                    Ok(plugins) => {
                        let count = plugins.len();
                        state.plugins.items = plugins
                            .into_iter()
                            .map(|plugin| {
                                let mut capabilities = Vec::new();
                                if plugin.skills > 0 {
                                    capabilities.push(format!("skills {}", plugin.skills));
                                }
                                if plugin.commands > 0 {
                                    capabilities.push(format!("commands {}", plugin.commands));
                                }
                                if plugin.hooks > 0 {
                                    capabilities.push(format!("hooks {}", plugin.hooks));
                                }
                                if plugin.mcp_servers > 0 {
                                    capabilities.push(format!("MCP {}", plugin.mcp_servers));
                                }
                                if plugin.agents > 0 {
                                    capabilities.push(format!("agents {}", plugin.agents));
                                }
                                if capabilities.is_empty() {
                                    capabilities.push("no capabilities".to_string());
                                }
                                PluginItem {
                                    id: plugin.name.clone(),
                                    name: plugin.name,
                                    version: plugin.version,
                                    enabled: plugin.enabled,
                                    trust: String::new(),
                                    capabilities: capabilities.join(" · "),
                                    error: plugin.error,
                                }
                            })
                            .collect();
                        state.plugins.service_loaded = true;
                        state.plugins.pending_action = None;
                        state.status = if preserved.is_empty() {
                            format!("Plugins loaded: {count} plugin(s)")
                        } else {
                            preserved
                        };
                    }
                    Err(error) => {
                        state.plugins.service_loaded = true;
                        state.plugins.items.clear();
                        state.plugins.pending_action = None;
                        state.status = "Plugins unavailable".to_string();
                        state.workspace_summary = format!("Plugins unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = "Plugins unavailable".to_string();
                    state.workspace_summary = format!("Plugins unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.module_toggle_request_id => {
            state.module_toggle_request_id = 0;
            let name = std::mem::take(&mut state.module_toggle_name);
            let enabled = state.module_toggle_enabled;
            match result {
                Ok(_) => {
                    let status = format!(
                        "Module {name} {}",
                        if enabled { "enabled" } else { "disabled" }
                    );
                    state.plugins.pending_action = None;
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                    }
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                    state.status = status;
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("Module update failed: {}", error.message);
                    state.workspace_summary =
                        format!("Module update failed: {}", error.message);
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.module_remove_request_id => {
            state.module_remove_request_id = 0;
            state.module_remove_confirm.clear();
            let name = std::mem::take(&mut state.module_remove_name);
            match result {
                Ok(_) => {
                    let status = format!("Module {name} uninstalled");
                    state.plugins.pending_action = None;
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                    }
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                    state.status = status;
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("Module uninstall failed: {}", error.message);
                    state.workspace_summary =
                        format!("Module uninstall failed: {}", error.message);
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.plugin_toggle_request_id => {
            state.plugin_toggle_request_id = 0;
            let name = std::mem::take(&mut state.plugin_toggle_name);
            match result {
                Ok(_) => {
                    let status = format!("Plugin {name} updated");
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                        state.plugins_refresh_status = status.clone();
                    }
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                    let actions_id = crate::web_bridge::extension_actions(&state.active_tab_id);
                    if actions_id != 0 {
                        state.extension_actions_request_id = actions_id;
                    }
                    state.status = status;
                }
                Err(error) => {
                    state.plugins.pending_action = None;
                    state.status = format!("Plugin update failed: {}", error.message);
                    state.workspace_summary =
                        format!("Plugin update failed: {}", error.message);
                    let refresh_id = crate::web_bridge::plugins();
                    if refresh_id != 0 {
                        state.plugins_request_id = refresh_id;
                    }
                    let modules_id = crate::web_bridge::modules();
                    if modules_id != 0 {
                        state.modules_request_id = modules_id;
                    }
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.terminal_workspace_request_id => {
            state.terminal_workspace_request_id = 0;
            match result {
                Ok(value) => match parse_terminal_workspace(&value) {
                    Ok(workspace) => {
                        state.terminal.service_loaded = true;
                        state.terminal.available = workspace.available;
                        state.terminal.read_only = workspace.read_only;
                        state.terminal.reason = workspace.reason.clone();
                        state.terminal.shells = workspace
                            .shells
                            .iter()
                            .map(|shell| shell.label.clone())
                            .collect();
                        state.terminal.shell_ids = workspace
                            .shells
                            .iter()
                            .map(|shell| shell.id.clone())
                            .collect();
                        if !workspace.sessions.is_empty() {
                            state.terminal.tabs = workspace
                                .sessions
                                .iter()
                                .map(|session| TerminalTab {
                                    id: session.id.clone(),
                                    title: session.title.clone(),
                                    lines: Vec::new(),
                                    running: session.running,
                                    service_session: true,
                                })
                                .collect();
                            state.terminal.active = 0;
                        } else if state
                            .terminal
                            .tabs
                            .first()
                            .is_some_and(|tab| tab.id == "shell-1")
                        {
                            let title = workspace
                                .shells
                                .first()
                                .map(|shell| shell.label.clone())
                                .unwrap_or_else(|| "shell".to_string());
                            state.terminal.tabs = vec![TerminalTab {
                                id: String::new(),
                                title,
                                lines: Vec::new(),
                                running: false,
                                service_session: false,
                            }];
                            state.terminal.active = 0;
                        }
                        state.status = if workspace.available {
                            "Terminal workspace loaded".to_string()
                        } else {
                            "Terminal unavailable".to_string()
                        };
                    }
                    Err(error) => {
                        state.status = "Terminal workspace unavailable".to_string();
                        state.workspace_summary =
                            format!("Terminal workspace unavailable: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Terminal workspace unavailable".to_string();
                    state.workspace_summary =
                        format!("Terminal workspace unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.shell_request_id => {
            state.shell_request_id = 0;
            match result {
                Ok(_) => {
                    if !state.shell_turn_active {
                        state.status = "Shell command finished".to_string();
                    }
                }
                Err(error) => {
                    state.status = format!("Shell command failed: {}", error.message);
                    state.workspace_summary = format!("Shell command failed: {}", error.message);
                    finish_terminal_command(state);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.terminal_create_request_id => {
            state.terminal_create_request_id = 0;
            match result {
                Ok(value) => match parse_terminal_session(&value) {
                    Ok(session) => {
                        let title = if session.title.trim().is_empty() {
                            if session.shell.trim().is_empty() {
                                "shell".to_string()
                            } else {
                                session.shell.clone()
                            }
                        } else {
                            session.title.clone()
                        };
                        let tab = TerminalTab {
                            id: session.id.clone(),
                            title,
                            lines: Vec::new(),
                            running: session.running,
                            service_session: true,
                        };
                        if let Some(index) = state
                            .terminal
                            .tabs
                            .iter()
                            .position(|existing| existing.service_session && existing.id == session.id)
                        {
                            state.terminal.tabs[index] = tab;
                            state.terminal.active = index;
                        } else {
                            state.terminal.tabs.push(tab);
                            state.terminal.active = state.terminal.tabs.len() - 1;
                        }
                        crate::request_terminal_output(state);
                        state.status = "Terminal session created".to_string();
                    }
                    Err(error) => {
                        state.status = "Terminal session failed".to_string();
                        state.workspace_summary = format!("Terminal session failed: {error}");
                    }
                },
                Err(error) => {
                    state.status = "Terminal session failed".to_string();
                    state.workspace_summary = format!("Terminal session failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.terminal_write_request_id => {
            state.terminal_write_request_id = 0;
            match result {
                Ok(_) => {
                    state.status = "Terminal command sent".to_string();
                    crate::request_terminal_output(state);
                }
                Err(error) => {
                    state.status = format!("Terminal write failed: {}", error.message);
                    state.workspace_summary =
                        format!("Terminal write failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.terminal_output_request_id => {
            state.terminal_output_request_id = 0;
            match result {
                Ok(Value::String(raw)) => {
                    let output = sanitize_terminal_output(&raw);
                    if let Some(tab) = state
                        .terminal
                        .tabs
                        .get_mut(state.terminal.active)
                        .filter(|tab| tab.service_session)
                    {
                        tab.lines = if output.is_empty() {
                            Vec::new()
                        } else {
                            output.lines().map(str::to_string).collect()
                        };
                    }
                    state.status = "Terminal output refreshed".to_string();
                }
                Ok(_) => {
                    state.status = "Terminal output unavailable".to_string();
                }
                Err(error) => {
                    state.status = format!("Terminal output unavailable: {}", error.message);
                    state.workspace_summary =
                        format!("Terminal output unavailable: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.terminal_close_request_id => {
            state.terminal_close_request_id = 0;
            let closing = std::mem::take(&mut state.terminal_closing_session_id);
            match result {
                Ok(_) => {
                    if let Some(index) = state
                        .terminal
                        .tabs
                        .iter()
                        .position(|tab| tab.service_session && tab.id == closing)
                    {
                        state.terminal.tabs.remove(index);
                        if state.terminal.tabs.is_empty() {
                            state.terminal.tabs.push(TerminalTab {
                                id: String::new(),
                                title: "Default shell".to_string(),
                                lines: Vec::new(),
                                running: false,
                                service_session: false,
                            });
                        }
                        state.terminal.active = state
                            .terminal
                            .active
                            .min(state.terminal.tabs.len().saturating_sub(1));
                    }
                    state.status = "Terminal session closed".to_string();
                }
                Err(error) => {
                    state.status = format!("Terminal close failed: {}", error.message);
                    state.workspace_summary =
                        format!("Terminal close failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { id, result } if id != 0 && id == state.panel_action_request_id => {
            state.panel_action_request_id = 0;
            let name = std::mem::take(&mut state.panel_action_name);
            match result {
                Ok(Value::String(message)) if !message.trim().is_empty() => {
                    state.status = message;
                }
                Ok(_) => {
                    state.status = format!("Extension action completed: {name}");
                }
                Err(error) => {
                    state.status = format!("Extension action failed: {}", error.message);
                    state.workspace_summary =
                        format!("Extension action failed: {}", error.message);
                }
            }
        }
        WebFrame::Reply { result: Err(error), .. } => {
            state.workspace_summary = format!("Service data unavailable: {}", error.message);
        }
        WebFrame::Event { event, args } => {
            if event == "agent:event" {
                if let Some(payload) = args.first() {
                    apply_agent_event(state, payload);
                }
            }
        }
        WebFrame::Reply { .. } | WebFrame::Other => {}
    }
}

#[cfg(target_arch = "wasm32")]
pub fn start(handle: AppHandle<UiState>) {
    handle.update(|state, _tx| {
        state.service = ServiceConnection::Connecting;
        state.status = "Connecting to Deepzora service".to_string();
        state.active_tab_id.clear();
        state.cancel_request_id = 0;
        state.history_start_turn = 0;
        state.history_has_older = false;
        state.history_loading = false;
        state.history_request_id = 0;
        state.session_select_request_id = 0;
        state.session_select_target.clear();
        state.runtime_target_request_id = 0;
        state.workspace_snapshot_request_id = 0;
        state.new_session_request_id = 0;
        state.new_session_runtime_request_id = 0;
        state.new_session_tab_id.clear();
        state.workspace_changes_request_id = 0;
        state.change_detail_request_id = 0;
        state.change_detail_path.clear();
        state.settings_request_id = 0;
        state.settings_update_request_id = 0;
        state.settings_pending_theme.clear();
        state.settings_approval_request_id = 0;
        state.settings_pending_approval.clear();
        state.settings_model_request_id = 0;
        state.settings_pending_model.clear();
        state.settings_refresh_status.clear();
        state.plugins_request_id = 0;
        state.modules_request_id = 0;
        state.extension_actions_request_id = 0;
        state.plugins.extension_actions.clear();
        state.plugin_install_plan_request_id = 0;
        state.plugin_install_apply_request_id = 0;
        state.plugin_remove_request_id = 0;
        state.plugin_remove_name.clear();
        state.plugin_remove_confirm.clear();
        state.official_discover_request_id = 0;
        state.official_plan_request_id = 0;
        state.official_install_request_id = 0;
        state.plugins.official_plugins.clear();
        state.plugins.official_plan_id.clear();
        state.plugins.official_plan_summary.clear();
        state.plugins.official_status.clear();
        state.plugins.official_source.clear();
        state.plugins.official_discovered = false;
        state.plugins.official_selected_id.clear();
        state.plugins.official_selected_version.clear();
        state.plugins.install_plan_id.clear();
        state.plugins.install_summary.clear();
        state.plugins.install_status.clear();
        state.plugins.install_source.clear();
        state.mcp_servers_request_id = 0;
        state.mcp_toggle_request_id = 0;
        state.mcp_toggle_name.clear();
        state.mcp_toggle_enabled = false;
        state.mcp_reconnect_request_id = 0;
        state.mcp_reconnect_name.clear();
        state.mcp_remove_request_id = 0;
        state.mcp_remove_name.clear();
        state.mcp_remove_confirm.clear();
        state.marketplace_request_id = 0;
        state.marketplace_resolve_request_id = 0;
        state.marketplace_resolve_name.clear();
        state.plugins.marketplace_open = false;
        state.plugins.marketplace.clear();
        state.plugins.marketplace_warning.clear();
        state.plugins.marketplace_query.clear();
        state.mcp_add_request_id = 0;
        state.mcp_add_pending_name.clear();
        state.mcp_update_request_id = 0;
        state.mcp_update_name.clear();
        state.mcp_clear_auth_request_id = 0;
        state.mcp_clear_auth_name.clear();
        state.mcp_auth_request_id = 0;
        state.mcp_auth_name.clear();
        state.mcp_edit_name.clear();
        state.mcp_tools_open.clear();
        state.mcp_add_open = false;
        state.mcp_add_name.clear();
        state.mcp_add_transport.clear();
        state.mcp_add_command.clear();
        state.mcp_add_args.clear();
        state.mcp_add_url.clear();
        state.plugins_refresh_status.clear();
        state.plugin_toggle_request_id = 0;
        state.plugin_toggle_name.clear();
        state.module_toggle_request_id = 0;
        state.module_toggle_name.clear();
        state.module_toggle_enabled = false;
        state.module_remove_request_id = 0;
        state.module_remove_name.clear();
        state.module_remove_confirm.clear();
        state.updater_request_id = 0;
        state.terminal_workspace_request_id = 0;
        state.terminal_create_request_id = 0;
        state.terminal_write_request_id = 0;
        state.terminal_output_request_id = 0;
        state.terminal_close_request_id = 0;
        state.terminal_closing_session_id.clear();
        state.shell_request_id = 0;
        state.shell_turn_active = false;
        state.terminal_output_buffer.clear();
        state.terminal.service_loaded = false;
        state.panel_assignment = None;
        state.panel_action_request_id = 0;
        state.panel_action_name.clear();
        state.mcp_error.clear();
        state.mcp_inputs.clear();
    });

    let client = Arc::new(Mutex::new(WebClient::new()));

    let frame_handle = handle.clone();
    let frame_client = Arc::clone(&client);
    let on_frame = Closure::<dyn FnMut(String)>::new(move |raw: String| {
        let handle = frame_handle.clone();
        let client = Arc::clone(&frame_client);
        handle.update_if(move |state, _tx| {
            handle_frame(state, &raw, &client);
            true
        });
    });

    let close_handle = handle.clone();
    let on_close = Closure::<dyn FnMut(i32)>::new(move |code: i32| {
        let handle = close_handle.clone();
        handle.update_if(move |state, _tx| {
            if matches!(state.service, ServiceConnection::Failed(_)) {
                return false;
            }
            fail(state, close_message(code));
            true
        });
    });

    let error_handle = handle.clone();
    let on_error = Closure::<dyn FnMut(String)>::new(move |message: String| {
        let handle = error_handle.clone();
        handle.update_if(move |state, _tx| {
            fail(state, message.clone());
            true
        });
    });

    js_start(
        on_frame.as_ref().unchecked_ref(),
        on_close.as_ref().unchecked_ref(),
        on_error.as_ref().unchecked_ref(),
    );
    on_frame.forget();
    on_close.forget();
    on_error.forget();
}

#[cfg(not(target_arch = "wasm32"))]
pub fn start(handle: AppHandle<UiState>) {
    crate::native_bridge::start_from_env(handle);
}

pub fn submit_message(input: &str) -> bool {
    js_submit_message(input)
}

pub fn invoke_extension_action(tab_id: &str, name: &str, args_json: &str) -> u64 {
    js_invoke_extension_action(tab_id, name, args_json) as u64
}

pub fn resolve_prompt(
    prompt_id: &str,
    turn_id: &str,
    runtime_epoch: &str,
    kind: &str,
    allow: bool,
    session_wide: bool,
) -> bool {
    if prompt_id.trim().is_empty() || turn_id.trim().is_empty() {
        return false;
    }
    js_resolve_prompt(prompt_id, turn_id, runtime_epoch, kind, allow, session_wide)
}

pub fn resolve_ask(
    prompt_id: &str,
    turn_id: &str,
    runtime_epoch: &str,
    kind: &str,
    questions_json: &str,
) -> bool {
    if prompt_id.trim().is_empty() || turn_id.trim().is_empty() {
        return false;
    }
    js_resolve_ask(prompt_id, turn_id, runtime_epoch, kind, questions_json)
}

pub fn resolve_mcp(
    prompt_id: &str,
    turn_id: &str,
    runtime_epoch: &str,
    kind: &str,
    action: &str,
    content_json: &str,
) -> bool {
    if prompt_id.trim().is_empty() || turn_id.trim().is_empty() {
        return false;
    }
    if !matches!(action, "accept" | "decline" | "cancel") {
        return false;
    }
    js_resolve_mcp(prompt_id, turn_id, runtime_epoch, kind, action, content_json)
}

pub fn load_older_history(session_id: &str, cursor: &str) -> u64 {
    js_load_older_history(session_id, cursor) as u64
}

pub fn select_session(session_id: &str) -> u64 {
    js_select_session(session_id) as u64
}

pub fn new_session(tab_id: &str) -> u64 {
    js_new_session(tab_id) as u64
}

pub fn runtime_state() -> u64 {
    js_runtime_state() as u64
}

pub fn workspace_snapshot() -> u64 {
    js_workspace_snapshot() as u64
}

pub fn clear_active_tab() {
    js_set_active_tab("");
}

pub fn workspace_changes() -> u64 {
    js_workspace_changes() as u64
}

pub fn workspace_change_detail(path: &str) -> u64 {
    js_workspace_change_detail(path) as u64
}

pub fn settings() -> u64 {
    js_settings() as u64
}

pub fn set_desktop_appearance(theme: &str, style: &str) -> u64 {
    js_set_desktop_appearance(theme, style) as u64
}

pub fn set_default_tool_approval_mode(mode: &str) -> u64 {
    js_set_default_tool_approval_mode(mode) as u64
}

pub fn apply_model_default(reference: &str, fingerprint: &str) -> u64 {
    js_apply_model_default(reference, fingerprint) as u64
}

pub fn check_update(channel: &str) -> u64 {
    js_check_update(channel) as u64
}

pub fn plugins() -> u64 {
    js_plugins() as u64
}

pub fn modules() -> u64 {
    js_modules() as u64
}

pub fn extension_actions(tab_id: &str) -> u64 {
    js_extension_actions(tab_id) as u64
}

pub fn discover_official_plugins(source: &str) -> u64 {
    js_discover_official_plugins(source) as u64
}

pub fn plan_official_plugin(source: &str, plugin_id: &str, version: &str) -> u64 {
    js_plan_official_plugin(source, plugin_id, version) as u64
}

pub fn install_official_plugin(
    source: &str,
    plugin_id: &str,
    plan_id: &str,
    version: &str,
) -> u64 {
    js_install_official_plugin(source, plugin_id, plan_id, version) as u64
}

pub fn plan_plugin_install(source: &str) -> u64 {
    js_plan_plugin_install(source) as u64
}

pub fn install_plugin(source: &str, plan_id: &str) -> u64 {
    js_install_plugin(source, plan_id) as u64
}

pub fn mcp_marketplace(query: &str) -> u64 {
    js_mcp_marketplace(query) as u64
}

pub fn mcp_marketplace_resolve(registry_name: &str) -> u64 {
    js_mcp_marketplace_resolve(registry_name) as u64
}

pub fn mcp_servers() -> u64 {
    js_mcp_servers() as u64
}

pub fn set_mcp_server_enabled(name: &str, enabled: bool) -> u64 {
    js_set_mcp_server_enabled(name, enabled) as u64
}

pub fn reconnect_mcp_server(name: &str) -> u64 {
    js_reconnect_mcp_server(name) as u64
}

pub fn remove_mcp_server(name: &str) -> u64 {
    js_remove_mcp_server(name) as u64
}

pub fn install_mcp_server(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> u64 {
    js_install_mcp_server(name, transport, command, args_json, url, env_json, headers_json) as u64
}

pub fn update_mcp_server(name: &str, transport: &str, command: &str, args_json: &str, url: &str, env_json: &str, headers_json: &str) -> u64 {
    js_update_mcp_server(name, transport, command, args_json, url, env_json, headers_json) as u64
}

pub fn clear_mcp_server_auth(name: &str) -> u64 {
    js_clear_mcp_server_auth(name) as u64
}

pub fn authenticate_mcp_server(name: &str) -> u64 {
    js_authenticate_mcp_server(name) as u64
}

pub fn set_plugin_enabled(name: &str, enabled: bool) -> u64 {
    js_set_plugin_enabled(name, enabled) as u64
}

pub fn remove_plugin(name: &str) -> u64 {
    js_remove_plugin(name) as u64
}

pub fn terminal_workspace() -> u64 {
    js_terminal_workspace() as u64
}

pub fn run_shell_command(command: &str) -> u64 {
    js_run_shell_command(command) as u64
}

pub fn create_terminal(shell_id: &str) -> u64 {
    js_create_terminal(shell_id) as u64
}

pub fn write_terminal(session_id: &str, data: &str) -> u64 {
    js_write_terminal(session_id, data) as u64
}

pub fn terminal_output(session_id: &str) -> u64 {
    js_terminal_output(session_id) as u64
}

pub fn close_terminal(session_id: &str) -> u64 {
    js_close_terminal(session_id) as u64
}

pub fn cancel_session() -> u64 {
    js_cancel_turn() as u64
}

pub fn reload_page() {
    js_reload();
}
