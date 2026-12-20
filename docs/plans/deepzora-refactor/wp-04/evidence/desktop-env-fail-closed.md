# WP-04 桌面终端与剪贴板环境失败关闭（2026-12-20）

平台：macOS arm64。

## 实现

- `desktop/terminal.go`：`workspaceSecretsProcessEnv(root)` 返回 `(func() []string, error)`；配置加载失败或 `desktopSecretPolicy(cfg)` 为空时返回错误，`CreateTerminalForTab` 直接返回错误，不再回退 `secrets.ProcessEnv()`。
- `desktop/attachment_targets.go`（`SaveClipboardImageForTarget`）、`desktop/attachments_app.go`（`SaveClipboardImage`/`SaveClipboardImageForTab`）、`desktop/composer_target.go`（`SaveClipboardImageForComposerTarget`）在环境不可用时返回错误，不再把 nil 传给 `control.*WithEnv` 触发全局回退。
- 保留 `terminalManager.createWithEnv` 在测试/无策略调用时对 nil env 的 legacy 处理；生产桌面入口已全部走实例策略。

## 测试

- 新增 `desktop/terminal_env_test.go`：`TestWorkspaceSecretsProcessEnvFailsClosedOnInvalidConfig`（`DEEPZORA_HOME` 指向普通文件使配置加载失败，断言返回错误且无 env 函数）。
- 验证命令：
  - `go test ./desktop -run 'TestWorkspaceSecretsProcessEnvFailsClosedOnInvalidConfig|TestInteractiveTerminalEntryHonorsControllerAdmission|TestResolveTerminal|TestTerminalEnvironment' -count=1` 通过
  - `go test ./desktop -run 'Terminal|Clipboard|Attachment' -count=1` 通过

## 限定

- `desktopSecretPolicy(cfg)` 仍按桌面单机 home 环境构造并缓存；跨 home 同进程桌面实例隔离未验证。Windows/Linux 未运行。
