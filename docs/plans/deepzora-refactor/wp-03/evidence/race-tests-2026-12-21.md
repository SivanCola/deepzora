# 近期改动包 race 测试（2026-12-21）

- 命令：`go test -race ./internal/pluginpkg ./internal/plugincenter ./internal/installsource ./internal/memory ./internal/capdiag ./internal/modules ./internal/acp -count=1 -timeout=300s`
- 结果：全部通过（exit 0）：
  - `internal/pluginpkg` 3.093s
  - `internal/plugincenter` 2.899s
  - `internal/installsource` 4.940s
  - `internal/memory` 4.522s
  - `internal/capdiag` 2.134s
  - `internal/modules` 1.631s
  - `internal/acp` 15.110s
- 覆盖范围：插件授权与状态并发、插件中心事务、安装来源、记忆自动写入策略、能力诊断密钥投影、模块解析与 ACP 状态/服务并发。
- 限定：仅本机 macOS arm64；未包含 `desktop` 全包 race 测试（耗时较长，后续可单独运行）。

## 桌面近期改动 race 补充

- 命令：`go test -race ./desktop -run 'Test(BrowserTeamAgent|MCPOpenApp|MCPApp|AvailableSubagent|TrySubagent|TeamMemoryReview|TeamPresetPending|BotRunning|BotReceive|DesktopPluginViews|PluginTheme|DesktopTeamModuleGates|DesktopBrowserModuleGates|DesktopBotsModuleGates|CapabilityDiagnostics)' -count=1 -timeout=300s`
- 结果：通过（exit 0，desktop 5.450s）。
