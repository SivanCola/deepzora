# WP-14 编译共享组件并接入本机服务

状态：**起步可行性验证完成；依赖 WP-13 尚未完成，本机服务 WebSocket 接入、认证/单页控制、统一构建脚本整合与浏览器验收未开始**。

## 已完成（起步验证）

- 共享 `desktop-rust/workbench-ui`（`deepzora-workbench-ui`）已通过 Rune 官方 `web-build.sh` 发布尺寸构建为 `wasm32-unknown-unknown` 静态包（`--size --out target/wp-14-web-release`）。
  - `app_bg.wasm`：18,754,543 字节原始，7,194,803 字节 gzip（本机无 `wasm-opt`，跳过 `-Oz`；产物仍在 `target/` 不入库）。
  - `app.js` 127K，`index.html`、`assets.json`、字体与 spell wasm 等静态资源齐全。
- 新增仓库内可复现构建脚本 `scripts/build-workbench-web.sh`：`RUNE_SOURCE=/tmp/rune-ref RUNE_WEB_PYTHON=python3.12 scripts/build-workbench-web.sh`，自动选择 Python 3.11+、调用 Rune `web-build.sh --size`、校验产物存在与 WASM 魔数并输出 SHA-256；重复构建得到相同 `app_bg.wasm` 摘要 `a2de0421…`。
- Makefile 已加入统一入口：`make workbench-web-build`、`make workbench-web-verify`、`make workbench-web`（支持覆盖 `RUNE_SOURCE`、`RUNE_WEB_PYTHON`）；GoReleaser、npm、候选构建脚本和 CI 尚未切换。
- 新增 `scripts/verify-wp14-workbench-web.py`：本地静态服务 + Playwright 无头 Chromium（960×760，2x）加载，11 项断言通过：HTTP 200、`canvas[data-rune-canvas]` 可见、无 `pageerror`、标题 `Deepzora Workbench`、无障碍镜像文本包含主标签（Chat/Diff/Terminal/Settings/Plugins 等）、`go list -deps` 证明 `engine`、`cmd/deepzora-engine`、`desktop/cmd/desktop` 均不包含 `desktop/frontend` 包（仅过渡期 `cmd/deepzora` 为 Web 入口携带旧 React 嵌入）、离线资源完整性（`assets.json` 25 个文件逐一校验大小/SHA-256，`index.html` 仅引用相对 `./app.js`/`./app_bg.wasm` 且无外部 URL）、MIME（`text/html`/`text/javascript`/`application/wasm`），以及禁用 WebGL/GPU 的无头 Chromium 仍完成 CPU 回退加载。
- 证据：[evidence/web-build.json](evidence/web-build.json)、[evidence/web-smoke/result.json](evidence/web-smoke/result.json)、截图 [evidence/web-runtime.png](evidence/web-runtime.png)。

## 尚未完成（WP-14 验收前）

- WP-13 原生桌面主流程验收完成后再正式展开。
- 共享组件与本机服务的 WebSocket 接入、原认证与单页控制保留、浏览器不持有凭据/不执行本地命令。
- WASM、加载器、字体与资源清单纳入统一 Makefile、GoReleaser、npm、候选构建脚本和 CI，并校验 MIME/离线/能力探测/大文件加载。
- 确保 SDK、精简引擎和桌面服务不因 Web 构建附带第二份界面。
