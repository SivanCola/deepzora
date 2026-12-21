# 运行中插件授权降级后的重载边界

## 场景

插件以 `full_trust` 获批并启动 sidecar 后，已安装记录被降级为 `basic`（模拟原地升级清单提高权限等级或授权账本收窄后尚未重新批准）。下一次真实 `boot.Rebuild` 必须按当前磁盘授权重新装配，不能沿用旧 sidecar 进程。

## 验证

- 新增 `internal/boot/plugin_authorization_test.go` 的 `TestBootRebuildRevokesUnauthorizedRuntimePackage`：
  - 安装 fake runtime 插件并写入 `authorizedTier=full_trust`，真实 `BuildRuntime` 启动 sidecar（客户端非空）。
  - 将记录降级为 `authorizedTier=basic`，调用 `boot.Rebuild(context.Background(), oldRes.Controller, Options{})`。
  - 断言新 `BuildResult` 不采用也不启动该 sidecar（`Extensions.Client(name) == nil`）。
  - 关闭旧控制器后，等待旧 sidecar 进程退出（`testutil.WaitFor` 轮询 `oldClient.Exited`）。
- 验证命令：`go test ./internal/boot -run 'TestBootHonorsPluginAuthorizationForRuntimePackages|TestBootSkipsCapabilitiesFromUnauthorizedPlugin|TestBootRebuildRevokesUnauthorizedRuntimePackage' -count=1` 通过（0.972s）。

## 限定

- 仅验证运行时包（sidecar）授权降级与重载；MCP/技能加载门禁已在相邻 Boot 测试覆盖。Windows/Linux 运行未验证。
