# BrowserTeamAgentForTab 模块门禁（2026-12-21）

## 问题

`App.BrowserTeamAgentForTab` 会向宿主浏览器壳返回标签绑定的 Team agent 存储作用域，但此前只检查标签是否存在 Team 座位，没有检查 Browser/Team 模块是否安装且启用；盘点契约已将其归为 browser 模块入口。

## 修复

- `desktop/browser_executor.go` 的 `BrowserTeamAgentForTab` 首行检查 `requireBrowserModule` 与 `requireTeamModule`，任一不满足时返回空字符串，不暴露 Team 作用域身份。

## 测试

- 新增 `desktop/optional_module_gates_test.go` `TestBrowserTeamAgentForTabRequiresBrowserAndTeamModules`：仅安装 Team 或 Browser 时返回空；两者均启用时返回绑定 agent；写入 `[modules] browser=false` 后重新返回空。
- 更新 `TestDesktopTeamUsesCanonicalBackgroundRuntimeAndSettlesRealInbox` 在需要浏览器 Team 作用域的夹具中安装 Browser 模块。
- 验证：`go test ./desktop -run 'TestBrowserTeamAgentForTabRequiresBrowserAndTeamModules|TestDesktopTeamUsesCanonicalBackgroundRuntimeAndSettlesRealInbox|TestDesktopBrowserModuleGatesHostExecutorsAndPreview' -count=1 -timeout=180s -v` 通过。

## 限定

- 该入口只返回存储作用域标识；浏览器自动化执行器与预览入口仍有各自模块门禁。Windows/Linux 未运行验证。
