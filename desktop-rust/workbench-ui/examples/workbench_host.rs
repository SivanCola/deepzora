//! Native Rune workbench fed by a real Go desktop --host-rpc process.
//!
//! Usage: workbench_host <host-binary> <home> [--snap out.png]
#![forbid(unsafe_code)]

use std::env;
use std::io::{BufRead, BufReader, Read, Write};
use std::process::{Child, ChildStdin, ChildStdout, Command, Stdio};

use deepzora_host_client::{Frame, HelloParams, HelloResult, HostSession, Inbound};
use deepzora_workbench_ui::{ModuleItem, PluginItem, ServiceConnection, Surface, UiState, view};
use serde_json::{json, Value};

struct LiveHost {
    child: Child,
    stdin: ChildStdin,
    reader: BufReader<ChildStdout>,
    session: HostSession,
}

fn write_frame(stdin: &mut impl Write, frame: &Frame) -> Result<(), String> {
    let line = serde_json::to_string(frame).map_err(|e| e.to_string())?;
    stdin
        .write_all(line.as_bytes())
        .and_then(|_| stdin.write_all(b"\n"))
        .and_then(|_| stdin.flush())
        .map_err(|e| e.to_string())
}

fn request(id: &str, method: &str, params: Value) -> Frame {
    Frame {
        jsonrpc: "2.0".to_string(),
        id: Some(Value::String(id.to_string())),
        method: Some(method.to_string()),
        params: Some(params),
        result: None,
        error: None,
    }
}

fn wait_response(
    reader: &mut impl BufRead,
    session: &mut HostSession,
    id: &str,
) -> Result<Value, String> {
    let mut line = String::new();
    loop {
        line.clear();
        let read = reader.read_line(&mut line).map_err(|e| e.to_string())?;
        if read == 0 {
            return Err("host closed stdout before response".to_string());
        }
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let frame: Frame =
            serde_json::from_str(trimmed).map_err(|e| format!("bad frame: {e}: {trimmed}"))?;
        let inbound = session.ingest(frame)?;
        match inbound {
            Some(Inbound::Response {
                id: got,
                result,
                error,
            }) => {
                if got.as_str() == Some(id) {
                    if let Some(err) = error {
                        return Err(format!("rpc error {}: {}", err.code, err.message));
                    }
                    return Ok(result.unwrap_or(Value::Null));
                }
            }
            Some(Inbound::ReverseRequest {
                id: req_id,
                method,
                ..
            }) => {
                return Err(format!("unexpected reverse request {method} id={req_id}"));
            }
            _ => {}
        }
    }
}

impl LiveHost {
    fn start(binary: &str, home: &str) -> Result<(Self, HelloResult), String> {
        let mut child = Command::new(binary)
            .arg("--host-rpc")
            .env("DEEPZORA_HOME", home)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| format!("spawn host: {e}"))?;
        let stdin = child.stdin.take().ok_or("missing host stdin")?;
        let stdout = child.stdout.take().ok_or("missing host stdout")?;
        let mut live = Self {
            child,
            stdin,
            reader: BufReader::new(stdout),
            session: HostSession::new(),
        };
        let params = HelloParams::shell(
            "dev",
            "",
            home,
            env::consts::OS,
            env::consts::ARCH,
            true,
        );
        let hello = live.session.hello_request(&params);
        let hello_id = hello
            .id
            .clone()
            .ok_or("hello id missing")?;
        write_frame(&mut live.stdin, &hello)?;
        let hello_name = hello_id
            .as_str()
            .ok_or("hello id is not a string")?
            .to_string();
        let hello_result = wait_response(&mut live.reader, &mut live.session, &hello_name)?;
        live.session
            .accept_hello(&hello_id, &hello_result)
            .map_err(|e| format!("hello rejected: {e:?}"))?;
        let accepted = live.session.hello().cloned().ok_or("hello result missing")?;
        Ok((live, accepted))
    }

    fn invoke(&mut self, id: &str, method: &str, params: Value) -> Result<Value, String> {
        write_frame(&mut self.stdin, &request(id, method, params))?;
        wait_response(&mut self.reader, &mut self.session, id)
    }

    fn shutdown(mut self, id: &str, request_id: &str) -> Result<(Value, Option<i32>, String), String> {
        let result = self.invoke(
            id,
            "desktop/shutdown",
            json!({"requestId": request_id, "reason": "user_quit"}),
        )?;
        drop(self.stdin);
        let status = self.child.wait().map_err(|e| format!("wait host: {e}"))?;
        let mut stderr = String::new();
        if let Some(mut err) = self.child.stderr.take() {
            let _ = err.read_to_string(&mut stderr);
        }
        Ok((result, status.code(), stderr))
    }
}

fn main() -> Result<(), String> {
    let args: Vec<String> = env::args().collect();
    if args.len() < 3 {
        return Err("usage: workbench_host <host-binary> <home> [--snap out.png]".to_string());
    }
    let binary = &args[1];
    let home = &args[2];
    let (mut host, accepted) = LiveHost::start(binary, home)?;
    let version_result = host.invoke(
        "workbench-host-2",
        "desktop/invoke",
        json!({"method": "Version", "args": []}),
    )?;
    let version = version_result
        .as_str()
        .ok_or_else(|| format!("Version did not return a string: {version_result}"))?
        .to_string();
    host.invoke("workbench-host-2a", "desktop/start", json!({}))?;
    let workspace_result = host.invoke(
        "workbench-host-2a1",
        "desktop/invoke",
        json!({"method": "GetWorkspaceSnapshot", "args": []}),
    )?;
    let workspace_index =
        deepzora_host_client::web::parse_workspace_snapshot(&workspace_result)
            .map_err(|err| format!("WorkspaceSnapshot parse: {err}"))?;
    let sessions_result = host.invoke(
        "workbench-host-2a2",
        "desktop/invoke",
        json!({"method": "ListSessions", "args": []}),
    )?;
    let sessions_list = deepzora_host_client::web::parse_session_list(&sessions_result)
        .map_err(|err| format!("ListSessions parse: {err}"))?;
    let update_result = host.invoke(
        "workbench-host-2a3",
        "desktop/invoke",
        json!({"method": "CheckUpdate", "args": ["stable"]}),
    )?;
    let update = deepzora_host_client::web::parse_update_info(&update_result)
        .map_err(|err| format!("CheckUpdate parse: {err}"))?;
    let workspace_summary = if workspace_index.title.is_empty() {
        format!(
            "Workspace · {} session(s)",
            workspace_index.session_ids.len()
        )
    } else {
        format!(
            "Workspace · {} · {} session(s)",
            workspace_index.title,
            workspace_index.session_ids.len()
        )
    };
    let plugins_result = host.invoke(
        "workbench-host-2b",
        "desktop/invoke",
        json!({"method": "Plugins", "args": []}),
    )?;
    let plugins_list = plugins_result.as_array().cloned().unwrap_or_default();
    let mut plugin_items = Vec::new();
    let mut plugin_state = Vec::new();
    for plugin in &plugins_list {
        let Some(name) = plugin
            .get("name")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|name| !name.is_empty())
        else {
            continue;
        };
        let text = |key: &str| {
            plugin
                .get(key)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string()
        };
        let count = |key: &str| plugin.get(key).and_then(Value::as_u64).unwrap_or(0);
        let enabled = plugin
            .get("enabled")
            .and_then(Value::as_bool)
            .unwrap_or(false);
        let version = text("version");
        let error = text("error");
        let mut capabilities = Vec::new();
        for (label, value) in [
            ("skills", count("skills")),
            ("commands", count("commands")),
            ("hooks", count("hooks")),
            ("MCP", count("mcpServers")),
            ("agents", count("agents")),
        ] {
            if value > 0 {
                capabilities.push(format!("{label} {value}"));
            }
        }
        if capabilities.is_empty() {
            capabilities.push("no capabilities".to_string());
        }
        let capabilities_text = capabilities.join(" · ");
        plugin_state.push(json!({
            "name": name,
            "version": version,
            "enabled": enabled,
            "capabilities": capabilities_text,
            "error": error,
        }));
        plugin_items.push(PluginItem {
            id: name.to_string(),
            name: name.to_string(),
            version,
            enabled,
            trust: String::new(),
            capabilities: capabilities_text,
            error,
        });
    }
    let plugin_count = plugin_items.len();
    let plugin_names: Vec<String> = plugin_items
        .iter()
        .map(|item| item.name.clone())
        .collect();
    let modules_result = host.invoke(
        "workbench-host-2b1",
        "desktop/invoke",
        json!({"method": "Modules", "args": []}),
    )?;
    let modules_list = modules_result.as_array().cloned().unwrap_or_default();
    let mut module_items = Vec::new();
    let mut module_state = Vec::new();
    for module in &modules_list {
        let Some(id) = module
            .get("id")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|id| !id.is_empty())
        else {
            continue;
        };
        let installed = module.get("installed").and_then(Value::as_bool).unwrap_or(false);
        let enabled = module.get("enabled").and_then(Value::as_bool).unwrap_or(false);
        let source = module
            .get("source")
            .and_then(Value::as_str)
            .map(str::trim)
            .unwrap_or("")
            .to_string();
        module_state.push(json!({
            "id": id,
            "installed": installed,
            "enabled": enabled,
            "source": source,
        }));
        module_items.push(ModuleItem {
            id: id.to_string(),
            installed,
            enabled,
            source,
        });
    }
    let module_count = module_items.len();
    let module_disable_result = host.invoke(
        "workbench-host-2b2",
        "desktop/invoke",
        json!({"method": "SetPluginEnabled", "args": ["scheduler", false]}),
    )?;
    let modules_after_disable = host.invoke(
        "workbench-host-2b3",
        "desktop/invoke",
        json!({"method": "Modules", "args": []}),
    )?;
    let module_remove_result = host.invoke(
        "workbench-host-2b4",
        "desktop/invoke",
        json!({"method": "RemovePlugin", "args": ["scheduler"]}),
    )?;
    let modules_after_remove = host.invoke(
        "workbench-host-2b5",
        "desktop/invoke",
        json!({"method": "Modules", "args": []}),
    )?;
    let settings_result = host.invoke(
        "workbench-host-2c",
        "desktop/invoke",
        json!({"method": "Settings", "args": []}),
    )?;
    let settings = deepzora_host_client::web::parse_settings_summary(&settings_result)
        .map_err(|err| format!("Settings parse: {err}"))?;
    let approval_write = host.invoke(
        "workbench-host-2d",
        "desktop/invoke",
        json!({"method": "SetDefaultToolApprovalMode", "args": ["danger-full-access"]}),
    )?;
    let appearance_write = host.invoke(
        "workbench-host-2e",
        "desktop/invoke",
        json!({"method": "SetDesktopAppearance", "args": ["light", ""]}),
    )?;
    let settings_after_result = host.invoke(
        "workbench-host-2f",
        "desktop/invoke",
        json!({"method": "Settings", "args": []}),
    )?;
    let settings_after =
        deepzora_host_client::web::parse_settings_summary(&settings_after_result)
            .map_err(|err| format!("Settings after write parse: {err}"))?;

    let mut state = UiState::default();
    state.status = format!("Connected · Deepzora {version}");
    state.service = ServiceConnection::Ready {
        version: Some(version.clone()),
    };
    state.surface = Surface::Plugins;
    state.workspace_summary = workspace_summary.clone();
    state.plugins.items = plugin_items;
    state.plugins.modules = module_items;
    state.plugins.service_loaded = true;
    if !settings_after.default_model.is_empty() {
        state.settings.model = settings_after.default_model.clone();
    }
    if !settings_after.approval_mode.is_empty() {
        state.settings.approval_mode = settings_after.approval_mode.clone();
    }
    if !settings_after.theme.is_empty() {
        state.settings.theme = settings_after.theme.clone();
    }
    state.settings.theme_style = settings_after.theme_style.clone();
    state.settings.fingerprint = settings_after.fingerprint.clone();
    state.settings.models = settings_after.models.clone();
    state.settings.loaded_from_service = true;
    if !update.current.is_empty() {
        state.updater.version = update.current.clone();
    }
    if !update.channel.is_empty() {
        state.updater.channel = update.channel.clone();
    }
    if !update.latest.is_empty() {
        state.updater.latest = update.latest.clone();
    }
    state.updater.available = update.available;
    state.updater.status = if !update.error.is_empty() {
        format!("error: {}", update.error)
    } else if update.available {
        "update available".to_string()
    } else {
        "up-to-date".to_string()
    };
    let rendered_status = state.status.clone();
    let host_events: Vec<Value> = host
        .session
        .events()
        .iter()
        .map(|event| {
            json!({
                "seq": event.seq,
                "generation": event.generation,
                "name": event.name,
            })
        })
        .collect();
    let ui_settings = json!({
        "model": state.settings.model,
        "approvalMode": state.settings.approval_mode,
        "theme": state.settings.theme,
        "themeStyle": state.settings.theme_style,
        "fingerprintPresent": !state.settings.fingerprint.is_empty(),
        "models": state.settings.models,
        "loadedFromService": state.settings.loaded_from_service,
    });
    let ui_workspace_summary = state.workspace_summary.clone();
    let ui_updater = json!({
        "version": state.updater.version,
        "channel": state.updater.channel,
        "latest": state.updater.latest,
        "available": state.updater.available,
        "status": state.updater.status,
    });
    let spec = rune::AppSpec::new(
        "Deepzora Workbench",
        (960.0, 760.0),
        UiState::default,
        view,
    );
    rune::App::new(spec).init(move || state).run();

    let (shutdown, exit_code, stderr) = host.shutdown("workbench-host-3", "workbench-host-1")?;
    let summary = json!({
        "hello": {
            "protocolVersion": accepted.protocol_version,
            "contractDigest": accepted.contract_digest,
            "runtimeGeneration": accepted.runtime_generation,
            "diagnosticsEnabled": accepted.diagnostics_enabled,
        },
        "versionInvoke": version,
        "workspaceInvoke": workspace_result,
        "sessionsInvoke": sessions_result,
        "updateInvoke": update_result,
        "update": {
            "available": update.available,
            "current": update.current,
            "latest": update.latest,
            "channel": update.channel,
            "error": update.error,
        },
        "workspace": {
            "title": workspace_index.title,
            "sessionIds": workspace_index.session_ids,
            "sessionTitles": sessions_list
                .iter()
                .map(|(id, title)| json!({"id": id, "title": title}))
                .collect::<Vec<_>>(),
            "summary": workspace_summary,
            "uiSummary": ui_workspace_summary,
        },
        "pluginsInvoke": plugins_result,
        "modulesInvoke": modules_result,
        "moduleDisableInvoke": module_disable_result,
        "modulesAfterDisable": modules_after_disable,
        "moduleRemoveInvoke": module_remove_result,
        "modulesAfterRemove": modules_after_remove,
        "settingsInvoke": settings_result,
        "settings": {
            "defaultModel": settings.default_model,
            "approvalMode": settings.approval_mode,
            "theme": settings.theme,
            "themeStyle": settings.theme_style,
            "fingerprintPresent": !settings.fingerprint.is_empty(),
            "models": settings.models,
        },
        "settingsWrite": {
            "approval": approval_write,
            "appearance": appearance_write,
        },
        "settingsAfter": {
            "defaultModel": settings_after.default_model,
            "approvalMode": settings_after.approval_mode,
            "theme": settings_after.theme,
            "themeStyle": settings_after.theme_style,
            "fingerprintPresent": !settings_after.fingerprint.is_empty(),
            "models": settings_after.models,
        },
        "hostEvents": host_events,
        "ui": {
            "serviceStatus": rendered_status,
            "serviceLabel": ServiceConnection::Ready { version: Some(version) }.label(),
            "surface": "Plugins",
            "workspaceSummary": ui_workspace_summary,
            "updater": ui_updater,
            "pluginCount": plugin_count,
            "pluginNames": plugin_names,
            "plugins": plugin_state,
            "moduleCount": module_count,
            "modules": module_state,
            "settings": ui_settings,
        },
        "shutdown": shutdown,
        "hostExitCode": exit_code,
        "stderr": stderr,
    });
    println!(
        "{}",
        serde_json::to_string(&summary).map_err(|e| e.to_string())?
    );
    if exit_code != Some(0) {
        return Err(format!("host exited with code {exit_code:?}"));
    }
    Ok(())
}
