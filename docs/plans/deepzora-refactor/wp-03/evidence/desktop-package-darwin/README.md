# 本地 macOS arm64 未签名打包与打包应用启动证据

记录时间：2026-12-20。复现命令：

```sh
bash scripts/desktop-build.sh darwin/arm64 v0.0.0
node scripts/verify-wp03-desktop-package-darwin.mjs --evidence docs/plans/deepzora-refactor/wp-03/evidence/desktop-package-darwin
node scripts/refactor-baseline-electron-s1.mjs --packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora --evidence docs/plans/deepzora-refactor/wp-03/evidence/desktop-package-darwin/s1-task
```

## 结果（7/7 + 13/13 断言通过）

- `build.json`：version `v0.0.0`、channel `stable`、commit `1e6ed8a7f3b25e5bf1e2040d4f92f360f614c6f2`、electron 45.6.2、platform `darwin/arm64`。
- 产物（ignored `dist/`，2026-12-20 按最新源码重新构建）：`Deepzora-0.0.0-macOS-arm64.dmg` 174,450,961 字节、SHA-256 `d97ebd45f3663fc69c293111fe900492e2ce890e10ee725e264a9773e02c449c`；`Deepzora-0.0.0-macOS-arm64.zip` 174,712,459 字节、SHA-256 `615fb282ca5811715efb74babe32144a1e5005b9a8756ada1682012e7d7f3ce2`。
- 真实启动候选 `desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora`（临时 home/cache/user-data）：加载 `deepzora://app/index.html`，合同摘要 `sha256:e6cdc0487742230a23a2b88dae46308fafb4f53cb8c0e6e13994effe2a3bfc39`（566 commands，protocolVersion 11），`Version=v0.0.0`，`Platform=darwin`，渲染器无 Node 全局，无 pageerror，壳关闭后 Go 服务子进程退出。
- `s1-task/`：对同一打包应用运行 S1 模块禁用同任务对照 13/13 断言通过：审批前 `summary.md` 不存在，Confirm 后写入且 SHA-256 为 `92a32c0e81649e70f36abcc5e8b6c703e37e7b800382a7375406b9022ebb8359`（与 CLI/ACP/Web/源码壳一致），源文件不变，无 `.git`，通用提示词，无编码工具，实际调用 `read_file/read_file/write_file`，4 次请求，无 pageerror，服务子进程退出。

## 产物

| 文件 | 说明 |
| --- | --- |
| `result.json` | 打包启动断言、build 元数据、DMG/ZIP 大小与 SHA-256、打包应用信息 |
| `build.json` | 候选应用 `Contents/Resources/build.json` 副本 |
| `packaged-app.png` | 打包应用启动后的真实窗口截图 |
| `s1-task/result.json`、`pending.png`、`done.png`、`model-requests.json` | 打包应用的 S1 审批写入任务证据 |
| `browser-errors.json` / `console.txt` | 页面错误（空）；控制台输出 |

## 限制

- 这是本地未签名开发包（ad-hoc 签名），未进行 Developer ID 签名、公证、装订、Gatekeeper 隔离运行或安装升级验证。
- 仅 macOS arm64；Windows/Linux 打包未执行。
- 版本参数必须是纯数字 `X.Y.Z`；`v0.0.0-dev` 会在最终下载命名步骤被 `scripts/desktop-downloads.mjs` 拒绝（`invalid Desktop download version`）。
- 打包对应提交 `1e6ed8a7f`，其后的脚本/文档提交不在该包内；DMG/ZIP 体积较大未入库。
