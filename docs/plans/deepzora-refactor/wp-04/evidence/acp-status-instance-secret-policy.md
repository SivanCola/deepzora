# ACP 状态文本与错误响应的实例密钥策略（2026-12-21）

## 问题

`internal/acp/status_text.go` 对状态摘要、回合结果原因与 `session/prompt` JSON-RPC 错误仅调用 `secrets.Redact` / `secrets.RedactCredentials` 做模式级脱敏，未使用控制器所属实例的密钥策略。若运行错误或摘要中包含实例凭据/宿主密钥命名空间中的具体值，会以原文进入 ACP 状态快照、持久化状态或错误响应。

## 修复

- `control.Controller` 新增只读 `SecretPolicy() *secrets.Policy`，返回该实例启动时的密钥策略（nil 控制器返回 nil）。
- ACP 通过可选接口 `secretPolicyController` 读取策略，不改变现有 `acpController` 接口要求；旧测试控制器缺少该方法时保持原有模式级脱敏。
- `internal/acp/status_text.go` 新增策略变体：在模式级脱敏后通过 `secrets.MaskerFor(policy)` 叠加实例密钥值掩码；已包含 `[secret:LABEL]` 标记的文本在再次模式脱敏时保留标记结构，避免 `secret:` 键值规则破坏实例标记。
- `statusTelemetry` 保存会话策略：`newStatusTelemetryWithPolicy` / `restoreStatusTelemetryWithPolicy` / `setPolicy` 在创建、恢复与控制器替换时更新；状态完成、快照、持久化、恢复与风险评估全部使用策略变体。
- `promptStopReasonWithPolicy` 用当前控制器策略脱敏暂停原因与 `session/prompt` 错误；`statusSnapshot` 的目标文本也通过实例策略裁剪。

## 测试

- 新增 `internal/acp/status_policy_test.go` `TestACPStatusTextUsesInstanceSecretPolicy`：
  - 注册同进程 A/B 两个实例密钥源，策略仅包含 A；
  - 将 A/B 值放入回合错误、摘要、持久化恢复数据与错误响应；
  - 断言 A 被掩码为 `[secret:ACP_A]`、B 保持原值，且状态快照/持久化/恢复/prompt 错误均一致。
- 新增 `internal/control/secret_policy_accessor_test.go` `TestControllerSecretPolicyAccessor`。
- 验证：
  - `go test ./internal/acp ./internal/acpcommand -count=1 -timeout=180s` 通过（12.478s / 2.326s）；
  - `go test ./internal/control -run TestControllerSecretPolicyAccessor -count=1 -timeout=120s -v` 通过。

## 限定

- 策略来自控制器实例；ACP 测试桩/旧控制器未实现 `SecretPolicy()` 时仍只有模式级脱敏。未登记为宿主密钥源的值只能依赖模式级脱敏；Windows/Linux 未运行验证。

## 补充：Goal runtime 文本字段

- `acpGoalRuntime` 对 `GoalRuntimeView.LastReason`（裁剪 2048）与 `StopCause`（裁剪 512）使用同一实例策略裁剪；`statusSnapshot` 通过该辅助函数构造状态中的 Goal runtime。
- `TestACPStatusTextUsesInstanceSecretPolicy` 追加 Goal runtime 断言（计数保留、A 值遮蔽、B 值保留）；`go test ./internal/acp -count=1 -timeout=180s` 通过。
