# 子代理候选工具列表遵循配置与实例上限（2026-12-21）

## 问题

`desktop.App.AvailableSubagentTools` 设置页工具选择器只排除了 `agent.AlwaysHiddenSubagentTools()`，没有遵循：

- 当前工作区配置的 `[tools].enabled`；
- coding 模块关闭时移除的 `code_index` / `delete_symbol`；
- 活动控制器实例的 `RuntimeLimits`（`ToolCeiling`、显式 `BuiltinTools` 含空集）。

这会导致设置页向用户展示当前实例实际无法使用的工具。

## 修复

- `desktop/capability_views.go` 的 `AvailableSubagentTools` 读取活动标签的配置、模块选择与 `RuntimeLimits`（无活动标签的旧/测试路径保持默认配置与 legacy 模块选择），过滤内置工具候选：
  - `[tools].enabled` 或实例 `BuiltinTools` 白名单之外的工具；
  - 显式空 `BuiltinTools` 时返回空列表；
  - coding 模块关闭时的 `code_index` / `delete_symbol`；
  - 实例 `ToolCeilingAdmission` 拒绝的工具。
- 保留原有 always-hidden 排除与确定性排序。

## 测试

- 新增 `desktop/subagents_try_policy_test.go` `TestAvailableSubagentToolsHonorsConfigModuleAndCeiling`：配置仅启用 `read_file/code_index` 且关闭 coding 时只列 `read_file`；活动控制器上限仅允许 `read_file` 时只列该工具；显式空 `BuiltinTools` 返回空。
- 验证：`go test ./desktop -run 'TestAvailableSubagentTools|TestTrySubagent' -count=1 -timeout=180s -v` 通过。

## 限定

- 仅收窄设置页工具选择器候选；实际执行仍由 `TrySubagentProfile` 构建的只读注册表与准入谓词强制。Windows/Linux 未运行验证。
