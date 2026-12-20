# 能力诊断报告的实例密钥策略投影（2026-12-21）

## 问题

`internal/capdiag.Collect` 对所有错误文本仅调用 `secrets.Redact` 等模式级脱敏，无法遮蔽实例密钥命名空间中登记的具体密钥值；桌面 `App.CapabilityDiagnostics` 直接调用该函数时，MCP 失败原因中若包含 bot-channels/team 密钥值，会原样进入诊断报告并发送到前端。

## 修复

- `internal/capdiag.Options` 新增 `SecretPolicy *secrets.Policy`：完成静态发现、运行时 Host 合并与问题汇总后，在 `Collect` 返回前调用 `secrets.MaskerFor(opts.SecretPolicy)` 与 `secrets.ProjectWithMask(report, mask)`，对报告全部文本/结构字段叠加实例密钥值投影（保留原有模式级脱敏与路径改写）。nil 保持旧行为。
- `desktop/capdiag_app.go` 的 `CapabilityDiagnostics` 始终传入 `a.secretMaskPolicy()`，使桌面诊断绑定当前实例的宿主密钥命名空间（bot-channels、team、成员密钥文件与实例凭据路径），不使用进程级全局掩码。

## 测试

- 新增 `internal/capdiag/secret_policy_test.go` `TestCollectMasksOnlyInstanceSecretValues`：
  - 注册同进程两个实例的密钥源 A/B；
  - 策略仅包含 A 的宿主路径；
  - 将 A/B 两个值写入运行时 MCP 失败错误；
  - 断言报告 JSON 不含 A 值、含 A 的实例标记 `[secret:INSTANCE_A]`，且兄弟实例 B 值未被误掩码。
- 新增 `desktop/capdiag_app_test.go` `TestCapabilityDiagnosticsMasksInstanceSecretValues`：通过桌面实例的 bot-channels 密钥源与活动 Host 失败记录验证 `App.CapabilityDiagnostics(true)` 的报告已遮蔽实例密钥值并带实例标记。
- 验证命令：
  - `go test ./internal/capdiag ./desktop -run 'TestCollectMasksOnlyInstanceSecretValues|TestCapabilityDiagnostics' -count=1 -timeout=120s -v` 通过；
  - `go test ./internal/capdiag -count=1 -timeout=120s` 通过。

## 限定

- 仍依赖实例策略登记/监听的宿主密钥源；未登记的值只能依靠模式级脱敏。Windows/Linux 运行未验证。
