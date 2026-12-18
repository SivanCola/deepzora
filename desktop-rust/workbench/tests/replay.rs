use deepzora_host_contract::EventwireEvent;
use deepzora_workbench_state::{Decision, MessageRole, WorkbenchState};

#[test]
fn event_replay_keeps_sessions_drafts_approvals_and_panels_isolated() {
    let mut state = WorkbenchState::new();
    state.set_draft("s-a", "draft a");
    state.set_draft("s-b", "draft b");
    state.select_session("s-a");

    let user: EventwireEvent = serde_json::from_str(
        r#"{"kind":"user_message","sessionId":"s-a","seq":1,"messageId":"m1","text":"organize docs"}"#,
    )
    .unwrap();
    state.apply_event(&user);
    let text: EventwireEvent =
        serde_json::from_str(r#"{"kind":"text","sessionId":"s-a","seq":2,"text":"Working "}"#)
            .unwrap();
    state.apply_event(&text);
    let text2: EventwireEvent =
        serde_json::from_str(r#"{"kind":"text","sessionId":"s-a","seq":3,"text":"on it."}"#)
            .unwrap();
    state.apply_event(&text2);
    let approval: EventwireEvent = serde_json::from_str(
        r#"{"kind":"approval_request","sessionId":"s-a","seq":4,"approval":{"id":"ap1","tool":"write_file","subject":"write summary.md","reason":"needs approval"}}"#,
    )
    .unwrap();
    state.apply_event(&approval);

    let panel_raw = include_str!("../../contract/tests/fixtures/event_panel.json")
        .replace("desktop-main-1", "s-a");
    let panel: EventwireEvent = serde_json::from_str(&panel_raw).unwrap();
    state.apply_event(&panel);
    // A late event for another session must not touch active session state.
    let late: EventwireEvent =
        serde_json::from_str(r#"{"kind":"text","sessionId":"s-b","seq":1,"text":"background"}"#)
            .unwrap();
    state.apply_event(&late);

    let a = state.session("s-a").expect("session a");
    assert_eq!(a.messages.len(), 2);
    assert_eq!(a.messages[1].role, MessageRole::Assistant);
    assert_eq!(a.messages[1].text, "Working on it.");
    assert_eq!(
        a.pending_approval.as_ref().map(|v| v.id.as_str()),
        Some("ap1")
    );
    assert_eq!(a.panels.len(), 1);
    assert_eq!(state.session("s-b").unwrap().messages.len(), 1);
    assert_eq!(state.draft("s-a"), "draft a");
    assert_eq!(state.draft("s-b"), "draft b");

    // Approval intent clears only the matching host prompt.
    assert_eq!(state.decide_approval("s-a", "wrong", Decision::Deny), None);
    assert_eq!(
        state.decide_approval("s-a", "ap1", Decision::AllowOnce),
        Some(Decision::AllowOnce)
    );
    assert!(state.session("s-a").unwrap().pending_approval.is_none());

    let answered: EventwireEvent = serde_json::from_str(
        r#"{"kind":"prompt_answered","sessionId":"s-a","seq":8,"promptId":"ap1"}"#,
    )
    .unwrap();
    state.apply_event(&answered);
    let done: EventwireEvent =
        serde_json::from_str(r#"{"kind":"turn_done","sessionId":"s-a","seq":9}"#).unwrap();
    state.apply_event(&done);
    assert!(!state.session("s-a").unwrap().running);
    assert!(!state.session("s-a").unwrap().messages[1].streaming);

    // Stale generation for the panel is rejected.
    let stale_panel: EventwireEvent = serde_json::from_str(
        r#"{"kind":"extension_surface","sessionId":"s-a","seq":10,"extension":{"pluginId":"docs-organizer","surfaceId":"organizer-panel","generation":1,"kind":"panel","panel":{"items":[]}}}"#,
    )
    .unwrap();
    state.apply_event(&stale_panel);
    assert_eq!(
        state.session("s-a").unwrap().panels["docs-organizer:organizer-panel"].generation,
        4
    );
    assert_eq!(state.submit_draft("s-a").as_deref(), Some("draft a"));
}
