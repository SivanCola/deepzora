# 技能监听辅助进程双实例并发隔离与退出审计

## 场景

WP-04 剩余项要求对扩展 sidecar 之外的宿主辅助进程进行跨实例并发启动/关闭与残留进程验证。技能监听器在 helper 模式下会为每个 `skillwatch.Service` 启动一个真实子进程。

## 验证

- 新增 `internal/skill/skillwatch/helper_concurrency_test.go` 的 `TestConcurrentHelperServicesUseInstanceEnvAndExitCleanly`：
  - 两个 `skillwatch.Service` 以 `ForceHelper: true` 和真实 `defaultHelperCommandWithEnv` 启动；各自注入不同 `HOME` 与 `DEEPZORA_WATCH_INSTANCE=A|B`，宿主环境设置哨兵 `DEEPZORA_WATCH_HOST_ONLY=host-secret-marker`。
  - 断言两个服务分别注册成功（`PhysicalWatches == 1`），捕获两个不同 PID 的真实 helper 进程；每个 helper 的 `cmd.Env` 只含本实例标记、不含宿主哨兵和兄弟实例标记。
  - 在实例 A 的技能根写入 `SKILL.md`，等待 A 收到事件并断言 B 未收到该事件。
  - 并发调用两个服务的 `Close()`，断言均无错误且两个 helper 进程的 `ProcessState` 已设置（无残留进程）。
- 验证命令：`go test ./internal/skill/skillwatch -run 'TestConcurrentHelperServicesUseInstanceEnvAndExitCleanly|TestHelperProcessEnvUsesInjectedEnvironment|TestDefaultHelperCommandServesTheRealBinaryEntry' -count=1` 通过（0.605s）。

## 限定

- 覆盖技能监听 helper 子进程；LSP/浏览器/渠道辅助进程的跨实例并发运行验证仍待补。Windows/Linux 未运行验证。


## LSP 管理器双实例并发隔离（补充）

- 新增 `internal/lsp/helper_process_test.go` 的 `TestConcurrentManagersSpawnIsolatedLSPHelpersAndExit`：两个 `lsp.Manager` 以注入环境启动真实 LSP 测试辅助进程（`DEEPZORA_LSP_INSTANCE=A|B`、不同 `HOME`），宿主环境设置哨兵 `DEEPZORA_LSP_HOST_ONLY`；断言初始化握手成功、两个不同 PID、环境不含宿主哨兵与兄弟实例标记，并发 `Close` 后两个进程 `ProcessState` 均已设置。
- 新增 `internal/lsp/main_test.go` 的测试辅助进程入口（仅 `DEEPZORA_LSP_TEST_HELPER=1` 时进入最小 LSP JSON-RPC 服务，不改变普通测试 goleak 校验）。
- 验证命令：`go test ./internal/lsp -run 'TestConcurrentManagersSpawnIsolatedLSPHelpersAndExit|TestManagerUsesInjectedProcessEnv|TestManagerResolvesServerCommandThroughInjectedEnv' -count=1` 通过（0.474s）。
