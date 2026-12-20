use deepzora_host_contract::EventwireEvent;
use deepzora_workbench_state::{Decision, Message, MessageRole, WorkbenchState};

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
#[test]
fn extension_surface_uses_extension_session_id_when_event_session_is_absent() {
    let mut state = WorkbenchState::new();
    let event: EventwireEvent = serde_json::from_str(
        r#"{"kind":"extension_surface","extension":{"pluginId":"docs-organizer","surfaceId":"organizer-panel","sessionId":"s-ext","generation":2,"kind":"panel","panel":{"title":"Organize documents","draggable":true,"items":[{"id":"misc/notes.md","label":"notes.md","bucket":"archive"}]}}}"#,
    )
    .unwrap();
    state.apply_event(&event);
    let session = state.session("s-ext").expect("extension session");
    let panel = session
        .panels
        .get("docs-organizer:organizer-panel")
        .expect("panel");
    assert_eq!(panel.surface_id, "organizer-panel");
    assert_eq!(
        panel.assignments.get("misc/notes.md").map(String::as_str),
        Some("archive")
    );
}

#[test]
fn replace_sessions_preserves_matching_state_and_removes_stale_sessions() {
    let mut state = WorkbenchState::new();
    state.set_draft("s-a", "keep draft");
    state.select_session("s-a");
    let user: EventwireEvent = serde_json::from_str(
        r#"{"kind":"user_message","sessionId":"s-a","seq":1,"messageId":"m1","text":"keep history"}"#,
    )
    .unwrap();
    state.apply_event(&user);
    state.set_selection("s-a", vec!["item-1".into()]);
    state.ensure_session("s-b");
    state.select_session("s-b");
    state.set_selection("s-b", vec!["item-2".into()]);

    state.replace_sessions(&[
        ("s-a".to_string(), "Renamed".to_string()),
        ("s-c".to_string(), String::new()),
        ("s-a".to_string(), "Duplicate".to_string()),
        ("".to_string(), "Ignored".to_string()),
    ]);
    assert_eq!(state.session_order(), &["s-a", "s-c"]);
    assert_eq!(state.active_session(), Some("s-a"));
    let a = state.session("s-a").expect("preserved session");
    assert_eq!(a.title, "Renamed");
    assert_eq!(a.messages.len(), 1);
    assert_eq!(state.draft("s-a"), "keep draft");
    assert_eq!(state.selection("s-a"), &["item-1"]);
    assert!(state.session("s-b").is_none());
    assert!(state.selection("s-b").is_empty());

    state.select_session("s-c");
    state.set_session_title("s-c", "Service title");
    assert_eq!(state.session("s-c").unwrap().title, "Service title");
    state.set_session_title("missing", "ignored");
    assert!(state.session("missing").is_none());

    let history = vec![Message {
        id: "h-0".to_string(),
        role: MessageRole::Assistant,
        text: "from host".to_string(),
        reasoning: "why".to_string(),
        tool: None,
        streaming: false,
    }];
    assert!(state.replace_messages("s-a", history.clone()));
    assert_eq!(state.session("s-a").unwrap().messages, history);
    assert!(!state.replace_messages("missing", history));
}

#[test]
fn prepend_messages_adds_older_page_without_duplicating_ids() {
    let mut state = WorkbenchState::new();
    let message = |id: &str, text: &str| Message {
        id: id.to_string(),
        role: MessageRole::User,
        text: text.to_string(),
        reasoning: String::new(),
        tool: None,
        streaming: false,
    };
    state.ensure_session("s-a");
    assert!(state.replace_messages(
        "s-a",
        vec![message("h-2-0", "newer"), message("h-2-1", "latest")]
    ));
    assert!(state.prepend_messages(
        "s-a",
        vec![
            message("h-0-0", "oldest"),
            message("h-2-0", "newer"),
        ]
    ));
    let texts: Vec<&str> = state
        .session("s-a")
        .unwrap()
        .messages
        .iter()
        .map(|m| m.text.as_str())
        .collect();
    assert_eq!(texts, vec!["oldest", "newer", "latest"]);
    assert!(!state.prepend_messages("s-a", vec![message("h-2-0", "newer")]));
    assert!(!state.prepend_messages("missing", vec![message("h-0-0", "oldest")]));
}

#[test]
fn reset_session_clears_state_for_fresh_tab_session() {
    let mut state = WorkbenchState::new();
    state.select_session("s-a");
    state.ensure_session("s-b");
    state.select_session("s-a");
    state.set_session_title("s-a", "Old title");
    state.set_draft("s-a", "old draft");
    state.set_selection("s-a", vec!["item-1".to_string()]);
    state.reset_session("s-new");
    assert_eq!(state.active_session(), Some("s-new"));
    assert!(state.session("s-new").unwrap().messages.is_empty());
    assert_eq!(state.draft("s-new"), "");
    assert_eq!(state.session("s-a").unwrap().title, "Old title");
    assert!(state.session("s-b").is_some());
    state.reset_session("s-a");
    assert_eq!(state.active_session(), Some("s-a"));
    let reset = state.session("s-a").unwrap();
    assert_eq!(reset.title, "");
    assert!(reset.messages.is_empty());
    assert_eq!(state.draft("s-a"), "");
    assert!(state.selection("s-a").is_empty());
}
