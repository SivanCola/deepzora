# WP-14 编译共享组件并接入本机服务

状态：**共享 Rust/WASM 工作台已接入真实本机 Web 服务的认证、握手、Version RPC、真实工作区/会话索引、选中会话历史与旧页分页、真实工作区差异与设置读取、终端工作区与真实 shell 命令输出、消息提交与 agent:event 流式回复、真实工具审批（Allow once / Allow session / Deny）、取消流式回合与失败恢复、单页控制；交互式 PTY 新建/写入/关闭、完整桌面协议命令与默认切换、WP-13 依赖、统一发布链路与跨浏览器验收尚未完成**。

## 已完成

- 共享 `desktop-rust/workbench-ui`（`deepzora-workbench-ui`）已通过 Rune 官方 `web-build.sh` 发布尺寸构建为 `wasm32-unknown-unknown` 静态包（`--size --out target/wp-14-web-release`）。
  - `app_bg.wasm`：19,200,884 字节原始，7,331,354 字节 gzip（本机无 `wasm-opt`，跳过 `-Oz`；产物仍在 `target/` 不入库）。
  - `app.js` 133,240 字节，`index.html`、`assets.json`（26 个离线资源）、字体与 spell wasm 等齐全。
- 新增仓库内可复现构建脚本 `scripts/build-workbench-web.sh`：`RUNE_SOURCE=/tmp/rune-ref RUNE_WEB_PYTHON=python3.12 scripts/build-workbench-web.sh`，自动选择 Python 3.11+、调用 Rune `web-build.sh --size`、校验产物存在与 WASM 魔数并输出 SHA-256；当前 `app_bg.wasm` 摘要 `09df6d39…`，`app.js` 摘要 `8cdccdc4…`。
- Makefile 已加入统一入口：`make workbench-web-build`、`make workbench-web-verify`、`make workbench-web`（支持覆盖 `RUNE_SOURCE`、`RUNE_WEB_PYTHON`），以及 `make workbench-web-service-verify`；GoReleaser、npm、候选构建脚本和 CI 尚未切换。
- 协议层 `desktop-rust/host-client/src/web.rs`：解析真实 WebSocket ready/事件/响应帧，按生成的 `PROTOCOL_VERSION` / `CONTRACT_DIGEST` 校验 ready（错版或摘要不一致关闭连接），分配非零命令 ID 并保留错误码/数据；单元测试覆盖解析、错版拒绝、错误响应与命令形状。
- WASM 桥接 `desktop-rust/workbench-ui/src/web_bridge.rs`：
  - 浏览器端复用原认证边界：读取并立即从地址栏移除 `#token=`，以 Bearer 调用 `POST /web/auth`，从响应取得 `socketKey` 仅存于本标签页 `sessionStorage`；socket 使用同源 HttpOnly cookie 与 `deepzora-web` / `deepzora-web-key.<key>` 子协议连接 `/web/socket`。
  - Rust 端校验 ready 后调用真实 `Version` 命令，再调用 `GetWorkspaceSnapshot` 将演示会话替换为服务端工作区/会话 ID 并显示 `Workspace · <title> · <n> session(s)`，随后调用 `ListSessions` 回填真实会话标题/预览，并对当前会话发送 `ReadSessionHistory`（`SessionRef{hostId:"local",sessionId}` + 空 cursor + limit 32）把 `HistoryPage.messages` 映射进共享消息投影（跳过 system 消息），记录 `startTurn`/`hasOlder`；`hasOlder` 时显示 Load older history 按钮，点击后以 `startTurn` 为 cursor 请求上一页并把不重复消息前置到当前会话；再调用 `GetRuntimeStateSnapshot` 绑定当前会话的开放 `tabId`，界面 Send 通过真实 `SubmitToTabWithID` 提交输入并接收 `agent:event` 帧实时更新共享消息状态（含 `text` 流式追加与 `turn_done` 结算）；`ApprovalView` 保存精确 `promptId`/`turnId`/`runtimeEpoch`/`promptKind`，审批按钮通过 `ResolvePromptForTab` 回传 `{allow, session}` 真实决议；`turn_started`/`user_message` 维护 running 状态，运行中显示 Stop 并通过 `CancelSessionForTab` 发出真实停止，解析 `CancelReceipt` 的 `accepted`/`alreadyIdle`/`recoveryRequired`，`turn_done` 的 `err`/`status:interrupted` 渲染为 `Turn failed`/`Turn stopped` 通知并清除流式状态；切换 Diff 标签调用真实 `WorkspaceChanges(tabId)` 展示检查点文件列表，点击文件调用 `WorkspaceChangeDetail(tabId, path)` 解析 unified diff（过滤文件头）；切换 Settings 标签调用真实 `Settings()` 映射默认模型、审批模式与主题并标注 `Source: service`；切换 Terminal 标签调用真实 `TerminalWorkspaceForTab(tabId)` 显示可用 shell/会话，输入命令后通过 `RunShellForTab(tabId, command)` 提交并把 `tool_progress`/`tool_result` 的输出投影到终端标签页；失配、拒绝、单页接管（含 1013 积压）与停服均显示可重载错误，浏览器不持有模型凭据、不执行本地命令。
  - 新增 `deepzora web --ui-dir PATH` 作为本地验证/未来切换入口，可让真实 CLI 进程直接提供预构建共享 WASM 页面；默认安装仍使用内置 React 页面。
- 新增 `scripts/verify-wp14-workbench-service.py`：使用真实 `deepzora web --ui-dir <共享 WASM 产物>`、临时 home、本地模型夹具与实例 `.env` 凭据，29 项断言全部通过：
  - 真实 CLI 提供 Rust/WASM 页面、Rune 画布可见、无 `pageerror`、未加载旧 React `/assets/*`。
  - token 已从 URL 移除且不进入 HTML/存储；模型 API key 只在服务进程环境，浏览器页面/存储/请求均不可见；`deepzora_web` cookie 为 HttpOnly/SameSite Strict 且不同于 token、socketKey 与模型密钥；`socketKey` 仅存在 `sessionStorage`，localStorage 为空且 `document.cookie` 不可读。
  - 收到符合契约的 ready 帧，客户端发送 `Version`，显示 `Connected · Deepzora <version>`；再通过 `GetWorkspaceSnapshot`/`ListSessions` 加载真实工作区标题、会话数量与会话条目（例如 `Workspace · workspace · 1 session(s)`、`Session 1`），并通过 `ReadSessionHistory` 加载当前会话历史页。验证先由本地 mock provider 通过原 Web UI 写入 34 轮（2 轮较早的 `SEEDED_PROMPT older one/two` 与 32 轮 `SEEDED_PROMPT filler 00..31`/`SEEDED_REPLY`，使用实例 `.env` 的模型密钥）；Rust/WASM 页面随后请求真实历史页获得 `startTurn=2,endTurn=34,totalTurns=34,hasOlder=true` 的 32 轮/64 条持久化消息，界面渲染较新消息且未包含两条 older 消息；点击 Load older history 后发送 cursor `"2"`、limit 32 的第二次 `ReadSessionHistory`，返回 `startTurn=0,hasOlder=false` 的 2 轮页面（协议 5 条含 system 消息，界面过滤后显示 4 条并前置 older one/two，状态显示 Older history loaded，按钮消失，system 提示词不进入界面）。旧 React 资源只在种子阶段使用，Rust 阶段未加载 `/assets/*`。随后浏览器通过 Rune 无障碍镜像在真实 composer 输入 `LIVE_PROMPT` 并点击 Send，服务端接收第二个授权 provider 请求，Rust 通过 `agent:event` 实时渲染 `LIVE_REPLY`；刷新页面后 `LIVE_PROMPT` 与 `LIVE_REPLY` 从持久化历史重新载入。再发送 `APPROVAL_PROMPT` 触发 mock 的 `write_file` 工具调用，界面显示 Approval required；点击 Allow once 前审批文件不存在，点击后 `ResolvePromptForTab` 以精确 prompt 身份批准并写入 `rust-approval.txt`，随后实时渲染 `APPROVAL_DONE`。再发送 `DENY_PROMPT` 触发写 `rust-deny.txt`，点击 Deny 前文件不存在且点击后仍不存在，引擎收到拒绝后继续回合并流式渲染 `DENY_DONE`；最后发送 `SESSION_PROMPT`，点击 Allow session 后只发送一次 `ResolvePromptForTab`（`{allow:true,session:true}`），同一回合第二个写文件调用通过共享 `Edit` 会话授权自动执行，两个文件内容正确并渲染 `SESSION_DONE`。再发送 `SLOW_PROMPT` 让 mock 逐块慢速流式输出，界面显示 Stop 后点击：真实发送一次 `CancelSessionForTab`，已渲染的分块保留并出现 `Turn stopped` 通知，Stop 隐藏，上游慢流被中止且未出现 `SLOW_DONE`；随后 `RECOVER_PROMPT` 正常返回 `RECOVER_REPLY`。最后发送 `FAIL_PROMPT` 让 mock 返回 HTTP 400，界面显示 `Turn failed: … mock provider failure`、清除运行状态，随后 `RETRY_PROMPT` 返回 `RETRY_REPLY`。再切到 Diff 标签：真实发送 `WorkspaceChanges(tabId)` 返回 `rust-approval.txt`、`session-one.txt`、`session-two.txt` 三个 checkpoint 文件；点击 `rust-approval.txt` 发送 `WorkspaceChangeDetail(tabId, path)`，界面显示来源为 `session` 的 unified diff 与 `+APPROVED_WRITE`，静态演示 `docs/summary.md` 不再出现。最后切到 Settings 标签：真实发送 `Settings()`，界面显示 `Model: wp14/model`、`Approval mode: workspace-write`、`Theme: auto` 与 `Source: service`。再切到 Terminal 标签：真实发送 `TerminalWorkspaceForTab(tabId)`，界面显示 `Terminal: available · Default shell, zsh, bash, sh`；在 Terminal command 输入 `echo TERMINAL_OK` 并点击 Run shell command，发送 `RunShellForTab(tabId, "echo TERMINAL_OK")`，终端页显示 `$ echo TERMINAL_OK`、流式 `tool_progress`/`tool_result` 输出 `TERMINAL_OK`，随后回到 `Default shell (idle)` 与 `Shell command finished`。
  - 第二页面接管后控制台断开并提示单页控制；旧页面刷新从 cookie + sessionStorage 重连并反向接管第二页面；错误 token 在建立 socket 前被拒绝；停服显示可重载断线；同 home/工作区重启后重新认证并恢复连接，两次 CLI 均退出 0。
  - 证据：[evidence/service-web/result.json](evidence/service-web/result.json)、[ws-frames.json](evidence/service-web/ws-frames.json)、[service.log](evidence/service-web/service.log)、截图 `connected.png` / `history.png` / `live-turn.png` / `approval.png` / `deny.png` / `session-approval.png` / `stop.png` / `failure.png` / `diff.png` / `settings.png` / `terminal.png` / `takeover.png` / `rejected-token.png` / `service-stopped.png` / `service-restarted.png`。
- 说明：本轮 `connected.png` 等服务快照已包含真实工作区摘要、会话条目与种子轮次的 prompt/reply；`ws-frames.json` 记录 `Version`、`GetWorkspaceSnapshot`、`ListSessions`、`ReadSessionHistory`、`GetRuntimeStateSnapshot`、`SubmitToTabWithID`、`ResolvePromptForTab`、`CancelSessionForTab`、`WorkspaceChanges`、`WorkspaceChangeDetail`、`Settings`、`TerminalWorkspaceForTab`、`RunShellForTab` 请求与响应/事件。
- 静态 `scripts/verify-wp14-workbench-web.py` 保持 11 项断言通过：HTTP 200、`canvas[data-rune-canvas]` 可见、无 `pageerror`、标题 `Deepzora Workbench`、无障碍镜像文本包含主标签、`go list -deps` 证明 `engine`、`cmd/deepzora-engine`、`desktop/cmd/desktop` 均不包含 `desktop/frontend` 包（仅过渡期 `cmd/deepzora` 为 Web 入口携带旧 React 嵌入）、离线资源完整性（`assets.json` 26 个文件逐一校验大小/SHA-256，`index.html` 仅引用相对 `./app.js`/`./app_bg.wasm` 且无外部 URL）、MIME（`text/html`/`text/javascript`/`application/wasm`），以及禁用 WebGL/GPU 时仍完成 CPU 回退加载。测试静态服务器已提高 listen backlog 避免模块并发加载被 reset。
- 证据：[evidence/web-build.json](evidence/web-build.json)、[evidence/web-smoke/result.json](evidence/web-smoke/result.json)、截图 [evidence/web-runtime.png](evidence/web-runtime.png)。

## 尚未完成（WP-14 验收前）

- 交互式终端（新建 PTY 会话、写入/调整/关闭）与完整桌面协议仍待补齐；目前真实服务已接通认证、契约握手、`Version`、工作区/会话索引投影、历史读取与非空消息渲染、真实工作区差异与设置读取、终端能力探测与 RunShell 流式输出、消息提交与 `agent:event` 流式更新、Allow once / Allow session / Deny 真实工具审批、Stop 取消流式回合与 provider 失败恢复、连接恢复；完整桌面协议命令与工具卡片渲染仍待验证。
- WP-13 原生桌面主流程验收完成后再正式展开最终切换。
- WASM、加载器、字体与资源清单纳入 GoReleaser、npm、候选构建脚本和 CI，并校验 MIME/离线/能力探测/大文件加载。
- 确保 SDK、精简引擎和桌面服务不因 Web 构建附带第二份界面（当前 Go 依赖门禁已验证，发布产物仍需验收）。
- 正式 CLI 无 Node/Electron 运行、Chrome/Edge/Firefox/Safari 目标版本、输入法/读屏/焦点/无硬件加速和错版握手浏览器实测。

## 复现命令

```sh
cd desktop-rust && RUNE_SOURCE=/tmp/rune-ref RUNE_WEB_PYTHON=python3.12 ../scripts/build-workbench-web.sh
cd .. && python3 scripts/verify-wp14-workbench-web.py
go build -o bin/deepzora ./cmd/deepzora
python3 scripts/verify-wp14-workbench-service.py --binary bin/deepzora
# 或 make workbench-web-build workbench-web-verify && make workbench-web-service-verify
```
