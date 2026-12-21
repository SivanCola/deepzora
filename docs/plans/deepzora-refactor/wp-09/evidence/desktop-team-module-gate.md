# 桌面端 Team 模块直接宿主入口门禁（2026-12-20）

## 场景

WP-09 要求未安装或被配置收窄的模块不启动后台任务且保持能力关闭。桌面端 Team 模块在启动时已受 `startModuleBackgroundServices` 门禁，但直接桌面宿主命令仍可通过 `localTeamHost`/`withTeamWriter` 绕过模块解析，创建 Team host、写 roster、保存密钥/记忆/草稿、运行 Team 日程或打开成员会话。

## 变更

- `desktop/modules.go` 新增 `requireTeamModule()`，对未安装或 `[modules] team = false` 的 home 返回 `ErrDesktopModuleDisabled`。
- 门禁覆盖：
  - `withTeamWriter`（`ContinueTeamGroup`、`StopTeamSeat`、`StopTeamGroup`、`MarkTeamGroupRead`、bot team 变更、Team secret 清理等复用路径）。
  - `SaveTeamAgent`、`SaveTeamGroup`、`DeleteTeamTarget`、`ArchiveTeamAgent`、`RestoreTeamAgent`、`ReorderTeam`、`ApplyTeamTemplate` 经 `mutateTeam` 统一拒绝。
  - `SendTeamGroupMessage`、`SaveTeamSchedule`、`RunTeamSchedule`、`SaveTeamSecret`、`SaveTeamGroupDraft`、`SaveTeamMemory`、`GetTeamMemory`、`OpenTeamAgent`、`PrepareTeamAgentSession` 显式返回 `ErrDesktopModuleDisabled`。
- `teamBindingForCanonicalSession` 在 Team 模块未启用时返回 `(nil, nil)`，旧 `desktop-team-` 会话路由重新打开时不再绑定 Team 座位或唤醒 Team host；`beforeInboxDispatch` 对禁用模块的 Team 绑定返回 `ErrInboxRuntimeUnpublished`。

## 验证

- 新增 `desktop/team_module_gate_test.go` `TestDesktopTeamModuleGatesDirectHostActions`：
  - 全新 home（Team 未安装）下上述所有直接宿主入口返回 `ErrDesktopModuleDisabled`（或禁用绑定 `nil, nil`），且 `teamState.host`/`done` 均未创建、未写 `team/roster.json`、未写 Team schedule。
  - 写入官方 Team 模块安装记录但配置 `[modules] team = false` 时仍失败关闭，`Modules()` 显示 installed 但 disabled。
- 更新既有 Team 测试夹具：新增 `desktop/test_module_helper_test.go` 的 `enableDesktopTeamModuleForTest`（通过 `plugin-packages.json` 记录 `plugincenter:official/team` 安装并启用），在 `newManualSessionTestApp`、`newMemoryTeamApp` 及直接调用 Team API 的测试 setup 中启用 Team 模块，保持既有 Team 行为用例通过。
- 验证命令：
  - `gofmt -w` 明确文件后 `go test ./desktop -run 'TestDesktopTeamModuleGatesDirectHostActions' -count=1 -v` 通过。
  - `go test ./desktop -run 'TestDesktopModule|TestStartModuleBackgroundServices|TestDesktopTeam|TestTeam|TestBot|TestTrySubagent|TestPluginTheme|TestCapabilities|TestManual' -count=1` 通过（56.050s）。
  - `go build ./...` 通过。
- 限定：仅 macOS arm64 运行；Team 模块实现仍编译在完整宿主中，通过运行时模块解析门禁，尚未拆分为独立常驻进程/独立宿主二进制。
