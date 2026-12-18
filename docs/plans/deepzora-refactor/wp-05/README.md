# WP-05 统一权限与模块选择（启动记录）

状态：**已启动，未完成验收**。记录时间 2026-12-18。依赖 WP-04（进行中）。

## 已完成的首批改造：区分“沿用默认”与“明确不启用任何工具”

- `internal/boot/boot.go` 新增 `BuiltinToolSelection` 与 `Options.BuiltinTools`：
  - `Options.BuiltinTools == nil`：沿用 `cfg.Tools.Enabled` 旧语义（空清单 = 启用全部内置工具）。
  - 非 nil 且 `Enabled` 为空：显式不注册任何内置工具（MCP/插件/模块工具由各自装配路径另行控制）。
  - 非 nil 且 `Enabled` 非空：仅注册列出的内置工具。
- `internal/tool/builtin/workspace.go` 新增 `Workspace.ExplicitEmpty`；为 true 时空启用清单返回空集合，零值保持旧“空 = 全部”契约。`addBuiltins` 在工作区与非工作区两条分支均传递该语义，shell 注册仍以注册表中已有 `bash` 为前提。
- 测试：
  - `go test ./internal/tool/builtin -run TestWorkspaceExplicitEmptySelection -count=1` 通过（显式空集返回 0 个工具；显式指定名称返回 1 个；零值仍返回全部）。
  - `go test ./internal/boot -run 'TestAddBuiltins' -count=1` 通过（工作区根与空工作区根两种路径下，显式空集注册 0 个工具）。

## 尚未完成（WP-05 验收前）

1. 应用可用能力上限：安装/启用状态、插件授权、预设与会话权限只能继续收紧范围；应用上限/模块/预设/会话组合的多层取交逻辑尚未集中实现。
2. 用户拒绝写入后，扩展回调不得在引擎中把拒绝改成批准：需要审计 `internal/extension/dispatch` 的覆盖路径并加回归测试。
3. 在注册与执行两个时点检查权限一致性；覆盖旧会话恢复、预设丢失、子代理、工具代理、后台发现、重载与直接宿主调用。
4. 关闭编程模块后写摘要/运行获批命令，再关闭命令权限时内置命令与终端入口不可绕过——依赖 WP-09 模块化。
