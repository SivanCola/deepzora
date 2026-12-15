# Conversation status panel

The upper right of a conversation has two independent actions. Click the file
and line counts to open **Changes** in the existing workspace dock, even during
an active task. The dock retains both the current-session and workspace views.
Closing the dock returns focus to the same input when it is still mounted.
The transcript controller continues to own the reading position.

**Session status** shows pending approvals, blocked goals and Git errors before
ordinary work. Its panel contains Git, goals, plans, terminals, workflows and
subagents. Empty task sections start collapsed and remain available. **Refresh
all statuses** updates Git, workflows and subagents. **Refresh Git** requests
only the shared changes resource.

- Git summary and the Changes dock share one scoped resource. Counts use the
  existing net diff against HEAD, plus bounded untracked-file statistics.
  Incomplete/failed refreshes retain an explicitly marked estimate. Branches
  and Git actions use the tab's expected workspace; actions offer staging,
  commit, fetch, fast-forward pull and ordinary push, with no force/reset.
  Commits consume staged content only. A workspace opened below the repository
  root rejects commits while any staged paths lie outside its visible subtree,
  including the outside half of a rename; rejection preserves HEAD and index.
- Goal uses its durable lifecycle and existing pause/resume commands. Progress
  shows recorded rounds and budgets, without guessing objective completion.
- Plan/todos use canonical todos and the pending plan approval text. Detail
  expansion never replays a historical tool call into the active todo list.
- Background output is a bounded, non-consuming read of the owning job. UI
  inspection must not advance job_output's cursor or collect its evidence.
  Completed jobs read the durable output tail after in-memory buffers are
  released. Both live and durable snapshots are bounded to 64 KiB and valid UTF-8.
- Workflows use Deepzora's existing automation tasks and run history, with links
  to their conversations. A recorded trigger is not proof of a successful run.
  Lifecycle events in other tabs refresh run details and history, coalesced
  while the panel is open and the page is visible.
- Subagents use the parent's host-owned child catalog. Their conversation is
  read-only and paged with history-window-v1. Cancellation targets the exact
  child runtime, without stopping the parent or a sibling.
  The backend rejects cancellation from read-only tabs. Cancelling a background
  child records its job as killed rather than failed.

```mermaid
flowchart LR
  Watcher[Existing workspace events] --> Git[Scoped changes resource]
  Git --> Counts[File and line counts]
  Git --> Dock[Changes dock]
  Runtime[Session runtime and canonical todos] --> Panel[Expanded status panel]
  Automation[Automation configuration and run history] --> Panel
  Child[Parent-owned child catalog] --> Panel
  Counts --> Dock
  Status[Session status] --> Panel
  Panel --> Commands[Explicit scoped user commands]
```

Collapse state is presentation only. Session changes fence late results and
close the old panel. Hidden pages do not initiate summary scans. Refreshes
coalesce; opening the dock must not create another business-state owner.

Validation covers shared reads, session replacement, errors, watcher lifetime,
non-consuming job output, child ownership/cancellation, actual Git actions in
temporary repositories, and browser keyboard/layout/navigation paths.

## Bottom status bar

The default shows the current branch or workspace and the context meter when
available. Running work and extension alerts remain visible. **Session stats**
opens a labeled list of available metrics, including cost and cache data.
Missing values leave no placeholder. Reported zeroes and estimate markers
remain distinguishable. Escape returns focus to the trigger.

**Settings → General** lets users show, hide and reorder items. Existing lists
retain their order. Legacy branch and workspace entries share a single slot.
**Show all** still offers the full list. **Restore default** selects the two
everyday items.
