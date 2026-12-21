# WP-10 可移植插件示例（docs-organizer）

状态：核心可移植示例、结构化 `panel` 界面、桌面拖拽面板、CLI 编号列表、ACP/SDK 结构化输出与协议验证已完成，macOS 测试通过；真实 Electron 窗口内的 GUI 安装、命令面板触发、面板拖拽与受控 apply/cancel 自动化端到端已通过（10 项断言）；人工手工拖拽、Rust 窗口与独立自定义页面（非宿主绘制）尚未完成。

## 交付

- 扩展协议新增 `panel` 结构化界面类型（`UISurfacePanel` / `UIPanelPayload`）：
  - 宿主绘制的标准组件，包含标题、描述、条目（id/label/detail/bucket）、分组桶、`draggable` 开关和声明动作引用 `actions`；协议继续保持 structured-only，不允许 HTML/CSS/JS/URL。
  - 协议注册表/枚举/严格解码/JSON Schema/生成文档已更新（`go run ./cmd/extension-protocol-gen -root .`）。
- 事件与宿主投影：
  - `internal/event` 新增 `ExtensionPanelView` 与 `ExtensionSurfacePanel`；`internal/eventwire` 与桌面生成契约同步新增 `panel` 字段。
  - `internal/extension/uihub` 对 panel 载荷严格执行未知字段拒绝、凭据脱敏、generation/session 过期丢弃与崩溃拒绝；切换代际、重载、崩溃后旧发布与旧请求无法覆盖/触发新状态。
- 桌面宿主：
  - 新增按需懒加载的 `ExtensionPanel` 组件，宿主绘制分组、拖拽条目和操作按钮；拖拽只修改本地分组呈现，所有写操作只能调用扩展在握手时声明的受控 action（`InvokeExtensionAction` 带 `surfaceId` 与分组 JSON），组件不执行扩展 HTML/JS。
  - 面板生成代际变化会替换/拒绝旧面板；`controller_rebuilt` 重置代际栅栏；切换会话/卸载或停用插件时随所属会话界面卸载。
  - 桌面契约重新生成（`desktop/frontend/src/generated`）。
- 命令行与 ACP：
  - CLI TUI 将 panel 渲染为编号列表（含分组与声明 action 的 `/<plugin>:<action>` 提示）。
  - ACP 对未协商结构化界面的客户端提供编号文本回退，协商客户端收到含 panel 的 eventwire 结构化 DTO。
- Go SDK：`engine.Event.Extension` 公开结构化 surface 投影（含 Panel/Status/Card/Form/Notification），独立应用可直接 JSON 输出结构化结果。
- 可移植资料整理包 `examples/docs-organizer`：
  - `deepzora-plugin.json`（v2 清单，声明 ui action 能力与 `runtime.capabilities=["ui"]`，带技能资源）与独立 Go 标准库 sidecar（仅 NDJSON JSON-RPC，不依赖 Deepzora internal 包）。
  - 动作：`organize` 扫描工作区 Markdown 并发布可拖拽 panel；`cancel` 发布通知且不写任何文件；`apply` 只通过受控 action 参数写入唯一 `organize-summary.md`，重复 apply 返回“已存在”且不改写（校验哈希不变）。
- 验证脚本：`scripts/verify-wp10-organizer.py`（真实启动 sidecar，模拟扩展协议宿主完成握手、cancel、organize、apply、重复 apply 与 shutdown，检查 sidecar 仅依赖标准库且无 `net`/Deepzora internal 包；并通过真实 CLI `plugin install` 将打包后的 organizer 安装到临时 home 后启动已安装 runtime 完成 initialize）。

## 验证结果（2026-12-18，macOS arm64）

- `python3 scripts/verify-wp10-organizer.py` 12 项检查全部通过（证据见 `evidence/organizer/`）：
  - sidecar 构建成功；`go test ./examples/docs-organizer`（含无面板宿主场景）通过；清单声明 `organize/apply/cancel` 三个 ui action 且运行时能力为 `["ui"]`；
  - 真实 CLI 构建成功；`plugin install <打包目录> --dry-run` 返回 `ok=true`、`applied=false`、`planId`、`compatibility=full` 与 `runtime.capabilities=["ui"]` 且未创建安装目录；带 `--yes --plan-id` 应用后返回 `applied=true`，`plugins/docs-organizer/bin/docs-organizer` 存在且可执行，`deepzora-plugin.json` 与 `skills/` 已复制，`plugin-packages.json` 记录 `enabled=true/version=0.1.0/manifestKind=deepzora`，`plugin list` 输出 `docs-organizer\tenabled\t0.1.0`；
  - 启动已安装的 `plugins/docs-organizer/bin/docs-organizer` 完成 `extension/initialize`，返回协议 v2、名称 `docs-organizer` 与 `apply/cancel/organize` 三个动作；
  - `go list -deps` 证明 sidecar 仅包含 Go 标准库与自身示例包，不含 `net`/`net/*`、Deepzora engine/internal 或浏览器模块依赖；
  - initialize 返回协议 v2 与三个动作；
  - cancel 不生成 `organize-summary.md`；
  - organize 发布 panel（surfaceId `organizer-panel`、draggable、三个桶、三条文档、apply/cancel 动作）；
  - apply 按传入分组写入摘要一次（Guides/Reference/Archive 内容正确）；重复 apply 消息为 already exists 且摘要 SHA-256 不变。
- `go test ./internal/extension/protocol ./internal/extension/uihub ./internal/event ./internal/eventwire ./engine ./examples/docs-organizer -count=1` 全部通过（含 `TestOrganizerNoPanelHostStillAppliesDefaultBuckets`：宿主无面板时 organize 返回 `panel publish failed` 且不写文件，随后 apply 按默认分组写入唯一摘要）。
- `go test ./desktop -run TestHostContractGeneratedFilesAreCurrent -count=1` 通过（生成契约最新）。
- 桌面前端 `npx tsx src/__tests__/extension-surface.test.tsx`：55 passed, 0 failed（含 panel reducer 替换/过期代际拒绝、面板桶渲染、拖拽标记、受控 apply 参数与结果内联）；`npx tsc --noEmit` 通过；CSS 语法检查通过。
- CLI panel 编号列表测试、uihub panel 脱敏/过期/崩溃拒绝测试、SDK panel 事件投影测试、organizer 清单解析与扫描/写一次测试均通过；`TestOrganizerConcurrentApplyWritesSummaryOnce` 验证 8 个并发 `writeSummary` 仅一次返回已写入且摘要内容正确；`writeSummary` 在写入/Sync/Close 失败时关闭并删除未完成摘要文件，避免残留半写文件导致后续 apply 误判“已存在”。
- `go build ./...` 通过。

- 2026-12-21 复跑 `python3 scripts/verify-wp10-organizer.py`（评估提交 `48e492cd8`）：12/12 项通过，证据 `evidence/organizer/` 已刷新；安装计划现同时暴露 `permissionTier: full_trust` 与 `permission tier: full_trust` 风险说明，安装记录包含 `authorizedTier: full_trust`（WP-05 授权等级记录落地后的预期变化）。

## 共享 Rune 工作台 organizer 真实宿主端到端（2026-12-21）

- 新增 `desktop-rust/workbench-ui/examples/workbench_organizer.rs` 与 `scripts/verify-wp10-rust-organizer.py`（Makefile `verify-wp10-rust-organizer`）：真实构建并启动 Go `desktop --host-rpc`，经真实 CLI 安装 `examples/docs-organizer`（记录 `authorizedTier=full_trust`）到临时 home，创建项目会话后轮询 `ExtensionActions` 收到 `/docs-organizer:organize|apply|cancel`，再调用真实 `InvokeExtensionAction` 触发 `organize` 发布结构化 panel。
- 共享 `deepzora-workbench-state` 修复真实扩展事件的会话归属：`WorkbenchState.apply_event` 在顶层 `sessionId` 缺失时回退 `extension.sessionId`；真实宿主扩展发布会话标识是 boot 代际占位（`boot-N`），桌面事件通过顶层 `tabId` 路由，全新示例按 `tabId` 把 `agent:event` 映射到实际会话后再投影，避免把面板写入伪会话。新增 Rust 单测 `extension_surface_uses_extension_session_id_when_event_session_is_absent`（`cargo test --offline -p deepzora-workbench-state` 2+5 通过，`evidence/rust-workbench-state-test.txt` 在 `wp-11/evidence/`，已刷新）。
- Rune headless Runtime 渲染真实面板并点击 `panel-item-organizer-panel-1` 把 `misc/notes.md` 从 Archive 循环到 Guides；点击 `panel-apply` 后在状态中记录受控动作意图，示例按共享 UI 的 `panel_action_args_for` 同一约定组装 `{"surfaceId":"organizer-panel","items":...}` 并调用真实 `InvokeExtensionAction` 写入唯一 `organize-summary.md`（0600，哈希 `828bc907…`，与 Electron organizer 证据一致）；重复 Apply 返回 “Summary already exists; no duplicate write.” 且哈希不变；点击 `panel-action-organizer-panel-cancel` 后调用真实 Cancel 返回 “Cancelled; no files written.” 且摘要不变。
- `python3 scripts/verify-wp10-rust-organizer.py` **23/23** 断言通过（含无网络代理、无浏览器模块与源文档不变检查），证据 `evidence/rust-organizer/`（`result.json`、`workbench-organizer-summary.json`、`rust-example-stdout.txt`、`rust-example-stderr.txt`、`verify.log`）：包含真实宿主事件流（27 条、`extension_surface` 4 条、无解析错误）、`host/window.show`/`host/window.unminimise` 反向调用成功、`desktop/shutdown` completed 与 host 退出 0。
- **限定说明**：Rune 侧为 headless Runtime（当前桌面被 `loginwindow` 锁屏，未做真实原生窗口输入/人工拖拽）；真实宿主与 sidecar 均为本机 macOS arm64 进程；槽位归组由点击循环替代拖拽，与 WP-14 WASM 面板验证同一约定。

## 真实 Electron 窗口 organizer 端到端（2026-12-20）

- 新增 `scripts/refactor-baseline-electron-organizer.mjs`：真实 Electron 45.6.2 壳 + Go 桌面服务 + 内置 React 渲染器，临时 home/workspace（含 `guides/intro.md`、`reference/api.md`、`misc/notes.md`）与测试 provider 配置。
- 通过 Settings → Plugins → Install plugin 本地目录安装 `examples/docs-organizer` 打包目录（构建 `bin/docs-organizer`、复制 v2 清单与 skills）；原生目录选择对话框在 Electron 主进程替换为返回 staged 目录（`dialog.showOpenDialog`），安装抽屉走 Preview 计划预览后点击 Install，校验 `plugin-packages.json` 与安装目录。
- 创建项目会话后从真实命令面板（Cmd+K，`/docs-organizer:organize`）触发 sidecar，宿主绘制面板发布 `Organize documents` 与三个桶/三个文档；通过真实 Electron 窗口的 `dragTo` 将 `notes.md` 从 Archive 拖入 Guides，摘要行与桶同步更新。
- 点击 Apply 写入 `organize-summary.md`（0600，含 `guides/intro.md` 与 `misc/notes.md` 在 Guides、`reference/api.md` 在 Reference）；再次 Apply 返回 “Summary already exists; no duplicate write.” 且哈希不变；Cancel 返回 “Cancelled; no files written.” 且摘要不变。
- 验证结果：10 项断言全部通过（约 14 秒）；壳关闭后 Go 服务与 organizer sidecar 子进程全部退出；无 pageerror（控制台含 Electron 开发模式 CSP 警告）。
- 同一脚本支持 `--packaged-app`，对候选 `Deepzora.app` 再跑一遍 organizer 安装/面板/拖拽/Apply/Cancel 流程（使用打包应用内置服务，摘要哈希仍为 `828bc907…`，2026-12-20 在重建候选 `70177a3dc` 上重跑仍 10/10）：10/10 断言通过，`shell.packaged=true`，证据 `evidence/electron-organizer/packaged-app/`。
- 证据：`evidence/electron-organizer/`（`result.json`、`organize-summary.md`、`plugin-installed.png`、`organizer-panel.png`、`organizer-dragged.png`、`organizer-applied.png`、`browser-errors.json`、`console.txt` 与 `packaged-app/`）。
- **限定说明**：原生目录选择对话框由测试桩返回 staged 目录，未进行真实 OS 文件对话框点击；拖拽由 Playwright `dragTo` 驱动而非人工鼠标；未打包 Electron 开发壳（`DEEPZORA_DEV=1`），不是签名/打包候选或 Rust 窗口验收，仍仅 macOS arm64。

- 2026-12-21 在 `1d2757479` 上复跑 `verify-wp10-organizer.py`：**12/12** 通过，`evidence/organizer/` 已刷新（提交指纹 `1d2757479`）。
- 2026-12-21 复跑 `verify-wp10-rust-organizer.py` **23/23** 与 `verify-wp10-rust-organizer-window.py` **13/13**，`evidence/rust-organizer/`、`evidence/rust-organizer-window/` 已刷新。
- 2026-12-21 在 `23d07c875` 重跑并刷新跨面证据：CLI/协议宿主 12/12、Rune headless organizer 23/23、原生 Rune 窗口 organizer 13/13、Electron 打包候选 organizer 10/10；连同 WP-14 四引擎 Web 各 16/16 的汇总与限定说明见 [evidence/cross-surface-matrix.md](evidence/cross-surface-matrix.md)。
- 共享 Web 工作台 Plugins 页现支持通过本地文件夹/Git 源预览并按 planId 安装插件（`PlanPluginInstall`/`InstallPlugin`）；四引擎真实服务 organizer 流程已改为从 Web 界面安装打包目录（`evidence/workbench-organizer*/` 各 16/16），安装后验证 organize/分组/Apply 一次写入/重复幂等/Cancel 不写，并通过 Plugins 页两步确认 Remove plugin 卸载插件（RemovePlugin 帧、plugin-packages.json 与安装目录移除）。

## 原生 Rune 窗口渲染 organizer 面板（2026-12-21）

- `workbench_window` 新增 `--organizer-workspace <dir>` 模式：连接真实 Go `desktop --host-rpc`，执行 `desktop/domReady`、`BeginManualSessionCreation`/`GetManualSessionCreation` 建项目会话、`SetActiveTab`，轮询 `ExtensionActions(tabId)` 直到 `/docs-organizer:organize` 注册，调用真实 `InvokeExtensionAction` 发布 panel，经 `agent:event` 顶层 `tabId` 把 `extension_surface` 投影到项目会话的 `WorkbenchState`，再把它注入真实原生 Rune 窗口并在首帧静态快照中渲染。
- 新增 `scripts/verify-wp10-rust-organizer-window.py`（Makefile `verify-wp10-rust-organizer-window`）：真实 CLI 安装 `docs-organizer` 到临时 home，工作区含 `guides/intro.md`/`misc/notes.md`/`reference/api.md`，启动真实原生 Rune 窗口自测。**13/13** 断言通过，证据 `evidence/rust-organizer-window/`（`result.json`、`window-organizer-summary.json`、`native-window-organizer.html`、stdout/stderr、`verify.log`）：面板状态 title `Organize documents`、surfaceId `organizer-panel`、初始条目 GUIDES/reference/archive 与 Apply/Cancel 动作正确，原生窗口快照 5,184 字节/52 元素/960×760 包含标题、`intro.md [Guides]`、`notes.md [Archive]`、`api.md [Reference]`、Apply 与 Cancel；窗口 visible 无错误、反向调用（含 `host/dialog.message`）全部成功、`desktop/shutdown` completed 与 host 退出 0。
- 回归：原有 `verify-wp11-workbench-window.py` 在 organizer 模式未启用时仍 **9/9** 通过（Plugins 页模块快照路径未受影响），`evidence/workbench-window/` 已刷新。
- **限定说明**：主机处于锁屏状态，仅验证真实原生窗口首帧渲染 organizer 面板；面板条目点击、Apply/Cancel 交互仍由 `workbench_organizer` 的无头 Rune Runtime 用例验证，真实窗口点击与人工拖拽未验证。

- 2026-12-21 原生桥接改造后复跑 `verify-wp10-rust-organizer-window.py`：**13/13** 通过，`evidence/rust-organizer-window/` 已刷新（原生窗口静态快照仍含 organizer 面板与 host/dialog.message 反向调用）；共享 WASM 重建后四引擎 organizer Web 流程各 **16/16** 已刷新（见 WP-14 README）。

## 未完成 / 限制

- 已在真实 Electron 窗口自动完成 GUI 安装、面板发布、拖拽与 Apply/Cancel 端到端（10 项断言，见上）；尚未进行人工鼠标拖拽，也未在 Rust 窗口验证。
- 协议仍然只支持宿主绘制的结构化组件，未实现任意自定义 HTML 页面；面向用户的逐插件独立授权/同意模型尚未落地（当前 sidecar runtime 仍按完全信任运行；应用级 `Options.DisableFullTrustPlugins` 与 `pluginpkg.PermissionTier` 三级分类已在 WP-05 落地，可禁止独立应用加载 sidecar runtime、命令 hooks 与本地 stdio MCP，并在 CLI 描述/安装计划中暴露权限等级，记录安装时批准的 `authorizedTier` 并提供覆盖校验）。
- organizer 示例已通过 Python 协议宿主、CLI 插件安装链路（dry-run/planId/复制安装/已安装 runtime initialize）与真实 Electron GUI 安装运行自动化测试（本地目录选择对话框为测试桩，见上）；签名/打包候选与 Rust 窗口的完整 GUI 安装运行尚未验证。
- 仅在 macOS arm64 验证。
