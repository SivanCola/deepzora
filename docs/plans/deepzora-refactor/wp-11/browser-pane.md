# WP-11 内嵌浏览器最小原型：CEF sidecar + Rune NativeSurface

状态：最小原型已实现并验证（真实 CEF windowless 后端 26/26、合成后端 22/22），并实现了 `host/browser.*` 反向接口（合成后端完整、CEF 后端仅元数据/截图；host 验证脚本合成 25/25、CEF 11/11）。这是 WP-11 内嵌浏览器的第一步，不是完整浏览器模块替换。

## 设计来源与职责

按 OpenCode v2（`anomalyco/opencode-rune`）的架构落地，Rune UI 进程保持轻量，不直接嵌入 WKWebView/WebView2：

```
Rune 工作台 (browser-pane)                      独立 sidecar 进程 (deepzora-browser-engine)
┌──────────────────────────────┐   AF_UNIX    ┌────────────────────────────────────┐
│ BrowserPane                  │  line JSON   │ hello/open/navigate/resize/input   │
│  - NativeSurface ← BGRA 帧   │◄────────────►│ snapshot/act/downloads/screenshot  │
│  - BrowserHost: host/browser.*│              │ close/shutdown                     │
│  - 指针/键盘输入转发          │              │ synthetic 或 CEF windowless 后端   │
│  - 状态/唤醒/关闭            │  frame event │ on_paint BGRA → base64 frame event │
└──────────────▲───────────────┘              └────────────────────────────────────┘
               │ host/browser.*（真实 Go BrowserExecutor 反向请求）
        Go desktop --host-rpc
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
- v1.1 扩展命令（供 host/browser.* 使用）：`act`（click/type/press/scroll/select/upload，合成后端完整实现；CEF 后端返回 `executed:false` 原因）、`downloads`（waitForMs，合成后端模拟 120 ms 完成后写入任务目录）、`screenshot`（返回 base64 BGRA，可带 ref 裁剪；CEF 返回最近一次 on_paint 像素）。`snapshot` 增加 `selector` 过滤、`tree`、`refs`、`elements`（含 rect/value/state）与状态字段。

## host/browser.* 反向接口

- `desktop-rust/browser-pane/src/host_calls.rs` 实现 `BrowserHost`：Go `BrowserExecutor` 经 stdio 发来的 `host/browser.*` 反向请求由它应答。
- 已实现方法：`grant`/`revoke`/`cancel`、`tabs.list|open|navigate|close`（`back/forward/reload` 历史由宿主维护）、`snapshot`、`act`（click/type/press/scroll/select/upload）、`screenshot`、`downloads`、`capabilities`、`viewport`（get/set/reset）、`query`、`wait`、`pointer`（ref 或 screenshot observationToken 坐标）、`preview.remember`、`exportDiagnostics`；`diagnostics`/`record` 按能力声明返回 `capability_unsupported`（`-32013`）。
- 授权与版本语义：`grant` 绑定 Go 的桌面 tabId（task）与 sessionId；跨 task/session 的 tab 访问返回 `-32012`；`snapshot` 每次签发新 `documentToken` 并使旧 token 失效；`act`/`pointer` 成功派发后轮换 token；旧 token/失效 ref 返回 `-32010`；`revoke` 使该 grant 的文档失效；`-32011`（user takeover）保留给后续 human 模式实现。`BrowserHost` 按 `diagnosticScope` 记录最多 512 条脱敏 RPC trace（只含方法/ID/耗时/错误码，不含 URL/页面文本），`exportDiagnostics` 返回 `{scope,available:true,traces}`。
- 文件与副作用：`screenshot` 把 BGRA 帧用无依赖的 stored-deflate PNG 编码器写成任务目录下的 `shot-*.png`（0600、临时文件原子重命名）；`downloads` 由合成后端写入任务默认目录（`temp/deepzora-browser/<taskId>` 或注入的 scratch root），返回任务自有路径；`upload` 只接受绝对且存在的文件（Go 侧还会把文件复制到任务 scratch）；`act`/`screenshot` 的目录由宿主创建/校验。
- 接入：`deepzora-native` 新增 `--browser-engine <path>` / `DEEPZORA_BROWSER_ENGINE`，启动 sidecar 并在 `native_shell::host_calls` 之前把 `host/browser.*` 路由到 `BrowserHost`；未配置引擎时这些方法返回 `-32603`（不改变其他 `host/*` 行为）。
- 原型限定：CEF 后端没有 DOM 检查器，`snapshot` 返回空 tree/refs=0，`act` 返回 `executed:false`，`query/wait/pointer` 返回 `capability_unsupported`；合成后端才是完整 host 契约验证对象（真实 CEF 后端只验证 tabs/grant/snapshot 元数据/截图/视口/导航）。`pointer` 的 drag 近似为移动到目标并点击；`cancel` 目前只清理 requestId（分发是同步的，不能中断已派发调用）；无 human takeover；CEF 后端限制单标签（第二次 open 返回 `-32013`，避免复用一个 sidecar tab 造成跨 grant 替换）；测试页 `https://deepzora.test/*` 为合成/CEF 内嵌夹具，下载为确定性模拟。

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
- `cargo test --workspace --offline` 包含 `browser-pane` 5 项单测（ready 协议、FNV、PNG、host 契约辅助、grant 校验）；`browser-engine` 3 项单测通过（URL 策略、页面渲染、snapshot/act/downloads）。
- `python3 scripts/verify-wp11-browser-host.py --backend synthetic`：**25/25** 通过（`evidence/browser-host/synthetic/result.json`）：
  - `deepzora-native --smoke --browser-engine` 应用接线冒烟：真实 Go host 握手、窗口/桥接反向调用全部成功、无 sidecar 残留。
  - `browser_host --self-test` 62 项：grant/跨 session 拒绝/revoke/re-grant、tabs.open/list/navigate(back/forward/reload)/close、snapshot 与 selector/stale token、click/type/select/upload/press/scroll/未知动作、downloads（文件内容与字节精确校验）、视口截图与元素截图 PNG（480×320、176×44）、capabilities、query/wait、viewport get/set/reset、pointer ref/坐标/过期 observation、exportDiagnostics 脱敏、preview.remember、diagnostics/record 不支持、未知方法 -32601、非法参数 -32602、干净 shutdown。
  - `browser_host --bridge` 真实 Go `desktop --host-rpc` + 本地确定性 SSE provider：19 次 `use_capability` browser 工具调用（open → snapshot → click → type → select → upload → click/download → downloads wait → screenshot → navigate url/back/forward/reload），Go `host/browser.*` 反向请求由 `BrowserHost` 应答，provider 收到 480×320 PNG（12 色）且与宿主文件一致，下载文件内容/字节一致，turn 回复 `WP11_BROWSER_HOST_DONE`，宿主 shutdown 成功退出。
- `python3 scripts/verify-wp11-browser-host.py --backend cef`：**11/11** 通过（`evidence/browser-host/cef/result.json`）：grant/tabs open/list/snapshot 元数据（tree 空/refs 0）、act 明确 not_executed、query/wait/pointer 不可用、downloads 空、截图 PNG 480×320（132 色）、viewport set/reset、navigate back/forward/reload、单标签限制、导出诊断、干净 shutdown 且无 helper/sidecar 残留。
- 验证夹具会把 CEF framework/资源以 APFS clone 方式放进临时 `.app`（外部符号链接会让 macOS 代码签名校验失败导致 helper 无法渲染），引擎退出前回收直接 CEF helper 子进程；这是验证夹具修正，不改变生产签名/打包缺口。

## 尚未完成（生产内嵌浏览器所需）

- CEF 引擎按需下载/校验/信任链/签名与安装管理（目前验证脚本现场组装 .app；CEF framework 约 245 MB + 资源，来自 cargo build 目录）。
- 零拷贝 GPU 帧传输（IOSurface/Mach pipe、D3D11 shared texture、dmabuf/SCM_RIGHTS）与 CEF 加速绘制路径；当前为 base64 BGRA 回退。
- 生产安全：开启 CEF OS sandbox + entitlements/签名/公证；完整 URL/file 策略、权限提示、下载、剪贴板/IME 边界、cookie/profile 隔离与迁移、MV3 扩展。
- 完整浏览器模块宿主接口已实现上述 `host/browser.*` 原型（见上）；仍缺 CEF 的 DOM 快照/act/query/wait/pointer 语义、human takeover、同步分发下的真正取消、多标签下的跨 grant 隔离细化与下载系统集成；证据导出尚未接入会话导出端点。
- 多标签/多窗口、CDP 工具、后台节流、隐藏/冻结策略、Web/共享工作台 UI 的 Browser 页签集成。
- Linux/Windows helper 与打包布局（当前只验证 macOS arm64）；浏览器进程崩溃恢复与重连宽限。
- 验证脚本为了获得有效的 macOS 代码签名校验，会把 CEF framework 与资源以 APFS clone/复制方式放进临时 `.app`（不再使用指向仓库 target 的符号链接）；引擎退出前用 `pkill -P` 回收直接 CEF helper 子进程。这是验证夹具行为，不代表生产打包/签名方案。
