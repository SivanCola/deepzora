# 基线场景记录：Web 工作区（S2/S4 部分）

记录时间：2026-12-18。命令：

```sh
make build
python3 scripts/test-web-workspace.py bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/web-workspace
```

使用临时目录、本地 OpenAI 兼容流式模型夹具（4 次模型请求、无真实凭据/生产访问），通过正式 CLI 的 `deepzora web --no-open` 启动真实服务，由无头 Chromium 操作 Web 工作台。脚本返回 0，全部断言通过：

1. PASS packaged UI, real service, authentication, token removal
2. PASS streaming and reload recovery during an active turn
3. PASS tool approval, real file mutation and workspace change inspection
4. PASS persisted session recovery without replaying a submission
5. PASS service shutdown surfaces connection loss
6. PASS session recovery after a full service restart without replay
7. PASS authenticated Web runs without preview data across reloads and restarts

## 产物

| 文件 | 说明 |
| --- | --- |
| `protocol.json` | 1009 条 WebSocket 帧（direction + data），可用于后续对照事件序列与载荷 |
| `model-requests.json` | 4 次模型请求载荷 |
| `service.log` | CLI 服务日志 |
| `startup.png` / `write-pending.png` / `completed.png` / `service-restarted.png` | 各关键状态截图 |
| `startup.txt` | 启动页可见文本 |
| `browser-errors.json` | 空数组（无 pageerror） |
| `console.txt` | 空文件（无浏览器控制台输出） |

## 第二轮记录：Web 拒绝与取消（S4 补齐）

记录时间：2026-12-18。命令：

```sh
python3 scripts/refactor-baseline-web.py bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/web-deny-cancel
```

同一套临时夹具 + 本地流式模型，断言全部通过：

1. PASS deny approval keeps file unchanged and turn completes——审批前 `deny-proof.txt` 未变；选择 Deny 并确认后文件仍为原文，审批卡片消失，回合正常结束。
2. PASS cancellation suppresses late provider output——流式首块出现后点击停止，提供方后续发出的迟到文本未进入界面。
3. PASS session accepts a new turn after cancellation——取消后同一会话可继续发送并完成新回合。

产物：`web-deny-cancel/`，5 次模型请求、601 条 WebSocket 帧、无浏览器异常/控制台输出，含 `deny-pending.png`、`denied.png`、`cancelled.png`、`after-cancel.png` 截图与 `protocol.json`/`model-requests.json`/`service.log`。

复现脚本：[scripts/refactor-baseline-web.py](../../../../../scripts/refactor-baseline-web.py)（仅本地测试服务与占位凭据）。

## 第三轮记录：S1 无 Git 资料目录（CLI 预设近似）

记录时间：2026-12-18。命令：

```sh
python3 scripts/refactor-baseline-cli.py bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/cli-s1-docs
```

临时无 Git 资料目录含两份中文会议记录；用户预设 `docs-organizer`（`complete: true`，`tools: [ls, glob, grep, read_file, write_file]`）；本地流式模型夹具按固定序列调用 `read_file`×2 → `write_file` → 结束，CLI 以 `run --preset docs-organizer --events-jsonl` 执行（1.44 秒）。11 项断言全部通过：

- 进程退出 0；`run_done.ok == true`，共 34 条 JSONL 事件、4 次模型请求、3 条 `tool_result`。
- 模型收到的工具仅为 `read_file`、`write_file` 与元工具 `use_capability`，未暴露 bash/Git/终端等工具。
- 实际工具调用为 `read_file`、`read_file`、`write_file`；生成的 `summary.md` 内容与预期一致（SHA-256 `92a32c0e…`）。
- 两份源会议记录哈希不变，未创建 `.git`。

产物在 `cli-s1-docs/`：`result.json`、`events.jsonl`、`model-requests.json`、`stdout.txt`、`stderr.txt`、`summary.md`。

**限定说明**：这是用 CLI 预设限制可见工具的基线验证，不是 WP-05/09 的“安装并禁用编程模块”最终验收；模块级禁用、后台进程不启动、恢复旧编程会话关闭专用工具仍需在 WP-05/09 落地后重跑。

## 第四轮记录：S3 大差异（Web）

记录时间：2026-12-18。命令：

```sh
python3 scripts/refactor-baseline-s3.py bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/web-s3-large-diff
```

临时仓库含 150 行中文 `large-diff.txt`；先执行一轮普通对话建立会话检查点基线，再让本地模型夹具按 `read_file` → `write_file` 将其改写为 300 行；通过 Web 审批后打开该文件的差异卡片。断言全部通过：

- 审批前文件保持 150 行旧内容；确认后文件为 300 行新内容。
- 差异预览包含旧文件第 150 行与新文件第 300 行（首尾均渲染）。
- 4 次模型请求、655 条 WebSocket 帧；最大帧 84,489 字节，最大模型请求载荷 62,339 字节；无浏览器异常。
- 差异区域实测 `scrollHeight = clientHeight = 8579`（当前视口下整段差异直接展开，未出现内部滚动条；页面自身可滚动）。

产物在 `web-s3-large-diff/`：`result.json`、`pending.png`、`diff-preview.png`、`protocol.json`、`model-requests.json`、`service.log` 等。


## 第五轮记录：S1 真正禁用编程模块（CLI）

记录时间：2026-12-18。命令：

```sh
go build -o /tmp/wp01bin/deepzora ./cmd/deepzora
python3 scripts/refactor-baseline-cli-module-disabled.py /tmp/wp01bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/cli-s1-module-disabled
```

在用户配置中写入 `[modules] coding = false`，无预设、无 Git 资料目录、本地流式模型夹具执行读取两份会议记录并写 `summary.md`。12 项断言全部通过：退出 0、摘要内容与哈希正确（`92a32c0e…`）、源文件不变、未创建 `.git`、provider 可见工具不含 `code_index/delete_symbol/review/security_review/lsp_*`、通用提示词为 general-purpose AI agent（非 coding agent）、实际工具调用为 `read_file/read_file/write_file`、3 条 tool_result、4 次模型请求、`run_done.ok=true`、环境变量不变。产物在 `cli-s1-module-disabled/`。

## 第六轮记录：S2 长编程会话（CLI `--resume`）

记录时间：2026-12-18。命令：

```sh
go build -o /tmp/wp01bin/deepzora ./cmd/deepzora
python3 scripts/refactor-baseline-cli-long-session.py /tmp/wp01bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/cli-s2-long-session
```

本地 Git 仓库与本地流式模型夹具，连续 5 轮会话（第 2–5 轮用 `--resume <sessionId>`），每轮 5 次工具调用（4 次 `read_file` + 1 次写 `notes/turn-N.md`）。9 项断言全部通过：5 轮均退出 0、`run_done.ok=true`、每轮 5 条 `tool_result`、5 个唯一 `tool_dispatch` 工具 ID、事件 `sequence` 从 1 单调递增、每轮笔记生成；恢复前会话存储 `commitCount=209` / `lastSequence=234`（超过 3×32 页阈值 96），恢复后 `commitCount=261` / `lastSequence=292` 且无重置；第 5 轮首个模型请求包含前 4 轮 user 历史；恢复后旧 4 份笔记的哈希与 mtime 均未变化；总模型请求数 30（5 轮 × 6）。产物在 `cli-s2-long-session/`：`result.json`、`events-turn-1..5.jsonl`、`stderr-turn-*.txt`、`offset-index-before/after.json`、`manifest-before.json`、`provider-request-counts.json`。

**限定说明**：这是 CLI 长会话存储/恢复与事件序号基线，不等于 Web/桌面 UI 的 3×32 翻页驻留实录；UI 滚动与翻页契约由 WP-11 Rust 工作台状态测试覆盖。

## 第七轮记录：S8 全新安装（CLI 空用户目录 + 断网代理）

记录时间：2026-12-18。命令：

```sh
python3 scripts/refactor-baseline-cli-fresh-install.py /tmp/wp01bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/cli-s8-fresh-install
```

空 `DEEPZORA_HOME/STATE/CACHE/HOME`，把 `HTTP(S)_PROXY` 指向关闭端口且仅放行 localhost 模型夹具，三个案例均各 3 次模型请求：fresh（空用户目录）、disabled-browser（`plugin-packages.json` 中 browser 安装但禁用，同时配置 `[browser] enabled=true` 与假 Chrome 路径）、uninstalled-browser（`plugin-center.lock.json` 墓碑移除官方模块，并保留 `state/browser`、`state/team/roster.json`、`state/heartbeat-tasks.json` 旧使用标记）。10 项断言全部通过：三案例退出 0、`run_done.ok=true`、共 3 次请求；`use_capability` search `code_index` 均返回 `tool:code_index`（预装编程模块可用）；search `browser` 及 provider-visible 工具面均无 `browser_*` 能力；fresh 后 home 下无 `plugin-packages.json`/`plugins`/`plugin-center.lock.json`；假 Chrome 标记脚本在全部案例中未被触发；进程环境变量与初始一致。产物在 `cli-s8-fresh-install/`：`result.json`、`events-*.jsonl`、`stderr-*.txt`。

**限定说明**：这是 CLI 空目录与模块门禁基线；真实安装包体积/桌面后台服务启动与三平台离线安装归 WP-09/13。

## 第八轮记录：S1 ACP 同任务对照（关闭编程模块）

记录时间：2026-12-18。命令：

```sh
python3 scripts/refactor-baseline-acp-module-disabled.py /tmp/wp01bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/acp-s1-module-disabled
```

复用 WP-07 的非 Go ACP 宿主客户端，经真实 `deepzora acp` stdio 会话在同一无 Git 资料目录执行与 CLI S1 相同的两份中文会议记录整理任务，用户配置 `[modules] coding=false`、`[permissions] ask=["write_file"]`。14 项断言全部通过：`initialize`/`session/new` 成功、`session/prompt` 结束原因为 `end_turn`、流式输出包含 `SUMMARY_DONE`、摘要写入内容与 CLI 完全一致（SHA-256 `92a32c0e…`）、源记录哈希不变且未创建 `.git`、provider 可见工具不含编码专用工具且包含 `read_file/write_file/bash/use_capability`、系统提示为 general-purpose AI agent、实际调用 `read_file/read_file/write_file`、4 次模型请求、写文件触发权限请求、进程环境变量与初始一致。产物在 `acp-s1-module-disabled/`：`result.json`、`model-requests.json`、`permission-requests.json`、`engine.stderr.log`。

**限定说明**：这是 CLI 与 ACP 在同一任务上的对照；Web/Electron 的同一任务对照仍待录制。

## 第九轮记录：S1 Web 同任务对照（关闭编程模块）

记录时间：2026-12-18。命令：

```sh
node scripts/build-web-ui.mjs && go build -o /tmp/wp01bin/deepzora ./cmd/deepzora
python3 scripts/refactor-baseline-web-module-disabled.py /tmp/wp01bin/deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/web-s1-module-disabled
```

使用真实 `deepzora web --no-open --dir <无 Git 资料目录>` 与本地流式模型夹具，用户配置 `[modules] coding=false`、`[permissions] ask=["write_file"]`，无头 Chromium 提交与 CLI/ACP 相同的中文摘要任务。10 项断言全部通过：审批前 summary.md 不存在、点击 Confirm 后写入内容与 CLI 完全一致（SHA-256 `92a32c0e…`）、两份源会议记录哈希不变、未创建 `.git`、系统提示为 general-purpose AI agent、暴露工具无编码专用工具、实际调用 `read_file/read_file/write_file`、4 次模型请求、无 pageerror。产物在 `web-s1-module-disabled/`：`result.json`、`model-requests.json`、`protocol.json`、`pending.png`、`done.png`、`service.log`。

**限定说明**：Web 工作区语言固定英文以匹配现有审批按钮；同任务现已覆盖 CLI、ACP、Web 三面，Electron 面待录制。

## 第十轮记录：S5–S7 团队密钥/机器人/定时任务（迁移与服务测试驱动）

记录时间：2026-12-19。命令：

```sh
python3 scripts/refactor-baseline-s5-s7.py --evidence docs/plans/deepzora-refactor/wp-01/evidence/s5-s7-secrets-bots-scheduler
```

脚本运行真实 Go 集成/服务测试并把原始 `go test -json` 日志与统一格式 `result.json` 写入 `s5-s7-secrets-bots-scheduler/`：

- **S5（6/6）**：新增 `internal/migration/team_secret_upgrade_test.go` 验证真实 AES-GCM 受保护团队密钥槽与元数据先落盘且不含明文、经 `migration.Migrator.Run` 复制到新 home、新 vault 解锁并读回原值、迁移文件保持 0600、`secrets.Masker()`/`RedactError` 不泄露明文；同时运行配置槽保护/不导出与团队授权重载/脱敏测试。
- **S6（5/5）**：运行桌面 Bot 配置不返回秘密、未授权/过期绑定拒绝、复用既有会话并去重、旧命令不重放、保存/启用/重连/重启意图测试；使用临时 home 与 fake transport，不连接真实外部渠道。
- **S7（6/6）**：运行心跳跨引擎租约、租约覆盖运行状态持久化、交接后重新校验、删除在下一 tick 前被观察、任务创建持久化新会话主题，以及团队排程输入来源上限/重复准入测试。

**限定说明**：S5–S7 为测试驱动迁移/服务场景证据，不是真实 Electron 窗口手工交互或真实墙钟/系统睡眠演练；S2 的桌面 UI 翻页实录与 Electron 同任务对照仍未录制。

## 第十一轮记录：S2 Web UI 历史翻页（默认 React 工作台）

记录时间：2026-12-19。命令：

```sh
go build -o /tmp/wp01-deepzora ./cmd/deepzora
python3 scripts/refactor-baseline-web-s2-pagination.py /tmp/wp01-deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/web-s2-pagination
```

使用临时工作区、本地 OpenAI 兼容 SSE 模型夹具与真实 `deepzora web --no-open --dir <workspace>` 服务，无头 Chromium 在默认 React 工作台先写入 100 轮 `PAGE_SEED_000..099` / `PAGE_REPLY_000..099`，刷新从持久化存储恢复。React 历史窗口每页读取 32 条目、最多驻留 3 页（96 条目，按简单 user+assistant 轮次最多 48 轮）。进入 reader 模式后执行 6 次 “Load earlier messages” 与 1 次 “Load newer messages”，再刷新验证。15 项断言全部通过：

- 初始页受 32 条目约束且停在最新（`Turns 86–100 of 100`），更早按钮可见，无更新控件。
- reader 模式下依次 `70–100`、`54–100`；第 3 次加载触发 3 页上限并驱逐最新页为 `38–84`，`Load newer messages` 出现，保留跨度 47 轮 ≤ 48 轮上限。
- 继续更早加载依次 `22–68`、`6–52`、`2–36`；更早按钮消失，最早回复 `PAGE_REPLY_000` 已加载，驻留窗口仍受上限约束。
- 点击 1 次更新加载回到 `22–68`（向最新方向移动且仍受上限约束）。
- 干净刷新恢复最新页 `86–100 of 100` 与最新回复；100 次模型请求无重复；无 pageerror/控制台输出。

产物在 `web-s2-pagination/`：`result.json`、`model-requests.json`（每次请求的标记、消息数与载荷字节摘要）、`history-protocol.json`（146 条历史窗口相关 WebSocket 帧）、`protocol-summary.json`（全部 13,361 帧的收发计数与发送方法计数）、`page-1.png`、`older-click-1..3.png`、`older-exhausted.png`、`newer-step.png`、`reload-restored.png`、`seeded-latest.png`、`service.log`、`browser-errors.json`、`console.txt`。

**限定说明**：本地夹具与无头 Chromium 下的默认 React Web 工作台实录，不是 Electron/Rust 桌面端 UI 对照，也不覆盖 Firefox/Safari/Edge 与真实 OS 输入/读屏交互；完整原始模型请求与全部协议帧约 17 MB，脚本现只落盘请求摘要与历史窗口协议子集（`result.json` 的 100 次请求与断言覆盖计数）。

## 第十二轮记录：S1 Electron 同任务对照（关闭编程模块）

记录时间：2026-12-20。命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-s1.mjs --evidence docs/plans/deepzora-refactor/wp-01/evidence/electron-s1-module-disabled
```

使用真实 Electron 45.6.2 壳（`desktop/electron`）+ Go 桌面服务 + 内置 React 渲染器，临时 home/workspace 与本地 SSE 模型夹具执行与 CLI/ACP/Web 相同的无 Git 会议记录整理任务，配置 `[modules] coding=false`、`[permissions] ask=["write_file"]`。13 项断言全部通过：

- 真实 Electron 窗口 `deepzora://app/index.html`，合同摘要 `sha256:e6cdc048…`（566 commands，protocolVersion 11），渲染器无 Node 全局；壳关闭后 Go 服务子进程退出。
- 审批前 `summary.md` 不存在；点击 Confirm 后写入内容与 CLI/ACP/Web 一致（SHA-256 `92a32c0e…`）；两份源会议记录哈希不变、未创建 `.git`。
- 首请求系统提示为 general-purpose AI agent、非编码提示词；provider 可见工具无 `code_index/delete_symbol/review/security_review/init/lsp_*`；实际调用 `read_file/read_file/write_file`，共 4 次模型请求；无 pageerror。

产物在 `electron-s1-module-disabled/`：`result.json`、`model-requests.json`（每次请求的工具名/系统提示摘要/步骤/消息数）、`pending.png`、`done.png`、`browser-errors.json`、`console.txt`（含 Electron 开发模式 CSP 警告）。

## 第十三轮记录：S2 Electron 桌面历史翻页（应用重启恢复）

记录时间：2026-12-20。命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-s2-pagination.mjs --evidence docs/plans/deepzora-refactor/wp-01/evidence/electron-s2-pagination
```

同一 Electron 壳/Go 桌面服务/本地 SSE 夹具，经 UI 写入 100 轮后关闭并重新启动整个 Electron 应用（壳 + Go 服务），从持久化存储恢复同一会话并停在最新页，然后执行与 Web S2 相同的 reader 模式翻页序列。19 项断言全部通过：

- 应用重启后恢复会话与最新回复 `PAGE_REPLY_099`，范围 `Turns 86–100 of 100`；重启前后模型请求数保持 100（无重复）。
- 翻页范围与 Web 一致：`70–100`、`54–100`、`38–84`（第 3 次触发 3 页上限并驱逐最新页）、`22–68`、`6–52`、`2–36`（更早按钮消失，`PAGE_REPLY_000` 已加载）、更新一页 `22–68`、渲染器 reload 恢复 `86–100`。
- 初始页受 32 条目约束、更早分页全程保持 3 页驻留上限（最多 48 轮）、更新分页向最新移动、无 pageerror；壳关闭后 Go 服务子进程退出。

产物在 `electron-s2-pagination/`：`result.json`、`model-requests.json`（100 次请求标记/消息数/字节摘要）、8 张状态截图（`seeded-latest.png`、`page-1.png`、`older-click-1..3.png`、`older-exhausted.png`、`newer-step.png`、`reload-restored.png`）、`browser-errors.json`、`console.txt`（含 Electron 开发模式 CSP 警告）；`packaged-app/` 为同一脚本对本地未签名候选 `Deepzora.app` 的 19/19 断言重跑证据。

**限定说明**：第十二/十三轮为未打包 Electron 开发壳（`DEEPZORA_DEV=1`），不等同于签名 DMG/三平台安装包 UI 验收，也不覆盖真实 OS 输入法/读屏/系统剪贴板；Rust 桌面端（WP-11/13）仍需录制同场景。

## 覆盖与缺口

- 覆盖：S5 团队密钥受保护槽迁移/解密/脱敏（6 项测试，第十轮）；S6 已配置机器人配置/会话边界（5 项，第十一轮同脚本）；S7 定时任务租约/交接与团队排程（6 项，第十二轮同脚本）。
- 覆盖：S4 在 Web 面的允许、拒绝、取消三条路径——待审批时文件不变且重载不绕过；批准后真实改写；拒绝后文件保持原样且回合结束；取消后迟到输出不显示且会话可继续。另覆盖流式中途重载/服务重启后的会话恢复且不重放提交。S1 以 CLI 预设限制工具的方式覆盖无 Git 资料目录的读取→生成摘要流程（模块禁用验收待 WP-05/09）。
- 覆盖：S2 长会话在 CLI `--resume` 下的存储超过 3×32 页、历史完整、序号连续推进与旧笔记不被重写（9 项断言）；以及 Web 默认 React 工作台 100 轮历史窗口翻页、3 页驻留上限与最新页驱逐、最早页耗尽、更新方向翻页与重载恢复最新页（15 项断言，第十一轮）。
- 覆盖：S8 空用户目录断网启动、仅有 coding 预装、停用配置不能重新启用、卸载墓碑不因旧数据复活且不启动假 Chrome（10 项断言）。
- 覆盖：S1 同一任务在 CLI、ACP（真实 stdio）、Web（真实工作区 + 无头 Chromium）与 Electron（真实壳 + Go 桌面服务 + 内置 React 渲染器）均关闭编程模块、使用通用提示词、获批写入摘要且摘要哈希一致（ACP 14 项、Web 10 项、Electron 13 项断言）。
- 覆盖：S2 Electron 桌面 100 轮历史翻页与应用重启恢复（19 项断言，第十三轮）；与 Web S2 的 100 轮翻页范围序列一致。
- 覆盖：S3 在 Web 面的 150→300 行大差异预览（审批前后文件校验、首尾差异文本、协议/请求载荷大小与差异区域尺寸）。
- 覆盖：S1 真正禁用编程模块的正式 CLI 场景（12 项断言通过，见上）；旧编程会话恢复后的工具关闭由 WP-09 boot 测试覆盖。
- 覆盖：S5–S7 测试驱动场景（见第十轮；`s5-s7-secrets-bots-scheduler/{s5-team-secrets,s6-bot-channels,s7-scheduler}/result.json`），以及 WP-12 迁移演练中的密文/渠道/心跳字节与权限保留。
- 未覆盖：后续 Rust 桌面端（WP-11/13）与签名/候选安装包 UI 的同任务对照；真实系统睡眠/墙钟调度与真实外部机器人渠道；真实 OS 输入法/读屏/系统剪贴板。上述仍为待录制/待平台验收。
- 证据为本地夹具输出；脚本创建的临时工作区不在本目录内。
