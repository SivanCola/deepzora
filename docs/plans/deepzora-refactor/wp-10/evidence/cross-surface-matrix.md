# WP-10 docs-organizer 跨面验收矩阵（2026-12-21）

基线：`23d07c875`（以下脚本在该工作树上重跑通过；证据文件已随本次提交刷新）。

| 面 | 验证命令 | 结果 | 关键结果 | 限定 |
| --- | --- | --- | --- | --- |
| CLI 安装 + 协议宿主 / sidecar | `python3 scripts/verify-wp10-organizer.py` | **12/12** | sidecar 仅 Go 标准库；`plugin install --dry-run` 返回 planId；安装复制清单/技能；initialize 宣告 apply/cancel/organize；cancel 不写；organize 发布 panel；apply 一次写入、重复 apply 不改写（`evidence/organizer/evidence.json`） | 协议宿主为脚本模拟；CLI 为本地构建二进制 |
| 非 Go ACP 宿主 | `python3 docs/plans/deepzora-refactor/wp-07/host_example/acp_host.py --binary /tmp/wp07/deepzora-engine --evidence ...` | **49/49**（含本次 organizer 分段） | 隔离 home 安装 full_trust sidecar；发现并执行 `/docs-organizer:organize|apply|cancel`；结构化 `_deepzora.com/extension_surface` panel（4 条目含 `docs/guide.md`）+ 文本回退；cancel 不写；apply 0660/0600 一次写入 139 字节 SHA-256 `e8d0aafb…`；重复 apply 幂等；未声明能力的旧编辑器仅收文本回退 | fixture 含 4 篇文档（与 3 篇桌面 fixture 哈希不同）；mock provider |
| Rune 无头 Runtime + 真实 Go 宿主 | `python3 scripts/verify-wp10-rust-organizer.py` | **23/23** | 真实 CLI 安装 sidecar；真实 `ExtensionActions`/`InvokeExtensionAction`；headless Rune 渲染面板并循环分桶；Apply 写入唯一 `organize-summary.md`（123 字节 SHA-256 `828bc907…`，0600），重复 apply 不写、cancel 不改；无网络代理、无浏览器模块；反向调用与 shutdown 正常（`evidence/rust-organizer/result.json`） | headless Runtime；真实原生窗口指针/键盘/人工拖拽未验证 |
| 原生 Rune 窗口 | `python3 scripts/verify-wp10-rust-organizer-window.py` | **13/13** | 真实 Go `--host-rpc` + 原生窗口 `workbench_window --organizer-workspace`；首帧快照 5,184 字节 / 52 元素 / 960×760 包含 `Organize documents`、intro/notes/api 与 Apply/Cancel；`host/dialog.message` 反向调用成功；干净关闭（`evidence/rust-organizer-window/result.json`） | 主机被 `loginwindow` 锁屏，仅验证首帧静态快照，真实指针/键盘/拖拽与面板交互由 headless Runtime 覆盖 |
| Electron 打包候选 GUI | `node scripts/refactor-baseline-electron-organizer.mjs --packaged-app desktop/build/candidate/darwin-arm64/Deepzora.app/Contents/MacOS/Deepzora --evidence .../packaged-app` | **10/10** | 真实打包候选壳内 GUI 安装、命令面板触发、`dragTo` 将 notes 移入 Guides、Apply 写入 SHA-256 `828bc907…`、重复 apply 不写、cancel 不改、sidecar 随壳退出；`shell.packaged=true`；2026-12-21 在按 `e1a34b17e` 重建的新候选上重跑仍 10/10 | 本地目录选择对话框为测试桩；Playwright `dragTo` 非人工拖拽；macOS arm64 未签名候选 |
| 共享 WASM Web（WP-14 四引擎） | `python3 scripts/verify-wp14-workbench-organizer.py --browser chromium|chrome|msedge|webkit` | **各 16/16** | 空 home 真实 Go Web 服务；Plugins 页 Preview/planId Install/启停刷新/两步 RemovePlugin；Chat 面板循环分桶、Apply SHA-256 `828bc907…`、重复 apply、Cancel 不写（`evidence/workbench-organizer*/result.json`） | 浏览器均 headless；未在真实桌面窗口验证该流程或人工拖拽 |

## 结论

- 同一套可移植 `docs-organizer` 在无图形协议宿主、非 Go ACP 宿主、Rune 无头/原生窗口、Electron 打包候选与四引擎 Web 上均完成组织面板、取消不写与摘要只写一次语义。
- 使用相同 3 篇文档 fixture 的桌面/Web/Rust/Electron 写入摘要哈希一致：`828bc907526dad4b424a4ae526aa3f147953648e70b4e0e4295fd7da7f3b0296`（123 字节，0600 权限由各脚本断言）；CLI/ACP 使用各自 fixture 并通过内容断言与重复写入幂等验证。
- 未完成项：任意自定义 HTML 页面（非宿主绘制）、人工手工拖拽、真实 OS 对话框交互与锁屏外原生窗口输入仍待后续验证。
