use deepzora_host_client::{HelloError, HelloParams, HostSession, Inbound};
use deepzora_host_contract::{CONTRACT_DIGEST, PROTOCOL_VERSION};
use serde_json::json;

#[test]
fn hello_request_uses_generated_contract_and_validates_result() {
    let mut session = HostSession::new();
    let params = HelloParams::shell("0.0.16", "abc123", "/tmp/home", "macos", "arm64", false);
    let frame = session.hello_request(&params);
    assert_eq!(frame.method.as_deref(), Some("desktop/hello"));
    let wire = serde_json::to_value(&frame).unwrap();
    assert!(wire.get("result").is_none(), "request frame must omit result: {wire}");
    assert!(wire.get("error").is_none(), "request frame must omit error: {wire}");
    let encoded = serde_json::to_value(frame.params.expect("params")).unwrap();
    assert_eq!(encoded["protocolVersion"], json!(PROTOCOL_VERSION));
    assert_eq!(encoded["contractDigest"], json!(CONTRACT_DIGEST));
    let mut bad = session.hello_request(&params);
    bad.id = Some(json!("shell-2"));
    let err = session.accept_hello(&json!("shell-2"), &json!({"protocolVersion": 10, "contractDigest": CONTRACT_DIGEST, "runtimeGeneration": "g1", "runId": "", "incidentId": "", "diagnosticsEnabled": false})).unwrap_err();
    assert_eq!(
        err,
        HelloError::ProtocolMismatch {
            expected: PROTOCOL_VERSION,
            got: 10
        }
    );
    session.accept_hello(&json!("shell-1"), &json!({"protocolVersion": PROTOCOL_VERSION, "contractDigest": CONTRACT_DIGEST, "runtimeGeneration": "g1", "runId": "", "incidentId": "", "diagnosticsEnabled": false})).unwrap();
    assert!(session.hello().is_some());
}

#[test]
fn recorded_host_frames_replay_events_and_reverse_requests() {
    let mut session = HostSession::new();
    let mut reverse_methods = Vec::new();
    let mut events = 0;
    for line in include_str!("fixtures/host_frames.jsonl").lines() {
        match session.parse_line(line).expect("valid recorded frame") {
            Some(Inbound::Response { id, result, error }) => {
                if id == json!("shell-1") {
                    session
                        .accept_hello(&id, &result.expect("hello result"))
                        .unwrap();
                }
                assert!(error.is_none());
            }
            Some(Inbound::Event(event)) => {
                assert_eq!(event.name, "agent:event");
                assert_eq!(event.generation, "g1");
                events += 1;
            }
            Some(Inbound::ReverseRequest { method, params, .. }) => {
                reverse_methods.push(method.clone());
                if method == "host/dialog.openFile" {
                    assert_eq!(params["multiple"], json!(true));
                }
            }
            None => {}
        }
    }
    assert_eq!(events, 1);
    assert_eq!(
        reverse_methods,
        vec![
            "host/window.show",
            "host/dialog.openFile",
            "host/tray.ensure"
        ]
    );
    assert_eq!(session.events().len(), 1);
    assert_eq!(session.reverse_requests().len(), 3);
    // Sequence regression is rejected.
    let stale = r#"{"jsonrpc":"2.0","method":"desktop/event","params":{"seq":1,"generation":"g2","name":"agent:event","args":[]}}"#;
    assert!(session.parse_line(stale).is_err());
}
