# WP-10 Electron organizer 插件 GUI 端到端证据

记录时间：2026-12-20。复现命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-organizer.mjs --evidence docs/plans/deepzora-refactor/wp-10/evidence/electron-organizer
```

## 条件与方法

- 真实 Electron 45.6.2 壳（Playwright `_electron`）+ 真实 Go 桌面服务 + 内置 React 渲染器，临时 home/workspace（`guides/intro.md`、`reference/api.md`、`misc/notes.md`）与测试 provider 配置（占位凭据，不发起模型请求）。
- 脚本现场构建 `examples/docs-organizer` sidecar 并打包为临时安装目录（v2 清单、skills、`bin/docs-organizer`）。
- GUI 安装：Settings → Plugins → Install plugin → 本地目录 → Preview（显示 `install_plugin_package · docs-organizer`、Fully compatible、FULL TRUST runtime）→ Install plugin。原生目录选择对话框在主进程替换为返回 staged 目录的测试桩（`dialog.showOpenDialog`）。
- 创建项目会话并 reload 渲染器后，从命令面板（Cmd+K，`/docs-organizer:organize`）触发扩展动作；宿主绘制面板发布后执行真实 `dragTo`，再依次点击 Apply、Apply、Cancel。

## 结果（10/10 断言通过）

- 插件经 GUI 安装成功：`plugin-packages.json` 中 `docs-organizer` enabled，安装目录存在 sidecar、v2 清单与 guide skill。
- 扩展面板发布：标题 `Organize documents`、3 个桶（Guides/Reference/Archive）、3 个文档、条目 `draggable=true`；初始摘要 `notes.md [Archive]`、`intro.md [Guides]`、`api.md [Reference]`。
- 拖拽：`misc/notes.md` 从 Archive 拖入 Guides，桶内容与摘要行均更新为 `notes.md [Guides]`。
- Apply 写入 `organize-summary.md`（0600），Guides 含 `guides/intro.md` 与 `misc/notes.md`，Reference 含 `reference/api.md`；再次 Apply 返回 “Summary already exists; no duplicate write.” 且哈希不变；Cancel 返回 “Cancelled; no files written.” 且摘要不变。
- 无 pageerror（控制台含 Electron 开发模式 CSP 警告）；壳关闭后 Go 服务与 organizer sidecar 子进程全部退出。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 断言、摘要哈希、安装计划文本与壳信息 |
| `organize-summary.md` | Apply 生成的摘要副本（SHA-256 `828bc907…`） |
| `plugin-installed.png` / `organizer-panel.png` / `organizer-dragged.png` / `organizer-applied.png` | GUI 安装、面板发布、拖拽后与 Apply 后截图 |
| `browser-errors.json` / `console.txt` | 页面错误（空）；控制台含 Electron 开发模式 CSP 警告 |

## 打包候选应用（`packaged-app/`）

同一脚本加 `--packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora` 对本地未签名候选应用运行相同流程（GUI 安装 → 命令面板 `/docs-organizer:organize` → 面板拖拽 → Apply 两次 → Cancel），10/10 断言通过，`shell.packaged=true`，摘要哈希仍为 `828bc907…`；证据在 `packaged-app/`。

**限定说明**：原生目录选择对话框由测试桩返回 staged 目录，未进行真实 OS 文件对话框点击；拖拽由 Playwright `dragTo` 驱动而非人工鼠标；主目录为未打包 Electron 开发壳（`DEEPZORA_DEV=1`），`packaged-app/` 为本地未签名开发候选应用；两者都不是签名/公证发布包或 Rust 窗口验收，仍仅 macOS arm64。
