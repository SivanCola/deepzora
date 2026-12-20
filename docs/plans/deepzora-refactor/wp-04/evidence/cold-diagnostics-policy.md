# 冷会话诊断导出的实例密钥掩码

- 背景：WP-04 要求同进程两个引擎实例的密钥值不互相泄漏；`WriteColdSessionDiagnostics` 虽然接收可携带 `secrets.Policy` 的 context，并对遍历错误使用 `RedactErrorFor`，但导出附带 `extra` 字段时只调用了模式级 `secrets.Redact`，没有套用该实例的 `MaskerFor(policy)`。
- 变更：`internal/control/cold_session_diagnostics.go` 在写出 `extra` 前取 `mask := secrets.MaskerFor(secrets.PolicyFromContext(ctx))`，对每个序列化字段使用 `mask.String(secrets.Redact(...))` 后再校验 JSON。持久化 commits 由 `Query.StreamExportCommits` 按同一 context 策略掩码。
- 测试：新增 `internal/control/cold_session_diagnostics_policy_test.go` `TestWriteColdSessionDiagnosticsMasksOnlyInstanceSecrets`：在原始 commit 落盘后登记实例 A 与兄弟实例 B 的密钥源，使用仅保护实例 A 命名空间的 policy context 导出诊断；断言实例 A 密钥（extra 字段与 commit payload）不出现在输出、输出包含已掩码标记、兄弟实例 B 的值不被实例 A 策略掩码、输出仍是合法 JSON。
- 验证：`go test ./internal/control -run 'TestProviderFailureSurvivesCleanupAndColdExport|TestWriteColdSessionDiagnosticsMasksOnlyInstanceSecrets' -count=1 -v` 通过（2.368s）。
- 限定：仅覆盖 cold session diagnostics 的 extra 字段与导出 commits；其他只调用模式级 `secrets.Redact` 的诊断/日志路径（如 ACP 状态文本、capdiag 传输错误）仍待逐项评估是否可取得实例策略。
