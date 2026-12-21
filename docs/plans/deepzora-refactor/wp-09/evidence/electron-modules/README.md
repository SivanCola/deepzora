# WP-09 Electron Modules 页直接安装证据

记录时间：2026-12-20。复现命令：

```sh
cd desktop && pnpm --filter deepzora-desktop-frontend build:electron
cd desktop && go build -ldflags '-X main.version=v0.1.0' -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/verify-wp09-electron-modules.mjs --evidence docs/plans/deepzora-refactor/wp-09/evidence/electron-modules
```

## 条件与方法

- 真实 Electron 骨 + 真实 Go 桌面服务（`v0.1.0`，嵌入刚构建的 React renderer）+ 临时 home，页面语言英文。
- `go run ./cmd/build-official-modules` 现场生成 5 个官方模块的临时签名离线仓库（临时 Ed25519 minisign 公钥经 `DEEPZORA_PLUGIN_PUBLIC_KEYS` 注入），不接触生产密钥或网络。
- 通过 GUI Settings → Plugins → Modules 直接填写离线仓库目录，对未安装的 `browser` 模块执行 Preview plan → Install plan。

## 结果（13/13 断言通过，约 10.0 秒）

- 窗口合同摘要 `sha256:fafeb862…`（567 commands，protocolVersion 11），无 renderer Node 全局，服务版本 `v0.1.0`。
- 初始 Modules 页包含 5 行，`coding` 已安装启用（Source: builtin），`browser` 为 Not installed / Source: missing；无仓库源时 Preview plan 禁用。
- 填入仓库源后 Preview plan 显示 `Artifact ID: official/browser · Plan ID: <planId>`，此时 home 未出现 `plugins/browser`。
- 确认 Install plan 后 UI 显示“Official plugin installed”，`browser` 行刷新为 Installed/Enabled/Source: plugincenter:official/browser，模块摘要显示 2 of 2 installed modules enabled。
- 写入的 `plugin-packages.json` 记录 `browser` 来源 `plugincenter:official/browser`、enabled 与 `authorizedTier=basic`；`Modules` 命令返回 installed/enabled/source，`Plugins` 命令列出 `browser`。
- 无 pageerror；壳关闭后桌面服务子进程退出。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 13 项断言、planId、脱敏 shell 信息 |
| `plugin-state.json` / `modules.json` | 安装后的插件状态与 Modules 命令输出 |
| `modules-missing.png` / `modules-plan.png` / `modules-installed.png` | 三阶段 GUI 截图 |
| `browser-errors.json` / `console.txt` | 页面错误（空）与控制台输出 |

**限定说明**：使用临时测试签名密钥与本地离线仓库，不是正式生产公钥/线上索引或签名/公证发布包；仅 macOS arm64；Rust 原生工作台与 Windows/Linux 未验证。
