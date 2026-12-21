# Deepzora 通用引擎与功能重构方案

状态：方案已归档；WP-01、WP-02 **已启动，尚未完成验收**（2026-12-18）。
调查基线：`4cee6b17869e9744ac3f38335ef57391b702284d`（归档时的 `origin/main` 顶端）。

本目录保存 ChatGPT 方案原文（未改动文字，仅按相对链接需要保留 `assets/` 与同目录结构），以及实施过程中产生的基线、验证证据与状态记录。

## 方案原文

- [Deepzora 通用引擎与功能重构实施方案](implementation-plan.md)
- [Deepzora 工程拆分与验收清单（15 个工作包）](work-packages.md)
- [合并全文（含内嵌工作包，便于单页阅读）](deepzora-plan-full.md)
- 架构图：[assets/architecture.png](assets/architecture.png)、源文件 [assets/architecture.html](assets/architecture.html)

> 方案正文中的引用链接指向基线提交 `4cee6b178`。方案文字保持不变；与仓库现状的核对差异记录在各工作包目录中。

## 工作区进度

| 工作包 | 状态 | 记录 |
| --- | --- | --- |
| 01 锁定功能与数据基线 | 进行中 | [wp-01/README.md](wp-01/README.md) |
| 02 验证渲染方案与平台风险 | 进行中 | [wp-02/README.md](wp-02/README.md) |
| 03 整理模块和资源依赖 | 进行中（模块统一与嵌入迁移完成，可选模块解耦待 05/09） | [wp-03/README.md](wp-03/README.md) |
| 04 全局状态收回引擎实例 | 进行中（盘点与首批缓存改造） | [wp-04/README.md](wp-04/README.md) |
| 05 统一权限与模块选择 | 进行中（显式空集工具选择已实现） | [wp-05/README.md](wp-05/README.md) |
| 06–15 | 未开始 | 按依赖顺序推进 |

## 归档时的关键结论（WP-01 首轮核对）

- 盘点工具通过：`go run ./tools/desktopinventory -check` 输出 668 条；其中 command 563 条，与方案一致。
- 本地最高发布标签为 `desktop-v0.0.15`，基线在其后 12 个提交；`release-notes/releases.json` 已列 0.0.16，但本地无对应标签，正式版差异待核实。
- 第一轮归属建议（全部为 proposed）见 [wp-01/inventory-classification.csv](wp-01/inventory-classification.csv)；通用能力 476、平台适配 93、编程 38、团队 37、消息渠道 12、定时任务 9、浏览器 2、旧版迁移 1。
- 8 个脱敏场景已定义，尚未录制对照证据，见 [wp-01/scenarios.md](wp-01/scenarios.md)。

## WP-02 首轮结论（详版见 wp-02/README.md）

- 候选框架 Rune：`https://github.com/anomalyco/rune`，MIT，默认分支 `dev`，固定 rev `1a448ef30f12dd184af88e7b753473687bc35b0e`；要求 Rust 1.99.1、`wasm32-unknown-unknown`、`wasm-bindgen-cli 0.2.129`，Web 构建脚本需 Python 3.11+。
- 共享消息组件探针位于 [desktop-rust/probe](../../../desktop-rust/probe)，覆盖中文、Markdown 表格、流式追加、输入框与复制。
- 已验证：原生测试 8 项通过（含中文 IME 预编辑/提交、复制按钮内存剪贴板、真实 Tab 焦点顺序与 Enter 激活、无障碍树中文标签、连续 40 次流式追加）；原生首屏快照 [wp-02/native-first-screen.png](wp-02/native-first-screen.png)；WASM dev 构建成功（约 46 MiB 未优化产物，未入库）；无头 Chromium 加载成功并回退 CPU 渲染，截图 [wp-02/web-runtime.png](wp-02/web-runtime.png)。
- 已验证发布尺寸构建：`--size` WASM 18.7 MB raw / 7.18 MB gzip，浏览器加载通过。
- 未验证：真实操作系统中文 IME、跨块选区与系统剪贴板、VoiceOver/NVDA 读屏、长会话性能/虚拟化、独立窗口面板、Windows/Linux、Safari/Firefox/Edge、WebGL2/许可证归档。Rune 仍为候选框架，未锁定。
