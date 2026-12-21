# 模块解析检查官方插件授权等级（2026-12-21）

- 问题：`modules.ResolveAt` 只读取官方插件记录 `Enabled`，不检查已记录的 `AuthorizedTier`；未知/无效授权等级仍可能让模块显示启用并启动后台服务。
- 修复：对已记录非空授权的官方模块，解析其插件清单并调用 `AuthorizationSatisfied()`；清单不可解析时至少要求 `AuthorizationCovers(PermissionBasic)`。不满足时模块 `Enabled=false`（保留 `Installed=true` 供诊断）。legacy 空授权保持兼容。
- 测试：新增 `TestResolveDisablesModuleWithInvalidRecordedAuthorization`（`bogus` 禁用、`basic` 启用）；`go test ./internal/modules ./internal/boot -run 'TestResolve|TestEffect.*Module' -count=1` 通过。
- 限定：官方模块当前均为 basic 级 guide 包；若未来模块插件声明更高权限等级，将按实际清单等级校验。Windows/Linux 未运行验证。
