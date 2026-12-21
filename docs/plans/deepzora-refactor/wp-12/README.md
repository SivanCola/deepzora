# WP-12 迁移数据并演练失败恢复

状态：核心分阶段迁移/恢复引擎与失败演练脚本已完成，macOS 测试通过；真实 Electron 壳在迁移后 home 上的历史恢复与继续对话端到端已通过（11 项断言）；真实旧版发布数据目录、打包安装器升级接线与三平台演练尚未完成。

## 交付

- 新增 `internal/migration`（copy-only 迁移引擎）：
  - `Plan` 只读扫描旧数据根并生成确定性 manifest：记录相对路径、类别（config/credentials/sessions/memory/plugins/channels/team/scheduler/browser/archive/stats）、大小、权限、SHA-256、是否旧版兼容、是否凭据文件；同时识别模块使用情况（团队名单、消息渠道、心跳任务、浏览器分区、插件、待审批 inbox）；使用判定要求内容非空（团队 `agents`/`groups` 非空、渠道连接数组非空、`tasks` 非空、inbox `manifest.json` 的 `items` 非空或存在 approval/inbox 工件），空集合不触发模块使用。`classify` 识别旧版 v0.0.16 的 `sessions-v4/`、`projects/<id>/sessions-v4/`、`desktop-sessions-v5/by-id/`、`desktop/workspace-state-v1.json`、`desktop/session-ui-v1.sqlite` 为 sessions，`archive/` 与 `stats/` 各自归类；`.lock` 文件不进入清单。
  - 凭据文件不可读时返回 `ErrCredentialUnreadable` 并失败关闭，不生成目标或 manifest，不静默回退明文；凭据文件权限在复制后保留（如 `.env` 仍为 0600）。
  - 分阶段状态机：`prepared → old_stopped → verified → new_active → completed`；每步需要工作目录独占锁，且 `StopOld` 需要旧写者文件锁已释放（`ErrOldWriterActive`），确保任意时刻只有一个写入者/调度者；`StopOld` 在持旧写者锁时重新比对源与 manifest，源在准备后变化返回 `ErrSourceChanged`（`Run` 自动重新 `Prepare`），`Takeover` 原子改名前后再次获取旧写者锁，旧写者重启时返回 `ErrOldWriterActive` 且不修改目标。
  - `Prepare` 在 staging 目录复制并校验；`VerifyCopy` 重新校验大小与摘要；`Takeover` 先备份已有目标再原子 rename staging 到目标，重复执行可识别已移动目标；`Resume` 从最后确认阶段继续；重复 `Run` 幂等。
  - `Rollback` 要求处于 `new_active/completed`：先完整备份新版本数据到 `rollback/new-version`，再写出只包含旧版兼容文件的 `rollback/legacy-compatible`（排除 `rust-desktop/`、`.new-version-only/`、`module-center/`），原始旧数据根不被修改。
  - 支持测试用故障注入（Fault step，含 `copy:<path>`、`rollback-copy:<path>`、`rollback-legacy-copy:<path>` 复制步骤），用于断电/磁盘满等失败演练。
- 新增 CLI `cmd/deepzora-migrate`：`-source/-target/-work/-action plan|run|resume|rollback`，支持 `-fault-step` 演练注入。
- 新增 `scripts/verify-wp12-migration.py`：真实构建并执行 CLI 的 plan、after-rename 断电注入与 resume、凭据权限保留、新数据备份/旧版兼容副本回退、不可读凭据失败关闭。

## 验证结果（2026-12-18，macOS arm64）

- `go test ./internal/migration -count=1 -v` 13 项测试通过：plan/run 与原样复制、旧写者锁拒绝、不可读凭据失败关闭、rename 后中断恢复、takeover 前中断恢复、staging 复制期间磁盘满注入后清理并可重试完成、工作目录迁移锁被占用时拒绝并发写且无目标/manifest 副作用、回退备份复制与旧版兼容副本复制期间磁盘满注入后目标不变且重试完成、篡改 staging 被 VerifyCopy 拒绝且不推进阶段/不创建目标、回退保存新数据与兼容副本。
- 新增 `TestRunResumesAfterFaultAtEveryStateStep`（`internal/migration/migration_interruption_test.go`，2026-12-19）：对 `prepared`、`old_stopped`、`verified`、`before-takeover`、`after-rename`、`before-state`、`completed` 7 个状态步骤逐一注入一次性故障，首次 `Run` 返回对应注入错误；重试 `Run` 恢复到 `completed`，目标文件内容一致、`.env` 保持 0600、无残留 staging，再次 `Run` 幂等。
- 新增 `TestRollbackRetriesAfterFaultAtEveryRollbackStep`：对 `before-rollback-copy`、`after-rollback-copy` 2 个回退步骤逐一注入一次性故障，失败后 manifest 仍为 `completed` 且无 `Rollback` 记录；重试回退到 `rolled_back`，目标不变、新旧回退产物存在，再次回退幂等。
- `python3 scripts/verify-wp12-migration.py` 10 项检查全部通过（证据见 `evidence/migration/`）：
  - plan 不写工作目录且识别团队/渠道/定时任务/浏览器/插件/待审批；
  - CLI `-fault-step copy:.env` 模拟 staging 磁盘满：非零退出、不创建目标/manifest/残留 staging、源凭据不变，随后重试可完成；
  - CLI `-fault-step rollback-copy:rust-desktop/new-state.json` 模拟回退备份磁盘满：非零退出、目标新数据不变、manifest 不标记 rolled_back，随后重试回退可完成；
  - after-rename 注入故障后 resume 到 completed；
  - `.env` 权限 0600 与内容保留；`team/secrets.enc`（0600 密文字节）、`bot-channels/connections.json`（0600）与 `heartbeat-tasks.json`（0644）逐字节一致且权限保留；
  - rollback 保存 `rust-desktop/new-state.json` 但旧版兼容副本不含它，同时保留兼容新数据与凭据；
  - 不可读 `.env` 的迁移非零退出且目标/工作目录无残留。
- `go build ./...` 通过。

## 真实 Electron 迁移后 home 端到端（2026-12-20）

- 新增 `scripts/refactor-baseline-electron-migration.mjs`：先用真实 Electron 壳在旧 home 创建项目会话并完成 2 轮本地 SSE 对话，随后向旧 home 写入合成的模块状态文件（有效空团队 `team/roster.json`、`team/secrets.enc` 0600、`bot-channels/connections.json` 0600、`heartbeat-tasks.json` 0644、`browser/profile/Default/Cookies`、旧插件目录、`.env` 0600），记录源文件哈希与权限。
- 现场构建并执行 `deepzora-migrate -action run` 复制到新 home（3 个阶段输出，`stage=completed`）；校验 `manifest.json`、`.env` 0600 与所有模块文件逐字节/权限保留、旧 home 源文件未被修改。
- 用同一 Electron 壳以 `DEEPZORA_HOME=newHome` 启动（缓存与 Electron user-data 使用新临时目录），验证迁移后的会话标签自动恢复、旧两轮历史在真实渲染器中可见、可继续发送新回合并收到回复；总计 3 次模型请求，无 pageerror，壳关闭后 Go 服务子进程退出。
- 同一脚本支持 `--packaged-app`，旧 home 与新 home 两端均使用候选 `Deepzora.app` 重跑完整迁移流程：11/11 断言通过，前后 `shell.packaged=true`，证据 `evidence/electron-migration/packaged-app/`（2026-12-20 在重建候选 `70177a3dc` 上重跑仍 11/11）。
- 证据：`evidence/electron-migration/`（`result.json`、`migration-stdout.json`、`manifest.json`、`model-requests.json`、`old-session.png`、`migrated-history.png`、`migrated-new-turn.png`、`browser-errors.json`、`console.txt` 与 `packaged-app/`）。
- **限定说明**：旧 home 由当前版本 Electron 壳生成并叠加合成模块状态文件，不是真实 0.0.16/发布版数据目录；未接入桌面启动时自动检测/无感升级编排，未验证真实断电、真实 Chromium 分区数据、加密团队密钥跨平台解密或 Linux/Windows，仍仅 macOS arm64。

## 真实 v0.0.16 CLI 旧数据目录迁移（2026-12-20）

- 新增 `scripts/verify-wp12-legacy-v0016.py`：默认从 tag `desktop-v0.0.16`（commit `6255cb938201a430a8de36fe23229ab8b444f220`）创建临时 git worktree 并构建旧版 `cmd/deepzora`，也可用 `--legacy-cli` 指定已构建的旧二进制；现场构建当前 `deepzora-migrate` 与 `deepzora` CLI。
- 旧版 CLI 在本地 SSE 夹具 provider 上完成两轮对话，真实生成旧布局 `projects/@<hash>/sessions-v4/<id>/manifest.json`、`events.frames`、缓存与 `stats/2026-12-20.jsonl`（无顶层 `sessions/`）；旧版 `session list --json --project-root` 列出 1 个 2 轮回话。
- 另写入合成的旧布局标记与模块状态文件（`desktop/`、`desktop-sessions-v5/by-id/`、`archive/`、`team/roster.json`（含 1 个合成成员）与 `team/secrets.enc`、`bot-channels/connections.json`（1 条合成连接）、`heartbeat-tasks.json`（1 条合成任务）、`browser/profile/Default/Cookies`）；这些不是旧版 Electron 实机产物。
- `deepzora-migrate -action plan` 只读且不创建工作目录：真实 `sessions-v4` 会话、桌面状态标记与 `desktop-sessions-v5` 归为 sessions，`stats/` 归为 stats，`archive/` 归为 archive；使用识别为 teamRoster/botChannels/heartbeatTasks/browserProfile，真实空闲会话的 inbox 仅含锁文件故 pendingApprovals 为 false。
- `-action run` 到达 `completed`：迁移 23 个文件，逐文件字节与权限与源一致；跳过 5 个锁文件（含旧会话 `writer.lock`、`ownership.lock`、`inbox/transaction.lock`、`stats/.append.lock` 与 `machine-id.key.lock`）。源数据文件未变，仅在源根新增隐藏写者锁 `.migration-legacy-writer.lock`（不进入清单与目标）。
- 迁移后当前 CLI `session list --json --project-root` 列出与旧版相同的会话公开 ID、2 轮、idle 状态。
- `-action rollback` 后 `rollback/new-version` 保留新版本独有状态，`rollback/legacy-compatible` 包含真实旧会话 `projects/.../sessions-v4/` 与 `stats/` 且不含新版本独有目录。
- `go test ./internal/migration -count=1` 通过（含新增 `TestPlanClassifiesLegacyV4AndDesktopSessionLayouts`、`TestEmptyLegacyUsageCollectionsDoNotMarkModulesUsed`、`TestStopOldRefusesSourceChangedAfterPrepare`、`TestTakeoverRefusesRestartedLegacyWriter`）。`verify-wp12-legacy-v0016.py` 11 项断言全部通过，证据 `evidence/legacy-v0016/`（`result.json`、`verify.log`、`legacy-cli.log`）。
- **限定说明**：真实会话、stats、config/.env 由 v0.0.16 CLI 生成；桌面状态与模块状态文件为合成标记；未启动旧版 Electron GUI，未验证桌面启动时无感升级编排、真实断电与跨平台。旧版 v0.0.16 进程本身未实现 `.migration-legacy-writer.lock` 协议；当前旧写者锁拒绝/接管前复检由迁移器与测试驱动，真实旧版停写与桌面启动编排仍待接入。

## 真实 v0.0.16 桌面服务数据迁移与 Electron 恢复（2026-12-20）

- 新增 `scripts/verify-wp12-legacy-desktop-v0016.mjs`：从 tag `desktop-v0.0.16`（提交 `6255cb938201a430a8de36fe23229ab8b444f220`）创建临时 worktree 并构建真实旧版 `desktop/cmd/desktop`，运行 `-emit-contract` 导出旧契约（protocolVersion 11，digest `sha256:8c616b16…`），以该摘要通过旧版 `--host-rpc` 的 `desktop/hello`。
- 用真实旧版桌面服务驱动流程：`desktop/start`、`desktop/domReady`、`SetDesktopLanguage`、`BeginManualSessionCreation`（project scope，临时 workspace）→ 轮询 `GetManualSessionCreation` 到 `phase=ready` → `ListTabs`/`SetActiveTab` → 两次 `SubmitToTabWithID`（经本地 SSE 夹具 provider 得到两轮回复，`ReadSessionHistory` 中可见两轮 prompt/reply）→ `desktop/shutdown` 完成并退出 0。
- 旧服务真实写入旧版布局：`desktop-sessions-v5/by-id/<session>/events.frames` 与 `manifest.json`、`desktop/session-ui-v1.sqlite`、`desktop/workspace-state-v1.json`、`desktop-tabs.json`、`.env`、`config.toml`（无任何合成模块状态文件）。
- 当前迁移器分类识别上述路径（并新增 `desktop-tabs.json` 归类为 sessions，回归测试同步）；`-action plan` 不创建工作目录，真实旧 home 的六个可选模块使用标记全部为 false（旧服务产生的 9 个锁文件被跳过，不误触发模块使用）。
- `-action run` 到达 `completed`：复制 18 个文件逐字节/权限与源一致，跳过 9 个锁文件；源数据文件未变，源根仅新增隐藏写者锁 `.migration-legacy-writer.lock`。
- 在旧版桌面服务保持运行（两轮会话完成后、shutdown 前）时直接执行 `deepzora-migrate -action run`：迁移器返回非零并输出 `legacy writer is still active: legacy lock held: …ownership.lock, …writer.lock, …team.lock`，未创建目标目录；随后 shutdown 旧服务并重新运行迁移正常到达 `completed`（证据 `running-legacy-guard.json`）。
- 当前 Electron 壳在迁移后的新 home 上启动：自动恢复旧版桌面会话 tab（`sessionId=desktop-manual-…`），两轮旧历史 `LEGACY_DESKTOP_REPLY_1`/`_2` 在真实渲染器可见；继续提交 `MIGRATED_AFTER prompt` 得到回复 `LEGACY_DESKTOP_AFTER_REPLY`，总计 3 次模型请求、无 pageerror、壳关闭后 Go 子进程退出。18 项断言全部通过。
- 证据：`evidence/legacy-desktop-v0016/`（`result.json`、`legacy-plan.json`、`manifest.json`、`migration-stdout.json`、`old-home-files.json`、`model-requests.json`、`migrated-history.png`、`migrated-new-turn.png` 等）。
- 同一脚本支持 `--packaged-app`；2026-12-20 在重建本地未签名候选（提交 `70177a3dc`、567 commands、合同摘要 `sha256:fafeb862…`）上重跑，18/18 断言通过，证据 `evidence/legacy-desktop-v0016/packaged-app/`。
- **限定说明**：旧 home 由真实 v0.0.16 桌面服务通过 host RPC 生成（未启动旧版 Electron 渲染窗口）；恢复端是当前 Electron 壳而非 Rust 候选；真实旧版 Electron GUI 点击路径、桌面启动无感升级编排、旧写者真实参与锁协议与三平台仍未验证。

## 真实 v0.0.16 Electron GUI 迁移与恢复（2026-12-20）

- 新增 `scripts/verify-wp12-legacy-electron-gui-v0016.mjs`：从 tag `desktop-v0.0.16` 创建临时 worktree，离线安装旧依赖并构建真实旧版 Electron 壳（`desktop/electron/dist/main.cjs`）、旧版前端与服务二进制；旧壳契约导出 digest `sha256:8c616b16…`、563 个命令、protocolVersion 11。
- 用 Playwright 启动真实旧版 Electron GUI（旧壳源码 + 旧前端 + 旧桌面服务，当前 Electron 45.6.2 二进制运行同一版本旧壳），在真实渲染器中通过 `window.deepzoraDesktop.invoke` 与 composer 完成：`SetDesktopLanguage`、`BeginManualSessionCreation`（project scope）、轮询就绪、`SetActiveTab`、两轮 GUI 发送（本地 SSE 夹具回复 `LEGACY_GUI_REPLY_1`/`_2`）与可见历史；截图 `old-session.png`；关闭旧壳后其服务子进程全部退出。
- 旧 GUI 真实生成 124 个旧 home 文件：`desktop-sessions-v5/by-id/<session>/`、`desktop/session-ui-v1.sqlite`、`desktop/workspace-state-v1.json`、`desktop-tabs.json`、`.env`、`config.toml` 及旧会话内容索引/缓存；无任何合成模块状态文件。
- 当前迁移器 `-action plan` 识别 GUI 旧布局路径（含 `desktop-tabs.json` 为 sessions），六个可选模块使用标记全部 false；`-action run` 复制 107 个文件，逐字节/权限一致，跳过 17 个锁文件（会话/内容索引/查询缓存/统计/团队锁等）；源数据未变，仅新增隐藏写者锁。
- 当前 Electron 壳（566 个命令、契约摘要不同）在迁移后的新 home 启动，恢复旧 GUI 会话 tab 并显示两轮旧历史；提交 `MIGRATED_AFTER prompt` 得到 `LEGACY_GUI_AFTER_REPLY`，总计 3 次模型请求、旧/当前渲染器均无 pageerror、当前服务子进程随壳退出。16 项断言全部通过。
- 同一脚本支持 `--packaged-app`，对本地未签名候选 `Deepzora.app` 重跑完整流程（旧 GUI 创建真实旧 home → 迁移 107 文件/跳 17 锁 → 打包候选壳恢复旧会话两轮历史并继续新回合）：16/16 断言通过、`packaged=true`；2026-12-20 在重建候选（提交 `70177a3dc`、567 commands、合同摘要 `sha256:fafeb862…`）上重跑仍为 16/16，证据 `evidence/legacy-electron-gui-v0016/packaged-app/`。
- 证据：`evidence/legacy-electron-gui-v0016/`（`result.json`、`legacy-plan.json`、`manifest.json`、`old-home-files.json`、`model-requests.json`、`old-session.png`、`migrated-history.png`、`migrated-new-turn.png` 与 `packaged-app/` 等）。
- **限定说明**：旧版由 tag 源码构建并以当前 Electron 45.6.2 二进制运行旧壳源码（不是旧版签名安装包）；恢复端是当前 Electron 源壳而非最终 Rust 候选；未验证旧版打包安装器、桌面启动无感升级编排、旧写者真实参与迁移锁协议与三平台。

## 旧运行时锁文件参与 StopOld/Takeover 门禁（2026-12-20）

- `Migrator.ensureNoLegacyRuntimeLocks` 扫描旧数据根下所有运行时 `*.lock` 文件（排除专门的 `.migration-legacy-writer.lock`），逐个用 `filelock.TryAcquire` 非阻塞探测：被其他进程持有时返回 `ErrOldWriterActive`，探测异常也保守失败关闭并释放已完成探测的锁。
- `StopOld` 与 `Takeover` 在持有旧写者锁后、源变更比对/接管前都会调用该检查；旧版客户端不认识迁移专用锁时，其真实会话 `writer.lock`、工作区状态锁、统计/团队锁等既有 advisory lock 同样阻止双写接管。
- 新增 `TestStopOldRefusesHeldLegacyRuntimeLock`（会话 `writer.lock` 被持有则 StopOld 拒绝，释放后成功）与 `TestTakeoverRefusesHeldLegacyRuntimeLock`（`desktop/workspace-state-v1.json.lock` 在 Verify 后被持有则 Takeover 拒绝且不创建目标，释放后完成）。
- 验证：`go test ./internal/migration -count=1`（全部通过）与 `python3 scripts/verify-wp12-migration.py` 全部断言通过。
- 真实 v0.0.16 桌面服务运行期间已现场验证：服务实际持有会话所有权/写者/团队锁文件，迁移器在 shutdown 前运行被拒绝且不创建目标（`legacy-desktop-v0016/running-legacy-guard.json`）。仍待：桌面启动无感升级编排与真实断电/磁盘满。

## 迁移完成后自动安装已使用官方模块（2026-12-20）

- 新增 `internal/migration/official_modules.go`：`OfficialModuleIDsForUsage` 将迁移识别的模块使用标记映射为 `official/browser`、`official/team`、`official/scheduler`、`official/bots`；`InstallUsedOfficialModules` 通过 plugincenter 为已完成的迁移目标安装缺失模块并自动解析依赖（`bots` 依赖 `team`），跳过任何已安装 ID（包括被手动停用的模块，重复升级不会复活停用状态），返回最终 lock entries。
- 新增 `internal/migration/official_modules_test.go`：覆盖安装实际使用模块及依赖、不安装未使用模块、重复执行保留手动停用状态、缺失制品报错；补充 `TestInstallUsedOfficialModulesResumesAfterPartialFailure`（缺少 bots bundle 时先完成 browser 安装并报错，恢复制品后重试补齐 bots/team 且不重复/改版本）与 `TestInstallUsedOfficialModulesRespectsLegacyConfigNarrowing`（旧配置 `[modules] browser=false, bots=false` 在自动安装后仍由 `modules.ResolveAt` 保持停用，team 保持启用）。
- `cmd/deepzora-migrate` 新增 `-official-repo`、`-official-public-keys`（通过 `plugincenter.TrustedPublicKeys` 合并构建期 `BuiltinPublicKey`、`DEEPZORA_PLUGIN_PUBLIC_KEYS` 与显式值，支持公钥文本或文件路径）、`-official-result`（0600 输出最终 lock entries JSON）与 `-official-engine-version`（默认取构建注入版本）；仅在 `action=run|resume` 且 manifest `stage=completed` 且提供 `-official-repo` 时执行，失败非零退出。
- 新增 `scripts/verify-wp12-official-modules.py`：现场构建 `deepzora-migrate`、`deepzora` 与 `build-official-modules` 临时签名仓库，对含 browser/team/bots/scheduler 使用标记的旧数据执行迁移，验证自动安装 `official/{bots,browser,scheduler,team}` 且不安装未使用的 `coding`、`plugin-packages.json` 来源与资源落盘、`-official-result` 0600、手动停用 browser 后重复迁移保持停用、缺失公钥失败关闭；8 项断言通过，证据 `evidence/official-modules/`。
- 回归：`go test ./internal/migration ./cmd/deepzora-migrate -count=1` 与 `python3 scripts/verify-wp12-migration.py` 全部通过。
- **限定说明**：模块仓库使用临时测试密钥签名，未接入正式生产签名公钥/发布索引；桌面启动时无感升级编排、真实断网下载/升级回滚与三平台仍未验证。

## 真实旧 GUI 数据上的自动模块补齐端到端（2026-12-20）

- 扩展 `scripts/verify-wp12-legacy-electron-gui-v0016.mjs` 支持 `--official-modules`：在真实 v0.0.16 Electron GUI 生成的两轮会话旧 home 上加入合成的非空 `team/roster.json`、`bot-channels/connections.json`(0600)、`heartbeat-tasks.json`、`browser/profile/Default/Cookies` 使用标记，计划阶段识别四项可选模块；现场构建 `build-official-modules` 临时签名仓库并带 `-official-repo/-official-public-keys/-official-engine-version 0.1.0/-official-result` 执行迁移。
- 迁移 `stage=completed` 并自动安装 `official/{bots,browser,scheduler,team}`（不安装未使用的 `coding`）：`plugin-center.lock.json`/`plugin-packages.json` 来源为 `plugincenter:official/<name>`、资源落盘、`-official-result` 正确；当前 Electron 启动后恢复旧会话历史并继续新回合，同时真实 `Modules` 命令返回 coding builtin 启用与四个官方模块 installed/enabled、来源 `plugincenter:official/<name>`。
- 结果：18/18 断言通过，证据 `evidence/legacy-electron-gui-v0016-official-modules/`（`result.json`、`legacy-plan.json`、`manifest.json`、`modules.json`、`migration-stdout.json`、`migration-stderr.txt` 为空、前后截图等）。
- 同一脚本支持 `--packaged-app`：在本地未签名候选 `Deepzora.app` 上重跑 `--official-modules` 完整流程：2026-12-20 在重建候选（提交 `70177a3dc`、567 commands、合同摘要 `sha256:fafeb862…`）上再次 18/18 断言通过，`packaged=true`，证据 `evidence/legacy-electron-gui-v0016-official-modules/packaged-app/`。
- **限定说明**：模块使用标记为合成文件（叠加在真实旧 GUI 旧 home 上）；本场景由迁移 CLI 显式编排，不是桌面启动自动检测；未运行打包候选版本或三平台。

## 升级启动编排入口（2026-12-20）

- 新增 `internal/migration/upgrade.go`：`LegacyDataPresent` 判断旧根是否含非锁普通文件；`Upgrade(ctx, UpgradeOptions)` 提供幂等启动编排决策（`skipped`/`migrated`/`resumed`/`completed`/`rolled_back`），无 manifest 且无旧数据时跳过且不创建目标/工作目录，无 manifest 但目标已存在非空数据时返回 `ErrTargetNotEmpty` 拒绝覆盖无主目标；已有 manifest 时续跑，完成后按 usage 自动安装官方模块。
- 成功编排写入 `WorkDir/upgrade-receipt.json`（0600，原子写入）：包含 outcome、stage、源/目标根、记录时间与已安装模块 ID/版本/启用状态；中断时不会写成功回执。
- 新增 `internal/migration/upgrade_test.go`：覆盖空旧数据跳过、拒绝无主非空目标、`after-rename` 注入中断后 `resumed` 完成并安装 4 个官方模块、重复执行 `completed` 不重复安装且回执 0600。
- `deepzora-migrate` 新增 `-action upgrade`，共用 `-official-repo/-official-public-keys/-official-engine-version/-official-result`，输出 `UpgradeResult` JSON；`scripts/verify-wp12-official-modules.py` 增加首次 `migrated`、重复 `completed` 与空源 `skipped` 三项检查，现 **11/11** 通过。
- **限定说明**：该编排入口已在库与 CLI 层验证；桌面壳启动前自动调用/安装器接线仍待完成。

## 桌面启动前自动升级接线（2026-12-20）

- 新增 `internal/migration/startup.go`：`StartupUpgrade(ctx, StartupOptions)` 在壳/服务读取数据前解析旧数据根（显式 `DEEPZORA_LEGACY_HOME`，或在未设置隔离 `DEEPZORA_HOME` 时自动探测平台旧默认目录），与目标相同或无旧数据时跳过且不创建目标/工作目录；通过 `DEEPZORA_OFFICIAL_MODULE_REPO` 与 `DEEPZORA_PLUGIN_PUBLIC_KEYS`（含内置公钥）打开签名模块仓库，`DEEPZORA_OFFICIAL_ENGINE_VERSION` 覆盖模块兼容引擎版本；无仓库时迁移照常完成并报告 `pendingModules`。仓库非法或旧写者锁未释放时失败关闭。
- `Upgrade` 对 `rolled_back` 终止态改为幂等返回（不再尝试重新接管），继续记录 0600 回执。
- 新增 `desktop/legacy_upgrade_startup.go` 并接入 `RunDesktop()`：在 `--host-rpc` 服务或 Electron 壳启动前调用，诊断只写 stderr（保持 `--host-rpc` stdout 协议帧纯净）；失败时打印错误并以非零退出，保持旧数据且不启动不完整服务。
- 新增 `scripts/verify-wp12-desktop-startup-upgrade.py`：真实构建 `deepzora-desktop` 与临时测试签名官方模块仓库（5 个模块），启动真实 `--host-rpc` 进程并验证 13/13 断言：hello 前已完成迁移（manifest completed、receipt migrated 0600、4 个使用中模块及依赖安装且未装 coding）、`.env` 0600 权限/内容保留、旧源未改；第二次启动保持 `completed` 且保留新写入 `rust-desktop/new-state.json`；旧写者锁持有期间启动非零退出、无 stdout 帧、不创建目标，释放后重试完成；未配置仓库时迁移完成并 stderr 警告 pending 模块。证据：`evidence/desktop-startup-upgrade/`。
- `go test ./internal/migration -count=1` 通过；`go test ./desktop -run TestRunLegacyUpgradeBeforeShell -count=1` 通过；回归 `scripts/verify-wp11-live-host-rpc.py` 通过。
- **限定说明**：正式安装包/更新器的无感升级接线、生产签名仓库与公网索引、Windows/Linux 运行与真实断电仍待验证；当前旧版与新版默认 home 相同，真实升级场景需由安装器/外壳提供独立目标 home 并设置 `DEEPZORA_LEGACY_HOME`（或未来默认 home 变化后走自动探测）。

## 真实 v0.0.16 旧写者锁与桌面启动前自动升级端到端（2026-12-20）

- 新增 `scripts/verify-wp12-desktop-startup-v0016.mjs`：从 tag `desktop-v0.0.16` 构建真实旧桌面服务并通过 `--host-rpc` 完成两轮会话；在旧服务仍持真实 `ownership.lock`/`writer.lock`/`team.lock` 时，以 `DEEPZORA_LEGACY_HOME=oldHome`、`DEEPZORA_HOME=newHome`（同时 `DEEPZORA_STATE_HOME=newHome`）启动当前 `deepzora-desktop --host-rpc`，断言启动前升级非零退出、stdout 无协议帧、stderr 含 `legacy writer is still active` 与 `legacy data upgrade failed`、目标 home 未创建。
- 修复启动顺序：`runLegacyUpgradeBeforeShell` 移到 `capturePreviousFatalCrash`/`installFatalCrashOutput` 之前；否则崩溃捕获会先在目标 home 创建 `crash-fatal/<pid>.log`，触发无主非空目标拒绝（`ErrTargetNotEmpty`）并阻断首次自动升级。新增源码顺序回归测试 `TestLegacyUpgradeRunsBeforeCrashCaptureWritesHome`。
- 旧服务 shutdown 后加入合成模块使用标记（team roster、bot 渠道、心跳任务、浏览器 profile），再启动当前桌面：hello 前完成 `resumed` 升级（首次失败尝试已生成 prepared manifest，重试检测源变化后重新准备并完成），0600 回执记录安装 bots/browser/scheduler/team 四个官方模块（临时签名仓库）；复制 31 个旧版文件并保留 `.env`/渠道 0600 权限；当前宿主 `ListSessions`/`ListTabs` 恢复旧会话，`ReadSessionHistory` 读回两轮 `LEGACY_DESKTOP_REPLY_1`/`_2`；旧源文件保持不变。
- 第二次启动保持 `completed`，保留新写入 `rust-desktop/new-state.json`，模块锁不重复。**15/15** 断言通过；证据：`evidence/desktop-startup-v0016/`。
- **限定说明**：模块使用标记为合成文件（叠加在真实旧桌面服务生成的旧 home 上）；旧 home 由真实 v0.0.16 桌面服务（host RPC，非旧 Electron GUI）生成；模块仓库使用临时测试签名密钥；未验证打包安装器/更新器接线、Windows/Linux、真实断电与真实磁盘满。

## 真实 APFS 磁盘满与 SIGKILL 中断演练（2026-12-20）

- 新增 `scripts/verify-wp12-real-faults.py` 并验证 **14/14** 断言：现场构建 `deepzora-migrate`；在 macOS 32 MiB APFS 磁盘镜像上填充卷至仅剩约 1–2.4 MiB 可用空间（`hdiutil` 挂载/卸载）。
  - staging 复制期间真实 ENOSPC：退出非零且 stderr 含 `no space left on device`；未创建目标、无残留 staging/manifest，源文件与权限不变；删除填充文件后重试到达 `completed`，目标一致且 `.env` 0600。
  - 回退备份期间真实 ENOSPC：退出非零且 stderr 含 `no space left on device`；manifest 保持 `completed` 且无 rollback 记录，目标（含 `rust-desktop/new-state.bin`）不变；删除填充文件后重试到达 `rolled_back`，`rollback/new-version` 保存新版本数据、`rollback/legacy-compatible` 不含新版专有目录。
  - staging 复制期间真实 `SIGKILL`：观察到 staging 后杀进程（返回码 -9），目标未创建、源不变、残留部分 staging；重试清理 staging 并完成，目标与源一致。
  - 回退备份复制期间真实 `SIGKILL`：返回码 -9，manifest 保持 `completed` 且无 rollback 记录，目标不变；重试到达 `rolled_back` 并生成新版本备份与旧版兼容副本。
- 证据：`evidence/real-faults/`（`result.json`、`verify.log` 与各场景 stderr）。
- **限定说明**：APFS 磁盘满与 SIGKILL 不等同于主机真实断电/重启或硬件掉电；未验证权限异常、旧版/新版真实并发交接与 Windows/Linux。

## 真实权限异常演练（2026-12-20）

- 扩展 `scripts/verify-wp12-real-faults.py`，新增真实权限异常场景（脚本共 **18/18** 断言通过）：
  - 源文件不可读：`chmod 000 projects/payload-000.bin` 后运行迁移，退出 1 且 stderr 含 `permission denied`，目标未创建、manifest 未完成、其他源文件不变；恢复原权限后重试到达 `completed`，目标与源一致且 `.env` 0600。
  - 目标父目录不可写：`chmod 0555` 父目录后运行迁移，暂存完成后在 rename 处失败（退出 1，`permission denied`），目标未创建、manifest 保持 `verified`、源不变；恢复 0755 后重试到达 `completed` 且目标一致、`.env` 0600。
- 证据：`evidence/real-faults/result.json`（18 项检查）、`verify.log`、`source-permission-stderr.txt`、`target-permission-stderr.txt` 及既有 ENOSPC/SIGKILL 场景。
- **限定说明**：权限场景以非 root 当前用户执行；未验证 ACL/SIP/只读卷、主机真实断电重启与 Windows/Linux 权限语义。

## 真实 Chromium 分区迁移（2026-12-20）

- 新增 `scripts/verify-wp12-chromium-profile.py`：使用本机真实 Google Chrome（headless 持久化上下文，临时本地 HTTP 源）在旧 home 的 `browser/profile` 生成真实 Chromium 用户数据（155 个文件，含 `Default/Cookies`、`Default/Local Storage`、`Default/IndexedDB`），并写入合成 cookie `deepzora_profile=chromium-cookie-v1`、localStorage `deepzora.profile.marker=chromium-local-storage-v1` 与 IndexedDB 记录。
- 用真实 `deepzora-migrate` 与现场生成的临时签名官方模块仓库迁移：`stage=completed`、usage 仅识别 `browserProfile=true`、只安装 `official/browser`；`plugin-center.lock.json` 仅含 `official/browser`，`plugin-packages.json` 记录 `browser` 来源 `plugincenter:official/browser`、enabled、`authorizedTier=basic`。
- 155 个 profile 文件在目标 `browser/profile` 与源逐文件 SHA-256/权限/大小完全一致，源文件保持不变；迁移后再次用 Chrome 打开目标 profile，成功读回上述 cookie、localStorage 与 IndexedDB 三个标记。
- **7/7** 断言通过；证据：`evidence/chromium-profile/`（`result.json`、`profile-files.json`、`chrome-profile-create.log`、`chrome-profile-verify.log`、`migration-stdout.json`、`official-modules.txt` 等）。
- **限定说明**：测试 cookie/localStorage/IndexedDB 为临时合成数据，Chrome 运行于 headless；未验证跨平台密钥/加密 cookie 解密与三平台浏览器模块实际接管 profile。

## 2026-12-21 迁移与官方模块编排复跑

- 在 `994e842ee` 重跑 `verify-wp12-migration.py` 与 `verify-wp12-official-modules.py`：只读使用计划、磁盘满清理恢复、重命名后中断续跑、0600 凭据与受保护文件逐字节保留、回退磁盘满重试/旧版兼容副本、不可读凭据失败关闭，以及迁移后官方模块补齐/幂等/手动停用不复活/缺失公钥失败关闭全部通过；证据 `evidence/migration/` 与 `evidence/official-modules/` 已刷新。
- 2026-12-21 在 `48ad7bf9c` 上复跑：`verify-wp12-migration.py` **10/10**、`verify-wp12-official-modules.py` **11/11** 全部通过，`evidence/migration/` 与 `evidence/official-modules/` 已刷新（含提交指纹）。
- 2026-12-21 继续在 `9868fb4aa` 上刷新：`verify-wp12-desktop-startup-upgrade.py` **13/13** 通过（真实 `--host-rpc` 启动前 `Upgrade`、自动安装使用中官方模块、重复启动保留新数据、旧写者持锁失败关闭与释放后重试、无仓库迁移警告 pending），`verify-wp12-chromium-profile.py` **7/7** 通过（真实 Chrome cookie/localStorage/IndexedDB profile 逐文件迁移、自动安装 official/browser、Chrome 重开读回三标记）；证据 `evidence/desktop-startup-upgrade/` 与 `evidence/chromium-profile/` 已刷新。
- 新增 `internal/migration/startup_test.go` `TestStartupUpgradeModuleBundleFailureFailsClosedAndRetries`：旧 home 迁移到达 completed 后官方模块 bundle 缺失使 `StartupUpgrade` 失败关闭（返回 nil/error），不写成功回执、目标配置保留；恢复 bundle 后重试完成 4 模块安装并写 0600 回执，新版本目标数据保持。验证：目标测试与 `go test ./internal/migration -count=1`（8.113s）通过；提交 `dbb006ae3`。
- 新增 `internal/migration/upgrade_test.go` `TestUpgradeModuleInstallFailureWithholdsReceiptAndRetryCompletes`：迁移到达 `completed` 后官方模块 bundle 缺失使 `Upgrade` 失败；断言 `manifest.json` 仍为 completed、不写 `upgrade-receipt.json`、目标配置保留；恢复 bundle 后重试（outcome `completed`）完成 4 模块安装并写 0600 回执，且不覆盖目标中新版本数据。验证：目标测试与 `go test ./internal/migration -count=1`（6.676s）通过；提交 `8ecd6074f`。
- 2026-12-21 在 `be7b7070a` 上重跑 `verify-wp12-legacy-v0016.py`：**11/11** 通过（从 `desktop-v0.0.16` tag 构建旧 CLI 生成真实两轮旧布局数据→当前迁移器完成 23 项复制并跳过锁文件→当前 CLI 列出同一会话→回退保留旧版兼容副本，源 home 仅新增预期写者锁）；证据 `evidence/legacy-v0016/` 已刷新。
- 2026-12-21 在 `2ce7963b4` 上重跑 `verify-wp12-desktop-startup-v0016.mjs`：**15/15** 通过（真实 v0.0.16 桌面服务创建两轮回话并持锁→当前桌面启动前拒绝/不建目标→旧写者退出后自动迁移并安装 4 个使用中官方模块→当前宿主读回两轮历史→重复启动 completed 幂等保留新数据），证据 `evidence/desktop-startup-v0016/` 已刷新。

## 官方模块升级包下载中断回滚与重试（2026-12-21）

- `internal/plugincenter/center_test.go` 新增 `TestHTTPRepositoryInterruptedBundleDownloadPreservesInstalledVersion`：先通过签名静态仓库安装 `official/mod@1.0.0`；在本地 HTTP 仓库健康时完成 `2.0.0` 预览并取得 planId；随后服务器声明完整 `Content-Length` 但只发送一半 bundle 后劫持并关闭连接，使用同一 planId 的 `Apply` 失败关闭；断言无残留事务目录、`center.Installed()`、`plugin-packages.json` 与已安装清单仍为 `1.0.0` 且字节不变；恢复连接后用同一 planId 重试升级成功到 `2.0.0`，锁/状态/清单一致且无事务残留。
- 验证：`go test ./internal/plugincenter ./internal/migration -count=1` 与目标测试 `-v` 通过；证据 `evidence/interrupted-download-upgrade.txt`（提交 `6a557dbed`）。
- **限定说明**：这是回环 HTTP 截断连接的可重复网络中断模拟，不等同于真实物理断网、安装器/更新器接线或 Windows/Linux 网络栈验证。

## 新候选 e1a34b17e 打包场景重跑（2026-12-21）

- 按 `e1a34b17e` 重建的本地未签名 `Deepzora.app` 候选上重跑全部打包迁移场景并通过：Electron 迁移 11/11（`evidence/electron-migration/packaged-app/`）、真实旧版桌面服务迁移 18/18（`evidence/legacy-desktop-v0016/packaged-app/`）、真实旧版 Electron GUI 迁移 16/16（`evidence/legacy-electron-gui-v0016/packaged-app/`）与官方模块自动补齐 18/18（`evidence/legacy-electron-gui-v0016-official-modules/packaged-app/`）；各结果 `packaged=true` 或记录候选路径，合同摘要 `sha256:fafeb862…` / 567 commands。
- 限定同前：本地未签名候选、旧版数据由 v0.0.16 源码构建、模块使用标记为合成文件；未验证正式签名/公证发布包、安装器接线与 Windows/Linux。
- 2026-12-21 在当前 Go 树复跑 `verify-wp12-real-faults.py`：**18/18** 通过（APFS staging/回退备份 ENOSPC、staging/回退 SIGKILL、源不可读与目标父目录不可写均失败关闭并恢复后重试完成），`evidence/real-faults/` 已刷新。

## 未完成 / 限制

- 已验证真实 v0.0.16 Electron GUI 生成的旧 home 经迁移后由当前 Electron 恢复历史与继续对话（见上），并在同一真实旧 home 叠加合成模块标记验证迁移后自动安装官方模块与当前壳 `Modules` 状态（18/18，见上）；以及真实 v0.0.16 CLI/桌面服务数据与当前壳生成+合成模块标记的旧 home（见上）。迁移完成后自动安装官方模块、幂等 `Upgrade` 编排入口及桌面启动前自动检测/调用（`StartupUpgrade` + `RunDesktop` 钩子，真实 `--host-rpc` 13/13 断言）已落地；真实 v0.0.16 旧写者锁与桌面启动前自动升级端到端已通过（15/15，见上）；打包安装器/更新器接线、最终 Rust 桌面恢复与三平台仍未完成。
- 已用 32 MiB APFS 磁盘镜像验证真实 ENOSPC（staging 复制与回退备份复制）及真实 SIGKILL 中止（staging 与回退备份），失败均保持目标/manifest 不变并可重试完成；并新增真实权限异常（源文件不可读、目标父目录不可写）失败关闭与恢复后重试完成（18/18，见下）；尚未验证主机真实断电/重启、ACL/SIP/只读卷与旧版/新版本真实并发交接的完整流程。
- 真实 Chromium 分区已以真实 Google Chrome 数据完成迁移、逐字节保留与浏览器模块自动安装验证（7/7，见上）；加密团队密钥跨平台解密、三平台升级/回退演练与主机真实断电/重启尚未完成。
- WP-12 依赖 WP-11 完整桌面接管流程，该部分仍在进行中。
