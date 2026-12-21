//! Live host integration example: spawns the Go desktop host over stdio and
//! performs the generated-contract hello handshake, one invoke and shutdown.
#![forbid(unsafe_code)]

use std::env;
use std::io::{BufRead, BufReader, Write};
use std::process::{Command, Stdio};

use deepzora_host_client::{Frame, HelloParams, HostSession, Inbound};
use serde_json::{json, Value};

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
        let frame: Frame = serde_json::from_str(trimmed).map_err(|e| format!("bad frame: {e}: {trimmed}"))?;
        let inbound = session.ingest(frame)?;
        match inbound {
            Some(Inbound::Response { id: got, result, error }) => {
                if got.as_str() == Some(id) {
                    if let Some(err) = error {
                        return Err(format!("rpc error {}: {}", err.code, err.message));
                    }
                    return result.ok_or_else(|| "response missing result".to_string());
                }
            }
            Some(Inbound::ReverseRequest { id: req_id, method, .. }) => {
                return Err(format!("unexpected reverse request {method} id={req_id}"));
            }
            _ => {}
        }
    }
}

fn main() -> Result<(), String> {
    let args: Vec<String> = env::args().collect();
    if args.len() < 3 {
        return Err("usage: live_host <host-binary> <home>".to_string());
    }
    let binary = &args[1];
    let home = &args[2];
    let mut child = Command::new(binary)
        .arg("--host-rpc")
        .env("DEEPZORA_HOME", home)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| format!("spawn host: {e}"))?;
    let mut stdin = child.stdin.take().ok_or("missing host stdin")?;
    let stdout = child.stdout.take().ok_or("missing host stdout")?;
    let mut reader = BufReader::new(stdout);
    let mut session = HostSession::new();

    let params = HelloParams::shell(
        "dev",
        "",
        home,
        env::consts::OS,
        env::consts::ARCH,
        true,
    );
    let hello = session.hello_request(&params);
    let hello_id = hello
        .id
        .clone()
        .and_then(|v| v.as_str().map(str::to_string))
        .ok_or("hello id missing")?;
    write_frame(&mut stdin, &hello)?;
    let hello_result = wait_response(&mut reader, &mut session, &hello_id)?;
    session
        .accept_hello(&Value::String(hello_id.clone()), &hello_result)
        .map_err(|e| format!("hello rejected: {e:?}"))?;
    let accepted = session.hello().cloned().ok_or("hello result missing")?;

    let invoke = request("live-2", "desktop/invoke", json!({"method": "Version", "args": []}));
    write_frame(&mut stdin, &invoke)?;
    let version_result = wait_response(&mut reader, &mut session, "live-2")?;

    let shutdown = request(
        "live-3",
        "desktop/shutdown",
        json!({"requestId": "live-host-1", "reason": "user_quit"}),
    );
    write_frame(&mut stdin, &shutdown)?;
    let shutdown_result = wait_response(&mut reader, &mut session, "live-3")?;

    drop(stdin);
    let status = child.wait().map_err(|e| format!("wait host: {e}"))?;
    let mut stderr = String::new();
    if let Some(mut err) = child.stderr.take() {
        use std::io::Read;
        let _ = err.read_to_string(&mut stderr);
    }
    let summary = json!({
        "hello": {
            "protocolVersion": accepted.protocol_version,
            "contractDigest": accepted.contract_digest,
            "runtimeGeneration": accepted.runtime_generation,
            "diagnosticsEnabled": accepted.diagnostics_enabled,
        },
        "service": hello_result.get("service").cloned().unwrap_or(Value::Null),
        "resources": hello_result.get("resources").cloned().unwrap_or(Value::Null),
        "versionInvoke": version_result,
        "shutdown": shutdown_result,
        "hostExitCode": status.code(),
        "stderr": stderr,
    });
    println!("{}", serde_json::to_string(&summary).map_err(|e| e.to_string())?);
    if !status.success() {
        return Err(format!("host exited with {status}"));
    }
    Ok(())
}
