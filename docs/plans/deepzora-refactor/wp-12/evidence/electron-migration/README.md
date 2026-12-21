# WP-12 Electron 迁移后 home 端到端证据

记录时间：2026-12-20。复现命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-migration.mjs --evidence docs/plans/deepzora-refactor/wp-12/evidence/electron-migration
```

## 条件与方法

- 真实 Electron 45.6.2 壳（Playwright `_electron`）+ 真实 Go 桌面服务 + 内置 React 渲染器，本地 SSE 模型夹具（占位凭据）。
- 旧 home 由当前 Electron 壳创建项目会话并完成 2 轮对话（`MIGRATE_BEFORE`、`MIGRATE_BEFORE_SECOND`）后关闭；随后写入合成模块状态文件：有效空团队 `team/roster.json`、`team/secrets.enc`（0600）、`bot-channels/connections.json`（0600）、`heartbeat-tasks.json`（0644）、`browser/profile/Default/Cookies`、旧插件目录，以及脚本初始写入的 `.env`（0600）。
- 现场构建并执行 `deepzora-migrate -source oldHome -target newHome -work migrationWork -action run`。
- 以 `DEEPZORA_HOME=newHome`、独立缓存与 Electron user-data 目录重新启动 Electron，验证旧会话恢复与继续发送新回合（`MIGRATE_AFTER`）。

## 结果（11/11 断言通过）

- 旧 home 真实会话创建与 2 轮对话成功；旧 home 窗口合同与无 Node 全局通过。
- 迁移 CLI 退出 0、`stage=completed`；`.env` 与全部合成模块文件在新 home 逐字节一致且权限保留（`.env`/团队密文/渠道配置 0600，任务/roster/浏览器占位 0644）；旧 home 源文件哈希与权限未改变。
- 新 home Electron 启动后会话标签自动恢复，旧两轮历史在渲染器可见；继续发送 `MIGRATE_AFTER prompt` 收到 `MIGRATE_AFTER_REPLY`；总计 3 次模型请求，无 pageerror；壳关闭后 Go 桌面服务子进程退出。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 断言、会话 ID、请求计数、迁移阶段与前后壳信息 |
| `migration-stdout.json` / `manifest.json` | 迁移 CLI 输出与完整 manifest |
| `model-requests.json` | 3 次模型请求摘要 |
| `old-session.png` / `migrated-history.png` / `migrated-new-turn.png` | 旧 home 会话、迁移后恢复历史、迁移后新回合截图 |
| `browser-errors.json` / `console.txt` | 页面错误（空）；控制台含 Electron 开发模式 CSP 警告 |

## 打包候选应用（`packaged-app/`）

同一脚本加 `--packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora`，旧 home 创建会话与迁移后新 home 启动两端均改用本地未签名候选应用，11/11 断言通过，前后 `shell.packaged=true`；证据在 `packaged-app/`。

**限定说明**：旧 home 由当前版本 Electron 壳/候选应用生成并叠加合成模块状态文件，不是真实 0.0.16/发布版数据目录；未接入桌面启动时自动检测/无感升级编排，未验证真实断电、真实 Chromium 分区数据、加密团队密钥跨平台解密或 Linux/Windows，仍仅 macOS arm64；`packaged-app/` 为本地未签名开发候选应用，不是签名/公证发布包。
