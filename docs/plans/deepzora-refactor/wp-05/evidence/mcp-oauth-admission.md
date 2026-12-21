# 桌面 MCP OAuth 授权入口受服务端准入门禁约束

## 问题

`App.AuthenticateMCPServer` 在发现活动会话后直接读取有效 MCP 配置并发起 OAuth 发现与系统浏览器授权，未检查该服务端是否被当前会话预设或实例 `ToolCeiling` 排除。被排除的服务端仍可能触发网络 discovery、打开授权页面并写入 OAuth 状态，与 WP-05 “预设、应用上限与直接宿主入口只能收窄权限”的要求冲突。

## 修复

- `desktop/mcp_oauth.go`：在确认服务端存在后、检查 OAuth 可用性与执行 OAuth 发现/打开浏览器之前，断言活动控制器是否实现 `MCPServerAvailable(string) bool`；若服务端被当前会话预设或实例工具上限排除，立即返回包含 `excluded by the active session preset or instance tool ceiling` 的错误。
- 不改变桌面命令签名与 `PluginView` 契约字段；旧控制器未实现该可选方法时保持原有行为。

## 测试

- 新增 `desktop/mcp_oauth_test.go` 中 `TestAuthenticateMCPServerRejectsExcludedServerBeforeBrowser`：
  - 写入用户级 Streamable HTTP MCP 条目 `excluded`；
  - 使用 `agent.NewMCPCapabilityRuntime` 并通过 `SetServerAdmission` 排除该服务端；
  - 替换 `desktopAuthorizeHTTPMCP` 为记录调用次数的桩；
  - 断言 `AuthenticateMCPServer("excluded")` 返回准入拒绝错误，且 OAuth 发现/浏览器桩未被调用。
- 验证命令：
  - `go test ./desktop -run 'TestAuthenticateMCPServer' -count=1 -timeout=120s -v`（全部通过）。
- 既有 OAuth 回归（真实 OAuth 夹具、Web 模式浏览器打开器、失败快速返回、标签切换保持起始工作区、URL 校验路由）继续通过。

## 限定

- 该门禁只阻止被排除服务端的授权入口；已存在 OAuth 状态仍由 `ClearMCPServerAuthentication` 清理，清理入口不受服务端连接准入限制。
- 真实 OS 浏览器与解锁桌面交互仍未实测；本机验证基于单元测试桩与临时路径。
