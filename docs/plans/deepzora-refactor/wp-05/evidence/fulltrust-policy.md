# WP-05 禁止完全信任插件进程的实例选项（2026-12-20）

平台：macOS arm64。

## 实现

- `internal/boot.Options.DisableFullTrustPlugins` 与 `engine.Options.DisableFullTrustPlugins`：独立应用可禁止本实例加载插件或配置声明的完全信任进程：
  - 已安装并启用的 v2 扩展 runtime sidecar：跳过 `preflightExtensionRuntimes`，不启动任何子进程；
  - 命令 hooks（用户/项目/插件 settings hooks）：`loadBootHooks` 直接返回空；
  - 本地 stdio MCP 服务器：在配置装配时将 stdio 类型 `PluginEntry` 从本实例 `cfg.Plugins` 副本中过滤（不修改调用方配置快照）；`install_source` 动态连接与控制器 `MCPConfigureSpec` 同样拒绝/清空本地命令。
- 保留：技能、命令、提示词、主题、远程 HTTP/SSE MCP 服务器，以及宿主显式提供的 `Options.ExtraPlugins` / `Options.MCPServers`。
- 未设置（默认 false）时保持原行为不变。

## 测试

- 新增 `internal/boot/fulltrust_policy_test.go`：
  - `TestDisableFullTrustPluginsBlocksLocalMCPAndKeepsRemote`：真实用户配置含远程 HTTP MCP 与本地 stdio MCP（命令会写 marker 文件）；启用选项后 `use_capability` 仍可调用远程 MCP 得到 `pong:remote-ok`，本地 MCP 不可用且 marker 文件未创建。
  - `TestDisableFullTrustPluginsSkipsInstalledRuntimeSidecars`：已安装 fake v2 runtime 插件时 `startExtensionPackages` 连接缝未被调用且 `BuildResult.Extensions == nil`。
  - `TestDisableFullTrustPluginsSkipsBootHooks`：`hook.Load` 能从用户 settings 读取 Stop hook，正常 build 加载该 hook，启用选项后 `loadBootHooks` 返回空。
- 验证命令：`go test ./internal/boot -run 'TestDisableFullTrustPlugins' -count=1`（2.140s）；`go test ./engine -count=1`（12.208s）；`go test ./internal/boot -run 'TestDisableFullTrustPlugins|TestEffectToolCeilingGatesMCPConnectionsAndCatalog|TestBootFirstBootPluginDefaultModelStreams' -count=1`（4.947s）全部通过。

## 限定

- 这是应用级（嵌入宿主/SDK）禁止完全信任进程的开关，不包含面向用户的逐插件授权/同意账本；控制面板/桌面尚未暴露该开关；显式 `ExtraPlugins`/`MCPServers` 视为宿主明确授权继续可用；Windows/Linux 未运行验证。
