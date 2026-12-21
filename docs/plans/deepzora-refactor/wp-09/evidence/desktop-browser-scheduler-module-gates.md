# WP-09 桌面 Browser / Scheduler 直接宿主入口模块门禁

日期：2026-12-20（macOS arm64）

## 改动

- `desktop/modules.go`
  - 新增通用 `requireDesktopModule(id)`，Team 门禁复用它。
  - 新增 `requireBrowserModule()` 与 `requireSchedulerModule()`。
- Browser 模块门禁（未安装或配置 `[modules] browser = false` 时失败关闭）：
  - `browserExecutorForRuntime` 返回 nil，会话构建不再注入 `BrowserTools` provider，也不注册 `browser_*` 工具。
  - `hostBrowserExecutorForBinding` / `hostBrowserExecutorForTab` 返回 nil。
  - `tabBrowserExecutor.current` 返回 `browser.ErrNoGrant`；`UnavailableReason` 返回 `the browser module is not installed or enabled`。
  - `hostBrowserExecutor.Available` 返回 false；`ensureGrant` 直接返回 `browser.ErrNoGrant`，不向壳发送 `host/browser.grant` 或其他 RPC。
  - `openFileBrowserPreview` / `OpenFileBrowserPreviewForTab` 返回 `ErrDesktopModuleDisabled`，不创建预览绑定。
- Scheduler 模块门禁（心跳任务 API）：
  - `HeartbeatListTasks` / `HeartbeatReloadTasks` / `HeartbeatReloadConfig` 在模块禁用时返回空结果且不读取磁盘。
  - `HeartbeatSaveTasks` / `HeartbeatSaveConfig` 返回 `ErrDesktopModuleDisabled`，不创建或改写 `heartbeat-tasks.json`。
  - `HeartbeatTriggerNow` 继续在模块禁用时静默不执行。
- 测试夹具：
  - `desktop/test_module_helper_test.go` 泛化为 `enableDesktopModuleForTest(t, id)`，记录 `plugincenter:official/<id>` 安装；保留 Team 包装并新增 Browser / Scheduler 包装。
  - 浏览器执行器、运行时绑定、控制开关、文件预览测试夹具显式安装 Browser 模块。
- 新增 `desktop/optional_module_gates_test.go`：
  - `TestDesktopBrowserModuleGatesHostExecutorsAndPreview`：缺失与配置收窄时执行器/宿主执行器/文件预览均失败关闭；安装后恢复；不写预览绑定。
  - `TestDesktopHostBrowserExecutorFailsClosedWhenModuleDisabled`：已构造的宿主执行器在模块禁用后 `Available=false`、调用返回 `browser.ErrNoGrant` 且 0 次壳 RPC。
  - `TestDesktopSchedulerModuleGatesHeartbeatAPI`：缺失时读写全部失败关闭且不落盘；安装后保存/CAS 保存成功；配置收窄后再次失败关闭且不暴露任务。

## 验证

- `go test ./desktop -run 'TestDesktopBrowserModule|TestDesktopHostBrowserExecutor|TestDesktopSchedulerModule|TestBrowserControl|TestBrowserExecutor|TestTabBrowserExecutor|TestFileBrowserPreview|TestDesktopModule|TestStartModuleBackgroundServices' -count=1 -timeout=180s` 通过（1.714s）。
- `go test ./desktop -run 'TestHeartbeat|TestBrowser|TestFileBrowserPreview|TestPresentPreview|TestComposer|TestDesktopModule|TestDesktopTeam|TestTeam|TestBot' -count=1 -timeout=240s` 通过（34.252s）。
- `go test ./desktop -run 'TestTab|TestRuntime|TestSession|TestManual|TestSettings' -count=1 -timeout=240s` 通过（37.931s）。
- `go build ./...` 通过。
- 仅对明确修改的 Go 文件执行 `gofmt -w`，未整目录格式化。
