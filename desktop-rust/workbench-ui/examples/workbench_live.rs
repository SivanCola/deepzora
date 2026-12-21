//! Headless real-time Rune workbench loop fed by a real Go desktop --host-rpc process.
//!
//! Usage: workbench_live <host-binary> <home>
#![forbid(unsafe_code)]

use std::collections::HashMap;
use std::env;
use std::io::{BufRead, BufReader, Read, Write};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::mpsc::{self, Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

use deepzora_host_client::host_calls::{dispatch_host_call, HostCallError};
use deepzora_host_client::web::{parse_modules, parse_plugins};
use deepzora_host_client::{Frame, HelloParams, HelloResult, HostSession, Inbound, RpcError};
use deepzora_workbench_ui::{ModuleItem, PluginItem, ServiceConnection, Surface, UiState, view};
use serde_json::{json, Value};

const FRAME_DT: f64 = 1.0 / 60.0;
const WAIT_TIMEOUT: Duration = Duration::from_secs(30);

struct LiveHost {
    child: Child,
    stdin: Arc<Mutex<ChildStdin>>,
    reader: Option<thread::JoinHandle<()>>,
    rx: Receiver<Frame>,
    session: HostSession,
    pending: HashMap<String, Result<Value, String>>,
    reverse_responses: Vec<Value>,
}

fn write_frame(stdin: &Arc<Mutex<ChildStdin>>, frame: &Frame) -> Result<(), String> {
    let line = serde_json::to_string(frame).map_err(|e| e.to_string())?;
    let mut stdin = stdin.lock().map_err(|_| "host stdin lock poisoned".to_string())?;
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

fn response(id: Value, result: Value) -> Frame {
    Frame {
        jsonrpc: "2.0".to_string(),
        id: Some(id),
        method: None,
        params: None,
        result: Some(result),
        error: None,
    }
}

fn error_response(id: Value, error: &HostCallError) -> Frame {
    Frame {
        jsonrpc: "2.0".to_string(),
        id: Some(id),
        method: None,
        params: None,
        result: None,
        error: Some(RpcError {
            code: error.code,
            message: error.message.clone(),
            data: None,
        }),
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
        let stdin = Arc::new(Mutex::new(child.stdin.take().ok_or("missing host stdin")?));
        let stdout = child.stdout.take().ok_or("missing host stdout")?;
        let (tx, rx) = mpsc::channel();
        let reader = thread::spawn(move || {
            let mut reader = BufReader::new(stdout);
            let mut line = String::new();
            loop {
                line.clear();
                match reader.read_line(&mut line) {
                    Ok(0) | Err(_) => break,
                    Ok(_) => {}
                }
                let trimmed = line.trim();
                if trimmed.is_empty() {
                    continue;
                }
                let Ok(frame) = serde_json::from_str::<Frame>(trimmed) else {
                    continue;
                };
                if tx.send(frame).is_err() {
                    break;
                }
            }
        });
        let mut host = Self {
            child,
            stdin,
            reader: Some(reader),
            rx,
            session: HostSession::new(),
            pending: HashMap::new(),
            reverse_responses: Vec::new(),
        };
        let params = HelloParams::shell(
            "dev",
            "",
            home,
            env::consts::OS,
            env::consts::ARCH,
            true,
        );
        let hello = host.session.hello_request(&params);
        let hello_id = hello.id.clone().ok_or("hello id missing")?;
        write_frame(&host.stdin, &hello)?;
        let hello_name = hello_id
            .as_str()
            .ok_or("hello id is not a string")?
            .to_string();
        let hello_result = host.wait(&hello_name)?;
        host.session
            .accept_hello(&hello_id, &hello_result)
            .map_err(|e| format!("hello rejected: {e:?}"))?;
        let accepted = host.session.hello().cloned().ok_or("hello result missing")?;
        Ok((host, accepted))
    }

    fn send(&self, id: &str, method: &str, params: Value) -> Result<(), String> {
        write_frame(&self.stdin, &request(id, method, params))
    }

    fn invoke_desktop(&self, id: &str, method: &str, args: Value) -> Result<(), String> {
        self.send(
            id,
            "desktop/invoke",
            json!({"method": method, "args": args}),
        )
    }

    fn ingest(&mut self, frame: Frame) -> Result<(), String> {
        let Some(inbound) = self.session.ingest(frame)? else {
            return Ok(());
        };
        match inbound {
            Inbound::Response {
                id,
                result,
                error,
            } => {
                let Some(key) = id.as_str() else {
                    return Ok(());
                };
                let outcome = match error {
                    Some(err) => Err(format!("rpc error {}: {}", err.code, err.message)),
                    None => Ok(result.unwrap_or(Value::Null)),
                };
                self.pending.insert(key.to_string(), outcome);
            }
            Inbound::ReverseRequest {
                id,
                method,
                params,
            } => match dispatch_host_call(&method, &params) {
                Ok(result) => {
                    self.reverse_responses.push(json!({
                        "method": method,
                        "ok": true,
                        "response": result,
                    }));
                    write_frame(&self.stdin, &response(id, result))?;
                }
                Err(error) => {
                    self.reverse_responses.push(json!({
                        "method": method,
                        "ok": false,
                        "code": error.code,
                        "message": error.message,
                    }));
                    write_frame(&self.stdin, &error_response(id, &error))?;
                }
            },
            _ => {}
        }
        Ok(())
    }

    fn drain(&mut self) -> Result<(), String> {
        while let Ok(frame) = self.rx.try_recv() {
            self.ingest(frame)?;
        }
        Ok(())
    }

    fn wait(&mut self, id: &str) -> Result<Value, String> {
        let deadline = std::time::Instant::now() + WAIT_TIMEOUT;
        loop {
            if let Some(outcome) = self.pending.remove(id) {
                return outcome;
            }
            if std::time::Instant::now() >= deadline {
                return Err(format!("timed out waiting for host response {id}"));
            }
            match self.rx.recv_timeout(Duration::from_millis(50)) {
                Ok(frame) => self.ingest(frame)?,
                Err(RecvTimeoutError::Timeout) => {}
                Err(RecvTimeoutError::Disconnected) => {
                    return Err(format!("host closed stdout before response {id}"));
                }
            }
        }
    }

    fn take_pending(&mut self, id: &str) -> Option<Result<Value, String>> {
        self.pending.remove(id)
    }

    fn shutdown(mut self, id: &str) -> Result<(Value, Option<i32>, String), String> {
        self.send(
            id,
            "desktop/shutdown",
            json!({"requestId": "workbench-live-1", "reason": "user_quit"}),
        )?;
        let result = self.wait(id)?;
        drop(self.stdin);
        let status = self.child.wait().map_err(|e| format!("wait host: {e}"))?;
        if let Some(reader) = self.reader.take() {
            let _ = reader.join();
        }
        let mut stderr = String::new();
        if let Some(mut err) = self.child.stderr.take() {
            let _ = err.read_to_string(&mut stderr);
        }
        Ok((result, status.code(), stderr))
    }
}

fn click(rt: &mut rune::Runtime<UiState>, key: &str) -> Result<(), String> {
    let (x, y) = rt.find(key).ok_or_else(|| format!("missing element {key}"))?;
    rt.pointer_down(x, y);
    rt.pointer_up(x, y);
    rt.frame(FRAME_DT);
    Ok(())
}

fn module_items(value: &Value) -> Result<Vec<ModuleItem>, String> {
    parse_modules(value).map(|items| {
        items
            .into_iter()
            .map(|module| ModuleItem {
                id: module.id,
                installed: module.installed,
                enabled: module.enabled,
                source: module.source,
            })
            .collect()
    })
}

fn plugin_list(value: &Value) -> Result<Vec<PluginItem>, String> {
    parse_plugins(value).map(|plugins| {
        plugins
            .into_iter()
            .map(|plugin| PluginItem {
                id: plugin.name.clone(),
                name: plugin.name,
                version: plugin.version,
                enabled: plugin.enabled,
                trust: String::new(),
                capabilities: format!("skills {}", plugin.skills),
                error: plugin.error,
            })
            .collect()
    })
}

fn module_json(modules: &[ModuleItem]) -> Value {
    Value::Array(
        modules
            .iter()
            .map(|module| {
                json!({
                    "id": module.id,
                    "installed": module.installed,
                    "enabled": module.enabled,
                    "source": module.source,
                })
            })
            .collect(),
    )
}

fn find_scheduler(modules: &[ModuleItem]) -> Value {
    modules
        .iter()
        .find(|module| module.id == "scheduler")
        .map(|module| {
            json!({
                "id": module.id,
                "installed": module.installed,
                "enabled": module.enabled,
                "source": module.source,
            })
        })
        .unwrap_or(Value::Null)
}

fn main() -> Result<(), String> {
    let args: Vec<String> = env::args().collect();
    if args.len() < 3 {
        return Err("usage: workbench_live <host-binary> <home>".to_string());
    }
    let binary = &args[1];
    let home = &args[2];
    let (mut host, accepted) = LiveHost::start(binary, home)?;
    host.send("workbench-live-2", "desktop/start", json!({}))?;
    host.wait("workbench-live-2")?;
    host.invoke_desktop("workbench-live-3", "Version", json!([]))?;
    let version = host
        .wait("workbench-live-3")?
        .as_str()
        .unwrap_or("dev")
        .to_string();
    host.invoke_desktop("workbench-live-4", "Plugins", json!([]))?;
    let plugins_result = host.wait("workbench-live-4")?;
    let plugin_items = plugin_list(&plugins_result)?;
    host.invoke_desktop("workbench-live-5", "Modules", json!([]))?;
    let modules_result = host.wait("workbench-live-5")?;
    let initial_modules = module_items(&modules_result)?;
    let initial_scheduler = find_scheduler(&initial_modules);

    let mut state = UiState::default();
    state.status = format!("Connected · Deepzora {version}");
    // The headless loop keeps the local interaction semantics and injects
    // real host results manually; the native stdio bridge path is covered by
    // workbench_bridge / workbench_bridge_turn.
    state.service = ServiceConnection::Local;
    state.workspace_summary = "Workspace · 0 session(s)".into();
    state.plugins.items = plugin_items;
    state.plugins.modules = initial_modules;
    state.plugins.service_loaded = true;
    state.workbench.ensure_session("live-session");
    state.workbench.select_session("live-session");
    let initial_plugins_ui: Vec<String> = state.plugins.items.iter().map(|item| item.name.clone()).collect();
    let spec = rune::AppSpec::new("Deepzora Workbench", (960.0, 760.0), UiState::default, view);
    let app = rune::App::new(spec).init(move || state);
    let mut rt = app.headless_runtime((960.0, 760.0), rune::Env { system_dark: true, scale: 1.0 });
    let mut frames = 0u32;
    let mut stage = 0u8;
    let mut after_disable = Value::Null;
    let mut after_remove = Value::Null;
    let mut scheduler_after_disable = Value::Null;
    let mut scheduler_after_remove = Value::Null;
    let mut input_snapshot = Value::Null;
    let mut pending_toggle_sent = false;
    let mut pending_remove_sent = false;
    let mut modules_after_disable_requested = false;
    let mut modules_after_remove_requested = false;
    let mut plugin_rows_seen = false;
    let mut module_toggle_clicked = false;
    let mut render_probe = Value::Null;
    let mut modules_after_remove_result: Option<Result<Value, String>> = None;
    let mut plugins_after_remove_result: Option<Result<Value, String>> = None;

    for _ in 0..1200 {
        rt.frame(FRAME_DT);
        frames += 1;
        host.drain()?;
        match stage {
            0 if frames >= 2 => {
                click(&mut rt, "nav-plugins")?;
                if rt.state.surface != Surface::Plugins {
                    return Err("nav-plugins did not switch surface".to_string());
                }
                stage = 1;
            }
            1 => {
                click(&mut rt, "module-toggle-scheduler")?;
                if rt.state.plugins.pending_action.as_deref() != Some("module-toggle:scheduler:false") {
                    return Err(format!(
                        "toggle click did not queue module action: {:?}",
                        rt.state.plugins.pending_action
                    ));
                }
                module_toggle_clicked = true;
                host.invoke_desktop(
                    "workbench-live-toggle",
                    "SetPluginEnabled",
                    json!(["scheduler", false]),
                )?;
                pending_toggle_sent = true;
                stage = 2;
            }
            2 if pending_toggle_sent => {
                if let Some(result) = host.take_pending("workbench-live-toggle") {
                    result?;
                    host.invoke_desktop("workbench-live-modules-1", "Modules", json!([]))?;
                    modules_after_disable_requested = true;
                    stage = 3;
                }
            }
            3 if modules_after_disable_requested => {
                if let Some(result) = host.take_pending("workbench-live-modules-1") {
                    let value = result?;
                    let modules = module_items(&value)?;
                    rt.state.plugins.modules = modules;
                    rt.frame(FRAME_DT);
                    frames += 1;
                    after_disable = module_json(&rt.state.plugins.modules);
                    scheduler_after_disable = find_scheduler(&rt.state.plugins.modules);
                    if scheduler_after_disable.get("enabled").and_then(Value::as_bool) != Some(false) {
                        return Err(format!(
                            "scheduler module did not disable in live state: {scheduler_after_disable}"
                        ));
                    }
                    stage = 4;
                }
            }
            4 => {
                click(&mut rt, "module-remove-scheduler")?;
                if rt.state.module_remove_confirm != "scheduler" {
                    return Err("first uninstall click did not enter confirmation".to_string());
                }
                click(&mut rt, "module-remove-scheduler")?;
                if rt.state.plugins.pending_action.as_deref() != Some("module-remove:scheduler") {
                    return Err(format!(
                        "confirmed uninstall did not queue module removal: {:?}",
                        rt.state.plugins.pending_action
                    ));
                }
                host.invoke_desktop("workbench-live-remove", "RemovePlugin", json!(["scheduler"]))?;
                pending_remove_sent = true;
                stage = 5;
            }
            5 if pending_remove_sent => {
                if let Some(result) = host.take_pending("workbench-live-remove") {
                    result?;
                    host.invoke_desktop("workbench-live-modules-2", "Modules", json!([]))?;
                    host.invoke_desktop("workbench-live-plugins-2", "Plugins", json!([]))?;
                    modules_after_remove_requested = true;
                    stage = 6;
                }
            }
            6 if modules_after_remove_requested => {
                if modules_after_remove_result.is_none() {
                    modules_after_remove_result = host.take_pending("workbench-live-modules-2");
                }
                if plugins_after_remove_result.is_none() {
                    plugins_after_remove_result = host.take_pending("workbench-live-plugins-2");
                }
                if let (Some(modules_result), Some(plugins_result)) = (
                    modules_after_remove_result.take(),
                    plugins_after_remove_result.take(),
                ) {
                    let value = modules_result?;
                    rt.state.plugins.items = plugin_list(&plugins_result?)?;
                    let modules = module_items(&value)?;
                    rt.state.plugins.modules = modules;
                    rt.frame(FRAME_DT);
                    frames += 1;
                    after_remove = module_json(&rt.state.plugins.modules);
                    scheduler_after_remove = find_scheduler(&rt.state.plugins.modules);
                    if scheduler_after_remove
                        != json!({"id": "scheduler", "installed": false, "enabled": false, "source": "missing"})
                    {
                        return Err(format!(
                            "scheduler module did not become missing after remove: {scheduler_after_remove}"
                        ));
                    }
                    render_probe = json!({
                        "surface": rt.state.surface == Surface::Plugins,
                        "heading": rt.find("modules-heading").is_some(),
                        "toggleClicked": module_toggle_clicked,
                        "toggle": rt.find("module-toggle-scheduler").is_some(),
                        "modules": rt.state.plugins.modules.len(),
                    });
                    plugin_rows_seen = module_toggle_clicked
                        && rt.find("modules-heading").is_some()
                        && rt.find("module-toggle-scheduler").is_none();
                    stage = 7;
                }
            }
            7 => {
                click(&mut rt, "nav-chat")?;
                click(&mut rt, "composer")?;
                let accepted_text = rt.accessibility_action(
                    "composer",
                    rune::a11y::Action::SetValue,
                    Some(rune::a11y::ActionData::Value("live".into())),
                );
                rt.frame(FRAME_DT);
                frames += 1;
                if !accepted_text {
                    return Err("composer accessibility SetValue was not accepted".to_string());
                }
                let typed = rt.state.composer.text.clone();
                click(&mut rt, "send")?;
                input_snapshot = json!({
                    "typed": typed,
                    "submitted": rt.state.submitted,
                    "composerAfterSend": rt.state.composer.text,
                    "status": rt.state.status,
                });
                if typed != "live" {
                    return Err(format!("keyboard typing did not reach composer: {input_snapshot}"));
                }
                if rt.state.composer.text != "" || rt.state.submitted.last().map(String::as_str) != Some("live") {
                    return Err(format!("send button did not submit typed message: {input_snapshot}"));
                }
                stage = 8;
                break;
            }
            _ => {}
        }
    }
    if stage != 8 {
        return Err(format!("live loop did not finish, stage={stage} frames={frames}"));
    }
    let module_rows_rendered = plugin_rows_seen && rt.find("composer").is_some();
    let host_events: Vec<Value> = host
        .session
        .events()
        .iter()
        .map(|event| json!({"seq": event.seq, "generation": event.generation, "name": event.name}))
        .collect();
    let reverse_responses = host.reverse_responses.clone();
    let (shutdown, exit_code, stderr) = host.shutdown("workbench-live-9")?;
    let summary = json!({
        "hello": {
            "protocolVersion": accepted.protocol_version,
            "contractDigest": accepted.contract_digest,
            "runtimeGeneration": accepted.runtime_generation,
        },
        "versionInvoke": version,
        "initialPlugins": initial_plugins_ui,
        "initialModules": module_items_json(&module_items(&modules_result)?),
        "initialScheduler": initial_scheduler,
        "afterDisable": after_disable,
        "schedulerAfterDisable": scheduler_after_disable,
        "afterRemove": after_remove,
        "schedulerAfterRemove": scheduler_after_remove,
        "input": input_snapshot,
        "frames": frames,
        "moduleRowsRendered": module_rows_rendered,
        "renderProbe": render_probe,
        "hostEvents": host_events,
        "reverseResponses": reverse_responses,
        "shutdown": shutdown,
        "hostExitCode": exit_code,
        "stderr": stderr,
    });
    println!("{}", serde_json::to_string(&summary).map_err(|e| e.to_string())?);
    Ok(())
}

fn module_items_json(modules: &[ModuleItem]) -> Value {
    module_json(modules)
}
