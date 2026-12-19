# WP-12 迁移数据并演练失败恢复

状态：核心分阶段迁移/恢复引擎与失败演练脚本已完成，macOS 测试通过；与旧版真实数据目录的端到端升级流程及三平台演练尚未完成。

## 交付

- 新增 `internal/migration`（copy-only 迁移引擎）：
  - `Plan` 只读扫描旧数据根并生成确定性 manifest：记录相对路径、类别（config/credentials/sessions/memory/plugins/channels/team/scheduler/browser）、大小、权限、SHA-256、是否旧版兼容、是否凭据文件；同时识别模块使用情况（团队名单、消息渠道、心跳任务、浏览器分区、插件、待审批 inbox）。
  - 凭据文件不可读时返回 `ErrCredentialUnreadable` 并失败关闭，不生成目标或 manifest，不静默回退明文；凭据文件权限在复制后保留（如 `.env` 仍为 0600）。
  - 分阶段状态机：`prepared → old_stopped → verified → new_active → completed`；每步需要工作目录独占锁，且 `StopOld` 需要旧写者文件锁已释放（`ErrOldWriterActive`），确保任意时刻只有一个写入者/调度者。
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

## 未完成 / 限制

- 尚未接入真实旧 Electron 版/发布版数据目录的升级流程，也未接入桌面启动时的无感升级编排；当前验证以样例数据根和 CLI 演练为主。
- 尚未验证真实系统断电、真实磁盘满/权限异常、旧版与新版本并发写入进程间的完整交接；已通过旧写者锁、工作目录迁移锁并发拒绝、故障注入与 staging/回退备份复制期间磁盘满模拟覆盖关键步骤（staging 失败不产生目标/manifest/staging、源不变；回退备份与兼容副本失败均不标记 rolled_back 且目标不变；两者重试均可完成）。
- 浏览器旧分区真实 Chromium 数据、加密团队密钥跨平台解密、三平台升级/回退演练尚未完成。
- WP-12 依赖 WP-11 完整桌面接管流程，该部分仍在进行中。
