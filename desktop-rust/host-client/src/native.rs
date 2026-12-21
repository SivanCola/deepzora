//! Native stdio client for a real Go desktop --host-rpc process.
//!
//! The browser Web bridge and this native host share the same generated
//! contract and HostSession validation; only the transport differs (child
//! process stdio instead of WebSocket).
#![cfg(not(target_arch = "wasm32"))]

use std::collections::HashMap;
use std::env;
use std::io::{BufRead, BufReader, Read, Write};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::mpsc::{self, Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::{Duration, Instant};

use serde_json::{json, Value};

use crate::host_calls::{dispatch_host_call, HostCallError};
use crate::{Frame, HelloParams, HelloResult, HostSession, Inbound, RpcError};

const WAIT_TIMEOUT: Duration = Duration::from_secs(30);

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
        error: Some(crate::RpcError {
            code: error.code,
            message: error.message.clone(),
            data: None,
        }),
    }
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

type HostCallDispatch = Box<dyn FnMut(&str, &Value) -> Result<Value, HostCallError> + Send>;

/// One logged reverse host/* request dispatched by the shell.
#[derive(Debug, Clone, PartialEq)]
pub struct ReverseCall {
    pub method: String,
    pub ok: bool,
    pub response: Option<Value>,
    pub code: Option<i64>,
    pub message: Option<String>,
}

/// Native parent-process half of the desktop host protocol.
pub struct NativeHost {
    child: Child,
    stdin: Arc<Mutex<ChildStdin>>,
    reader: Option<thread::JoinHandle<()>>,
    stderr_reader: Option<thread::JoinHandle<String>>,
    rx: Receiver<Frame>,
    session: HostSession,
    pending: HashMap<String, Result<Value, RpcError>>,
    reverse: Vec<ReverseCall>,
    host_calls: HostCallDispatch,
}

impl NativeHost {
    /// Spawns binary with --host-rpc and completes the generated hello handshake.
    pub fn start(binary: &str, home: &str) -> Result<(Self, HelloResult), String> {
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
        let stderr_pipe = child.stderr.take().ok_or("missing host stderr")?;
        let stderr_reader = thread::spawn(move || {
            let mut reader = BufReader::new(stderr_pipe);
            let mut text = String::new();
            let _ = reader.read_to_string(&mut text);
            text
        });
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
            stderr_reader: Some(stderr_reader),
            rx,
            session: HostSession::new(),
            pending: HashMap::new(),
            reverse: Vec::new(),
            host_calls: Box::new(dispatch_host_call),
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
        let accepted = host
            .session
            .hello()
            .cloned()
            .ok_or("hello result missing")?;
        Ok((host, accepted))
    }

    pub fn session(&self) -> &HostSession {
        &self.session
    }

    pub fn reverse_calls(&self) -> &[ReverseCall] {
        &self.reverse
    }

    /// Replaces the shell-side dispatcher for Go host/* reverse requests while
    /// keeping the headless validator available to platform handlers.
    pub fn set_host_calls(
        &mut self,
        dispatch: impl FnMut(&str, &Value) -> Result<Value, HostCallError> + Send + 'static,
    ) {
        self.host_calls = Box::new(dispatch);
    }

    pub fn send(&self, id: &str, method: &str, params: Value) -> Result<(), String> {
        write_frame(&self.stdin, &request(id, method, params))
    }

    pub fn invoke_desktop(&self, id: &str, method: &str, args: Value) -> Result<(), String> {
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
                    Some(err) => Err(err),
                    None => Ok(result.unwrap_or(Value::Null)),
                };
                self.pending.insert(key.to_string(), outcome);
            }
            Inbound::ReverseRequest {
                id,
                method,
                params,
            } => match (self.host_calls)(&method, &params) {
                Ok(result) => {
                    self.reverse.push(ReverseCall {
                        method,
                        ok: true,
                        response: Some(result.clone()),
                        code: None,
                        message: None,
                    });
                    write_frame(&self.stdin, &response(id, result))?;
                }
                Err(error) => {
                    self.reverse.push(ReverseCall {
                        method,
                        ok: false,
                        response: None,
                        code: Some(error.code),
                        message: Some(error.message.clone()),
                    });
                    write_frame(&self.stdin, &error_response(id, &error))?;
                }
            },
            _ => {}
        }
        Ok(())
    }

    /// Reads all already-arrived frames without blocking.
    pub fn drain(&mut self) -> Result<(), String> {
        while let Ok(frame) = self.rx.try_recv() {
            self.ingest(frame)?;
        }
        Ok(())
    }

    pub fn wait(&mut self, id: &str) -> Result<Value, String> {
        self.wait_rpc(id)
            .map_err(|err| format!("rpc error {}: {}", err.code, err.message))
    }

    /// Waits for one response and keeps the structured JSON-RPC error so
    /// callers can forward the same code/message/data over another transport.
    pub fn wait_rpc(&mut self, id: &str) -> Result<Value, RpcError> {
        let deadline = Instant::now() + WAIT_TIMEOUT;
        loop {
            if let Some(outcome) = self.pending.remove(id) {
                return outcome;
            }
            if Instant::now() >= deadline {
                return Err(RpcError {
                    code: -32000,
                    message: format!("timed out waiting for host response {id}"),
                    data: None,
                });
            }
            if let Ok(Some(status)) = self.child.try_wait() {
                return Err(RpcError {
                    code: -32000,
                    message: format!("host exited ({status}) before response {id}"),
                    data: None,
                });
            }
            match self.rx.recv_timeout(Duration::from_millis(50)) {
                Ok(frame) => {
                    self.ingest(frame)
                        .map_err(|message| RpcError { code: -32603, message, data: None })?;
                }
                Err(RecvTimeoutError::Timeout) => {}
                Err(RecvTimeoutError::Disconnected) => {
                    return Err(RpcError {
                        code: -32000,
                        message: format!("host closed stdout before response {id}"),
                        data: None,
                    });
                }
            }
        }
    }

    pub fn take_pending(&mut self, id: &str) -> Option<Result<Value, RpcError>> {
        self.pending.remove(id)
    }

    /// Invokes one desktop command and waits for its projected result.
    pub fn call_desktop(&mut self, id: &str, method: &str, args: Value) -> Result<Value, String> {
        self.invoke_desktop(id, method, args)?;
        self.wait(id)
    }

    /// Invokes one desktop command and preserves structured JSON-RPC errors.
    pub fn call_desktop_rpc(
        &mut self,
        id: &str,
        method: &str,
        args: Value,
    ) -> Result<Value, RpcError> {
        self.invoke_desktop(id, method, args).map_err(|message| RpcError {
            code: -32000,
            message,
            data: None,
        })?;
        self.wait_rpc(id)
    }

    /// Gracefully shuts down the Go service and returns its final result, exit
    /// code and stderr. Joins the reader thread so no child pipe is leaked.
    pub fn shutdown(mut self, id: &str) -> Result<(Value, Option<i32>, String), String> {
        self.send(
            id,
            "desktop/shutdown",
            json!({"requestId": "native-host-shutdown", "reason": "user_quit"}),
        )?;
        let result = self.wait(id);
        drop(self.stdin);
        let status = self.child.wait().map_err(|e| format!("wait host: {e}"))?;
        if let Some(reader) = self.reader.take() {
            let _ = reader.join();
        }
        let stderr = self
            .stderr_reader
            .take()
            .and_then(|reader| reader.join().ok())
            .unwrap_or_default();
        let result = result?;
        Ok((result, status.code(), stderr))
    }
}
