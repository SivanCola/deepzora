# 桌面 MCP 变更入口的准入前置门禁

## 问题

除 OAuth 授权入口外，桌面侧三个会触发 MCP 连接、启动授权或激活状态写入的入口未在产生副作用前检查实例服务端准入：

- `ReconnectMCPServer`（及 OAuth 授权后的重连）在调用控制器前先执行 `config.RecordExplicitStart`，会为被会话预设或应用 `ToolCeiling` 排除的项目服务端写入持久激活记录。
- `UpdateMCPServer` 在存在启用该服务端的会话时会先进入项目 MCP 启动授权（`plugin.AuthorizeProjectSpecLaunch`）并断开旧连接，随后才由控制器 `ConnectMCPServer` 以准入拒绝，可能留下启动授权或额外代次变化。
- `SetMCPServerEnabled(name, true)` 在控制器拒绝前先写激活存储并提前 bump 扩展代次，随后才回滚。

## 修复

- `desktop/mcp_configuration.go` 新增 `ensureMCPServerAdmitted(ctrl, name)`，通过控制器可选接口 `MCPServerAdmitted(string) bool` 检查会话预设 ∩ 应用上限（不要求当前会话启用），与已有 `ConnectMCPServer`/`AddMCPServer`/`ImportMCPEntries` 的控制器门禁一致。
- `reconnectMCPServerForRuntime`：在确认服务端配置存在后、`RecordExplicitStart` 与断开/重连之前拒绝被排除的服务端；覆盖 `ReconnectMCPServer` 与 `AuthenticateMCPServer` 的授权后重连。
- `UpdateMCPServer`：当活动会话启用该服务端时，在构建启动 spec、`AuthorizeProjectSpecLaunch` 与断开旧连接之前拒绝被排除的服务端；全部会话停用时仍允许仅保存配置。
- `SetMCPServerEnabled`：仅在启用方向于写激活存储前拒绝被排除的服务端；禁用方向保持可用于清理。
- 不改变桌面命令签名或 `PluginView` 契约字段；旧控制器未实现 `MCPServerAdmitted` 时保持原行为。

## 测试

新增 `desktop/mcp_admission_gate_test.go`，使用真实项目配置、`control.New` 与 `agent.NewMCPCapabilityRuntime` 的 `SetServerAdmission(false)`：

- `TestReconnectMCPServerRejectsExcludedBeforeExplicitStart`：重连返回包含 `excluded by the active session preset or instance tool ceiling` 的错误，且 `mcp-activation.json` 未出现该项目服务端的显式启动记录。
- `TestSetMCPServerEnabledRejectsExcludedBeforeActivationWrite`：启用被排除服务端失败，无持久激活覆盖，扩展代次只发生 `lockMCPMutation` 的一次最终递增而不是两次。
- `TestUpdateMCPServerRejectsExcludedBeforeLaunchAuthorization`：更新被排除服务端失败，项目 `deepzora.toml` 字节不变，且未创建项目 MCP 启动授权状态文件。

验证命令：

- `go test ./desktop -run 'TestReconnectMCPServerRejectsExcludedBeforeExplicitStart|TestSetMCPServerEnabledRejectsExcludedBeforeActivationWrite|TestUpdateMCPServerRejectsExcludedBeforeLaunchAuthorization|TestAuthenticateMCPServer' -count=1 -timeout=120s -v` 通过。
- `go test ./desktop -run 'Test(ReconnectMCPServer|SetMCPServerEnabled|UpdateMCPServer|InstallMCPServer|AuthenticateMCPServer|MCPApp|RecordMCPFailure|CapabilityDiagnostics|ExtensionGeneration)' -count=1 -timeout=240s` 通过（4.347s）。

## 限定

- 仍允许通过 `SetMCPServerEnabled(false)` 禁用、通过 `RemoveMCPServer` 卸载或通过 `ClearMCPServerAuthentication` 清理认证，用于收敛权限而非放宽准入。
- Windows/Linux 运行与真实 OS 浏览器交互未在本机实测。
