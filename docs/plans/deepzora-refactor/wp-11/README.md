# WP-11 迁移 Rust 桌面工作台

状态：契约类型、状态回放、Rune 工作台各使用路径与 host-client 协议回放已完成阶段验证；真实窗口接入 Go 宿主 RPC、内嵌浏览器、替换 Electron 与三平台验收尚未完成。

## 已完成

- 在现有宿主契约生成器中新增 Rust 代码生成：
  - `desktop/internal/hostrpc/rust.go` 生成确定性 Rust 类型文件，包含 `PROTOCOL_VERSION`、`CONTRACT_DIGEST`、`EVENTS`、`COMMAND_NAMES` 与全部契约 DTO 的 serde 结构体（JSON 字段名用 rename 保留，可选字段映射 Option 并跳过 None）。
  - `host_rpc.go` 的 `-emit-contract` 同时输出 `desktop/frontend/src/generated/hostContract.generated.rs`，保持私有宿主协议为唯一事实源。
  - `TestHostContractGeneratedFilesAreCurrent` 将 Rust 生成文件纳入一致性检查：手改或漂移会被拒绝。
- 新增 Rust crate `desktop-rust/contract`（`deepzora-host-contract`）：
  - 直接 `include!` 生成的契约类型，供后续 Rune 桌面/ WASM 工作台共享。
  - 使用锁定工具链 Rust 1.99.1 与 serde/serde_json，`cargo test -p deepzora-host-contract` 通过 3 项测试：协议版本/摘要/事件/命令常量、`BillingValuation` JSON 往返、录制面板事件 `desktop-rust/contract/tests/fixtures/event_panel.json` 回放为 `EventwireEvent`（校验 extension panel、items、actions）。
- 工作区 `desktop-rust/Cargo.toml` 加入 `contract` 成员，`Cargo.lock` 记录 serde/serde_json 依赖。

## 验证结果（2026-12-18，macOS arm64）

- `go test ./desktop -run TestHostContractGeneratedFilesAreCurrent -count=1` 通过。
- `cd desktop-rust && CARGO_NET_OFFLINE=true cargo test -p deepzora-host-contract` 通过（3 passed）。
- 证据：`evidence/desktop-contract-test.txt`、`evidence/rust-contract-test.txt`。

- 新增 `desktop-rust/workbench` crate（`deepzora-workbench-state`）：
  - 以生成的 Rust 契约类型回放 `EventwireEvent`：按会话隔离消息、流式文本合并、审批请求与 `Decision` 意图、扩展面板代际拒绝与分组状态、草稿保存/提交/恢复、选中项与过期序号事件丢弃。
  - 实现 3 页×32 条驻留上限的 `HistoryWindow`：小幅上滑停止跟随、向前翻页保持阅读锚点、向后翻页回收旧页、回到尾部恢复跟随。
  - `cargo test -p deepzora-workbench-state` 通过 5 项集成测试（`tests/history.rs` 2 项、`tests/replay.rs` 3 项）。

- 新增 `desktop-rust/workbench-ui` Rune 界面 crate（`deepzora-workbench-ui`）：
  - 第一条使用路径（会话、草稿、审批）已落地：会话栏切换与每会话草稿保持、消息/Markdown 渲染、审批 Allow once/Allow session/Deny 按钮记录主机意图并清理挂起提示、扩展面板编号列表与声明 action 触发、发送队列化。
  - 差异、终端、设置路径已接入同一 Rune 工作台：文件差异选择与增删行展示、终端标签/输出/清空、模型/审批模式/主题设置切换并记录草稿修订号。
- 插件页、通知中心、更新器、托盘与崩溃恢复入口已接入 Rune 工作台：插件权限/启停请求、更新检查/安装请求、通知未读计数/单条忽略/全部已读、托盘显隐、崩溃恢复提示与恢复/丢弃动作。
- 10 项 Rune Runtime 交互测试通过（`cargo test -p deepzora-workbench-ui`）：审批三分支、会话切换草稿隔离、发送清空草稿、面板 Apply 使用声明动作、差异/终端/设置路径交互、插件/更新/通知/托盘/崩溃恢复路径交互、停止运行中回合、工具卡片渲染、回合失败与取消通知、本地 New session 按钮要求连接服务。状态层新增 `reset_session`（清空转录/草稿/选择并激活新会话）与 Web 客户端 `parse_runtime_target_for_tab`（按精确 tabId 选开放运行时）单测。

- 新增 `desktop-rust/host-client` crate（`deepzora-host-client`）：
  - 生成契约驱动的 hello 请求参数、握手结果校验（protocolVersion/contractDigest 不一致拒绝）。
  - NDJSON 宿主帧解析：`desktop/event` 顺序校验与事件录制、`host/*` 反向请求排队（保留 id/method/params）、响应/错误帧记录。
  - 录制帧回放 fixture `tests/fixtures/host_frames.jsonl` 覆盖 hello 结果、desktop/event、host/window.show、host/dialog.openFile、host/tray.ensure；回放 2 项通过。
  - 新增 Web 协议解析单测 12 项：ready 版本/摘要校验、帧解析、工作区/会话/历史分页、差异/设置/终端/插件/更新响应形状与命令 ID 分配；host-client 共 14 项测试通过。
- 新增 Rust `live_host` 示例与 `scripts/verify-wp11-live-host-rpc.py`：构建真实 Go `./desktop/cmd/desktop` 并以 `--host-rpc` 启动，Rust host-client 通过 stdio JSON-RPC 完成 `desktop/hello` 契约握手（protocol 11 / 生成摘要一致）、`desktop/invoke Version` 调用与 `desktop/shutdown user_quit` 完整退出；12 项检查通过，证据在 `evidence/live-host-rpc/`。
  - 同时修复 `Frame` 序列化省略空 `result`/`error` 字段（严格 JSON-RPC 要求请求帧不带响应字段）。

## 原生 Rune 工作台 headless 快照

- 新增 `desktop-rust/workbench-ui/examples/workbench_snap.rs` 与 `scripts/verify-wp11-workbench-native.py`：以锁定工具链离线运行 `cargo run -p deepzora-workbench-ui --example workbench_snap -- --snap <png>`，原生 Rune 输出 960×760 @2x 快照（PNG 1920×1520，65,229 字节）。
- 画面包含 Deepzora Workbench 标题、Ready/Tray on、Chat/Diff/Terminal/Settings/Plugins/Updates/Inbox(2) 标签、恢复草稿横幅与 Recover/Discard、输入框与 Send；Rune 日志 `1 frames … gpu init 71.0 ms, first frame 69.91 ms, 168 instances`（单帧 headless 探针数据，不作为性能验收）。
- 验证脚本 5 项断言通过（退出 0、PNG 生成且 >10KB、1920×1520、日志记录帧/gpu init、无错误/panic）；证据在 `evidence/workbench-native/`（`result.json`、`workbench-native.png`、`cargo-run.log`）。

## 原生工作台接入真实 host RPC

- 桌面契约新增只读 `Modules` 命令（coding/browser/team/scheduler/bots 的 installed/enabled/source），安装模块能力可通过 `desktop/invoke Modules` 单独协商，不改变基础握手摘要；共享 Rune 工作台 Plugins 页已渲染协商出的模块状态列表，Rust 侧模块启用/卸载动作仍待。

- 新增 `desktop-rust/workbench-ui/examples/workbench_host.rs`：原生 Rune 工作台启动真实 Go `desktop --host-rpc`，完成 hello 契约握手、`desktop/start` 与 `desktop/invoke Version`，再经真实 `desktop/invoke GetWorkspaceSnapshot` 与 `ListSessions` 通过共享 host-client 解析器投影工作区标题/会话 ID/会话标题并注入 `UiState.workspace_summary`（`Workspace · 0 session(s)`），经真实 `desktop/invoke CheckUpdate("stable")` 通过 `parse_update_info` 投影更新状态（`current=dev`、`channel=stable`、`available=false`、`status=up-to-date`），经真实 `desktop/invoke Plugins` 读取预置插件（`wp11-native-plugin` 2.0.0 / skills 1 / enabled），并经 `desktop/invoke Settings` 读取预置配置（`wp11/model`、`workspace-write`、`dark` 与模型候选），再调用 `SetDefaultToolApprovalMode("danger-full-access")` 与 `SetDesktopAppearance("light", "")` 写回临时 `config.toml` 并重读 `Settings`，把真实版本、工作区、插件与更新后的设置状态写入共享 `UiState`（切到 Plugins 页）后渲染 `--snap`，同时记录宿主发送的真实 `desktop/event`（`history-index:changed-v1`，序号递增且带 runtimeGeneration），最后发起 `desktop/shutdown user_quit` 并等待进程退出；void 命令缺失 `result` 字段时按 JSON-RPC `null` 处理。
- 新增 `scripts/verify-wp11-workbench-host.py`：真实 Go host 构建、Rust 示例构建、hello 协议版本/摘要、运行时代号、`Version == dev`、`GetWorkspaceSnapshot` 返回 `workspaces` 数组且 `ListSessions` 返回空数组、解析后 `Workspace · 0 session(s)` 与 Rune UI 工作区摘要一致、`CheckUpdate` 返回 `current=dev`/`channel=stable`/`available=false` 且 Rune UI 更新器状态为 `up-to-date`、`Plugins` 返回预置插件 `wp11-native-plugin` 2.0.0 / skills 1 / enabled、`Modules` 返回 5 个模块且 UI 状态一致（coding builtin 启用、其余 missing）、`Settings` 返回预置模型/审批模式/主题/指纹/模型候选、写回后 `Settings` 返回 `danger-full-access`/`light` 且 `config.toml` 持久化这两项、至少收到 2 条序号递增且 generation 匹配的 `history-index:changed-v1` 宿主事件、UI 状态含 `Connected · Deepzora dev` 且注入插件、工作区摘要与更新后的设置状态（Plugins 页、1 个插件、capabilities `skills 1`、`wp11/model`、`danger-full-access`、`light`、`loadedFromService`）、shutdown completed、host exit 0、stderr 无 ERROR/panic、Rune 帧日志、环境未改动，以及 1920×1520（2x）PNG 快照全部 25 项断言通过。
- 证据：[evidence/workbench-host/result.json](evidence/workbench-host/result.json)、[workbench-host.png](evidence/workbench-host/workbench-host.png)、[workbench-host-summary.json](evidence/workbench-host/workbench-host-summary.json)、`rust-example-stdout.txt` / `rust-example-stderr.txt` / `verify.log`。
- 2026-12-20 复跑 `python3 scripts/verify-wp11-workbench-host.py`：真实 Go host 与 Rust 示例重新构建、调用 `Modules` 并把 5 个模块状态注入共享 Rune Plugins 页渲染，25 项断言全部通过，证据已刷新。
- 当前接通的是握手、`Version` 调用与渲染状态注入；完整宿主事件流、用户输入/审批回写、真实窗口交互、内嵌浏览器与模块安装能力协商仍待后续。
- `cargo test --workspace --offline`（Makefile `workbench-rust-test`）通过 48 项：contract 3、host-client 19（13 Web 含 `parse_modules` +4 host_calls+2 replay）、workbench-state 6（2 history+4 replay）、workbench-ui 11、ui-probe 9；按 crate 证据已刷新至 `evidence/rust-*.txt`。

## 原生工作台真实回合与审批回写（2026-12-20）

- 新增 Rust 示例 `desktop-rust/workbench-ui/examples/workbench_turn.rs`：对真实 Go `--host-rpc` 进程完成 hello/`desktop/start`/`desktop/domReady`、`BeginManualSessionCreation` 建会话、`SetActiveTab`，经 `SubmitToTabWithID` 提交两轮真实对话；每轮轮询 `PendingPromptIdentitiesForTab` 获取 `promptId`/`turnId`/`runtimeEpoch`/`kind` 并经 `ResolvePromptForTab` 回写审批（第一轮允许一次写入，第二轮拒绝写入），随后轮询 `ReadSessionHistory` 与 `ListTabs` 确认回复与回合结束。
- 示例读取真实 `desktop/event` 的 `agent:event` 载荷，反序列化为契约 `EventwireEvent` 并投影进共享 `WorkbenchState`：真实事件覆盖 `turn_started`/`user_message`/`approval_request`/`prompt_answered`/`tool_dispatch`/`tool_result`/`turn_done` 与 `text`，无解析错误；生成的 Rune 快照展示真实会话消息、允许写入的 `write_file` 完成卡片和拒绝写入的 blocked 卡片，且已清除默认演示崩溃恢复横幅。
- 新增 `scripts/verify-wp11-workbench-turn.py`：本地 SSE mock provider 对两轮分别发出 `write_file` 工具调用；验证 4 次模型请求、第一轮 `summary.md` 字节精确且源文件不动、第二轮 `denied.md` 不存在、两次审批身份与答案、真实事件投影、宿主事件流序号递增、`host/*` 反向请求按契约响应、`Modules` 返回 coding builtin 与其他可选模块 missing 的只读协商结果、shutdown 与 PNG 1920×1520，24 项断言全部通过。
- 证据：[evidence/workbench-turn/result.json](evidence/workbench-turn/result.json)、[workbench-turn.png](evidence/workbench-turn/workbench-turn.png)（152,248 字节，sha256 `fe31b0d4…`）、`workbench-turn-summary.json`、`model-requests.json`。
- `host-client` 新增 `host_calls` 分发器：按 Electron 响应表处理窗口显示/隐藏/最大化/最小化/还原、最大化状态查询、屏幕列表、对话框（无头 shell 视为取消）、外部 URL 协议白名单、应用退出/重启、托盘（返回 `ready:false` 与 `native_tray_unavailable`）及未知方法 JSON-RPC `-32601`；`workbench_turn` 已把 `host/window.show`/`host/window.unminimise` 等真实反向请求路由到该分发器并验证响应为 `{}`。当前不执行真实平台窗口、对话框、托盘副作用；真实 Rune 窗口的实时输入循环与内嵌浏览器仍待；模块只读能力协商已通过 `Modules` 验证，模块管理/安装/启停动作与独立进程分发仍待。

## 共享工作台官方模块管理动作与真实 host 验证（2026-12-20）

- 共享 Rune 工作台 `plugins_view` 为 `plugincenter:` 来源且已安装的官方模块渲染 `Disable`/`Enable`、`Uninstall`/`Confirm uninstall` 与 `Cancel` 按钮；`toggle_module` 调用真实 `SetPluginEnabled(moduleId, enabled)`，`remove_module` 采用两步确认后调用真实 `RemovePlugin(moduleId)`，仅 `plugincenter:` 来源可操作，预装 coding/legacy/missing 只读；Web 桥接新增 `webRemovePlugin`/`web_bridge::remove_plugin` 与模块启停/卸载回复处理，成功后同时刷新 `Plugins()` 与 `Modules()`，失败显示错误状态。
- 共享 Web 工作台模块行改为卡片内独立操作栏布局，避免状态文本与多按钮在 960px 视口溢出；Rust UI 单测新增 `official_module_actions_toggle_and_confirm_uninstall`（按钮渲染、启停本地意图、首次 Uninstall 仅进入确认、Cancel 清除、第二次点击卸载、builtin 只读）。
- `workbench_host` 测试夹具新增预置官方模块 `browser`（`plugin-packages.json` 来源 `plugincenter:official/browser` + `plugin-center.lock.json` 条目），示例通过真实 `desktop/invoke` 依次调用 `Modules` → `SetPluginEnabled("browser", false)` → `Modules` → `RemovePlugin("browser")` → `Modules`；`scripts/verify-wp11-workbench-host.py` 现 27 项断言通过，校验禁用后 `Modules` 返回 `installed:true, enabled:false`、卸载后返回 `missing`、最终 `plugin-packages.json` 移除 browser、`plugin-center.lock.json` 写入 `removed: ["official/browser"]`，并保留预置原生插件断言与 1920×1520 Rune 快照（证据 `evidence/workbench-host/` 已刷新）。
- 共享 WASM 同步重建；WP-14 四引擎与静态 smoke 证据刷新，见 WP-14 文档。
- 2026-12-21 复跑 `python3 scripts/verify-wp11-workbench-host.py --evidence docs/plans/deepzora-refactor/wp-11/evidence/workbench-host`（评估提交 `48e492cd8`）：27/27 断言通过，快照 159,311 字节、SHA-256 `c6542bc3b00b77370f1891fbba845f19db643a684abc2679e8e7f9369d237aec`、runtimeGeneration `g-90a6bd2bbbb5d7a8`，证据已刷新。
- 2026-12-21 共享 `deepzora-workbench-state` 修复真实扩展事件归属：`WorkbenchState.apply_event` 在顶层 `sessionId` 缺失时回退扩展载荷的 `sessionId`，并新增 Rust 回放测试；`workbench_organizer` 示例进一步按真实宿主事件的顶层 `tabId` 将会话绑定到实际项目会话（宿主扩展发布内的 `boot-N` 仅为代际占位），通过真实 Go host + docs-organizer sidecar 验证面板渲染、条目分组、Apply 一次写入/重复幂等与 Cancel 不写（WP-10 证据 `wp-10/evidence/rust-organizer/`，23/23）。`evidence/rust-workbench-state-test.txt` 已刷新（replay 5 项通过）。
- 2026-12-21 共享 UI 新增扩展动作区段后复跑 WP-11 真实宿主脚本：`verify-wp11-workbench-host.py` 27/27、`verify-wp11-workbench-live.py` 14/14、`verify-wp11-workbench-window.py` 9/9 全部通过，`evidence/workbench-host/`、`evidence/workbench-live/`、`evidence/workbench-window/` 已刷新（window 仍按锁屏/首帧限制记录）。
- 2026-12-21 复跑 `cd desktop-rust && CARGO_NET_OFFLINE=true cargo test --workspace --offline`：全部通过（host-client 13+4、contract 3、probe 12、workbench-state 2+5、workbench-ui 28；含新增长会话边缘跟随与跨块选区复制回归），证据 `evidence/rust-workspace-test.txt`（2026-12-21 再次刷新）。
- 2026-12-21 `workbench_window` 新增 `--organizer-workspace` 模式，把真实 Go host 的 `docs-organizer` 面板投影进原生 Rune 窗口首帧快照（WP-10 证据 `wp-10/evidence/rust-organizer-window/`，13/13）；原有 Plugins 模块模式回归 9/9 通过。
- 2026-12-21 再次复跑 `verify-wp11-workbench-host.py` **27/27** 与 `verify-wp11-workbench-live.py` **14/14**，当前共享 UI/宿主构建下证据 `evidence/workbench-host/`、`evidence/workbench-live/` 已刷新；另复跑 `verify-wp11-workbench-turn.py` **24/24**、`verify-wp11-live-host-rpc.py` **12/12**、`verify-wp11-workbench-native.py` **5/5**，证据 `evidence/workbench-turn/`、`evidence/live-host-rpc/`、`evidence/workbench-native/` 已刷新。
- 2026-12-21 原生窗口自测新增 `--plugin-source <dir>`：经真实 Go host 调用 `PlanPluginInstall(dryRun)` 取得 planId，再调用 `InstallPlugin` 安装本地资源型 v2 插件（`authorizedTier=basic`）并重新拉取 `Plugins()`；首帧静态快照显示 `wp11-live-plugin v0.1.0 · enabled · skills 1`。`verify-wp11-workbench-window.py` **11/11** 通过（新增 host 安装结果/状态文件核对与快照插件行断言）；`verify-wp10-rust-organizer-window.py` 回归 13/13 通过；证据 `evidence/workbench-window/`。
- 2026-12-21 共享工作台扩展动作入口：`host-client::web::parse_extension_actions` 解析 `ExtensionActions(tabId)` 响应，Plugins 页列出并触发 `/<plugin>:<action>`（真实 Web 走 `InvokeExtensionAction`）；新增 Rust 单测后 `cargo test --offline -p deepzora-host-client`（13+4+2 项）与 `-p deepzora-workbench-ui`（25 项）通过，`evidence/rust-host-client-test.txt`/`rust-workbench-ui-test.txt` 已刷新。

## 无头实时 Rune 渲染/输入事件循环（2026-12-20）

- 新增 `desktop-rust/workbench-ui/examples/workbench_live.rs`：启动真实 Go `desktop --host-rpc`，后台线程持续读取 host 帧并经 `HostSession` 路由响应/反向请求（`dispatch_host_call`）；主线程创建 `App::headless_runtime` 的共享 Rune Runtime，按 60fps 步进 `frame(dt)` 并轮询 host 帧，把真实 `Modules` 响应注入 UI 下一帧。
- 用真实指针事件点击 `nav-plugins`、`module-toggle-browser` 与两步 `module-remove-browser`，逐阶段发送真实 `SetPluginEnabled("browser", false)` 与 `RemovePlugin("browser")`，在收到 `Modules`/`Plugins` 回复后更新 `UiState` 并重绘；验证禁用后 `enabled:false`、卸载后 browser 变 missing 且操作按钮消失。
- 用真实无障碍 `SetValue` 输入动作把 `live` 写入 composer，点击 `send` 后验证 composer 清空、`submitted=["live"]`、状态 `Queued for live-session`；全程共渲染 20+ 帧，最终状态文件移除 browser 且 `plugin-center.lock.json` 写入 `removed: ["official/browser"]`。
- 新增 `scripts/verify-wp11-workbench-live.py`：构建真实 Go host 与 Rust 示例，运行 14 项断言全部通过（hello 协议/摘要、Version、初始/禁用/卸载模块状态、实时输入提交、帧循环渲染、最终状态文件、shutdown、host 退出 0、stderr 无 ERROR/panic），证据 `evidence/workbench-live/`。
- 仍待：真实平台窗口（而非 headless runtime）的操作系统事件循环、窗口/对话框/托盘/外链等 `host/*` 真实副作用与内嵌浏览器；当前 `host/*` 仅在 host-client 分发器与 turn 示例中按 Electron 契约响应。

## 真实 Rune 原生窗口与本机 NativeHost（2026-12-20）

- 新增 `desktop-rust/host-client/src/native.rs`（非 wasm 条件编译）：可复用 `NativeHost` 启动真实 Go `--host-rpc` 子进程，完成生成契约的 hello 校验、发送 `desktop/invoke`/顶层命令、读取 `desktop/event` 与反向 `host/*` 请求、记录 reverse call、等待响应并优雅 `desktop/shutdown`（读取退出码/stderr）。
- 新增 `desktop-rust/workbench-ui/examples/workbench_window.rs`：打开真实 Rune 原生窗口（`rune::App::new(...).run()`，非 headless runtime），用 `NativeHost` 完成 hello、`desktop/start`、`Version`/`Plugins`/`Modules`，以真实 Go host 返回的版本、插件与 5 个模块状态初始化共享 `UiState`（Plugins 页）。`on_ready` 后台线程经真实 `Modules` RPC 再次读取状态并通过 `AppHandle::update` 写入共享状态（`updateRan=true`，快照回调读到 browser enabled 与 Plugins surface）。
- 新增 `scripts/verify-wp11-workbench-window.py`：现场构建 Go host 与 Rust 示例，准备带 `plugincenter:official/browser` 模块的临时 home，运行 `workbench_window --self-test --snapshot-out <html>`；8/8 断言通过：进程退出 0、hello 协议 11/摘要匹配、原生窗口 `visible=true` 无 window_error、初始/更新模块数 5 且 browser 来源为 `plugincenter:official/browser`、`updateRan=true`、静态快照 4,394 字节/51 元素/960×760 含 `Modules`/`coding · installed · enabled · builtin`/`browser · installed · enabled · plugincenter:official/browser`、`desktop/shutdown` completed/Go host 退出 0/无 ERROR 或 panic、反向调用全部成功。
- 证据：`evidence/workbench-window/`（`result.json`、`window-summary.json`、`native-window-snapshot.html`、`rust-example-stdout.txt`、`rust-example-stderr.txt`、`verify.log`）；`cargo test --workspace --offline` 全部通过。
- **限定说明**：该窗口自测验证真实原生窗口打开/可见、真实 Go host 状态注入、后台线程状态更新调用与干净关闭；在当前无聚焦会话环境中 `handle.update` 后布局重建计数未增长（快照仍为首帧布局），因此未宣称已通过真实 OS 指针/键盘输入操作该窗口；平台 `host/*` 真实窗口/对话框/托盘副作用、完整交互路径与内嵌浏览器仍待。
- 覆盖窗口诊断（2026-12-20）：CoreGraphics 窗口列表显示当前桌面被 `loginwindow`（layer 2004，全屏 1728×1117）锁定覆盖，测试窗口虽 `onscreen=true`、`visible=true` 仍被 AppKit 判定为 covered；Rune 对 covered 窗口按设计延后普通更新后的视图重建（`covered_wake` 只做非绘制提交，且需要辅助功能适配器/聚焦请求等条件），因此 `viewCallsAfterUpdate` 仍为 2 是锁屏无绘制环境的结果，不是工作台状态更新丢失。后续帧重建与 20+ 帧循环由 headless 运行时用例 `workbench-live` 覆盖；真实 OS 输入与锁屏外原生窗口重绘仍待解锁的桌面会话验证。

## 原生窗口 host/* 平台分发器与真实反向调用（2026-12-20）

- `desktop-rust/host-client/src/native.rs` 新增 `NativeHost::set_host_calls` 注入缝，默认仍为无平台 `dispatch_host_call`；`host_calls.rs` 新增 `HostCallError::internal`（-32603）。
- `desktop-rust/workbench-ui/examples/workbench_window.rs` 安装 Rune 支持的平台分发器：`host/window.show|hide|minimise|unminimise|maximise|unmaximise|toggleMaximise|center|isMaximised|isMinimised|setPosition|setTitle` 经 `AppHandle`/`Tx` 驱动真实窗口（`show/focus/hide/minimize/open/toggle_maximized/center_window/set_position/set_title`），`host/screen.list` 经窗口线程 `AppHandle::update` 读取 `rune::displays()` 屏幕几何（避免宿主 RPC 线程读到空 thread-local 显示器列表），`host/shell.openExternal` 经 `Tx::open_url`，`host/app.quit|relaunch` 调真实退出/重启；所有方法先经无平台校验器检查参数与 URL 协议；`host/dialog.openDirectory|openFile|saveFile` 经 `Tx::open_folder/open_file/open_files/save_file` 打开 Rune 原生文件/目录对话框并映射 Go host 的 `path`/`paths` 响应（标题、默认目录/文件名与过滤器），`host/dialog.message` 在真实运行路径经 Rune `MessageDialog`（macOS NSAlert / Windows TaskDialog / Linux zenity/kdialog）在窗口线程阻塞展示并映射点击按钮标签（默认/取消按钮角色与 title/message/type）；`--self-test` 为避免锁屏模态框阻塞反向调用断言，保留非交互默认应答。`host/tray.ensure` 在 UI 线程通过 Rune `Tray::new` 创建原生托盘（macOS/Windows/Linux），菜单项 Open/Quit 经 `AppHandle` 打开窗口或退出，重复 ensure 更新 tooltip/菜单并返回 `ready=true`，无托盘平台返回 `ready=false` 与原因；`host/tray.destroy` 释放托盘。DevTools 仍走安全默认（空操作）。
- 自测扩展：通过真实 Go host 调用桌面命令 `ConfirmAction`，触发 `host/dialog.message` 反向请求，由注入分发器应答并返回 `false`；`verify-wp11-workbench-window.py` 新增断言要求反向调用包含 `host/dialog.message` 且 `ok=true`、`confirmAction=false`。
- 验证：`verify-wp11-workbench-window.py` 通过（窗口自测 8/8 并含新增反向调用检查）；`cd desktop-rust && CARGO_NET_OFFLINE=true cargo test --workspace --offline` 全部通过（含 workbench-ui 11 项）。
- 限定：主机桌面被 `loginwindow` 锁屏覆盖，窗口 show/hide/maximise、原生文件对话框、原生消息框与托盘图标等真实平台效果仍无法在解锁桌面点击观察（`--self-test` 对 `host/dialog.message` 使用非交互默认应答以免模态阻塞）；外部链接打开未在测试中执行以免拉起浏览器；DevTools 原生实现仍待。

## 原生 stdio 桥接与真实 Rune 桌面应用（2026-12-21）

- `web_bridge` 帧状态机跨平台复用：wasm 端的 JS WebSocket 命令层在原生端由 `desktop-rust/workbench-ui/src/native_bridge.rs` 同名 `js_*` 函数替换，将 `WebClient`/共享 UI 生成的同一命令信封经 `deepzora_host_client::native::NativeHost` 的 `desktop/invoke` 发往真实 Go `--host-rpc` 子进程；回复、`desktop/event` 与合成 ready 帧（protocol 11 / digest `sha256:fafeb86298f17ff57db417e8d68e5a57f087f5da938817e7fbc575aba08f3e82`）回灌 `web_bridge::handle_frame`，复用全部既有解析与状态投影。`NativeHost` 新增 `wait_rpc`/`call_desktop_rpc` 保留结构化 JSON-RPC 错误码/消息/data。
- 共享 UI `lib.rs` 中所有原本只在 wasm 可用的真实动作解除平台限制：会话/草稿/审批/Ask/MCP 交互、卡片/面板扩展动作、差异/终端/设置/插件/MCP/更新器/通知/托盘切换等，在 `ServiceConnection::Local` 下保持既有本地演示测试语义，在已接线服务下全部经原生桥接调用真实宿主；`web_bridge` 在 `ListSessions` 返回空工作区时仍请求 `GetRuntimeStateSnapshot`，原生 worker 在新的 home 上先以 `EnsureBlankSurface(scope, workspace)` 建立真实空白会话/运行时目标。
- 新增真实 Rune 桌面应用 `desktop-rust/app`（二进制 `deepzora-native`）：`on_ready` 启动真实 Go 宿主、安装 `native_shell::host_calls` 平台分发器（窗口显示/隐藏/最小化/最大化/还原/居中/位置/标题、屏幕枚举、外链协议白名单、原生文件/目录/保存/消息对话框、托盘创建/销毁/菜单、应用退出/重启），经 `install_native_host` 接入共享桥接，退出后完成 `desktop/shutdown` 并等待宿主退出。原生通知通过 `rune-notify` 注册与 `set_notification_hook` 把真实扩展通知推送到系统通知（未打包 .app 时 macOS 可能跳过投递）。
- 原生窗口 `workbench_window <host> <home>` 的非自测模式改为真实交互事件循环：打开窗口后连接 Go 宿主并安装原生桥接，由共享 UI 动作驱动宿主；`--self-test` 仍保留首帧静态快照、插件安装与 organizer 场景。
- 新增 `workbench_bridge`、`workbench_bridge_turn`、`workbench_platform` 示例与 `scripts/verify-wp11-native-bridge.py`（**43/43** 断言，证据 `evidence/native-bridge/`）：
  - surfaces：真实宿主握手、空工作区自动会话、插件页加载 2 插件/5 模块、`SetPluginEnabled("browser", false)`、两步 `RemovePlugin("browser")`、`plugin-packages.json` 移除与 `plugin-center.lock.json` `removed:["official/browser"]`、`Settings` 读取模型/审批/主题/模型候选并 `SetDesktopAppearance` 写回 `auto`、`TerminalWorkspaceForTab`、真实创建 zsh 终端执行 `echo BRIDGE_TERMINAL` 刷新输出并关闭、`WorkspaceChanges` 空工作区、`CheckUpdate("stable")`→`up-to-date`、输入框无障碍 `SetValue` + 发送 `SubmitToTabWithID` 产生真实失败回合与扩展通知、`host/window.show|unminimise` 反向调用、桥接计数 0 错误、`desktop/shutdown` completed、宿主退出 0 且无 ERROR/panic。
  - turn：本地 SSE mock provider 两轮 `write_file` 审批；UI 点击 allow once/deny 经 `ResolvePromptForTab` 回写，真实文件 `summary.md` 字节精确生成、`denied.md` 不存在，事件投影出 completed/blocked 工具卡片与两次 `WP11_TURN_DONE`，4 次模型请求，桥接 0 错误，干净退出。
  - native-smoke：`deepzora-native --smoke` 打开真实 Rune 窗口，经真实 Go 宿主加载 `Connected · Deepzora dev`、`Workspace · Global · 1 session(s)`、真实 activeTabId，5 次桥接请求/19 事件、0 错误，`host/window.show/unminimise` 全部 ok。
  - platform：真实窗口探针 `workbench_platform` 验证 2 块真实显示器、窗口最大化/还原状态、`hide`/`show` 可见性变化、`setTitle/center/setPosition`、真实托盘 `tray.ensure` 两次 `ready:true` 与 `tray.destroy`、非法外链（`file:`/`javascript:`）`-32602` 拒绝与未知方法 `-32601`。
- 2026-12-21 回归：`cargo test --workspace --offline` 全部通过（host-client 13+4、contract 3、probe 12、workbench-state 2+5、workbench-ui 30）；现有 WP-11 脚本 `live-host-rpc` 12/12、`workbench-native` 5/5、`workbench-host` 27/27、`workbench-live` 14/14、`workbench-turn` 24/24、`workbench-window` 11/11、`verify-wp10-rust-organizer-window.py` 13/13 重跑通过；共享 WASM 重建并刷新 WP-14/15 证据（见 WP-14/15 README）。
- 复核修正：原生桥接在投递 ready 帧前先置 connected 状态，消除初始 Version/Snapshot 命令竞态；空工作区时 `GetRuntimeStateSnapshot` 复用历史请求 id 4 的回执按“无活动会话即运行时快照”路由并抽出共享 `apply_runtime_snapshot_reply`，不再写入虚假的 History unavailable；`NativeHost` 用独立线程持续排空宿主 stderr（避免长会话日志填满管道阻塞子进程）、在 `wait_rpc` 检测子进程提前退出；新增 `updater_pointer_click_triggers_check` 单测，`workbench_bridge` 记录到 updater-check 中心点指针未命中而纵向上移 10px 命中（测试保留中心点与偏移尝试并记录 `pointerAttempts`），更新器 RPC 回执与 up-to-date 状态验证通过。
- **限定**：主机桌面仍被 loginwindow 锁屏，真实 OS 指针/键盘/拖拽/输入法/读屏与真实模态文件/消息对话框点击、托盘菜单点击、系统通知点击未在解锁桌面实测；这些仍保持“未验证”。

## 内嵌浏览器最小原型：CEF sidecar + Rune NativeSurface（2026-12-21）

- 按 OpenCode v2 架构落地最小原型：独立 sidecar `desktop-rust/browser-engine`（独立 crate，AF_UNIX 私有套接字，行 JSON 协议：hello/open/navigate/resize/input/snapshot/close/shutdown；frame 事件为 base64 BGRA 回退传输）+ Rune 客户端 `desktop-rust/browser-pane`（Rust 读取线程把帧 `NativeSurface::push_bytes` 到 `NativeSurface`，Rune 元素用 `El::native_surface` 显示，指针/IME 输入经 sidecar 回传）。
- 引擎支持两个后端：`synthetic-windowless` 确定性离屏渲染器（离线回归）与真实 `cef-windowless`（`--features cef`，`cef 158.1.0` + `cef-dll-sys 158.1.0`；`windowless_rendering_enabled=1`，`RenderHandler::on_paint` 直接输出 BGRA，`DisplayHandler` 同步标题，输入调用 CEF `send_mouse_*`/`was_resized`/`ime_commit_text`）。macOS 验证时由脚本组装 `.app` + `Chromium Embedded Framework.framework` + 5 个 helper 应用包（Helper/GPU/Renderer/Plugin/Alerts）并验证 helper 无残留。
- 新增示例 `desktop-rust/browser-pane/examples/browser_pane.rs`（`--self-test` 无头 Rune Runtime + 真实 sidecar；`--window-smoke` 真实 Rune 窗口；交互模式）、`scripts/verify-wp11-browser-pane.py` 与 `Makefile verify-wp11-browser-pane`；设计/协议/后续见 [browser-pane.md](browser-pane.md)。
- 验证：合成后端 **22/22**，真实 CEF 后端 **26/26**（证据 `evidence/browser-pane/synthetic/`、`evidence/browser-pane/cef/`）：初始 480×320 BGRA 帧进入 NativeSurface 且像素采样/摘要正确；Rune 指针 move+press 经 CEF 点击使按钮由蓝变橙、标题变 `WP11 CEF Clicked 1`；IME 文本使标题变 `WP11 CEF Text hello`；导航第二页背景/按钮/标题更新；resize 到 640×400 后帧尺寸/字节/采样更新；`file://` 策略拒绝；sidecar 与 helper 随 shutdown 退出；真实窗口冒烟收到 CEF 帧并干净退出。
- **限定**：这是最小原型，不是生产浏览器。CEF 引擎按需下载/签名信任链与打包、零拷贝 GPU 帧传输（IOSurface/Mach pipe、D3D11 shared texture、dmabuf）、CEF sandbox+entitlements、完整 `host/browser.*`（DOM snapshot/act/screenshot/downloads/扩展/权限/cookie profile）与共享工作台 Browser 页签仍未完成；CEF 后端目前仅 macOS arm64 验证，Linux/Windows helper 布局未验证；测试页面 `https://deepzora.test/*` 为内嵌确定性夹具。

## 内嵌浏览器 host/browser.* 反向接口（2026-12-21）

- `desktop-rust/browser-pane/src/host_calls.rs` 新增 `BrowserHost`，把真实 Go `BrowserExecutor` 通过 stdio 发来的 `host/browser.*` 反向请求实现为对 sidecar 的调用：grant/revoke/cancel、tabs.list/open/navigate(含 back/forward/reload)/close、snapshot、act（click/type/press/scroll/select/upload）、screenshot、downloads、capabilities、viewport、query、wait、pointer（ref/observationToken 坐标）、preview.remember、exportDiagnostics；diagnostics/record 按能力声明返回 `capability_unsupported`。授权按 grant 绑定的 task/session 隔离，跨 grant 访问返回 -32012，旧 documentToken/ref 返回 -32010，写动作与 pointer 成功派发后轮换 token；diagnosticScope 记录脱敏 RPC trace（最多 512 条）并由 exportDiagnostics 返回。
- sidecar 协议新增 `act`/`downloads`/`screenshot` 与 snapshot 的 selector/tree/refs/elements；合成后端实现确定性 DOM 树、元素 rect、五种 act 动作与 120 ms 模拟下载；CEF 后端新增最近 on_paint 像素截图、act 返回 not_executed、downloads 空列表、单标签保护（第二次 open 拒绝，避免跨 grant 替换）、key 输入如实报告 handled:false。
- `desktop-rust/browser-pane/src/png.rs` 增加无依赖 stored-deflate PNG 编码器（BGRA→RGBA、CRC32/Adler32）；screenshot 以 0600 权限原子写入任务目录，downloads 写入任务 scratch 目录，upload 校验绝对路径与文件存在。
- `deepzora-native` 新增 `--browser-engine <path>` / `DEEPZORA_BROWSER_ENGINE`，在 `native_shell::host_calls` 之前分派 `host/browser.*` 到 `BrowserHost`；未配置引擎时返回 -32603。
- 验证脚本 `scripts/verify-wp11-browser-host.py` / `Makefile verify-wp11-browser-host`：
  - 合成 **25/25**（`evidence/browser-host/synthetic/`）：`browser_host --self-test` 62 项直接契约校验 + `browser_host --bridge` 真实 Go `desktop --host-rpc` + 确定性 SSE provider 的 19 次 browser 工具调用（open/snapshot/click/type/select/upload/download/screenshot/navigate×4）；provider 收到与宿主文件一致的 480×320 PNG、下载内容/字节一致，宿主干净关闭；`deepzora-native --smoke --browser-engine` 应用接线冒烟通过且无 sidecar 残留。
  - CEF **11/11**（`evidence/browser-host/cef/`）：自测 35 项（grant/tabs/snapshot 元数据/act not_executed/query/wait/pointer 不支持/截图 PNG 480×320/viewport/navigate/单标签/诊断）并校验无 helper/sidecar 残留。
- 同时修复上一提交中被截断的 `Makefile`（恢复 162 行基线并补齐 `verify-wp11-browser-pane`/`verify-wp11-browser-host` 目标）；既有 `verify-wp11-browser-pane.py` 合成 **22/22**、CEF **26/26** 回归通过（CEF 验证夹具改为自包含复制 framework/资源，引擎退出前回收 helper 子进程）。
- **限定**：CEF 后端仍无 DOM 检查器，snapshot/act/query/wait/pointer 语义仅合成后端完整；pointer drag 近似点击、cancel 不能中断已派发同步调用、无 human takeover；CEF 单标签；下载为确定性模拟；未接共享工作台 Browser 页签。

## 未完成（WP-11 验收前必须补齐）

- **内嵌浏览器生产化尚未完成**：已完成 CEF sidecar + Rune NativeSurface 最小原型与 `host/browser.*` 反向接口（合成后端完整、CEF 元数据/截图；见上）；尚缺 CEF DOM 快照/act/query/wait/pointer、human takeover、同步分发下的真正取消、CEF 引擎按需下载/校验/签名信任链与安装管理、零拷贝 GPU 帧传输（IOSurface/Mach pipe、D3D11 shared texture、dmabuf）、开启 CEF OS sandbox/entitlements、多标签/CDP/扩展/cookie profile/系统下载、共享工作台 Browser 页签集成，以及 Linux/Windows helper 与打包布局。
- **完整使用路径仍有缺口**：devtools.toggle、`host/team.key` 凭据保护、原生应用菜单/全局快捷键/协议深链/文件关联/单实例转发/Dock 徽标等 Electron 能力尚未在 Rust 壳全部接入；插件“官方安装/更新/诊断/自定义页面”等原生窗口交互只覆盖了模块启停/卸载与本地资源型安装，官方仓库安装流程与 WP-10 面板拖拽仍只在 Web/无头 Rune 验证。
- **真实 OS 交互未验证**：主机桌面被 loginwindow 锁屏（`CGSSessionScreenIsLocked=true`），真实 OS 指针/键盘/拖拽/输入法/读屏、真实模态文件/消息对话框点击、托盘菜单点击、系统通知点击与解锁后的持续重绘未实测；仅 headless Rune Runtime 指针/无障碍动作、CEF 窗口化渲染探针与原生窗口首帧/平台探针已验证。
- **Rust 原生桌面替换 Electron 的切换与验收未完成**：`scripts/desktop-build.sh` 与打包流程仍构建 Electron 壳；没有签名/公证/装订的 Rust 原生 `.app`/安装器/更新器，三平台安装升级、WP-12 迁移/更新器接线与 WP-13 性能基线和切换门槛未执行；Windows/Linux 原生运行未验证（仅 Rust 交叉编译/编译检查）。默认 Web UI 仍为 React，共享 WASM 通过显式开关选择。
