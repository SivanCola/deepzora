# S2 Web UI 历史翻页证据（默认 React 工作台）

记录时间：2026-12-19。复现命令：

```sh
go build -o /tmp/wp01-deepzora ./cmd/deepzora
python3 scripts/refactor-baseline-web-s2-pagination.py /tmp/wp01-deepzora --evidence docs/plans/deepzora-refactor/wp-01/evidence/web-s2-pagination
```

## 条件与方法

- 真实 `deepzora web --no-open --dir <临时工作区>` 服务 + 本地 OpenAI 兼容 SSE 模型夹具（占位凭据，仅 localhost）；无头 Chromium，页面语言英文。
- 通过 UI 在同一会话写入 100 轮（`PAGE_SEED_000..099` / `PAGE_REPLY_000..099`），刷新后从持久化存储恢复。
- 焦点置于 transcript 并按 `PageUp` 进入 reader 模式后，点击 6 次 “Load earlier messages”，再点击 1 次 “Load newer messages”，最后刷新验证。
- 历史窗口每页读取 32 条目（简单 user+assistant 轮次约 16 轮），驻留上限 `historyWindowPages = 3`（96 条目，最多 48 轮）。

## 结果（15/15 断言通过）

实录音次范围：

```
初始            Turns 86–100 of 100
更早点击 1      Turns 70–100 of 100
更早点击 2      Turns 54–100 of 100
更早点击 3      Turns 38–84 of 100   （3 页上限触发，最新页被驱逐，更新控件出现）
更早点击 4      Turns 22–68 of 100
更早点击 5      Turns 6–52 of 100
更早点击 6      Turns 2–36 of 100    （更早按钮消失，PAGE_REPLY_000 已加载）
更新点击 1      Turns 22–68 of 100
刷新            Turns 86–100 of 100   （恢复最新页）
```

- 100 次模型请求，无重复；无 pageerror；控制台为空。
- 初始页受 32 条目约束、更早分页逐页扩展、第 3 次点击起保持 3 页上限与驱逐最新页、最早页耗尽、更新分页向最新方向移动且窗口仍有界、刷新恢复最新页。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 场景结果、范围序列、断言与请求计数 |
| `model-requests.json` | 100 次请求的轮次标记、消息数、用户消息索引与载荷字节摘要 |
| `history-protocol.json` | 146 条历史窗口相关 WebSocket 帧（请求与响应） |
| `protocol-summary.json` | 全部 13,361 帧的收发计数与发送方法计数 |
| `*.png` | 写入完成、初始页、3 次更早点击、最早页耗尽、更新一步、刷新恢复共 8 张状态截图 |
| `service.log` / `browser-errors.json` / `console.txt` | 服务日志、页面错误（空）、控制台输出（空） |

**限定说明**：这是默认 React Web 工作台在无头 Chromium 下的本地实录，不是 Electron/Rust 桌面端 UI 对照，也不覆盖 Firefox/Safari/Edge 或真实 OS 输入/读屏交互；完整原始模型请求与全部协议帧约 17 MB，未纳入仓库，脚本仅落盘请求摘要与历史窗口协议子集。
