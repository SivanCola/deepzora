//! Rust host-protocol framing and replay helpers for the native desktop shell.
//! It decodes desktop/event notifications, queues host/* reverse requests for
//! the platform adapter, and validates hello handshake fields against the
//! generated contract constants.
#![forbid(unsafe_code)]

pub mod host_calls;
#[cfg(not(target_arch = "wasm32"))]
pub mod native;
pub mod web;

use deepzora_host_contract::{CONTRACT_DIGEST, PROTOCOL_VERSION};
use serde::{Deserialize, Serialize};
use serde_json::Value;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HelloParams {
    #[serde(rename = "protocolVersion")]
    pub protocol_version: i64,
    #[serde(rename = "contractDigest")]
    pub contract_digest: String,
    pub build: BuildInfo,
    pub host: HostInfo,
    pub instance: HelloInstance,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct BuildInfo {
    pub version: String,
    pub channel: String,
    pub commit: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HostInfo {
    pub name: String,
    pub version: String,
    pub chrome: String,
    pub platform: String,
    pub arch: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HelloInstance {
    pub home: String,
    pub dev: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HelloResult {
    #[serde(rename = "protocolVersion")]
    pub protocol_version: i64,
    #[serde(rename = "contractDigest")]
    pub contract_digest: String,
    #[serde(rename = "runtimeGeneration")]
    pub runtime_generation: String,
    #[serde(rename = "runId")]
    pub run_id: String,
    #[serde(rename = "incidentId")]
    pub incident_id: String,
    #[serde(rename = "diagnosticsEnabled")]
    pub diagnostics_enabled: bool,
    #[serde(default)]
    pub service: Option<Value>,
    #[serde(default)]
    pub resources: Option<Value>,
}

impl HelloParams {
    pub fn shell(
        version: &str,
        commit: &str,
        home: &str,
        platform: &str,
        arch: &str,
        dev: bool,
    ) -> Self {
        Self {
            protocol_version: PROTOCOL_VERSION,
            contract_digest: CONTRACT_DIGEST.to_string(),
            build: BuildInfo {
                version: version.to_string(),
                channel: "rust-shell".to_string(),
                commit: commit.to_string(),
            },
            host: HostInfo {
                name: "deepzora-rust".to_string(),
                version: version.to_string(),
                chrome: String::new(),
                platform: platform.to_string(),
                arch: arch.to_string(),
            },
            instance: HelloInstance {
                home: home.to_string(),
                dev,
            },
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum HelloError {
    ProtocolMismatch { expected: i64, got: i64 },
    ContractMismatch,
    InvalidResult(String),
}

pub fn validate_hello_result(result: &HelloResult) -> Result<(), HelloError> {
    if result.protocol_version != PROTOCOL_VERSION {
        return Err(HelloError::ProtocolMismatch {
            expected: PROTOCOL_VERSION,
            got: result.protocol_version,
        });
    }
    if result.contract_digest != CONTRACT_DIGEST {
        return Err(HelloError::ContractMismatch);
    }
    if result.run_id.is_empty() && result.incident_id.is_empty() && !result.diagnostics_enabled {
        // The Go host deliberately sends empty identifiers when diagnostics
        // are disabled; the fields must still be present on the wire.
    }
    Ok(())
}

#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
pub struct RpcError {
    pub code: i64,
    pub message: String,
    #[serde(default)]
    pub data: Option<Value>,
}

#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
pub struct Frame {
    pub jsonrpc: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub id: Option<Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub method: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub params: Option<Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub result: Option<Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub error: Option<RpcError>,
}

/// HostEvent is one desktop/event notification from the Go service.
#[derive(Debug, Clone, PartialEq, Deserialize, Serialize)]
pub struct HostEvent {
    pub seq: i64,
    pub generation: String,
    pub name: String,
    #[serde(default)]
    pub args: Vec<Value>,
}

#[derive(Debug, Clone, PartialEq)]
pub enum Inbound {
    Event(HostEvent),
    ReverseRequest {
        id: Value,
        method: String,
        params: Value,
    },
    Response {
        id: Value,
        result: Option<Value>,
        error: Option<RpcError>,
    },
}

#[derive(Debug, Default)]
pub struct HostSession {
    events: Vec<HostEvent>,
    reverse: Vec<(Value, String, Value)>,
    responses: Vec<(Value, Option<Value>, Option<RpcError>)>,
    pending_hello: Option<HelloResult>,
    next_request_id: u64,
}

impl HostSession {
    pub fn new() -> Self {
        Self {
            next_request_id: 1,
            ..Self::default()
        }
    }

    pub fn hello_request(&mut self, params: &HelloParams) -> Frame {
        let id = format!("shell-{}", self.next_request_id);
        self.next_request_id += 1;
        Frame {
            jsonrpc: "2.0".to_string(),
            id: Some(Value::String(id)),
            method: Some("desktop/hello".to_string()),
            params: Some(serde_json::to_value(params).expect("hello params serialize")),
            result: None,
            error: None,
        }
    }

    pub fn accept_hello(&mut self, id: &Value, result: &Value) -> Result<(), HelloError> {
        let parsed: HelloResult = serde_json::from_value(result.clone())
            .map_err(|e| HelloError::InvalidResult(e.to_string()))?;
        validate_hello_result(&parsed)?;
        let _ = id;
        self.pending_hello = Some(parsed);
        Ok(())
    }

    pub fn ingest(&mut self, frame: Frame) -> Result<Option<Inbound>, String> {
        if frame.jsonrpc != "2.0" {
            return Err("invalid jsonrpc version".to_string());
        }
        if let Some(method) = &frame.method {
            if method == "desktop/event" {
                let event: HostEvent = serde_json::from_value(frame.params.unwrap_or(Value::Null))
                    .map_err(|e| format!("invalid desktop/event: {e}"))?;
                if !self.events.is_empty() && event.seq <= self.events.last().expect("checked").seq
                {
                    return Err("desktop/event sequence moved backwards".to_string());
                }
                self.events.push(event.clone());
                return Ok(Some(Inbound::Event(event)));
            }
            if method.starts_with("host/") {
                let id = frame
                    .id
                    .ok_or_else(|| "host reverse request missing id".to_string())?;
                let params = frame.params.unwrap_or(Value::Object(Default::default()));
                self.reverse
                    .push((id.clone(), method.clone(), params.clone()));
                return Ok(Some(Inbound::ReverseRequest {
                    id,
                    method: method.clone(),
                    params,
                }));
            }
            return Err(format!("unexpected method {method}"));
        }
        let id = frame.id.ok_or_else(|| "response missing id".to_string())?;
        if let Some(error) = &frame.error {
            self.responses.push((id.clone(), None, Some(error.clone())));
            return Ok(Some(Inbound::Response {
                id,
                result: None,
                error: frame.error,
            }));
        }
        self.responses
            .push((id.clone(), frame.result.clone(), None));
        Ok(Some(Inbound::Response {
            id,
            result: frame.result,
            error: None,
        }))
    }

    pub fn parse_line(&mut self, line: &str) -> Result<Option<Inbound>, String> {
        let frame: Frame = serde_json::from_str(line).map_err(|e| format!("invalid frame: {e}"))?;
        self.ingest(frame)
    }

    pub fn events(&self) -> &[HostEvent] {
        &self.events
    }
    pub fn reverse_requests(&self) -> &[(Value, String, Value)] {
        &self.reverse
    }
    pub fn hello(&self) -> Option<&HelloResult> {
        self.pending_hello.as_ref()
    }
}
