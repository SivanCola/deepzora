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

## 授权等级加载门禁

- `InstalledPackage.AuthorizationSatisfied()`：legacy 未记录授权返回 true 保持旧安装可用；已有 `authorizedTier` 但 `AuthorizationCovers` 不覆盖当前清单最高等级时返回 false。
- 加载点失败关闭：
  - `internal/config/plugin_packages.go` `MergeInstalledPluginPackagesAt`：未授权包不合并技能/代理/MCP 服务，并追加警告 `installed authorization "<recorded>" does not cover current permission tier "<tier>"; reinstall to approve`；
  - `pluginPackageCommandRootsForHome`：未授权包不提供命令目录；
  - `internal/extension/sidecar/manager.go` `LoadRuntimePackages`：未授权包不进入 runtime 启动列表，警告追加 `runtime not started`（`boot/runtime.go`、`boot/runtime_plan.go`、`sidecar/plan.go` 均经由此入口）；
  - `internal/hook/hook.go` `appendPluginHooks` 与 `hook/inspect.go` `appendPluginInspect`：未授权插件 hooks 不加载、不计入 inspection。
- 测试：`internal/pluginpkg/permission_test.go`（legacy/basic/full_trust 判定）、`internal/config/plugin_packages_auth_test.go`（MCP 合并拒绝仅留警告，批准 full_trust 后合并）、`internal/extension/sidecar/authorization_test.go`（runtime 不启动/批准后启动）、`internal/hook/authorization_test.go`（basic 不加载 hook，升级记录 full_trust 后加载）。
- 验证：`go test ./internal/pluginpkg ./internal/config ./internal/extension/sidecar ./internal/hook ./internal/installsource ./internal/plugincenter -count=1` 通过。

## 桌面视图暴露授权不匹配

- `desktop/plugin_packages_app.go` `Plugins()`：解析成功后若 `!pkg.AuthorizationSatisfiedBy(p)`，向 `PluginView.Warnings` 追加与 CLI 相同的授权不匹配说明；不改动 `PluginView` 结构/桌面契约摘要。`PluginDoctor()` 基于 `Plugins()` 结果并保留该警告。
- 前端 `CapabilitiesPanel` 已按 `plugin.warnings` 展示警告计数与详情，因此 React 插件页可见该拒绝原因。
- 测试：`desktop/plugin_packages_auth_test.go` `TestDesktopPluginViewsSurfaceAuthorizationMismatch`；`go test ./desktop -run TestDesktopPluginViewsSurfaceAuthorizationMismatch -count=1` 通过。

## 官方模块计划的权限等级与重新批准提示

- `internal/plugincenter/plan.go`：`PlanAction.PermissionTier`（JSON `permissionTier`）来自预览解包后的 `pkg.PermissionTier()`；计划生成时若同名已安装记录的 `AuthorizedTier` 存在且不覆盖新等级，向 `Plan.Warnings` 追加重新批准说明。
- 批准应用后 `pluginStateForPlan` 才按实际包清单写入新的 `authorizedTier`。
- 测试：`internal/plugincenter/plan_authorization_test.go` `TestPlanExposesPermissionTierAndReapprovalWarning`；`go test ./internal/plugincenter -count=1` 通过。

## 直接安装计划的重新批准提示

- `internal/installsource/plugin_package.go` `pluginPackageAction`：按 `req.Name`/清单名查找已安装状态；已记录授权不覆盖新清单最高等级时 `RiskLevel=high` 并追加重新批准原因。应用计划安装后写入新 `authorizedTier` 仍是既有流程。
- 测试：`internal/installsource/plugin_authorization_test.go` `TestPluginPlanFlagsReauthorizationWhenTierRises`；`go test ./internal/installsource -count=1` 通过。

## 真实 Boot 集成

- `internal/boot/plugin_authorization_test.go`：`TestBootHonorsPluginAuthorizationForRuntimePackages` 验证 basic 授权不启动真实 fake runtime sidecar、full_trust 后启动；`TestBootSkipsCapabilitiesFromUnauthorizedPlugin` 验证 basic 授权不合并 MCP、不加载技能，full_trust 后均加载。验证命令 `go test ./internal/boot -run 'TestBootHonorsPluginAuthorizationForRuntimePackages|TestBootSkipsCapabilitiesFromUnauthorizedPlugin' -count=1` 通过。

## 启用时授权校验

- `pluginpkg.SetEnabled` 启用前解析清单，授权不足返回 `requires reinstall to approve permission tier ...`；禁用不受限。
- `plugincenter.Center.SetEnabled` 启用前校验描述符与落盘包，并检查已安装记录的 `authorizedTier` 覆盖当前等级；拒绝时锁与状态保持原样。
- 测试：`internal/pluginpkg/enable_authorization_test.go`、`internal/plugincenter/enable_authorization_test.go`；受影响包测试全部通过。

## React 官方插件中心计划展示权限等级

- `desktop/frontend/src/components/PluginMarket.tsx` 的 `OfficialAction` 读取 `permissionTier`，计划详情行展示 `Permission tier: <tier>`（en/zh locale 键 `official.permissionTier`）；官方 `official-plugin-center.test.tsx` 断言计划预览显示 `Permission tier: full_trust` 并通过 `tsc --noEmit -p tsconfig.test.json`。

## 限定

- 这是分类/展示所需的权限等级模型，不是逐用户/逐插件授权同意账本；桌面/React 插件中心尚未渲染该字段；Windows/Linux 未运行验证。

## 旧版未记录授权兼容修复

- `pluginpkg.SetEnabled` 使用 `InstalledPackage.AuthorizationSatisfied()`：legacy 空 `authorizedTier` 兼容启用，已记录但不覆盖当前等级继续失败关闭；桌面 `Plugins()` 仅对已记录且不覆盖的等级告警。
- 测试：`TestSetEnabledRequiresAuthorizationCoverage` 追加 legacy 启用段，`TestDesktopPluginViewsSurfaceAuthorizationMismatch` 追加 legacy 无警告断言；定向测试通过。

## 插件主题发现授权门禁

- `desktop/theme_plugin.go` `discoverPluginThemes` 跳过 `AuthorizationSatisfied()` 为 false 的插件并追加警告；新增 `TestPluginThemeDiscoverySkipsUnauthorizedPlugin`。
- 验证：`go test ./desktop -run 'TestPluginTheme|TestParsePluginThemeID' -count=1` 通过。

## 能力诊断授权状态

- `internal/capdiag/collect.go` `collectPlugins` 对授权不覆盖当前清单等级的插件包标记 `status=unauthorized` 并生成 `plugin.authorization_mismatch` 警告问题；类型注释与 `TestCollectPluginAuthorizationMismatch` 覆盖。
- 验证：`go test ./internal/capdiag -run 'TestCollectPluginAuthorizationMismatch|TestCollectStaticNoNetworkSideEffects' -count=1` 通过。

## CLI 插件列表授权提示

- `pluginpkg.InstalledListText` 对启用但授权不覆盖当前等级的插件显示 `enabled; reinstall required`；`TestInstalledListTextFlagsReinstallRequired` 覆盖。

## 非空未知授权等级失败关闭

- 问题：`InstalledPlugin.AuthorizedPermissionTier()` 对未知非空值返回空，`AuthorizationSatisfied()` 将空值视为 legacy 放行；桌面插件告警、安装计划风险、插件中心启用/计划检查也在 `AuthorizedPermissionTier() != ""` 条件下跳过未知值。
- 修复：新增 `InstalledPlugin.HasRecordedAuthorization()`（仅真正空字符串为 legacy）；`AuthorizationSatisfied()` 对任何非空记录都要求 `AuthorizationCovers` 覆盖。`describe.go`、desktop `Plugins()`、`installsource` 计划风险、`plugincenter` 启用与计划警告统一按原始 `AuthorizedTier` 判断并显示，未知值失败关闭。
- 测试：`TestInstalledPluginAuthorizationCoversTiers` 增加 unknown 断言；`TestDesktopPluginViewsSurfaceAuthorizationMismatch` 增加 `bogus` 告警断言；`TestSetEnabledRequiresAuthorizationCoverage`（plugincenter）增加未知等级拒绝断言。
- 验证：`go test ./internal/pluginpkg ./internal/plugincenter ./internal/installsource ./desktop -run 'TestPermissionTierClassifiesDeclarations|TestInstalledPluginAuthorizationCoversTiers|TestSetEnabledRequiresAuthorizationCoverage|TestDesktopPluginViewsSurfaceAuthorizationMismatch|TestPluginThemeDiscoverySkipsUnauthorizedPlugin|TestPluginRuntimeApplyRecordsAuthorizedTier|TestPluginPlan' -count=1 -timeout=180s -v` 通过。

## 启用损坏插件清单失败关闭

- 问题：`pluginpkg.SetEnabled` 在 `ParseDir` 失败时跳过授权检查并直接写入 `Enabled=true`，损坏或缺失清单的插件会被启用。
- 修复：启用路径先要求 `ParseDir` 成功，否则返回 `plugin ... cannot be enabled`；随后继续执行 `AuthorizationSatisfied()` 覆盖校验。禁用路径保持可用。
- 测试：新增 `TestSetEnabledRejectsUnreadablePluginManifest`；并发状态测试为合成插件创建最小 v2 清单夹具；`go test ./internal/pluginpkg ./internal/installsource ./internal/plugincenter -count=1` 与 `go test ./desktop -run 'TestDesktopPlugin|TestPluginTheme|TestPlugin' -count=1` 通过。
