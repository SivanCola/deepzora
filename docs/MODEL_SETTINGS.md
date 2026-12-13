# Desktop model settings

[中文](MODEL_SETTINGS.zh-CN.md)

Open **Settings → Providers** or choose **Manage models** in the chat model menu.
Use **Back to workspace** to leave settings. If edits are pending, the app offers to keep editing or discard them. Forms with a separate save action can also offer to save before leaving. Leaving never triggers a connection test.

## Add a provider

Use **Back to connections** to see other providers. **Back to workspace** closes settings.

1. Choose a recommended preset and the model to use. **Advanced settings** contains the protocol and service URL. Review the destination before sending a test.
2. Enter this connection’s own API key. An existing provider's saved key stays with that provider. Services that support unauthenticated local use can be verified without a key.
3. **Save only** remembers the selected model for this connection. It keeps your global default and sends no test prompt. When a required key is missing, **Save and configure later** leaves the connection unavailable until configured.
4. **Save and verify** stores the new connection and sends a short, tool-free request using the selected model. A provider may charge for the request. A failed check keeps the form available. **Retry verification** tests the same connection. **Edit connection** opens its saved settings.
5. During first-time setup, select **Start conversation** after verification to make this model the default and open the conversation. Verification alone never starts a conversation.

For a custom provider, enter a name, protocol, Base URL and models. **Override request URL** takes precedence over Base URL. After saving, use **Verify connection** on the saved provider. Editing a connection clears its verification state. Leaving its key field blank preserves the existing key. Use the clear-key action to remove it.

## Save and apply

Model settings can be saved before startup finishes, after startup fails, or with no active session. Saving alone does not create a session or send a test prompt. Some presets discover available models during setup. Verification and application to running sessions have separate status messages.

| Setting | When it takes effect |
| --- | --- |
| Default chat model | New sessions only; existing sessions keep their selected model |
| Planner, vision, search, and subagent models or reasoning preferences | Before the next run in each affected session |
| Connection URL, protocol, key, model catalog, or capability | Before the next run; accepted work keeps its original connection |
| Remove a provider/model/access, or clear a key | Accepted work finishes; the next run selects a validated available fallback, or is blocked until a model is configured |
| Explicitly switch the current session model | Applies to that session, retaining its existing busy-work and session-ownership checks |

An accepted run includes its planning, tools, retries, approval waits, and children. A queued follow-up, scheduled task, or new bot request is a new run. Explicit project configuration continues to override global preferences.

The page distinguishes **saved, pending application** from **saved, application failed**. The latter lists the affected sessions and offers **Retry application**. Retry uses the latest saved configuration; it does not save the key again. A failed application retains the previous controller and history but blocks affected new runs. Editing while a save is in progress retains the newer draft.

Authentication is tracked separately from persistence and runtime application.
A locally ready connection may still fail remotely. Missing credentials block a
turn before its user message, hooks, or provider request are created. A 401
blocks automatic requests for the same connection and credential; a 403 is
scoped to the failed model where possible. The recovery banner keeps the draft
and attachments and offers credential editing, model selection, connection
testing, and one explicit retry. Saving or testing never replays a failed turn.


## Background processes and sending recovery

Built-in Bash/PowerShell background processes belong to the logical session.
Model connection replacement retains their job IDs, output, cancellation
controls and workspace write leases. Closing a tab follows its existing
keep-running/stop behavior; ending the session cancels its processes.

Background agent tasks still depend on the old runtime. The composer displays
pending settings, specific blockers, the actual model and a sanitized connection
origin. Inspect/stop selected blockers or retry application. Actual task exit
triggers a coalesced application attempt; cancellation alone does not unblock
replacement. Construction failures wait for explicit retry or a new revision.
Automatic application never sends a rejected draft.

**Send once with current settings** authorizes one submission after backend
validation of the runtime, both revisions, all old model routes, credentials
and policy. The next submission uses latest settings by default. Deleted
providers/models, changed credentials (including authentication headers),
tighter policy or unverifiable state disable this option. Address-only changes
may be confirmed; URL authentication, query/path changes are conservatively
treated as unverifiable. The UI omits keys, URL credentials, queries and paths.

A definite rejection retains text/attachments and releases the draft's
submission reservation. A lost response remains unknown: reconcile the original
submission ID before retrying. Accepted receipts take precedence over changed
settings to prevent duplicate execution. Draft-conflict controls appear only
for actual draft/history conflicts.

Desktop/Serve negotiate `model-application-v1`; older hosts keep conservative
behavior and hide unsupported actions. Remote confirmations expire on reconnect
or session changes. CLI/ACP share process ownership and model-replacement guards
and default to latest settings. No config/history format, provider-visible
message or tool schema changes are required. Rate limits and oversized contexts
are separate issues.

## Recovery and older versions

Configuration remains TOML, credentials remain in `.env`, and conversation history keeps its existing format. A key change writes a fresh credential reference before committing the configuration that names it. A failure before the configuration commit leaves the old connection usable; it may leave an unreferenced new credential. Cleanup only considers references created by that failed edit. It does not scan or delete user-defined credential variables.

After a lost save response, the page reads the request receipt and current settings before offering another save. Completed receipts survive restart and contain request identity and revisions, never a key. If no durable evidence exists, the result is `unknown_result`; review the saved values first. Deepzora does not automatically repeat an uncertain write.

In-progress records live in a private transaction directory under Deepzora
home. Recovery removes only a new slot named by that record and only while the
old configuration revision is still authoritative. Before publication, the
record stores the exact candidate configuration revision. Recovery completes
the receipt only when that revision and its credential references match,
including edits that allocate no credential slots. Concurrent or unreadable
state and failed cleanup are retained for diagnosis instead of being overwritten.

Request digests use a private, persistent authentication key so identical
requests remain identifiable across process restarts. Receipts from versions
without a stable digest cannot verify replayed request content; reload settings
instead of treating them as a new write.

Credential repair never rewrites `.env` to verify permissions. It checks access
without truncating the file and refuses linked or replaced targets. A successful
access check does not prove that the existing file can be atomically replaced.

Older versions can read the saved TOML and `.env` references. Downgrading loses the new application behavior and can reintroduce the active-session dependency and immediate runtime refresh defects. Downgrade does not require deleting configuration or history.

Implementation and qualification evidence are tracked in [Model settings runtime validation](MODEL_SETTINGS_RUNTIME_VALIDATION.md).

## Manage models

**Refresh models** opens a searchable selection dialog. Existing models are checked and locked. **Add selected models** appends only selected new models to the form; save the provider to apply them. Discovery failure does not prevent manual entry.

**Add manually** and each row's edit button open a model dialog. Enter the exact model ID, optional context/output limits, and image capability. Empty limits inherit defaults. Output `-1` omits optional limits; protocols requiring a limit still use their fallback. Image **Auto** uses metadata; overrides must match the endpoint's actual capability. Editing limits preserves existing reasoning overrides.

Deleting a model stages its removal; cancel the provider form to undo it. The default model stays unchanged if it remains in the list, otherwise the first remaining model becomes the provider default.

**Test model** sends a short request through the selected adapter with no conversation history or tools. It uses the current form, including an unsaved key, and may incur a small provider charge. Neither testing nor discovery saves credentials or configuration. Editing the connection invalidates previous test results. Success confirms that the request was accepted, not every model capability.

The chat menu groups saved, available models by provider and displays context/image metadata when available. Editing model settings does not change system prompts or tool schemas.

## Windows window behavior

Windows settings keeps the minimize, maximize/restore, and close-window buttons at the top right. The title strip and caption buttons share a 48 CSS px height and the settings background, independently of the underlying Workbench or Creation layout. The empty title strip is draggable; the Back button, form controls, and caption buttons are not drag regions.

**Back to workspace** only leaves settings. **Close window** retains the configured close behavior in General settings. A model dialog's close button only dismisses that dialog.

### Windows reference research and validation boundary (2026-09-05)

- Reference: ZCode for Windows.
- Installed application code confirms native Windows caption buttons, a transparent title-bar overlay with a 48px baseline updated with UI zoom, a full-page settings component, separate return and window-close actions, and configurable close-to-tray behavior.
- Deepzora applies the same shared caption geometry and colors to settings through the Electron shell's window controls.
- Deepzora's Windows browser preview was checked for caption geometry, colors, and Workbench/Creation transitions. Settings navigation and child-dialog tests also passed.
- Native Windows dragging, system scaling, maximize, and tray acceptance checks remain unverified. Installed-code inspection does not replace those checks.
