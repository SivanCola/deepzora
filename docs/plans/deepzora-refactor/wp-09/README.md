# WP-09 分离预装编程与可选官方模块

状态：核心模块解析、编码/浏览器/团队/定时任务/消息渠道运行时门禁、官方模块制品定义与离线安装验证已完成，macOS arm64 测试通过；正式签名密钥、独立进程模块分发与三平台桌面验收尚未完成。

## 交付

- 新增 `internal/modules`：
  - 模块 ID：`coding`（预装）、`browser`、`team`、`scheduler`、`bots`。
  - `ResolveAt(home, stateDir, cfg)` 从 `plugin-packages.json` 中 `source=plugincenter:` 的官方安装记录解析安装/启用状态；新 home 只预装启用 `coding`，可选模块默认未安装。
  - 依赖关系：`bots` 与团队共用成员身份，因此依赖 `team` 已安装且启用；仅安装 `bots` 不会启用消息渠道，安装计划通过 `official/team` 依赖补齐。普通定时任务 `scheduler` 独立于团队。
  - 配置只能收窄：[modules] 中 `false` 可禁用已安装模块，`true` 不能安装未安装模块，也不能重新启用被禁用插件；项目级 deepzora.toml 的 [modules] 被忽略（用户全局配置生效，合并时深拷贝避免 TOML 指针解码覆盖用户值）；`RenderTOML` 保留显式 [modules] 开关，项目增量渲染不输出该节。
  - 旧用户升级识别：`team`（stateDir/team/roster.json 的 `agents`/`groups` 非空）、`scheduler`（heartbeat-tasks.json 的 `tasks` 非空）、`browser`（配置 `[browser] enabled=true`、非空 `browser/operations-v1.json` 操作账本或持久浏览器 profile 文件）、`bots`（home/bot-channels/connections.json 非空连接）自动保持可用，无需重新安装；空数组/空对象占位文件不再触发模块安装。
  - 卸载墓碑：plugincenter 记录已卸载官方制品 ID（`plugin-center.lock.json` 的 `removed` 字段）；即使旧数据文件仍保留，也不会被旧用户识别逻辑重新启用。若 `plugin-center.lock.json` 或 `plugin-packages.json` 存在但不可读、解析失败或锁文件版本未知，旧用户自动迁移整体失败关闭（不会依据旧标记恢复任何可选模块；明确安装记录与预装 coding 不受影响），修复文件后恢复迁移。
- 配置与提示词：`config.Config.Modules`、`ModulesConfig`、`GeneralSystemPrompt`、`UsesDefaultSystemPrompt()`；关闭编程且用户未定制提示词时使用通用 Agent 提示词，用户自定义提示词/预设不变。
- `internal/boot` 运行时门禁：
  - 关闭 `coding`：不注册 `code_index`、`delete_symbol`，不创建 LSP 管理器/LSP 工具，禁用内置编程技能 `init/review/security-review/test`；文件读写、命令、Web 与摘要写入保持可用。
  - 关闭 `browser`：不调用 `BrowserTools` provider、不注册任何 `browser_*` 工具；即使配置 `[browser] enabled=true` 并设置 `chrome_path`，也不会启动外部 Chrome；`web_search` 与文件工具照常可用。
  - 关闭 `team`：忽略宿主传入的 `TeamSeat`，不绑定团队座位、不注册团队工具。
- 宿主接入：
  - CLI、ACP 与公开 Go SDK 均通过 `ModuleResolver` 使用模块解析；SDK 新增 `Options.DisabledModules`（coding/browser/team/scheduler/bots），并支持实例路径状态目录。
  - ACP `initialize` 声明的可用模块扩展为 `coding/browser/team/scheduler/bots`；`session/new|load|resume` 的模块限制在工厂构建前校验，且只能缩小安装/启用状态。
  - 桌面端：所有 `boot.Options` 构建点注入 `ModuleResolver`；启动时仅在模块启用时启动心跳调度器、Team host、Team 密钥恢复与消息渠道恢复；未安装 `bots` 时 `ConnectBotChannel` 返回 `ErrDesktopModuleDisabled`；未安装 `scheduler` 时 `HeartbeatTriggerNow` 不执行。
  - 修复桌面团队投递断言：控制面解耦后 `DeliverTeam` 使用 `control.TeamDelivery`，桌面团队运行时完成字段转换。
  - 桌面契约新增只读命令 `Modules`（`ModuleView{id,installed,enabled,source}`，按 `modules.All` 顺序返回预装 coding 与可选模块解析结果，不安装/不启用）；`desktop/frontend` 绑定与浏览器预览 mock 同步更新，`TestDesktopModulesViewReportsResolvedStates` 覆盖预装、旧数据迁移、配置收窄与缺失状态。
  - 共享 Rust Rune 工作台 Plugins 页新增 Modules 区段：`workbench_host` 真实调用 `Modules` 并把 coding/可选模块状态注入 `PluginState.modules` 渲染（coding installed/enabled/builtin，其余 missing），验证脚本 25 项断言通过。
  - 前端设置页 `PluginsSettingsPage` 新增 `Modules` 标签：按需调用 `app.Modules()` 显示五个模块的 installed/enabled/source 状态与启用汇总，旧宿主缺少命令时显示错误横幅；对 `plugincenter:` 来源的已安装官方模块提供启停开关并调用 `SetPluginEnabled` 后重读 `Modules`，以及内联确认的 `Remove plugin` → `RemovePlugin` 卸载动作后重读模块状态；legacy 与预装 coding 不显示开关/卸载，安装仍走插件中心；前端测试 `module-settings-page.test.tsx` 已验证分类状态、汇总、官方模块停用与卸载写回及插件设置回归。
- 官方模块制品：
  - `official/modules/<id>/module.json` 声明模块 ID、名称、版本、描述、引擎版本范围与依赖；各模块带声明资源 `skills/<id>-guide/SKILL.md`。
  - `cmd/build-official-modules` 将声明资源打包为确定性 tar.gz（内含标准 `deepzora.com/plugin/v2` 清单），计算摘要并用 minisign 私钥签名描述符，生成离线仓库（描述符 + bundle），支持临时测试密钥或指定私钥；`bots` 描述符声明 `official/team` 精确版本依赖。新增 `--index-out` 生成确定性 HTTP 仓库索引（`schemaVersion: 1` + 排序后的 `artifacts` 描述符），`plugincenter.OfflineRepository` 会忽略同目录索引文件；`TestOfficialRepositoryIndexServesHTTPDiscoveryAndInstall` 验证 loopback HTTP 发现 5 个模块并安装 `official/browser` 落盘，`verify-wp09-modules.py` 新增 `repository-index` 断言。
  - plugincenter 状态新增 `removed` 卸载墓碑，回滚/恢复日志继续按旧状态完整恢复。
- 验证脚本：`scripts/verify-wp09-modules.py` 生成临时签名仓库并执行 CLI 离线预览/安装/启停/卸载、包内容/描述符检查与引擎编译依赖门禁。
- 升级自动补齐：`internal/migration/official_modules.go` 将迁移识别的使用标记映射为官方模块 ID 并通过 plugincenter 安装缺失模块及依赖（跳过已安装/手动停用项）；`deepzora-migrate` 支持 `-official-repo/-official-public-keys/-official-result/-official-engine-version`，`scripts/verify-wp12-official-modules.py` 以临时签名仓库验证 CLI 迁移后安装 browser/team/scheduler/bots、不安装未使用的 coding、手动停用不复活与缺失公钥失败关闭（8 项断言，证据 `wp-12/evidence/official-modules/`）。

## 验证结果（2026-12-18，macOS arm64）

- `go test ./internal/modules -count=1` 通过：新 home 仅 coding；配置只能收窄；bots 依赖共享团队成员身份；旧数据按非空内容自动迁移；空 roster/任务/连接/操作账本不安装模块；持久浏览器 profile 识别为已使用；卸载墓碑阻止复活；锁文件损坏/版本未知与插件状态损坏时失败关闭不复活旧模块；`WithEnabled` 不安装缺失模块。
- `go test ./internal/config -run 'TestModulesConfig|TestUsesDefaultSystemPrompt'` 通过：用户级 [modules] 生效且项目配置不能放宽/覆盖；默认提示词判定正确。
- `go test ./internal/boot -count=1` 完整通过（包含新增模块门禁测试）：
  - 关闭编程：默认提示切换为通用 Agent；`code_index/delete_symbol/LSP/编程技能` 不注册；`write_file` 实际写入摘要成功；文件/命令/Web 工具存在。
  - 关闭浏览器：`BrowserTools` provider 调用次数为 0；`browser_*` 工具缺失；真实 `browserhost.Provider(nil)` + `[browser] enabled=true` + 假 Chrome 脚本场景下脚本未被触发，Chrome 启动标记不存在；`web_search/web_fetch/read_file/write_file` 存在；启用浏览器时 provider 被调用一次。
  - 关闭团队：`TeamSeat` 不绑定，团队工具缺失。
- `go test ./engine -run TestEngineDisabledCodingModule...` 通过：SDK 禁用 coding 后代码工具不暴露，默认提示为通用 Agent。
- `go test ./internal/acp ./internal/acpcommand -count=1` 通过：ACP 模块协商与限制测试通过；安装的 `team`/`scheduler` 被解析，会话限制可缩小 `coding/team`，旧编辑器仍获得已安装模块。
- `go test ./desktop -run 'TestDesktopModule|TestStartModuleBackgroundServices|TestDesktopTeamUsesCanonicalBackgroundRuntimeAndSettlesRealInbox' -count=1` 通过：新桌面 home 默认仅基础能力、旧标记迁移、仅 scheduler 启动心跳而不启动团队、团队启用后启动 host、配置可收窄、bots API 门禁；桌面团队真实 inbox 投递恢复通过。
- `go test ./internal/cli -run TestPluginOfficialCLIPlanInstallDisableRemove -count=1` 通过：官方插件预览/planId/安装/禁用/启用/依赖卸载/级联卸载。
- `python3 scripts/verify-wp09-modules.py` 通过（证据见 `evidence/official-modules/`）：
  - 生成 5 个官方模块制品，包内均含 `deepzora-plugin.json` 与模块指南技能；`bots` 描述符依赖 `official/team =0.1.0`。
  - 引擎依赖门禁 `packages=477 violations=0`（`./engine ./internal/boot ./internal/control ./internal/eventwire ./internal/config`）。
  - CLI 离线预览 `official/bots` 拉取 `team+bots` 两个动作；无 `--plan-id` 安装被拒绝；应用后状态源为 `plugincenter:official/<name>`，包资源落盘；安装 browser/scheduler；禁用/启用 browser 切换 `enabled`；卸载 team 因 bots 依赖被拒绝；卸载 browser 后锁文件仅剩 team/scheduler/bots。
- 2026-12-21 在 `5e86100a8` 重跑 `python3 scripts/verify-wp09-modules.py`：5 个官方模块制品/描述符、`repository-index`、依赖门禁 `packages=477 violations=0`、CLI 预览/安装/启停/依赖卸载全部通过，证据 `evidence/official-modules/evidence.json` 已刷新。
- 2026-12-21 在当前树再次重跑 `verify-wp09-modules.py`：**15/15** 全部通过（临时签名仓库/索引、5 模块制品、依赖门禁、CLI 离线预览/安装/启停/依赖卸载），证据 `evidence/official-modules/` 已刷新。
- 证据文件：`evidence/modules-test.txt`、`config-modules-test.txt`、`boot-modules-test.txt`、`boot-full-test.txt`、`engine-modules-test.txt`、`acp-modules-test.txt`、`desktop-modules-test.txt`、`official-modules-test.txt`、`cli-plugin-test.txt`、`plugincenter-test.txt`、`core-packages-test.txt`。

## 桌面模块页直接安装动作（2026-12-20）

- `desktop/frontend/src/components/CapabilitiesPanel.tsx` 的 Modules 页在存在未安装可选模块时显示“官方模块仓库”输入框；每个未安装模块行提供“预览计划”（调用既有 `app.PlanOfficialPlugin(source, "official/<id>", "", false, false)`），预览后展示 planId 与警告，并要求用户点击“安装计划”确认后调用既有 `app.InstallOfficialPlugin(...)`，安装完成刷新模块与插件列表并显示“官方插件已安装”。未新增或改动桌面契约命令。
- 新增/更新前端测试 `module-settings-page.test.tsx`：校验无仓库源时预览禁用；输入源后预览传入 `official/browser` 并展示 planId/依赖警告；确认安装调用同一 planId，模块行变为已安装/已启用且来源为 `plugincenter:official/browser`，摘要更新为 2 of 3 enabled。
- 验证：`node_modules/.bin/tsx src/__tests__/module-settings-page.test.tsx`、`official-plugin-center.test.tsx`、`plugin-settings-actions.test.tsx` 与 `tsc --noEmit -p tsconfig.test.json` 均通过（工作目录 `desktop/frontend`）。证据：[evidence/desktop-modules-page-install.md](evidence/desktop-modules-page-install.md)。
- 真实 Electron GUI 端到端：新增 `scripts/verify-wp09-electron-modules.mjs`。现场重建 renderer 与桌面服务（`-X main.version=v0.1.0`），用 `cmd/build-official-modules` 生成临时签名官方模块仓库（公钥经 `DEEPZORA_PLUGIN_PUBLIC_KEYS` 注入），在真实 Electron 壳进入 Settings → Plugins → Modules：确认 browser 为 Not installed、无仓库源时 Preview plan 禁用；填入离线仓库源并 Preview 得到 planId 且尚未写盘；点击 Install plan 后 UI 显示 Official plugin installed，browser 行刷新为 Installed/Enabled/Source plugincenter:official/browser，模块摘要变为 2 of 2 installed modules enabled；`plugin-packages.json` 记录来源与 `authorizedTier=basic`；桌面 `Modules` 命令报告 installed/enabled/source，`Plugins` 命令列出 browser；无 pageerror，壳关闭后服务子进程退出。**13/13 断言通过**（10.0s）。证据：[evidence/electron-modules/](evidence/electron-modules/)。2026-12-21 在当前源码树重跑仍 **13/13** 通过，证据已刷新。

## 桌面 Team 直接宿主入口模块门禁（2026-12-20）

- `desktop/modules.go` 新增 `requireTeamModule()`；`withTeamWriter`/`mutateTeam` 与直接入口（`SendTeamGroupMessage`、`ContinueTeamGroup`、`StopTeamSeat`、`StopTeamGroup`、`SaveTeamSchedule`、`RunTeamSchedule`、`SaveTeamSecret`、`SaveTeamMemory`/`GetTeamMemory`、`SaveTeamGroupDraft`、`MarkTeamGroupRead`、`OpenTeamAgent`、`PrepareTeamAgentSession` 等）在 Team 模块未安装或配置 `team = false` 时返回 `ErrDesktopModuleDisabled`，不创建 Team host、不写 roster/schedule/secret/memory 或打开成员运行时；禁用时旧 Team 会话路由不再绑定 Team 座位。
- 新增 `desktop/team_module_gate_test.go` `TestDesktopTeamModuleGatesDirectHostActions`；测试夹具新增 `enableDesktopTeamModuleForTest` 记录官方 Team 安装并更新 Team 相关 setup。`go test ./desktop -run 'TestDesktopTeamModuleGatesDirectHostActions' -count=1`、桌面模块/Team/Bot 聚焦测试（56.050s）与 `go build ./...` 通过。记录见 [evidence/desktop-team-module-gate.md](evidence/desktop-team-module-gate.md)。

## 桌面 Browser / Scheduler 直接宿主入口模块门禁（2026-12-20）

- `desktop/modules.go` 泛化 `requireDesktopModule(id)` 并新增 Browser/Scheduler 门禁。Browser 模块未安装或 `[modules] browser = false` 时：会话不再注入 `BrowserTools` provider，`browserExecutorForRuntime`/`hostBrowserExecutorForBinding` 返回 nil，`tabBrowserExecutor` 可用性为否且调用返回 `browser.ErrNoGrant`，`hostBrowserExecutor.ensureGrant` 不发任何壳 RPC，文件预览返回 `ErrDesktopModuleDisabled`。
- Scheduler 模块未安装或 `[modules] scheduler = false` 时：心跳任务列表/重载返回空且不读盘，`HeartbeatSaveTasks`/`HeartbeatSaveConfig` 返回 `ErrDesktopModuleDisabled` 且不创建 `heartbeat-tasks.json`，`HeartbeatTriggerNow` 保持不执行。
- 测试夹具泛化为 `enableDesktopModuleForTest(t, id)`；新增 `desktop/optional_module_gates_test.go` 覆盖缺失/收窄/安装恢复与已构造执行器中途禁用失败关闭。聚焦测试（模块门禁/浏览器/心跳/Team/Bot/标签页/运行时/会话/Settings）与 `go build ./...` 通过。记录见 [evidence/desktop-browser-scheduler-module-gates.md](evidence/desktop-browser-scheduler-module-gates.md)。

## 真实服务进程级模块门禁（2026-12-21）

- 新增 `scripts/verify-wp09-module-process-gate.py`：真实 `deepzora web --no-open` 全新 home + `[browser] enabled=true` + 假 Chrome 路径 + 卸载墓碑（阻止旧数据自动迁移补装），同时放置启用的心跳任务与旧格式已启用 bot 连接；验证服务可启动、Chrome 未启动、无 Chrome/假浏览器子进程、配置/心跳/旧 bot 连接文件未改写、旧 bot 连接未迁移也不创建 `team/roster.json`、四个可选模块墓碑保留且未安装任一可选模块、SIGTERM 退出 0。11/11 检查通过，证据见 `evidence/process-module-gate/`（2026-12-21 最新二进制 `26876e5c…` 重跑 11/11 通过；此前 `645950f5…`、`720a0552…`、`6ed2ece8…`、`2b46f8a4…`、初版 `726567cf…`）。

## 桌面 Bots / 消息渠道直接宿主入口模块门禁（2026-12-21）

- `desktop/modules.go` 新增 `requireBotsModule()`；`SaveBotConnection`、`ListBotChannels`、`DeleteBotConnection`、`DisconnectBotChannel`、`ConnectBotChannel`、微信/飞书 `Begin*Login`/`Poll*Login`、`TestBotModel` 与 `OpenBotMemberHistory` 在 Bots 模块缺失、Team 缺失或被 `[modules] bots=false` 收窄时统一返回 `ErrDesktopModuleDisabled`，不读配置、不落盘、不发起外部登录或启动渠道后台 run；此前 `SaveBotConnection(Connect=true)` 可绕过 `ConnectBotChannel` 门禁。
- 新增 `desktop/optional_module_gates_test.go` `TestDesktopBotsModuleGatesChannelAPIs`；机器人测试夹具更新为在需要渠道能力的用例中安装 Team+Bots（`enableDesktopBotsModuleForTest` / `enableDesktopTestModules`）。聚焦测试与 `go test ./desktop -run 'TestDesktopBotsModuleGatesChannelAPIs|TestDesktopModuleSelection|TestBot|TestStartModuleBackground|TestManual' -count=1`（36.080s）通过。记录见 [evidence/desktop-bots-module-gates.md](evidence/desktop-bots-module-gates.md)。
- 限定：Windows/Linux 未运行；Bots 仍与 Team 共享身份且主体代码编译在完整宿主中。

## 桌面 Team 只读与辅助入口模块门禁（2026-12-21）

- 补齐 Team 只读/辅助直接宿主入口的统一门禁：`GetTeam`、`GetTeamSecrets`、`TeamSecretSeatForTab`、`CheckTeamSecretStorage`、`GetTeamSchedules`、`ReadTeamGroupDraft`、`ReadTeamGroupHistory`/`ReadTeamGroupDelivery`、`LocateTeamDeliveryForTab`、`GetTeamMemoryReviewStatus`、`SaveTeamMemoryPreferences`、`PickTeamDirectory`、`GetTeamUsage` 在 Team 未安装或被 `[modules] team=false` 收窄时失败关闭或不暴露视图，且不启动 Team host、不探测系统密钥库、不停止 worker；`ApplyTeamTemplate` 与组织变更继续由 `mutateTeam` 门禁。
- 扩展 `TestDesktopTeamModuleGatesDirectHostActions` 覆盖新增入口与收窄后的 `GetTeam`；`go test ./desktop -run 'Team' -count=1 -timeout=300s` 通过（20.327s）。记录见 [evidence/desktop-team-readonly-gates.md](evidence/desktop-team-readonly-gates.md)。

## 模块配置运行期收窄与后台循环门禁（2026-12-21）

- 后台循环在运行期执行模块门禁：`HeartbeatEngine.tick` 检查 Scheduler（legacy 无 App 引擎保持旧行为）；Team host 循环跳过 `h.Tick`/密钥清理恢复/日程/预设同步/inbox 通知，`tickTeamSchedules` 与 `teamMemoryReviews.run` 首行门禁且不启动 Team host；`teamPresetPending` 对已绑定 Team 座位的标签在模块收窄后拒绝前台回合，`scheduleTeamMemoryReview` 在模块收窄后不创建审查 worker；`receiveBotMessage`、Bot 适配器重连循环、输出 worker 发送前与 Bot run ticker 在 Bots 收窄后停止接收/发送并取消 run，渠道恢复循环每项启动前复检模块。
- 新增 `TestHeartbeatTickSkipsWhenSchedulerModuleNarrowed`、`TestTeamBackgroundLoopsSkipWhenTeamModuleNarrowed`、`TestBotReceiveStopsWhenBotsModuleNarrowed`、`TestBotRunningChannelStopsWhenBotsModuleNarrowed`、`TestTeamPresetPendingRejectsDisabledModuleForBoundSeat` 与 `TestTeamMemoryReviewSchedulerRejectsDisabledModule`；`go test ./desktop -run 'TestHeartbeat|TestTeam|TestBot|TestDesktopModule|TestStartModuleBackground' -count=1 -timeout=300s` 通过（29.295s），`go test ./desktop -run 'Team' -count=1 -timeout=300s` 通过（20.002s）。记录见 [evidence/background-module-narrowing.md](evidence/background-module-narrowing.md)。

## 桌面 Browser 预览创建入口模块门禁（2026-12-21）

- `CreateWorkspaceBrowserPreviewForTab` 与 `CreatePresentedBrowserPreviewForTab` 首行接入 `requireBrowserModule`，Browser 模块缺失或 `[modules] browser=false` 时返回 `ErrDesktopModuleDisabled`，不读文件、不铸造 loopback 预览 URL/令牌；清理/撤销入口保持可用。
- 扩展 `TestDesktopBrowserModuleGatesHostExecutorsAndPreview` 并更新 loopback 预览测试安装 Browser 模块；`go test ./desktop -run 'Preview|Presented' -count=1 -timeout=180s` 通过（43.345s）。记录见 [evidence/desktop-browser-preview-create-gates.md](evidence/desktop-browser-preview-create-gates.md)。
- `BrowserTeamAgentForTab` 首行接入 `requireBrowserModule` 与 `requireTeamModule`，未安装/被收窄时返回空而不暴露 Team 作用域；新增 `TestBrowserTeamAgentForTabRequiresBrowserAndTeamModules` 并更新团队真实运行时夹具安装 Browser 模块。记录见 [evidence/browser-team-agent-module-gate.md](evidence/browser-team-agent-module-gate.md)。

## 模块解析检查官方插件授权等级（2026-12-21）

- `modules.ResolveAt` 对带非空 `authorizedTier` 的官方模块记录解析插件清单并要求 `AuthorizationSatisfied()`（清单不可解析时至少覆盖 `basic`）；无效授权使模块 `Enabled=false`，不触发后台服务。
- 新增 `TestResolveDisablesModuleWithInvalidRecordedAuthorization`；`internal/modules` 与 `internal/boot` 模块解析测试通过。记录见 [evidence/module-authorization-filter.md](evidence/module-authorization-filter.md)。

## 桌面 Team 停止入口门禁顺序（2026-12-21）

- `StopTeamSeat` 与 `StopTeamGroup` 在取消 Team memory review worker 前先执行 `requireTeamModule()`；模块缺失或被 `[modules] team=false` 收窄时返回 `ErrDesktopModuleDisabled`，不修改 pending review 队列或停止运行中 review。新增 `TestStopTeamEntriesDoNotCancelReviewWorkerWhenModuleDisabled` 覆盖门禁前移，记录见 [evidence/team-stop-module-gate-order.md](evidence/team-stop-module-gate-order.md)。

## 桌面 Team host 启动入口门禁（2026-12-21）

- `startTeamHost` 首行执行 `requireTeamModule()`；Team 模块缺失或被 `[modules] team=false` 收窄时直接返回，不创建 `teamState.done/cancel` 通道、不启动 goroutine、不初始化 Team host 或触发密钥库探测。新增 `TestStartTeamHostDoesNotSpawnWorkerOrHostWhenModuleDisabled` 断言禁用时 host/cancel/done/reviews 均为空；`localTeamHost` 同样在 `ensureTeamSecretMasking()` 前统一执行 `requireTeamModule()`，新增 `TestLocalTeamHostDoesNotProbeSecretsOrCreateHostWhenModuleDisabled` 断言禁用时不创建 host 且 `releaseMasking` 仍为空；最新二进制重跑 `verify-wp09-module-process-gate.py` 仍 11/11 通过。

## 未完成 / 限制

- 可选模块实现（team/browser/scheduler/bots 的宿主集成代码）仍编译在完整桌面/CLI 宿主中并按安装状态在运行时门禁；公开 `engine`/`internal/boot`/`internal/control` 不链接这些可选模块。尚未为每个模块生成独立常驻进程或独立宿主二进制。
- 官方模块制品目前只包含声明资源与 v2 清单；v2 的可选 `runtime` 独立程序字段由插件中心支持，但模块包尚未内置运行时程序。
- 未配置正式生产签名公钥与公网发布索引；本轮使用每次生成的临时测试密钥签名，索引生成与 loopback HTTP 发现/安装已本地验证。
- 仅在 macOS arm64 验证；Linux/Windows 未运行验证。桌面模块页直接安装动作已通过既有官方插件中心桌面绑定落地（预览 planId + 确认安装），并由真实 Electron GUI + 临时签名离线模块仓库端到端验证（13/13，见上；仍非正式签名/公证包与线上公钥/索引）；桌面启动前自动检测与按 usage 安装官方模块由 WP-12 `StartupUpgrade` 接线完成（迁移后按 usage 自动安装官方模块及依赖的库/CLI 路径已通过临时签名仓库端到端验证）。
- 旧用户升级依据本地非空使用内容保持模块可用，不移动旧数据文件；后续安装对应官方模块后由 plugincenter 接管安装状态。旧版真实数据目录的格式/内容兼容仍需按 WP-12 的旧版数据演练复核。
