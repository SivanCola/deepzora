# 记忆自动写入低风险判定的实例密钥策略（2026-12-21）

## 问题

`memory.AssessRememberWrite` 仅通过 `secrets.Redact` 模式规则、邮箱与私钥头判断记忆内容是否敏感；控制器 `allowLowRiskRemember` 调用它时未传入实例 `secretPolicy`，导致包含当前实例宿主密钥命名空间具体值的项目记忆可能被无确认自动写入。

## 修复

- `internal/memory/remember_policy.go` 新增 `AssessRememberWriteWithPolicy(store, args, policy)`，在原有模式规则后叠加 `secrets.MaskerFor(policy).String(text)` 检测；仅当文本被本实例策略改写时判定敏感并拒绝自动放行。`AssessRememberWrite` 保留为 nil 策略旧包装。
- `internal/control/controller.go` 的 `allowLowRiskRemember` 改为传入 `c.secretPolicy`，使自动写入判定只认当前实例登记的密钥源，不误伤兄弟实例值。

## 测试

- 新增 `internal/memory/remember_policy_policy_test.go` `TestAssessRememberWriteWithPolicyRejectsInstanceSecrets`：本实例 A 值被拒绝为 sensitive，兄弟实例 B 值仍可自动放行。
- 新增 `internal/control/remember_policy_policy_test.go` `TestLowRiskRememberUsesControllerSecretPolicy`：控制器绑定策略 A 时拒绝包含 A 值的自动写入，允许仅包含 B 值的内容。
- 验证：
  - `go test ./internal/memory ./internal/control -run 'TestAssessRememberWrite' -count=1 -timeout=180s` 通过；
  - `go test ./internal/control -run TestLowRiskRememberUsesControllerSecretPolicy -count=1 -timeout=120s -v` 通过。

## 限定

- 仅阻止无人确认的低风险自动放行；用户明确确认的 remember 写入路径行为不变。未登记为宿主密钥源的值仍依赖模式规则。Windows/Linux 未运行验证。
