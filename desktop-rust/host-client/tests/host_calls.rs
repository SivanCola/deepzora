use deepzora_host_client::host_calls::{
    dispatch_host_call, HostCallError, INVALID_PARAMS, METHOD_NOT_FOUND,
};
use serde_json::{json, Value};

#[test]
fn window_and_lifecycle_calls_match_electron_response_shapes() {
    assert_eq!(
        dispatch_host_call("host/window.show", &json!({"reason": "tray"})).unwrap(),
        json!({})
    );
    for method in [
        "host/window.hide",
        "host/app.hide",
        "host/window.maximise",
        "host/window.unmaximise",
        "host/window.minimise",
        "host/window.unminimise",
        "host/window.toggleMaximise",
        "host/window.center",
        "host/devtools.toggle",
        "host/app.quit",
    ] {
        assert_eq!(dispatch_host_call(method, &json!({})).unwrap(), json!({}), "{method}");
    }
    assert_eq!(
        dispatch_host_call("host/window.isMaximised", &json!({})).unwrap(),
        json!({"value": false})
    );
    assert_eq!(
        dispatch_host_call("host/window.isMinimised", &json!(null)).unwrap(),
        json!({"value": false})
    );
    assert_eq!(
        dispatch_host_call("host/window.setPosition", &json!({"x": 10, "y": -20})).unwrap(),
        json!({})
    );
    assert_eq!(
        dispatch_host_call("host/window.setTitle", &json!({"title": "Deepzora"})).unwrap(),
        json!({})
    );
    assert_eq!(
        dispatch_host_call("host/screen.list", &json!({})).unwrap(),
        json!({"screens": []})
    );
    assert_eq!(
        dispatch_host_call("host/app.relaunch", &json!({"args": ["--flag"], "execPath": "/tmp/app"})).unwrap(),
        json!({})
    );
}

#[test]
fn headless_tray_and_dialogs_degrade_to_cancelled_or_unavailable() {
    assert_eq!(
        dispatch_host_call("host/tray.ensure", &json!({"openTitle": "Open"})).unwrap(),
        json!({"ready": false, "reason": "native_tray_unavailable"})
    );
    assert_eq!(dispatch_host_call("host/tray.destroy", &json!({})).unwrap(), json!({}));
    assert_eq!(dispatch_host_call("host/dialog.openDirectory", &json!({})).unwrap(), json!({"path": ""}));
    assert_eq!(dispatch_host_call("host/dialog.openFile", &json!({})).unwrap(), json!({"paths": []}));
    assert_eq!(dispatch_host_call("host/dialog.saveFile", &json!({})).unwrap(), json!({"path": ""}));
    assert_eq!(dispatch_host_call("host/dialog.message", &json!({})).unwrap(), json!({"button": ""}));
}

#[test]
fn external_urls_are_restricted_to_safe_protocols() {
    for url in ["http://example.test", "https://example.test/a", "mailto:user@example.test"] {
        assert_eq!(
            dispatch_host_call("host/shell.openExternal", &json!({"url": url})).unwrap(),
            json!({}),
            "{url}"
        );
    }
    for url in ["file:///etc/passwd", "javascript:alert(1)", "ftp://example.test", ""] {
        let error = dispatch_host_call("host/shell.openExternal", &json!({"url": url})).unwrap_err();
        assert_eq!(error.code, INVALID_PARAMS, "{url}");
    }
}

#[test]
fn malformed_params_and_unknown_methods_are_rejected() {
    let error: HostCallError = dispatch_host_call("host/window.show", &json!({})).unwrap_err();
    assert_eq!(error.code, INVALID_PARAMS);
    let error = dispatch_host_call("host/window.setPosition", &json!({"x": 1, "y": "two"})).unwrap_err();
    assert_eq!(error.code, INVALID_PARAMS);
    let error = dispatch_host_call("host/app.relaunch", &json!({"args": [1]})).unwrap_err();
    assert_eq!(error.code, INVALID_PARAMS);
    let error = dispatch_host_call("host/tray.ensure", &json!({"openTitle": 5})).unwrap_err();
    assert_eq!(error.code, INVALID_PARAMS);
    let error = dispatch_host_call("host/window.show", &json!(["not", "an", "object"])).unwrap_err();
    assert_eq!(error.code, INVALID_PARAMS);
    let error = dispatch_host_call("host/unknown.method", &Value::Null).unwrap_err();
    assert_eq!(error.code, METHOD_NOT_FOUND);
    assert!(error.message.contains("unknown host method"));
}
