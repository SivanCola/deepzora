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

## 覆盖与缺口

- 覆盖：S4 的“允许写入”路径——审批前文件不变、页面重载后审批仍挂起且未写入、确认后真实文件被改写、变更可检查；并覆盖流式中途重载/服务重启后的会话恢复且不重放提交。
- 未覆盖：S4 的拒绝与取消路径；S1 无 Git 资料目录/关闭编程模块；S2 长会话分页；S3 大差异；S5–S8；CLI/ACP/Electron 的同任务对照。上述仍为待录制。
- 证据为本地夹具输出；脚本创建的临时工作区不在本目录内。
