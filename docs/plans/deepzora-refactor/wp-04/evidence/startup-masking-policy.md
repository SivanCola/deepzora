# WP-04 CLI/sidecar/plugin 启动失败与会话历史查询策略化验证（2026-12-20）

平台：macOS arm64，Go 1.26.5。

## 改动

- `internal/cli/review.go`：移除读取配置前的全局 `botcredentials.Install`、`secrets.Masker()` 预热与 `secrets.RegisterCredentialEnvKeys`；使用用户级配置构造实例 `secrets.Policy`（含 `CredentialPath` 与实际用户 home），经 `botcredentials.InstallWithPolicy` 与 `MaskerFor(policy)` 绑定，`secrets.WithPolicy` 贯穿 provider/hook/子代理上下文，工具经 `RuntimeForbidReadRootsWithPolicy` 与 `builtin.BindSecretPolicy` 绑定实例策略。
- `internal/extension/sidecar/process.go` + `client.go`：`startupFailure` 保存实例 `Policy`，`Error()` 使用 `secrets.RedactErrorFor`，stderr 尾部使用 `MaskerFor(policy)`；所有启动阶段创建点与 handshake 传入实例策略。
- `internal/plugin/startup.go` + `plugin.go` + `lazy.go`：`startupFailure` 保存 `Spec.SecretPolicy`，cause/stderr 按实例策略脱敏；全部启动失败创建点传入策略。
- `internal/session/query.go`：`Query.History` 使用 `provider.MaskMessagesWithPolicy(..., secrets.PolicyFromContext(ctx))`。

## 测试命令与结果

- `go test ./internal/extension/sidecar -count=1` → ok 8.389s（新增 `TestStartupFailureUsesInstancePolicyForCauseAndStderr`）
- `go test ./internal/plugin -count=1` → ok 19.366s（新增 `TestStartupFailureUsesSpecSecretPolicy`）
- `go test ./internal/cli -count=1` → ok 83.490s（含独立进程 `TestReviewCommandProtectsBotCredentialsInIndependentProcess`）
- `go test ./internal/botcredentials ./internal/secrets -count=1` → ok 0.283s / 10.043s
- `go test ./internal/session ./internal/agent -count=1` → ok 134.633s / 24.616s（新增 `TestQueryHistoryUsesInstanceSecretPolicy`）

## 限定

- 进程级 `secrets.Masker()`/`registered` 快照与 held 值仍为无上下文 legacy 兼容包装与测试夹具保留。
- `RuntimeForbidReadRoots` 无策略入口仍用于直接 CLI 兼容包装，会注册宿主秘密路径。
- 桌面 `App` 策略按单机 home 环境构造并缓存，跨 home 同进程实例隔离未完成。
- Windows/Linux 运行与真实多进程（非测试内模拟）并发验收未完成。
