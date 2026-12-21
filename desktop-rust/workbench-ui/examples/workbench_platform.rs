//! Real Rune window probe for native platform host/* side effects.
#![forbid(unsafe_code)]

use std::thread;
use std::time::Duration;

use deepzora_workbench_ui::{UiState, native_shell, view};
use serde_json::{Value, json};

fn main() {
    let spec = rune::AppSpec::new("Deepzora Platform Probe", (640.0, 400.0), UiState::default, view);
    let app = rune::App::new(spec);
    let handle = app.handle();
    let app = app.on_ready(move |_window: &rune::WindowHandle| {
        let handle = handle.clone();
        thread::spawn(move || {
            thread::sleep(Duration::from_millis(400));
            let mut calls = native_shell::host_calls(handle.clone(), false);
            let mut results = serde_json::Map::new();
            let mut call = |name: &str, params: Value| -> (bool, Value) {
                match calls(name, &params) {
                    Ok(value) => {
                        results.insert(name.to_string(), json!({"ok": true, "value": value}));
                        (true, value)
                    }
                    Err(error) => {
                        results.insert(name.to_string(), json!({"ok": false, "code": error.code, "message": error.message}));
                        (false, Value::Null)
                    }
                }
            };
            let (_, screens) = call("host/screen.list", json!({}));
            let (_, max_before) = call("host/window.isMaximised", json!({}));
            let (_, min_before) = call("host/window.isMinimised", json!({}));
            let (_, title) = call("host/window.setTitle", json!({"title": "Deepzora Platform Probe"}));
            let (_, center) = call("host/window.center", json!({}));
            let (_, position) = call("host/window.setPosition", json!({"x": 80.0, "y": 80.0}));
            let (_, maximise) = call("host/window.maximise", json!({}));
            thread::sleep(Duration::from_millis(250));
            let (_, max_after) = call("host/window.isMaximised", json!({}));
            let (_, unmaximise) = call("host/window.unmaximise", json!({}));
            thread::sleep(Duration::from_millis(250));
            let (_, max_final) = call("host/window.isMaximised", json!({}));
            let (_, tray_one) = call(
                "host/tray.ensure",
                json!({"openTitle": "Open Deepzora", "quitTitle": "Quit Deepzora", "tooltip": "Deepzora"}),
            );
            let (_, tray_destroy_one) = call("host/tray.destroy", json!({}));
            let (_, tray_two) = call(
                "host/tray.ensure",
                json!({"openTitle": "Open Deepzora", "quitTitle": "Quit Deepzora", "tooltip": "Deepzora"}),
            );
            let (_, tray_destroy_two) = call("host/tray.destroy", json!({}));
            let (_, reject_file) = call("host/shell.openExternal", json!({"url": "file:///etc/passwd"}));
            let (_, reject_js) = call("host/shell.openExternal", json!({"url": "javascript:alert(1)"}));
            let (_, reject_unknown) = call("host/window.explode", json!({}));
            // Hide/show last: hiding a covered window must not end the probe.
            let (_, hide) = call("host/window.hide", json!({}));
            thread::sleep(Duration::from_millis(250));
            let visible_after_hide = handle.is_visible();
            let (_, show) = call("host/window.show", json!({"reason": "probe"}));
            thread::sleep(Duration::from_millis(250));
            let visible_after_show = handle.is_visible();
            let screens_array = screens.get("screens").and_then(Value::as_array).cloned().unwrap_or_default();
            let tray_ready = tray_one.get("ready").and_then(Value::as_bool).unwrap_or(false);
            let tray_reason = tray_one.get("reason").and_then(Value::as_str).unwrap_or("").to_string();
            let tray_two_ready = tray_two.get("ready").and_then(Value::as_bool).unwrap_or(false);
            let maximised_ok = max_after.get("value").and_then(Value::as_bool) == Some(true)
                && max_final.get("value").and_then(Value::as_bool) == Some(false);
            let ok = !screens_array.is_empty()
                && title.is_object()
                && center.is_object()
                && position.is_object()
                && maximise.is_object()
                && unmaximise.is_object()
                && tray_ready
                && tray_two_ready
                && tray_destroy_one.is_object()
                && tray_destroy_two.is_object()
                && reject_file.is_null()
                && reject_js.is_null()
                && reject_unknown.is_null()
                && hide.is_object()
                && show.is_object()
                && visible_after_show;
            let summary = json!({
                "ok": ok,
                "windowVisible": handle.is_visible(),
                "windowError": handle.window_error(),
                "screens": screens_array.len(),
                "screenList": screens,
                "maximisedBefore": max_before,
                "minimisedBefore": min_before,
                "maximisedAfter": max_after,
                "maximisedFinal": max_final,
                "maximisedOk": maximised_ok,
                "trayReady": tray_ready,
                "trayReason": tray_reason,
                "traySecondReady": tray_two_ready,
                "visibleAfterHide": visible_after_hide,
                "visibleAfterShow": visible_after_show,
                "calls": Value::Object(results),
            });
            println!("{}", serde_json::to_string(&summary).unwrap_or_else(|_| "{}".into()));
            handle.quit();
        });
    });
    app.run();
}
