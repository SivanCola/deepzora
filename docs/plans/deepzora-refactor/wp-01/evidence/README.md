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

## 覆盖与缺口

- 覆盖：S4 在 Web 面的允许、拒绝、取消三条路径——待审批时文件不变且重载不绕过；批准后真实改写；拒绝后文件保持原样且回合结束；取消后迟到输出不显示且会话可继续。另覆盖流式中途重载/服务重启后的会话恢复且不重放提交。
- 未覆盖：S1 无 Git 资料目录/关闭编程模块；S2 长会话分页；S3 大差异；S5–S8；CLI/ACP/Electron 及后续 Rust 桌面的同任务对照。上述仍为待录制。
- 证据为本地夹具输出；脚本创建的临时工作区不在本目录内。
