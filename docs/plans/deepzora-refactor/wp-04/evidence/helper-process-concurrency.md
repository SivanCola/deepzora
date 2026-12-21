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

## MCP stdio 宿主双实例并发隔离（补充）

- 新增 `internal/plugin/helper_concurrency_test.go` 的 `TestConcurrentStdioHostsIsolateProcessesAndExitCleanly`：两个独立 `plugin.Host` 并发调用 `StartAll` 启动真实 MCP stdio 辅助子进程（同一测试二进制 `TestHelperProcess`），各自注入独立 `StateDir`、`GO_WANT_HELPER_LABEL=alpha|beta-instance-env`、PID/启动/调用计数文件与 prompts 能力。
- 断言：两个子进程 PID 不同且启动后存活；每个 Host 仅暴露自身 `mcp__alpha__*`/`mcp__beta__*` 工具；每实例 6 个并发 `echo` 调用分别由对应进程应答（返回文本带本实例 label），计数文件各为 1 次启动/6 次调用，无跨实例串用；`StartPhaseB` 的 `MCPSurfaceReady` 事件与 prompts 列表仅出现在所属 Host；并发 `Host.Close()` 在 10 秒内返回且两个子进程均被回收（`helperProcessAlive` 在 unix 用 `syscall.Kill(pid,0)`/ESRCH，Windows 用 `PROCESS_QUERY_LIMITED_INFORMATION` 退出码检查）。
- 辅助改动：`TestHelperProcess` 新增可选 `GO_WANT_HELPER_PID_FILE`（写入自身 PID）与 `GO_WANT_HELPER_LABEL`（前缀 `tools/call` 返回文本），`incrementHelperCounter` 加进程内互斥避免并发调用丢失计数；未设置这些变量的既有测试行为不变。
- 验证命令：`go test ./internal/plugin -run TestConcurrentStdioHostsIsolateProcessesAndExitCleanly -count=3` 通过、`go test ./internal/plugin -count=1` 通过（16.492s）、`GOOS=windows GOARCH=amd64 go test -c ./internal/plugin` 交叉编译通过。Windows/Linux 实际运行未验证。

## 浏览器 CDP 辅助进程双实例并发隔离（补充）

- 新增 `internal/browser/cdp/concurrent_live_test.go` 的 `TestConcurrentExecutorsIsolateBrowsersAndExit`（`//go:build !windows`，未设置 `DEEPZORA_LIVE_CHROME=1` 或无 Chrome 二进制时跳过）：两个 `cdp.Executor` 并发调用 `New(Options{Headless:true, ArtifactDir:...})` 启动真实 headless Chrome，各自注入独立 artifact 目录并自动创建临时 profile 目录。
- 断言：两个浏览器 PID 不同且启动后存活、临时 profile 目录不同且存在；浏览器 A 访问 `/set` 写入同源 `localStorage` 标记并读到 `marker:A`，浏览器 B 访问同源 `/get` 只读到空标记、不泄露 A 的数据，A 再次访问 `/get` 仍保留自身标记；`Tabs()` 各自为 2 与 1 个标签页，互不可见；并发调用 `Shutdown()` 在 15 秒内返回，两个浏览器进程均在 5 秒内退出（`syscall.Kill(pid,0)`/ESRCH 检查），两个 owned profile 目录均被删除。
- 验证命令：`DEEPZORA_LIVE_CHROME=1 go test ./internal/browser/cdp -run '^TestConcurrentExecutorsIsolateBrowsersAndExit$' -v -count=1 -timeout=2m` 通过（1.46s）；`DEEPZORA_LIVE_CHROME=1 go test ./internal/browser/cdp -count=1 -timeout=3m` 全包通过（2.436s）；`GOOS=windows GOARCH=amd64 go test -c ./internal/browser/cdp` 交叉编译通过。Windows/Linux 实际运行未验证。

## 桌面终端 PTY 双实例并发隔离（补充）

- 新增 `desktop/terminal_process_unix_test.go` 的 `TestConcurrentTerminalProcessesIsolateEnvAndExitCleanly`（`!windows` 构建标签）：两个真实 `sh` PTY 进程并发通过 `startTerminalProcess` 启动，各自注入独立 `HOME` 与 `DEEPZORA_TEST_INSTANCE=A|B`，宿主环境设置 `DEEPZORA_TEST_INSTANCE=HOST_SENTINEL_SHOULD_NOT_LEAK`。
- 断言：两个 shell PID 不同且等于 `cmd.Process.Pid`，环境输出分别只包含本实例 HOME/标记、不包含宿主哨兵与兄弟实例标记；每个 shell 启动的 `sleep 60 &` 子进程 PID 独立；并发 `Close()` 后 10 秒内两个 shell 及其进程组子进程均被回收（`syscall.Kill(pid, 0)` ESRCH 轮询），无残留进程；随后 `Wait()` 正常结束。
- 验证命令：`go test ./desktop -run 'TestConcurrentTerminalProcessesIsolateEnvAndExitCleanly|TestUnixTerminalProcessPTYSmoke' -count=1 -v -timeout=120s` 通过（0.992s）。Windows 由 `terminal_process_windows` 单独实现，未在本平台实测。

## 通知发送辅助进程双实例并发隔离（补充）

- 新增 `internal/notify/sender_concurrency_unix_test.go` 的 `TestConcurrentPlatformSendersIsolateEnvAndReapChildren`（`darwin || linux` 构建标签）：在临时 PATH 放置假 `osascript`（darwin）或 `notify-send`（linux）脚本，两个 `NewPlatformSenderWithEnv` 并发送通知，各自注入独立 `NOTIFY_TEST_OUT` 与 `NOTIFY_TEST_MARKER=INSTANCE_ALPHA|BETA`，宿主环境设置 `NOTIFY_HOST_SENTINEL` 与 `NOTIFY_SIBLING_SENTINEL`。
- 断言：两个通知子进程并发完成并各自写独立输出；输出仅含本实例 marker、不含兄弟 marker/输出路径与宿主/兄弟哨兵；等待每个子进程 `syscall.Kill(pid,0)` 返回 ESRCH（已由 `cmd.Wait` 回收），无残留进程；进程环境哨兵未变。
- 验证命令：`go test ./internal/notify -run 'TestConcurrentPlatformSendersIsolateEnvAndReapChildren' -count=3 -v -timeout=120s` 通过（0.805s）；`go test ./internal/notify -count=1` 通过。Windows 平台无操作 sender，未在本平台实测。

## CLI MCP 授权/URL 诱骗外部打开器校验与回收（补充）

- 新增 `internal/cli/open_url.go`：`validatedExternalHTTPURL` 仅接受无 userinfo 的 http(s) URL；`startMCPOpenTarget`/`startMCPOpenCommand` 启动平台打开器后由后台 goroutine `Wait` 回收，避免交互式会话累积僵尸进程。
- `internal/cli/mcp_oauth.go` 的 `openMCPAuthorizationURL` 先用该白名单校验授权 URL，再经可注入 `mcpAuthBrowserOpen` 启动；`internal/cli/elicit.go` 的 `openElicitURL` 同样校验后再打开。
- 测试：`internal/cli/open_url_test.go`（合法/危险 URL）、`internal/cli/open_url_unix_test.go` 的 `TestStartMCPOpenCommandReapsExitedChild`（真实 `sh -c exit 0` 子进程退出后 `syscall.Kill(pid,0)` 返回 ESRCH）、`internal/cli/mcp_oauth_test.go` 的 `TestOpenMCPAuthorizationURLValidatesAndStarts`（拒绝 `javascript:`/`file:`/userinfo/无主机 URL，启动器失败原样返回）。
- 验证命令：`go test ./internal/cli -count=1 -timeout=240s` 通过（84.689s）；Windows 未实测（`open_url_unix_test.go` 仅非 Windows）。

## npm 插件启动器解析子进程双实例并发隔离（补充，2026-12-21）

- 新增 `internal/plugin/launcher_env_concurrency_test.go` 的 `TestConcurrentLauncherResolutionsUseInstanceBaseEnvAndReap`（`!windows`）：两个 `Spec` 以 `npx` 启动器并发调用 `resolveNPMPackage`，各自 `BaseEnv` 仅含本实例 `PATH`/`HOME`/`SHELL` 与 `INSTANCE_MARKER`；临时 PATH 中假 `npm` 写 PID 后等待彼此启动屏障，再 `env | sort` 写环境文件并输出 JSON。
- 断言：两个真实子进程 PID 不同且均在彼此启动屏障处重叠存在；解析版本均为 `fixture-pkg@1.2.3` 但 integrity digest 不同；每个环境文件包含自己的标记与 HOME，不含宿主 `DEEPZORA_LAUNCHER_HOST_SENTINEL` 或兄弟实例标记；解析返回后 `helperProcessAlive(pid)` 均为 false（已回收）。
- 验证命令：`go test ./internal/plugin -run TestConcurrentLauncherResolutionsUseInstanceBaseEnvAndReap -count=1 -v` 通过（0.35s）。Windows/Linux 实际运行未验证。

## git 插件启动器解析子进程双实例并发隔离（补充，2026-12-21）

- 同一测试文件新增 `TestConcurrentGitLauncherResolutionsUseInstanceBaseEnvAndReap`：两个 `Spec` 并发调用 `resolveGitLocator`（`git+https://example.invalid/repo.git@main`），各自 `BaseEnv` 注入独立 PATH/HOME/`INSTANCE_MARKER`/40 位 `INSTANCE_COMMIT` 与失败的假 `SHELL`（阻止 login-shell PATH 合并覆盖隔离 PATH）；临时 PATH 假 `git` 等待彼此启动屏障后 `env | sort` 写环境文件并输出本实例 commit。
- 断言：两个假 git 子进程 PID 不同且重叠；解析 commit 分别为 `111…` 与 `222…` 且 digest 不同；环境文件只含本实例标记/HOME，不含宿主哨兵或兄弟实例值；解析返回后 `helperProcessAlive(pid)` 均为 false。
- 验证命令：`go test ./internal/plugin -run 'TestConcurrent(LauncherResolutionsUseInstanceBaseEnvAndReap|GitLauncherResolutionsUseInstanceBaseEnvAndReap)' -count=1 -v` 通过（0.836s）；`go test ./internal/plugin -count=1` 通过（16.569s）。Windows/Linux 实际运行未验证。

