# MCP App 外部链接入口控制器准入门禁（2026-12-21）

## 问题

`App.MCPOpenAppLinkForTab` 在验证实例属于标签和 URL 后直接调用系统浏览器，未重新检查该 MCP App 服务端在活动控制器中是否仍可用；已被会话预设或实例 `ToolCeiling` 排除/本会话停用的 App 仍可打开外部链接。

## 修复

- `desktop/mcp_apps_app.go` 的 `MCPOpenAppLinkForTab` 在 `host.LookupAppInstance` 与打开浏览器前，通过绑定控制器可选接口 `MCPServerAvailable(binding.server)` 复核服务端准入与启用状态；不可用时返回包含 `not available in this tab` 的错误。

## 测试

- 新增 `desktop/mcp_apps_test.go` `TestMCPOpenAppLinkHonorsControllerServerAdmission`：绑定真实 `control.Controller` 与 `SetServerAdmission(false)` 的 MCP 能力运行时，断言打开外部链接返回准入拒绝。
- 验证：`go test ./desktop -run 'TestMCPOpenApp|TestValidatedMCPAppLink|TestMCPApp' -count=1 -timeout=180s -v` 通过。

## 限定

- 已有绑定资源摘要/关闭入口保持用于清理；WebView 内工具调用仍由控制器 `MCPAppCallTool` 独立门禁。Windows/Linux 未运行验证。
