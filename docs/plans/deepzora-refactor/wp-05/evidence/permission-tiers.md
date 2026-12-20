# WP-05 插件权限分级模型（2026-12-20）

平台：macOS arm64。

## 实现

- `internal/pluginpkg/permission.go` 新增 `PermissionTier`：
  - `basic`：仅技能、命令、提示词、主题、代理，无直接文件/网络/进程权限；
  - `restricted`：远程 HTTP/SSE MCP 服务器或仅 context-file 注入的 hooks（请求由引擎/宿主代理）；
  - `full_trust`：v2 runtime 进程、命令 hooks（`Command`/`ShellCommand`）或本地 stdio MCP 服务器。
  - `Manifest.PermissionTier()` / `Package.PermissionTier()` 返回声明中最高等级。
- `pluginpkg.InstalledShowText` 在 capabilities 行后输出 `permission tier: <tier>`，CLI `plugin show` 可直接展示。
- `installsource.action` 新增公开 JSON 字段 `permissionTier`（经 `publicActions` 白名单投影），插件安装计划动作携带该等级，供前端/调用方按最高等级走安装流程。
- `InstalledPlugin.AuthorizedTier` 记录用户批准安装/更新时的最高权限等级：`installsource` 直接安装与目录安装、`plugincenter` 官方模块安装都会解析实际包清单写入该等级（字段 `authorizedTier`，缺省省略）。`InstalledPlugin.AuthorizedPermissionTier()`/`AuthorizationCovers(tier)` 与 `Package.AuthorizationSatisfiedBy(installed)` 提供覆盖校验：空/未知等级不覆盖任何等级，basic 仅覆盖 basic，restricted 覆盖 basic+restricted，full_trust 覆盖全部；已安装包升级到更高等级时旧授权不满足新等级。`InstalledShowText` 输出 `authorization: <tier>` 或 `unrecorded (legacy)`，不满足当前等级时追加 `does not cover <tier>`。
- 安装计划按最高等级统一判定风险：`permissionTier` 为 basic 时保持 medium，为 restricted/full_trust 时强制 high，并追加 `permission tier: <tier>` 风险原因。
- 桌面 `PluginView` 暂不新增字段以避免改动当前桌面契约摘要（后续契约版本升级时再暴露）。

## 测试

- 新增 `internal/pluginpkg/permission_test.go`：覆盖空包/技能主题提示词→basic、远程 HTTP MCP 与 context-file hook→restricted、命令 hook/本地 stdio MCP/v2 runtime→full_trust、组合取最高等级。
- `internal/installsource/plugin_runtime_test.go` 断言 runtime 计划动作 `permissionTier=full_trust`、skills-only 计划 `permissionTier=basic`，并断言实际应用 runtime 插件后在 `plugin-packages.json` 记录 `authorizedTier=full_trust`；`internal/pluginpkg/permission_test.go` 覆盖 legacy/空/未知与三级授权覆盖关系。
- 验证：`go test ./internal/pluginpkg ./internal/installsource -count=1`（1.7s / 1.8s）、`go test ./internal/cli -run Plugin -count=1`（1.148s）、`go test ./desktop -run Contract -count=1` 通过；`go test ./engine -run TestEngineDisableFullTrustPluginsBlocksConfiguredLocalMCP -count=1` 验证真实 SDK 引擎启用选项后配置的本地 stdio MCP 未启动（1.054s）。

## 限定

- 这是分类/展示所需的权限等级模型，不是逐用户/逐插件授权同意账本；桌面/React 插件中心尚未渲染该字段；Windows/Linux 未运行验证。
