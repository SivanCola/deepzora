# S2 Electron 桌面历史翻页证据（应用重启恢复）

记录时间：2026-12-20。复现命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-s2-pagination.mjs --evidence docs/plans/deepzora-refactor/wp-01/evidence/electron-s2-pagination
```

## 条件与方法

- 真实 Electron 45.6.2 壳 + 真实 Go 桌面服务 + 内置 React 渲染器；临时 home/workspace 与本地 SSE 夹具，页面语言英文。
- 经 UI 写入 100 轮（`PAGE_SEED_000..099` / `PAGE_REPLY_000..099`），随后完全关闭并重新启动 Electron 应用（壳 + Go 服务），从持久化存储恢复同一会话并停在最新页。
- 焦点置于 transcript 并按 `PageUp` 进入 reader 模式后，点击 6 次 “Load earlier messages”、1 次 “Load newer messages”，最后刷新渲染器。
- 历史窗口每页 32 条目，驻留上限 `historyWindowPages = 3`（最多 48 轮）。

## 结果（19/19 断言通过）

实录音次范围（与 Web S2 完全一致）：

```
应用重启后      Turns 86–100 of 100
更早点击 1      Turns 70–100 of 100
更早点击 2      Turns 54–100 of 100
更早点击 3      Turns 38–84 of 100   （3 页上限触发，最新页被驱逐，更新控件出现）
更早点击 4      Turns 22–68 of 100
更早点击 5      Turns 6–52 of 100
更早点击 6      Turns 2–36 of 100    （更早按钮消失，PAGE_REPLY_000 已加载）
更新点击 1      Turns 22–68 of 100
reload          Turns 86–100 of 100   （恢复最新页）
```

- 100 次模型请求且无重复；无 pageerror；壳关闭后 Go 服务子进程退出。
- 断言覆盖：Electron 壳窗口与无 Node 全局、应用重启恢复会话与最新回复、初始页 32 条目约束、翻页扩展、3 页上限与最新页驱逐、最早页耗尽、更新方向移动、reload 恢复最新页。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 范围序列、断言、请求计数与壳信息 |
| `model-requests.json` | 100 次请求的标记、消息数、用户消息索引与载荷字节摘要 |
| `*.png` | 写入完成、初始页、3 次更早点击、最早页耗尽、更新一步、刷新恢复共 8 张状态截图 |
| `browser-errors.json` / `console.txt` | 页面错误（空）；控制台含 Electron 开发模式 CSP 警告 |

## 打包候选应用（`packaged-app/`）

同一脚本加 `--packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora` 对本地未签名候选应用运行相同 100 轮翻页流程（含应用重启恢复与首次进入渲染器 reload）：19/19 断言通过，`shell.packaged=true`，证据在 `packaged-app/`。

**限定说明**：主目录为未打包 Electron 开发壳（`DEEPZORA_DEV=1`），`packaged-app/` 为本地未签名开发候选应用；两者都不等同于签名 DMG/三平台安装包 UI 验收，也不覆盖真实 OS 输入法/读屏/系统剪贴板；Rust 桌面端（WP-11/13）仍需录制同场景。
