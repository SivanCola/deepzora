//! Generated desktop host contract types shared by Rust shell targets.
#![forbid(unsafe_code)]

include!("../../../desktop/frontend/src/generated/hostContract.generated.rs");

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn contract_metadata_is_exposed() {
        assert_eq!(PROTOCOL_VERSION, 11);
        assert!(CONTRACT_DIGEST.starts_with("sha256:"));
        assert!(EVENTS.contains(&"agent:event"));
        assert!(COMMAND_NAMES.contains(&"InvokeExtensionAction"));
    }

    #[test]
    fn billing_valuation_round_trips_json() {
        let raw = r#"{"money":{"amount":"1.25","currency":"USD"},"basis":"test","source":"provider","asOf":"2026-12-18T00:00:00Z","rateSnapshot":{"base":"USD","quote":"CNY","rate":7.1,"source":"test","asOf":"2026-12-18T00:00:00Z"},"stale":false}"#;
        let value: BillingValuation =
            serde_json::from_str(raw).expect("generated Rust type decodes contract JSON");
        assert_eq!(value.money.amount, "1.25");
        assert_eq!(value.as_of, "2026-12-18T00:00:00Z");
        assert_eq!(value.rate_snapshot.as_ref().map(|s| s.rate), Some(7.1));
        let encoded = serde_json::to_string(&value).expect("serialize");
        let again: BillingValuation = serde_json::from_str(&encoded).expect("round trip");
        assert_eq!(again, value);
    }
    #[test]
    fn recorded_panel_event_replays_into_rust_types() {
        let raw = include_str!("../tests/fixtures/event_panel.json");
        let event: EventwireEvent = serde_json::from_str(raw).expect("recorded event decodes");
        assert_eq!(event.kind, "extension_surface");
        assert_eq!(event.session_id.as_deref(), Some("desktop-main-1"));
        let extension = event.extension.expect("extension payload");
        assert_eq!(extension.plugin_id, "docs-organizer");
        let panel = extension.panel.expect("panel payload");
        assert_eq!(panel.draggable, Some(true));
        assert_eq!(panel.items[0].id, "docs/intro.md");
        assert_eq!(panel.actions.expect("actions")[0].action_id, "apply");
    }
}
