//! Headless shell adapter for Go host/* reverse requests. The native desktop
//! shell delegates these to platform APIs; this table keeps the same response
//! shapes and parameter validation so a Rust workbench can acknowledge host
//! window, tray, screen, dialog and lifecycle calls without a Go client error.

use serde_json::{json, Value};

pub const INVALID_PARAMS: i64 = -32602;
pub const METHOD_NOT_FOUND: i64 = -32601;
pub const INTERNAL_ERROR: i64 = -32603;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HostCallError {
    pub code: i64,
    pub message: String,
}

impl HostCallError {
    fn invalid(message: impl Into<String>) -> Self {
        Self {
            code: INVALID_PARAMS,
            message: message.into(),
        }
    }

    fn unknown(method: &str) -> Self {
        Self {
            code: METHOD_NOT_FOUND,
            message: format!("unknown host method: {method}"),
        }
    }

    /// A platform operation that the shell understood but could not complete.
    pub fn internal(message: impl Into<String>) -> Self {
        Self {
            code: INTERNAL_ERROR,
            message: message.into(),
        }
    }
}

fn require_object(params: &Value) -> Result<(), HostCallError> {
    if params.is_object() || params.is_null() {
        Ok(())
    } else {
        Err(HostCallError::invalid("host call params must be an object"))
    }
}

fn string_param<'a>(params: &'a Value, key: &str) -> Result<&'a str, HostCallError> {
    params
        .get(key)
        .and_then(Value::as_str)
        .ok_or_else(|| HostCallError::invalid(format!("host call param {key} must be a string")))
}

fn number_param(params: &Value, key: &str) -> Result<f64, HostCallError> {
    params
        .get(key)
        .and_then(Value::as_f64)
        .ok_or_else(|| HostCallError::invalid(format!("host call param {key} must be a number")))
}

fn string_list_param(params: &Value, key: &str) -> Result<Vec<String>, HostCallError> {
    let items = params
        .get(key)
        .and_then(Value::as_array)
        .ok_or_else(|| HostCallError::invalid(format!("host call param {key} must be a string list")))?;
    items
        .iter()
        .map(|item| {
            item.as_str()
                .map(str::to_string)
                .ok_or_else(|| HostCallError::invalid(format!("host call param {key} must contain strings")))
        })
        .collect()
}

fn external_url(params: &Value) -> Result<String, HostCallError> {
    let url = string_param(params, "url")?;
    if url.starts_with("http://") || url.starts_with("https://") || url.starts_with("mailto:") {
        Ok(url.to_string())
    } else {
        Err(HostCallError::invalid("refusing to open an external URL with an unsupported protocol"))
    }
}

/// Dispatches one Go host/* reverse request for a shell without native platform
/// surfaces. Window and lifecycle operations return the protocol's empty object;
/// queries return safe defaults; dialogs behave as user-cancelled; tray reports
/// unavailable; unknown methods fail with JSON-RPC method-not-found.
pub fn dispatch_host_call(method: &str, params: &Value) -> Result<Value, HostCallError> {
    require_object(params)?;
    match method {
        "host/window.show" => {
            string_param(params, "reason")?;
            Ok(json!({}))
        }
        "host/window.hide"
        | "host/app.hide"
        | "host/window.maximise"
        | "host/window.unmaximise"
        | "host/window.minimise"
        | "host/window.unminimise"
        | "host/window.toggleMaximise"
        | "host/window.center"
        | "host/devtools.toggle"
        | "host/tray.destroy"
        | "host/app.quit" => Ok(json!({})),
        "host/window.isMaximised" | "host/window.isMinimised" => Ok(json!({"value": false})),
        "host/window.setPosition" => {
            number_param(params, "x")?;
            number_param(params, "y")?;
            Ok(json!({}))
        }
        "host/window.setTitle" => {
            string_param(params, "title")?;
            Ok(json!({}))
        }
        "host/screen.list" => Ok(json!({"screens": []})),
        "host/dialog.openDirectory" => Ok(json!({"path": ""})),
        "host/dialog.openFile" => Ok(json!({"paths": []})),
        "host/dialog.saveFile" => Ok(json!({"path": ""})),
        "host/dialog.message" => Ok(json!({"button": ""})),
        "host/shell.openExternal" => {
            external_url(params)?;
            Ok(json!({}))
        }
        "host/app.relaunch" => {
            string_list_param(params, "args")?;
            if let Some(exec_path) = params.get("execPath") {
                if !exec_path.is_string() {
                    return Err(HostCallError::invalid("host call param execPath must be a string"));
                }
            }
            Ok(json!({}))
        }
        "host/tray.ensure" => {
            for key in ["openTitle", "openTooltip", "quitTitle", "quitTooltip", "tooltip"] {
                if let Some(value) = params.get(key) {
                    if !value.is_string() {
                        return Err(HostCallError::invalid(format!("host call param {key} must be a string")));
                    }
                }
            }
            Ok(json!({"ready": false, "reason": "native_tray_unavailable"}))
        }
        _ => Err(HostCallError::unknown(method)),
    }
}
