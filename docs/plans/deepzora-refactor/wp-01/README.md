# WP-01 功能与数据基线（启动记录）

状态：**已启动，未完成验收**。记录时间 2026-12-18。本目录是启动阶段的可复现产物，不代表 WP-01 的验收结论。

## 基线与核对结果

- 基线提交：`4cee6b17869e9744ac3f38335ef57391b702284d`（当前 `origin/main` 顶端，2026-12-15）。
- 与正式版差异（已核实）：`git ls-remote --tags origin` 显示 `v0.0.16` / `desktop-v0.0.16` / `npm-v0.0.16` 均指向 `6255cb938`，本地已补取标签。基线 `4cee6b178` 比正式版 0.0.16 多 1 个提交（`feat(website): showcase AI team reviews…`，#227），差异为 10 个文件、+633/−378，集中在 `website/`；运行时代码与桌面合同无差异。
- 盘点工具校验：`go run ./tools/desktopinventory -check` 通过，当前 main 输出 `desktop inventory current: 672 entries`；基线提交 `4cee6b178` 为 668 entries，当前 main 较基线新增 4 个命令：提交 `934144589`（官方插件中心发现/预览/安装）的 `DiscoverOfficialPlugins`、`PlanOfficialPlugin`、`InstallOfficialPlugin`，以及模块能力协商只读命令 `Modules`；分类表已按当前盘点刷新并全部保留。

### 盘点数量（与方案文字核对）

| 类型 | 数量 |
| --- | ---: |
| command | 567（基线 563 + 4） |
| event | 10 |
| frontend-event | 11 |
| css-marker | 11 |
| persistence | 16 |
| shell-file | 25 |
| artifact | 11 |
| ci-job | 21 |
| **合计** | **672（基线 668 + 4）** |

方案中“563 个命令”与基线 `docs/desktop-contract/inventory.json` 一致；当前 main 的盘点为 567 个命令 / 672 条（+3 官方插件中心命令 + `Modules` 只读模块状态命令）。早期本地工作树曾停在旧提交（554 个命令），已快进到基线，不构成差异。按当前盘点重跑分类：`keep-business` 633 条、`host-managed` 38 条。

## 归属建议与人工复核（reviewed 672 / proposed 0）

生成脚本：[classify_inventory.py](classify_inventory.py)；完整结果：[inventory-classification.csv](inventory-classification.csv)（当前 main 672 行，每行带 `rule_basis`、`test_reference_source` 与 `review_state`；人工复核决定保存在 [review-decisions.json](review-decisions.json)，分类器按 `kind|name|location` 精确键保留 `reviewed` 状态，当前 reviewed 672 / proposed 0）。所有 `location` 均已在当前源码中存在（0 个缺失）；已按归属规则填入 `proposed_owner`、失效策略建议 `failure_behavior`。测试引用分六类自动映射：313 行为同源同名 `*_test.go` 或路径解析到的同级测试（`sibling-file`，其中 2026-12-20 补齐 25 条壳文件条目），269 行为同目录测试中对命令/条目符号的引用（`symbol-reference`），46 行为前端测试引用（`frontend-reference`：15 条前端事件/标记条目，29 条 Go 桌面命令与 1 条事件在前端 `__tests__`/组件测试中以名称被引用），21 行为 CI 作业在 `scripts/*.test.mjs`/`*.test.sh` 中的显式引用（`workflow-reference`），11 行为发布制品文件名在更新器/发布脚本测试中的引用（`artifact-reference`），12 行为跨包 Go/Electron 测试对命令、事件或前端事件名的引用（`repo-reference`）；合计 672/672 全部有自动测试引用（较基线 159 条缺失全部补齐），无“待补充”占位行，仍需人工复核引用语义。新增 3 个官方插件中心命令均已引用 `plugin_packages_app_test.go`，按现行规则归为 general/engine；新增只读命令 `Modules` 引用 `modules_test.go`（`sibling-file`），同归 general/engine。

| proposed_scope | 全部条目 | 其中 command | proposed_target |
| --- | ---: | ---: | --- |
| general（通用能力） | 477 | 443 | engine / ui:shared |
| platform-adapter（平台适配） | 97 | 33 | host:desktop、host:desktop-shell、host:release |
| coding（预装编程模块） | 38 | 38 | module:coding |
| team（官方模块） | 37 | 34 | module:team |
| bot-channels（官方模块） | 12 | 11 | module:bot-channels |
| scheduler（官方模块） | 9 | 7 | module:scheduler |
| browser（官方模块） | 2 | 1 | module:browser |
| legacy-migration（旧版迁移） | 0 | 0 | migration |
| **合计** | **672** | **567** | |

归为 `platform-adapter` 的 97 条中：33 条 App 命令（更新器、窗口/缩放、文件对话框、外部打开、崩溃上报、壳状态），25 条 Electron 壳文件，32 条发布制品/CI 条目，3 条桌面持久化文件（窗口/缩放/下载记录），4 条平台事件（`updater:progress`、`desktop:shell-status` 归 `host:desktop`；`app:open-settings`、`desktop:resync` 归 `host:desktop-shell`）。

**规则说明与已知偏差**

- 命令先按源文件映射（如 `team_*.go` → team、`heartbeat.go` → scheduler、`terminal.go`/`workspace_changes.go` → coding、`updater_app.go` → platform-adapter），再按名称正则兜底；事件、持久化文件、壳文件、制品、CI 条目按类型与文件名映射。
- `browser` 仅 1 条命令（`BrowserTeamAgentForTab`）和 `operations-v1.json`。内置浏览器的自动化执行、标签持久化主要在引擎工具与宿主适配层，不在桌面 `App` 方法清单中；WP-09 拆分模块时需要按工具注册与后台进程再盘一次，不能只看本 CSV。
- 人工语义复核已把 `RestoreGraphiteAppearance` 从 `legacy-migration` 修正为 `general`/engine（`theme_app.go` 中它关闭主题包并恢复 Graphite 基线，由 `theme_experience_test.go` 验证，不是旧迁移）。当前盘点无 `legacy-migration` 桌面命令；旧版迁移入口体现在持久化文件、更新器、启动恢复路径与 WP-12（见 `persistence` / `artifact` 行和场景 S8）。
- `failure_behavior` 是按归属类别填入的策略建议（如模块未安装不注册工具/不启动服务、宿主能力缺失不静默回退），尚未逐条核对真实错误路径；`proposed_authorization` 只是粗粒度建议（engine-mediated / module-grant / host-native / one-shot-local），不等同于最终权限设计。
- `proposed_owner` 是目标包/角色（engine、module:*、host:*、ui:shared、migration），未指定到人；CSV 保留了 `existing_owner`（盘点工具给出的调用边界）与同源测试文件名，供人工签字复核。

## 代表性命令追踪

见 [command-traces.md](command-traces.md)：7 条样例分别落在 general / coding / team / bot-channels / scheduler / platform-adapter，用于验证归属建议与真实调用链一致。

## 场景集与首轮证据

见 [scenarios.md](scenarios.md)：8 个脱敏本地场景及统一记录格式。已用正式 CLI + 本地流式模型夹具录制两轮 Web 场景：首轮 7 项断言通过（含流式中途重载、审批前不写入、批准后真实改文件、重启后恢复且不重放提交），证据在 [evidence/web-workspace](evidence/web-workspace)；第二轮 3 项断言通过，补齐 S4 拒绝（文件不变、回合结束）与取消（迟到输出不显示、会话可继续），证据在 [evidence/web-deny-cancel](evidence/web-deny-cancel)；第三轮用 CLI `run --preset` 录制 S1 无 Git 资料目录（仅暴露文件工具、生成摘要、源文件不变），11 项断言通过，证据在 [evidence/cli-s1-docs](evidence/cli-s1-docs)；第四轮录制 S3 大差异（150→300 行，审批前后文件校验、差异首尾渲染，证据在 [evidence/web-s3-large-diff](evidence/web-s3-large-diff)）；第五轮录制 S1 真正禁用编程模块（`[modules] coding=false`，12 项断言通过，证据在 [evidence/cli-s1-module-disabled](evidence/cli-s1-module-disabled)）；第六轮录制 S2 长编程会话（5 轮 × 5 次工具调用，历史提交 209 条/最后序号 234，超过 3×32 页；`--resume` 后序号连续推进且旧笔记未被重写，9 项断言通过，证据在 [evidence/cli-s2-long-session](evidence/cli-s2-long-session)）；第七轮录制 S8 全新安装（空用户目录、断网代理、`use_capability` 探测 coding 工具可用且无 browser 能力；停用/卸载墓碑场景下配置启用浏览器并指向假 Chrome 脚本也不复活、不启动外部 Chrome，10 项断言通过，证据在 [evidence/cli-s8-fresh-install](evidence/cli-s8-fresh-install)）；第八轮录制 S1 的 ACP 同任务对照（真实 ACP stdio 会话、关闭编程模块、读两份会议记录并获批写 `summary.md`，14 项断言通过，摘要 SHA-256 与 CLI 记录一致 `92a32c0e…`，证据在 [evidence/acp-s1-module-disabled](evidence/acp-s1-module-disabled)）；第九轮录制 S1 的 Web 同任务对照（真实 `deepzora web` + 无头 Chromium、关闭 coding 模块、审批前文件不存在、Confirm 后写入 `summary.md`，10 项断言通过，摘要 SHA-256 仍为 `92a32c0e…`，证据在 [evidence/web-s1-module-disabled](evidence/web-s1-module-disabled)）。说明见 [evidence/README.md](evidence/README.md)。2026-12-21 在按 `e1a34b17e` 重建的打包候选上重跑 S1 与 S2 Electron 分页：S1 13/13，S2 19/19（`evidence/electron-s2-pagination/packaged-app/`）。2026-12-21 用当前 CLI 二进制复跑 CLI S1 11/11、CLI 禁用编程模块 12/12、ACP 禁用编程模块 14/14 与 Web 禁用编程模块 10/10（四面摘要 SHA-256 均为 `92a32c0e…`，证据 `evidence/cli-s1-docs/`、`evidence/cli-s1-module-disabled/`、`evidence/acp-s1-module-disabled/`、`evidence/web-s1-module-disabled/` 已刷新）；另复跑全新安装 S8 10/10（禁停/墓碑不复活浏览器、假 Chrome 不启动）与 CLI 长会话 S2 9/9（5 轮×5 工具调用、历史超过 3×32 页、续跑序号连续且旧笔记不改写），证据 `evidence/cli-s8-fresh-install/`、`evidence/cli-s2-long-session/` 已刷新；同时刷新 Web 拒绝/取消（3 项 PASS）、S3 大差异（150→300 行审批/差异预览 PASS）与 Web 长会话分页 S2 15/15（100 轮、每页 32、3 页驻留上限、重载恢复最新页）；另复跑 S5/S6/S7 集成场景 **6/6、5/5、6/6**（加密团队密钥迁移后解密且不泄漏、bot 渠道、心跳租约）；证据 `evidence/web-deny-cancel/`、`evidence/web-s3-large-diff/`、`evidence/web-s2-pagination/`、`evidence/s5-s7-secrets-bots-scheduler/` 已刷新。S5–S7 已由 `scripts/refactor-baseline-s5-s7.py` 录制真实迁移/加密、渠道会话与心跳租约场景（证据 `evidence/s5-s7-secrets-bots-scheduler`）；S2 的 Web 默认 React 工作台长会话翻页已由 `scripts/refactor-baseline-web-s2-pagination.py` 录制（100 轮、每页 32 条目、3 页驻留上限，15 项断言通过，证据 `evidence/web-s2-pagination`）；S1 的 Electron 同任务对照已由 `scripts/refactor-baseline-electron-s1.mjs` 录制（真实 Electron 壳 + Go 桌面服务，关闭 coding 模块，审批前不写、Confirm 后写入，摘要 SHA-256 同 CLI `92a32c0e…`，13 项断言通过，证据 `evidence/electron-s1-module-disabled`）；S2 的 Electron 桌面翻页已由 `scripts/refactor-baseline-electron-s2-pagination.mjs` 录制（100 轮，应用重启后恢复最新页，3 页驻留上限与驱逐，19 项断言通过，证据 `evidence/electron-s2-pagination`）。

## 复现命令

```sh
cd /Users/work/Desktop/deepzora
git rev-parse HEAD
go run ./tools/desktopinventory -check
python3 docs/plans/deepzora-refactor/wp-01/classify_inventory.py
```

## 测试引用复核进展

- 2026-12-20：为 4 条桌面偏好命令补充直接回归测试（`desktop/settings_app_test.go` 的 `SetCloseBehavior`、`SetStatusBarStyle`、`SetStatusBarItems`、`SetDesktopTelemetry`，覆盖持久化与非法值不覆盖），自动测试引用 595→599/671，缺失 76→72。
- 2026-12-20：新增 `desktop/frontend/src/__tests__/host-event-markers.test.tsx`，覆盖 `DesktopCloseBehaviorHint` 订阅 `desktop:shell-status`、`onUpdaterProgress` 的 `updater:progress` 载荷与 `onFilesDropped` 的 `data-native-drop-target` 命中/忽略行为，自动测试引用 599→603/671，缺失 72→68。
- 2026-12-20：新增 `desktop/persistence_layout_test.go`，覆盖 `desktop-zoom.json`（含 zoom 命令往返）、`fork-operations.json`、`mcp-registry-v0.1.json`、团队 `memory/review.json` 与 `service.lock`（真实 `RunWeb` 持锁拒绝），自动测试引用 603→608/671，缺失 68→63；其中两条 zoom 命令的引用由前端引用转为更直接的 Go 符号引用。
- 2026-12-20：新增 `scripts/release-desktop-jobs.test.mjs`，校验 `release-desktop.yml` 12 个作业集合、resolve 输出、orchestrated/standalone 审批门、signing-contract 依赖与指纹、Windows 构建/签名/旧版交接门、Intel 验证与签名证明作业依赖，自动测试引用 608→617/671，缺失 63→54。
- 2026-12-20：新增 `desktop/command_boundaries_test.go`，覆盖缺失 tab/非法输入失败关闭的记忆、团队消息、任务目录、目标、工具恢复、MCP App、权限撤销、presented 文件、回退与凭据诊断等 30 条命令，自动测试引用 617→647/671，缺失 54→24。
- 2026-12-20：扩展 `desktop/command_boundaries_test.go`，覆盖缺失会话的搜索/窗口/消息字段读取以及缺失 tab 时的剪贴板/粘贴/草稿图像命令拒绝，自动测试引用 647→656/671，缺失 24→15。
- 2026-12-20：扩展 `desktop/command_boundaries_test.go`，覆盖未知群组/成员的 `ContinueTeamGroup`/`StopTeamGroup`/`StopTeamSeat` 拒绝，自动测试引用 656→659/671，缺失 15→12。
- 2026-12-20：新增只读桌面命令 `Modules`（暴露 coding/browser/team/scheduler/bots 的 installed/enabled/source），契约、前端绑定与预览 mock 已更新，盘点增至 672 条/567 命令，自动测试引用 671→672/672，general 476→477（command 442→443）、sibling-file 312→313。
- 2026-12-20：建立 `review-decisions.json` 人工复核台账并接入分类器；复核全部 105 条非命令条目、91 条模块命令（coding/team/bot-channels/scheduler/browser）与 33 条 platform-adapter 命令，共 229/672 行 `reviewed`；随后按 116 个源文件分组复核其余 443 条 general/engine 命令，并对 25 条含主题/浏览器预览/命令/语言/历史窗口等疑似关键词的命令逐项确认均为核心/共享 UI 能力，台账增至 672/672 `reviewed`、`proposed` 0；自动测试引用保持 672/672。
- 2026-12-20：人工语义复核修正 `RestoreGraphiteAppearance` 归属：`legacy-migration` → `general`/engine（主题重置，非旧版迁移），`general` 479→480、`legacy-migration` 1→0；随后复核平台事件：`updater:progress`/`desktop:shell-status` → platform-adapter/`host:desktop`，`app:open-settings`/`desktop:resync` → platform-adapter/`host:desktop-shell`，最终 `general` 476、`platform-adapter` 97；`review_state` 仍为 proposed。
- 2026-12-20：新增 9 个壳文件同级测试（`zoom_factor_test.go`、`desktop_shell_status_test.go`、`external_opener_icon_test.go`、`host_endpoint_other_test.go`、`host_endpoint_windows_test.go`、`app_identity_windows_test.go`、`superseded_relaunch_test.go`、`system_quit_test.go`、`tray_common_test.go`），自动测试引用 659→671/671，缺失 12→0；Windows 桌面测试包 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c ./desktop` 编译通过（未在 Windows 运行）。

## 尚未完成（进入验收前必须补齐）

1. ~~人工复核 CSV 中全部 672 行的归属与失效策略~~（已完成：reviewed 672 / proposed 0，见 `review-decisions.json`；自动测试引用 672/672；`legacy-migration` 与 4 条平台事件误分已修正）；后续仅在盘点新增或变更时按台账增量复核。
2. ~~核实正式版 0.0.16 与基线的实际差异~~（已完成：见上）。
3. 维护跨面同任务对照：S1 现覆盖 CLI（预设近似 + 模块禁用）、ACP（14 项）、Web（10 项）与 Electron（13 项），摘要 SHA-256 一致 `92a32c0e…`；S2 覆盖 CLI 长会话恢复（9 项）、Web 默认 React 工作台翻页（15 项）与 Electron 桌面翻页（20 项，含应用重启）。后续 WP-11/13 的真实 Rust 桌面与候选安装包 UI 需重跑同样场景；S5–S7 仍为测试驱动的迁移/渠道/租约场景，未在真实 Electron UI 中演练。
4. ~~补充事件参数、宿主反向调用、后台任务、文件格式与更新路径的清单~~（已完成首版：[supplementary-inventory.md](supplementary-inventory.md)，含 10 条 Go 事件与 11 条前端订阅、按能力族汇总的 `host/*` 反向调用与 `desktop/hostEvent`、11 类后台任务、16 条持久化文件格式及更新检查/应用/恢复路径；仍按盘点复核要求随 WP-05/09/11/13 更新）。
