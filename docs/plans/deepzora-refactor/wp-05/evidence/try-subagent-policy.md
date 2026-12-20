# 设置页子代理试运行的应用级策略边界

## 问题

`desktop.App.TrySubagentProfile` 是与会话隔离的“试运行”直接宿主入口：它自行从配置装配只读工具表，不经过活动控制器的注册表。此前它总是用 `builtin.Workspace.Tools()` 注册全部内置工具，忽略了：

- `[tools].enabled` 的内置工具白名单；
- `modules.Selection` 的 coding 模块开关（关闭时真实 Boot 会移除 `code_index`、`delete_symbol`）；
- 活动实例的 `RuntimeLimits`（应用 `ToolCeiling` 与显式 `BuiltinTools` 选择，含显式空集）。

这使设置页预览可以越过应用级能力上限/模块选择，与 WP-05“安装和启用状态、预设与会话权限只能继续缩小范围”“直接宿主调用不得放宽”冲突。

## 修复

- `desktop/subagents_app.go` 新增 `trySubagentWorkspaceToolRegistryWith`：按 `cfg.Tools.Enabled`（或在实例 `HasBuiltinTools` 时按 `RuntimeLimits.BuiltinTools`，显式空集时 `ExplicitEmpty=true`）调用 `ws.Tools(...)`；coding 模块禁用时跳过 `code_index`/`delete_symbol`；存在 `HasToolCeiling` 时在注册前以 `agentpreset.ToolCeilingAdmission(limits.ToolCeiling, plugin.ToolPrefix)` 调用 `parentReg.RestrictAdmission`，后续添加的每个工具都必须通过应用上限。
- `TrySubagentProfile` 读取活动标签控制器的 `RuntimeLimits()`（通过可选接口断言，不改变 `control.SessionAPI` 接口），并使用当前配置解析出的模块选择 `desktopConfigModules(cfg)`。该入口不读取会话级预设，保持“独立预览”语义，但应用上限、内置工具选择与模块开关仍然生效。
- 保留 `trySubagentWorkspaceToolRegistry(cfg, root)` 作为旧单测兼容包装，内部委托新函数并传入 legacy 模块选择与空 limits。

## 测试

- 新增 `desktop/subagents_try_policy_test.go`：
  - `TestTrySubagentToolRegistryHonorsConfiguredToolsAndCodingModule`：`read_file` 保留，白名单外的 `bash/pwsh/ls/web_fetch/code_index` 不注册；coding 启用保留 `code_index`，禁用后 `code_index`/`delete_symbol` 移除而 `read_file` 仍可用。
  - `TestTrySubagentToolRegistryHonorsRunTimeLimits`：`ToolCeiling=["read_file"]` 仅保留 `read_file`；`HasBuiltinTools=true` 且列表为空时注册 0 个工具；显式只选 `read_file` 时仅 1 个工具。
  - `TestTrySubagentProfileHonorsConfiguredToolsAndCodingModule`：真实 `TrySubagentProfile` 读取项目 `[tools].enabled = ["read_file","code_index"]` 与用户 `[modules] coding=false`，mock provider 收到的工具列表含 `read_file`，不含 `bash/code_index/write_file/ls`。
  - `TestTrySubagentProfileHonorsActiveInstanceToolCeiling`：活动标签控制器报告 `ToolCeiling=["read_file"]` 时，即使 profile 请求 `bash/code_index`，mock provider 也仅收到 `read_file`。
- 验证命令：`go test ./desktop -run 'TestTrySubagent|TestSubagent|TestHostContractGeneratedFilesAreCurrent' -count=1`（通过，1.514s）。

## 限定

- 该入口仍不应用会话级预设（独立预览语义）；插件授权/完整信任进程开关仍由加载期门禁处理，试运行工具表不加载插件/MCP 工具。
