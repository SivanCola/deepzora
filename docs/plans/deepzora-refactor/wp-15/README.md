# WP-15 切换 Web 并清理旧依赖

状态：**进行中（Chromium、Chrome 159、Edge 159 与 WebKit 26.4 引擎均通过同一真实 CLI 服务流程；本地构建 CLI 在无 Node/Electron 的空 PATH 下四引擎均能启动并加载共享 WASM 页面；Firefox 在本机沙箱未能启动、真实 Safari 应用与 OS 输入法/读屏/焦点/无硬件加速大文件加载、正式发布切换尚未完成）**。

## 已完成

- 共享 Rust/WASM 工作台在真实本机 `deepzora web --ui-dir` 服务上，通过同一 `scripts/verify-wp14-workbench-service.py` 流程验证四个浏览器引擎/品牌：
  - Chromium 148.0.7778.96（macOS arm64 无头）：45 项断言全部通过，证据 [`../wp-14/evidence/service-web/result.json`](../wp-14/evidence/service-web/result.json)。
  - Google Chrome 159.0.8154.108（Playwright `channel=chrome`）：45 项断言全部通过，证据 [`../wp-14/evidence/service-web-chrome/result.json`](../wp-14/evidence/service-web-chrome/result.json)。
  - Microsoft Edge 159.0.4402.55（Playwright `channel=msedge`）：45 项断言全部通过，证据 [`../wp-14/evidence/service-web-edge/result.json`](../wp-14/evidence/service-web-edge/result.json)。
  - Playwright WebKit 26.4（缓存 `webkit-2336/pw_run.sh`）：45 项断言全部通过，证据 [`../wp-14/evidence/service-web-webkit/result.json`](../wp-14/evidence/service-web-webkit/result.json)。
  - 每轮证据目录均含 `result.json`、`ws-frames.json`、`service.log` 与全部截图，日志已脱敏。
  - 每轮覆盖：真实认证/token 脱敏/cookie+sessionStorage 边界、ready 契约握手/Version、真实工作区与会话索引、34 轮历史与旧页分页、composer 真实输入、Enter 键盘提交与 `agent:event` 流式回复、Allow once/Deny/Allow session 审批、工具卡片、Stop 取消与失败恢复、Diff 文件切换与 Settings 读写（含主题、审批模式与默认模型写入/指纹刷新的 config.toml 持久化）、Plugins 列表与 `SetPluginEnabled` 启停写回 `plugin-packages.json`、连接后清理本地演示横幅与默认 Inbox、重启后 Settings 读取持久化配置、Updates 页 `CheckUpdate` 真实版本与检查结果（无更新时隐藏 Install update）、由审批/中断/失败事件生成的真实 Inbox 通知（未读计数、Dismiss、Mark all read）、Terminal/RunShell 与交互式 PTY、单页接管、错 token 拒绝、错误 protocolVersion/错误 digest 握手拒绝、停服与重启恢复。
- WebKit 兼容性修复：WebKit 在单页接管时先触发 `onerror` 再触发 `onclose`，桥接对错误增加 250ms 去抖以保留 `onclose` 的“only one page can control this workspace”提示，并保留 1s `WebSocket.readyState === CLOSED` 轮询兜底；验证脚本支持 `--browser chromium|chrome|msedge|webkit`。
- 静态 smoke 升级为 14 项断言（证据 [`../wp-14/evidence/web-smoke/result.json`](../wp-14/evidence/web-smoke/result.json)）：新增 `build_manifest_matches_artifacts`、`large_wasm_served_and_decoded` 与 `offline_no_external_requests`，校验 `web-build.json` 记录的 5 个产物与实际 target 字节/SHA-256 一致， `index.html`、`app.js`、`app_bg.wasm` 的 HTTP 响应字节与本地文件及 `Content-Length` 完全一致，WASM 为 19,349,221 字节，且浏览器 resource timing 的 `decodedBodySize` 等于完整 WASM 大小；26 个离线资源仍逐一校验大小/SHA-256；正常与 CPU 回退页面各 18 个请求全部同源且无失败请求。
- Firefox 150.0.2 已通过 Playwright 下载，但在本机宿主沙箱下无头启动超时（`sandbox_extension_issue_file_to_process` 与 SWGL framebuffer 错误），Firefox 仍标记为未验证。
- 无 Node/Electron 运行环境验证：新增 `scripts/verify-wp15-no-node-runtime.py`（Makefile `workbench-web-no-node-verify`），用本地 `go build` 的 CLI 启动真实 `deepzora web --ui-dir`，服务进程 `PATH` 指向仅含空目录的环境并移除 `NODE_OPTIONS`；Chromium 打开认证 URL 后 Rune 画布可见并显示 `Connected · Deepzora`，无 `pageerror`、旧 React `/assets/*` 或外部请求，服务退出 0。5 项检查在 Chromium、Chrome 159、Edge 159 与 WebKit 26.4 四个引擎各通过一次，证据分别为 [`evidence/no-node-runtime/result.json`](evidence/no-node-runtime/result.json)、[`evidence/no-node-runtime-chrome/result.json`](evidence/no-node-runtime-chrome/result.json)、[`evidence/no-node-runtime-edge/result.json`](evidence/no-node-runtime-edge/result.json) 与 [`evidence/no-node-runtime-webkit/result.json`](evidence/no-node-runtime-webkit/result.json)（各含脱敏 `service.log` 与 `connected.png`）。注意这是本地构建二进制的部分证据，不代表签名正式发布包。
- 2026-12-20 刷新：新共享 WASM（`wasmSha256 c5a49a82…`）与新本地 CLI（`binarySha256 bff48d23…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 2026-12-20 MCP interaction 刷新：新共享 WASM（`wasmSha256 60e44650…`，含 MCP interaction 表单/URL 卡片）与新本地 CLI（`binarySha256 bd8aee96…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 2026-12-20 MCP servers 刷新：新共享 WASM（`wasmSha256 81f0d0d0…`，含 Plugins 页 MCP servers 列表与启停）与新本地 CLI（`binarySha256 bd8aee96…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 2026-12-20 MCP server 重连与确认移除刷新：新共享 WASM（`wasmSha256 74d302aa0b879d53b9299513c0c3084feb51f40b94d66ce3bf12eea8d60c160e…`，含 Plugins 页 MCP server Reconnect 与两段式 Remove）与新本地 CLI（`binarySha256 535083f96d395cc97491092234e1a1eebaa340c870556417a1fd74025d7f57f7…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 2026-12-20 MCP server 添加表单刷新：新共享 WASM（`wasmSha256 8d3b249fc849f827d724d71f599f04c36910a3b0532efa285447d3f4e10f3630…`，含 Plugins 页 MCP 添加表单）与新本地 CLI（`binarySha256 535083f96d395cc97491092234e1a1eebaa340c870556417a1fd74025d7f57f7…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 2026-12-20 MCP server 编辑表单刷新：新共享 WASM（`wasmSha256 cffd763874dc51a2b96bdd60cf8a30e89b0a7a53a03c329f92e55ac9557eec32…`，含 Plugins 页 MCP Edit MCPServer 表单与 UpdateMCPServer）与新本地 CLI（`binarySha256 535083f96d395cc97491092234e1a1eebaa340c870556417a1fd74025d7f57f7…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 2026-12-20 MCP server 工具详情刷新：新共享 WASM（`wasmSha256 60526dbf37cbf2d523ed26d80d70da528e9072bbae42882f807ab92856b0228e…`，含 Plugins 页 MCP 工具详情 Show/Hide tools）与新本地 CLI（`binarySha256 535083f96d395cc97491092234e1a1eebaa340c870556417a1fd74025d7f57f7…`）在 Chromium、Chrome 159、Edge 159、WebKit 26.4 四个引擎的空 PATH（无 node/electron、无 NODE_OPTIONS）环境中均 5/5 通过，`result.json`/`service.log` 已刷新（`releasePackageVerified` 仍为 false，签名正式发布包待验收）。
- 复现：`python3 scripts/verify-wp14-workbench-service.py --binary <deepzora> --browser <chromium|chrome|msedge|webkit> --evidence <目录>`；`python3 scripts/verify-wp15-no-node-runtime.py --binary <deepzora>`。

## 尚未完成

- Firefox 目标版本（本机沙箱无法启动）与真实 Safari 应用窗口的互操作/性能实测。
- 真实 OS 输入法、读屏（VoiceOver/NVDA）、焦点顺序、系统剪贴板跨块复制、无硬件加速与错版握手浏览器实测（大文件 WASM 的 HTTP 传输与浏览器解码已由静态 smoke 14 项及四引擎真实服务运行覆盖）。
- 正式签名 CLI 发布包（无 Node/Electron）的启动与页面可用仍待验收；GoReleaser/npm/候选构建/CI 与共享 WASM 产物统一尚未完成（本地构建 CLI 已通过空 PATH 验证）。
- 通过验收后停止发布旧 React 工作台，更新官网、双语文档、SDK 示例、插件迁移指南与发布说明，并保留回退方案。
