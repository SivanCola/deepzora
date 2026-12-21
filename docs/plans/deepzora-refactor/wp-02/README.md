# WP-02 渲染方案与平台风险验证（启动记录）

状态：**已启动，未完成验收**。记录时间 2026-12-18。Rune 仍是候选框架，未锁定。

## 候选框架：Rune

| 项目 | 记录 |
| --- | --- |
| 仓库 | `https://github.com/anomalyco/rune` |
| 许可 | MIT（© Anomaly） |
| 默认分支 / 固定 rev | `dev` / `1a448ef30f12dd184af88e7b753473687bc35b0e`（2026-12-18 抓取；上游声明 `dev` 不重写） |
| 定位 | 原生 GPU 渲染 Rust UI 框架，支持 macOS/Windows/Linux/iOS/Android/Web；自带 headless 渲染用于检查 PNG 与元素树 |
| 工具链要求 | 仓库内 `rust-toolchain.toml` 要求 Rust **1.99.1**（本机已有 1.97.1 不足），目标 `wasm32-unknown-unknown` |
| Web 构建要求 | `scripts/web-build.sh`；`wasm-bindgen-cli 0.2.129`（与 Rune `Cargo.lock` 的 `wasm-bindgen` 一致）；构建脚本需 **Python 3.11+**（本机默认 `python3` 为 3.9，使用 `python3.12` 替代后通过） |
| 依赖方式 | `rune = { git = "...", rev = "..." }`；本次同时引入 `rune-kit`（`default-features = false, features = ["markdown"]`）验证 Markdown 表格，未使用任何 `[patch.crates-io]` |
| 浏览器渲染 | Web 端默认走 WebGPU，无可用适配器时会发出警告并回退 CPU 画布；也可构建 WebGL2 回退或 `--dual-gpu`（本次未构建） |

本机安装的验证环境（未写入仓库脚本）：

```sh
rustup toolchain install 1.99.1 --profile minimal --target wasm32-unknown-unknown
cargo +1.99.1 install wasm-bindgen-cli --version 0.2.129 --locked
```

## 探针与代码位置

- 工作区：`desktop-rust/`（`Cargo.toml`、`rust-toolchain.toml`、`Cargo.lock`）。后续原生端可沿用该目录，目前仅有探针。
- 探针 crate：`desktop-rust/probe/`（包名 `deepzora-ui-probe`，`cdylib + rlib`）。
- 同一个 `view` 同时用于原生与 `wasm32`：会话标题、可滚动消息区、`rune-kit` Markdown（GFM 表格）、中文文本输入框（`text_input` + `TextEdit`）、发送按钮、追加流式片段按钮、复制最后一条按钮。
- 原生入口 `src/main.rs` 调用 `start()`；WASM 入口为 `#[wasm_bindgen(start)] wasm_start()`。

## 已执行的验证

| 验证 | 命令 | 结果 |
| --- | --- | --- |
| 原生构建与单元测试 | `cd desktop-rust && cargo test -p deepzora-ui-probe` | **通过**：首次编译 2 分 34 秒；**12 个测试通过**——流式追加保留 Markdown 表格源码；发送按钮追加草稿并清空输入框；复制按钮把最后一条消息写入内存剪贴板；聚焦按钮后 Enter 触发流式追加（视图启用 `cx.press_on_return()`）；无障碍树包含中文按钮/角色标签与表格文本；连续 40 次流式追加全部保留在最后一条消息；中文 IME 预编辑不写入已提交文本，提交“会议”后发送得到该消息；真实 `Tab` 焦点顺序覆盖 `copy-last` → `stream-next` → `composer`，从 Tab 到达 `stream-next` 后 `Enter` 触发追加；82 条消息长会话中鼠标滚轮上滚使最后一条消息位置下移（滚动生效）；122 条消息长会话固定回放 100 输入 + 100 滚动事件的 release P95（输入 0.97 ms / 最大 1.65 ms，滚动 0.09 ms / 最大 0.19 ms）；长会话流式追加 `scroll_to_bottom` 边缘跟随回归（滚轮上滚后 y=1076.61，追加后 30 帧回到 y=585.71 位于 720×760 视口内）；跨块拖选 Markdown 标题→列表→表格后 Cmd+C，内存剪贴板同时包含三个块文本，证据 [evidence/long-conversation-perf.txt](evidence/long-conversation-perf.txt) |
| 原生首屏渲染 | `cargo run -p deepzora-ui-probe -- --snap ../docs/plans/deepzora-refactor/wp-02/native-first-screen.png` | **通过**：headless 快照 [native-first-screen.png](native-first-screen.png)（1440×1520，2x，暗色主题）。可见中文标题/消息、Markdown 标题/列表/三列表格、输入框占位符与按钮。探针日志：gpu init 327.9 ms，首帧 358.42 ms（仅单帧探针数据，不作为性能验收） |
| WASM 编译 | `cd desktop-rust && PATH=/tmp/py312bin:$PATH /tmp/rune-ref/scripts/web-build.sh deepzora-ui-probe --dev --out ../docs/plans/deepzora-refactor/wp-02/web` | **通过**：`--dev` 构建耗时约 2 分 40 秒，产出静态目录（含 `index.html`、`app.js`、`app_bg.wasm`、字体、`snippets/`、`spell.*.wasm`） |
| 浏览器加载 | 本地 `python3 -m http.server 8137` + Playwright 无头 Chromium（720×760，2x） | **通过（仅 Chromium 软件回退）**：HTTP 200；创建 `canvas[data-rune-canvas]` 与 CPU 画布；无 `pageerror`；控制台警告 WebGPU 适配器不可用后回退 CPU 渲染；无障碍镜像文本包含全部中文与表格内容。截图 [web-runtime.png](web-runtime.png)（浅色主题） |
| 发布尺寸构建 | `PATH=/tmp/py312bin:$PATH /tmp/rune-ref/scripts/web-build.sh deepzora-ui-probe --size --out target/wp-02-web-release` | **通过**：release 优化编译 2 分 00 秒；`app_bg.wasm` **18,705,852 字节原始 / 7,182,179 字节 gzip**，`app.js` 129,747 字节，整个输出目录约 20 MiB；无头 Chromium 再次加载 HTTP 200 并回退 CPU 渲染，截图 [web-runtime-release.png](web-runtime-release.png) |
| 双 GPU 变体构建 | `CARGO_NET_OFFLINE=true PATH=/tmp/py312bin:$PATH /tmp/rune-ref/scripts/web-build.sh deepzora-ui-probe --size --dual-gpu --out target/wp-02-web-dual` | **通过**：76 秒；WebGPU `app_bg.wasm` 18,705,852 字节原始 / 7,182,179 gzip / 6,741,279 brotli(q4)；WebGL `app-webgl_bg.wasm` 18,717,943 字节原始 / 7,186,670 gzip / 6,746,336 brotli(q4)（+12,091 raw / +4,491 gzip）；`loader.js` 24,711 字节；无头 Chromium 在默认与 `--disable-webgl --disable-gpu` 两种情况均请求 `app-webgl.js/app-webgl_bg.wasm` 后回退 CPU 画布，HTTP 200、canvas 1、无 pageerror，中文摘要文本完整。证据 [evidence/dual-gpu-build.json](evidence/dual-gpu-build.json) |
| 许可证归档 | `python3 scripts/archive-wp02-licenses.py` | **通过**：归档 Rune MIT `LICENSE`、`THIRD_PARTY_NOTICES.md`、Deepzora `LICENSE` 与锁定 `cargo metadata` 96 个包的许可证清单（[evidence/licenses/](evidence/licenses/)，含 JSON/Markdown 清单与汇总） |

### WASM 产物记录（dev profile，未提交）

为控制仓库体积，构建产物保存在被忽略的 `desktop-rust/target/wp-02-web/`，不随提交入库：

| 文件 | 大小 | SHA-256 |
| --- | ---: | --- |
| `app_bg.wasm` | 46,115,865 字节 | `fcbbf266eee5715096de67725194c1684e4b38899c609ce49bfcab709920315c` |
| `app.js` | 132,947 字节 | `844dcbca919493e45547832f8d4eccb1443586b94abfd36b8cc1843e1ff7bb95` |
| 整个输出目录 | 约 46 MiB | — |

`--dev` 为未优化调试构建，尺寸不代表发布体积。`--size` 发布构建记录见上表与下方发布产物表；`app_bg.wasm` SHA-256 `4ef7e552e66f91384d73ed183e736b7ca15388689fdd6855fb1a71a42fc120bf`。产物同样只保存在被忽略的 `desktop-rust/target/wp-02-web-release/`。

## 已补验的交互（更新于 2026-12-18 第二轮）

- 复制按钮：`Runtime::use_clipboard(&rune::clipboard::memory())` 下点击 `copy-last`，断言剪贴板文本等于最后一条 Markdown 源（保留表格源码）。
- 键盘激活：`tx.focus("stream-next")` 后发送 `Key::Enter` 触发流式追加；视图声明 `cx.press_on_return()`，否则普通 `on_press` 按钮不会响应 Enter（这是迁移时必须保留的交互约定）。
- 无障碍树：`Runtime::accessibility_json()` 包含“Deepzora · 通用助手”“复制最后一条”“追加流式片段”“项目”“状态”“说明”“两份会议记录”等中文标签与表格文本。
- 连续追加：40 次流式追加均落入最后一条消息且保留原始 Markdown 表头；WASM 重建后在无头 Chromium 中再次加载通过（6 秒增量构建）。
- 中文 IME：在原生 Runtime 中点击输入框聚焦，发送 `Ime::Preedit("hui yi")` 时已提交草稿仍为空，发送 `Ime::Commit("会议")` 后草稿为“会议”，点击发送得到消息“会议”。这是组件/运行层级验证，不是真实操作系统输入法。
- Tab 焦点顺序：连续发送 `Key::Tab`，读取 `Runtime::elements()` 的 `focused` 元素，断言焦点顺序包含 `copy-last` → `stream-next` → `composer`；再次 Tab 到 `stream-next` 后按 Enter 使流式计数加 1。

## 未验证 / 尚未完成（WP-02 验收前必须补齐）

1. **真实操作系统输入法（IME）**：组件层预编辑/提交流程已用 `Ime::Preedit`/`Ime::Commit` 验证；尚未在 macOS/Windows/Linux 用真实输入法验证候选词定位、光标区跟随与原生事件桥接。
2. **跨块选区复制与系统剪贴板**：按钮复制与内存剪贴板已验证；新增 headless Runtime 跨块拖选复制测试（Markdown 标题→列表→表格，Cmd+C 后内存剪贴板同时包含三块文本）；原生窗口真实鼠标拖拽、浏览器/系统剪贴板权限与 HTML 复本仍未验证。
3. **读屏器实测**：无障碍树文本、程序化聚焦 + Enter 激活、真实 `Tab` 焦点顺序（copy-last → stream-next → composer）已验证；尚未用 VoiceOver/NVDA 实测读屏播报与激活。
4. **长会话性能**：已验证 82 条消息滚轮上滚移动内容；新增 122 条消息长会话下固定回放 100 次输入事件 + 100 次滚动事件（每次后调用 `frame(1/60)`）的 headless Runtime release P95：输入 0.97 ms（最大 1.65 ms）、滚动 0.09 ms（最大 0.19 ms），测试设 250 ms headless 预算（证据 [evidence/long-conversation-perf.txt](evidence/long-conversation-perf.txt)）；已补测大量消息下流式追加触发 `scroll_to_bottom` 的边缘跟随（回落到视口内），但尚未测真实显示/GPU 帧耗时、虚拟化策略或真实 OS 输入延迟。
5. **独立窗口 / 自定义面板**：Rune 原生窗口首帧已由 WP-10/WP-11 的 `workbench_window` 连接真实 Go 宿主与 `docs-organizer` 面板快照覆盖（`verify-wp10-rust-organizer-window.py` 13/13、`verify-wp11-workbench-window.py` 9/9），headless Runtime 覆盖面板交互与自定义组件；当前桌面被锁屏，真实 OS 窗口焦点/指针/键盘/拖拽、内嵌网页面板与崩溃接管仍未验证（探针未覆盖内嵌网页）。
6. **跨平台**：仅在 macOS ARM64 上原生构建与截图；Windows、Linux 原生构建/运行未验证。Web 仅验证无头 Chromium；Safari、Firefox、Edge 与真实 GPU/WebGL2 路径未验证。
7. **发布渠道与许可证归档**：已跑 `--size` 与 `--dual-gpu`（WebGPU 18.7 MB raw / 7.18 MB gzip / 6.74 MB brotli(q4)；WebGL 变体 +12 KB raw/+4.5 KB gzip，brotli 6.75 MB；无 GPU 时加载 WebGL 变体并回退 CPU），已归档 Rune/Deepzora 许可证与 96 个锁定 Rust 包许可证清单；真实 GPU/WebGL2 路径与正式发布渠道未验证。Rune 上游不接受 PR，仅 issue 驱动。
8. **原生窗口截图**：`native-first-screen.png` 为 Rune 官方 headless `--snap` 输出，不是实机窗口截屏；需在后续真实窗口中复核。

## 复现与产物

```sh
cd /Users/work/Desktop/deepzora/desktop-rust
cargo test -p deepzora-ui-probe   # 或 make verify-wp02-probe
cargo run -p deepzora-ui-probe -- --snap ../docs/plans/deepzora-refactor/wp-02/native-first-screen.png
# WASM 需 Python 3.11+ 与 wasm-bindgen 0.2.129：
# PATH=<python3.11+ bin>:$PATH <rune 源码>/scripts/web-build.sh deepzora-ui-probe --dev --out target/wp-02-web
```

## 结论

Rune 在 macOS ARM64 上能编译并运行同一 Rust 组件的原生与 WASM 版本，中文与 GFM 表格首屏渲染正常，浏览器无 GPU 时可回退 CPU 画布。上述 8 项未验证内容（尤其真实 IME、读屏、长会话滚动与跨平台构建）通过前，不满足 WP-02 验收，也不锁定渲染框架。
