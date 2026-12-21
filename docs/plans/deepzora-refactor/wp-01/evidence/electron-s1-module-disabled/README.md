# S1 Electron 桌面同任务对照证据（关闭编程模块）

记录时间：2026-12-20。复现命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-s1.mjs --evidence docs/plans/deepzora-refactor/wp-01/evidence/electron-s1-module-disabled
```

## 条件与方法

- 真实 Electron 45.6.2 壳（仓库内运行时，Playwright `_electron`）+ 真实 Go 桌面服务 `deepzora-desktop-service` + 内置 React 渲染器（`deepzora://app/index.html`）。
- 临时 home/workspace 与本地 SSE 模型夹具（占位凭据，仅 localhost）；配置 `[modules] coding=false`、`[permissions] ask=["write_file"]`、`language="en"`，无 Git 资料目录含两份中文会议记录。
- 通过 UI 提交与 CLI/ACP/Web 相同的摘要任务，等待写文件审批后点击 Confirm。

## 结果（13/13 断言通过）

- 窗口合同摘要 `sha256:e6cdc048…`（566 commands，protocolVersion 11），渲染器无 Node 全局。
- 审批前 `summary.md` 不存在；Confirm 后内容正确且 SHA-256 与 CLI/ACP/Web 一致（`92a32c0e81649e70f36abcc5e8b6c703e37e7b800382a7375406b9022ebb8359`）。
- 两份源会议记录哈希不变，未创建 `.git`。
- 首请求系统提示为 general-purpose AI agent，无编码专用工具；实际调用 `read_file/read_file/write_file`，共 4 次模型请求，无 pageerror。
- Electron 壳关闭后 Go 桌面服务子进程退出。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 断言、暴露工具、实际工具、请求数、摘要哈希与壳信息 |
| `model-requests.json` | 4 次请求的工具名、系统提示摘要、步骤与消息数 |
| `pending.png` / `done.png` | 等待写审批与完成状态截图 |
| `browser-errors.json` / `console.txt` | 页面错误（空）；控制台含 Electron 开发模式 CSP 警告 |

**限定说明**：未打包开发壳（`DEEPZORA_DEV=1`），不等同于签名 DMG/三平台安装包 UI 验收，也不覆盖真实 OS 输入法/读屏/系统剪贴板。
