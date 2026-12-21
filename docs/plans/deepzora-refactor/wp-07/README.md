# WP-07 跨语言进程与旧编辑器兼容

状态：核心实现与 macOS 非 Go 宿主端到端验收通过；Linux/Windows 宿主验收未执行。

## 交付

- ACP 能力协商（`internal/acp/negotiation.go`、`protocol.go`、`service.go`）：
  - `initialize` 的 `agentCapabilities._meta["deepzora.com"]` 新增可选能力声明：`applicationConfig`、`presets`、`modules`（已知模块 `coding`、`browser`、`team`、`scheduler`、`bots`）、`ui`（界面表面 `text`、`tool_cards`、`plan`、`extension_surface`）。
  - 客户端可在 `clientCapabilities._meta["deepzora.com"]` 声明 `required` 能力与版本；不支持的必要能力（例如 `applicationConfig schemaVersion 2`）会在 `initialize` 直接失败，不创建不受限会话。
  - `session/new|load|resume` 支持可选 `_meta["deepzora.com"]`：`applicationConfig`（`schemaVersion`、`preset`、`toolCeiling`、`builtinTools`、`modules`、`permissionMode`）与 `ui.surfaces`。畸形元数据、未知模块、未知界面表面、非法权限模式在工厂构建前返回 `-32602`。
  - 生效限制写入会话元数据并在 `session/load|resume`、配置切换、模型/effort 切换和扩展重载时保留；旧客户端不发送新字段时完全沿用原行为。
  - 权限上限不可放宽：受限会话的 `tool_approval` 选项仅暴露允许的模式；通过 `session/set_config_option` 请求更宽模式会被拒绝；重载后仍保留上限；`session/load` 携带冲突限制会被拒绝；旧编辑器重开受限会话仍继承已保存限制。
  - 会话响应通过可选 `_meta["deepzora.com"]` 回报已应用的配置；旧客户端忽略未知字段。
- 精简引擎程序 `cmd/deepzora-engine`：
  - 与完整 CLI 共用 `internal/acpcommand.Run` 执行入口；`internal/cli/acp.go` 仅委托该入口。
  - 不导入 `internal/cli`、`desktop` 或 `desktop/frontend`，不打包 Web 产物；依赖列表已核对干净。
- ACP 命令/测试迁移到 `internal/acpcommand`，包含原 CLI 的 ACP 工厂、配置选项、子代理 provider 解析与扩展 provider 测试。
- 非 Go 宿主示例与验收脚本：`docs/plans/deepzora-refactor/wp-07/host_example/acp_host.py`（Python 标准库，直接经 stdio JSON-RPC 驱动精简引擎与本地 OpenAI 兼容 mock provider）。

## 验证结果（2026-12-18，macOS arm64）

- Go：`go test ./internal/acp ./internal/acpcommand ./engine -count=1` 通过；`go test ./internal/cli -count=1` 通过；`go build ./...` 通过。
- 非 Go 宿主：`python3 docs/plans/deepzora-refactor/wp-07/host_example/acp_host.py --binary /tmp/wp07/deepzora-engine --evidence docs/plans/deepzora-refactor/wp-07/evidence/acp-host` 通过，39 项检查全部为 true（commit `e093181c4`，Makefile `verify-wp07-acp-host`）。
  - 与 WP-06 相同任务：读取 `docs/guide.md`，审批允许后写入 `summary.md`，内容与 WP-06 一致（`# Summary\n\nOrganized docs.\n`，SHA-256 `0bb9b120...`）。
  - 审批：允许写入一次；拒绝请求不产生 `denied.md`；共观察 3 次 `session/request_permission`（允许摘要、拒绝、重复请求）。
  - 取消：流式输出后发送 `session/cancel`，`stopReason=cancelled`，取消后可继续提交并获得正常回答。
  - 重复请求：相同 `WRITE_SUMMARY` 请求结果与文本稳定，落盘文件字节不变。
  - 会话重开：进程重启后旧编辑器 `session/load` 可恢复受限会话与历史；`tool_approval` 仍只有 `read-only/workspace-write`；尝试放宽与冲突重开均被拒绝；`_deepzora.com/session/reloadExtensions` 后上限仍保留。
  - 旧编辑器：不发送新字段可 `initialize`、`session/new`（默认三种权限选项、无新增 `_meta`）并完成普通对话。
  - 新宿主要求的 `applicationConfig schemaVersion 2` 在 `initialize` 返回错误；未知模块与畸形 `_meta` 在 `session/new` 返回错误且未调用工厂。
  - Provider 请求使用隔离 home 中 `.env` 的密钥（`Bearer host-example-key`）；暴露工具仅 `read_file`、`write_file`；系统提示包含所选 `docs-assistant` 预设正文。
- 精简程序依赖：`go list -deps ./cmd/deepzora-engine` 保存于 `evidence/acp-host/engine-deps.txt`，不含 `desktop`、`internal/cli` 或 `frontend`。
- 证据：`evidence/acp-host/evidence.json`、`engine-deps.txt`、四个场景的 stderr 日志。
- 2026-12-21 在 `ce94f7878` 重新构建 `/tmp/wp07/deepzora-engine`（SHA-256 `daa2a8bd…`）并重跑非 Go 宿主验收：39/39 检查通过，旧编辑器兼容、受限会话重开、限制不可放宽、取消/拒绝/重复请求结果保持一致；证据 `evidence/acp-host/evidence.json` 已刷新。
- 2026-12-21 在 `931c7c214` 重建精简引擎（SHA-256 `3f0a88d3…`）并复验：44/44 检查通过。新增跨语言扩展界面场景：隔离 home 安装 `docs-organizer` 示例 sidecar（`authorizedTier=full_trust`），受限会话通过 `available_commands_update` 发现 `docs-organizer:organize`，执行 `/docs-organizer:organize` 后收到 `_deepzora.com/extension_surface` 与 `_meta.deepzora.com.extensionSurface` 结构化 `organizer-panel`（4 个文档条目、`apply`/`cancel` 动作、`draggable=true`、标题 `Organize documents`），同时收到包含 `Organize documents` 的纯文本回退；未声明 `extensionSurface` 能力的旧客户端仍仅收到文本。
- 2026-12-21 在 `5295afa9c` 重建精简引擎（SHA-256 `77761839…`）复验：**49/49** 全部通过，`evidence/acp-host/evidence.json` 已刷新。
- 2026-12-21 在 `3d2340c23` 复验：49/49 检查通过。新增旧编辑器扩展回退验证：未声明 `extensionSurface` 能力的旧客户端同样能发现 `docs-organizer:organize` 并执行，仅收到包含 `Organize documents` 的文本回退，且不收到任何 `_deepzora.com/extension_surface` 结构化通知。
- 2026-12-21 在 `74d69499d` 复验：47/47 检查通过。新增 ACP 跨语言写操作验证：`/docs-organizer:cancel` 返回 `Cancelled; no files written.` 且不产生摘要；`/docs-organizer:apply` 返回 `Summary written once to organize-summary.md.` 并写入 0600 的 `organize-summary.md`（139 字节，按默认分桶 Guides/Reference/Archive，SHA-256 `e8d0aafb460db18ddbc39548f623cdaa0b414f14a54d5512f2d717dd631b322e`）；重复 apply 返回 `Summary already exists; no duplicate write.` 且摘要字节与哈希不变；证据 `evidence/acp-host/evidence.json` 已刷新。

## 未完成 / 限制

- Linux 与 Windows 的非 Go 宿主/精简程序验收尚未执行。
- mock provider 只回放固定 SSE，未调用真实厂商模型端点。
- 当前协商的模块限制覆盖 `coding`、`browser`、`team`、`scheduler`、`bots` 五个模块；与 WP-09 的 `[modules]` 门禁共用运行时解析（关闭编程移除编程工具/技能并切换通用提示、关闭浏览器不调用 provider/不启动外部 Chrome、关闭团队不绑定团队席位、关闭渠道不启动渠道后台服务、关闭普通定时任务不注册调度器）。
- 未执行真实旧编辑器 GUI 集成；旧客户端兼容通过原生 ACP JSON-RPC 请求验证。
