//! Host-independent Rust workbench state for the native desktop and WASM shell.
//! Credentials, approvals and writes stay in Go; this crate keeps drafts,
//! selection, viewport/window state and a replayable display projection.
#![forbid(unsafe_code)]

pub mod history;
pub mod state;

pub use history::{HistoryWindow, PAGE_SIZE, PagingResult, RESIDENT_PAGES};
pub use state::{
    ApprovalView, AskOptionView, AskQuestionView, AskView, Decision, ExtensionCardState,
    ExtensionPanelState, McpFieldKind, McpFieldView, McpInteractionView, McpOptionView, Message,
    MessageRole, SessionState, ToolCard, WorkbenchState,
};
