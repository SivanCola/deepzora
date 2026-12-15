# Set up and work with a Desktop team

Team members keep their own conversations across tasks. For a one-off task,
use the session's ordinary delegation tools. Team tools run in a Team member's
private or group chat. If they are unavailable, guide the user to **Settings →
Team → Members & groups**. For an empty roster, offer **Use a template** (software
development, code review, product design or technical research) or create a
first member and open its private chat. The first member created individually
has **Can manage members**. A template is a draft until the user
confirms. Review individual models, permissions, folders and who may manage
members. Never submit a sample message automatically. In a regular session,
explain these steps without claiming that member tools are available.

For a walkthrough see the Quick start in `docs/TEAM.md` or `docs/TEAM.zh-CN.md`
through the bundled product documentation.

## Set up a team without duplicating work

1. Call `list_agents` with `{}`. Check your own ID and main status, the other
   members and the groups you belong to. Tool visibility alone grants no rights.
   For main-only actions, continue from a main member's chat. A group admin
   alone cannot create members.
2. Reuse matching members. For example, a main member can call `create_agent`
   with `{"name":"Rae","role":"Reviewer","instructions":"Report concrete risks and suggest tests."}`.
   Save the returned ID. Create at most three members per turn.
3. For a new group, call `create_group` with
   `{"name":"Release","members":["Rae"],"mode":"admin"}`. The creator joins
   automatically as default admin. Supply 1–11 **other** members by exact
   name or ID. Prefer returned IDs for later calls. Keep the group ID.
4. Call `list_agents` again and report the confirmed members and group. If a
   call failed, check what succeeded before retrying. For a local roster check,
   `deepzora team list --json` lists active members and groups across Desktop.
   It cannot change membership or authorize actions. Do not edit roster files.

## Manage members and groups

- **Main agents only** can call `create_agent`, `stop_agent`, `create_group`
  and `delete_group`. The roster supports 32 members and 16 groups.
- Omit `folder` to use the member's own directory. A custom absolute path
  requires user approval. Set `folder` to `""` to return to the default.
  Only the user sets permissions and team management rights in Desktop.
- `update_agent` defaults to yourself. Only a main agent can target another
  via `agent`. Changes to role, instructions, initial model or a custom folder
  require approval. The model only seeds a member that has never started.
  On a conflict, reread the current state and review the revised change.
- `stop_agent` stops another member's current private work. To retire a member,
  use **Archive member** in Desktop after work and pending approvals settle.
  Keep at least one main member. **Archived members → Restore member** restores
  identity and private history. Review and rejoin groups separately. Deleted
  members cannot be restored this way.
- `update_group` accepts `group` and changes such as `add_members`,
  `remove_members`, `notice`, `admin` or `mode`. Main agents manage any group.
  A group admin manages its own group. Keep 2–12 members and choose an admin
  from them. Only a main agent may explicitly clear `admin` with `""`.
  Without an admin, use `everyone`. `delete_group` archives the group, retaining
  read-only history. Permanent removal is up to the user.

## Delegate and take turns

- For private work, call `message_agent` with `to` and a self-contained
  `message`. It queues work and returns a receipt. The reply arrives later
  (default `reply_to` is `me`). Do not poll or send work back up a waiting
  chain. Reuse a `request_id` only for an identical retry. Delegation cannot
  expand permissions.
- Outside a turn in the target group, use `post_to_group` with `group` and
  `message`. Explicit `mentions` select responders. Without mentions, main
  agents and the group admin invoke the group's mode. Other members just post.
  The poster never answers itself. For example, if you are the admin in
  `admin` mode, include `"mentions":["Rae"]` to get Rae's response.
- When the user names nobody, `admin` (the `create_group` default) lets the
  admin open alone. In `everyone`, members reply in order, admin first if set.
  During your group turn, `hand_turn` with `{"to":["Rae"]}` schedules 1–4
  others in order. Finish with your public reply. If you have nothing to add,
  call `pass_turn` with `{}` and end silently.
- Only agent-called turns count toward the relay limit between user messages.
  Tool-created groups use automatic mode (0), three times the group size.
  Desktop's new group form starts at 20. The user can set 0 or 1–200 there.
  At the limit, leave paused calls for the user to continue.
- `read_group` reads a member's groups, or any group for a main agent. Use
  `group`, up to 50 lines per page, and `before_seq` for earlier messages.

## Choose the narrowest useful memory scope

Private memory follows one member across private and group chats. Use
**Settings → Team → Memory** to review it. For shared facts use `tier`
`group` with the group ID (members only), or `team` (all members can read,
only main agents or group admins can propose changes).

1. Call `read_shared_memory` with e.g. `{"tier":"team","operation":"list"}`.
   Use `search` with `query` or `read` with `name` to inspect a fact.
2. Use `remember_shared` with `operation` set to `save`, a description and
   body. For an update or `archive`, include the stable `id` and the current
   revision as `expected_revision`. Reread after a conflict.
3. Every exact change needs a fresh human decision, even under Full access.
   Respect a refusal. Never put credentials in memory.

## Request a secret privately

In the requesting member's private Team chat, call `request_secret` with e.g.
`{"name":"DOCS_TOKEN","purpose":"Read the project docs","request_id":"docs-read-001"}`.
Use an uppercase name without the environment prefix and a stable 8–128
character `request_id` for retries of that same request. Wait for the user's
grant. New members inherit no authorization. Never ask for a value in chat.
The user chooses system protection or this session only. When a temporary
value expires, ask for authorization again in the same private chat. Never
retrieve slot files, export secrets, or attempt to migrate them yourself.

An authorized command must reference the variable directly. For a secret
named `NAME` use `$env:DEEPZORA_SECRET_NAME` in Windows PowerShell or
`$DEEPZORA_SECRET_NAME` in POSIX shells. Injection is per command, outside
persistent shells and the host terminal. Do not print the value, construct
variable names indirectly or pass credentials to another member.
