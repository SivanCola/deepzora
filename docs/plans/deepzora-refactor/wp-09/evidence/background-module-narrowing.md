# 模块配置运行期收窄与后台循环门禁（2026-12-21）

## 问题

可选模块在桌面启动时只启动已安装且启用的后台服务，但启动后若配置被 `[modules]` 收窄或插件停用，已运行的循环仍可能继续工作：

- `HeartbeatEngine.tick` 不检查 Scheduler 模块状态，仍会采用外部文件编辑并执行到期任务；
- Team host 后台循环仍调用 `h.Tick`、清理/恢复密钥、团队日程、预设同步与 inbox 通知；`tickTeamSchedules` 与 `teamMemoryReviews.run` 也直接访问 Team host/roster；
- 已运行的 Bot 渠道仍可接收消息并提交回合，输出循环仍会发送回复。

## 修复

- `desktop/heartbeat.go`：`HeartbeatEngine.tick` 在 engine 绑定桌面 App 且 `requireSchedulerModule` 失败时直接返回；无 App 的 legacy/测试引擎保持旧行为。
- `desktop/team_host.go`：Team host 循环每轮先检查 `requireTeamModule`，被收窄时跳过 host tick、密钥清理/恢复、日程调度、预设同步与 inbox 通知，仅等待下一 tick 或退出。
- `desktop/team_schedules.go`：`tickTeamSchedules` 首行门禁，禁用时直接空闲返回且不标记 `schedulesRecovered`、不启动 Team host。
- `desktop/team_reviews.go`：`teamMemoryReviews.run` 首行门禁，禁用时不读取 roster、不启动审查。
- `desktop/bot_channels.go`：`receiveBotMessage` 首行门禁，被收窄时设置停止状态、取消运行并返回 `ErrDesktopModuleDisabled`，不记录 receipt、不入队回复、不提交回合；`runBotChannel` 每秒 ticker 在模块收窄时停止渠道 run。

## 测试

`desktop/optional_module_gates_test.go` 新增三项：

- `TestHeartbeatTickSkipsWhenSchedulerModuleNarrowed`：存在非空任务文件时显式 `[modules] scheduler = false` 会阻断外部编辑采用；安装模块并移除收窄后 tick 恢复采用。
- `TestTeamBackgroundLoopsSkipWhenTeamModuleNarrowed`：存在非空 roster 时显式 `[modules] team = false` 使 `tickTeamSchedules` 与 Team memory review 返回空闲，不启动 Team host。
- `TestBotReceiveStopsWhenBotsModuleNarrowed`：已运行 Bot 在 `[modules] bots = false` 后收到的消息返回 `ErrDesktopModuleDisabled`、无回复入队且状态为 `stopped`。

验证：

- `go test ./desktop -run 'TestHeartbeatTickSkipsWhenSchedulerModuleNarrowed|TestTeamBackgroundLoopsSkipWhenTeamModuleNarrowed|TestBotReceiveStopsWhenBotsModuleNarrowed' -count=1 -timeout=120s -v` 通过。
- `go test ./desktop -run 'TestHeartbeat|TestTeam|TestBot|TestDesktopModule|TestStartModuleBackground' -count=1 -timeout=300s` 通过（29.295s）。

## 补充：前台 Team 成员回合的收窄门禁

- `desktop/team_configuration_apply.go` 的 `teamPresetPending` 在检测到标签绑定 Team 座位后先调用 `requireTeamModule`；模块在运行期被收窄后，已打开的 Team 成员标签提交前台回合会被拒绝，不再读取 roster 或应用 Team 预设。
- 新增 `TestTeamPresetPendingRejectsDisabledModuleForBoundSeat`；`go test ./desktop -run 'Team' -count=1 -timeout=300s` 通过（20.002s）。

## 补充：运行中 Bot 渠道的退出检查

- `desktop/bot_channels.go`：适配器重连循环与输出 worker 发送前增加 `requireBotsModule` 检查，收窄时置 `stopped` 并取消 run；`desktop/bot_lifecycle.go` 的 `restoreEnabledBotChannels` 恢复循环每项启动前复检。
- 新增 `TestBotRunningChannelStopsWhenBotsModuleNarrowed`：真实启动阻塞适配器后写入 `[modules] bots=false`，断言运行在 3 秒内停止且状态为 `stopped`。
- 验证：`go test ./desktop -run 'TestBotRunningChannelStopsWhenBotsModuleNarrowed|TestBotReceiveStopsWhenBotsModuleNarrowed|TestBotDisconnectJoinsReceiveAndBlockedSend|TestBotApprovalKeepsExactIdentityAndRejectsStaleReply' -count=1 -timeout=180s -v` 通过。

## 补充：Team 记忆审查调度的模块检查

- `desktop/team_reviews.go` 的 `scheduleTeamMemoryReview` 在创建或调度后台审查 worker 前检查 `requireTeamModule`。
- 新增 `TestTeamMemoryReviewSchedulerRejectsDisabledModule`：Team 未启用时不会创建 `teamState.reviews` worker。
- 验证：`go test ./desktop -run 'TestTeamMemoryReviewSchedulerRejectsDisabledModule|TestDesktopTeamModuleGatesDirectHostActions' -count=1 -timeout=120s -v` 通过。

## 限定

- 运行期收窄统一在循环边界/消息入口检查，不保证正在执行的单个已开始任务被立即中止；停止正在进行的工作仍走现有取消/停止接口。
- 可选模块仍编译在完整宿主中按运行时门禁；Windows/Linux 未运行验证。
