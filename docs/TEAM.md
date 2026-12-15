# Desktop teams

[中文](TEAM.zh-CN.md)

## Quick start

A member is an AI assistant with its own conversation, instructions and working folder. A group brings members together for a task. Open **Settings → Team → Members & groups** to get started.

### Try a code review

1. Select **Use a template → Code review**. Review each member’s name, role, instructions, initial model and permissions. Both start read-only. Choose a shared group folder if both need to see the same project.
2. Choose who opens the conversation. In a new team, confirm which member may manage the roster. Creating the group saves the setup without sending a message, calling a model or granting secrets.
3. Select **Open group chat**. Copy the sample task or write your own. For example, “Check the current changes for regressions and tell me which tests are missing.” Send it when ready.

**Admin opens the round** calls the group administrator first. **All members** calls a model for each member, starting with the administrator. Use **@** to choose specific responders. Further hand-offs can add calls and cost.

### Start with one member

Select **New member**, enter a name and save. The first member can manage the roster. Choose **Start private chat** to work one-on-one. Choose **Add second member**, then **New group** to invite both. Group administrators manage their own group. You decide who can manage the whole team and who can write files.

In a manager’s private chat, try “Check who is on my team. Add a reviewer if needed and create a group for us.” The member can check the roster with `list_agents`, add a member with `create_agent`, create a group with `create_group` or delegate work with `message_agent`. In a regular conversation, use the settings page to get started. Team tools require a member’s chat.

### Share only what is needed

Use **Memory** for member preferences, group checklists or team conventions. Review each proposed shared change separately. In **Secrets**, enter values only in the password field. Grant access by member. Choose system protection or temporary use, and migrate older unencrypted values when ready.

For agent instructions, open `/deepzora-guide` and ask for its Team reference, `references/team.md`. It loads on demand.

You can also inspect the local roster in a terminal. `deepzora team list --json` shows active members and groups without changing membership, sending messages or authorizing actions.

## Implementation

See [List Team members and groups](CLI.md#list-team-members-and-groups) for the command output and its limits.

The Team port supports local macOS, Linux and Windows Desktop. Its implementation
is tracked in [the delivery ledger](TEAM_PORT_STATUS.md), with platform and model
evidence in [the qualification record](TEAM_ACCEPTANCE.md). It
provides storage, orchestration, Controller seats and a local Desktop host with
generated member/group configuration, private conversations, group chat,
shared memory, opt-in review, schedules, credential infrastructure and member
usage. The seven-layer stack enables credentials after boundary/native acceptance;
the standalone credential-infrastructure layer keeps them gated.
Each data directory has one roster with up to 32 members and 16 groups. There
are no CLI, Serve, ACP or SSH Team entry points. Saved members can expose
Weixin/Feishu messaging channels through their Messaging channels detail page.
Channels inherit the member's model, memory and permissions and route results
only to the task's originating channel. See [Bot Channels](BOT_CHANNELS.md) for
legacy configuration/history migration and delivery guarantees.

## Ownership

`internal/teamroster` owns versioned roster validation, revision-checked writes,
exchange records, group logs and round state. Writes use Deepzora's identity-aware
cross-process locks and strict atomic replacement. The host must acquire the
writer lease before driving the service; a plain Store is a persistence primitive,
not an authorization boundary.

`internal/team` owns agent authorization, bounded handoffs, group speaker order,
timers and recovery. It reaches sessions only through `Panes`. `Pane.Deliver`
must acknowledge durable inbox storage before returning success. The controller
must report the actual outcome and replies consumed through `Settlement`.

`internal/hostframe` makes untrusted text inert with respect to host-owned tags.
It does not grant execution authority. Agent instructions and messages remain
data subject to the receiving session's execution permissions.

## Persistence and compatibility

Roster schema 1 is new Deepzora-only state. Only the canonical permission values
`read-only`, `workspace-write` and `danger-full-access` are accepted; an omitted
permission is left for the desktop owner to resolve. No Reasonix data is imported.
Newer schemas refuse writes; corrupt records are preserved and reported.
Interrupted trailing JSONL entries are ignored and cut before the next append.

Each group's `log.jsonl` remains authoritative. The adjacent `log.index`
stores byte offsets, cumulative member message and event counts, prefix digests
and request IDs. It omits message bodies. Missing, corrupt or outdated indexes
are rebuilt from the log. Readers can use the log even when the index cannot be
written. Writers check request IDs under the log lock to prevent duplicates.

Appends preserve cursors and read positions. Replacing the file invalidates
existing cursors and in-flight read acknowledgements. A saved read position
remains valid if the content through that position has the same digest.
Otherwise, all member messages and events count as unread again.

A request ID can retry only the same sender, recipient, parent, group, reply
destination, execution ceiling and message. A mismatching retry is rejected.
On restart, unfinished exchanges and rounds are interrupted before sessions resume;
the Controller adapter refuses queued work that has already settled.

Team state uses its own versioned namespace. Existing sessions and presets are
not rewritten in bulk. Disable the Team schedules to stop new scheduled work
while retaining its data. Before downgrading the app, exit every newer process;
older applications must not write the new Team state. Usage indexes are rebuildable from original
records. A shell/service/renderer contract mismatch still refuses startup.

The writer lease coordinates cooperating processes on all three platforms. It
does not isolate the store from programs running as the same operating-system
user. This is especially relevant to Windows shells, which follow Deepzora's
existing host-user execution contract.

## Validation

Run `go test ./internal/teamroster ./internal/team ./internal/hostframe` and the
same packages with `-race` where supported. The regression suite covers revision
conflicts, corruption, future schemas, actual child-process lease contention,
canonical permissions, idempotency, handoff cycles, consumed replies, group
timers, approval contracts and restart recovery. Windows cross-compilation is
only compilation evidence; native runtime acceptance remains a separate gate.

Ordinary boots keep their existing provider request and tool registry. Team
boots add the same Team tools and append current identity at the turn tail.
Incoming Team work has host provenance and a scoped execution ceiling; it cannot
rewrite the member's persistent permission. Fresh configuration approvals compare
the reviewed roster revision before committing. Existing session, preset
and provider credential formats are unchanged. New Team secrets use protected
or temporary slots. Unmigrated legacy secrets remain unencrypted on disk.
Additional Desktop commands and events change the
contract digest and require matching Go, frontend and Electron artifacts.
The copied MIT license is retained
in `internal/team/UPSTREAM_LICENSE` and also covers the extracted roster and
host-framing packages.

## Desktop lifecycle

`desktop/internal/teamhost` owns one writer lease and serialized seat admission.
The Desktop adapter uses the existing canonical session service, workspace
registry, Controller and detached-runtime registry. It persists canonical session
routes and keeps background work independent of foreground workspace selection.
Closing a Team chat releases its display reference. Idle background seats may
be reclaimed after ten minutes; the six-seat soft cap only reclaims safe idle
seats. Pending approvals, inbox items and jobs keep their runtime.

Shutdown cancels the clock and new admission, closes every seat, waits for
Controller store release and only then gives up the Team lease. Waiting for
finalization and synchronous controller cleanup run outside the global runtime gates.
If Team cleanup takes over 20 seconds, exit reports a retryable failure; retry
joins the same cleanup attempts and retains the lease until every seat closes.
If an attempt has finished with a cleanup error, retry resumes the retained seat's
teardown, skips an already finalized Controller and releases the remaining host
resources. Completed seats are not closed again.
Configuration commands compare revisions and commit bounded retry receipts atomically with
the change. Conflicts retain the caller's draft; changed request-key reuse fails.
Program approval remains at the normal workspace boundary; roster paths do not
silently approve project programs. A member's copied preset retains complete
prompt mode, runtime-context selection and the distinction between unrestricted
and an explicitly empty tool list.

The Go runtime supplies browser member identity through private grants. Electron
derives persistent partitions from that identity; different seats of one member
share login state and different members use different stores. Renderer page-open
requests ask Go for their owner and cannot choose a partition. Restored pages
retain the same partition and reject callbacks from the replaced page instance.

## Desktop Team navigation

In an empty team, use the sidebar shortcut to create your first AI member.
Only a name is required. Role and instructions describe the work. You can add
an avatar, preset and working directory later. A duplicate name shows an
inline message and preserves the other fields.

Open **Team → Manage team → Members & groups**. The first member can manage
members, and at least one member must retain that permission. Create two members
to start a group. After saving, focus returns to the saved card, where you can
open its chat.

If you leave a member, group, memory, schedule or secret editor with unsaved
changes, choose **Keep editing** or **Discard and leave**. Valid drafts also
offer **Save and continue**. A failed save keeps the editor open with your input.

**Activity** lists active chats, outstanding assignments and the 50 most recent
settled assignments. **Recipient chat** jumps to the request. **Source chat**
locates a reply returned to the sender's private chat or opens the originating
group. Activity and both message cards share a short reference number.
Private message text stays in the chat. Choose **Activity** on the message
to return to the record. Read ordinary group messages in the group.

Members copy the entire selected preset, including prompt mode, runtime context
and tool limits. Edit that independent copy in the member editor. The initial
model seeds new conversations. Existing sessions retain their chosen model.
Names and avatars update immediately. Static prompt and tool changes show as
pending until the member is idle and the desktop can apply them.

Private chat shows the member's name and avatar above the composer and in the
conversation title. **Member settings** opens that member's editor directly.
Closing settings returns to the private chat. The permission selector also
edits that member's saved permission across private and group chats. Full access
requires confirmation. If someone changes the configuration during an edit,
review it before retrying. You can still switch the current conversation's
model. Internal member workspaces do not appear as projects.

Member permissions own every private and group seat. Restoration and chat
controls cannot override that choice with a session-only preset. Full access uses the standard
Desktop acknowledgement, including the existing Windows Shell description.
Directory changes require idle affected seats and fork at a verified completed
turn into the new canonical workspace, preserving history. Reopen the member
from Team after moving its directory; the old binding rejects new work. Normal
workspace trust checks still apply.

Members and groups support ordering, pinning and hiding. Hiding leaves work
running. Confirmed deletion refuses active work, approvals, unconsumed exchanges
and queued rounds, and offers a stop action for the affected target. Retired
identities and logs remain readable. Retired groups appear under **Archived
history** and cannot receive messages.

**Archive member** removes execution access while retaining the stable identity,
private session and copied preset. Check the affected groups before confirming.
Groups left with fewer than two members become read-only. Other groups that
lose their admin switch to everyone replying in order. The result lists the
changes and links to those conversations.
Use **Archived members → Restore member**, then **Review available groups**.
Choose a group, review the membership and save to rejoin. Restoring the member
leaves read-only history intact. Deleted members cannot use this restore path.

Group settings preview the opening order. A new group starts with a relay
limit of 20. Enter 0 to set it to three times the member count automatically.
Pinning or hiding the group preserves the rule.

The group composer shows who will reply first. Use the default order, select
individual members in order or choose **Everyone**. **Group default** clears
either override. In groups of more than five members, collapse the picker to
retain the chosen order and make room for messages. Group and private chats
follow the same keyboard preferences. By default, Enter sends and Shift +
Enter adds a line break. The keyboard skip link focuses the active composer.
**Continue round** appears when a
relay pauses. Select **Waiting for approval** to review a request in the
member's group session, then use **Back to group**. While you read another
conversation, approval alerts identify the group and member. The header lets
you open the sidebar or go back in compact windows.

Shared memory and member changes require an explicit choice. Tab, arrow keys
and number keys keep the focused option and pending choice in sync.
Declining leaves the proposed change unapplied. Allowing a request grants
permission once. On return, only the operator sees the decision reminder.

Group chat uses the standard transcript, ChatSource and sole viewport writer.
Mentions store IDs, including names with spaces, and explicitly flag departed
members. History has immutable cursors in both directions and at most three
resident 32-event pages. Appends preserve cursors; replacement returns
`stale_cursor`, retaining the current reading window until explicit reload.
Unread counts and read watermarks use the same validated prefix digest. Reader
intent defers live replacement.

Group drafts, mentions and submission identities persist in the Team namespace.
Draft CAS conflicts preserve input and require an explicit reload before
overwriting it. Quit joins admitted submissions and draft saves. A restart retry
uses the same saved submission identity. Read watermarks bind to the presented
snapshot; late acknowledgements cannot read a replacement log. Private unread
indicators reuse the existing canonical-session result sequence metric.

The browser gate uses the existing preview bridge and never fabricates member
model replies. It verifies UI/navigation separately from native-host, real-model
and installed-package acceptance.

## Memory and schedules

Team secrets are scoped to authorized commands. POSIX commands require a direct
`$DEEPZORA_SECRET_NAME` expansion; Windows PowerShell requires a direct
`$env:DEEPZORA_SECRET_NAME` AST reference. Unsupported/invalid or indirect
references receive no injected value. Authorized commands use isolated
processes; host terminals and persistent shells cannot carry secret values.

In **Settings → Team → Memory**, choose the team, a group or a member.
Member-private facts follow that member across seats. Shared memory tools
request a new human decision for each exact change. A conflicting edit keeps
your draft. Reload the saved version explicitly before trying again.

**Automatic memory review** starts off. It uses new human messages and existing
facts, preserves fixed guidance, and excludes agent replies and scheduled input.
Set a review model reference or leave it empty for the default chat model. An
unavailable model records a failure instead of choosing another connection.
Reviews use model quota. Turning review off waits for active cleanup to finish.

**Team schedules** target a member or group. Choose once, daily, weekly or an
interval of 10 minutes to 7 days. In **Schedules**, select a time zone and enter
the local date and time. Changing the zone keeps the displayed local time.
Enabled one-time schedules need a future start. If the clock skips that time or
repeats it, pick a different time. Daily and weekly schedules keep the saved
zone even when the device travels. Subsequent runs skip nonexistent local times.

Schedules run only while Desktop is open. Missed work over two minutes late is
skipped, and a busy target waits only within that window. **Run now** submits
scheduler input under existing approval rules; it does not approve sensitive
tools, grant permissions, or resume a stopped Goal. A manual run leaves the next
automatic run unchanged. The schedule card shows its enabled state, last
dispatch and next run. **Delivered to chat** confirms that the chat received
the input. The task may still need approval or a reply. Open **View run in chat**
to locate the latest delivery. If the message is unavailable, check the
timestamp or retry. Use **View schedules** on the message to return to the
schedule card. If dispatch was interrupted, check the chat before retrying.

If a schedule save conflicts with background work or another edit, **Review
latest saved version** shows current settings without replacing the draft.
**Keep my draft for the next save** explicitly prepares those draft settings
against the reviewed revisions. A separate Save still checks for further changes.

## Secrets, masking and usage

**Team secrets** accepts a value in a password field and returns only metadata.
Select members individually. Empty grants authorize nobody. A new member never
inherits access, and editing access alone does not read the value into the form.

- **System protected** uses a random data key per profile. The Go service
  encrypts each value using AES-256-GCM and binds it to its own slot ID. Only
  the wrapped key goes to disk. The private desktop host uses
  [Electron safeStorage](https://www.electronjs.org/docs/latest/api/safe-storage)
  with macOS Keychain, Windows DPAPI or a supported Linux Secret Service or
  KWallet backend. Linux fallback and unknown providers are rejected.
- **This session only** stores the value in service memory. Exiting or restarting
  the service expires the value. The next writer removes expired entries and
  grants. Names, grant metadata and request receipts can be present on disk.
  Never put a value into a name, instructions, description, chat or memory.
- **Protect existing secrets** migrates legacy active and retired values after
  confirmation. It verifies every copy before publishing one metadata change,
  then rechecks before removing originals. Interrupted cleanup retries while the
  writer is running. Until cleanup finishes, old plaintext may still be on disk.
  Keep an encrypted backup of the profile and the original system credentials.
- If storage is locked, unlock it and choose **Retry**. Protected values need
  their original system credentials. Copying the profile alone to another
  account or machine may leave it unreadable. Missing or invalid keys are not
  silently replaced. In environments without a supported host, new values
  require an explicit temporary choice. Unreadable masking sources block
  outbound requests until they can be verified again.

A failed save retains the draft. When grants change during editing, choose
**Review current grants**. This keeps your new value and purpose edits and
reloads member checkboxes from the saved grants. Check them before saving.
Replacing or deleting a secret revokes its
value for new commands. Previously saved values stay available for masking
across restarts while temporary values expire with the service.
**Clear masking** requires separate confirmation. This action cannot be
undone. History may show old values again. Cleanup removes only retired
credential files. If the secret list or roster changes during confirmation,
review the latest information and confirm the action again.

Values never enter the global environment or the ordinary credentials `.env`
backend. File tools refuse the dedicated host namespace even when the optional
sensitive-file denylist is off. Recursive searches overlapping that namespace
use the native confinement reader. POSIX/PowerShell AST parsing authorizes only
direct references and never executes the source to discover variable names.

The masking snapshot refreshes from current slot contents on every boundary,
including same-length replacements with unchanged timestamps. Active and
retired values cover provider messages, tool descriptions/schemas, extension
frames, progress, errors, logs, background artifacts and new session output.
Streams recognize cross-block values; JSON scalar projection preserves duplicate
keys and unchanged bytes. Typed host counters remain numbers.

Original protocol adapters may replay the opaque proofs required by their own
protocol. Generic recipients always receive masked copies. When persistence
masking changes proof-bound content, the message is marked invalid and replay
is rejected before HTTP. Start a new conversation instead of reusing that proof.
Tool, file-write and MCP entry points refuse literal `[secret:…]` placeholders.

Old immutable history is projected when first read, without rewriting the source
objects. A newly sensitive body receives a new content identity; old range grants
return `stale_secret_projection`. Historical bodies larger than 64 MiB fail
closed while masking is active. Applications under the same account may still read
originals and unmigrated credentials. On Windows, DPAPI does not isolate users
from other programs running as that user. Encoding or transforming a value can
defeat exact-value masking. Masking does not provide shell isolation.

**Member usage** opens on the last 30 days with totals above the filters.
Choose today, the last 7 days or a custom range. Details group actual calls
by member, group, canonical seat, model and
call source. Main calls, task children and automatic review share one recording
path; each billable event is counted once. Older records remain unattributed.
Currency buckets, estimates and missing-price reasons survive aggregation, and
the original global totals/index remain independent and rebuildable.

Manual native qualification uses **CI → Run workflow → team_acceptance**. It
builds installable artifacts, exercises the packaged shell/service and Team
flows, then repeats them after DMG copying or native DEB/NSIS installation, and
runs native browser Cookie isolation. It uploads artifacts without
publishing a release. A loopback provider fixture is explicitly recorded as
simulated; real-provider acceptance must be recorded separately.

The exact-value, JSON and stream mechanisms derive from Reasonix layer 7
`d5e43581e2ea6f4845e46fb29968cc1b2cb23b3a`; the retained upstream MIT license in
`internal/team/UPSTREAM_LICENSE` also covers those extracted mechanisms. See the
delivery ledger for all seven fixed sources and the current qualification state.
