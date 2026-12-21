# WP-04 实例窄重建 sidecar home 隔离

基线：`b13df403e`（工作树修复）。

## 问题

`tryRebuildSubgraph` 在 interceptor/UI/provider/MCP 窄重建时由 `stageSidecarSubgraph` 调用 `sidecar.StartPackagesWithPlan`，后者仍使用全局 `config.DeepzoraHomeDir()`，没有使用当前构建的 `opts.homeDir()`。嵌入实例在窄重建时可能从进程默认 home 查找插件，导致替换 sidecar 缺失或错误启动其他实例的插件。

## 修复与回归

- `stageSidecarSubgraph` 接收构建 home 参数，调用方传入 `opts.homeDir()`；不再读取全局配置 home。
- 新增 `TestInstanceRebuildSubgraphUsesInstanceHomeForSidecars`：
  - 初始化带 `config.InstancePaths` 的实例插件 sidecar，记录旧 PID 并确认可拦截。
  - 更新同一插件声明触发 `SubgraphInterceptorOnly` 窄重建；新 sidecar 从实例 home 启动、可响应 `session.start` 拦截、PID 变化。
  - 旧 sidecar 仅在旧控制器关闭后退出，进程 `DEEPZORA_HOME` 未被修改。
- 命令与结果：
  - 修复前：`go test ./internal/boot -run TestInstanceRebuildSubgraphUsesInstanceHomeForSidecars -count=1` 失败（`rebuild did not start replacement sidecar from instance home`）。
  - 修复后：同命令通过；定向 `TestInstanceRebuildSubgraphUsesInstanceHomeForSidecars|TestRebuild|TestExplicitReload|TestBootStartsExtensionSidecar|TestTwoInstancesCloseConcurrently` 通过（3.837s）。
  - 全量：`go test ./internal/boot -count=1 -timeout=15m` 通过（103.575s）。

## 辅助 provider 实例 home

- `AuxiliaryProviderRequest` 新增 `HomeDir`；为空时保留旧全局 home，非空时由 `AcquireAuxiliaryProvider` 传给 `sidecar.StartPackagesByName`，不再强制读取进程全局 home。
- 新增 `TestAcquireAuxiliaryProviderUsesRequestHomeDir`：在临时实例 home 安装 fake provider 插件，以 `HomeDir` 请求解析 `plugin/auxplugin/fake/x`，sidecar 启动且 provider 可解析；全局 home 未安装插件。
- 验证：`go test ./internal/boot -run 'TestAcquireAuxiliaryProvider' -count=1 -timeout=5m` 通过；全量 `go test ./internal/boot -count=1 -timeout=15m` 通过（103.812s）。
