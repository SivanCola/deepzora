# WP-14 编译共享组件并接入本机服务

状态：**起步可行性验证完成；依赖 WP-13 尚未完成，本机服务 WebSocket 接入、认证/单页控制、统一构建脚本整合与浏览器验收未开始**。

## 已完成（起步验证）

- 共享 `desktop-rust/workbench-ui`（`deepzora-workbench-ui`）已通过 Rune 官方 `web-build.sh` 发布尺寸构建为 `wasm32-unknown-unknown` 静态包（`--size --out target/wp-14-web-release`）。
  - `app_bg.wasm`：18,754,543 字节原始，7,194,803 字节 gzip（本机无 `wasm-opt`，跳过 `-Oz`；产物仍在 `target/` 不入库）。
  - `app.js` 127K，`index.html`、`assets.json`、字体与 spell wasm 等静态资源齐全。
- 新增 `scripts/verify-wp14-workbench-web.py`：本地静态服务 + Playwright 无头 Chromium（960×760，2x）加载，5 项断言通过：HTTP 200、`canvas[data-rune-canvas]` 可见、无 `pageerror`、标题 `Deepzora Workbench`、无障碍镜像文本包含主标签（Chat/Diff/Terminal/Settings/Plugins 等）；WebGPU 不可用时回退 CPU 渲染。
- 证据：[evidence/web-build.json](evidence/web-build.json)、[evidence/web-smoke/result.json](evidence/web-smoke/result.json)、截图 [evidence/web-runtime.png](evidence/web-runtime.png)。

## 尚未完成（WP-14 验收前）

- WP-13 原生桌面主流程验收完成后再正式展开。
- 共享组件与本机服务的 WebSocket 接入、原认证与单页控制保留、浏览器不持有凭据/不执行本地命令。
- WASM、加载器、字体与资源清单纳入统一 Makefile、GoReleaser、npm、候选构建脚本和 CI，并校验 MIME/离线/能力探测/大文件加载。
- 确保 SDK、精简引擎和桌面服务不因 Web 构建附带第二份界面。
