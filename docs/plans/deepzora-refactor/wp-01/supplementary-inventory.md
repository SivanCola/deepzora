# WP-01 补充清单（事件、宿主反向调用、后台任务、文件格式与更新路径）

生成时间：2026-12-20。依据当前工作树源码与 `docs/desktop-contract/inventory.json`（671 条）整理；仅记录现有行为与入口，不代表 WP-05 权限设计或最终 Rust 宿主契约。宿主/服务协议权威定义见 [DESKTOP_HOST_PROTOCOL.md](../../../DESKTOP_HOST_PROTOCOL.md)（中文版 [DESKTOP_HOST_PROTOCOL.zh-CN.md](../../../DESKTOP_HOST_PROTOCOL.zh-CN.md)）。

## 1. 事件参数（服务 → 壳 → 渲染器）

传输层统一封装为 `desktop/event`：`{seq, generation, name, args}`；`args` 保留原事件桥的可变参数（多数为 1 个 payload）。`generation` 为服务进程运行代；旧代事件被前端丢弃。盘点中的 Go 事件：

| 事件 | 参数 / payload | 触发/来源 | 前端消费 |
| --- | --- | --- | --- |
| `InboxChanged` | `{tabId, sessionPath, revision}`（`sessionPath` 可用于拒绝过期会话作用域） | `desktop/tabs_inbox_events.go:13` `tabEventSink.InboxChanged` | `desktop/frontend/src/lib/inboxEvents.ts:12` |
| `history-index:changed-v1` | `{revision, indexed, total, pending, roots[], reason}` | `desktop/history_catalog.go:70-85` 目录观察者 | `desktop/frontend/src/lib/useHistoryCatalog.ts:125` |
| `project-tree:changed` | 无 payload（触发旧树刷新） | `desktop/project_tree_runtime.go:201` | 项目树刷新订阅方 |
| `project-tree:changed-v2` | `{revision, roots[], reason}` | `desktop/session_catalog.go:258` | `desktop/frontend/src/lib/sessionCatalogBridge.ts:8` |
| `project-tree:runtime-changed` | `{revision, topics[]}`（`ProjectTreeRuntimeSnapshot`） | `desktop/project_tree_runtime.go:221` | `desktop/frontend/src/lib/projectTreeRuntime.ts:194` |
| `runtime-state:changed` | `RuntimeStateProjection` 快照（epoch/revision/tabs/topics 等运行时投影） | `desktop/project_tree_runtime.go:222` | `desktop/frontend/src/lib/runtimeStateSync.ts:63` |
| `runtime:rebuilt` | `(tabId, epoch)` 两个可变参数 | `desktop/tabs.go:1300` 控制器重建/重放前 | 运行时重建恢复路径 |
| `session_export_progress` | `{exportId, title, phase, records, pages}`（phase 如 `preparing`/`reading` 等） | `desktop/session_export.go:143` | 导出进度界面 |
| `team:changed` | 无 payload | `desktop/team_host.go:147` | `desktop/frontend/src/lib/useTeam.ts:29` |
| `updater:progress` | `{requestId, version, channel, phase, received, total, err?}`；phase 含 `downloading｜verifying｜authorizing｜installing｜relaunching｜done｜cancelled｜error`（见 `desktop/updater.go:163-171`） | `desktop/updater_app.go:462` `emitProgress` | 更新界面 |

盘点中的前端事件订阅（有的同时也在 Go 事件表出现）：

| 事件 | 参数 / 语义 | 订阅位置 |
| --- | --- | --- |
| `InboxChanged` | `{tabId, sessionPath?, revision?}` | `desktop/frontend/src/lib/inboxEvents.ts:12` |
| `app:open-settings` | 无 payload；关闭临时浮层并切到最近设置目标 | `desktop/frontend/src/app-runtime/useNativeSettingsEvent.ts:13` |
| `config:load-warnings` | `{warnings, revision}`（非法/空则忽略） | `desktop/frontend/src/lib/useConfigLoadWarnings.ts:46` |
| `desktop:resync` | 触发重新拉取运行时/事件状态（断开或恢复后重同步） | `desktop/frontend/src/lib/controllerEventRecovery.ts:32` |
| `desktop:shell-status` | `{trayState: ready｜unavailable｜probing, backgroundCloseAvailable, reason?}` | `desktop/frontend/src/components/DesktopCloseBehaviorHint.tsx:29` |
| `history-index:changed-v1` | 同 Go payload | `desktop/frontend/src/lib/useHistoryCatalog.ts:125` |
| `project-tree:changed-v2` | 同 Go payload | `desktop/frontend/src/lib/sessionCatalogBridge.ts:8` |
| `project-tree:runtime-changed` | `{revision, topics[]}` | `desktop/frontend/src/lib/projectTreeRuntime.ts:194` |
| `runtime-state:changed` | 运行时投影快照 | `desktop/frontend/src/lib/runtimeStateSync.ts:63` |
| `session_deleted` | 会话删除通知（清理草稿/编辑状态） | `desktop/frontend/src/app-runtime/useSessionComposerLifecycle.ts:57` |
| `team:changed` | 无 payload | `desktop/frontend/src/lib/useTeam.ts:29` |

壳→服务的主机事件经 `desktop/hostEvent`：`tray.open`、`tray.quit`、`secondInstance`（payload 为原始 argv）、`menu.showWindow`、`browser.takeover`（`{tabId, epoch, reason}`）。详见协议文档“Lifecycle requests”“Events”与“Native host calls”章节。

## 2. 宿主反向调用（服务 → 壳 / 扩展宿主）

服务通过 `host/*` 反向 JSON-RPC 请求壳提供原生能力；权威参数/结果表见 [DESKTOP_HOST_PROTOCOL.md](../../../DESKTOP_HOST_PROTOCOL.md) 第 235-287 行。按能力族汇总：

| 能力族 | 方法 | Go 调用位置 / 约束 |
| --- | --- | --- |
| 窗口/应用 | `host/window.show`、`hide`、`maximise`、`unmaximise`、`minimise`、`unminimise`、`toggleMaximise`、`center`、`isMaximised`、`isMinimised`、`setPosition`、`setTitle`；`host/app.hide`、`app.quit`、`app.relaunch`；`host/devtools.toggle` | `desktop/native_host_rpc.go:96-199`、`desktop/host_shell.go:156-166`；`app.relaunch` 带 `{args, execPath?}` |
| 屏幕/对话框 | `host/screen.list`、`host/dialog.openDirectory`、`openFile`、`saveFile`、`message` | `desktop/native_host_rpc.go:144-189`；对话框只返回路径/按钮，不返回文件内容 |
| 外部打开 | `host/shell.openExternal` | `desktop/native_host_rpc.go:193`；仅允许 `http:`/`https:`/`mailto:` |
| 托盘 | `host/tray.ensure`、`host/tray.destroy` | `desktop/host_shell.go:67,102,116`；标签由 `trayLabels(locale)` 生成 |
| 团队密钥 | `host/team.key`（`{action, data}`） | `desktop/team_secret_protection.go:29`；经壳获取/解密团队密钥材料 |
| 浏览器控制 | `host/browser.capabilities`、`preview.remember`、`exportDiagnostics`、`grant`、`revoke`、`cancel`、`tabs.list`、`tabs.open`、`tabs.navigate`、`tabs.close`、`snapshot`、`screenshot`、`downloads`、`act` | `desktop/browser_capabilities.go:11-55`、`desktop/browser_executor.go:297-642`、`desktop/browser_diagnostic_export.go:69`；错误码与 grant 校验由宿主协议定义 |
| 扩展 sidecar 宿主方法 | `host/ui/publish`、`host/ui/request`、`host/content/read` | `internal/extension/protocol/registry.go:33-37`；扩展进程到宿主的 JSON-RPC，不是桌面壳 `host/*` |

壳→服务的生命周期/业务请求同样属于双向契约：`desktop/hello`（握手/版本/摘要/实例身份）、`start`、`domReady`、`rendererAttached`、`beforeClose`、`shutdown`、`shutdownStatus`、`hostEvent`、`browserControl`，以及 566 条业务命令（见 `inventory.json` 与协议文档“Business commands”）。

## 3. 后台任务

| 后台任务 | 启动/调度 | 持久化/状态 | 停用/退出约束 |
| --- | --- | --- | --- |
| 桌面/Web 服务进程 | `deepzora-desktop --host-rpc` 或 `deepzora web`；单实例锁 `primary.lock`/`service.lock` | 临时诊断、配置与会话存储 | `desktop/shutdown` 协调退出；Web 第二实例在 200ms 锁超时后拒绝 |
| 心跳定时任务 | `HeartbeatEngine.Start()` 启动 goroutine，`loop`/`tick` 按 `heartbeat-tasks.json` 配置调度；受 `scheduler` 模块门禁 | `heartbeat-tasks.json`（含任务/上次运行）、`heartbeat-tasks.runs.json` sidecar | `Stop()` 停止；任务创建/更新主题走引擎回合；模块禁用时不调度 |
| 团队排程与投递 | `App.tickTeamSchedules` 与 `team_host.go` 团队运行时；会话语义绑定团队座位；团队投递使用工作区租约/冲突恢复 | 团队名单/密钥/排程状态与工作区租约；`team:changed` 事件 | `Close`/`CloseIdle`/`CloseRebound` 关闭空闲/重绑运行时；模块停用不启动后台服务 |
| 消息渠道（飞书/微信） | `bot_lifecycle.startSavedBotLocked` 为已保存连接启动 `runBotChannel`；登录流程由 `BeginFeishuBotLogin`/`BeginWeixinBotLogin` 发起 | `bot-channels/connections.json`（0600，含连接凭据）及成员迁移备份 | 删除连接/停用 `bot-channels` 模块或关闭服务时取消运行；仅恢复原先启用的连接 |
| 内置浏览器执行与宿主标签 | `browser_executor.go` 通过 `host/browser.*` grant 操作宿主标签/快照/截图/下载；`browserControl` 开关在会话构建时读取 | 宿主侧浏览器状态、`operations-v1.json` 操作账本、`preview.remember` 记录 | `browser` 模块禁用时不请求 provider/不启动外部 Chrome；关闭时 revoke/cancel grant |
| 更新下载/安装助手 | `ApplyUpdateRequest` 单所有者事务：下载→验签/SHA-256→缓存→安装→重启；`AbandonPendingUpdate` 恢复卡住的待提交更新 | 缓存目录 `downloaded.json` 与缓存制品；更新暂存/健康探测标记 | 失败/授权取消不破坏已验证缓存；重启前按平台校验安装包/签名 |
| 历史搜索索引 | 历史目录观察者/索引器维护快照并发布 `history-index:changed-v1` | 实例私有历史索引目录（SDK/实例模式必须私有目录，缺失时返回不可用而非共享进程索引） | 服务关闭清理索引；错误以 status/事件暴露 |
| 会话导出任务 | `BeginSessionExportForTarget` 创建 job 并异步准备；`session_export_progress` 报告阶段 | 导出目标目录、导出批次 `.deepzora-export-batch-*` 的 `publication.json` 与发布锁 | 取消/退出中断后下次发布恢复批次；已存在目标拒绝覆盖 |
| 读取快照溢出 | `read_snapshot_store.go` 在大快照超预算时将行溢出到临时 SQLite | 临时目录 `deepzora-read-*` 下 `rows.sqlite`（单连接，`journal_mode=OFF`，页上限 16384） | 快照释放/关闭时删除临时目录与数据库 |
| 标签回合与后台运行 | 每个打开/分离标签的控制器回合；`runGuarded` 保证单回合执行；`ActiveWorkForTab`/`BackgroundRuntimes` 暴露运行中工作 | 会话存储、checkpoint、待审批 inbox | 关闭/分离标签把运行中工作转入后台运行时；重建前检查活动工作与租约 |
| 插件/MCP 进程与扩展 sidecar | 插件宿主/扩展 sidecar 按能力发现/面板请求启动，`Host` 共享连接并按引用计数/会话关闭 | 插件状态 `plugin-packages.json`、schema/启动统计缓存 | 模块/插件停用或宿主关闭时关闭进程；不存在可选模块时不启动后台进程 |

## 4. 持久化文件格式（盘点 16 条）

| 文件/名称 | 位置与格式 | 写入/恢复行为 | 目标归属 |
| --- | --- | --- | --- |
| `.deepzora-export-publication.lock` | 导出目标父目录下的文件锁（`filelock.Acquire`） | 发布批次前先恢复未完成批次，再拒绝覆盖已存在目标 | host:desktop（编码/导出） |
| `connections.pre-members.json` | `bot-channels/` 下 0600 JSON 备份 | 仅在存在缺少 `MemberID` 的旧连接时以 `O_CREATE|O_EXCL` 写入一次，迁移成员身份前保留原始条目 | module:bot-channels（旧版迁移） |
| `desktop-window.json` | 用户记忆目录 JSON 窗口几何（正常态矩形/最大化；`position` 可含负坐标） | 缺失/损坏/越界回退不恢复位置；保存正常态矩形与最大化标志分离；旧版超大矩形拟合 | host:desktop |
| `desktop-zoom.json` | 用户记忆目录 JSON `{zoomFactor}` | Hello 握手读取设置窗口缩放；缺失/损坏回退 1.0 | host:desktop |
| `downloaded.json` | 更新缓存目录 JSON 缓存元数据（版本/渠道/平台/类型/大小/SHA-256/路径；deb 含签名路径） | 原子写入；缓存复用前重新校验大小/摘要/签名；deb 缺签名拒绝复用 | host:desktop（更新器） |
| `fork-operations.json` | 用户记忆目录 JSON `{schemaVersion, operations[]}` | schema 不支持报错；记录 fork 边界/状态/子会话以恢复操作 | engine/host 会话操作 |
| `heartbeat-tasks.json` | 用户记忆目录 JSON `{schemaVersion: 2, revision, tasks[]}`（旧 v1 缺字段兼容读取） | 不覆盖更高 schema 版本；任务含间隔/启用/工作区/审批模式/时间窗/运行历史（历史上限 20） | module:scheduler |
| `heartbeat-tasks.runs.json` | 同目录 JSON sidecar `{schemaVersion, revision, runs, previous}` | 保留上一代供崩溃恢复；schema 不匹配报错；减少配置中历史体积 | module:scheduler |
| `mcp-registry-v0.1.json` | `CacheDir()` 下 JSON marketplace 缓存 | 可重建缓存，非用户数据；条目含名称/版本/传输/命令/参数/URL/可安装原因 | engine（能力市场缓存） |
| `operations-v1.json` | 用户记忆目录 `browser/` 下浏览器操作账本 | 内存账本缺失时只读诊断回退；受读取预算限制，损坏/超预算按不可用报告 | module:browser |
| `pinned-context.json` | `desktop-sessions-v5/by-id/<id>/pinned-context.json` JSON | 恢复标签固定文件上下文；损坏/缺失回退空列表 | engine/host 会话状态 |
| `primary.lock` | 用户记忆目录 `diagnostics/` 下锁文件（`filelock.TryAcquire`） | 仅一个服务进程拥有生命周期诊断/遥测所有权 | host:desktop |
| `publication.json` | 导出批次 `.deepzora-export-batch-*` 内 JSON `{targets[], complete}` | 发布前检查；未完成批次在下次发布时恢复/清理；格式非法报错 | host:desktop（导出恢复） |
| `review.json` | 桌面团队存储 `memory/review.json` JSON `{SchemaVersion:1, Epoch, Sessions, Groups, Status}` | schema 更新版本拒绝（`ErrNewerSchema`）；epoch 不一致重置；记录团队记忆审阅位置/状态 | module:team |
| `rows.sqlite` | 临时目录 `deepzora-read-*` 下 SQLite 表 `rows(n INTEGER PRIMARY KEY, body BLOB NOT NULL)` | 仅作读取快照溢出，单连接、`journal_mode=OFF`、`max_page_count=16384`；释放时删除 | engine（临时快照） |
| `service.lock` | 桌面配置目录下 Web 单实例锁 | `deepzora web` 200ms 内拿不到锁即拒绝启动，阻止同一 home 双 Web 服务 | host:desktop |

## 5. 更新路径

1. **检查（只读）**：`CheckUpdate(channel)` 经 `fetchManifest` 获取渠道清单，校验渠道、版本、安装布局与命名资产（`validateDesktopManifest`/`validateManifestAsset`：资产 URL 前缀、`sha256` 64 位十六进制、size 大于 0、`sig == url + ".minisig"`）；按当前安装画像 `evaluateWithProfileForChannel` 生成 `UpdateInfo`（`available/installMode: portable｜deb｜manual`）。不可自更新的安装模式转为人工下载页（`requireManualUpdate` / 打开 downloadPage），不写入更新缓存。
2. **应用（单事务）**：`ApplyUpdateRequest(channel, expectedVersion, requestID)` 先取得 `beginUpdaterOperation` 单所有者并校验请求参数，随后：
   - 协调上一次未完成更新（`reconcilePendingUpdateForRequest`）：必要时完成健康检查/试用期提交；无法安全完成则报错，由 `AbandonPendingUpdate` 显式放弃/回滚，避免覆盖正在使用的安装；
   - 下载并校验（`downloadUpdateRequest`/`downloadVerify`）：流式发出 `downloading` 进度，校验大小、签名与 SHA-256（`update.Verify` 使用嵌入公钥；允许镜像回退但每个来源都必须验签/摘要一致）；保存 `downloaded.json` 与制品（deb 必须带签名，0600）；
   - 安装（`installUpdateRequest`）：重新读取已校验缓存并再次确认渠道/版本/画像/制品类型与缓存匹配；Linux deb 走 `applyDebLinux`（`authorizing` Polkit 提示，取消返回 `cancelled` 并保留缓存，助手内部再次校验签名后 apt 安装，`installing` → `done`）；portable 按平台 `applyWindowsFile` / `applyMac`（校验 macOS 代码签名）/ `applyLinuxVersioned` 安装；最后发出 `relaunching` 并重启桌面。
3. **恢复与失败**：`AbandonPendingUpdate` 仅在存在未完成更新时动作：先尝试提交健康的 pending/试用目标，否则由 `repair.AbandonPendingUpdate` 取消或回滚。更新失败不产生跨重启的“半安装”用户数据；安装包/缓存校验失败返回错误并保留原版本。
4. **与数据迁移的关系**：更新器负责制品/安装布局/进程重启；旧版用户数据目录的复制式迁移、阶段续跑与旧版兼容回退由 WP-12 `internal/migration`/`deepzora-migrate` 负责（见 `docs/plans/deepzora-refactor/wp-12/README.md`）。两者都遵循失败保留源数据、停止旧写者后再接管的原则。

## 6. 与盘点/分类表的关系

- 本表补充的是盘点 JSON 中事件参数、`host/*` 反向调用、后台任务、持久化格式与更新状态机的细目；`inventory-classification.csv` 仍以 671 条盘点为行集并标注 `review_state=proposed`。
- 后台任务与文件格式的最终 Rust 宿主/模块归属仍需在 WP-09/11/13 迁移时逐项复核；本表不替代 CSV 的人工签字。
