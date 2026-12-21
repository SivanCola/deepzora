# WP-01 代表性命令追踪

基线 `4cee6b178`。以下行号来自基线源码，用于核对第一轮归属建议；不替代逐项复核。

| 命令 | 归属建议 | 现有入口与调用链 | 判断依据 |
| --- | --- | --- | --- |
| `StartTurnForTab` | general → engine | `desktop/turn_runtime_api.go:55` 校验提交身份，查 `control.Controller` 的提交回执（:59-68），经 `a.submitToTabResult` 提交（:70），返回 `TurnStartView`（:105-110）。 | 回合提交与回执是通用引擎职责；桌面层只做会话绑定与视图映射。 |
| `ReadFileForTab` | general → engine | `desktop/workspace_browser.go:374` 做路径归属校验（`tabPathAndBase`、`canonicalPathWithin`，:375-384），再调用 `a.readFilePathForTab`（:388）。 | 文件读取属于通用能力；符号链接越界由桌面入口与引擎两侧共同防护，迁移时不能只搬 UI。 |
| `RunShellForTab` | general → engine | `desktop/tab_turn_commands.go:44` 先 `beginTabTurn` 取得准入（:45），再 `ctrl.RunShell(command)`（:54）。 | 方案明确命令执行属于通用能力；关闭编程模块但保留命令权限时该入口仍可用。 |
| `GitBranches` | coding → module:coding | `desktop/workspace_changes.go:601` → `a.workspaceRepoForTab("")`（:602）→ `workspaceLocalBranches(repo)`（:606）。 | Git 工作流归编程模块；关闭模块后应由模块工具下线实现移除，而不是依赖 UI 隐藏。 |
| `ListBotChannels` | bot-channels → module:bot-channels | `desktop/bot_channels.go:75` 读取 `a.botStore().Read()`（:76），再拼装成员与模型目录（:81-86）。 | 消息渠道是可按需安装的官方模块，且依赖团队成员管理。 |
| `HeartbeatListTasks` | scheduler → module:scheduler | `desktop/heartbeat.go:603` 直接委托 `a.heartbeat.ListTasks()`（:607）；`App.heartbeat` 在启动时由 `newHeartbeatEngine` 建立（`desktop/app.go:251,346`）。 | 普通定时任务独立于团队模块；未安装模块时不应创建该引擎。 |
| `CheckUpdate` | platform-adapter → host:desktop | `desktop/updater_app.go:88` 检查编译开关与渠道，识别安装形态（:96），请求更新清单并返回 `UpdateInfo`（:118-140）。 | 更新器属于宿主平台能力，Rust 原生端需要按平台替换；签名与更新清单契约见 WP-13。 |

## 追踪中发现的迁移注意点

- 桌面 `App` 方法普遍同时做“会话/标签绑定”和“引擎调用”。拆引擎时，标签到 `Controller` 的映射（如 `tabAndCtrlByID`、`beginTabTurn`）需要明确的归属，不能把整个 `App` 当薄壳删除。
- 同一能力存在 `ForTab` / `ForTarget` 与无后缀三套入口（如 `ListDir`、`ReadFile`、`ListBotChannels`）。迁移时需要保留旧入口语义，或由旧壳适配层继续提供。
- 更新器、壳文件、文件对话框等 93 条 `platform-adapter` 条目是 Rust 端必须逐项接管的宿主能力；其中发布制品/CI 的 32 条不是运行时接口，应转成发布清单，而不是移植代码。
