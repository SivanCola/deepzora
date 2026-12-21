# WP-01 脱敏本地场景集

状态：8 个场景已定义。已录制 Web 工作区两轮证据：首轮 7 项断言通过（S2/S4 部分，[evidence/web-workspace](evidence/web-workspace)）；第二轮 3 项断言通过，补齐 S4 拒绝与取消路径（[evidence/web-deny-cancel](evidence/web-deny-cancel)）；S5–S7 已由 `scripts/refactor-baseline-s5-s7.py` 录制（[evidence/s5-s7-secrets-bots-scheduler](evidence/s5-s7-secrets-bots-scheduler)）；S2 的 Web 默认 React 工作台 100 轮历史翻页已由 `scripts/refactor-baseline-web-s2-pagination.py` 录制（15 项断言通过，[evidence/web-s2-pagination](evidence/web-s2-pagination)）；S1 与 S2 的 Electron 真实壳对照已分别由 `scripts/refactor-baseline-electron-s1.mjs`（13 项断言）与 `scripts/refactor-baseline-electron-s2-pagination.mjs`（19 项断言，含应用重启）录制（[evidence/electron-s1-module-disabled](evidence/electron-s1-module-disabled)、[evidence/electron-s2-pagination](evidence/electron-s2-pagination)）。Rust 桌面端与候选安装包 UI 交互尚未录制。所有输入均为合成/脱敏数据，只在临时目录与本地测试服务中运行，不访问生产账号或真实模型。

## 统一记录格式

每一轮场景在独立证据目录保存：

```json
{
  "scenario": "S1-no-git-docs",
  "baseline": "4cee6b17869e9744ac3f38335ef57391b702284d",
  "surface": "cli | web | acp | desktop-electron | sdk",
  "started_at": "ISO-8601",
  "inputs": {"workspace_sha256": "...", "config": "fixture-config.json", "model": "local-replay"},
  "stream_events": "events.jsonl  // 每行: seq, type, session, turn, payload_sha256",
  "provider_requests": {"count": 0, "tool_names": []},
  "approvals": [{"tool": "...", "decision": "allow|deny", "resolved_by": "user|policy"}],
  "files": [{"path": "...", "sha256_before": "...", "sha256_after": "..."}],
  "recovery": {"restart": true, "reopened": true, "duplicate_writes": 0, "result": "pending"},
  "result": "pending | pass | fail"
}
```

## 场景清单

| # | 场景 | 夹具要点 | 主要验证 | 预期结果（待录制） | 关联工作包 |
| --- | --- | --- | --- | --- | --- |
| S1 | 无 Git 资料目录（关闭编程模块） | 临时目录含`会议记录-A.md`与`会议记录-2.md`，无 `.git`；配置禁用编程模块、保留文件读写与摘要 | 通用 Agent 不依赖编程模块；流式事件、请求次数、生成摘要文件 | 两份记录可读，摘要写入获批文件，未误用 Git/代码工具 | 05, 06, 07 |
| S1 第五轮记录 | 无 Git 资料目录 + `[modules] coding = false` | `scripts/refactor-baseline-cli-module-disabled.py`：真实 CLI、无预设、本地模型夹具 | 禁用编程模块后的通用工具面、通用提示词、摘要写入与源文件不变 | **12 项断言通过**（证据 `evidence/cli-s1-module-disabled`） | 05, 06, 07, 09 |
| S1 第八轮记录 | 同一任务经 ACP stdio（真实引擎） | `scripts/refactor-baseline-acp-module-disabled.py`：复用 WP-07 非 Go ACP 宿主客户端，关闭 coding 模块，本地模型夹具 | 同 CLI 任务对照：工具面/通用提示词/批准写入/摘要哈希/请求次数 | **14 项断言通过**（4 次请求、摘要 SHA-256 与 CLI 一致，证据 `evidence/acp-s1-module-disabled`） | 05, 07, 09 |
| S1 第九轮记录 | 同一任务经真实 Web 工作区（无头 Chromium） | `scripts/refactor-baseline-web-module-disabled.py`：`deepzora web` + 本地模型夹具、关闭 coding 模块、写文件审批 | 同 CLI 任务对照：通用提示词/审批前不写/Confirm 后写/摘要哈希/无 .git | **10 项断言通过**（4 次请求、摘要 SHA-256 同 CLI，证据 `evidence/web-s1-module-disabled`） | 05, 07, 09, 11 |
| S2 | 长编程会话 | 本地 Git 仓库，多轮对话与工具调用，历史超过 1 页（每页 32 条基准） | 历史翻页、恢复、事件序号不重放 | 恢复后历史完整，无重复工具执行 | 11, 13 |
| S2/S4 首轮记录 | Web 工作区（短会话，非完整 S2） | 见 [evidence/README.md](evidence/README.md)：本地夹具、4 次模型请求、无头 Chromium | 流式中途重载、审批前不写入、批准后写入、服务重启恢复且不重放提交 | **7 项断言通过**（S4 仅允许路径；拒绝/取消与分页未覆盖） | 05, 06, 07 |
| S2 第六轮记录 | 长编程会话（CLI `--resume`） | `scripts/refactor-baseline-cli-long-session.py`：本地 Git 仓库、5 轮 × 5 次工具调用、本地流式模型 | 历史超过 3×32 页、恢复后历史完整、事件序号不重放、旧文件不重写 | **9 项断言通过**（恢复前 209 commits / 序号 234，恢复后 261 / 292；30 次请求；证据 `evidence/cli-s2-long-session`） | 11, 13 |
| S2 第十三轮记录 | Web 默认 React 工作台历史翻页 | `scripts/refactor-baseline-web-s2-pagination.py`：真实 `deepzora web` + 100 轮本地流式模型夹具 + 无头 Chromium，每页 32 条目、3 页驻留上限 | 翻页窗口、3 页上限与最新页驱逐、最早页耗尽、Load newer、重载恢复、请求不重复 | **15 项断言通过**（100 次请求；范围 86–100→70–100→54–100→38–84→22–68→6–52→2–36，证据 `evidence/web-s2-pagination`） | 11, 13 |
| S1 第十四轮记录 | Electron 桌面同任务对照（关闭编程模块） | `scripts/refactor-baseline-electron-s1.mjs`：真实 Electron 壳 + Go 桌面服务 + 本地 SSE 夹具，同一无 Git 资料任务与写审批 | 审批前不写、Confirm 后写入、摘要 SHA-256 同 CLI、源文件不变、无 `.git`、通用提示词与禁用编码工具、4 次请求、服务子进程随壳退出 | **13 项断言通过**（摘要 SHA-256 `92a32c0e…`，证据 `evidence/electron-s1-module-disabled`） | 05, 07, 11, 13 |
| S2 第十五轮记录 | Electron 桌面历史翻页（应用重启恢复） | `scripts/refactor-baseline-electron-s2-pagination.mjs`：真实 Electron 壳 + Go 桌面服务 + 100 轮本地 SSE 夹具，每页 32 条目、3 页驻留上限 | 应用重启恢复最新页、翻页窗口、3 页上限与最新页驱逐、最早页耗尽、Load newer、重载恢复、请求不重复 | **19 项断言通过**（100 次请求；范围同 Web：86–100→…→38–84→…→2–36，证据 `evidence/electron-s2-pagination`） | 11, 13 |
| S1 第三轮记录 | CLI 预设近似（无 Git 资料目录） | `scripts/refactor-baseline-cli.py`：两份中文会议记录、`docs-organizer` 预设、本地模型夹具 | 工具白名单、读取两份记录并写 `summary.md`、源文件不变、无 `.git` | **11 项断言通过**（预设限制，非模块禁用最终验收） | 05, 06, 07 |
| S3 | 大差异 | 约 300 行新增/修改的单文件差异 | 差异预览、滚动与复制、事件载荷大小 | 差异完整展示，滚动/复制无截断 | 02, 11 |
| S3 第四轮记录 | Web 大差异 | `scripts/refactor-baseline-s3.py`：150 行改 300 行、先建立会话基线 | 审批前后文件校验、差异首尾渲染、协议帧与请求大小、差异区域尺寸 | **通过**（4 次模型请求、655 帧；差异容器无内部滚动，整段展开） | 02, 11 |
| S4 | 待审批写入 | 现有文件`summary.md`；工具请求写入，等待人工决定 | 允许/拒绝两条路径、取消后落盘状态 | 拒绝不写入；允许只写一次；取消不写 | 05, 06, 07, 10 |
| S4 第二轮记录 | Web 拒绝与取消 | 见 [evidence/README.md](evidence/README.md)：`refactor-baseline-web.py` | 选择 Deny 确认；流式中点击停止后提供方继续发送迟到块 | **3 项断言通过**（拒绝后文件不变且回合结束；迟到输出不显示；取消后可发新回合） | 05, 06, 07 |
| S5 | 团队密钥 | 临时团队数据与测试加密密钥（非真实密钥） | 密钥保护、不落明文、升级后仍可解密 | 密钥仅在受保护存储中；日志/导出不泄露 | 09, 12 |
| S5 第十轮记录 | 团队密钥迁移与脱敏（真实迁移测试） | `scripts/refactor-baseline-s5-s7.py`：真实 AES-GCM 槽 + 迁移引擎复制到新 home + 新 vault 解锁 | 加密槽/元数据/密钥不明文、迁移后解密、0600 权限、Masker/RedactError 不泄露 | **6 项测试通过**（迁移解密、配置槽保护、无导出、团队脱敏/授权重载） | 09, 12 |
| S6 | 已配置机器人 | 测试渠道连接配置（占位凭据、假 endpoint） | 模块识别、启用状态、消息只回复原请求方 | 仅识别为已使用模块；未使用默认值不触发下载 | 09, 12 |
| S6 第十一轮记录 | 已配置机器人会话边界（桌面 Go 服务 + fake transport） | `scripts/refactor-baseline-s5-s7.py`：临时 home、测试渠道连接与 mock 模型 | 配置不返回秘密、拒绝未授权/过期绑定、复用会话并去重、不重放旧命令、重连意图 | **5 项测试通过**（不连接真实外部渠道） | 09, 12 |
| S7 | 定时任务 | 心跳任务 JSON（普通任务与团队任务各一条） | 调度恢复、团队依赖、交接不重复投递 | 重启后规则不变，团队任务不重发 | 08, 09, 12 |
| S7 第十二轮记录 | 定时任务租约与团队排程（真实 Go 服务测试） | `scripts/refactor-baseline-s5-s7.py`：临时心跳 JSON、跨引擎租约、团队排程夹具 | 跨引擎租约、持久化交接重校验、删除不复活、会话主题持久化、团队重复准入与上限 | **6 项测试通过** | 08, 09, 12 |
| S8 | 全新安装 | 空用户目录 + 安装包 | 只预装编程模块、断网启动、停用/卸载后不复活 | 无其他模块后台进程；离线基础功能可用 | 09, 13 |
| S8 第七轮记录 | 空用户目录 + 断网代理（CLI） | `scripts/refactor-baseline-cli-fresh-install.py`：空 home/state、本地模型夹具、`use_capability` 探测、假 Chrome 标记脚本 | 新装仅 coding；停用/卸载墓碑不复活；`[browser] enabled=true` 不触发外部 Chrome | **10 项断言通过**（3 案例各 3 次请求，证据 `evidence/cli-s8-fresh-install`） | 09, 13 |

## S5–S7 的覆盖与录制说明（第十二轮已录制测试驱动场景）

- **S5 团队密钥**（第十轮已录制）：`scripts/refactor-baseline-s5-s7.py` 运行迁移/配置/团队测试并写入 `evidence/s5-s7-secrets-bots-scheduler/s5-team-secrets/result.json`（6/6）；测试覆盖真实加密槽迁移、解密、0600 权限与 Masker/Redact 不泄露；仍无真实桌面 GUI 手工操作。`internal/config/team_secret_slots_test.go`、`team_secret_vault_test.go` 覆盖受保护槽读写与解锁续期，`internal/team/secrets_test.go`/`secret_masking_test.go` 覆盖授权重载与脱敏；`scripts/verify-wp12-migration.py` 验证 `.env` 0600 与迁移后权限保留。WP-12 迁移 CLI 演练已校验 `team/secrets.enc` 密文字节与 0600 权限原样复制；尚未录制真实临时团队加密密钥落盘→升级→解密→日志/导出不泄露的完整场景。
- **S6 已配置机器人**（第十一轮已录制）：同一脚本运行 `desktop` Bot 测试并写入 `s6-bot-channels/result.json`（5/5）；覆盖配置不返回秘密、未授权/过期绑定拒绝、会话复用去重、旧命令不重放与重连意图，不连接真实外部渠道。`internal/modules` 的 legacy upgrade 测试覆盖 `bot-channels/connections.json` 识别且 `bots` 依赖 `team`；`desktop` Bot 密钥边界测试覆盖不落明文、脱敏与轮换；`scripts/verify-wp12-migration.py` plan 识别 `botChannels`。WP-12 迁移 CLI 演练已校验 `bot-channels/connections.json` 字节与 0600 权限原样复制；尚未录制真实渠道配置只在原请求方回复的端到端场景。
- **S7 定时任务**（第十二轮已录制）：同一脚本运行 `desktop` heartbeat 与 `internal/team` 排程测试并写入 `s7-scheduler/result.json`（6/6）；覆盖跨引擎租约、持久化交接重校验、删除观察、主题持久化、团队重复准入与上限，不模拟真实系统睡眠/墙钟等待。`internal/modules` legacy upgrade 覆盖 `heartbeat-tasks.json` 识别；`desktop/heartbeat_test.go`、`heartbeat_persistence_test.go` 覆盖调度恢复、跨引擎租约与运行历史；`scripts/verify-wp12-migration.py` plan 识别 `heartbeatTasks`。WP-12 迁移 CLI 演练已校验 `heartbeat-tasks.json` 字节与 0644 权限原样复制；尚未录制普通任务与团队任务重启后不重复投递的完整场景。

## S2 Web UI 翻页说明（第十三轮已录制）

- `scripts/refactor-baseline-web-s2-pagination.py` 通过真实 `deepzora web --no-open --dir <临时工作区>` 驱动默认 React 工作台：先用本地 SSE 模型夹具在同一会话写入 100 轮，再刷新页面从持久化存储恢复，进入 reader 模式后点击 6 次 “Load earlier messages” 走完所有页，随后点击 1 次 “Load newer messages”，最后再次刷新验证恢复到最新页。
- React 历史窗口每页读取 32 条目（简单 user+assistant 轮次约 16 轮），驻留上限 `historyWindowPages = 3`（96 条目、最多 48 轮）。实录音次范围为 `Turns 86–100 of 100` → `70–100` → `54–100` → `38–84`（第 3 次点击触发上限并驱逐最新页）→ `22–68` → `6–52` → `2–36`（无更早按钮、最早回复 `PAGE_REPLY_000` 已加载）→ newer 一次 `22–68` → reload 恢复 `86–100`。
- 15 项断言全部通过：初始页受 32 条目约束、更早按钮可见、初始无更新控件、reader 模式、前两次更早加载扩展窗口、第 3 次保持 3 页上限并驱逐最新页、最早页耗尽、更早分页全程保持上限、更新分页向最新方向移动、重载恢复最新页、100 次模型请求无重复、无 pageerror。
- 产物在 `evidence/web-s2-pagination/`：`result.json`、`model-requests.json`（每次请求的标记/消息数/载荷字节摘要）、`history-protocol.json`（146 条历史窗口相关 WebSocket 帧）、`protocol-summary.json`（全部 13,361 帧的发送/接收与按方法计数）、8 张状态截图、`service.log`、`browser-errors.json`、`console.txt`。
- **限定说明**：这是默认 React Web 工作台在无头 Chromium 下的本地实录，不是 Electron 或 Rust 桌面端 UI，也不覆盖 Firefox/Safari/Edge 与真实 OS 交互；完整原始模型请求与全部协议帧体积较大（约 17 MB），脚本现仅落盘请求摘要与历史窗口协议子集。

## Electron 桌面场景说明（第十四/十五轮已录制）

- 两个脚本都使用仓库内 Electron 45.6.2 运行时（Playwright `_electron`）、真实 Go 桌面服务 `deepzora-desktop-service` 与内置 React 渲染器，临时 home/workspace 和本地 SSE 模型夹具（占位凭据，仅 localhost）。窗口 URL 为 `deepzora://app/index.html`，渲染器无 Node 全局；Electron 壳关闭后 Go 服务子进程退出。
- **S1 Electron（第十四轮）**：与 CLI/ACP/Web 相同的无 Git 会议记录整理任务，配置 `[modules] coding=false` 与 `[permissions] ask=["write_file"]`。审批前 `summary.md` 不存在，点击 Confirm 后写入内容与 CLI 逐字节一致（SHA-256 `92a32c0e…`），源文件哈希不变、未创建 `.git`，provider 可见工具无编码专用工具，实际调用 `read_file/read_file/write_file`，共 4 次模型请求，无 pageerror。
- **S2 Electron（第十五轮）**：与 Web S2 相同的 100 轮长会话。写入 100 轮后先完全关闭并重新启动 Electron 壳与 Go 服务，再从持久化存储恢复同一会话并停在最新页 `Turns 86–100 of 100`；随后 reader 模式下翻页：`70–100`、`54–100`、`38–84`（第 3 次触发 3 页驻留上限并驱逐最新页）、`22–68`、`6–52`、`2–36`（更早按钮消失，`PAGE_REPLY_000` 已加载）、更新一页 `22–68`、渲染器 reload 恢复 `86–100`。共 100 次请求且无重复，无 pageerror（`console.txt` 含 Electron 开发模式 CSP 警告，不影响断言）。
- 产物分别见 `evidence/electron-s1-module-disabled/` 与 `evidence/electron-s2-pagination/`。两者均为未打包开发壳（`DEEPZORA_DEV=1`），不等同于签名 DMG/三平台安装包 UI 验收，也不覆盖真实 OS 输入法/读屏/系统剪贴板；Rust 桌面端（WP-11/13）仍需录制同场景。

## 录制顺序建议

1. 先用现有 `scripts/test-web-workspace.py`（本机 Web 证据流）跑通本地模型夹具链路，确认可复用的请求计数与事件采集方式。
2. 再为 S1/S4 写独立夹具脚本，覆盖 CLI 与 ACP；S2/S3/S5–S8 在 WP-11/12 前补齐。
3. 同一输入在 CLI、Web、ACP、Electron（及后续 Rust 桌面）分别落一份同格式证据，作为 WP-07/13 的对照基线。
