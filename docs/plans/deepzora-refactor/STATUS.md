# Deepzora 重构实施进度总览

更新时间：2026-12-18。基线提交 `4cee6b178`。详细记录见各工作包目录。

| 工作包 | 状态 | 已完成 / 证据 | 剩余 |
| --- | --- | --- | --- |
| 01 锁定功能与数据基线 | 进行中 | 基线核实（v0.0.16 对比）；668 条盘点归属建议与失效策略/测试映射（509/668 有测试引用）；S1（CLI 预设近似 + 正式 CLI 禁用 coding 模块 12 项断言）、S2（CLI 长会话 5 轮×5 工具，恢复前 209 commits/序号 234 超 3×32 页，`--resume` 后 261/292 且旧笔记未重写，9 项断言）、S3（Web 150→300 行大差异）、S4（Web 允许/拒绝/取消）、S8（空目录断网、仅 coding、停用/墓碑不复活，10 项断言）、S1 的 ACP 同任务对照（14 项断言，摘要哈希与 CLI 一致）证据已录制 | S2 的 Web/桌面 UI 翻页实录、S5–S7、Web/Electron 同任务对照；人工复核 CSV 中 159 条仍缺测试引用行（符号/前端引用需确认语义） |
| 02 验证渲染方案与平台风险 | 进行中 | Rune 固定 rev `1a448ef`；探针 9 项原生测试通过（IME 预编辑/提交、Tab 焦点顺序、复制、无障碍树、40 次流式追加、82 条消息滚动）；原生/Web 首屏截图；`--dev`/`--size`/`--dual-gpu` WASM 构建及无头 Chromium 加载（CPU 回退）；发布 wasm 18.7 MB raw / 7.18 MB gzip，WebGL 变体 +12 KB raw；许可证归档 96 个锁定包 + Rune/Deepzora 许可证（`wp-02/evidence/licenses/`） | 真实 OS 输入法、系统剪贴板跨块复制、VoiceOver/NVDA 读屏、长会话性能/虚拟化、独立窗口网页面板焦点/崩溃/接管、Windows/Linux、Safari/Firefox/Edge、真实 GPU/WebGL2 路径、Brotli 实测 |
| 03 整理模块和资源依赖 | 进行中（主体完成） | 根模块统一为 `github.com/SivanCola/deepzora`；桌面模块并入；Web 嵌入移至 `desktop/frontend` 由 CLI 注入 `fs.FS`；`engine` 公开包与依赖门禁；`boot/control` 已解除团队/浏览器/机器人凭据可选模块依赖（`check_engine_deps.py` 476 包 0 违规）；`go build ./...`、desktop 合同、protocolgen、inventory、`make build` + Web smoke、CI node 测试通过；全量 `go test ./...` 首轮除 desktop 并发超时（失败测试单独复现通过）与 sandbox 一个环境工具失败外全部通过（证据 `wp-03/evidence/full-go-test-2026-12-18.md`） | 最终提交上重跑全量测试（更高超时/更低并行度）与三平台打包未完成 |
| 04 全局状态收回引擎实例 | 进行中（大部分完成） | 附件 variant cache 每控制器；`secrets.Policy` 实例策略 + 上下文携带；bash/grep/in-process readers/LSP/CLI+桌面 notify/plugin stdio（BaseEnv、shell PATH、launcher）/gitcmd/ccswitch/CLI paste/hook/environment probe/桌面终端/PDF 提取/剪贴板图像/botcredentials HostSecretPaths/boot forbid-read roots 均已实例化或支持实例路径；新增 `config.InstancePaths` 并接入 `boot/control` 的配置、会话、缓存、统计、记忆、归档、预设、写授权等路径，双引擎隔离测试通过；项目 MCP 提示去重改为 `RuntimeOwner` 作用域、扩展启动缝改为 `Options` 注入、Boot 不再写全局 secrets 开关/凭据键、桌面团队/Bot 路径通过 `Options.HostSecretPaths` 隔离并提供 `RuntimeForbidReadRootsWithPolicy`、PowerShell 启动探针使用实例环境；模型提供方工厂新增 `provider.Registry`/`boot.Options.ProviderRegistry` 并接入本地解析器、web_search 与辅助模型；工具内置目录新增 `tool.Catalog`/`boot.Options.ToolCatalog` 支持实例克隆与增删模板；环境探测使用实例 secrets 策略上下文；`internal/boot` 全量测试通过 | config 目录其余环境读取未全部注入；旧 `confineRead`/`RuntimeForbidReadRoots` 兼容包装保留全局回退；双实例并发关闭/无遗留扩展 sidecar 已有 boot 测试覆盖（macOS arm64），Windows/Linux 运行未验证 |
| 05 统一权限与模块选择 | 进行中（核心机制完成一部分） | `BuiltinToolSelection`/显式空集语义；`ToolCeiling` 应用上限与预设准入取交（注册+执行重检）；宿主拒绝不可被扩展 allow 覆盖；`Registry.Admitted`/派生注册表继承；`use_capability` 代理不能绕过准入；终端/! 命令门禁；缺失预设回落仍受上限约束；重载保留实例上限；桌面交互终端创建/写入/可用性受同一 `ShellEntryAllowed`（工具准入 + 命令 deny）门禁约束；恢复旧编程会话在关闭 coding 模块后刷新内置默认提示词为通用提示并移除编程专用工具，保留历史（`RefreshRestoredSystemPrompt` 仅在模块选择显式时对内置默认提示词生效），boot/control 全量测试通过 | 新增 `TestPresetCeilingAndModuleLayersIntersect` 固化预设∩应用上限∩模块移除注册的交叉语义（MCP 服务端准入同步验证）；模块启用状态/插件授权/会话权限的更多组合与子代理边界审计仍待补 |
| 06 进程内 Go SDK | 进行中（核心完成） | 公开 `engine` 包：Engine/Session/Task/Event API、审批/提问/取消/关闭、实例与任务标识事件、一次结算与状态查询、实例路径隔离；`Options.ConfigPath` 或自动 `DataDir/config.toml` 加载 TOML，凭据经 `APIKey` → `LookupEnv` → `DataDir/.env`（只读解析）→ 进程环境解析且不写进程环境；仓库外示例与 `scripts/verify-engine-sdk-external.py` 通过（空模块缓存、`GOWORK=off`、无 replace、deps 仅 `engine/control/boot`） | Windows 真实程序监听辅助进程复核；已发布正式版本复跑；SDK 更多公开配置项（自定义模块/扩展装配等） |
| 07 跨语言进程与旧编辑器兼容 | 进行中（核心完成） | ACP `initialize` 声明可选 `applicationConfig` / `presets` / `modules` / `ui` 能力并校验必要版本；`session/new|load|resume` 解析 `_meta` 限制并持久化，权限上限/工具上限/预设/浏览器模块实际生效且重载与重开不可放宽；`cmd/deepzora-engine` 与完整 CLI 共用 `internal/acpcommand.Run` 且不打包 Web（依赖列表干净）；Python 非 Go 宿主脚本 39 项检查通过（允许/拒绝/取消/重复请求/会话重开/旧编辑器兼容/冲突限制拒绝） | Linux/Windows 宿主验收；真实厂商端点；更多模块类型（依赖 WP-09） |
| 08 统一插件中心 | 进行中（核心完成） | 新增 `internal/plugincenter`：官方制品 signed descriptor（平台/架构/引擎/宿主协议/摘要/minisign 签名/依赖）、HTTP/离线/单文件仓库、semver 依赖解析与版本锁定、planId 预览、暂存+日志+回滚/恢复的原子安装与卸载、原子启停、同名来源冲突阻止授权接管；CLI 增加 official/import/recover 集成与 cascade 卸载；桌面官方插件启停/卸载接入中心；新增仓库发现/验签 API（`Lister`/`OpenRepository`/`Center.Discover`）、桌面 `DiscoverOfficialPlugins`/`PlanOfficialPlugin`/`InstallOfficialPlugin` 并重生成契约与 671 条命令清单；前端 `PluginMarket` 新增官方中心发现/依赖/预览/安装面板并通过 tsc/插件设置测试及官方中心交互测试；桌面 App 离线签名仓库发现→预览→安装端到端测试通过；plugincenter/CLI/pluginpkg 测试通过 | 正式生产签名公钥与发布索引；真实 Electron/打包候选 GUI 端到端验收；Linux/Windows 验收；官方模块包拆分依赖 WP-09 |
| 09 预装编程与可选官方模块分离 | 进行中（核心完成） | 新增 `internal/modules` 解析预装 coding 与可选 browser/team/scheduler/bots（bots 共用团队成员身份并依赖 team，scheduler 独立）；配置 `[modules]` 仅收窄且用户全局生效；旧数据标记自动迁移、卸载墓碑防复活；boot/CLI/ACP/engine/desktop 运行时门禁（关闭编程移除 code_index/delete_symbol/LSP/编程技能并切换通用提示；关闭浏览器不调用 provider、不启动外部 Chrome；关闭团队不绑定座位/团队工具；桌面仅启动已安装模块后台服务）；官方模块声明资源与 `cmd/build-official-modules` 签名离线制品；`verify-wp09-modules.py` 与 macOS 测试证据通过 | 正式签名公钥/发布索引；模块独立进程分发（当前宿主内编译+运行时门禁）；Linux/Windows 与桌面 GUI 模块管理；旧数据迁移到官方包（WP-12） |
| 10 可移植插件示例 | 进行中（核心完成） | 协议新增宿主绘制 `panel` 结构化界面（拖拽分组/受控 action，严格解码/脱敏/generation/session/崩溃拒绝）；桌面懒加载 `ExtensionPanel` 组件与 reducer/契约更新；CLI 编号列表、ACP 文本回退与结构化 DTO、Go SDK `Event.Extension` 结构化输出；可移植 `examples/docs-organizer` 独立 sidecar（organize/cancel/apply，cancel 不写、apply 一次摘要、重复 apply 不改写）与 `verify-wp10-organizer.py` 验证 | 真实桌面 GUI 手工拖拽；任意自定义页面与独立授权模型；完整桌面安装链路 E2E；Linux/Windows |
| 11 Rust 桌面工作台迁移 | 进行中（契约与回放起步） | 宿主契约生成器新增确定性 Rust DTO/常量输出并纳入 Go 一致性测试；新增 `desktop-rust/contract` crate（Rust 1.99.1 + serde）与录制扩展 panel 事件回放 fixture，3 项 Rust 测试通过；新增 `desktop-rust/workbench` 状态 crate（会话/草稿/审批/扩展面板事件回放隔离、3×32 历史窗口与跟随/翻页契约，3 项集成测试通过）；新增 `desktop-rust/workbench-ui` Rune 界面 crate，落地会话/草稿/审批/扩展面板/差异/终端/设置及插件页/更新器/通知/托盘/崩溃恢复入口，6 项 Rune Runtime 交互测试通过；新增 `desktop-rust/host-client` crate（hello 契约校验、desktop/event 与 host/* 反向请求录制回放）；新增 Rust `live_host` 示例对真实 Go `--host-rpc` 进程完成 hello 契约握手、`desktop/invoke Version` 与 `desktop/shutdown`（12 项检查通过，证据 `wp-11/evidence/live-host-rpc/`）；新增 `workbench_snap` 示例原生 headless 渲染工作台 960×760@2x 快照（5 项断言通过，证据 `wp-11/evidence/workbench-native/`）；WP-02 Rune 探针可复用 | Rune 工作台各使用路径迁移（会话/草稿/审批/Markdown/差异/终端/设置/插件/托盘/通知/更新/崩溃/浏览器）；反向请求回放与完整滚动契约；替换 Electron 与三平台验收 |
| 12 数据迁移与失败恢复演练 | 进行中（核心完成） | 新增 `internal/migration`：只读 manifest 扫描与使用识别、凭据不可读失败关闭、单写者锁、旧写者停止门禁、prepared→old_stopped→verified→new_active→completed 状态机、staging 校验与原子接管、中断续跑幂等、回退保存新数据并生成旧版兼容副本；CLI `deepzora-migrate` 与 `verify-wp12-migration.py` 通过 6 项包测试 + 7 项 CLI 演练 | 接入真实旧版数据目录与桌面无感升级编排；真实断电/磁盘满/并发交接演练；浏览器分区/加密团队密钥跨平台；依赖 WP-11 完整接管 |
| 13 原生候选发布与切换 | 未开始 | — | 依赖 10–12；三平台签名/升级/性能门槛 |
| 14 WASM 工作台接入本机服务 | 进行中（起步验证） | 共享 `deepzora-workbench-ui` 已用 Rune `web-build.sh --size` 产出 WASM 静态包（18,754,543 字节原始 / 7,194,803 gzip，artifact 在 target 不入库）；Makefile 新增 `workbench-web` 构建+校验入口并已实跑通过；仓库内 `scripts/build-workbench-web.sh` 可复现构建并校验 WASM 魔数/摘要；无头 Chromium 加载 11 项断言通过（含无障碍镜像文本、CPU 回退、engine/slim/desktop 不依赖前端嵌入包、25 个离线资源哈希/相对引用、MIME、禁用 WebGL/GPU 回退），证据 `wp-14/evidence/` | 依赖 WP-13 后正式展开：WebSocket 接入本机服务/原认证/单页控制、统一构建与 CI 整合、MIME/离线/大文件与多浏览器验收 |
| 15 切换 Web 并清理旧依赖 | 未开始 | — | 依赖 14 |

## 已提交的关键节点（本地，未推送）

- WP-01/02 归档与探针：`e0cb8fcf3`、`eaea3e1b0`、`4f3e9ce98`、`dbbec2bd3`、`7642064d5`、`e0135dd94`、`51320d360`、`91847b747`、`576c1cf4a`
- WP-03：`835c01e63`
- WP-04：`347ddec8d`、`780d2e4db`、`d3dcdd842`、`3e2c8f046`、`40b0da61c`、`013724235`、`1e298fb59`、`eb8c70a07`、`9e4723ee8`、`6504643e5`、`6776defee`、`752f1f0ef`、`30d113306`、`390bd3100`、`69430d24e`、`29d1eab59`、`5a530ed87`、`5f7aefcf8`、`9138de91f`、`085d632aa`、`704928bb8`、`442afedeb`
- WP-05：`15ed88d04`、`5caf0488e`、`ba040749a`、`b28bf74ae`、`c094f2c3d`、`37d82aa99`、`e5a9e2e66`、`77471372d`、`e83296db9`、`c7783594c`

- WP-03/05 依赖解耦与 WP-06 SDK：`03ff38669`、`7df33bb82`

- WP-07 ACP 协商与精简引擎：`7e16137ec`

- WP-08 插件中心：详见 `docs/plans/deepzora-refactor/wp-08/README.md`
- WP-08：`b20783e13`
- WP-09 预装编程与可选官方模块：`c2ecb04d4`（详见 `docs/plans/deepzora-refactor/wp-09/README.md`）
- WP-10 可移植插件示例：`c2d2ac1d7`（详见 `docs/plans/deepzora-refactor/wp-10/README.md`）
- WP-11 起步：`3ab391fca`（Rust 宿主契约生成与事件回放种子，详见 `docs/plans/deepzora-refactor/wp-11/README.md`）
- WP-11 状态与 Rune 界面：`2f8eb37a4`、`0d3542ec7`（工作台状态/历史窗口与 Rune 会话草稿审批界面，详见 `docs/plans/deepzora-refactor/wp-11/README.md`）
- WP-12 迁移核心：`54be03545`（分阶段迁移/中断恢复/回退演练，详见 `docs/plans/deepzora-refactor/wp-12/README.md`）
