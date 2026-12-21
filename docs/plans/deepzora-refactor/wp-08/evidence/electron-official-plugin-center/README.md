# WP-08 Electron 官方插件中心 GUI 端到端证据

记录时间：2026-12-20。复现命令：

```sh
cd desktop && go build -o build/bin/deepzora-desktop-service ./cmd/desktop
cd .. && node scripts/refactor-baseline-electron-plugin-center.mjs --evidence docs/plans/deepzora-refactor/wp-08/evidence/electron-official-plugin-center
```

## 条件与方法

- 真实 Electron 45.6.2 壳（Playwright `_electron`）+ 真实 Go 桌面服务 + 内置 React 渲染器，临时 home/workspace；页面语言英文。
- `scripts/official-plugin-fixture/main.go` 用临时 Ed25519 minisign 密钥生成离线签名仓库：`official/demo@1.0.0`（平台/架构按本机，v2 清单、skills/demo/SKILL.md、可执行 bin/runner）。公钥经 `DEEPZORA_PLUGIN_PUBLIC_KEYS` 注入桌面服务；不接触生产密钥或网络。
- 通过 GUI 进入 Settings → Plugins → Discover，填写离线目录，依次 Discover → Use → Preview plan → Install plan。

## 结果（13/13 断言通过）

- 窗口合同摘要 `sha256:e6cdc048…`（566 commands，protocolVersion 11），渲染器无 Node 全局；壳关闭后 Go 服务子进程退出。
- 发现列表显示签名描述符 `official/demo@1.0.0`、fixture 描述与 `darwin/arm64`；发现与预览阶段安装树不存在且 `plugin-packages.json` 未记录该制品。
- Use 自动填入 Artifact ID `official/demo`；Preview plan 生成 planId 且未写盘。
- Install plan 后 UI 显示 “Official plugin installed”；`home/plugins/official-demo` 内含 v2 清单、skill 与可执行 `bin/runner`；`plugin-packages.json` 记录来源 `plugincenter:official/demo` 且 enabled；`Plugins` 命令输出包含 `official-demo`；无 pageerror（控制台含 Electron 开发模式 CSP 警告）。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 断言、planId、脱敏 fixture 元数据与壳信息 |
| `fixture.json` | 临时测试公钥与离线仓库路径/摘要（无测试私钥） |
| `plugin-state.json` | 安装后的 `plugin-packages.json` 副本 |
| `plugins-empty.png` / `plugins-discovered.png` / `plugins-plan-preview.png` / `plugins-installed.png` | 各阶段 GUI 截图 |
| `browser-errors.json` / `console.txt` | 页面错误（空）；控制台含 Electron 开发模式 CSP 警告 |

## 打包候选应用（`packaged-app/`）

同一脚本加 `--packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora` 对本地未签名候选应用运行相同流程（Settings → Plugins → Discover → Use → Preview → Install），13/13 断言通过，`shell.packaged=true`、Version `v0.0.0`；证据在 `packaged-app/`。

**限定说明**：主目录为未打包 Electron 开发壳（`DEEPZORA_DEV=1`），`packaged-app/` 为本地未签名开发候选应用；两者都不是签名/公证发布包验收；仅 macOS arm64 与临时测试公钥，生产公钥/线上索引及 Linux/Windows 未验证。
