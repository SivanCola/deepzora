# 本地 macOS arm64 未签名打包与打包应用启动证据

记录时间：2026-12-20。复现命令：

```sh
bash scripts/desktop-build.sh darwin/arm64 v0.0.0
node scripts/verify-wp03-desktop-package-darwin.mjs --evidence docs/plans/deepzora-refactor/wp-03/evidence/desktop-package-darwin
node scripts/refactor-baseline-electron-s1.mjs --packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora --evidence docs/plans/deepzora-refactor/wp-03/evidence/desktop-package-darwin/s1-task
```

## 结果（7/7 + 13/13 断言通过）

- `build.json`：version `v0.0.0`、channel `stable`、commit `0c4cde4d8309bc49baa6b161ed67142aa3e5b2de`、electron 45.6.2、platform `darwin/arm64`。
- 产物（ignored `dist/`，2026-12-20 按最新源码重新构建）：`Deepzora-0.0.0-macOS-arm64.dmg` 174,452,965 字节、SHA-256 `209a15480e2584afcceed76580e94f38c9b3cb25715ebd61ea4c2a059cc12bc8`；`Deepzora-0.0.0-macOS-arm64.zip` 174,736,097 字节、SHA-256 `ac239aa254efe0baf7e01536bfe0a28fd512524f6aed88ff897d726fc270e28a`。
- 真实启动候选 `desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora`（临时 home/cache/user-data）：加载 `deepzora://app/index.html`，合同摘要 `sha256:fafeb86298f17ff57db417e8d68e5a57f087f5da938817e7fbc575aba08f3e82`（567 commands，protocolVersion 11），`Version=v0.0.0`，`Platform=darwin`，渲染器无 Node 全局，无 pageerror，壳关闭后 Go 服务子进程退出。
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
- 打包对应提交 `0c4cde4d8`，其后的脚本/文档提交不在该包内；DMG/ZIP 体积较大未入库。
