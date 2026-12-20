# WP-06 进程内 Go SDK

状态：核心实现与 macOS 仓库外验收通过；Windows 外部宿主程序验证尚未执行。

## 交付

- 公开包 `github.com/SivanCola/deepzora/engine`：
  - `New(ctx, Options)` 创建隔离引擎；`Workspace` 与 `DataDir` 必填，配置、会话、缓存、记忆、归档与凭据来源均绑定到实例目录。
  - `Engine.NewSession` / `OpenSession` / `Sessions` / `Session` 覆盖创建、恢复、列举和查询打开会话。
  - `Session.Submit` 返回 `*Task`；`Task.Wait`、`Status`、`Result`、`Cancel` 提供一次结算与丢失响应后的状态查询；`Session.Task` / `CurrentTask` / `Status` 提供会话侧查询。
  - `Engine.Subscribe` / `Session.Subscribe` 订阅事件；事件携带 `InstanceID`、`SessionID`、`TaskID`、`TurnID`、单调 `Sequence`、工具/审批/提问/用量等载荷。
  - `Session.Approve` 答复工具或写入权限审批（单次/会话），`Session.Answer` 答复结构化提问，`Cancel` 幂等取消，`Close` 与 `Engine.Close` 幂等释放资源。
  - `Options` 支持公开的 Provider 配置、模型选择、权限模式与规则、`ToolCeiling`、`BuiltinTools`、`LookupEnv`、监听开关（默认关闭以避免 SDK 启动第二个可执行文件）。
- 依赖边界：`internal/boot` 与 `internal/control` 已解除对可选模块（团队、浏览器、机器人凭据）的直接依赖；浏览器工具通过 `internal/browserhost` 注入，团队运行时通过 `internal/teamctl` 在宿主入口注册，机器人凭据掩码逻辑移入 `internal/secrets`。
- 实例路径：新增 `internal/config.InstancePaths`；`boot/control` 的配置、会话、缓存、统计、记忆、归档、ManagedConfig、预设、写入授权持久化等路径支持实例覆盖，未启用实例路径时保持原有全局回退。
- 仓库外示例：`docs/plans/deepzora-refactor/wp-06/example/`（独立 `go.mod`，导入 `github.com/SivanCola/deepzora/engine`，不含 `replace`），含离线 `--self-test` 资料整理流程（读取文档 → 人工审批 → 写摘要一次）。
- 验收脚本：`scripts/verify-engine-sdk-external.py` 从当前 HEAD 构造临时 `file://` 模块代理，复制示例到仓库外临时目录，使用 `GOWORK=off`、空模块缓存、`GOSUMDB=off`、`GOFLAGS=-mod=mod`、`GOTOOLCHAIN=local` 执行 `go mod tidy`、`go list -deps` 和 `go run . --self-test`。

## 显式配置文件加载

- `engine.Options.ConfigPath`：读取宿主持有的单个 TOML 配置文件（`default_model`、`agent`、`permissions`、`tools`、`modules`、`providers` 等），不读取进程环境路径、用户全局配置或全局 `.env`。未指定 `ConfigPath` 且 `DataDir/config.toml` 存在时自动加载该实例配置。
- 新增 `config.LoadConfigFileSnapshot(path)`：仅从显式文件合并默认值并规范化；文件未声明 `default_model` 时不继承内置 `deepseek-flash` 默认值。
- Provider 语义：配置文件 provider 与 `Options.Providers` 按名称合并（显式项覆盖同名项）。凭据优先级：显式 `Provider.APIKey` → `Options.LookupEnv` → `DataDir/.env`（`config.LoadDotEnvFileValues` 只读解析，不改进程环境）→ 进程环境（仅当 `LookupEnv` 未提供时）。未解析到 key 时清空 `api_key_env`，绝不回退 `~/.deepzora/.env`。显式 `SystemPrompt`、权限规则、`DisabledModules` 继续覆盖/收窄文件配置；SDK 仍默认关闭环境探测以避免启动辅助进程。
- 验证：`TestLoadConfigFileSnapshotReadsOnlyExplicitFile`、`TestLoadDotEnvFileValuesDoesNotMutateProcessEnvironment`（config）与 `TestEngineLoadsExplicitConfigFileAndResolvesLookupEnv`、`TestEngineAutoLoadsDataDirConfigAndDotEnvWithoutEnvMutation`（engine：显式/自动配置、`.env` 凭据、`LookupEnv` 优先级、进程环境未变）通过；`go test ./engine -count=1` 全量通过。

## 验证结果（2026-12-18，macOS arm64）

- 本地：`go test ./engine -count=1 -v` 通过：
  - 资料助手读取 docs、事件身份/序号、审批允许后写入一次、审批拒绝不写文件；
  - 取消只结算一次、重复取消幂等、状态与结果可重复查询、取消后可继续提交；
  - 关闭后重开同一 DataDir 可列举并恢复会话与历史；
  - 双引擎不同 DataDir/工作区/凭据并行运行互不污染，关闭一个不影响另一个，进程环境变量不变；
  - `BuiltinTools`/`ToolCeiling` 显式空集不向 Provider 暴露工具。
- 依赖门禁：`go test ./engine -run TestPublicDependenciesExcludeHostAndOptionalModules` 通过；`python3 docs/plans/deepzora-refactor/wp-03/check_engine_deps.py ./engine ./internal/boot ./internal/control ./internal/eventwire ./internal/config` 为 `packages=477 violations=0`。
- 仓库外验收：`python3 scripts/verify-engine-sdk-external.py --evidence docs/plans/deepzora-refactor/wp-06/evidence/sdk-external` 通过（commit `720f93bd4`，模块 zip SHA-256 `ef010dde…`，`go mod tidy` / `go list -deps` / `go run . --self-test` 均 exit 0，`SELF-TEST PASS` 且自检输出包含 `external host tool executed once through use_capability` 与 `external MCP server executed through use_capability`；deps 中仅出现 `engine`、`internal/boot`、`internal/control`，无 CLI/桌面/Web/可选模块；验证脚本已修复跳过仓库内嵌套 `go.mod/go.sum`）。
- 证据目录：`evidence/sdk-external/`（命令日志、`deps.txt`、`go.mod` / `go.sum`、`evidence.json`）。

## 公开 MCP 扩展装配（2026-12-19）

- `engine.Options` 新增 `MCPServers []engine.MCPServer`：独立应用可在 `engine.New` 时声明 Streamable HTTP/SSE 或 stdio MCP 服务（`Name`、`Type`、`URL`、`Command`、`Args`、`Env`、`Headers`、`Dir`）。`normalizeMCPServers` 校验名称必填、重复名称、传输类型与必填字段；空 `Type` 在设置 URL 时推断为 `http`，否则为 `stdio`；参数与环境映射被复制，调用方后续修改不影响已创建实例。
- 每个 `Session` 构建时将 `MCPServers` 映射到 `boot.Options.ExtraPlugins` 的 host-session 路径（与桌面宿主及 ACP `session/new` 相同，显式授权并绑定工作区），因此扩展工具只通过稳定的 `use_capability` 代理可达，不改变 provider 可见工具 schema，也无需安装桌面应用。
- 测试：`engine/mcp_extension_test.go` 的 `TestEngineAttachesApplicationMCPServersThroughCapabilityProxy` 使用真实本地 Streamable-HTTP MCP 夹具（`ping` → `sdk-mcp-pong`），Engine 仅配置 `MCPServers`，mock provider 经 `use_capability` 调用 `mcp-tool:sdk-docs/ping`，验证工具结果输出 `sdk-mcp-pong` 且所有 provider 请求中无直接 `mcp__*` schema 泄漏；`TestEngineRejectsInvalidMCPServerOptions` 覆盖缺失名称、stdio 缺 `Command`、http 缺 `URL`、未知传输类型与重复名称 5 类拒绝。
- 验证：`go test ./engine -count=1 -v` 全部通过（8.124s，含公共依赖门禁 `TestPublicDependenciesExcludeHostAndOptionalModules`）；仓库外模块验证 `python3 scripts/verify-engine-sdk-external.py` 通过（`go mod tidy`、`go list -deps`、`go run . --self-test` 均 exit 0，无禁止依赖）。

## 公开本地工具装配（2026-12-19）

- `engine.Options` 新增 `ExtraTools []engine.Tool`（`Name`、`Description`、`Schema`、`ReadOnly`、`Execute`）。`normalizeExtraTools` 校验名称必填、字符集（字母开头，仅字母/数字/`_`/`-`）、禁止 `mcp__` 命名空间与 capability 分隔符、拒绝重名、`Execute` 必填、`Schema` 必须为 JSON 对象（空值默认 `{"type":"object"}`），并复制 Schema 避免调用方后续修改。
- 每个 `Session` 将公开 `Tool` 适配为内部工具契约并交给 `boot.Options.ExtraTools`。boot 在统一 provider 工具表面固化前注册这些工具，拒绝覆盖内置工具、host-control/team 工具、已注册工具或 MCP 命名空间（冲突使 `NewSession` 返回错误）；注册经过实例准入（应用 `ToolCeiling` 与会话预设），被上限排除的本地工具无法被调用。provider 可见工具 schema 保持稳定，工具经 `use_capability` 的 `tool:<Name>` 调用并继续经过普通权限门禁。
- 测试：`TestEngineAttachesApplicationLocalToolsThroughCapabilityProxy` 使用真实本地函数工具 `host_echo`，mock provider 经 `use_capability` 调用 `tool:host_echo`，验证执行 1 次、输出 `echo:sdk-tool-ping`，且 provider 请求中无 `host_echo`/直接 MCP 工具泄漏；`TestEngineExtraToolsHonorToolCeiling` 验证 `ToolCeiling` 排除后工具执行 0 次且无工具输出；`TestEngineExtraToolsHonorPermissionDeny`（2026-12-20）验证 `PermissionMode=danger-full-access` 且 `PermissionDeny=["host_echo"]` 时经 `use_capability` 的本地工具执行 0 次且无 `echo:sdk-tool-ping` 输出，证明 ExtraTools 仍走普通权限门禁；`TestEngineRejectsInvalidExtraTools` 覆盖缺失名称、重名、保留 MCP 命名空间、capability 分隔符、非法字符、缺失 `Execute` 与非法 Schema 7 类拒绝；`TestEngineRejectsExtraToolNameConflictingWithBuiltin` 验证与 `read_file` 冲突时 `NewSession` 失败。
- 验证：`go test ./engine -count=1 -v` 全部通过（9.257s，包含公共依赖门禁 `TestPublicDependenciesExcludeHostAndOptionalModules`）。

## 仓库外示例扩展自检（2026-12-19）

- `docs/plans/deepzora-refactor/wp-06/example/main.go` 的 `--self-test` 在原有文档助手审批写入流程后新增两个真实会话：
  - `CALL_HOST_TOOL` 会话经 `use_capability` 调用公开 `Options.ExtraTools` 注册的本地 `host_echo`（`tool:host_echo`），断言事件工具输出包含 `external-host:outside` 且宿主函数恰好执行 1 次；
  - `CALL_MCP_EXTENSION` 会话调用示例内本地 Streamable-HTTP MCP 服务 `docs-mcp` 的 `mcp-tool:docs-mcp/ping`，断言事件工具输出包含 `external-mcp-pong`；
  - 自检 stdout 输出 `external host tool executed once through use_capability`、`external MCP server executed through use_capability` 与 `SELF-TEST PASS`，证明新增公开 API 可在仓库外独立模块中完成 `go mod tidy`、`go list -deps` 与真实运行。

## 公开 SDK DisabledModules 未知名称校验（2026-12-21）

- `engine.Options.DisabledModules` 只接受 `coding/browser/team/scheduler/bots`；未知名称使 `engine.New` 返回 `engine: unknown disabled module`，避免拼写错误静默保留模块启用。
- 新增 `TestEngineRejectsUnknownDisabledModule`；`go test ./engine -count=1` 通过。记录见 `evidence/disabled-modules-validation.md`。

## 未完成 / 限制

- Windows 真实外部程序复核 SDK 不启动第二个宿主（监听辅助进程）尚未执行。
- 临时模块代理验证的是当前 HEAD 的 `v0.0.0` 快照，不代表已发布公开版本；发布后再用正式版本复跑。
- SDK 已支持显式 `ConfigPath` 与自动 `DataDir/config.toml`，并以只读方式加载 `DataDir/.env` 作为凭据回退（不写进程环境）；进程环境只在未注入 `LookupEnv` 时使用。公开 MCP 扩展装配（`Options.MCPServers`）与本地工具装配（`Options.ExtraTools`）已提供；`Options.DisableFullTrustPlugins` 可由独立应用禁止加载配置/插件声明的 v2 runtime sidecar、命令 hooks 与本地 stdio MCP（远程 MCP 与显式 `MCPServers` 保留），仓库外示例自检也验证启用该选项后本地 stdio MCP 不会启动（输出 `external SDK disabled full-trust plugin processes`）；可选模块装载等其他公开配置项待后续补齐。
- 其他未跑：全仓 `go test ./...` 与三平台打包。
