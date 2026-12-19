# WP-04 会话构造全局凭据隔离与双实例语言/凭据/目录验证（2026-12-19，macOS arm64）

## 发现

新增双实例语言测试时，在未隔离全局 home 的环境下 `engine.Session` 创建后进程环境出现
`DEEPZORA_CONNECTION_<id>_KEY`。定位为 `internal/control/checkpointOptions` 在会话创建/绑定时调用
`config.LoadForRootReadOnly(c.workspaceRoot)`：该路径会读取用户全局 `config.toml` 与 `~/.deepzora/.env`
并通过 `loadCredentialStoreForRoot` 把凭据 `os.Setenv` 到宿主进程。

## 修复

- `control.Options` 新增 `CheckpointRetainTurns` 与 `CheckpointBlobQuotaBytes`；
  `newControllerWithImageRoutes` 从已解析的 `cfg.Checkpoints` 快照赋值。
- `Controller` 保存这两个字段，`checkpointOptions` 直接生成 `checkpoint.Option`，
  不再读取全局配置或凭据；零值维持内置保留默认。

## 回归测试

`TestEngineTwoInstancesUseDistinctLanguageCredentialsAndData`（`engine/two_instance_language_test.go`）：

- 预置临时全局 home：`config.toml` 的 provider 引用 `DEEPZORA_CONNECTION_WP04SENTINEL_KEY`，
  `.env` 写 `DEEPZORA_CONNECTION_WP04SENTINEL_KEY=sentinel-secret`。
- 两个引擎分别配置 `language = "en"`/`"zh"` 的显式配置文件、不同 `APIKey` 与不同 `DataDir`。
- 并发创建并运行会话（"hello english" / "hello chinese"）后关闭。
- 断言：provider 请求认证分别为 `Bearer key-EN` / `Bearer key-ZH`；最后用户轮分别包含
  `use English` / `Simplified Chinese` 且不互相包含；各引擎仅列出自己的会话；DataDir 存在；
  进程环境与测试开始前一致；哨兵全局凭据变量未出现在进程环境。

## 命令与结果

```sh
go test ./engine -count=1 -run TestEngineTwoInstancesUseDistinctLanguageCredentialsAndData -v
# ok github.com/SivanCola/deepzora/engine (0.76s)

go test ./engine -count=1
# ok github.com/SivanCola/deepzora/engine 9.446s

go build ./... && go test ./internal/control ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/control 212.883s
# ok github.com/SivanCola/deepzora/internal/boot 179.714s
```

## 限制

Windows/Linux 未运行；其他仍直接读取全局 `config`/`.env` 的宿主兼容入口（如旧 `LoadForRoot` 调用点）
继续按 WP-04 剩余项审计。
