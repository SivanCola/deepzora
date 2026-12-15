# Configuration paths

CLI and Desktop share a single Deepzora home. On macOS/Linux it is `~/.deepzora`; on Windows it is `%APPDATA%\deepzora`. `DEEPZORA_HOME` overrides it for portable installs and isolated development.

Configuration precedence is flags, project `deepzora.toml`, global `config.toml`, then defaults. Provider credentials live only in `<home>/.env`, referenced through `api_key_env`. Project `.env` can expand workspace MCP/plugin variables; it does not supply provider keys. There is no legacy credential import, keyring fallback, or automatic data migration.

`DEEPZORA_STATE_HOME` optionally changes the state root; it does not move global configuration or credentials. `DEEPZORA_CACHE_HOME` changes the cache root. With only `DEEPZORA_HOME` set, cache lives in `<home>/cache`. Otherwise cache uses the OS user-cache directory. Workspace writer and repair locks use a shared OS-user cache so isolated profiles cannot acquire conflicting ownership of the same workspace.

| Data | Current path |
| --- | --- |
| Global configuration | `<home>/config.toml` |
| Provider credentials | `<home>/.env` |
| Credential transactions | `<home>/transactions/model-credentials/` |
| Model settings receipts | `<home>/transactions/model-settings-receipts/` |
| Commands, skills, hooks | `<home>/commands/`, `<home>/skills/`, `<home>/settings.json` |
| Remote SSH host keys | `<home>/remote/known_hosts` |
| CLI session records | `<state>/sessions/`, `<state>/sessions-v4/` |
| Desktop session records | `<state>/desktop-sessions-v5/by-id/` |
| Desktop workspace registry | `<state>/desktop/workspace-state-v1.json` |
| Desktop session input and submission receipts | `<state>/desktop/session-ui-v1.sqlite` |
| Desktop team state and group logs | `<state>/team/` (`groups/<id>/log.jsonl`) |
| Archives and memory | `<state>/archive/`, `<state>/memory/`, `<state>/projects/` |
| Usage statistics | `<state>/stats/` |
| Disposable indexes | `<cache>/session-catalog/v6.sqlite`, `history-search/v1.sqlite`, `usage-catalog/v1.sqlite`, `task-catalog/v1.sqlite` |

Desktop records are addressed by SessionID. Workspace assignment belongs to the workspace registry; moving a session between workspaces does not move its transcript. Unsent input and staged images are separate from committed transcript data.

`session-ui-v1.sqlite` stores composer drafts and submission receipts. Accepted receipts retain only the identity fields needed for deduplication and recovery, with the draft body and frozen request cleared. Pending and unknown receipts keep the full request until reconciled. A one-time startup maintenance pass applies the same compaction to older accepted receipts without changing application revisions.

An active session runtime caches the digest of user-visible history and submission identities for its own lifetime and invalidates it on user-message edits, retractions, history replacement or accepted submissions. Assistant output, model settings and streaming updates do not invalidate the cache. Cold sessions recompute the digest.

Team group transcripts remain in `<state>/team/groups/<id>/log.jsonl`. The adjacent `log.index` is a rebuildable acceleration sidecar.

Credentials are written through the model-settings transaction owner and must not enter project files, logs, or release artifacts. Disposable indexes can be rebuilt; session records, workspace assignments, input, credentials, and transaction receipts are durable data.

Numeric suffixes describe the current schemas. The first-release baseline does not rename these directories or silently reinterpret older formats. Only the current formats are supported. See [current baseline](current-version-baseline.md) and [configuration schema](SPEC.md#5-configuration-toml).
