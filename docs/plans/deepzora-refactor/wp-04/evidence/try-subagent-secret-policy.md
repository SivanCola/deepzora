# 设置页子代理试运行的实例密钥策略

## 问题

`desktop.App.TrySubagentProfile` 直接用 `a.ctx` 派生运行上下文并调用 `boot.NewProviderWithProxy` 与 hook runner。该上下文未携带桌面实例 `secrets.Policy`，因此 provider 出站脱敏（OpenAI/Anthropic/Responses 适配器的 `MaskOutboundContext`）与 hook 子进程环境会回退到进程级 `secrets.Masker()`/`secrets.ProcessEnv()`，可能把兄弟实例登记的值一起遮罩或暴露全局凭据环境。

## 修复

- `desktop/subagents_app.go` 在读取 `config.LoadForRoot(root)` 后执行 `runCtx = secrets.WithPolicy(runCtx, desktopSecretPolicy(cfg))`，与 CLI `review`、桌面终端、sidecar 等入口一致，使该直接宿主入口的 provider、hook 与工具上下文都使用桌面实例策略（Team 槽、bot-channels 当前 home 与凭据路径）。

## 验证

- 新增 `desktop/subagents_try_secret_test.go` 的 `TestTrySubagentProfileBindsInstanceSecretPolicy`：
  - 通过 `secrets.RememberBotChannelValues` 分别登记当前桌面 home 的 bot-channels 值（`OWNTRY`）与兄弟实例目录的值（`SIBTRY`）。
  - 通过真实本地 `httptest` OpenAI 兼容 SSE 服务与 `deepzora.toml` provider 配置运行 `TrySubagentProfile`。
  - 断言模型请求体不含本实例明文且包含 `[secret:OWNTRY]`，同时保留兄弟实例原值（未被全局 Masker 误遮罩）。
- 验证命令：`go test ./desktop -run 'TestTrySubagent' -count=1` 通过（1.695s）。

## 限定

- 覆盖 provider 出站请求的实例策略传播；hook 子进程使用同一上下文的 `hookProcessEnv` 路径。Windows/Linux 运行未验证。
