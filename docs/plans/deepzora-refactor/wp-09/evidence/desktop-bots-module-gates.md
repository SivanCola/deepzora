# 桌面消息渠道（Bots）直接宿主入口模块门禁

- 平台：macOS arm64
- 背景：WP-09 要求未安装的可选模块不启动后台任务；`ConnectBotChannel` 已有 Bots 模块门禁，但 `SaveBotConnection`（`Connect=true` 或编辑已启用连接时会调用 `startSavedBotLocked`）及其他渠道登录/探测/历史入口此前未统一失败关闭，可在 Bots 模块缺失或被 `[modules] bots=false` 收窄时绕过。
- 变更：
  - `desktop/modules.go` 新增 `requireBotsModule()`（`requireDesktopModule(modules.Bots)`，Bots 共享 Team 身份，Selection.Enabled 还会要求 Team 可用）。
  - `desktop/bot_config.go`：`SaveBotConnection` 入口先校验 Bots 模块，未安装/关闭时不解析、不写配置、不启动渠道。
  - `desktop/bot_channels.go`：`ListBotChannels`、`DeleteBotConnection`、`DisconnectBotChannel`、`ConnectBotChannel` 统一走 `requireBotsModule`。
  - `desktop/bot_channels_login.go` / `desktop/bot_channels_feishu_login.go`：微信/飞书二维码登录 `Begin*`/`Poll*` 入口失败关闭（不发外部登录请求）。
  - `desktop/bot_models.go` `TestBotModel` 与 `desktop/bot_team.go` `OpenBotMemberHistory` 同样校验 Bots 模块。
- 测试：
  - 新增 `desktop/optional_module_gates_test.go` `TestDesktopBotsModuleGatesChannelAPIs`：默认/仅安装 Team（未装 Bots）/配置 `[modules] bots=false` 时所有入口返回 `ErrDesktopModuleDisabled` 且不写 `bot-channels/connections.json`；安装 Team+Bots 后 `SaveBotConnection`/`ListBotChannels`/`DeleteBotConnection` 正常。
  - 更新机器人测试夹具：`desktop/test_module_helper_test.go` 新增 `enableDesktopBotsModuleForTest`（同时安装 Team+Bots）；`desktop/manual_session_creation_test.go` 与 `desktop/bot_channels_test.go` 使用该夹具；`desktop/bot_lifecycle_test.go` 的 `enableDesktopTestModules` 改为复用统一 helper。夹具改用 `pluginpkg.Upsert` 在插件状态锁内写入，避免并行/后台 `LoadInstalled` 状态校正覆盖新安装的 Bots 记录（全量顺序下曾随机丢失）。
  - 验证：`go test ./desktop -run 'TestDesktopBotsModuleGatesChannelAPIs|TestDesktopModuleSelection|TestBot|TestStartModuleBackground|TestManual' -count=1 -timeout=240s` 通过（36.080s）；更早一轮包含 `TestTeam|TestSubagentsTrySecret` 的聚焦运行通过（52.977s）。
- 限定：Windows/Linux 未运行；真实渠道进程启动/关闭并发隔离（WP-04）未在本轮重复执行。
