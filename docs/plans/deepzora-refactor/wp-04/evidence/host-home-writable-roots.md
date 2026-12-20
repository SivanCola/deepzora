# WP-04 Config 宿主可写目录快照隔离

日期：2026-12-20（macOS arm64）

## 改动

- `internal/config.Config` 新增未导出 `hostHome` / `hostHomeInjected` 字段。
- `SetExpansionLookup` 从注入查找函数解析宿主 home 并保存快照；`LoadForRoot`/`LoadForRootReadOnly` 未注入查找时在加载时读取一次进程宿主 home 并保存，不再在后续 `hostWritableDirs` 调用时读取进程环境；LKG 恢复保留相同快照。
- `LoadUserConfigReadOnly` 同样保存加载时宿主 home 快照；`LoadConfigFileSnapshot` 保持无环境读取语义（未注入时无宿主缓存根）。
- `Config.hostWritableDirs` 不再回退到 `sandbox.HostWritableDirs()`；未注入宿主 home 的 `Default()`/SDK 快照仅返回不含宿主 home 缓存的可写根，注入后仅使用该实例快照。
- 公共 `sandbox.HostWritableDirs()` 保留为兼容包装，但配置路径不再调用。

## 验证

- 新增 `internal/config/host_writable_roots_test.go`：
  - `TestDefaultConfigHostWritableRootsDoNotReadProcessHome`：默认配置不读取进程 HOME 缓存；显式注入后包含注入 home 缓存。
  - `TestLoadForRootReadOnlySnapshotsHostHome`：加载后修改进程 HOME 不影响已加载配置的可写根（仍为加载时 home A，不包含 home B）。
  - `TestLoadForRootReadOnlyAtUsesInjectedHomeOnly`：实例 home `.env` 注入的 HOME 生效，进程 HOME 不泄漏。
- `go test ./internal/config -count=1 -timeout=180s` 通过（14.262s）。
- `go test ./internal/boot -run 'TestBootHookProgramUsesInstanceWritableRoots|TestInstance' -count=1 -timeout=180s` 通过（0.973s）。
