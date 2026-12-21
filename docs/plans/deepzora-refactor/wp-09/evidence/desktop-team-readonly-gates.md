# 桌面 Team 只读与辅助入口模块门禁

## 问题

桌面 Team 的主要写入口已通过 `requireTeamModule` 或 `withTeamWriter`/`mutateTeam` 失败关闭，但多个只读/辅助直接宿主入口仍可直接读取 Team 数据或返回成员座位信息，即使 Team 模块未安装、被 `[modules] team = false` 收窄或缺少官方模块记录：

- `GetTeam` 会读取 roster/exchanges 并启动或复用 Team host 计算视图；
- `GetTeamSecrets`、`GetTeamSchedules`、`ReadTeamGroupDraft`、`ReadTeamGroupHistory`/`ReadTeamGroupDelivery`、`LocateTeamDeliveryForTab`、`GetTeamMemoryReviewStatus` 读取持久化 Team 状态；
- `GetTeamUsage`、`PickTeamDirectory` 暴露 Team 面板能力；
- `TeamSecretSeatForTab`、`CheckTeamSecretStorage` 返回座位或密钥存储状态；
- `SaveTeamMemoryPreferences` 在进入 `mutateTeam` 门禁前会先停止审查 worker 并翻转暂停标记。

## 修复

- `desktop/team_api.go`：`GetTeam` 首行校验 `requireTeamModule`。
- `desktop/team_history.go`：`LocateTeamDeliveryForTab` 与共享的 `readTeamGroupHistory` 在读取 store/快照前门禁，覆盖 `ReadTeamGroupHistory` 与 `ReadTeamGroupDelivery`。
- `desktop/team_secrets_api.go`：`GetTeamSecrets` 返回错误；`TeamSecretSeatForTab` 在禁用时返回零视图且不读取标签状态。
- `desktop/team_secret_protection.go`：`CheckTeamSecretStorage` 在禁用时直接返回 `unavailable`，不探测系统密钥库。
- `desktop/team_schedule_api.go`：`GetTeamSchedules` 在读取日程账本前门禁。
- `desktop/team_preferences.go`：`ReadTeamGroupDraft` 在读取群偏好前门禁。
- `desktop/team_memory_api.go`：`SaveTeamMemoryPreferences` 在停止 worker/锁前门禁；`GetTeamMemoryReviewStatus` 在读取审查状态前门禁。
- `desktop/team_template.go`：`PickTeamDirectory` 在调用原生目录对话框前门禁。
- `desktop/team_usage.go`：`GetTeamUsage` 在解析日期/查询统计前门禁。
- `ApplyTeamTemplate`、组织变更（`ReorderTeam`/`DeleteTeamTarget`/`ArchiveTeamAgent`/`RestoreTeamAgent`）仍经 `mutateTeam` 统一门禁。

## 测试

- 扩展 `desktop/team_module_gate_test.go` 的 `TestDesktopTeamModuleGatesDirectHostActions`：
  - Team 未安装时上述只读/辅助入口全部返回 `ErrDesktopModuleDisabled`；`TeamSecretSeatForTab` 返回零值、`CheckTeamSecretStorage` 返回 `unavailable`；仍不启动 Team host、不写 roster/schedule。
  - 安装后通过 `[modules] team = false` 收窄时 `GetTeam` 仍被拒绝。
- 更新 `desktop/team_history_test.go` 的群历史测试在调用 Team 群历史接口前安装官方 Team 模块。
- 验证：
  - `go test ./desktop -run 'TestDesktopTeamModuleGatesDirectHostActions|TestTeamGroupHistoryIsBidirectionalBoundedAndRejectsReplacement|TestTeamGroupHistoryIndexPagesWithoutGapsOrDuplicates|TestTeamSecretsRemainUnavailableUntilMaskingIsReady|TestTeamScheduleRejectsElapsedOnceWhenEnabled' -count=1 -timeout=180s -v` 通过。
  - `go test ./desktop -run 'Team' -count=1 -timeout=300s` 通过（20.327s）。

## 限定

- Team 实现仍编译在完整宿主中按运行时门禁；独立模块进程分发未完成。
- Windows/Linux 运行未验证。
