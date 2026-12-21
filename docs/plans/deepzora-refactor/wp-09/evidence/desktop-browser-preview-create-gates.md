# 桌面 Browser 预览创建入口模块门禁（2026-12-21）

## 问题

`OpenFileBrowserPreviewForTab` 已有 Browser 模块门禁，但桌面还有两个会读取文件并铸造 loopback 预览 URL/令牌的直接宿主入口未检查模块：

- `CreateWorkspaceBrowserPreviewForTab`
- `CreatePresentedBrowserPreviewForTab`

Browser 模块未安装或 `[modules] browser = false` 时，它们仍可返回预览 URL。

## 修复

- `desktop/presented_files.go` 的上述两个创建入口首行调用 `requireBrowserModule()`，缺失/收窄时返回 `ErrDesktopModuleDisabled`，不读取文件、不创建预览源或扩展媒体令牌。
- `RevokeWorkspaceBrowserPreview` 等清理入口保持可用，便于收敛已有能力。

## 测试

- 扩展 `desktop/optional_module_gates_test.go` `TestDesktopBrowserModuleGatesHostExecutorsAndPreview`：未启用 Browser 模块时两个创建入口均返回 `ErrDesktopModuleDisabled`。
- 更新 `desktop/present_preview_test.go` 的 loopback 预览测试在安装官方 Browser 模块后运行。
- 验证：
  - `go test ./desktop -run 'TestWorkspaceBrowserPreviewUsesRevocableLoopbackOrigin|TestDesktopBrowserModuleGatesHostExecutorsAndPreview' -count=1 -timeout=120s -v` 通过；
  - `go test ./desktop -run 'Preview|Presented' -count=1 -timeout=180s` 通过（43.345s）。

## 限定

- 仅门禁新建预览能力；模块收窄前已签发的预览令牌清理仍由现有撤销路径负责。Windows/Linux 未运行验证。
