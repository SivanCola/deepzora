# WP-11 内嵌浏览器最小原型：CEF sidecar + Rune NativeSurface

状态：最小原型已实现并验证（真实 CEF windowless 后端 26/26、合成后端 22/22）。这是 WP-11 内嵌浏览器的第一步，不是完整浏览器模块替换。

## 设计来源与职责

按 OpenCode v2（`anomalyco/opencode-rune`）的架构落地，Rune UI 进程保持轻量，不直接嵌入 WKWebView/WebView2：

```
Rune 工作台 (browser-pane)                      独立 sidecar 进程 (deepzora-browser-engine)
┌──────────────────────────────┐   AF_UNIX    ┌────────────────────────────────────┐
│ BrowserPane                  │  line JSON   │ hello/open/navigate/resize/input   │
│  - NativeSurface ← BGRA 帧   │◄────────────►│ snapshot/close/shutdown            │
│  - 指针/键盘输入转发          │              │ synthetic 或 CEF windowless 后端   │
│  - 状态/唤醒/关闭            │  frame event │ on_paint BGRA → base64 frame event │
└──────────────────────────────┘              └────────────────────────────────────┘
```

- `desktop-rust/browser-engine`（独立 crate，不在主 Cargo workspace；仿 OpenCode 的 `apps/browser-engine`）：
  - `--socket <path>` 启动私有 AF_UNIX 套接字 sidecar，输出 ready JSON 行。
  - 默认 `synthetic-windowless` 后端：确定性窗口化页面绘制器，用于离线、可重复的协议/渲染/输入测试。
  - `--features cef --bins` 构建真实 CEF 后端（`cef 158.1.0 + cef-dll-sys 158.1.0`）与 helper 可执行文件；运行时默认使用 `cef-windowless`，可用 `--backend synthetic` 或 `DEEPZORA_BROWSER_BACKEND=synthetic` 切换。
  - `src/cef_backend.rs`：`windowless_rendering_enabled=1` 初始化 CEF；`RenderHandler::on_paint` 直接读取 CEF BGRA 缓冲并通过 `frame` 事件发出；`DisplayHandler::on_title_change` 同步页面标题；输入命令调用 `BrowserHost::send_mouse_move_event/send_mouse_click_event/was_resized/ime_commit_text` 等 CEF 原生 API。
  - 原型夹具：`https://deepzora.test/*` 映射到内嵌确定性 HTML（第一页背景 rgb(232,245,236)、按钮蓝色 rgb(37,99,235)，点击变橙 rgb(234,88,12) 并更新标题；第二页背景 rgb(244,236,228)）。其他 http/https/about URL 走 CEF 正常加载。
- `desktop-rust/browser-pane`（workspace crate）：
  - 启动 sidecar、连接私有 Unix 套接字、校验 ready 协议版本，维护待处理请求表。
  - 读取线程解析 `frame` 事件：base64 解码 BGRA、校验字节数、计算 FNV-1a 帧摘要、构造 `ByteFrame { width, height, format: Format::Bgra, color: ColorInfo::default() }` 并 `NativeSurface::push_bytes(frame, seq)`；更新状态并触发可选唤醒钩子。
  - 对 Rune 暴露 `surface()`、`open/navigate/resize/pointer_move/pointer_click/type_text/key/scroll/snapshot/close_tab/shutdown`、`wait_for_frames`、`status()`、`set_wake_hook()`。
  - `shutdown()` 发送 shutdown、关闭写端、join 读取线程、等待子进程退出并收集 stderr；`Drop` 兜底 kill，引擎在客户端断开或 shutdown 后自行退出，避免窗口进程被 Rune 直接终止时残留 sidecar。
- `desktop-rust/browser-pane/examples/browser_pane.rs`：
  - `--self-test <engine> <socket>`：真实 sidecar + headless Rune Runtime；窗口全部由 `El::native_surface(&pane.surface(), SurfaceFit::Fill)` 构成，挂 `on_pointer_move_local`/`on_press` 把 Rune 指针事件转发到 sidecar；验证帧进入 NativeSurface（`latestId == seq`、`latestSize`、`latestFormat=Bgra`、像素采样/摘要）、Rune 指针点击、文本输入、导航、resize、URL 策略与关闭。
  - `--window-smoke <engine> <socket>`：打开真实 Rune 窗口，on_ready 打开页面并接收帧，完成 sidecar shutdown 后退出，用于确认真实窗口路径可启动且无残留 helper/sidecar。
  - 交互模式：`browser_pane <engine> <socket> [url]`。
- `scripts/verify-wp11-browser-pane.py` / `Makefile verify-wp11-browser-pane`：自动构建并验证两种后端，证据分别落在 `evidence/browser-pane/synthetic/` 与 `evidence/browser-pane/cef/`。

## 线协议 v1

- 连接后引擎先发 `{"event":"ready","protocolVersion":1,"engine":"deepzora-browser-engine","backend":"...","pid":N}`。
- 请求：`{"id":N,"method":"hello|open|navigate|resize|input|snapshot|close|shutdown","params":{...}}`；响应：`{"id":N,"result":{...}}` 或 `{"id":N,"error":{"code":-32602,"message":"..."}}`。
- 帧事件：`{"event":"frame","tabId":"tab-1","seq":N,"width":W,"height":H,"format":"bgra8","encoding":"base64","bytes":N,"data":"..."}`（OpenCode 的 socket base64 BGRA 回退路径）。
- 协议错误码：`-32602` 参数/URL 策略错误，`-32601` 未知方法，`-32603` 引擎内部错误；`normalize_url` 只允许 `http/https/about`，`file:`/`javascript:`/`data:` 被拒绝。

## 真实 CEF 后端接入细节

- CEF 构建需要 cmake/ninja 与首次下载 CEF 158 minimal 二进制；`cargo build --offline --features cef --bins` 会编译 `cef-dll-sys` 的 `libcef_dll_wrapper` 并下载/解包 CEF 到 `desktop-rust/browser-engine/target/debug/build/cef-dll-sys-*/out/cef_macos_aarch64`。
- macOS 运行时要求 .app 布局（验证脚本自动组装）：
  - `Deepzora Browser Engine.app/Contents/MacOS/Deepzora Browser Engine`（主可执行名与 CFBundleName 一致，`CFBundleIdentifier=com.deepzora.browser-engine`）。
  - `Contents/Frameworks/Chromium Embedded Framework.framework` 与 `Contents/Resources/{icudtl.dat,*.pak,v8_context_snapshot.arm64.bin,gpu_shader_cache.bin}`。
  - 5 个 helper 应用包 `Deepzora Browser Engine Helper{,(GPU),(Renderer),(Plugin),(Alerts)}.app`，内含 helper 可执行文件，bundle id 依次为 `com.deepzora.browser-engine.helper[.gpu|.renderer|.plugin|.alerts]`；helper 入口执行 `cef::execute_process`，主进程退出后 helper 随之退出（验证脚本用 `pgrep` 检查无残留）。
- 原型为便于无签名开发环境运行设置 `Settings.no_sandbox=1`；生产版需要开启 Chromium sandbox、签名/公证/entitlements，并按 OpenCode 的方式做 engine 按需下载、发布者/校验和信任链、安装目录隔离和版本升级。
- 当前帧传输是可移植的 base64 BGRA（最小可用路径）；OpenCode 的零拷贝路径（macOS IOSurface + Mach port pipe、Windows D3D11 shared texture、Linux dmabuf + `rune::native_surface::linux`）作为后续优化在同一 `frame` 事件边界上替换。

## 验证结果（2026-12-21）

- `python3 scripts/verify-wp11-browser-pane.py --backend synthetic`：**22/22** 通过（`evidence/browser-pane/synthetic/result.json`）。
- `python3 scripts/verify-wp11-browser-pane.py --backend cef`：**26/26** 通过（`evidence/browser-pane/cef/result.json`）：
  - 真实 CEF windowless 后端（`backend=cef-windowless`）作为独立进程运行，PID 与客户端不同；
  - 初始帧 480×320 BGRA 614,400 字节进入 Rune NativeSurface，元素 `browser-surface` 与 pane surface key 匹配，采样像素 chrome `[28,32,40]`、背景 `[232,245,236]`、按钮 `[37,99,235]`；
  - Rune 指针 move+press（100,130）→ `on_pointer_move_local`/`on_press` → sidecar CEF 点击事件 → 页面按钮变橙 `[234,88,12]`、标题变为 `WP11 CEF Clicked 1`，新帧进入 NativeSurface 且摘要变化；
  - `type_text("hello")` 经 CEF IME 提交使页面标题变为 `WP11 CEF Text hello`；
  - 导航到第二页后背景 `[244,236,228]`、按钮恢复蓝色、标题 `WP11 CEF Second`；
  - resize 到 640×400 后 NativeSurface 收到 640×400/1,024,000 字节 BGRA 帧并更新采样；
  - `file:///etc/passwd` 被 `-32602` 拒绝；关闭 tab、sidecar 与 helper 干净退出（exit 0，无残留进程）；
  - 真实 Rune 窗口 `--window-smoke` 收到 CEF 帧并完成干净 shutdown。
- `cargo test --workspace --offline` 包含 `browser-pane` 2 项单测；`browser-engine` 2 项单测通过。

## 尚未完成（生产内嵌浏览器所需）

- CEF 引擎按需下载/校验/信任链/签名与安装管理（目前验证脚本现场组装 .app；CEF framework 约 245 MB + 资源，来自 cargo build 目录）。
- 零拷贝 GPU 帧传输（IOSurface/Mach pipe、D3D11 shared texture、dmabuf/SCM_RIGHTS）与 CEF 加速绘制路径；当前为 base64 BGRA 回退。
- 生产安全：开启 CEF OS sandbox + entitlements/签名/公证；完整 URL/file 策略、权限提示、下载、剪贴板/IME 边界、cookie/profile 隔离与迁移、MV3 扩展。
- 完整浏览器模块宿主接口（`host/browser.*`：tabs/snapshot/act/screenshot/downloads/grant/revoke/cancel/exportDiagnostics/evidence）与 DOM 快照/交互语义；当前 CEF snapshot 仅返回 url/title/尺寸/帧计数，不提供 DOM 检查器。
- 多标签/多窗口、CDP 工具、后台节流、隐藏/冻结策略、Web/共享工作台 UI 的 Browser 页签集成。
- Linux/Windows helper 与打包布局（当前只验证 macOS arm64）；浏览器进程崩溃恢复与重连宽限。
