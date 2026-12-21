# WP-05 统一权限与模块选择（启动记录）

状态：**已启动，未完成验收**。记录时间 2026-12-18。依赖 WP-04（进行中）。

## 已完成的首批改造：区分“沿用默认”与“明确不启用任何工具”

- `internal/boot/boot.go` 新增 `BuiltinToolSelection` 与 `Options.BuiltinTools`：
  - `Options.BuiltinTools == nil`：沿用 `cfg.Tools.Enabled` 旧语义（空清单 = 启用全部内置工具）。
  - 非 nil 且 `Enabled` 为空：显式不注册任何内置工具（MCP/插件/模块工具由各自装配路径另行控制）。
  - 非 nil 且 `Enabled` 非空：仅注册列出的内置工具。
- `internal/tool/builtin/workspace.go` 新增 `Workspace.ExplicitEmpty`；为 true 时空启用清单返回空集合，零值保持旧“空 = 全部”契约。`addBuiltins` 在工作区与非工作区两条分支均传递该语义，shell 注册仍以注册表中已有 `bash` 为前提。
- 测试：
  - `go test ./internal/tool/builtin -run TestWorkspaceExplicitEmptySelection -count=1` 通过（显式空集返回 0 个工具；显式指定名称返回 1 个；零值仍返回全部）。
  - `go test ./internal/boot -run 'TestAddBuiltins' -count=1` 通过（工作区根与空工作区根两种路径下，显式空集注册 0 个工具）。

## 已完成：扩展回调不得把宿主拒绝改成批准

- `internal/extension/dispatch/dispatch.go`：在 `permission.decision` 点，宿主决定为 `deny` 时扩展返回 `allow` 不再写入 `result.Permission`，而是记录一条审计提示（`extension … attempted to allow the tool after a host deny; host deny stands`）并继续遍历，后续扩展仍可 deny/block；宿主 `deny` 保持最终。`Permission` 语义改为“只能收窄”，`payloads.go` 与 `agent/extensions.go` 注释同步更新。
- `internal/agent/extensions.go`：调用方不再因 `result.Permission == true` 把 `*allow` 设为 true（去掉放宽路径，保留宿主原决定）。
- 回归测试：
  - `go test ./internal/extension/dispatch -run TestPermission -count=1` 通过（含 `TestPermissionAllowCannotOverrideHostDeny`、`TestPermissionFirstRulingTerminal` 宿主允许下的终结语义、`TestPermissionDeny`、`TestPermissionBlock`）。
  - `go test ./internal/agent -run TestPermission -count=1` 通过（含 `TestPermissionDecisionExtensionAllowCannotOverrideHostDeny`：全信任扩展返回 allow 时工具执行 0 次、产生审计提示，通知计数仍为 1；`TestPermissionDecisionSlotOwnerFinalAfterChainAllow` 仍由策略所有者否决）。

## 已完成：注册与执行两个时点的准入检查

- `internal/tool/tool.go`：新增 `admittedLocked`；`Registry.Get` 与 `Registry.ResolveCall`（精确名与 MCP 别名两条路径）在执行查找时重新检查 `admit` 准入谓词。即使工具在准入通过时已注册、之后准入状态收紧，`Get`/`ResolveCall` 也不会再返回该工具；注册时仍由 `Add` 拒绝并丢弃既有未准入工具。
- 回归测试：`go test ./internal/tool -run TestAdmissionIsRecheckedAtExecutionLookup -count=1` 通过（注册时允许 → 收紧后 `Get` 返回 false、`ResolveCall` 返回 nil）。

## 已完成：应用工具能力上限（ToolCeiling）

- `internal/agentpreset/admission.go` 抽取 `toolAdmissionFor`，新增严格版 `ToolCeilingAdmission(entries, mcpPrefix)`：沿用预设语法（精确名、glob、`mcp:<server>`、`mcp:*`，含 bash/pwsh 别名），但不隐式放行 `use_capability` 等路由工具；空清单不放行任何工具。
- `internal/tool/tool.go` 新增 `Registry.RestrictAdmission(admit)`：把新谓词与现有准入谓词做 AND，并移除不满足组合谓词的工具；`Add`、`Get`、`ResolveCall` 均使用组合后的谓词，后续预设或模块无法放宽应用上限。
- `internal/boot/boot.go` 新增 `Options.ToolCeiling []string`：`Build` 在应用预设准入之后调用 `RestrictAdmission(agentpreset.ToolCeilingAdmission(opts.ToolCeiling, plugin.ToolPrefix))`，因此应用上限 ∩ 预设 ∩ 模块/插件准入只会收窄。
- 测试：`go test ./internal/tool ./internal/agentpreset -count=1` 通过（含 `TestRestrictAdmissionIntersectsWithExistingAdmission` 与 `TestToolCeilingAdmissionIsStrict`）。

## 已完成：终端/`!` 命令入口不能绕过命令权限

- `internal/tool/tool.go` 新增 `Registry.Admitted(name)`；`internal/control/controller.go` 新增 `Options.ToolAdmission` 与 `Controller.shellCommandAllowed`，在 `runShell` 发出 `ToolDispatch` 之前检查：实例工具准入拒绝该 shell 工具（bash/pwsh）或权限策略 `DecideSubject` 为 `Deny` 时不执行命令，改为发出 `Notice`（`shell command denied by permission policy`）。
- `internal/boot/boot.go` 将 `ToolAdmission` 绑定到该实例工具注册表（`_, ok := reg.Get(name)`），因此应用 `ToolCeiling`、预设准入、工具白名单与 `[permissions] deny` 同时约束模型工具、桌面终端（`RunShellForTab`）和 `!` 命令。
- 测试：`go test ./internal/control -run TestRunShell -count=1` 通过，新增 `TestRunShellDeniedByPermissionPolicy` 与 `TestRunShellDeniedByToolAdmission`（被拒时无 `ToolDispatch`，并产生拒绝提示）。

## 已完成：缺失预设回落时应用上限仍生效

- 新增测试 `TestApplicationCeilingSurvivesMissingPresetFallback`（`internal/boot/permission_ceiling_test.go`）：已记录预设的 `agentpreset.Missing` 回落到默认（工具不受限）后，应用 `ToolCeiling` 仍只放行清单内工具，`bash`/`pwsh` 无法恢复。
- 验证：`go test ./internal/boot -run TestApplicationCeilingSurvivesMissingPresetFallback -count=1` 通过。

## 已完成：子代理派生注册表继承父准入

- `internal/tool/tool.go` 新增 `Registry.Admission()` 返回组合后的准入谓词。
- `internal/agent/task.go` 新增 `derivedToolRegistry(parent)`：`FilterRegistry`、`ReadOnlySubagentToolRegistryForDepthWithRuntime`、`FilterReadOnlyRegistry` 三个派生注册表在创建时继承父注册表的准入谓词，后续向子注册表添加的代理/工具同样受父实例的应用上限与预设过滤约束。
- 回归测试：`TestDerivedSubagentRegistriesInheritParentAdmission`（`internal/agent/subagent_admission_test.go`）通过——父注册表只准入 `read_file` 时，派生注册表保留 `read_file`，添加 `bash` 被拒绝，`Admitted("write_file")` 为 false；`go test ./internal/agent -run 'TestDerivedSubagentRegistriesInheritParentAdmission|TestSubagent' -count=1` 通过。

## 已完成：工具代理（use_capability）不得绕过准入

- `internal/agent/usecapability.go`：解析 `mcp-tool:<server>/<tool>` 得到规范工具名后，先检查 `registry.Admitted(modelName)`；未准入时返回 `resolveUnavailable`（`capability unavailable: ... not admitted by this instance`），不再通过已连接宿主工具列表或延迟连接路径回退解析目标。
- 回归测试：`TestCapabilityProxyRefusesUnadmittedMCPTool`（`internal/agent/usecapability_admission_test.go`）通过——注册表准入拒绝 `mcp__docs__search` 时，`use_capability` 调用 `mcp-tool:docs/search` 返回不可用且不设置可执行目标。

## 已完成：重载（Rebuild）保留实例上限

- `internal/control/controller.go` 新增 `RuntimeLimits`（`ToolCeiling`/`HasToolCeiling`、`BuiltinTools`/`HasBuiltinTools`、`LookupEnv`）与 `Controller.RuntimeLimits()`；`Options.Limits` 在 `New` 时保存副本。
- `internal/boot/boot.go` 在构建控制器时写入这些限制；`internal/boot/reload.go` 新增 `inheritRuntimeLimits(old, &opts)`，在 `rebuildWithPrevious` 中把旧控制器的应用上限、内置工具选择（含显式空集）与环境查找函数带入新构建；宿主显式传入的新限制优先。
- 测试：`TestInheritRuntimeLimitsPreservesExplicitEmptyAndLookup`（`internal/boot/rebuild_limits_test.go`）通过——显式空 `ToolCeiling` 与显式空 `BuiltinTools` 在重载后仍为“非 nil 空集”，`LookupEnv` 保留，显式新上限不会被覆盖。

## 已完成：后台动态发现与代理工具回归

- 新增 `TestAdmissionRejectsToolsDiscoveredAfterCeiling`（`internal/tool/admission_execution_test.go`）：先设置准入上限再动态注册工具时，上限外工具（如后来发现的 MCP 工具）被 `Add` 拒绝，上限内工具正常保留。
- 新增 `TestCapabilityProxyRefusesUnadmittedRegistryTool`（`internal/agent/usecapability_admission_test.go`）：`use_capability` 通过 `tool:bash` 解析被准入拒绝的注册表工具时返回 `Unavailable` 且 `SkipExecute`，代理不绕过注册表准入。
- 验证：`go test ./internal/tool -run TestAdmissionRejectsToolsDiscoveredAfterCeiling -count=1`、`go test ./internal/agent -run TestCapabilityProxyRefusesUnadmittedRegistryTool -count=1` 均通过。

## 已完成：桌面交互终端入口也受命令权限约束

- `internal/permission` 新增 `Policy.DeniesTool(toolName)`：任一针对该工具（含 bash/pwsh 别名）的 deny 规则存在时返回 true；`internal/control` 新增 `Controller.ShellEntryAllowed(toolName)`，同时检查实例工具准入（应用上限/预设/模块/工具白名单）与命令 deny 规则。
- `desktop/terminal.go` 新增 `terminalShellToolName` 与 `terminalShellAllowed`：`CreateTerminalForTab` 在解析 shell 后按 bash/pwsh 检查权限，被拒返回 `errTerminalShellDisabled`；`TerminalWorkspaceForTab` 将可用性置为不可用并给出权限原因；`WriteTerminalForTab` 在权限撤销后拒绝继续向已打开终端写入。
- 测试：`TestShellEntryAllowedFollowsAdmissionAndPermission`（control）与 `TestInteractiveTerminalEntryHonorsControllerAdmission`（desktop，覆盖创建拒绝、权限撤销后写入拒绝、可用性视图原因）通过。

## 已完成：恢复旧编程会话按当前模块刷新默认提示词

- 修复默认 Agent 会话恢复时沿用旧编码提示词的问题：`control.Options.RefreshRestoredSystemPrompt` 让 Boot 在模块选择显式存在（`Modules`/`ModuleResolver`）或 `coding` 模块关闭时，把旧会话中已持久化的内置默认编码/通用提示词替换为当前基础提示词；仅在首条 model message 属于两个内置默认提示词前缀且当前基础提示词也属于内置默认时才替换，不重写用户自定义提示词、压缩摘要上下文或展示历史。
- `boot.Options` 到 `control.Options` 已接线；`internal/boot` 新增 `TestEffectRestoredCodingSessionDropsCodingToolsWhenModuleDisabled`：关闭 coding 后恢复旧编码会话，验证历史保留、提示词切换为 general-purpose agent、`code_index/delete_symbol/review/security_review/init/lsp_*` 均未注册、`read_file/write_file/bash` 保留。
- 验证：`go test ./internal/control -count=1` 全量通过（144s）；`go test ./internal/boot -count=1` 全量通过（106s）。2026-12-21 聚焦复跑 `internal/boot` 授权/模块/工具上限门禁 5 项全部通过（1.798s），证据 [evidence/focused-authorization-regression.txt](evidence/focused-authorization-regression.txt)；另复跑直接宿主调用门禁 `TestMCPAppCallToolEnforcesControllerGates`（7 子用例：允许执行、admission、server admission、禁用、未授权、显式 deny 均拒绝且零 dispatch）与桌面 tab 绑定测试（0.572s/0.784s），证据 [evidence/direct-host-mcp-app-regression.txt](evidence/direct-host-mcp-app-regression.txt)；并复跑扩展 deny 不可改写、子代理准入继承、工具代理拒绝未准入 MCP/注册表工具、执行时准入复查/后台发现/多重准入交集、`!` 命令/桌面终端准入与权限拒绝共 10 项跨包聚焦测试（0.378s–0.547s）全部通过，证据 [evidence/cross-package-gate-regression.txt](evidence/cross-package-gate-regression.txt)。
- 新增 `TestPresetCeilingAndModuleLayersIntersect` 固化多层取交：会话预设 `read_*/write_file/code_index/mcp:docs` ∩ 应用上限 `read_*/bash/code_index/mcp:docs/mcp:other` 后，`write_file` 因上限拒绝、`bash`/`mcp:other` 因预设拒绝、`mcp:docs` 通过；再叠加关闭 coding 模块移除 `code_index` 注册，验证准入谓词不被放宽。

## 已完成：Provider 边界验证会话预设∩应用上限∩关闭 coding 模块

- 新增 `TestEffectPresetCeilingAndModuleDisableIntersectAtProviderBoundary`（`internal/boot/permission_layers_effect_test.go`）：真实 Boot 构建时同时设置项目会话预设（允许 `read_file/write_file/code_index/bash`）、应用 `ToolCeiling`（含前述工具与 `use_capability`，不含 `web_search`）并关闭 coding 模块，然后执行真实回合检查 provider 可见工具与注册表。
- 验证结果：provider 工具仅含 `read_file/write_file/bash/use_capability`；`code_index/delete_symbol/review/security_review/web_search` 与全部 `lsp_*` 均未出现在 provider 工具或 `AllToolContractEntries` 中；`web_search` 因应用上限被拒绝，coding 工具因模块关闭被移除。
- 验证：`go test ./internal/boot -run TestEffectPresetCeilingAndModuleDisableIntersectAtProviderBoundary -count=1 -v` 通过。

## 已完成：Provider 边界验证显式空内置工具与空上限

- 新增 `TestEffectExplicitEmptyBuiltinsAndCeilingExposeNoProviderTools`（`internal/boot/permission_layers_effect_test.go`）：真实 Boot 同时传入 `BuiltinTools: &BuiltinToolSelection{Enabled: []string{}}` 与 `ToolCeiling: []string{}`，执行真实回合后验证 provider 可见工具为 0，`AllToolContractEntries` 也为空，不会回落到旧“空清单=全部”语义。
- 验证：`go test ./internal/boot -run TestEffectExplicitEmptyBuiltinsAndCeilingExposeNoProviderTools -count=1 -v` 通过。

## 已完成：MCP 服务端准入与 ToolCeiling 取交

- 修复应用工具上限只过滤注册表、不约束 MCP 服务端的缺口：此前 `ToolCeiling` 排除某个 MCP 服务时，服务端仍按会话预设进入 eager 连接与后台目录发现，可能启动进程或挂载共享宿主客户端并出现在能力目录。`internal/agentpreset/admission.go` 新增 `ToolCeilingAdmitsMCPServer(entries, mcpPrefix)`，从与 `ToolCeilingAdmission` 相同的清单派生服务端谓词：`mcp:<server>`、`mcp:*`、直接列出规范 `mcp__<server>__<tool>` 精确条目可放行对应服务端；glob 与内置工具条目不匹配 MCP 服务，空清单不放行任何服务端（与 `ToolCeilingAdmission` 对 `mcp__` 名称跳过模式匹配的语义一致）。
- `internal/boot/agent_preset_select.go` 新增 `effectiveMCPServerAdmission(preset, ceiling)`：会话预设 `AdmitsMCPServer` 与应用 `ToolCeiling` 取交，两者都未限制时为 nil。`internal/boot/boot.go` 的宿主会话 `ExtraPlugins` eager 连接、用户/项目配置 MCP 的 `registerEnabledMCP` 后台目录发现与 `applyAgentPresetMCP` 的能力运行时统一使用该组合谓词，因此在任一层的允许之外，服务端不会启动进程、不会复用共享宿主客户端，也不会进入能力目录或被 `use_capability` 路由。
- 测试：
  - `TestToolCeilingAdmitsMCPServerIsStrict`（`internal/agentpreset/ceiling_test.go`）验证精确服务条目、精确工具条目、`mcp:*`、glob 拒绝、空清单与规范化服务名前缀。
  - `TestEffectiveMCPServerAdmissionIntersectsPresetAndCeiling`（`internal/boot/permission_ceiling_test.go`）覆盖 9 组交叉语义：预设/上限各自收窄、二者都允许才放行、互斥拒绝、`mcp:*` 仍受预设约束、精确工具条目与内置/空清单。
  - `TestEffectToolCeilingGatesMCPConnectionsAndCatalog`（`internal/boot/permission_ceiling_mcp_effect_test.go`）通过真实 Boot 栈同时挂载宿主会话 MCP 与自动启动的用户配置 MCP：`ToolCeiling` 仅含 `read_file/use_capability` 时两个服务端均收到 0 个 HTTP 请求且 `use_capability` 不执行 `ping`；把上限放宽为 `use_capability/mcp:*` 后同一探针两个服务端都收到请求并返回 `pong:<server>`，证明零接触来自准入而非不可达。
- 验证：`go test ./internal/agentpreset -count=1`、`go test ./internal/boot -run 'TestToolCeiling|TestEffectiveMCPServerAdmission|TestPresetCeilingAndModuleLayersIntersect|TestEffectToolCeilingGatesMCPConnectionsAndCatalog|TestEffectPresetCeilingAndModuleDisableIntersectAtProviderBoundary|TestEffectExplicitEmptyBuiltinsAndCeilingExposeNoProviderTools' -count=1 -v`、`go test ./internal/agent -run 'TestAgentPresetCeiling|TestCapabilityProxy|TestMCP' -count=1` 与相关 Boot MCP 回归全部通过。
- 顺带修正 `internal/boot/permission_layers_effect_test.go` 中两个测试函数注释错位的问题。

## 已完成：直接宿主调用 MCP App tools/call 受统一门禁

- 修复 desktop `mcpAppCallTool` 的接口断言使用未导出方法 `mcpAppCallTool`：跨包类型无法实现另一包的未导出方法，导致 `MCPAppCallToolForTab` 总是以 `runtime does not support app tool calls` 失败；改为断言导出的 `MCPAppCallTool` 并转发。
- `internal/control/mcp_apps.go` 的 `MCPAppCallTool` 在 `plugin.AppInstanceTool` 的同服务端/应用可见性/catalog generation 校验之后，新增控制器层门禁：实例工具准入（`ToolAdmission` 回调与注册表 `Admitted` 谓词，含应用 `ToolCeiling`、会话预设、模块/插件准入）、能力运行时 `AdmitsServer`（会话预设∩应用 `ToolCeiling` 的整台服务端准入）与 `ServerEnabled`（服务端在当前会话启用）、`remoteTool.MCPServerAuthorized()` 实时服务器授权、`permission.Policy.ExplicitlyDenies` 显式 deny 规则。任一拒绝都在发出 `ToolDispatch`、运行 hooks 或调用 `tools/call` 之前返回错误；此前直接宿主调用只校验实例绑定与 hooks。
- 修正准入谓词与注册的区别：app-only MCP 工具（`visibility: ["app"]`）不会进入模型可见工具注册表，不能用 `reg.Get` 作为准入判断。`internal/boot/boot.go` 传入的 `ToolAdmission` 改为纯准入谓词 `reg.Admitted`；`internal/control/controller.go` 的 `shellCommandAllowed` 与 `ShellEntryAllowed` 额外要求 shell 工具已在注册表中注册（`reg.Get`），因此 `RunShell`、`!` 与交互终端仍拒绝未注册或已挂起的命令工具，而 app-only MCP 工具按与模型工具相同的 `ToolCeiling`/预设准入判断。`internal/agent/usecapability_runtime.go` 导出 `ServerEnabled` 供直接宿主调用检查服务端启用状态。
- 测试：
  - `TestMCPAppCallToolEnforcesControllerGates`（`internal/control/mcp_apps_gate_test.go`）使用真实 `HostProfileDesktopApps` 插件宿主与协商 Apps 扩展的 Streamable-HTTP MCP 夹具，7 个子用例：授权 `app_ping` 正常执行并产生 1 次 `tools/call`；boot 准入谓词（`reg.Admitted`）下未注册的 app-only 工具仍可执行；工具准入拒绝、服务端准入拒绝、服务端被禁用、未授权服务器、显式 permission deny 五类情况均返回对应拒绝且 `tools/call` 为 0。
  - desktop `TestMCPAppBindingSurvivesActiveTabSwitchAndClosesOriginalHost` 新增断言：跨标签 App 工具调用被标签绑定拒绝，同标签调用确实到达控制器而不再报 `runtime does not support app tool calls`。
  - `TestInteractiveTerminalEntryHonorsControllerAdmission`、`TestRunShell*` 与 `TestShellEntryAllowedFollowsAdmissionAndPermission` 继续通过，验证 shell 入口注册检查未放开未注册命令工具。
- 验证：`go build ./...`、`go test ./internal/boot ./internal/control -count=1` 通过（boot 177.828s、control 211.805s）、`go test ./desktop -run 'TestMCPApp|TestInteractiveTerminalEntryHonorsControllerAdmission' -count=1` 通过。

## 已完成：直接 MCP 生命周期入口受实例服务端准入约束

- 固化直接宿主 MCP 生命周期入口的准入：`ConnectMCPServer`、`RegisterMCPServerOnDemand`、`AddMCPServer` 与 `ConnectConfiguredMCPServer` 均先经 `checkAgentPresetMCPServer` 调用能力运行时 `AdmitsServer`（会话预设∩应用 `ToolCeiling`），在连接客户端/启动进程、写用户全局配置或记录显式启动之前拒绝；错误信息明确包含 `agent preset` 与 `instance tool ceiling`。
- 新增 `TestMCPLifecycleAdmissionRefusesExcludedServerBeforeSideEffects`（`internal/control/mcp_lifecycle_admission_test.go`）：真实本地 HTTP MCP 夹具 + `CapabilityRuntime.SetServerAdmission` 排除 `blocked`，验证 `ConnectMCPServer`、`RegisterMCPServerOnDemand` 与 `AddMCPServer` 均返回含 preset/tool ceiling 的拒绝、stub 收到 0 个 HTTP 请求、`AddMCPServer` 不写入用户 `config.toml`；随后允许同一 stub 连接成功并返回工具，证明夹具可达且拒绝来自准入。
- 验证：`go build ./...`、`go test ./internal/control -run TestMCPLifecycleAdmissionRefusesExcludedServerBeforeSideEffects -count=1 -v`、`go test ./internal/control -count=1`（143.796s）通过。

## 已完成：规划器与只读子代理执行注册表继承父准入（2026-12-19）

- `internal/agent/task.go` 的 `plannerExecutionRegistry` 与 `strictReadOnlyExecutionRegistry` 改用 `derivedToolRegistry(parent)` 创建过滤注册表，不再从无准入谓词的新注册表开始；父实例的应用 `ToolCeiling`/会话预设/模块准入在后续动态 `Add` 与 `Admitted` 查询中持续生效。
- 扩展 `TestDerivedSubagentRegistriesInheritParentAdmission` 覆盖 `plannerExecutionRegistry` 与 `strictReadOnlyExecutionRegistry`：保留已准入的 `read_file`，拒绝重新添加父准入拒绝的 `bash`，`Admitted("write_file")` 为 false。
- 验证：`go test ./internal/agent -run 'TestDerivedSubagentRegistriesInheritParentAdmission|TestAgentPresetCeiling|TestCapabilityProxy' -count=1`、`go test ./internal/agent ./internal/boot -run 'TestDerivedSubagentRegistriesInheritParentAdmission|TestEffectPresetCeiling|TestApplicationCeiling|TestPresetCeiling' -count=1` 与 `go test ./internal/agent -count=1`（30.754s）通过。

## 已完成：规划器工具注册表继承父准入（2026-12-19）

- `internal/agent/planner_registry.go` 的 `PlannerToolRegistry` 不再从无准入谓词的新注册表开始：它继承父注册表准入谓词并仅豁免 `submit_plan`（planner 唯一交付通道，受限预设只列研究工具时仍可提交计划）；后续动态添加与 `Admitted` 查询继续受父实例应用 `ToolCeiling`/会话预设约束，隔离 `use_capability` 代理保留。
- `TestDerivedSubagentRegistriesInheritParentAdmission` 纳入 `PlannerToolRegistry(parent)`；规划器预设上限测试继续通过。
- 验证：`go test ./internal/agent -run 'TestDerivedSubagentRegistriesInheritParentAdmission|TestAgentPresetCeilingSurvivesRegistryAndCapabilityChildren' -count=1` 与 `go test ./internal/agent -count=1`（30.184s）通过。

## 已完成：共享 MCP Host 直接访问按控制器准入过滤（2026-12-19）

- `mcpManager` 新增控制器级 `serverAllowed` 过滤；`mcpServerAvailable` 同时检查能力运行时 `AdmitsServer`（会话预设 ∩ 应用 `ToolCeiling`）与 `ServerEnabled`（当前会话启用状态）。共享 `plugin.Host` 场景下，`MCPPrompt`、`@server:uri` 资源引用/读取、`serverNames` 与 `failures` 不再暴露或访问兄弟会话已连接但本控制器被排除或未启用的 MCP 服务；旧控制器无能力运行时保持原行为。
- 新增 `TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission`（`internal/control/mcp_shared_host_access_test.go`）：真实本地 Streamable-HTTP MCP 夹具发布 tools/prompt/resource，经允许的控制器连接并启动 phase B 后，验证允许控制器可读取 prompt 与 resource；共享同一 Host 的“被预设/上限排除”和“准入允许但本会话未启用”控制器均看不到 prompt、不能通过 `ResolveRefs` 或 `readResource` 读取资源且服务端收到 0 次额外请求。
- 能力路由连接状态改用控制器过滤视图：`Controller.mcpConnectionState()` 复用 `mcpManager.serverNames()`/`failures()`，`routeCapabilities` 不再直接读取共享 Host 的全量 `ServerNames()`/`Failures()`；共享 Host 中被排除或未启用的兄弟服务器不会被标记为 Connected/Failed。扩展同一测试断言允许控制器看到 `shared` 连接，被排除与未启用控制器状态为空。
- 验证：`go test ./internal/control -run TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission -count=1 -v` 通过；`go test ./internal/control -count=1` 通过（189.707s），`go test ./internal/boot ./engine -count=1` 通过（129.972s / 18.072s）。

## 已完成：MCP 导入入口在落盘前校验服务端准入（2026-12-19）

- `Controller.ImportMCPEntries` 在调用 `config.ImportCCSwitchMCPEntries` 写入用户配置之前遍历待导入条目，逐个调用 `checkAgentPresetMCPServer` 校验会话预设 ∩ 应用 `ToolCeiling` 的服务端准入；任一被排除时返回包含 `excluded by agent preset`/`tool ceiling` 的错误，不落盘配置、不连接服务端。
- 扩展 `TestMCPLifecycleAdmissionRefusesExcludedServerBeforeSideEffects`：被排除条目调用 `ImportMCPEntries` 返回准入错误、MCP 探针 0 次请求、`UserConfigPath()` 不存在。
- 验证：`go test ./internal/control -run TestMCPLifecycleAdmissionRefusesExcludedServerBeforeSideEffects -count=1 -v` 通过；`go test ./internal/control ./engine -count=1` 通过（196.653s / 18.059s）。

## 已完成：install_source 连接 MCP 前校验服务端准入（2026-12-19）

- `installsource.Options` 新增 `AdmitMCP func(string) bool`；`applyInstallMCP` 在加载配置、断开旧服务、连接与落盘前检查准入，被排除时返回错误且无副作用。
- `boot` 在构造 `install_source` 时传入实例 `admitMCPServer`（会话预设 ∩ 应用 `ToolCeiling`）；`ConnectMCP` 闭包自身也先检查准入，防止任何调用路径绕过。
- 新增 `TestApplyMCPRefusedByAdmissionBeforeSideEffects`：被排除服务器 apply 返回 failed 动作、`ConnectMCP` 0 次调用、项目配置未生成。
- 验证：`go test ./internal/installsource ./internal/boot ./engine ./internal/control -count=1` 通过（1.670s / 209.679s / 23.335s / 252.860s）。

## 已完成：共享 Host 的 MCP 能力矩阵按控制器准入过滤（2026-12-19）

- `plugin.Host.CapabilityViewsFor(allowed)` 新增按服务器名过滤的协商矩阵；`CapabilityViews()` 保持 nil 过滤兼容。
- `Controller.MCPCapabilityViews()` 在共享 Host 场景传入 `mcpManager.allowsServer`（准入 ∩ 本会话启用），被准入排除或本会话未启用服务器的兄弟会话连接不再影响当前实例视图。
- 扩展 `TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission`：允许控制器协议层为 negotiated，被排除与未启用控制器均为未协商。
- 验证：`go test ./internal/plugin ./internal/control ./internal/boot ./engine -count=1` 通过（25.343s / 261.019s / 216.512s / 23.928s）。

## 已完成：共享 Host 的 MCP 服务器状态视图按控制器过滤（2026-12-19）

- `plugin.Host` 新增 `ServersFor`/`FailuresFor`/`ConnectingServersFor`（nil 过滤保持旧行为）；`Controller` 新增 `MCPServers`/`MCPFailures`/`MCPConnectingServers`，按 `allowsServer`（准入 ∩ 本会话启用）过滤。
- 桌面 `mcpServersView`、`mcpConnected`、`findMCPServerView` 优先使用控制器的过滤视图（旧 SessionAPI 假实现回落原 Host 视图）。
- 扩展 `TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission`：允许控制器仅见 `shared`，被排除与本会话未启用控制器看不到服务器。
- 验证：`go test ./internal/plugin -count=1`（18.206s）、`go test ./internal/control -run 'TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission' -count=1`（0.622s）、`go test ./desktop -run 'TestResolveTerminalCommandTrustsOnlyUserConfigPath|TestTerminalCommandFromConfig' -count=1`（0.783s）；`go test ./internal/plugin ./internal/control ./internal/boot ./engine -count=1`（26.440s / 251.021s / 208.737s / 23.188s）。

## 已完成：桌面 MCP prompt/服务器名候选使用控制器过滤视图（2026-12-19）

- `Controller` 新增 `MCPPrompts` 与 `MCPServerNames`（复用 `mcpManager.prompts()`/`serverNames()` 的准入 ∩ 启用过滤）。
- 桌面 `capability_views.go`（命令面板 MCP prompt）、`slash_args.go`（`/mcp` 等服务器名候选）与 `subagents_app.go`（子代理名占用检查）改走 `controllerMCPPrompts`/`controllerMCPServerNames`，旧 SessionAPI 假实现回落原 Host 行为。
- 扩展 `TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission` 断言允许控制器可见 shared prompt/name，排除与未启用控制器为空。
- 验证：`go test ./internal/control ./internal/plugin -count=1` 通过（188.546s / 18.713s）；`go test ./desktop -run 'TestResolveTerminalCommandTrustsOnlyUserConfigPath|TestTerminalCommandFromConfig|TestSlashArgs' -count=1` 通过（0.869s）。

## 已完成：install_source 计划阶段过滤被排除 MCP（2026-12-19）

- `Execute` 在 `plan` 之后、审批/planId 之前剔除 `AdmitMCP` 拒绝的 `install_mcp_server` 动作并追加 warning；若全部动作被排除则直接返回 `blocked` 响应，调用方看不到可批准的排除服务器计划。
- 扩展 `TestApplyMCPRefusedByAdmissionBeforeSideEffects` 同时验证 `apply=false` 计划与 `apply=true` 均为 blocked、无 `ConnectMCP` 调用、无配置文件生成。
- 验证：`go test ./internal/installsource -count=1` 通过（1.838s）；`go test ./internal/boot -run 'TestPluginSpecsCarryBaseEnv|TestPartialInstance' -count=1` 通过（0.653s）。

## 已完成：Host 过滤谓词移出内部锁（2026-12-19）

- `Host.FailuresFor`、`ConnectingServersFor` 与 `CapabilityViewsFor` 的 `snapshotClientsFor` 先在锁内复制快照，解锁后再执行控制器 `allowed` 谓词，避免与能力运行时锁产生锁顺序反转；nil 过滤保持原行为。
- 验证：`go test ./internal/plugin -count=1` 通过（16.718s）；`go test ./internal/control -run 'TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission' -count=1` 通过（0.585s）。

## 已完成：ACP 可用命令使用过滤后的 MCP prompts（2026-12-19）

- `availableCommandsFor` 的 MCP prompt 枚举改为 `availableMCPPrompts(ctrl)`：控制器实现 `MCPPrompts() []plugin.Prompt` 时优先使用过滤视图（准入 ∩ 本会话启用），旧 `acpController` 假实现回落 `Host().Prompts()`。
- 验证：`go test ./internal/acp -count=1` 通过（12.456s）。

## 已完成：ServersFor 过滤集合锁外计算（2026-12-19）

- `Host.ServersFor` 先复制服务器名快照并在 Host 锁外执行控制器 `allowed` 谓词，再持锁按允许集合生成 `ServerStatus`，避免与能力运行时锁交叉。
- 验证：`go test ./internal/plugin -count=1` 通过（16.934s）；`go test ./internal/control -run 'TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission' -count=1` 通过（0.630s）。

## 已完成：桌面 MCP App 打开入口按控制器准入门禁（2026-12-19）

- `control.Controller` 新增公开 `MCPServerAvailable(server)`，复用实例准入（会话预设 ∩ 应用 `ToolCeiling`）与本会话启用状态判定。
- `desktop.MCPOpenAppInstanceForTab` 在调用共享 Host 的 `RegisterAppInstance`/`ReadResourceForApp` 前检查控制器是否准入/启用目标服务器；被预设/上限排除或本会话未启用的服务器无法打开 App、读取资源或注册实例。
- 新增 `TestMCPOpenAppInstanceForTabHonorsControllerServerAdmission`：能力运行时拒绝服务器时，打开 App 返回准入错误且不进入 Host。
- 验证：`go test ./desktop -run 'TestMCPOpenAppInstanceForTabHonorsControllerServerAdmission|TestMCPApp' -count=1` 通过（0.890s）；`go test ./internal/control -run 'TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission|TestMCPAppCallToolEnforcesControllerGates' -count=1` 通过（0.612s）。

## 已完成：桌面能力诊断按控制器准入过滤运行状态（2026-12-19）

- `capdiag.Options` 新增 `RuntimeServerAllowed func(string) bool`；`mergeRuntimeHost` 对 `Servers`、`Failures`、`ConnectingServers` 逐项过滤，nil 保持旧行为。
- 桌面 `CapabilityDiagnostics` 的 `activeDiagSnapshot` 在同一锁内返回 Host 与 `Controller.MCPServerAvailable` 门禁并传给 `capdiag`，活跃标签中被预设/上限排除或本会话停用的服务器不再以 connected/failed/deferred 出现在诊断报告中。
- 新增 `TestMergeRuntimeHostHonorsServerFilter` 与 `TestCapabilityDiagnosticsFiltersRuntimeFailuresByControllerAdmission` 分别验证过滤逻辑与桌面接线。
- 验证：`go test ./internal/capdiag ./desktop -run 'TestMergeRuntimeHostHonorsServerFilter|TestCapabilityDiagnostics' -count=1` 通过（0.232s / 0.803s）。

## 已完成：桌面 MCP 失败记录按控制器准入过滤（2026-12-19）

- `Controller` 新增 `MCPServerAdmitted(server)`，只检查实例准入（会话预设 ∩ 应用 `ToolCeiling`），不要求当前会话启用。
- `desktop.recordMCPFailure` 在写入共享 Host 失败表前检查该准入；被预设/上限排除的服务器失败不再污染兄弟标签的失败视图，允许准入的失败仍正常记录。
- 新增 `TestRecordMCPFailureSkipsServersExcludedByAdmission`。
- 验证：`go test ./desktop -run 'TestRecordMCPFailureSkipsServersExcludedByAdmission|TestMCPApp|TestCapabilityDiagnostics' -count=1` 通过（1.431s）；`go test ./internal/control -run 'TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission|TestMCPAppCallToolEnforcesControllerGates' -count=1` 通过（0.886s）。

## 已完成：allow 规则不可越过工具准入（2026-12-20）

- 新增 `TestShellAllowRuleCannotOverrideToolAdmission`（`internal/control/shell_permission_test.go`）：`Controller` 同时设置 `shellAdmission` 拒绝与显式 `bash(*)` allow 规则时，`RunShell` 不发出 `ToolDispatch`，`ShellEntryAllowed("bash")` 为 false；准入允许且 allow 规则存在时 `ShellEntryAllowed` 为 true，证明命令入口按工具准入与权限规则取交、allow 规则不能放宽准入。
- 验证：`go test ./internal/control -run 'TestShellAllowRuleCannotOverrideToolAdmission|TestShellEntryAllowedFollowsAdmissionAndPermission|TestRunShellDeniedBy' -count=1` 通过（0.697s）。

## 已完成：真实 Boot 跨模块命令权限组合（2026-12-20）

- 新增 `TestEffectCodingDisableCeilingAndCommandDenyIntersectAtShellEntry`（`internal/boot/permission_layers_effect_test.go`）：真实 `BuildRuntime` 同时设置关闭 coding 模块、应用 `ToolCeiling`（允许 `read_file/write_file/bash/use_capability`）并在项目配置中写入 `[permissions] deny = ["bash"]`；先断言 `bash` 仍已注册（排除因未注册导致的假阴），再断言 `Controller.ShellEntryAllowed("bash")` 与 `pwsh` 均为 false，证明模块选择、应用上限、工具注册与命令 deny 在同一真实实例上取交且 deny 不被其他层放宽。
- 验证：`go test ./internal/boot -run 'TestEffectCodingDisableCeilingAndCommandDenyIntersectAtShellEntry' -count=1` 通过（0.647s）。

## 禁止完全信任插件进程的实例选项（2026-12-20）

- `boot.Options.DisableFullTrustPlugins` 与 `engine.Options.DisableFullTrustPlugins` 新增：启用后跳过已安装 v2 扩展 runtime 预启动（`preflightExtensionRuntimes`）、不加载命令 hooks（`loadBootHooks` 返回空）、从本实例 `cfg.Plugins` 副本中过滤本地 stdio MCP 条目，并在 `install_source` 动态连接与控制器 `MCPConfigureSpec` 上拒绝/清空本地命令；技能/命令/提示词/主题、远程 HTTP/SSE MCP 与宿主显式 `ExtraPlugins`/`MCPServers` 保持可用。调用方 `ConfigSnapshot` 不被修改；默认 false 保持旧行为。
- 新增 `internal/boot/fulltrust_policy_test.go`：远程 HTTP MCP 仍可 `use_capability` 调用、本地 stdio MCP 不启动且不写 marker、已安装 fake runtime 的 `startExtensionPackages` 连接缝未调用、用户 settings Stop hook 正常加载而启用选项后不加载。
- 验证：`go test ./internal/boot -run TestDisableFullTrustPlugins -count=1`（2.140s）、`go test ./engine -count=1`（12.208s）及相关 Boot 回归通过；记录见 `evidence/fulltrust-policy.md`。

## 插件权限分级模型（2026-12-20）

- `pluginpkg` 新增 `PermissionTier` 三级模型（`basic`/`restricted`/`full_trust`）与 `Manifest.PermissionTier()`/`Package.PermissionTier()`：仅技能/命令/提示词/主题/代理为 basic；远程 HTTP/SSE MCP 或仅 context-file hooks 为 restricted；v2 runtime、命令 hooks 与本地 stdio MCP 为 full_trust，组合取最高等级。
- `InstalledShowText` 输出 `permission tier: <tier>`；`installsource.action` 新增公开 JSON 字段 `permissionTier`（经 `publicActions` 白名单投影），插件安装计划动作携带该等级。
- `InstalledPlugin.AuthorizedTier` 记录安装/更新时批准的最高权限等级（installsource 直接/目录安装与 plugincenter 官方安装写入），提供 `AuthorizationCovers`/`Package.AuthorizationSatisfiedBy` 覆盖校验与 `plugin show` 的 `authorization:` 展示；legacy 空记录与升级到更高等级时不会被视为已覆盖。
- 安装计划按最高等级判定风险：basic 保持 medium，restricted/full_trust 强制 high 并追加 `permission tier: <tier>` 风险原因。
- 测试：`internal/pluginpkg/permission_test.go` 覆盖全部等级与组合；`internal/installsource/plugin_runtime_test.go` 断言 runtime=`full_trust`、skills-only=`basic` 及风险原因；`engine/fulltrust_test.go` 验证 SDK 引擎启用 `DisableFullTrustPlugins` 后配置的本地 stdio MCP 不启动；`go test ./internal/pluginpkg ./internal/installsource -count=1`、`go test ./internal/cli -run Plugin -count=1`、`go test ./engine -run TestEngineDisableFullTrustPluginsBlocksConfiguredLocalMCP -count=1` 通过；记录见 `evidence/permission-tiers.md`。
- 限定：桌面 `PluginView` 字段未此次加入以避免改动当前桌面契约摘要；逐用户授权同意账本与桌面/React 展示仍待后续。

## 非空未知授权等级失败关闭（2026-12-21）

- `InstalledPlugin.HasRecordedAuthorization()` 仅把真正空 `authorizedTier` 认作 legacy；`AuthorizationSatisfied()` 对任何非空记录要求 `AuthorizationCovers`，未知值（如 `bogus`）失败关闭。
- `pluginpkg` 描述、桌面 `Plugins()`/`PluginDoctor`、`installsource` 计划风险、`plugincenter` 启用与计划检查统一使用原始 `AuthorizedTier` 判断并展示，不再把未知非空值当成 legacy 跳过。
- 新增/扩展跨包断言；`pluginpkg`、`plugincenter`、`installsource` 与桌面授权测试通过。记录见 `evidence/permission-tiers.md`。

## 启用损坏插件清单失败关闭（2026-12-21）

- `pluginpkg.SetEnabled` 启用前要求 `ParseDir` 成功，损坏/缺失清单返回 `cannot be enabled` 且不写入启用状态；随后继续执行 `AuthorizationSatisfied()` 覆盖校验。禁用路径不受影响。
- 新增 `TestSetEnabledRejectsUnreadablePluginManifest` 并更新并发状态测试夹具；`pluginpkg`/`plugincenter`/`installsource` 与桌面插件测试通过。

## 桌面 MCP OAuth 授权入口受服务端准入门禁约束（2026-12-20）

- `desktop/mcp_oauth.go` 的 `AuthenticateMCPServer` 在确认服务端配置存在后、OAuth 可用性检查与授权发现/浏览器打开之前，检查活动控制器可选接口 `MCPServerAvailable(name)`（会话预设 ∩ 实例 `ToolCeiling` 且本会话启用）；被排除时立即返回包含 `excluded by the active session preset or instance tool ceiling` 的错误，不发起 discovery 或打开授权页。
- 新增 `TestAuthenticateMCPServerRejectsExcludedServerBeforeBrowser`（`desktop/mcp_oauth_test.go`）：通过 `agent.NewMCPCapabilityRuntime` 的 `SetServerAdmission` 排除服务端，断言 `AuthenticateMCPServer` 返回准入错误且 `desktopAuthorizeHTTPMCP` 桩未被调用。
- 验证：`go test ./desktop -run 'TestAuthenticateMCPServer' -count=1 -timeout=120s -v` 通过；记录见 `evidence/mcp-oauth-admission.md`。

## 桌面 MCP 变更入口准入前置门禁（2026-12-20）

- `desktop/mcp_configuration.go` 新增 `ensureMCPServerAdmitted`（可选接口 `MCPServerAdmitted`，即会话预设 ∩ 实例 `ToolCeiling`，不要求本会话启用）；`reconnectMCPServerForRuntime` 在 `RecordExplicitStart` 与断开/重连前拒绝被排除服务端，`UpdateMCPServer` 在启用路径的启动 spec/项目启动授权前拒绝，`SetMCPServerEnabled(true)` 在写激活存储与提前 bump 代次前拒绝；禁用、卸载与清理认证入口保持可用于收敛权限。
- 新增 `desktop/mcp_admission_gate_test.go` 三项回归，断言无显式启动记录、配置字节不变、无项目启动授权文件与仅一次锁结束代次递增。
- 验证：定向 10 项 MCP 相关桌面测试全部通过；记录见 `evidence/mcp-entry-admission.md`。

## 子代理候选工具列表遵循配置与实例上限（2026-12-21）

- `AvailableSubagentTools` 不再直接返回全部内置工具：按活动标签配置 `[tools].enabled`、coding 模块开关、实例 `BuiltinTools`（含显式空集）与 `ToolCeilingAdmission` 过滤候选，保留 always-hidden 排除与排序。
- 新增 `TestAvailableSubagentToolsHonorsConfigModuleAndCeiling`；`go test ./desktop -run 'TestAvailableSubagentTools|TestTrySubagent' -count=1` 通过。记录见 `evidence/available-subagent-tools-policy.md`。

## MCP App 外部链接入口控制器准入门禁（2026-12-21）

- `MCPOpenAppLinkForTab` 在打开系统浏览器前补充 `MCPServerAvailable(binding.server)` 复核，已被预设/实例上限排除或本会话停用的 App 无法继续打开外部链接。
- 新增 `TestMCPOpenAppLinkHonorsControllerServerAdmission`；`go test ./desktop -run 'TestMCPOpenApp|TestValidatedMCPAppLink|TestMCPApp' -count=1` 通过。记录见 `evidence/mcp-app-link-admission.md`。

## 插件授权等级加载门禁（2026-12-20）

- `pluginpkg.InstalledPackage.AuthorizationSatisfied()` 统一判断已安装包能否在记录授权下加载：legacy 未记录 `authorizedTier` 保持兼容可加载；已记录授权但不覆盖当前清单最高等级（例如原地升级清单提高等级）时失败关闭，必须重新安装批准。
- 加载消费点全部接入门禁：`config.MergeInstalledPluginPackagesAt` 跳过未授权包并追加 `installed authorization ... does not cover current permission tier ...; reinstall to approve` 警告（技能/代理/MCP 均不合并）；`pluginPackageCommandRootsForHome` 跳过未授权包的命令目录；`extension/sidecar.LoadRuntimePackages` 跳过未授权包且不启动 runtime（警告 `runtime not started`）；`hook.appendPluginHooks` 与 `hook.appendPluginInspect` 跳过未授权包。
- 测试：新增 `internal/config/plugin_packages_auth_test.go`、`internal/extension/sidecar/authorization_test.go`、`internal/hook/authorization_test.go` 与 `pluginpkg/permission_test.go` 授权检查断言；`go test ./internal/pluginpkg ./internal/config ./internal/extension/sidecar ./internal/hook ./internal/installsource ./internal/plugincenter -count=1` 全部通过；记录见 `evidence/permission-tiers.md`。

## 桌面插件视图展示授权不匹配（2026-12-20）

- `desktop/plugin_packages_app.go` 的 `Plugins()` 在解析插件清单后检查 `pkg.AuthorizationSatisfiedBy(p)`；已记录授权不覆盖当前最高等级时，把 `installed authorization "<recorded>" does not cover current permission tier "<tier>"; reinstall to approve` 追加到既有 `PluginView.Warnings`（不改桌面契约字段/摘要），`PluginDoctor()` 保留该警告。React `CapabilitiesPanel` 已按 `plugin.warnings` 展示警告数量与详情；`PluginMarket` 的官方安装计划动作现展示 `permissionTier`（`official.permissionTier` en/zh），在批准 planId 前可见所需权限等级。
- 测试：新增 `desktop/plugin_packages_auth_test.go`（`TestDesktopPluginViewsSurfaceAuthorizationMismatch`）覆盖 basic 授权加载 full_trust 包时 Plugins/PluginDoctor 均带警告、批准 full_trust 后警告消失；`go test ./desktop -run TestDesktopPluginViewsSurfaceAuthorizationMismatch -count=1` 通过（0.914s）。

## 官方模块计划暴露权限等级与重新批准提示（2026-12-20）

- `plugincenter.PlanAction` 新增公开 JSON 字段 `permissionTier`，官方模块计划逐动作显示解析后的最高权限等级；CLI `plugin official plan` 输出直接可见。
- 计划对比已安装记录的 `authorizedTier`：旧授权不覆盖新清单等级时，`Plan.Warnings` 追加 `<id>: installed authorization "<old>" does not cover permission tier "<new>"; approving this plan re-authorizes the plugin`；用户以 `--yes --plan-id` 批准计划后才在 `pluginStateForPlan` 写入新等级。
- 测试：新增 `internal/plugincenter/plan_authorization_test.go`（full_trust 安装被手工降记为 basic 后，v2 升级计划出现 re-authorizes 警告且批准后记录恢复 full_trust，v3 计划不再警告）；`go test ./internal/plugincenter -count=1`、`go test ./internal/cli -run Plugin -count=1`、`go test ./desktop -run 'TestDesktopPluginViewsSurfaceAuthorizationMismatch|TestCapabilitiesIncludesInstalledPlugins' -count=1` 通过。

## 直接安装计划提示权限升级重新批准（2026-12-20）

- `installsource.pluginPackageAction` 读取已安装插件状态：当已记录授权等级不覆盖新包最高等级时，计划动作保持 high 风险并追加 `installed authorization "<old>" does not cover permission tier "<new>"; applying this plan re-authorizes the plugin`，与 plugincenter 升级计划提示一致。
- 测试：新增 `internal/installsource/plugin_authorization_test.go`（安装 runtime 插件后把记录降为 basic，再计划时出现重新批准原因且仍为 full_trust）；`go test ./internal/installsource -count=1` 与 `go test ./internal/cli -run Plugin -count=1` 通过。

## 真实 Boot 授权门禁集成测试（2026-12-20）

- 新增 `internal/boot/plugin_authorization_test.go`：
  - `TestBootHonorsPluginAuthorizationForRuntimePackages`：已安装 fake runtime 插件记录 `authorizedTier=basic` 时真实 `BuildRuntime` 不启动 sidecar（`Extensions.Client` 为空），改写为 `full_trust` 后同一实例重新构建启动 sidecar。
  - `TestBootSkipsCapabilitiesFromUnauthorizedPlugin`：同时贡献技能与本地 MCP 的插件在 basic 授权下不合并 `cfg.Plugins`、不加载技能；批准 full_trust 后 MCP 条目与技能均出现。
- 验证：`go test ./internal/boot -run 'TestBootHonorsPluginAuthorizationForRuntimePackages|TestBootSkipsCapabilitiesFromUnauthorizedPlugin' -count=1` 通过（0.780s）。

## 启用路径同样要求授权覆盖（2026-12-20）

- `pluginpkg.SetEnabled(..., true)` 解析已安装清单；若当前记录授权不覆盖清单最高等级，返回 `requires reinstall to approve permission tier ...` 且状态保持禁用；禁用始终允许。`plugincenter.Center.SetEnabled` 启用官方模块前校验锁定描述符与已安装状态记录，授权不足时拒绝并保持中心锁与插件状态不变。
- 测试：`internal/pluginpkg/enable_authorization_test.go` 与 `internal/plugincenter/enable_authorization_test.go` 的 `TestSetEnabledRequiresAuthorizationCoverage`；`go test ./internal/pluginpkg ./internal/plugincenter ./internal/config ./internal/extension/sidecar ./internal/hook ./internal/installsource -count=1` 全部通过。

## 设置页子代理试运行遵守应用级工具策略（2026-12-20）

- `desktop/subagents_app.go` 的 `TrySubagentProfile` 直接宿主入口不再无条件注册全部内置工具：按 `cfg.Tools.Enabled`（实例 `HasBuiltinTools` 时按 `BuiltinTools`，显式空集不注册工具）过滤；coding 模块禁用时移除 `code_index`/`delete_symbol`；活动控制器存在 `HasToolCeiling` 时以 `ToolCeilingAdmission` 约束注册表准入，后续 profile 工具白名单无法绕过应用上限。会话级预设继续保持独立预览语义。
- 新增 `desktop/subagents_try_policy_test.go` 四个测试覆盖工具白名单、coding 模块、`RuntimeLimits` 显式空集与真实 `TrySubagentProfile` 路径（含 mock provider 实际收到的工具列表）；`go test ./desktop -run 'TestTrySubagent|TestSubagent|TestHostContractGeneratedFilesAreCurrent' -count=1` 通过。记录见 `evidence/try-subagent-policy.md`。

## 运行中插件授权降级后重载不沿用旧 sidecar（2026-12-20）

- 新增 `TestBootRebuildRevokesUnauthorizedRuntimePackage`（`internal/boot/plugin_authorization_test.go`）：full_trust 插件 sidecar 启动并运行后，将 `authorizedTier` 降为 basic 再调用真实 `boot.Rebuild`；断言新构建既不采用也不启动该 sidecar，旧控制器关闭后旧进程退出。验证命令 `go test ./internal/boot -run 'TestBootHonorsPluginAuthorizationForRuntimePackages|TestBootSkipsCapabilitiesFromUnauthorizedPlugin|TestBootRebuildRevokesUnauthorizedRuntimePackage' -count=1` 通过。记录见 `evidence/rebuild-revocation.md`。

## 旧版未记录授权插件保持可启用且不告警（2026-12-20）

- `pluginpkg.SetEnabled` 改为通过 `InstalledPackage.AuthorizationSatisfied()` 校验：未记录 `authorizedTier` 的 legacy 插件保持可加载、可启用（与加载门禁一致），已记录等级不覆盖当前清单最高等级时仍拒绝启用并保持原状态。
- 桌面 `Plugins()` 只在 `AuthorizedPermissionTier()` 非空且不覆盖当前清单等级时追加授权不匹配警告，legacy 空记录不再误报。
- 测试：`internal/pluginpkg/enable_authorization_test.go` 补充 legacy 空授权启用成功且状态写入 enabled；`desktop/plugin_packages_auth_test.go` 补充 legacy 空授权 `Plugins()` 无警告；`go test ./internal/pluginpkg ./desktop -run 'TestSetEnabledRequiresAuthorizationCoverage|TestDesktopPluginViewsSurfaceAuthorizationMismatch|TestLocalWebRealBindingsEventsAndReload' -count=1` 通过。记录见 `evidence/permission-tiers.md`。

## 插件主题发现接入授权门禁（2026-12-20）

- `desktop/theme_plugin.go` 的 `discoverPluginThemes` 对每个启用插件检查 `InstalledPackage.AuthorizationSatisfied()`；已记录授权不覆盖当前清单最高等级时跳过该插件全部主题并追加 `themes not loaded` 警告，legacy 空授权保持兼容。
- 新增 `desktop/theme_plugin_test.go` `TestPluginThemeDiscoverySkipsUnauthorizedPlugin`：主题插件清单加入本地 MCP 使最高等级升为 full_trust、记录授权 basic，断言主题列表为空且警告包含授权不匹配与 full_trust；`go test ./desktop -run 'TestPluginTheme|TestParsePluginThemeID' -count=1` 通过。记录见 `evidence/permission-tiers.md`。

## 能力诊断标记未授权插件包（2026-12-20）

- `internal/capdiag/collect.go` 的 `collectPlugins` 对每个插件包检查 `InstalledPackage.AuthorizationSatisfied()`；已记录授权不覆盖当前清单最高等级时 `PluginPackageInfo.Status` 标记为 `unauthorized`、追加授权不匹配警告并生成 `plugin.authorization_mismatch` 诊断问题（启用状态仍按 `disabled` 优先标记），legacy 空授权保持兼容。
- 新增 `internal/capdiag/plugin_authorization_test.go` `TestCollectPluginAuthorizationMismatch`；`go test ./internal/capdiag -run 'TestCollectPluginAuthorizationMismatch|TestCollectStaticNoNetworkSideEffects' -count=1` 通过（0.669s）。记录见 `evidence/permission-tiers.md`。

## CLI 插件列表标注需重新批准（2026-12-20）

- `pluginpkg.InstalledListText` 在解析插件能力的同时检查 `AuthorizationSatisfied()`；启用但授权不覆盖当前等级的插件状态显示为 `enabled; reinstall required`，批准覆盖后恢复 `enabled`。
- 测试：`TestInstalledListTextFlagsReinstallRequired`；`go test ./internal/pluginpkg -count=1` 通过。记录见 `evidence/permission-tiers.md`。

## 尚未完成（WP-05 验收前）

1. 更多组合矩阵：模块启用/卸载状态、插件授权、会话权限与预设/应用上限的交叉组合继续补测（应用级禁止完全信任进程选项已落地，见上）；当前已覆盖预设∩应用上限∩模块移除注册与 provider 边界三层交集、MCP 服务端准入与工具上限取交、MCP App 直接宿主调用门禁、缺失预设回落、工具代理/子代理派生注册表与重载保留，其余直接宿主入口与子代理边界仍继续审计。
2. 更多直接宿主调用与后台动态发现的边界审计；关闭命令权限时的内置命令、`!` 命令与桌面交互终端已有门禁测试，真实 Boot 的 coding 关闭 + ToolCeiling + `[permissions] deny bash` 组合已补测（见上），仍需继续补全插件授权/会话权限等跨模块组合。
3. Windows/Linux 上的运行验证；当前门禁与隔离测试在 macOS arm64 通过。
