# WP-04 全局状态收回引擎实例（启动记录）

状态：**已启动，未完成验收**。记录时间 2026-12-18。依赖 WP-03（统一模块已完成主体）。

## 已完成的首批改造

- **附件派生缓存改为每控制器实例持有**：删除 `internal/control/attachment_service.go` 的包级 `hostVariantCache`，在 `controllerAttachmentState` 内以 `sync.Once` 惰性创建 `attachment.VariantCache`，由 `attachmentVariantCache()` 传给 `attachment.NewService`。同一进程中不同引擎实例不再共享或串用附件缩略图/派生缓存。
- 验证：`go test ./internal/control -run 'Attachment|Variant' -count=1` 通过。

## 已完成：工作区级 secrets 策略（bash/grep）

- 新增 `internal/secrets/policy.go`：`Policy{FilterSubprocessEnv, ProtectSensitiveFiles, CredentialEnvKeys}` 与 `NewPolicy`、`ProcessEnv()`、`FiltersSubprocessEnv()`、`ProtectsSensitiveFiles()`。策略不读写包级开关/注册表；只移除本实例凭据键，只有本实例开启 `FilterSubprocessEnv` 时才按名称过滤凭据类变量，不同实例的凭据键互不干扰。
- `internal/tool/builtin/workspace.go` 新增 `Workspace.Secrets *secrets.Policy`；`bash` 与 `grepTool` 增加 `secretPolicy` 字段，`bashCommandEnv`/登录 shell PATH 探测与 grep 的 ripgrep 子进程环境改用实例策略，`grep` 的敏感路径 denylist 也读取实例策略；新增 `BindSecretPolicy` 供非工作区分支绑定。
- `internal/boot/boot.go` 在 `Build` 中按 `cfg.Secrets` 与 `cfg.CredentialEnvNames()` 构造实例策略并传入 `addBuiltins` 的工作区与非工作区两条装配路径。
- 测试：
  - `go test ./internal/secrets -run TestInstancePoliciesDoNotShareCredentialKeys -count=1` 通过。
  - `go test ./internal/tool/builtin -run TestWorkspaceSecretPoliciesAreIndependentPerInstance -count=1` 通过：同一进程内策略 A（关闭过滤、只登记自定义键 A）与策略 B（开启过滤、只登记自定义键 B）启动的 bash 子进程环境互不串用。
- 读取器同步完成实例化：新增 `confineReadWithPolicy`；`listDir`、`globTool`、`readFile`、`viewImage`、`codeIndex`、`present`、`grepTool` 与 `walkIgnorer` 增加实例 `secretPolicy`，`Workspace.Tools` 与 `BindSecretPolicy`（含非工作区分支的 `ConfineReaders`）统一绑定；旧 `confineRead`/`ReadPathForbidden` 签名保留为全局策略包装。测试 `TestWorkspaceSensitiveFileProtectionIsPerInstance` 通过：同一进程中开启 `protect_sensitive_files` 的实例拒绝读取 `secret.pem`，关闭的实例可读。
- LSP 子进程已迁移：`internal/lsp/manager.go` 新增 `NewManagerWithEnv(..., processEnv func() []string)` 与 `clientEnv()`；`startClientWithEnv` 接收实例环境；`boot.Build` 以 `secretPolicy.ProcessEnv` 构造 LSP 管理器。测试 `TestManagerUsesInjectedProcessEnv` 通过（注入环境不含继承 token，旧 `NewManager` 仍走进程环境）。
- 通知（CLI 与桌面）已迁移：`internal/notify` 的 darwin/linux/other/windows 均新增 `NewPlatformSenderWithEnv(processEnv func() []string)`，darwin/linux 子进程环境优先使用注入函数；`internal/cli/cli.go` 的 `newNotificationSender(cfg)` 与桌面新增的 `desktopControllerSinkForConfig(inner, cfg)` 均由 `cfg.Secrets` 与 `cfg.CredentialEnvNames()` 构造实例策略，并已替换桌面两个生产调用点；注入 `a.notificationSender` 的测试缝仍保留。
- 插件/MCP 子进程已迁移：`plugin.Spec` 新增仅宿主使用的 `BaseEnv []string`；`transport_stdio.go` 新增 `specProcessEnv(s)`，`newStdioTransport`、`security.go` 项目身份校验、`launcher_lock.go` 的 npm/git 解析改用 `BaseEnv`（nil 保持旧全局环境）。`boot.Build` 将 `secretPolicy.ProcessEnv()` 快照写入配置插件 specs。
- 引擎上下文携带策略：`internal/secrets/policy.go` 新增 `WithPolicy(ctx, policy)`/`PolicyFromContext(ctx)`；`control.Options` 新增 `SecretPolicy`，`Controller` 在 `turn_loop.startTurnLocked` 与 `runReady` 中把实例策略写入轮次上下文；`boot.Build` 传入 `secretPolicy`。
- `gitcmd` 已迁移：`newCommand` 使用 `envFromContext(ctx)`，上下文携带策略时用实例 `ProcessEnv()`，否则保留进程环境；`Env()` 保留为旧入口。测试 `TestCommandUsesInstancePolicyFromContext` 通过（开启过滤的上下文不继承凭据类变量，旧上下文保留，GIT 安全变量仍在）。
- 插件登录 shell PATH 探测已迁移：`transport_stdio.go` 新增 `enrichStdioShellPATHFor(ctx, env)` 与 `runShellPATHCommandWithEnv`，从实例环境读取 `SHELL`/`PATH` 并以该环境运行登录 shell 探针（按 shell+PATH 缓存）；`spec.BaseEnv != nil` 时 `resolveStdioExecutable` 与 `launcher_lock.go` 的 npm/git 解析走该路径，旧 `stdioShellPATH` 测试缝保留。
- `plugin/launcher_lock.go` 的 git ls-remote 使用 `gitcmd.EnvFrom(specProcessEnv(spec))` 叠加 PATH（不把 `spec.Env` 泄露给 git）；`gitcmd.EnvFrom(base)` 公开为加固环境叠加函数。
- `config/ccswitch` 已迁移：新增 `LoadCCSwitchMCPCandidatesWithEnv`、`LoadCCSwitchMCPWithEnv`、`ImportCCSwitchMCPWithEnv` 与 `ccSwitchProcessEnv`；CLI 的 `mcpImportCLI` 与输入选择器通过 `ccSwitchImportEnv()`（读取用户配置构造实例策略）传入 sqlite3 子进程环境。旧无参函数保留为 nil 全局回退。
- CLI 粘贴辅助进程已迁移：新增 `readTmuxBufferWithEnv`、`readPrimarySelectionWithEnv`、`pasteMiddleClickWithEnv` 与 `pasteProcessEnv`；`chatTUI` 新增 `pasteEnv`，在 `cli.go` 创建 TUI 时由 `cfg.Secrets` 与 `cfg.CredentialEnvNames()` 构造策略写入；TUI 中键粘贴路径使用 `pasteMiddleClickWithEnv(m.pasteEnv)`，旧函数与测试缝保留为全局回退。测试 `TestPasteHelpersUseInstanceEnv` 通过。
- Hook 子进程已迁移：`internal/hook/hook.go` 新增 `hookProcessEnv(ctx)`，默认 spawner 在上下文携带 `secrets.Policy` 时使用实例 `ProcessEnv()`，否则保留全局环境；测试 `TestHookProcessEnvUsesInstancePolicyFromContext` 通过。
- 环境探测子进程已迁移：`internal/environment/probe.go` 新增 `probeProcessEnv(ctx)`，探测命令在上下文携带实例策略时使用 `policy.ProcessEnv()`；测试 `TestProbeProcessEnvUsesInstancePolicyFromContext` 通过。`boot.Build` 的系统环境探测通过 `secrets.WithPolicy(ctx, secretPolicy)` 传入实例策略，且 `LookupEnv` 注入时不再预先读取进程 `SHELL`。
- 桌面终端已迁移：`desktop/terminal.go` 新增 `createWithEnv(..., processEnv)`；`CreateTerminalForTab` 通过 `config.LoadForRootReadOnly(workspaceRoot)` 构造该工作区 `cfg.Secrets` 策略并以 `policy.ProcessEnv` 启动终端，加载失败时回退旧进程环境；旧 `create` 保留为 nil 回退。测试 `go test ./desktop -run TestTerminal` 通过。
- PDF 提取子进程已迁移：`internal/control/refs.go` 新增 `readFileRefWithVisionEnv`/`readFileRefUnscopedEnv`/`readPDFRefEnv`/`extractPDFTextDefaultEnv`/`runPDFTextCommandEnv`；`ResolveRefs` 在控制器持有 `secretPolicy` 时传入 `policy.ProcessEnv` 运行 `pdftotext`/Python 提取。测试 `TestPDFTextCommandUsesInstanceEnv` 通过（实例环境不继承凭据类变量，旧 nil 路径仍读进程环境）。
- 剪贴板图像子进程已迁移：`internal/control/attachments.go` 新增 `SaveClipboardImageInRootWithEnv(root, processEnv, commit...)` 与 `runClipboardToolWithEnv`；darwin `osascript`、windows `powershell`、linux `wl-paste`/`xclip` 在提供 processEnv 时使用实例环境，旧入口保留为 nil 回退。桌面端新增 `workspaceSecretsProcessEnv(root)` 供终端与四处剪贴板粘贴调用复用。测试 `TestClipboardToolUsesInstanceEnv` 与 desktop 相关定向测试通过。
- 宿主秘密路径实例化（首批）：`secrets.Policy` 新增 `HostSecretPaths`、`AddHostSecretPaths`、`HostSecretPath`、`HostSecretTree`（先查实例路径，再回退全局登记表以保留桌面团队密钥路径）；`host_paths.go` 抽出无锁匹配辅助；`confineReadWithPolicy` 与 `grepTool` 的路径/树检查改为读取实例策略；`boot.Build` 将 `home/bot-channels` 加入实例策略。测试 `TestInstancePolicyHostSecretPathsAreScoped` 通过（策略 A 保护自身 bot 路径，策略 B 不继承）。
- Bot 凭证命名空间实例化：`internal/botcredentials` 新增 `InstallWithPolicy(dir, policy)`（不写全局登记表，改为 `policy.AddHostSecretPaths(dir)`；nil 保留旧全局注册）；`boot.Build` 在开头创建实例策略并以 `InstallWithPolicy` 安装 bot 命名空间，配置加载后填充策略字段。测试 `TestInstallWithPolicyDoesNotMutateGlobalHostPaths` 通过。
- Boot 禁止读取根实例化：`internal/boot/boot.go` 新增 `runtimeForbidReadRootsForInstance(cfg, root, goos, policy)`；`boot.Build` 改用它，使用实例策略的 `HostSecretPaths`（含 bot-channels）计算禁止读取根，不再经由该路径写全局 bot 登记表；公共 `RuntimeForbidReadRoots` 仍保留旧全局注册以兼容其他工具装配器。测试 `TestForbidReadRootsUsesInstancePolicyWithoutGlobalBotRegistration` 通过。
- Sandbox shell 探测已迁移（Windows PowerShell 候选探测仍走全局变量）：`internal/sandbox` 新增 `ResolveShellWithEnv(prefer, path, warn, processEnv)`、`buildShellSnapshotWithEnv` 与 `probeBashWithEnv`、`probeExecutableWithEnv`；`boot.Build` 用实例 `secretPolicy.ProcessEnv` 解析 shell（策略字段已前移到配置加载后）；`bash.resolved()` 在持有实例策略时使用 `ResolveShellWithEnv`。测试 `TestProbeExecutableWithEnvUsesInstancePolicy` 通过。
- 已完成收尾：`RuntimeForbidReadRootsWithPolicy` 提供实例作用域入口；桌面团队与 Bot 密钥路径通过 `boot.Options.HostSecretPaths` 注入，不再写入全局登记表；Windows PowerShell/launchProbes 探测支持注入实例环境；`confineRead` 旧公共包装仍保留为兼容回退。

## 已完成：环境读取注入（SHELL）

- `internal/boot/boot.go` 新增 `Options.LookupEnv func(string) string`，用于装配期读取 `SHELL`（shell 标签）；nil 时退回 `os.Getenv`。
- `internal/tool/builtin/workspace.go` 新增 `Workspace.LookupEnv`，`bash` 的登录 shell 发现改用注入的查找函数（`loginShellWithEnv`），不再只能依赖进程环境；新增 `BindLookupEnv` 绑定非工作区分支。
- 测试：`TestLoginShellUsesInjectedEnvironmentLookup` 通过（进程 `SHELL` 指向不存在路径时，注入查找返回 `/bin/sh` 仍被采用）；`internal/tool/builtin` 与 `internal/boot` 相关测试通过。
- 仍待迁移：`internal/config/paths.go` 的目录解析仍读环境变量；`bash` 的 `loginShell()` 全局包装与 `cachedBashShellPATH` 旧路径在未注入时仍读进程环境。

## 已完成：剩余包级状态收回

- **项目 MCP 决策提示去重移入运行时所有者**：删除 `projectMCPNoticesShown` 包级 `sync.Map`，`extension.RuntimeOwner` 新增 `MarkNoticeOnce`；同一控制器的重建复用 owner 不重复提示，不同引擎实例各自提示。新增 `TestProjectMCPDecisionNoticeIsScopedToRuntimeOwner` 通过。
- **扩展 sidecar 启动缝改为每次构建注入**：删除 `startExtensionPackages` 包级测试替身，新增 `Options.startExtensionPackages`；测试通过选项注入包装器，不再修改包级变量。
- **Boot 不再写全局 secrets 开关与凭据键**：`boot.Build` 只填充实例 `secrets.Policy`；配置插件与宿主会话插件 spec 都携带实例 `BaseEnv`。桌面 `desktopSecretPolicy`/`desktopInstanceHostSecretPaths` 把团队槽、名册密钥和 Bot 目录传入每个引擎；`Policy.HostSecretPath/Tree` 非 nil 时只查实例路径，不再回退全局登记表；桌面独立工具装配（presented files、MCP OAuth、子代理）改用 `RuntimeForbidReadRootsWithPolicy`；Bot/团队遮罩安装不再注册全局宿主路径。相关 desktop 边界测试、secrets policy 测试通过，`go test ./internal/boot -count=1` 全量通过。
- **Windows PowerShell 启动探测使用实例环境**：`probePowerShellWithEnv`/`powerShellProbeCommandWithEnv` 与按快照创建的 `launchProbes` 接收实例 `processEnv`，不再让实例探测共享全局 `aliasLaunches` 环境；新增 `TestPowerShellProbeUsesInstanceEnvironment`。

## 基线盘点：仍存在的进程级状态（待收回）

| 位置 | 现状 | 影响 |
| --- | --- | --- |
| `internal/secrets/redact.go` | `filterSubprocessEnvEnabled`、`protectSensitiveFilesEnabled` 原子开关；`credentialEnvKeys` 全局并集；`host_paths.go` 的 `protectedHostPaths` 全局列表。`boot.Build`（boot.go:255-257、1964-1965）、`internal/cli/review.go`、`botcredentials`、桌面团队密钥路径会写入这些全局 | 两个实例若 `[secrets]` 配置不同会互相覆盖；子进程环境过滤由全局开关决定。消费方遍布 `tool/builtin/bash.go`、`plugin`、`lsp`、`gitcmd`、`notify`、`config/ccswitch`、`cli`，需要环境提供者注入 |
| `internal/config/paths.go` | `DeepzoraHomeDir`/`UserConfigPath`/`UserCacheDir` 等每次调用直接读 `DEEPZORA_HOME`、`DEEPZORA_STATE_HOME`、`DEEPZORA_CACHE_HOME`、`os.UserHomeDir`；约 224 处调用点（cmd/internal/desktop） | 同一进程无法为两个引擎指定不同数据/配置目录；改环境变量违反“环境变量不变”验收 |
| `internal/provider/provider.go:908` | 全局 `registry map[string]Factory`，`Register` 在包 `init` 中执行（`cmd/deepzora/main.go` 空导入 anthropic/openai/responses） | 模型提供方按进程注册，不能按实例选择；WP-06 SDK 需要按实例可选的注册表 |
| `internal/tool` + `internal/tool/builtin` | `tool.RegisterBuiltin` 在各工具文件 `init()` 注册到全局注册表 | 同上，实例无法选择是否装配编程工具/模块工具；与 WP-05/09 模块化直接相关 |
| `internal/boot/project_mcp_notice.go` | `projectMCPNoticesShown` 包级 `sync.Map`，按 home+root+server+code 去重，重建不重复 | 两个引擎实例共享去重状态（同 home/root 时一个实例的提示会抑制另一个实例） |
| `internal/boot/runtime.go` | `runtimeGeneration` 进程级原子计数；`startExtensionPackages` 包级测试替身 | 计数用于唯一代号，风险低；测试替身属于启动缝，尚未改为 `Options` 注入 |
| `internal/boot/rebuild_config.go` | `runtimeConfigKey` 进程级随机密钥 | 仅用于进程内配置指纹，可保留或移入实例 |
| `internal/control/attachments.go` | `attachmentPathSeq` 进程级原子序号；`attachmentNow` 测试时钟 | 只影响临时文件名唯一性，不跨实例共享内容 |
| `internal/control/permission_runtime.go` | `presetSandbox` 原子，仅测试通过 `SetPresetSandboxForTest` 固定 | 产品路径不写入；测试并行时存在互相覆盖风险 |
| `internal/boot/boot.go:534` | 读取 `os.Getenv("SHELL")` 作为 shell 标签 | `boot`/`control` 中唯一直接环境读取；应改为 `Options` 注入的查找函数 |

信号处理与退出：`internal/boot` 与 `internal/control` 中没有 `signal.Notify`/`os.Exit`；这些位于 CLI/桌面宿主，符合目标方向。

## 已完成：模型提供方工厂注册表实例化

- `internal/provider` 新增 `Registry` 类型（并发安全 `Register`/`New`/`Kinds`/`Clone`）与 `DefaultRegistry()`；包级 `Register`/`New`/`Kinds` 委托默认注册表保持兼容。
- `boot.Options.ProviderRegistry` 注入实例注册表；`LocalProviderResolver`、`addWebSearch` 与 `AuxiliaryProviderRequest.Registry` 均通过实例注册表创建 provider，缺省保持默认注册表。
- 测试：`TestInstanceRegistriesAreIsolated`（provider）与 `TestLocalProviderResolverUsesInstanceFactoryRegistry`（boot，同一 kind 在两个实例分别解析为 A/B 且不泄漏到默认注册表）通过。
- 工具内置目录也已实例化：`internal/tool` 新增并发安全 `Catalog`（`Register`/`Remove`/`Lookup`/`Builtins`/`Clone`）与 `DefaultCatalog()`，包级 `RegisterBuiltin`/`Builtins`/`LookupBuiltin` 委托默认目录保持兼容；`builtin.Workspace.Catalog` 与 `boot.Options.ToolCatalog` 支持按实例传入克隆目录（可移除/新增模板而不影响其他实例）。测试：`TestCatalogCloneRemoveIsIsolated`（tool）与 `TestBuildToolCatalogIsInstanceScoped`（boot：实例目录移除 `read_file` 后 provider 请求不再包含它，默认目录仍保留）通过。

## 已完成：双实例并发关闭与 sidecar 隔离

- 新增 `TestTwoInstancesCloseConcurrentlyWithoutLeakingSidecars`：两个独立 `config.NewInstancePaths` 引擎各自安装并启动一个假扩展 sidecar（PID 文件不同、互不可见），并发调用 `Close` 后两个 sidecar 客户端均在 10 秒内退出，且构建/关闭不修改进程 `DEEPZORA_HOME`。

## 已完成：实例窄重建 sidecar home 隔离（2026-12-19）

- `tryRebuildSubgraph` 的 `stageSidecarSubgraph` 改为使用 `opts.homeDir()`，不再读取全局 `config.DeepzoraHomeDir()`；嵌入实例的 interceptor/UI/provider/MCP 窄重建现在从自身 home 加载插件 sidecar。
- 新增 `TestInstanceRebuildSubgraphUsesInstanceHomeForSidecars`（修复前失败）：实例 `Paths` 插件触发 `SubgraphInterceptorOnly` 窄重建后，新 sidecar 从实例 home 启动并可拦截、PID 更换；老 sidecar 仅在老控制器关闭后退出，进程 `DEEPZORA_HOME` 不变。
- 验证：定向重建/sidecar/双实例测试通过（3.837s）；`go test ./internal/boot -count=1 -timeout=15m` 全量通过（103.575s）。记录见 [evidence/instance-rebuild-home.md](evidence/instance-rebuild-home.md)。
- `AuxiliaryProviderRequest` 新增 `HomeDir` 实例覆盖并传给 `sidecar.StartPackagesByName`（空值保持旧全局 home）；新增 `TestAcquireAuxiliaryProviderUsesRequestHomeDir` 验证临时实例 home 插件 provider 可启动解析且不依赖全局 home。修复后 `internal/boot` 全量测试通过（103.812s）。

## 已完成：会话构造不读取全局凭据、双实例不同语言/凭据/数据目录（2026-12-19）

- 修复 `internal/control/checkpoint.go` 的 `checkpointOptions` 在会话绑定/创建时直接调用 `config.LoadForRootReadOnly(c.workspaceRoot)` 的问题：该调用会加载进程全局用户配置与 `~/.deepzora/.env` 凭据并 `os.Setenv` 到宿主进程环境，违反嵌入实例环境不变与数据隔离验收。`control.Options` 新增 `CheckpointRetainTurns` / `CheckpointBlobQuotaBytes`，由 `internal/boot/image_routes.go` 的 `newControllerWithImageRoutes` 从已解析的 `cfg.Checkpoints` 快照注入，控制器保存并在 `checkpointOptions` 中直接使用；零值保持内置保留默认，配置变更仍经既有重建快照生效。
- 新增 `TestEngineTwoInstancesUseDistinctLanguageCredentialsAndData`（`engine/two_instance_language_test.go`）：同一进程两个 SDK 引擎分别使用 `language = "en"` / `"zh"` 的显式配置、不同 API key 与不同 DataDir，在同一工作区并发创建/运行会话并并发关闭。断言两条 provider 请求分别携带 `Bearer key-EN` / `Bearer key-ZH`、最后用户轮分别包含 `use English` / `Simplified Chinese` 且互不串扰、各引擎仅见自己的会话、DataDir 存在、进程环境完整不变，且预置的临时全局 home（`config.toml` 引用 `DEEPZORA_CONNECTION_WP04SENTINEL_KEY` + `.env` 含该值）中的凭据未被加载到进程环境。
- 修复 `internal/control/vision_images.go` 的 `uploadOfficialVisionFile` 同样通过 `config.LoadForRoot` 读取全局配置/`.env` 的问题：改为使用控制器捕获的实例模型路由 `imageRequestRoute(c.selection.ref)`，保留官方 DeepSeek 校验与 BaseURL/APIKey/AuthHeader/Protocol 传递；新增 `TestOfficialVisionUploadUsesInstanceRouteWithoutGlobalConfigEnv` 使用临时全局 home 哨兵 `config.toml` + `.env` 验证上传走实例路由（`https://api.deepseek.com/v1`、`ds-key`、`openai`）且不加载全局凭据、不改变进程环境。
- 验证：`go test ./engine -count=1` 通过（9.446s）；`go build ./...`、`go test ./internal/control ./internal/boot -count=1` 通过（control 212.883s、boot 179.714s）；视觉上传修复后 `go test ./internal/control -count=1` 通过（144.214s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：SDK 显式 ConfigPath 绑定实例路径（2026-12-19）

- `engine.New` 在 `Options.ConfigPath` 非空时把已规范化为绝对路径的显式配置文件写入该实例的 `Paths.ConfigPath`，使控制器实例配置读写（如技能开关）与受保护配置路径都指向真实显式文件，而非 `DataDir/config.toml`；凭据路径仍按契约保持 `DataDir/.env`。
- 新增 `TestNewBindsExplicitConfigPathToInstancePaths` 断言引擎与真实会话控制器的 `Paths().ConfigPath` 均为显式配置文件、`CredentialsPath` 为 `DataDir/.env`；`go test ./engine -count=1` 通过（11.384s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：MCP schema 缓存与启动统计按实例缓存目录隔离（2026-12-19）

- `internal/plugin` 的 schema 缓存与启动统计新增显式缓存目录变体（`LoadCachedSchemaForSpecAt`、`LoadCachedSchemaAnyAt`、`LoadCachedSchemaForSpecProfileAt`、`SaveCachedSchemaAt`、`SaveCachedSchemaForProfileAt`、`RecordStartupAt`、`RecommendAt`、`CachedToolSafetyForSpecAt`），旧导出函数仍保留全局回退兼容。`plugin.Host` 新增实例 `CacheDir`（`NewHostWithProfileAndCacheDir`），启动统计与懒加载缓存写入使用该目录。
- `boot`、`control`、`capability` 与 `agent` 的 MCP 缓存读取和写入均传入实例 `Paths.CacheDir`（或 Host 的 `CacheDir`）；控制器懒创建的 MCP Host 同样绑定实例缓存目录，避免嵌入引擎读写 `~/.deepzora/cache/mcp`。
- 新增 `TestSchemaCacheAndStartupStatsUseInjectedCacheDir`（插件缓存/统计/默认全局不落盘）与 `TestLoadCachedToolsForSpecsUsesExplicitCacheDir`（能力目录按显式缓存目录读取）。验证：`go test ./internal/plugin ./internal/capability ./internal/agent ./engine -count=1` 全部通过（20.875s / 0.207s / 35.243s / 15.479s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：嵌入实例的钩子加载绑定实例 home（2026-12-19）

- `boot.Build` 的 `hook.Load` 与 `newBootHookRunner` 的项目钩子待审批检查均传入 `opts.homeDir()`（`hook.LoadOptions.DeepzoraHomeDir`），嵌入引擎不再从全局 `DEEPZORA_HOME` 读取全局/插件钩子或项目钩子审批记录。
- 新增 `TestInstanceBootLoadsHooksFromItsOwnHome`：全局 `DEEPZORA_HOME` 放置哨兵钩子、实例 home 放置实例钩子，断言真实构建的控制器 `HookRunner().Hooks()` 仅包含实例钩子、不包含全局哨兵，且进程 `DEEPZORA_HOME` 不变。`go test ./internal/boot ./engine -count=1` 通过（126.800s / 17.353s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例命令根目录隔离（2026-12-19）

- 新增 `config.CommandRootsForRootWithPaths(root, paths)`：`paths` 非空时只读取实例 home 的已启用插件包命令、实例 `<HomeDir>/commands` 与工作区约定目录，不再扫描全局 `DEEPZORA_HOME` 插件包/全局命令目录或 OS home 约定目录。`boot.Build` 与 `Controller.ReloadCommands` 改用该入口。
- 新增 `TestCommandRootsForInstanceIsolateGlobalHome`：全局 `DEEPZORA_HOME` 安装哨兵插件命令，实例 home 安装实例插件命令；断言实例解析只含实例插件、实例命令与工作区命令目录，不泄漏任何全局路径。`internal/config`/`engine`/`internal/boot` 全量测试通过（16.808s / 13.378s / 121.684s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：嵌入实例跳过 OS home 技能约定目录（2026-12-19）

- `skill.Options` 新增 `SkipUserHomeConventions`；`boot.Build` 在 `Paths` 非空（嵌入引擎）时为技能目录与全量技能目录启用，仅扫描实例 `DeepzoraHomeDir`、自定义/插件/项目目录，不再扫描宿主 OS home 下 `.claude/.agents/.agent/.deepzora` 的技能约定目录；CLI/桌面旧路径保持原行为。
- 新增 `TestSkipUserHomeConventionsKeepsInstanceSkillsOnly`：OS home 放置哨兵技能、实例 home 与工作区放置实例/项目技能，断言隔离模式仅发现实例与项目技能、旧模式仍发现 OS home 技能。`go test ./internal/skill ./engine -count=1` 与 `go test ./internal/boot -count=1` 通过（2.140s / 11.262s / 120.698s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：控制器技能偏好读写绑定实例配置（2026-12-19）

- 控制器的 `DisabledSkills`/`SkillEnabled` 在 `Paths` 非空时通过 `skillPreferenceConfig` 读取实例 `Paths.ConfigPath`（无凭据、只读严格加载），不再用全局 `config.Load()`；`SetSkillEnabled` 在实例模式下使用 `LoadForEditWithoutCredentials`，写入实例配置且不会把实例 `.env` 加载进宿主进程环境；旧 CLI/桌面路径保持原行为。
- 新增 `TestSkillPreferencesUseInstanceConfigWithoutEnvMutation`：全局/实例配置分别禁用不同技能并放置实例 `.env` 哨兵，断言实例读写互不串扰、`.env` 哨兵不进入进程环境、实例配置被正确更新；`go test ./internal/control -count=1` 通过（189.129s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：嵌入实例模型设置观察使用构造快照（2026-12-19）

- `boot.Build` 在 `opts.Paths != nil`（嵌入引擎实例）时不再调用 `runtimeModelSettingsReader`、`runtimeModelContinuationReader`、`runtimeImageCapabilityReader` 读取全局配置：`ModelSettingsCurrent` 返回构造时的 `ModelRuntimeFingerprint`，`ModelSettingsContinuation` 固定成功，`ImageCapabilityChanged` 固定 false；CLI/桌面（`Paths == nil`）保持原有的实时配置比较。
- 新增 `TestInstanceBootModelSettingsIgnoreGlobalConfig`：全局 `DEEPZORA_HOME/config.toml` 放置不同的哨兵模型配置，实例使用自己的 `Paths` 与 `ConfigSnapshot` 构建，断言 `ModelSettingsState` 的 applied 与 desired 一致、`ValidateModelContinuation` 无错误、`ImageCapabilityChanged` 为 false 且进程 `DEEPZORA_HOME` 不变。`go test ./internal/boot ./engine -count=1` 通过（126.896s / 16.482s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：嵌入实例提示词、输出风格与 MCP 激活隔离（2026-12-19）

- 系统提示词解析新增 `Config.ResolveSystemPromptForRootWithHome(root, home)`，`boot.Build` 传入 `opts.homeDir()`，嵌入实例不再在相对 `system_prompt_file` 缺失时回退读取全局 `DEEPZORA_HOME`；旧入口保持全局回退。
- 输出风格发现新增 `outputstyle.DirsForRoot(root, deepzoraHome)`，嵌入实例只扫描实例 `<home>/output-styles` 与工作区根约定目录，不再读取进程环境或 OS home；CLI/桌面旧路径保持 `Dirs()`。
- `boot.Build` 的 MCP 自动启动与项目 MCP 决策提示改用 `config.NewMCPActivationStore(opts.homeDir())`，并新增 `config.MCPServerDecisionWithStore`；嵌入实例不再从全局 home 的 `mcp-activation.json` 继承项目服务器授权。
- 新增 `TestDirsForRootUsesExplicitInstanceAndWorkspace` 与 `TestInstanceBootScopesPromptStyleAndMCPActivation`（全局 home 放置提示词哨兵和项目 MCP 激活批准，实例 home 放置实例提示词、工作区放置输出风格；断言提示词来自实例 home、风格来自工作区、MCP 提示未被全局批准抑制且不写实例激活文件）。`go test ./internal/outputstyle ./internal/config ./internal/boot ./engine -count=1` 通过（0.088s / 25.269s / 130.263s / 19.451s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例控制器斜杠配置与图像路由失败关闭（2026-12-19）

- 控制器新增 `commandConfig()`：`Paths` 非空时仅以无凭据只读严格方式加载实例 `Paths.ConfigPath`，否则保持旧 `config.Load()`；`/model`、`/provider` 文本报告改用该入口，不再读取全局 `config.toml`/`.env`。
- `imageRequestRoute` 在实例控制器缺少构造时图像路由快照时返回错误（fail closed），不再回退调用会读取全局配置与凭据的 `config.LoadForRootReadOnly`；CLI/桌面与 boot 注入快照的旧路径保持不变。
- 新增 `TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig`：全局 home 放置哨兵 provider 与 `.env` 凭据，实例使用自己的 `Paths.ConfigPath`，断言模型列表只包含实例模型、图像路由回退失败、全局凭据未进入进程环境。`go test ./internal/control ./engine -count=1` 通过（193.710s / 15.732s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例控制器 MCP 配置读取与写操作隔离（2026-12-19）

- 控制器新增 `rootConfig()`（实例模式复用无凭据只读实例配置，旧宿主保持 `config.LoadForRoot(workspaceRoot)`）与 `mcpActivationStore()`（实例使用 `NewMCPActivationStore(c.homeDir())`）；`ConfiguredMCPNames`、`DisconnectedMCPNames`、`configuredMCPServer`、`syncCapabilityRuntimeFromConfig`、`ConnectConfiguredMCPServer` 与移除清理均改用实例配置/实例激活存储。
- 新增 `config.RecordExplicitStartWithStore`；实例控制器上的 `AddMCPServer`、`RemoveMCPServer`、`ImportMCPEntries` 明确失败关闭，不再修改或读取宿主全局配置。
- 扩展 `TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig`：全局配置放置哨兵 MCP，实例配置放置实例 MCP，断言 `ConfiguredMCPNames`/`DisconnectedMCPNames` 仅返回实例服务器、三类写操作返回错误、全局凭据仍未进入进程环境。`go test ./internal/control ./internal/config ./engine -count=1` 通过（196.995s / 24.343s / 18.043s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例模型能力缓存、凭据修订与配置指纹隔离（2026-12-19）

- `config` 新增 `CredentialsRevisionAt(path)`、`NewModelCapabilityResolverAt(cacheDir, credentialsRevision)`、`EffectiveVisionWithResolver`/`VisionCapabilityForModelWithResolver`；实例模式显式传入实例缓存目录与实例 `.env` 修订号，空修订不会回退全局凭据存储。
- `boot.Options` 新增 `credentialRevision()` 与 `modelCapabilityResolver()`：`Paths != nil` 时使用实例缓存/凭据修订，并将该 resolver 贯穿 `LocalProviderResolver`、provider 构造（`EffectiveVisionWithResolver`）、web_search 工厂与 auxiliary provider（`HomeDir` 非空时）；实例认证诊断与运行时配置指纹分别使用 `authenticationStateForModelEntryAt`/`authenticationReaderWithRevision` 与 `ResolveSystemPromptForRootWithHome`，不再读取全局 `model-capabilities-v2.json`、全局凭据修订号或全局提示词 home；CLI/桌面旧路径保持原行为。
- 新增 `TestModelCapabilityResolverAtIsolatesCacheAndCredentialRevision` 与 `TestInstanceBootModelCapabilitiesIgnoreGlobalCache`（全局缓存写入 text-only 哨兵条目，实例构建仍按未知能力允许图像输入且全局缓存保留）。`go test ./internal/config ./internal/boot ./engine -count=1` 通过（24.967s / 130.080s / 19.517s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例图像能力与 SHELL 环境回退失败关闭（2026-12-19）

- `Controller.imageInputEnabled` 在实例模式（`Paths != nil`）且缺少冻结快照时直接返回 `false`，不再回退 `config.LoadForRoot` 读取工作区/全局配置；boot 正常路径始终注入冻结快照，CLI/桌面旧路径不变。
- `boot.Build` 在实例模式且未注入 `Options.LookupEnv` 时不再读取进程 `SHELL`（仅 CLI/桌面旧路径保留 `os.Getenv("SHELL")`）。
- 扩展 `TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig`：工作区放置 `deepzora.toml` 声明图像能力模型，实例控制器无冻结快照时 `ImageInputEnabled()` 仍为 false。验证：`go test ./internal/control ./engine -count=1`（254.140s / 25.570s）、`go test ./internal/boot -count=1`（120.286s）通过；期间 `boot` 一次既有 `TestInstanceBootLoadsHooksFromItsOwnHome` 临时目录清理出现 `history-search` 后台写入竞争，单测重复 5 次与全量重跑均通过。

## 已完成：实例凭据键名枚举绑定实例 .env（2026-12-19）

- `config` 新增 `Config.CredentialEnvNamesAt(credentialsPath)`，旧 `CredentialEnvNames()` 委托到全局 `UserCredentialsPath()`；`boot.Build` 的 secret policy 凭据键列表与 `projectRuntimeConfig` 的运行时配置指纹均改用 `opts.credentialsPath()`/实例 `.env`，嵌入实例不再为枚举键名读取全局 `~/.deepzora/.env`。
- 新增 `TestCredentialEnvNamesAtUsesExplicitCredentialFile`（全局 `.env` 哨兵键只出现在旧入口，显式实例路径只返回 provider 与实例键）与 `TestInstanceRuntimeConfigFingerprintUsesInstanceCredentialNames`（修改全局 `.env` 不改变实例指纹，修改实例 `.env` 会改变实例指纹）。
- 验证：`go test ./internal/config ./internal/boot ./engine -count=1` 通过（25.744s / 135.123s / 19.933s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：运行期 MCP 可用性判断绑定实例激活存储（2026-12-19）

- `agent.MCPCapabilityRuntime` 新增 `SetActivationStore`；`serverDecision` 改用 `config.MCPServerDecisionWithStore`，`ConfigureServers`/`UpsertServer` 的关闭原因不再读取全局 `mcp-activation.json`；`boot.Build` 将已按实例 home 创建的激活存储注入能力运行时。旧 standalone 路径 `store == nil` 仍回退默认存储保持测试兼容。
- 新增 `TestMCPCapabilityRuntimeUsesInjectedActivationStore`：全局激活存储批准项目 MCP 时，注入实例存储的 `ConfigureServers` 与 `UpsertServer` 均返回 pending 而非读取全局批准。
- 验证：`go test ./internal/agent ./internal/boot ./engine -count=1` 通过（48.451s / 139.015s / 21.426s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例 home 插件包合并绑定显式 home（2026-12-19）

- `config` 新增 `MergeInstalledPluginPackagesAt(cfg, deepzoraHome, root)`，旧 `mergeInstalledPluginPackages` 委托全局 home；`boot.Build` 在 `opts.Paths != nil` 时把实例 home 中已启用的插件包（MCP 服务器、Skills/Agents 归属）合并进实例配置快照，不再只启动扩展 sidecar 而遗漏其配置能力，也绝不合并全局桌面插件包。
- 新增 `TestMergeInstalledPluginPackagesAtUsesExplicitHome` 与 `TestInstanceBootMergesOnlyInstancePluginPackages`：全局与实例 home 各安装带 MCP 与 skill 的插件包，断言实例合并/真实 `BuildRuntime` 只出现实例插件与实例 skill，不出现全局条目。
- 验证：`go test ./internal/config ./internal/boot ./engine -count=1` 通过（24.986s / 129.230s / 19.394s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例缺失配置快照时只读实例 ConfigPath（2026-12-19）

- `boot.resolveBuildSelection` 在 `opts.Paths != nil` 且未提供 `ConfigSnapshot` 时改用 `config.LoadConfigFileSnapshot(opts.userConfigPath())`，不再回退 `config.LoadModelRuntimeSnapshot` 读取全局配置；实例配置文件缺失时明确失败关闭。
- 新增 `TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed`：全局 home 存在哨兵模型配置时，实例缺失配置构建失败且错误指明 `instance config`；写入实例配置后构建成功且模型引用为实例模型。
- 验证：`go test ./internal/boot ./engine -count=1` 通过（126.438s / 17.163s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例禁读根不再读取全局宿主秘密路径登记表（2026-12-19）

- `runtimeForbidReadRootsForInstanceWithCredential` 在 `policy != nil` 时不再调用 `secrets.HostSecretPaths()`，只读取实例策略的 `HostSecretPaths`；仅 `policy == nil` 的兼容入口读取全局登记表。
- 新增 `TestInstanceForbidReadRootsIgnoresGlobalHostSecretPaths`：全局登记哨兵宿主秘密路径后，实例策略生成的禁读根不包含该全局路径。
- 验证：`go test ./internal/boot ./engine -count=1` 通过（125.927s / 16.566s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例控制器只读查询使用启动配置快照（2026-12-19）

- `control.Options` 新增 `ConfigSnapshot`，`boot.Build` 将解析后的实例配置快照传入控制器；`controller.commandConfig()` 在实例模式且快照非空时直接返回启动快照，斜杠模型/提供方报告与 `ConfiguredMCPNames`/`DisconnectedMCPNames` 不再重新读取磁盘 `ConfigPath`，可正确反映 `Options.Providers`、实例插件包合并等内存配置。未提供快照的实例仍回退只读实例配置文件，旧 CLI/桌面路径保持 `config.Load()`/`LoadForRoot`。
- 新增 `TestInstanceControllerReadsBootConfigSnapshot`：磁盘配置与启动快照放置不同 provider（与 MCP 服务器），断言斜杠模型列表与 MCP 名称查询只使用启动快照。
- 验证：`go test ./internal/control ./internal/boot ./engine -count=1` 通过（251.499s / 209.568s / 21.997s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例技能发现不读取进程 DEEPZORA_HOME（2026-12-19）

- `internal/skill/skill.go` 的 OS home 约定目录条件改为先判断 `skipHomeConventions` 再调用 `config.IsolatedHomeDir()`，嵌入实例（`SkipUserHomeConventions=true`）不再读取进程 `DEEPZORA_HOME` 环境变量；旧 CLI/桌面路径行为不变。
- 验证：`go test ./internal/skill -count=1`（2.104s）与 `go test ./engine -count=1`（11.456s）通过。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：能力目录缓存读取不再无条件读取全局 CacheDir（2026-12-19）

- `capability.LoadCachedToolsForSpecs` 原先先调用 `config.CacheDir()` 再在显式 `cacheDir` 存在时覆盖，导致实例路径每次都读取进程缓存环境；现仅在未提供显式目录时才回调全局 `config.CacheDir()`。
- 验证：`go test ./internal/capability ./internal/agent ./internal/boot ./engine -count=1` 通过（0.217s / 50.697s / 140.375s / 21.246s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：嵌入实例使用独立历史搜索索引（2026-12-19）

- `history.Options` 新增 `CatalogPath`；`NewIndexedSearcher` 在显式路径非空时创建私有 `indexedCatalogManager`，不再注册/复用进程全局 `processHistoryCatalog` 或读取全局 `config.CacheDir()`。新增 `IndexedSearcher.Close` 与 `historyTool.Close`，`boot.Build` 在实例模式使用 `<实例 CacheDir>/history-search/v1.sqlite` 并在控制器清理链关闭私有管理器；CLI/桌面旧路径保持共享目录。
- 新增 `TestIndexedSearcherUsesExplicitCatalogPath`（显式路径创建数据库且不在全局缓存建库）与 `TestInstanceBootUsesPrivateHistoryCatalog`（实例构建在实例缓存创建历史索引、全局 home 缓存无历史索引）。
- 验证：`go test ./internal/history ./internal/boot ./engine -count=1` 通过（53.881s / 148.414s / 26.791s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：嵌入实例统计记录不读取全局 StatsDir（2026-12-19）

- `stats` 新增 `NewRecorderWithoutCatalog(inner, dir, source)`：只写实例 JSONL 统计，不调用会与全局 `config.StatsDir()` 比较并启动共享用量投影的 `managerForUsage`；`boot.Build` 在 `opts.Paths != nil` 且启用 `StatsSource` 时使用该 recorder，CLI/桌面旧路径保持 `NewRecorder`。
- 新增 `TestNewRecorderWithoutCatalogSkipsUsageManager`：全局 home 哨兵下隔离 recorder 不创建 usage catalog manager。
- 验证：`go test ./internal/stats ./internal/boot -count=1` 通过（0.272s / 123.965s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：MCP stdio shell PATH 缓存键包含实例环境指纹（2026-12-19）

- `internal/plugin/transport_stdio.go` 的实例级 `stdioShellPATHForCache` 键原先仅含 `shell` 与 `PATH`，不同实例若 `HOME/ZDOTDIR/XDG` 等不同但 `SHELL/PATH` 相同会复用对方的登录 shell PATH 探测结果。新增 `stdioShellPATHCacheKey`：对排序后的完整环境变量切片与 shell/currentPath 计算 SHA-256 指纹作为缓存键，不再泄露原始环境内容。
- 新增 `TestStdioShellPATHCacheKeyIncludesInstanceEnvironment`：不同 `HOME` 产生不同键，环境顺序变化键稳定。
- 验证：`go test ./internal/plugin ./internal/boot -count=1` 通过（17.894s / 122.308s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：SDK 边界全局 home 哨兵隔离回归测试（2026-12-19）

- 新增 `engine/instance_global_isolation_test.go` 的 `TestEngineSessionIgnoresGlobalHomeArtifacts`：全局 `DEEPZORA_HOME` 放置哨兵配置、`.env` 凭据、`settings.json` 钩子（写入 marker 文件）、全局技能、全局命令、全局插件包与全局提示词；实例 `DataDir` 使用实例配置与实例提示词。真实 `engine.New`/`NewSession`/`Run` 后断言 provider 请求只含实例提示词、不含任何全局哨兵、全局钩子未执行、全局凭据未进入进程环境。
- 验证：`go test ./engine -count=1` 通过（11.091s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例记忆加载不读取进程实验开关环境变量（2026-12-19）

- `memory.Options` 新增 `LookupEnv`，`memory.Load` 通过它读取 `DEEPZORA_EXPERIMENT_NO_MEMORY`；`boot.Build` 在 `opts.Paths != nil` 时注入 `opts.LookupEnv`（缺省返回空字符串而不是 `os.Getenv`），嵌入实例路径不再读取宿主进程环境变量；旧 CLI/桌面路径保持 `os.Getenv` 回退。
- 新增 `TestLoadInstanceLookupEnvOverridesProcessExperimentSwitch`：进程设置实验开关时，注入空查找仍加载记忆 store，旧调用方式保持快速返回。
- 验证：`go test ./internal/memory ./internal/boot ./engine -count=1` 通过（3.143s / 129.305s / 17.590s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例内置工具默认不读取进程 SHELL（2026-12-19）

- `boot.Options` 新增 `toolLookupEnv()`：实例模式未显式提供 `LookupEnv` 时返回空字符串查找函数而不是 `nil`，`addBuiltins` 传入该值，`bash` 的登录 shell 发现不再回退 `os.Getenv("SHELL")`；显式 `LookupEnv` 保持覆盖，旧 CLI/桌面 `Paths == nil` 保持 `nil` 回退。
- 新增 `TestInstanceToolLookupEnvDefaultsToEmpty`：验证旧模式 nil、实例默认空、显式注入保留。
- 验证：`go test ./internal/boot ./engine -count=1` 通过（128.470s / 17.809s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：bash 登录 shell PATH 缓存键包含实例策略环境指纹（2026-12-19）

- `internal/tool/builtin/bash.go` 的 `bashPathCache` 键原先仅为登录 shell 路径；两个实例若 shell 相同但 secret policy 过滤的凭据环境键不同，会共享同一 PATH 探测结果。新增 `bashShellPATHCacheKey`，对 `policy.ProcessEnv()` 排序后与 shell 计算 SHA-256 指纹，按实例策略隔离；legacy `policy == nil` 保持原键。
- 新增 `TestBashShellPATHCacheKeyIncludesPolicyEnvironment`：不同凭据过滤策略生成不同键，legacy 键不变。
- 验证：`go test ./internal/tool/builtin ./internal/boot -count=1` 通过（10.500s / 121.144s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：控制器技能偏好写入绑定实例配置锁（2026-12-19）

- `Controller.SetSkillEnabled` 在实例模式（`Paths != nil`）改用 `config.LockConfigFileEdits(c.userConfigPath())`，只序列化实例配置路径的编辑事务并在锁失败时返回错误；旧 CLI/桌面路径保持 `config.LockUserConfigEdits()`。实例模式不再通过 `LockUserConfigEdits` 解析全局 `UserConfigPath()` 锁目标。
- 新增 `TestSetSkillEnabledInstanceLockDoesNotUseGlobalConfigLock`：由独立测试辅助进程持有全局配置编辑锁，断言实例 `SetSkillEnabled` 在 2 秒内完成且实例配置持久化，不等待全局锁；扩展 `skill_instance_config_test.go`。
- 验证：`go test ./internal/control -count=1` 通过（227.993s），`go test ./engine -count=1` 通过（11.678s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：写目录归属与授权持久化使用注入的宿主用户目录（2026-12-19）

- `boot.Options` 新增 `userHomeDir()`：显式注入 `LookupEnv` 时按 `HOME`/`USERPROFILE` 解析宿主用户目录；嵌入实例未注入时返回空字符串，不读取进程 `$HOME`；旧 CLI/桌面 `Paths == nil` 保持 `os.UserHomeDir()` 回退。boot 的 executor/planner `agent.Options.HomeDir`、`control.Options.UserHomeDir` 与写授权持久化均改用该值。
- `control.Options` 新增 `UserHomeDir`；`Controller.CheckWriteAccess` 使用注入值做 `~`/`${HOME}` 展开和 broad-home 判定，实例模式不再调用 `os.UserHomeDir()`；旧控制器保持回退。
- 新增 `config.PersistWorkspaceWriteAccessAt(deepzoraHome, userHome, ...)`，`boot.projectWriteAccessPersister` 传入注入的宿主用户目录，授权文件中的 `${HOME}` 相对路径不再由进程环境决定。
- 新增 `TestInstanceUserHomeDirUsesInjectedLookup`、`TestControllerUserHomeDirScopesInstanceEnvironment`、`TestPersistWorkspaceWriteAccessAtUsesExplicitUserHome`。验证：`go test ./internal/config ./internal/boot ./engine -count=1` 通过（24.536s / 130.781s / 19.647s），`go test ./internal/control -count=1` 通过（189.425s），`go test ./internal/agent -count=1` 通过（31.737s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例记忆文档导入与重载保持实例发现选项（2026-12-19）

- `instruction.ResolveOptions` 新增 `SkipUserHomeConventions`：启用时用户级指令文档的导入边界只包含 `UserDir`，不再加入宿主 OS home 的 `.deepzora/.agents/.agent/.claude` 约定目录，且 `~` 导入直接拒绝而不调用 `os.UserHomeDir()`；CLI/桌面旧路径保持原行为。
- `memory.Options`/`memory.Set` 新增并保留 `SkipUserHomeConventions` 与 `LookupEnv`；`boot.Build` 在实例模式启用跳过宿主指令约定目录；控制器 `applyWrite` 重载记忆时保留两项配置，`resolveReferencedInstructions` 使用快照中的跳过标记。
- 新增 `TestSkipUserHomeConventionsRejectsHostHomeImports`、`TestLoadInstanceSkipsHostHomeConventionImports`、`TestMemoryReloadPreservesInstanceDiscoveryOptions`、`TestInstanceBootSkipsHostInstructionConventions`。验证：`go test ./internal/instruction ./internal/memory ./internal/boot ./engine -count=1` 通过（0.113s / 4.807s / 129.233s / 17.933s），`go test ./internal/control -count=1` 通过（188.233s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例技能目录与配置指纹不再预读进程环境（2026-12-19）

- `skill.New` 在 `SkipUserHomeConventions` 且未提供显式 `HomeDir` 时不再调用 `os.UserHomeDir()`；`boot.Build` 三处技能 store 构造传入 `opts.userHomeDir()`（实例默认空值或宿主注入值），旧路径保持同值回退。
- `boot.runtimeConfigFingerprintForOptions` 在实例模式下直接使用 `opts.homeDir()`，不再先无条件调用全局 `config.DeepzoraHomeDir()` 后覆盖。
- 新增 `TestSkipUserHomeConventionsDoesNotReadProcessHome`：设置进程 `HOME` 哨兵，断言实例技能 store 不读取进程主目录且显式注入值优先。验证：`go test ./internal/skill -count=1` 通过（2.195s），`go test ./internal/boot -run 'TestInstanceRuntimeConfigFingerprintUsesInstanceCredentialNames|TestSkipUserHomeConventions' -count=1` 通过（0.590s），`go test ./internal/boot ./engine -count=1` 通过（128.864s / 17.818s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例策略禁读凭据路径不再回退全局（2026-12-19）

- `secrets.Policy` 新增 `CredentialPath`；`boot.Build` 将实例/当前 `opts.credentialsPath()` 写入策略。`runtimeForbidReadRootsForInstance` 在策略非空时只使用 `Policy.CredentialPath`，不再调用 `config.UserCredentialsPath()`；策略未设置该字段时保持空（不读取全局凭据路径，也不把全局凭据加入禁读根）；`policy == nil` 的旧兼容路径保持原有全局解析。桌面 `desktopSecretPolicy` 显式设置全局 `config.UserCredentialsPath()` 以保留桌面行为。
- 新增 `TestPolicyForbidReadRootsUsesInstanceCredentialPath`：全局 home 与实例凭据文件同时存在时，策略禁读根只包含实例凭据路径且不包含全局路径；空 `CredentialPath` 的策略不读取全局凭据路径。
- 验证：`go test ./internal/boot -run 'TestPolicyForbidReadRootsUsesInstanceCredentialPath|TestInstanceForbidReadRootsIgnoresGlobalHostSecretPaths|TestRuntimeForbidReadRoots' -count=1` 与 `go test ./internal/secrets -count=1` 通过（9.836s）；桌面秘密相关测试通过（4.077s）；`go test ./internal/boot ./engine -count=1` 通过（129.907s / 17.920s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例配置环境变量展开绑定实例查找函数（2026-12-19）

- `config.Config` 新增 `SetExpansionLookup`/`ExpansionLookup`，`PluginEntry` 携带同一展开查找；`${VAR}` 展开（`Config.expandVars`、`PluginEntry.ExpandedPlugin`、MCP 决策与技能自定义路径）不再强制优先读取进程环境。`setExpansionEnv` 与插件包合并同步查找字段；未设置查找的 CLI/桌面旧配置保持 `scopedEnvLookup` 行为。
- `engine.buildEngineConfig` 将实例查找（`Options.LookupEnv` → `DataDir/.env` → 兼容进程环境）写入配置快照；`boot.resolveBuildSelection` 实例模式加载显式配置时使用 `opts.LookupEnv`（缺省空查找）而不读取宿主环境。
- 新增 `TestSetExpansionLookupScopesPluginAndSkillExpansion` 与 `TestEngineConfigExpansionUsesInjectedLookup`：进程设置宿主哨兵时，配置插件 URL/头和技能路径使用注入值；引擎无 `LookupEnv` 时优先使用实例 `.env` 值而非宿主进程值；旧配置仍读取进程环境。
- `Config.expandSandboxPath` 在绑定实例查找时同样使用注入展开函数，沙箱 `workspace_root`/`allow_write`/`forbid_read` 中的 `${VAR}` 不再读取宿主进程环境；未设置查找的旧配置保持进程环境展开。扩展 `TestSetExpansionLookupScopesPluginAndSkillExpansion` 验证 `AllowWriteRoots` 与 `ForbidReadRootsForRoot` 使用注入值、旧配置使用进程值。
- 验证：`go test ./internal/config -count=1` 通过（14.328s），`go test ./internal/boot ./engine -count=1` 通过（130.877s / 18.426s）；此前 `go test ./internal/config ./internal/boot ./engine -count=1`（26.324s / 132.245s / 21.027s）与 `go test ./internal/control -count=1`（189.977s）通过。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例技能自定义路径的 `~` 未注入时失败关闭（2026-12-19）

- `skill.resolveCustomPaths` 在 `homeDir` 为空时跳过 `~` / `~/...` 自定义路径，不再把 `~` 误解析为工作区相对路径或读取进程主目录；显式注入 `HomeDir` 时仍正常展开 `~`，普通相对路径保持工作区相对解析。
- 扩展 `TestSkipUserHomeConventionsDoesNotReadProcessHome`：实例未注入 home 时 `~/skills` 被跳过、`relative-skills` 保留为工作区路径；注入 `HomeDir` 时 `~/skills` 展开到注入目录。
- 验证：`go test ./internal/skill -count=1` 通过（2.149s），`go test ./internal/boot -run 'TestInstance|TestEffect' -count=1` 通过（39.239s），`go test ./internal/boot ./engine -count=1` 通过（129.133s / 18.022s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例宿主设置展开统一使用注入查找（2026-12-19）

- 新增 `Config.expandHostVars`：实例配置绑定展开查找时使用注入查找，旧配置回退进程环境；`expandSandboxPath`、`NetworkProxySpec`（proxy URL/NoProxy/Server/Username/Password）与程序可写根判定 `writableRoots` 统一使用该入口，不再在实例模式读取宿主进程环境。
- 扩展 `TestSetExpansionLookupScopesPluginAndSkillExpansion`：验证 `writableRoots` 与 `NetworkProxySpec().Password` 使用注入值、不含宿主哨兵，旧配置仍使用进程环境。
- 验证：`go test ./internal/config -count=1` 通过（13.441s），`go test ./internal/boot ./engine -count=1` 通过（129.392s / 18.065s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：无配置快照的实例启动绑定实例 `.env` 展开（2026-12-19）

- `boot.Options.expansionLookup()` 为无 `ConfigSnapshot` 的实例启动构建 `${VAR}` 展开查找：优先 `Options.LookupEnv`，其次读取实例 `Paths.CredentialsPath` 的 `.env`，不读取宿主进程环境；实例 `.env` 存在但不可读时返回错误。`resolveBuildSelection` 加载显式实例配置后使用该查找。
- 扩展 `TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed`：实例配置技能路径含 `${WP04_BOOT_EXPAND}` 且宿主环境设置哨兵时，验证实例 `.env` 值正确展开并发现对应技能；随后验证注入 `LookupEnv` 覆盖实例 `.env` 且不读取宿主环境。
- 验证：`go test ./internal/boot -run TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed -count=1 -v` 通过（0.969s），`go test ./internal/boot ./engine -count=1` 通过（128.326s / 17.663s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：插件包技能根去重使用实例展开查找（2026-12-19）

- `Config.stringSliceContainsPath` 改为配置方法：实例绑定展开查找时用 `expandVars` 展开已有技能路径，不再调用进程 `ExpandVars`；无法在无宿主 home 时解析的 `~/` 路径跳过比较而不读取 `os.UserHomeDir()` 或误判为工作区路径。旧配置保持原有进程环境展开。
- 新增 `TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup`：进程设置宿主哨兵时，已有 `${WP04_PLUGIN_ROOT_TOKEN}` 技能路径按注入值判定不与插件根重复并追加插件技能根；实例查找下的 `~/plugins/skills` 不会吞掉插件根或读取宿主 home。
- 验证：`go test ./internal/config -run TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup -count=1 -v` 通过；`go test ./internal/config -count=1` 通过（13.396s），`go test ./internal/boot ./engine -count=1` 通过（128.646s / 17.987s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：内置 grep 的 Git 忽略规则使用注入环境查找（2026-12-19）

- `walkIgnorer` 与 `grepTool` 新增 `lookupEnv`，由 `Workspace.LookupEnv` 传入。`globalExcludesFile`、`gitConfigPaths`、`gitConfigExcludesFile` 与 `expandHomeWith` 读取 `XDG_CONFIG_HOME`/`GIT_CONFIG_GLOBAL`/`HOME` 时优先使用注入查找；实例未注入时返回空而不读取宿主进程环境或宿主全局 git 配置，旧 CLI/桌面保持原进程环境行为。
- 新增 `TestWalkIgnorerUsesInjectedGitConfigEnvironment`：进程设置 `GIT_CONFIG_GLOBAL` 指向宿主排除文件时，旧 walkIgnorer 忽略目标文件；注入空查找的实例 walkIgnorer 不忽略宿主配置中的目标。
- 验证：`go test ./internal/tool/builtin -run TestWalkIgnorerUsesInjectedGitConfigEnvironment -count=1 -v` 通过；`go test ./internal/tool/builtin -count=1` 通过（10.702s），`go test ./internal/boot ./engine -count=1` 通过（128.006s / 18.209s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：SessionDataGuard 提示路径使用注入环境查找（2026-12-19）

- 新增 `builtin.NewSessionDataGuardWithEnv(stateRoot, allowRoots, lookupEnv)`，`sessionHintNeedlesWithEnv`/`sessionHintBases` 在注入查找非 nil 时只从 `HOME`/`USERPROFILE`/`XDG_CONFIG_HOME`/`APPDATA` 派生提示缩写，不再调用 `os.UserHomeDir()`/`os.UserConfigDir()`；旧 `NewSessionDataGuard` 保持原行为。`boot.Build` 实例使用 `opts.toolLookupEnv()` 构造 guard。
- 新增 `TestSessionGuardHintPathsUseInjectedLookup`：验证旧 guard 生成 `~/.deepzora/...` 提示，空注入 guard 不生成宿主 home 缩写，注入 `HOME` 的 guard 按注入值生成缩写。
- 验证：`go test ./internal/tool/builtin -run TestSessionGuardHintPathsUseInjectedLookup -count=1 -v` 通过；`go test ./internal/tool/builtin -count=1` 通过（9.412s），`go test ./internal/boot ./engine -count=1` 通过（129.143s / 17.712s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：环境探测的 home 展开与脱敏使用注入环境查找（2026-12-19）

- `environment.ProbeOptions` 新增 `LookupEnv`；`expandHome`、`redactHome`、`normalizedDenyRoots` 与探针指纹按注入查找解析 `HOME`/`USERPROFILE`，注入查找非 nil 且为空时不再读取宿主 home。新增 `FormatSectionWithLookup`，`boot.Build` 环境探测与渲染传入 `opts.toolLookupEnv()`；旧 `FormatSection`/无注入调用保持原行为。
- 新增 `TestProbeHomeUsesInjectedEnvironmentLookup`：验证旧格式把宿主 home 缩写为 `~`，实例空查找不脱敏也不把 `~` 展开为宿主路径，注入 home 后按注入值展开/脱敏。
- 验证：`go test ./internal/environment -run TestProbeHomeUsesInjectedEnvironmentLookup -count=1 -v` 通过；`go test ./internal/environment -count=1` 通过（3.265s），`go test ./internal/boot ./engine -count=1` 通过（128.257s / 16.591s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：环境探测内存缓存按实例 SnapshotDir 隔离（2026-12-19）

- `environment.RunProbesWithOptions` 保留持久化快照指纹不变，但进程内探测缓存/in-flight 请求的键新增 `SnapshotDir` 前缀（`probeCacheKey`）。两个实例配置不同缓存目录时不再共享进程级探测结果；未配置 SnapshotDir 的旧调用保持原键。
- 新增 `TestProbeMemoryCacheIsScopedToSnapshotDir`：实例 A 在 TTL 内命中自身内存缓存（工具更新后仍返回旧结果），实例 B 使用不同 SnapshotDir 会重新探测并观察到新版本，不共享 A 的缓存。
- 验证：`go test ./internal/environment -run TestProbeMemoryCacheIsScopedToSnapshotDir -count=1 -v` 通过；`go test ./internal/environment -count=1` 通过（3.183s），`go test ./internal/boot ./engine -count=1` 通过（129.453s / 17.973s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：部分 InstancePaths 不再回退全局目录（2026-12-19）

- `boot.Options` 与 `control.Controller` 的路径辅助函数在 `Paths != nil` 时直接返回实例字段（即使为空），不再因为单个字段为空而回退到全局 `config.DeepzoraHomeDir()`/`CacheDir()`/`SessionDir()`/`StatsDir()`/`MemoryUserDir()`/`ArchiveDir()`/`UserCredentialsPath()`/`UserConfigPath()` 或 `DeepzoraManagedConfigPaths()`；`managedConfigPaths` 在实例缺少 `ConfigPath` 时返回空。`InstancePaths.MissingReasoningWarnStateDir` 在 `StateDir` 为空时返回空串。
- 新增 `TestPartialInstancePathsDoNotFallBackToGlobal`（boot 与 control 各一）：在设置全局 `DEEPZORA_HOME` 哨兵时，空 `InstancePaths` 的所有路径辅助均返回空且 legacy `Paths == nil` 仍保持全局行为；新增 `TestPartialInstancePathsMissingWarnStateDirFailsClosed`。
- 验证：`go test ./internal/config ./internal/boot ./engine -count=1` 通过（25.027s / 133.972s / 20.351s），`go test ./internal/control -count=1` 通过（189.750s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：跳过宿主技能约定时不再回退全局 Deepzora home（2026-12-19）

- `skill.New` 在 `SkipUserHomeConventions` 为 true 且未提供 `DeepzoraHomeDir`/`HomeDir` 时保持 `deepzoraHomeDir` 为空，不再回退调用 `config.DeepzoraHomeDir()`；旧模式与显式 home 路径保持原行为。
- 扩展 `TestSkipUserHomeConventionsDoesNotReadProcessHome`：设置 `DEEPZORA_HOME` 哨兵，验证实例 bare store 的 `deepzoraHomeDir` 为空且不等于全局 home。
- 验证：`go test ./internal/skill -count=1` 通过（2.262s），`go test ./internal/boot -run 'TestInstance|TestEffect' -count=1` 通过（39.097s），`go test ./internal/boot ./engine -count=1` 通过（128.976s / 17.732s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例子代理写目录 home 回退失败关闭（2026-12-19）

- `agent.Options` 新增 `DisableUserHomeFallback`；`Agent.homeDir()` 在实例模式且未提供 `HomeDir` 时返回空字符串，不再调用 `os.UserHomeDir()`。`SubagentRunnerOptions` 新增 `HomeDir`/`StateRoot`/`DisableUserHomeFallback` 并由 `subagentOptions` 统一传递到子代理，boot 的 executor、planner 与 subagent runner 在实例模式传入 `opts.userHomeDir()`、`opts.memoryDir()` 与关闭回退标记。
- 新增 `TestDisableUserHomeFallbackKeepsInstanceHomeEmpty`：验证关闭回退的 agent 不读进程 home、legacy agent 仍回退 `os.UserHomeDir()`、SubagentRunner 子选项保留关闭标记与空 HomeDir。
- 验证：`go test ./internal/agent -run TestDisableUserHomeFallbackKeepsInstanceHomeEmpty -count=1 -v` 通过；`go test ./internal/agent ./engine -count=1` 通过（36.411s / 15.594s），`go test ./internal/boot -count=1` 通过（122.232s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：部分实例 home 的写授权/MCP 通知/运行计划失败关闭（2026-12-19）

- `projectWriteAccessPersister`、`rememberPermissionRuleAt` 去掉空 home 时回退全局 `config.DeepzoraHomeDir()`；legacy 调用仍传入全局 home，部分实例（`Paths != nil` 且 `HomeDir` 为空）在 `ProjectGrantStore` 因空路径报错，不写全局授权文件。
- `emitProjectMCPDecisionNotice` 不再在空 home 时回退 `DefaultMCPActivationStore()`；`MCPActivationPath("")` 返回空串（不再生成 cwd 相对路径），`MCPActivationStore` 写入/加锁在空路径时报错。
- `finalizeBuildResult` 与 `planForPreflight` 不再在空 home 时回退全局 home 构建运行图，部分实例跳过全局插件包状态。
- 新增 `TestPartialInstanceHomeHelpersFailClosed`、`TestProjectMCPDecisionNoticeIgnoresGlobalActivationOnPartialInstance` 与 `TestMCPActivationPathEmptyHomeFailsClosed`。
- 验证：`go test ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（27.785s / 208.201s / 23.637s / 248.113s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：插件包状态存储空 home 失败关闭（2026-12-19）

- `pluginpkg.StatePath` 在去掉空白后的 home 为空时返回空串，不再生成 cwd 相对路径 `plugin-packages.json`；`LoadState` 与 `SaveState` 空路径返回 `errPluginStateUnavailable`，`Upsert`/`SetEnabled`/`Remove`/`LoadInstalled` 随之失败关闭，部分实例不会读到工作目录中的同名文件或写全局状态。
- 新增 `TestStatePathEmptyHomeFailsClosed`：验证空 home 的 `StatePath` 为空、读取/保存/更新/启停返回 unavailable、`LoadInstalled` 返回空列表与告警。
- 验证：`go test ./internal/pluginpkg ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（1.361s / 23.776s / 211.235s / 24.607s / 253.072s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：插件 Host 与动态 MCP 能力缓存限定实例目录（2026-12-19）

- `plugin.Host` 新增 `cacheDirScoped` 标记：`NewHostWithProfileAndCacheDir` 显式绑定实例缓存目录（即使为空也返回空，不再回退 `config.CacheDir()`）；`NewHost`/`NewHostWithProfile` 保持 legacy 全局缓存语义。
- `capability.LoadCachedToolsForSpecs` 在调用方显式传入空缓存目录时直接返回空缓存结果，不再回退进程全局缓存；未传参数时保留 legacy 行为。
- 修复 `MCPCapabilityRuntime.UpsertServer` 读取缓存工具时未传入实例缓存目录的问题（改为 `cachedToolsForSpec(spec, r.hostProfile(), r.host.CacheDir())`），热添加/更新 MCP 服务不再读取宿主全局缓存。
- 新增/扩展 `TestSchemaCacheAndStartupStatsUseInjectedCacheDir`、`TestLoadCachedToolsForSpecsUsesExplicitCacheDir`、`TestMCPCapabilityRuntimeUpsertServerUsesHostCacheDir`。
- 验证：`go test ./internal/plugin ./internal/capability ./internal/agent ./engine ./internal/boot ./internal/control -count=1` 通过（26.009s / 0.243s / 63.686s / 27.562s / 220.725s / 260.586s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例钩子加载空 home 失败关闭（2026-12-19）

- `hook.LoadOptions` 新增 `FailClosedGlobalHome`：`DeepzoraHomeDir` 为空时不再回退全局 `config.DeepzoraHomeDir()` 或 `os.UserHomeDir()`；`Load`、`Inspect` 跳过全局 settings/插件钩子，项目钩子审批经空路径 `ProjectProgramStore` 失败关闭。
- boot 在 `hook.Load` 与 `newBootHookRunner` 的 `PendingProjectHooks` 均传入 `opts.Paths != nil`。
- 新增 `TestFailClosedGlobalHomeSkipsProcessGlobalHooks`：验证 fail-closed 加载/检查不读取全局 settings，legacy 调用保持原全局回退。
- 验证：`go test ./internal/hook ./internal/boot ./engine ./internal/control -count=1` 通过（0.652s / 210.146s / 22.651s / 251.181s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例 install_source 路径与配置写入绑定实例（2026-12-19）

- `installsource.Options` 新增 `Instance`、`DeepzoraHomeDir`、`GlobalConfigPath`：实例模式下不再回退 `os.Getwd`/`os.UserHomeDir`/`config.DeepzoraHomeDir()`/`config.UserConfigPath()`（空值失败关闭），`configPath("global")` 使用显式实例配置路径，`repairPluginModelRefs` 改用同一路径。boot 为 `opts.Paths != nil` 的实例传入 `HomeDir`/`DeepzoraHomeDir`/`GlobalConfigPath`。
- 新增 `config.EditConfigFileScope` 与 `EditConfigFileScopeWithoutCredentials`：实例自定义配置路径按 `RenderScopeUser` 写入，避免被当作 project delta 丢弃用户配置项；实例 `install_source` 的读取/编辑改用无凭据变体，不加载宿主 `.env` 到进程环境。
- 控制器 `SetSkillEnabled` 实例分支改为 `SaveToScope(..., RenderScopeUser)`。
- 新增 `TestInstanceInstallScopesGlobalSkillAndConfigToInstancePaths`、`TestInstanceInstallWritesGlobalMCPToInstanceConfig`、`TestPartialInstanceInstallDoesNotFallBackToGlobalConfig`。
- `Config.ExpandVars` 导出为配置绑定查找展开方法；`install_source` 实例模式加载配置后绑定 `Options.LookupEnv`（boot 传入 `opts.expansionLookup()`），解析已注册技能根时不再调用进程级 `config.ExpandVars`。
- 验证：`go test ./internal/installsource ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（2.522s / 24.461s / 215.752s / 25.021s / 256.842s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例技能路径规范化不读取宿主环境（2026-12-19）

- `skill.Store` 在 `SkipUserHomeConventions` 模式下使用本地 `canonicalSkillPathNoHost` 计算排除路径、插件技能根与发现根的比较键，不调用 `config.CanonicalSkillPath` 中的 `${VAR}`/`~` 进程环境展开；`normalizePluginPaths` 接受绑定规范化函数。legacy store 保持原行为。
- 扩展 `TestSkipUserHomeConventionsDoesNotReadProcessHome`：实例 store 的 `${WP04_SKILL_PLUGIN_ENV}` 插件根不被宿主环境展开，legacy store 仍正常展开。
- 验证：`go test ./internal/skill ./internal/boot ./engine ./internal/control -count=1` 通过（2.341s / 211.489s / 23.232s / 251.775s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例历史搜索缺少缓存目录时失败关闭（2026-12-19）

- `history.Options` 新增 `RequirePrivateCatalog`：当其为 true 且 `CatalogPath` 为空时，`NewIndexedSearcher` 返回带初始化错误的实例，不再回退到 `processHistoryCatalog`；`Search`/`Around` 返回错误，`IndexStatus` 为 `unavailable`，`Close` 安全返回。
- boot 在 `opts.Paths != nil` 时启用该标记；实例缓存目录为空时不再构造 cwd 相对的 `history-search/v1.sqlite`，而是失败关闭。
- 新增 `TestIndexedSearcherRequiresPrivateCatalogWithoutPath`。
- 验证：`go test ./internal/history ./internal/boot ./engine ./internal/control -count=1` 通过（66.889s / 227.604s / 32.290s / 272.306s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：无 home 实例创建全局技能失败关闭（2026-12-19）

- `skill.Store.globalSkillsRoot` 在 `DeepzoraHomeDir` 与 `HomeDir` 均为空时返回空串；`CreateWithContent` 返回明确错误，不再写入相对 cwd 的 `.deepzora/skills`。显式实例 home 仍写入 `<DeepzoraHomeDir>/skills`。
- 扩展 `TestSkipUserHomeConventionsDoesNotReadProcessHome` 覆盖 bare 实例拒绝与显式实例 home 正确创建。
- 验证：`go test ./internal/skill ./internal/boot ./engine ./internal/control -count=1` 通过（2.313s / 207.191s / 22.660s / 248.931s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：boot 动态 MCP 插件规格携带实例 BaseEnv（2026-12-19）

- `PluginSpecOptions` 新增 `BaseEnv`；boot 创建选项时填入实例 `secretPolicy.ProcessEnv()`，`pluginSpecFromEntryWithOptions` 将副本写入 `plugin.Spec.BaseEnv`，因此 `install_source` 的 `ConnectMCP` 回调等动态连接路径也使用实例过滤后的子进程环境与按实例隔离的 stdio shell PATH 探测，而不再走 legacy 进程环境。
- 新增 `TestPluginSpecsCarryBaseEnv`，验证 BaseEnv 传递与切片拷贝隔离。
- 验证：`go test ./internal/boot ./engine ./internal/control ./internal/installsource -count=1` 通过（210.586s / 23.356s / 253.170s / 8.032s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：install_source 实例 MCP 条目绑定实例变量展开（2026-12-19）

- `config.PluginEntry.WithExpansionLookup` 返回绑定显式变量查找的副本；`install_source` 的 `mcpEntryAction` 在实例模式下把条目绑定到 `Options.LookupEnv`（空时返回空值），因此 `ConnectMCP` 动态连接展开 `${VAR}` 时使用实例查找而非宿主进程环境，落盘配置仍保留原始占位。
- 扩展 `TestInstanceInstallWritesGlobalMCPToInstanceConfig`：宿主环境与实例查找值不同时，连接回调展开为实例值，保存的配置保留 `${WP04_INSTALL_TOKEN}` 原始占位。
- 验证：`go test ./internal/installsource ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（1.971s / 23.004s / 210.569s / 24.470s / 253.109s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：控制器直接 MCP spec 携带实例 BaseEnv（2026-12-19）

- 抽出 `configureControllerMCPSpec` 统一应用控制器直接连接/重连 spec 的 LaunchManager、ConfigSource、默认超时、`BaseEnv` 与 MCP 隔离策略；boot 的 `MCPConfigureSpec` 回调调用该函数。`ConnectConfiguredMCPServer`、`RegisterMCPServerOnDemand` 等控制器动态路径不再以空 `BaseEnv` 回退宿主进程环境或全局 stdio shell PATH 探测。
- 新增 `TestControllerMCPSpecCarriesBaseEnv`，验证 BaseEnv 复制与切片隔离。
- 验证：`go test ./internal/boot ./engine ./internal/control -count=1` 通过（209.067s / 23.591s / 251.710s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：boot 装配期 git 子进程使用实例 secrets 策略（2026-12-19）

- boot 在填充实例 `secretPolicy` 后立即将策略写入装配上下文（`secrets.WithPolicy(ctx, secretPolicy)`），随后执行 `workspaceRepo`；实例启动期 `gitcmd.Open` 等 git 探测子进程因此使用实例过滤环境，而不再依赖进程级 legacy 策略。
- 验证：`go test ./internal/boot ./engine ./internal/control -count=1` 通过（209.237s / 23.393s / 252.121s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：boot 钩子运行器绑定实例 secrets 策略（2026-12-19）

- `hook.RuntimeOptions` 新增 `ProcessEnv func() []string`；`hookRuntimeEnv` 优先使用绑定环境，缺省回退上下文策略或 legacy 进程环境。
- boot 的 `newBootHookRunner`/`newHookRunner` 将实例 `secretPolicy.ProcessEnv` 写入运行器，`SessionStart`/`SessionEnd`/`StopResult` 等以 `context.Background()` 触发的钩子子进程同样使用实例过滤环境；legacy `NewCommandHookRunner` 保持原行为。
- 扩展 `TestHookProcessEnvUsesInstancePolicyFromContext` 覆盖绑定环境与 legacy 回退。
- 验证：`go test ./internal/hook ./internal/boot ./engine ./internal/control -count=1` 通过（0.656s / 206.900s / 22.237s / 248.165s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：控制器直接入口附加实例 secrets 策略（2026-12-19）

- `RunTurnWithRaw` 与 `RunSubagentProfile` 入口统一执行 `ctx = secrets.WithPolicy(ctx, c.secretPolicy)`，使 headless 同步回合和直接子代理调用的工具、钩子、MCP/git 子进程使用实例过滤环境，而不再依赖调用方上下文。
- 新增 `TestRunSubagentProfileAttachesSecretPolicy` 验证子代理 runner 上下文携带实例策略。
- 验证：`go test ./internal/control ./engine -count=1` 通过（195.814s / 17.528s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：维护回合上下文附加实例 secrets 策略（2026-12-19）

- `beginMaintenance` 在创建维护上下文前对父上下文执行 `secrets.WithPolicy(parent, c.secretPolicy)`，使 `Compact`、`SummarizeFrom/UpTo` 等直接维护入口及其触发的模型/扩展/子进程使用实例策略。
- 验证：`go test ./internal/control ./engine -count=1` 通过（194.260s / 17.614s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：环境探测命令解析使用注入 PATH（2026-12-19）

- `environment.lookPathInLookup` 在 `ProbeOptions.LookupEnv` 非 nil 时按注入的 `PATH`（Windows 含 `PATHEXT`）解析探针可执行文件，不再调用宿主进程 `exec.LookPath`；`LookupEnv` 为 nil 的 legacy 调用保持原行为。
- 新增 `TestLookPathUsesInjectedPath`，验证实例 PATH 解析且不命中宿主 PATH，legacy 仍命中宿主 PATH。
- 验证：`go test ./internal/environment ./internal/boot ./engine ./internal/control -count=1` 通过（1.773s / 207.025s / 23.160s / 249.969s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：LSP 语言服务器解析使用实例环境 PATH（2026-12-19）

- `lsp.Manager.resolveServerCommand` 在注入 `processEnv` 时通过 `resolveCommandEnv`/`lookPathInEnv` 按实例 `PATH`（Windows 含 `PATHEXT`）解析 ServerSpec 命令与 Fallbacks，并校验可执行文件；legacy `NewManager` 保持 `exec.LookPath`。
- 新增 `TestManagerResolvesServerCommandThroughInjectedEnv`，验证实例 PATH 命中、不命中宿主 PATH，legacy 保持宿主 PATH。
- 验证：`go test ./internal/lsp ./internal/boot ./engine ./internal/control -count=1` 通过（0.141s / 208.274s / 22.869s / 250.574s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：内置 grep 的 ripgrep 解析使用注入 PATH（2026-12-19）

- 新增 `builtin.ResolveSearchWithEnv` 与 `lookPathForSearch`；boot 调用 `ResolveSearchWithEnv(..., opts.toolLookupEnv())`。实例注入查找非 nil 时仅按实例 `PATH`（Windows 含 `PATHEXT`）解析 `rg`，空 PATH 不会命中宿主 `rg`，engine=rg 时回退 native scanner。
- legacy `ResolveSearch` 保持 `exec.LookPath`。
- 新增 `TestResolveSearchWithEnvUsesInjectedPath`。
- 验证：`go test ./internal/tool/builtin ./internal/boot ./engine ./internal/control -count=1` 通过（17.138s / 207.117s / 22.803s / 249.746s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：bash 登录 shell 解析使用注入 PATH（2026-12-19）

- `loginShellWithEnv` 对裸 shell 名改用 `lookPathWithEnvLookup`，按注入的 `PATH`（Windows 含 `PATHEXT`）解析可执行文件；注入查找非 nil 时不命中宿主 PATH，legacy `loginShell()` 保持 `exec.LookPath`。
- 扩展 `TestLoginShellLookupUsesInjectedPath`，验证实例 PATH 命中与空 PATH 不读取宿主 PATH。
- 验证：`go test ./internal/tool/builtin ./internal/boot ./engine ./internal/control -count=1` 通过（14.441s / 210.488s / 23.298s / 252.624s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：PDF 提取工具解析使用实例环境 PATH（2026-12-19）

- `extractPDFTextDefaultEnv` 在传入实例 `processEnv` 时通过 `lookPathInProcessEnv` 按该环境 `PATH`（Windows 含 `PATHEXT`）解析 `pdftotext` 与 Python（新增 `findPythonWithLookup`），不再调用宿主 `exec.LookPath`。
- legacy `extractPDFTextDefault`/`findPython` 保持原行为。
- 新增 `TestPDFExtractionResolvesToolThroughInstanceEnv`，验证实例环境选择实例脚本、nil 环境选择宿主脚本。
- 验证：`go test ./internal/control ./engine -count=1` 通过（196.527s / 17.399s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：Linux 剪贴板工具解析使用实例环境 PATH（2026-12-19）

- `saveLinuxClipboardImageInRoot` 在 `processEnv` 非 nil 时通过 `lookPathInProcessEnv` 按实例环境 `PATH` 解析 `wl-paste`/`xclip`，不再调用宿主 `lookClipboardTool`；`processEnv` 为 nil 的 legacy/测试路径保持原行为。
- 验证：`go test ./internal/control -run 'TestClipboardToolUsesInstanceEnv|TestSaveClipboard' -count=1 -v` 通过；`go test ./internal/control ./engine -count=1` 通过（195.149s / 17.655s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：技能监听 helper 子进程绑定实例环境（2026-12-19）

- `skillwatch.Options` 新增 `ProcessEnv func() []string`；`helperStarter` 在未注入 `HelperCommand` 时通过 `defaultHelperCommandWithEnv` 使用绑定环境（`helperProcessEnv` 复制实例环境并追加 helper 标记），nil 保持 `os.Environ()` legacy 行为。Windows/强制 helper 后端均使用同一 starter。
- boot `buildSkillWatchService` 将实例 `secretPolicy.ProcessEnv` 传入创建选项；共享宿主服务仍由调用方负责。
- 新增 `TestHelperProcessEnvUsesInjectedEnvironment`。
- 验证：`go test ./internal/skill/... ./internal/boot ./engine ./internal/control -count=1` 通过（7.607s / 7.201s / 205.702s / 22.000s / 247.850s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：配置技能路径变更使用实例展开查找（2026-12-19）

- 新增 `Config.canonicalSkillPath`：实例配置绑定 `expansionLookup` 时使用 `c.expandVars` 展开 `${VAR}`，对无法用宿主 home 解析的 `~` 路径返回空并跳过比较；legacy 配置保持 `CanonicalSkillPath`。
- `AddSkillPath`、`RemoveSkillPath`、`RestoreSkillPath`、`ExcludeSkillPath`、`SetSkillPathEnabled`、`removeExcludedSkillPath` 与 `addPluginSkillRoot` 统一使用该方法，实例配置路径增删不再读取宿主环境或主目录。
- 新增 `TestSkillPathMutationsUseInstanceExpansionLookup`。
- 验证：`go test ./internal/config ./internal/installsource ./internal/skill ./internal/boot ./engine ./internal/control -count=1` 通过（21.543s / 3.038s / 4.618s / 209.761s / 23.564s / 252.797s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：插件包技能根去重候选路径使用实例查找（2026-12-19）

- `Config.stringSliceContainsPath` 实例分支现在把候选路径也交给 `Config.canonicalSkillPath`，不再用包级 `CanonicalSkillPath`/`ExpandVars` 读取宿主进程环境与 OS home；无法解析的 `~` 路径仅做原始字符串比较。
- 扩展 `TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup`：候选 `${VAR}` 按实例查找命中，宿主进程哨兵路径不会被误判为重复。
- 验证：`go test ./internal/config ./internal/installsource ./internal/skill ./internal/boot ./engine ./internal/control -count=1` 通过（22.461s / 2.817s / 4.218s / 211.285s / 23.967s / 253.390s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例 ConfigSnapshot 绑定实例展开查找（2026-12-19）

- `resolveBuildSelection` 在 `Paths != nil` 时，即使调用方已提供 `ConfigSnapshot` 也会检查 `ExpansionLookup()`；未绑定时绑定 `opts.expansionLookup()`，调用方已绑定的查找保持不变。
- 避免 `boot` 实例快照中插件/沙箱等 `${VAR}` 在未绑定时回退宿主进程环境。
- 新增 `TestInstanceConfigSnapshotBindsInstanceExpansionLookup`。
- 验证：`go test ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（33.335s / 212.058s / 25.778s / 254.839s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：重建保留宿主秘密路径保护（2026-12-19）

- 新增 `Controller.HostSecretPaths()` 返回实例 `secrets.Policy.HostSecretPaths` 副本；`boot.inheritRuntimeLimits` 在重建时把旧控制器的宿主秘密路径合并进 `opts.HostSecretPaths`（重复由 boot 建策略时去重），避免宿主只提供配置派生选项时丢失团队槽/Bot 凭据等读保护。
- 扩展 `TestInheritRuntimeLimitsPreservesExplicitEmptyAndLookup` 断言 `HostSecretPaths` 被继承。
- 验证：`go test ./internal/control ./internal/boot ./engine -count=1` 通过（252.503s / 208.335s / 22.253s）。记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：Windows shell 候选发现使用注入环境（2026-12-19）

- 新增 `windowsEnvValue(processEnv, key)` 与 `windowsPowerShellCandidatesWithEnv`/`windowsStandardGitRootsWithEnv`；`buildShellSnapshotWithEnv` 在 Windows 分支用注入环境构造 PowerShell 候选与 Git 标准安装根，不再读取宿主 `ProgramFiles`/`LOCALAPPDATA`/`SystemRoot`/`ProgramData`/`USERPROFILE`。
- 旧 `windowsPowerShellCandidates`/`windowsStandardGitRoots`/`windowsBashCandidateSources` 包装保持 nil 回退兼容；新增 `TestWindowsShellCandidatesUseInjectedEnvironment` 验证注入值生效且宿主哨兵不进入候选。
- 验证：`go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestShell|TestWindows' -count=1` 通过（0.429s）；`go test ./internal/boot ./engine -count=1` 通过（127.938s / 17.259s）；`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/sandbox` 通过（仅编译证明）。
- 记录见 [evidence/session-env-isolation.md](evidence/session-env-isolation.md)。

## 已完成：实例 shell 查找使用注入 PATH（2026-12-19）

- 新增 `lookPathInProcessEnv(goos, file, processEnv)` 与 `shellExecutableFile`：按注入环境的 `PATH`（Windows 另按 `PATHEXT`）解析可执行文件，不调用宿主 `exec.LookPath`。
- `buildShellSnapshotWithEnv` 在 `processEnv != nil` 时把 `snap.lookPath` 替换为注入查找，并传入 Windows bash/git 候选发现与 PowerShell 候选；空注入 `PATH` 直接返回 `ErrNotFound`，不再命中宿主 PATH。
- 新增 `TestShellLookPathUsesInjectedPath`：注入目录中的 `pwsh.exe`/`bash` 可解析，空注入 PATH 不回退宿主 PATH。
- 验证：`go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestShellLookPathUsesInjectedPath|TestShell|TestWindows' -count=1` 通过（0.328s）；`go test ./internal/boot ./engine -count=1` 通过（129.534s / 17.398s）；Windows 交叉编译通过（仅编译证明）。

## 已完成：直接 shell 入口绑定实例 secrets 策略环境（2026-12-19）

- `Controller.runShell`（用户 `!` 命令 / `RunShellForTab`）调用 `shellrun.RunForeground` 时传入 `Env: c.secretPolicy.ProcessEnv()`，子进程不再因 `cmd.Env == nil` 继承宿主完整环境；实例凭据键与 `filter_subprocess_env` 规则生效，legacy nil 策略保持原进程环境。
- 新增 `TestRunShellUsesInstanceSecretPolicyEnv`（Unix）：宿主与实例哨兵变量在实例策略下均被过滤，输出为空。
- 验证：`go test ./internal/control -run 'TestRunShellUsesInstanceSecretPolicyEnv|TestRunShell_EmitsEvents|TestSubmit_BangPrefix' -count=1` 通过（0.712s）；`go test ./internal/control ./internal/boot ./engine -count=1` 通过（252.887s / 210.996s / 23.669s）。

## 已完成：Windows 树杀子进程复用实例环境（2026-12-19）

- `internal/control/shell_kill_windows.go` 的 `setShellKillTree` 启动 `taskkill` 时设置 `kill.Env = cmd.Env`；父命令已绑定实例策略环境时，取消实例 PDF 提取等子进程不会再让 `taskkill` 继承宿主进程环境（legacy `cmd.Env == nil` 保持原行为）。
- 验证：`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/control` 通过（仅编译）；`go test ./internal/control -run 'TestRunShellUsesInstanceSecretPolicyEnv' -count=1` 通过（0.658s）。Windows 实际取消行为未在本机运行验证。

## 已完成：部分实例路径命令根失败关闭（2026-12-19）

- `CommandRootsForRootWithPaths` 实例分支条件从 `paths != nil && HomeDir != ""` 改为任意 `paths != nil`；`HomeDir` 缺失时跳过插件包命令与 `<HomeDir>/commands`，只保留工作区约定目录，不再落入全局插件包/宿主配置/支持目录分支。
- 扩展 `TestCommandRootsForInstanceIsolateGlobalHome`：`&InstancePaths{}` 返回根中无全局路径、无插件命令，仅含工作区 `.deepzora/commands`。
- 验证：`go test ./internal/config -run 'TestCommandRootsForInstanceIsolateGlobalHome|TestCommandDirsWithoutPluginState' -count=1` 通过（0.422s）；`go test ./internal/config ./internal/boot ./internal/control ./engine -count=1` 通过（19.327s / 209.021s / 251.647s / 24.484s）。

## 已完成：空白实例根路径失败关闭（2026-12-19）

- `NewInstancePaths` 对空或纯空白 root 返回空 `InstancePaths{}`，不再经 `filepath.Clean("")` 得到 `.` 并在宿主当前目录下生成相对配置/会话/凭据路径。
- 新增 `TestNewInstancePathsBlankRootFailsClosed`。
- 验证：`go test ./internal/config -run 'TestPartialInstancePathsMissingWarnStateDirFailsClosed|TestNewInstancePathsBlankRootFailsClosed' -count=1` 通过（0.571s）；`go test ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（19.273s / 206.754s / 23.623s / 250.237s）。

## 已完成：hook 解释器解析使用实例环境（2026-12-19）

- `sandbox` 导出 `LookPathWithEnv` 与 `ResolveExplicitBashWithEnv`；`hook.spawnShellCommand` 在 `RuntimeOptions.ProcessEnv` 非 nil 时按实例环境解析 POSIX `sh`/`bash`、PowerShell（`ResolveShellWithEnv`）与 Windows 默认 shell，不再通过宿主 PATH/全局 shell 缓存；空注入 PATH 返回错误失败关闭。
- Windows hook 默认 Bash 通过 `resolveWindowsHookBashWithEnv`/`discoverWindowsHookBashWithEnv` 使用实例环境，legacy nil 环境保留原缓存/全局行为。
- 新增 `TestHookShellResolutionUsesInjectedEnvironment`：注入临时 `bash` 命中并输出标记，空注入 PATH 不回退宿主 bash。
- 验证：`go test ./internal/hook ./internal/boot ./engine -count=1` 通过（0.728s / 129.710s / 18.046s）；`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook ./internal/sandbox` 通过（仅编译，未在 Windows 运行）。

## 已完成：hook exec 模式命令与 Windows 兼容分支使用实例环境（2026-12-19）

- `spawnExecCommand` 在 `RuntimeOptions.ProcessEnv` 非 nil 时通过 `sandbox.LookPathWithEnv` 解析裸命令（含路径命令同样检查可执行），不再让 `exec.CommandContext` 按宿主 PATH 查找；Windows POSIX-shell 兼容分支改用 `resolveWindowsHookBashWithEnv`。
- 扩展 `TestHookShellResolutionUsesInjectedEnvironment`：实例 PATH 中的 `instance-hook-tool` 被 exec 模式解析并执行，空 PATH 不回退宿主 exec PATH。
- 验证：`go test ./internal/hook -count=1` 通过（1.278s）；`go test ./internal/hook ./internal/boot ./engine -count=1` 通过（0.862s / 130.921s / 18.155s）；Windows `hook` 交叉编译通过（仅编译）。

## 已完成：Windows hook 批处理路径 cmd.exe 使用实例环境（2026-12-19）

- 新增 `windowsBatchCommandWithEnv`/`windowsBatchArgvCommandWithEnv`/`windowsCmdShellCommandWithEnv` 与 `newWindowsBatchCommandWithEnv`；`spawnExecCommand`、shell auto 与 `cmd` 分支传入 `RuntimeOptions.ProcessEnv`，`cmd.exe` 通过 `sandbox.LookPathWithEnv` 解析，空注入环境不再回退宿主 PATH；旧包装保持 nil 兼容。
- 验证：`go test ./internal/hook -count=1` 通过（1.276s）；`go test ./internal/hook ./internal/boot ./engine -count=1` 通过（0.782s / 127.769s / 17.831s）；`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook` 通过（仅编译，未在 Windows 运行批处理用例）。

## 已完成：hook CheckRuntime 使用实例环境（2026-12-19）

- `CheckRuntime` 在 `RuntimeOptions.ProcessEnv` 非 nil 时改用 `resolveWindowsHookBashWithEnv` 解析 Windows Bash 依赖，不再检查宿主全局缓存；legacy nil 环境保持原行为。
- 验证：`go test ./internal/hook -count=1` 通过（1.230s）；`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook` 通过（仅编译）。

## 已完成：相对实例根路径失败关闭（2026-12-19）

- `NewInstancePaths` 对非绝对 root 返回空 `InstancePaths{}`，符合“所有字段均为绝对路径”契约，避免相对路径随宿主 cwd 漂移；空/空白根保持失败关闭。
- 扩展 `TestNewInstancePathsBlankRootFailsClosed` 覆盖 `relative/instance`。
- 验证：`go test ./internal/config -run 'TestNewInstancePathsBlankRootFailsClosed|TestPartialInstancePathsMissingWarnStateDirFailsClosed' -count=1` 通过（0.459s）；`go test ./internal/config ./internal/boot ./engine -count=1` 通过（18.459s / 129.770s / 18.679s）。

## 已完成：RunShell 实例回退不使用全局 shell 缓存（2026-12-19）

- `Controller.runShell` 在 `c.shell.Path == ""` 且控制器带实例路径时改用 `sandbox.ResolveShellWithEnv(..., c.secretPolicy.ProcessEnv)`，不再读取全局 shell inventory 缓存；legacy 控制器保持 `ResolveShell` 回退。
- 验证：`go test ./internal/control -run 'TestRunShellUsesInstanceSecretPolicyEnv|TestRunShell_EmitsEvents' -count=1` 通过（0.782s）；`go test ./internal/control -count=1` 通过（189.288s）。

## 已完成：部分实例空 home 的 bot-channels 路径失败关闭（2026-12-19）

- 新增 `botChannelsDir(home)`：空/空白 home 返回空；`boot.build` 仅在非空时调用 `InstallBotChannelCredentials` 与 `secretPolicy.AddHostSecretPaths`，避免 `filepath.Join("", "bot-channels")` 生成依赖宿主 cwd 的相对凭据目录/秘密路径。
- 新增 `TestPartialInstanceBotChannelsFailClosed`。
- 验证：`go test ./internal/boot -run 'TestPartialInstanceBotChannelsFailClosed|TestPartialInstancePathsDoNotFallBackToGlobal|TestPartialInstanceHomeHelpersFailClosed' -count=1` 通过（0.730s）；`go test ./internal/boot ./engine -count=1` 通过（130.892s / 17.807s）。

## 已完成：实例启动不预热全局输出风格目录（2026-12-19）

- `boot.build` 不再无条件调用 `outputstyle.Dirs()`（会读宿主 `DEEPZORA_HOME`/OS home）；`opts.Paths != nil` 时直接调用 `DirsForRoot(root, opts.homeDir())`，legacy 才调用 `Dirs()`。
- 验证：`go test ./internal/boot -run 'TestInstanceBootScopesPromptStyleAndMCPActivation|TestDirsForRootUsesExplicitInstanceAndWorkspace|TestPartialInstance' -count=1` 通过（0.766s）；`go test ./internal/boot ./engine -count=1` 通过（128.378s / 16.694s）。

## 已完成：实例 ConfigSnapshot 晚追加插件同步展开查找（2026-12-19）

- `resolveBuildSelection` 在 `Paths != nil` 且已有 `ExpansionLookup` 时也重新调用 `SetExpansionLookup(lookup)`，确保调用方绑定查找后追加的 `PluginEntry` 同样同步实例查找，不回落宿主 env。
- 扩展 `TestInstanceConfigSnapshotBindsInstanceExpansionLookup`：已绑定查找后追加的插件按调用方查找展开。
- 验证：`go test ./internal/boot -run 'TestInstanceConfigSnapshotBindsInstanceExpansionLookup|TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed' -count=1` 通过（0.818s）；`go test ./internal/boot ./engine -count=1` 通过（134.335s / 17.938s）。

## 已完成：实例控制器重载配置绑定展开查找（2026-12-19）

- `control.Options` 新增 `ExpansionLookup`，boot 传入 `cfg.ExpansionLookup()`；实例控制器 `ConfigSnapshot == nil` 时 `commandConfig`/`skillPreferenceConfig` 载入实例配置后调用 `SetExpansionLookup`，避免 MCP/插件条目展开回退宿主 env。
- 扩展 `TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig`：实例配置 URL `${WP04_CONTROL_EXPAND_URL}` 按注入查找展开而非宿主哨兵。
- 验证：`go test ./internal/control -run 'TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig' -count=1` 通过（0.797s）；`go test ./internal/control ./internal/boot ./engine -count=1` 通过（224.301s / 193.187s / 22.280s）。

## 已完成：引擎 SDK 通用展开不回落宿主进程环境（2026-12-19）

- `engine.buildEngineConfig` 拆分两条查找：`credentialLookup` 保留 `Provider.APIKeyEnv` 的文档化回退（`Options.LookupEnv` → `DataDir/.env` → 宿主进程 env）；`expansionLookup` 只读取 `Options.LookupEnv` 与实例 `DataDir/.env`，绑定到 `Config.SetExpansionLookup`，避免未注入查找时插件 URL/Headers 与技能路径从宿主 env 展开。
- 新增 `TestEngineConfigExpansionNeverFallsBackToHostProcessEnv`：宿主哨兵不进入插件 URL/Authorization/技能路径，同时验证 Provider 凭据仍按文档从宿主 env 解析。
- 验证：`go test ./engine -run 'TestEngineConfigExpansion|TestEngineLoadsExplicitConfigFile|TestEngineAutoLoadsDataDirConfig' -count=1` 通过（2.635s）；`go test ./engine ./internal/boot -count=1` 通过（17.041s / 157.243s）。

## 已完成：插件 Host 安装缓存写入遵循实例缓存作用域（2026-12-19）

- `plugin.Host.InstallAndConnectWithLifecycle` 连接成功后改用 `SaveCachedSchemaForProfileAt(h.CacheDir(), h.Profile(), ...)` 写入 schema 缓存；实例 Host 不再通过 `SaveCachedSchema` 写进程全局缓存，空实例缓存目录失败关闭（`cachePathForProfileAt` 返回空时跳过写入），旧 CLI/legacy Host 仍按 `h.CacheDir()` 回退全局缓存。
- 新增 `TestScopedHostInstallWritesOnlyInstanceSchemaCache`：真实本地 HTTP MCP 夹具经实例 Host 安装后，实例缓存含 `greet` 工具、全局缓存无写入；空缓存 Host 仍能连接但同样不写全局。
- 验证：`go test ./internal/plugin -run 'TestSchemaCacheAndStartupStatsUseInjectedCacheDir|TestScopedHostInstallWritesOnlyInstanceSchemaCache' -count=1` 通过（0.799s）；`go test ./internal/plugin ./internal/boot ./engine -count=1` 通过（36.801s / 190.729s / 17.886s）。

## 已完成：实例配置 Provider 凭据按实例查找解析并冻结（2026-12-19）

- 新增 `Config.FreezeProviderCredentialsWithLookup(lookup)`：对尚未冻结且未由调用方固定凭据的 Provider，按注入 lookup 解析 `api_key_env`（已由 SDK 等调用方固定的 key 保留），随后标记冻结，绝不访问进程全局凭据库。
- `resolveBuildSelection` 在实例 `ConfigSnapshot` 绑定实例展开查找后调用该冻结方法，使实例启动不会在 `FreezeProviderCredentials` 经 `ProviderEntry.APIKey()` 读取宿主全局 `~/.deepzora/.env`，并从实例 `LookupEnv`/`.env` 取得凭据。
- 新增 `TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly`：仅宿主全局 `.env` 有密钥时实例认证保持缺失（不读全局）；写入实例 `.env` 后认证就绪。
- 验证：`go test ./internal/boot -run 'TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly|TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed|TestInstanceConfigSnapshotBindsInstanceExpansionLookup' -count=1` 通过（3.192s）；`go test ./internal/config ./internal/boot ./engine ./internal/control -count=1` 通过（46.353s / 338.667s / 42.305s / 357.560s）。

## 已完成：冻结 Provider 凭据源标签不回查全局凭据库（2026-12-19）

- `ProviderEntry.APIKeySourceLabel` 在 `credentialsFrozen` 时直接返回冻结结果：缺失凭据返回空标签，已解析凭据返回冻结来源标签；不再调用 `ResolveCredentialForRootGlobalFirst` 读取宿主全局 `.env`。
- 新增 `TestFrozenProviderAPIKeySourceLabelIgnoresGlobalCredentialStore`：全局 `.env` 存在哨兵密钥时，实例冻结缺失条目标签为空且不泄漏全局来源；按实例查找解析的条目标签非空且非全局来源。
- 验证：`go test ./internal/config -run 'TestFrozenProviderAPIKeySourceLabelIgnoresGlobalCredentialStore' -count=1` 通过（0.573s）；`go test ./internal/boot -run 'TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly' -count=1` 通过（0.740s）；`go test ./internal/config ./internal/boot ./engine -count=1` 通过（26.864s / 124.268s / 20.923s）。

## 已完成：Windows WSL 别名判断使用注入环境（2026-12-19）

- `sandbox` 新增 `isWindowsWSLBashWithEnv(path, goos, processEnv)`；`buildShellSnapshotWithEnv` 与 Windows Bash 候选过滤在注入环境非 nil 时按注入 `SystemRoot`/`windir` 判定 WSL/WindowsApps 别名，不再读取宿主 env；legacy 包装 `isWindowsWSLBash` 保留原回退。
- 新增 `TestWindowsWSLClassificationUsesInjectedEnvironment`：注入 `SystemRoot` 时不把宿主 `SystemRoot` 下 `System32\bash.exe` 误判、能识别注入根下 WSL launcher 并继续排除 WindowsApps 别名。
- 验证：`go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestWindowsWSLClassificationUsesInjectedEnvironment|TestShellLookPathUsesInjectedPath' -count=1` 通过（0.515s）；`CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/sandbox` 通过（仅编译，未在 Windows 运行）；`go test ./internal/sandbox ./internal/hook ./internal/tool/builtin ./internal/boot ./engine -count=1` 中 `hook`/`tool/builtin`/`boot`/`engine` 通过（1.572s / 16.035s / 127.101s / 17.276s），`sandbox` 全量仅既有 `TestSeatbeltCoversSubmoduleGitDirsByPattern` 本机 `mavis-trash` OSStatus -5000/-2700 环境失败。

## 已完成：实例 install_source 无注入 home 时 `~` 路径失败关闭（2026-12-19）

- `installSourceTool.resolvePath` 在实例未注入用户 home 时对 `~` / `~/...` / `~\...` 返回空路径，不再经 `filepath.Join("", ...)` 落到工作区相对目录。
- `preparePluginSource` 对空解析路径返回 `ErrSourceUnreadable`；`resolveRegisteredSkillRoot` 跳过空路径。
- 新增 `TestInstanceInstallTildePathWithoutHomeFailsClosed`：工作区存在同名诱饵文件时，实例请求 `~/secret.md` 不会解析到工作区或安装技能。
- 验证：`go test ./internal/installsource -run 'TestInstanceInstallTildePathWithoutHomeFailsClosed|TestInstanceInstall|TestPartialInstanceInstall' -count=1` 通过（0.551s）；`go test ./internal/installsource -count=1` 通过（1.558s）；`go test ./internal/boot -run 'TestInstance|TestPartialInstance|TestPluginSpecs' -count=1` 通过（0.913s）。

## 已完成：能力诊断显式 home 限定用户指令发现（2026-12-19）

- `capdiag.Collect` 在显式提供 `Options.DeepzoraHomeDir` 时把该目录传给 `collectInstructions` 作为用户指令根，不再使用进程全局 `config.MemoryUserDir()` 读取宿主 `DEEPZORA.md`；未显式提供时保持原全局状态根与 `HomeDir/.deepzora` 回退。
- 新增 `TestCollectExplicitDeepzoraHomeScopesUserInstructions`：宿主全局 `DEEPZORA_HOME` 与实例 home 各有 `DEEPZORA.md` 时，报告只包含实例指令文档且路径不含全局哨兵 home。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesUserInstructions|TestMergeRuntimeHostHonorsServerFilter' -count=1` 通过（1.142s）；`go test ./internal/capdiag -count=1` 通过（0.550s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（1.096s）。

## 已完成：能力诊断显式 home 限定命令发现（2026-12-19）

- `capdiag.Collect` 在显式提供 `DeepzoraHomeDir` 时通过 `config.CommandRootsForRootWithPaths(root, &InstancePaths{HomeDir: home})` 发现命令根，只包含显式 home 的命令与插件包命令以及工作区约定目录；未显式提供时保持 `CommandDirsForRoot` 旧行为。
- 新增 `TestCollectExplicitDeepzoraHomeScopesCommands`：宿主全局 `DEEPZORA_HOME/commands` 与宿主 `~/.claude/commands` 存在哨兵命令时，显式 home 诊断只报告显式 home 下命令。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesCommands|TestCollectExplicitDeepzoraHomeScopesUserInstructions|TestPluginPackageCommandsAreReported|TestCollect' -count=1` 通过（0.630s）；`go test ./internal/capdiag -count=1` 通过（0.401s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.790s）。

## 已完成：部分实例技能写入不回退注入用户 home（2026-12-19）

- `skill.Store.globalSkillsRoot()` 在 `skipHomeConventions` 且 `DeepzoraHomeDir` 为空时返回空，不再通过 `HomeDir/.deepzora/skills` 回退写入宿主用户 home；显式 `DeepzoraHomeDir` 的实例仍正常写入实例技能目录。
- 扩展 `TestSkipUserHomeConventionsDoesNotReadProcessHome`：实例 store 仅有注入 `HomeDir` 而无 `DeepzoraHomeDir` 时拒绝创建全局技能，且不产生 `partialHome/.deepzora/skills`。
- 验证：`go test ./internal/skill -run 'TestSkipUserHomeConventions' -count=1` 通过（0.558s）；`go test ./internal/skill -count=1` 通过（3.239s）；`go test ./internal/boot -run 'TestInstance|TestPartialInstance' -count=1` 通过（1.259s）。

## 已完成：显式 home 配置加载与能力诊断接线（2026-12-19）

- `config` 新增 `LoadForRootReadOnlyAt(root, deepzoraHome)`：读取显式 home 的 `config.toml`、工作区 `deepzora.toml` 与显式 home 插件包，不加载进程凭据库、`.env` 凭据或宿主插件包，并跳过全局 last-known-good 回退；同时抽出 `loadProjectDotEnvForExpansionExcept` 以避免显式 home 分支比较全局凭据路径。
- `capdiag.Collect` 在显式 `Options.DeepzoraHomeDir` 时使用该加载器；全局默认行为保持 `LoadForRootReadOnly`。
- 新增 `TestCollectExplicitDeepzoraHomeScopesConfigLoading`：宿主全局配置中的 MCP 哨兵不进入显式 home 报告，显式 home 配置中的 MCP 被正确报告。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfigLoading|TestCollect' -count=1` 通过（0.676s）；`go test ./internal/config ./internal/capdiag -count=1` 通过（15.690s / 0.486s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（1.112s）。

## 已完成：能力诊断仅 HomeDir 时限定用户指令与激活存储（2026-12-19）

- `capdiag.Collect` 在显式提供 `HomeDir` 时同样将计算得到的 `home/.deepzora` 传给 `collectInstructions`，不再读取进程全局 `MemoryUserDir()`；`enabledMCPNames` 仅在未提供显式 home 时构造默认全局 `MCPActivationStore`。
- 新增 `TestCollectExplicitHomeScopesUserInstructions`：仅传 `HomeDir` 且全局 `DEEPZORA_HOME` 存在哨兵指令时，报告只包含派生 home 的指令文档。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitHomeScopesUserInstructions|TestCollectExplicitDeepzoraHomeScopes|TestCollect' -count=1` 通过（0.682s）；`go test ./internal/capdiag -count=1` 通过（0.423s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.868s）。

## 已完成：实例子进程环境构造不预读全局 ProcessEnv（2026-12-19）

- 修正 bash 登录 shell PATH 探针、PDF 文本提取、PowerShell/sandbox 探针、darwin/linux 通知与 `gitcmd.envFromContext` 中“先赋值 `secrets.ProcessEnv()` 再被实例策略覆盖”的模式；有实例 `processEnv`/策略/`RuntimeOptions.ProcessEnv` 时不再调用全局打包函数，legacy nil 路径保留原全局回退。
- 验证：`go test ./internal/tool/builtin ./internal/notify ./internal/gitcmd -count=1` 通过（15.209s / 0.598s / 31.812s）；`go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestWindowsWSLClassificationUsesInjectedEnvironment|TestShellLookPathUsesInjectedPath' -count=1` 通过（0.102s）；`go test ./internal/control -run 'TestPDF|TestRunShell' -count=1` 通过（1.369s）；`sandbox` 全量仅既有 `TestSeatbeltCoversSubmoduleGitDirsByPattern` 本机 `mavis-trash` OSStatus -5000/-2700 环境失败。

## 已完成：技能监听辅助进程环境不预读宿主 os.Environ（2026-12-19）

- `skillwatch.helperProcessEnv` 在注入 `processEnv` 时直接复制实例环境并追加 helper 标记，不再先调用 `os.Environ()` 再覆盖；legacy nil 保持宿主环境回退。
- 验证：`go test ./internal/skill/skillwatch -count=1` 通过（7.533s）；`go test ./internal/skill -count=1` 通过（5.403s）；`go test ./internal/boot -run 'TestInstance' -count=1` 通过（1.103s）。

## 已完成：能力诊断显式 home 跳过宿主约定技能目录（2026-12-19）

- `skill.DiagnosticStore` 新增可选 `skipUserHome` 参数并传入 `skill.Options.SkipUserHomeConventions`；`capdiag` 在显式 `DeepzoraHomeDir` 时启用，只扫描显式 home 技能根、自定义/插件根与工作区约定，不再读取宿主 `HomeDir/.claude`、`.agents`、`.deepzora` 约定技能目录；默认 CLI 诊断保持旧行为。
- 新增 `TestCollectExplicitDeepzoraHomeScopesConventionSkills`，验证宿主 `~/.claude/skills` 哨兵技能不进入显式 home 报告、显式 home `skills/` 中的技能被报告。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopes|TestCollectExplicitHomeScopes|TestCollect' -count=1` 通过（0.656s）；`go test ./internal/skill -run 'TestSkipUserHomeConventions|TestDiagnostic' -count=1` 通过（0.455s）；`go test ./internal/capdiag ./internal/skill -count=1` 通过（0.807s / 2.802s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.814s）。

## 已完成：显式 home 指令导入拒绝宿主 `~` 展开（2026-12-19）

- `capdiag.collectInstructions` 在显式 `DeepzoraHomeDir`/`HomeDir` 时向 `memory.Load` 传入 `SkipUserHomeConventions: true` 与空 `LookupEnv`，工作区指令中的 `@~/...` 不再按宿主 OS home 展开，也不读取进程 `DEEPZORA_EXPERIMENT_NO_MEMORY` 开关；默认 CLI 诊断保持旧行为。
- 新增 `TestCollectExplicitHomeRejectsTildeInstructionImports`，验证显式 home 诊断返回 `instruction.import_outside_source` 且未导入宿主 `secret.md`。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitHomeRejectsTildeInstructionImports|TestCollectExplicit|TestCollect' -count=1` 通过（0.695s）；`go test ./internal/capdiag -count=1` 通过（0.429s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.838s）。

## 已完成：显式 home 的 MCP 配置来源路径隔离（2026-12-19）

- `config` 新增 `MCPConfigPathForEntryAt(root, deepzoraHome, entry)`：显式 Deepzora home 下 `user_config` 与默认回退来源均解析到 `<deepzoraHome>/config.toml`，不遍历全局 `userConfigCandidatePaths()`、不调用 `UserConfigPath()`；旧 `MCPConfigPathForEntry` 委托该函数保持原行为。
- `capdiag.collectMCP` 使用新函数传入 `deepzoraHome`；扩展 `TestCollectExplicitDeepzoraHomeScopesConfigLoading` 断言显式 home MCP 来源路径不含宿主全局 home。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfigLoading' -count=1` 通过（0.581s）；`go test ./internal/config -run 'TestMCPConfig|TestConfig' -count=1` 通过（0.455s）；`go test ./internal/config ./internal/capdiag -count=1` 通过（15.121s / 0.703s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.810s）。

## 已完成：显式 home 配置 `${VAR}` 展开绑定实例 `.env`（2026-12-19）

- `LoadForRootReadOnlyAt` 读取显式 home `.env` 并绑定 `Config.SetExpansionLookup`，不再使用 legacy `scopedEnvLookup` 读取宿主进程 env；其他配置字段、技能路径与插件条目的 `${VAR}` 展开均使用该显式 home `.env`，legacy `LoadForRootReadOnly` 保持原行为。
- 新增 `TestCollectExplicitDeepzoraHomeScopesConfigExpansion`：宿主 env 哨兵不进入显式 home 诊断的技能根展开，显式 home `.env` 值生效。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfigExpansion|TestCollectExplicitDeepzoraHomeScopesConfigLoading' -count=1` 通过（0.577s）；`go test ./internal/config ./internal/capdiag -count=1` 通过（15.180s / 0.427s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.822s）。

## 已完成：显式 home 配置加载不预读全局凭据路径（2026-12-19）

- `config.loadForRoot` 在 `userConfigPath` 显式分支直接由配置所在目录构造 `.env` 路径，只在 legacy 分支调用 `UserCredentialsPath()`；`LoadForRootReadOnlyAt` 不再通过进程全局 `DEEPZORA_HOME` 解析路径。
- 验证：`go test ./internal/config -run 'TestConfig|TestMCPConfig' -count=1` 通过（0.577s）；`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfig' -count=1` 通过（0.471s）。

## 已完成：显式 home 的 MCP 来源 fallback 不扫描全局用户配置（2026-12-19）

- `MCPConfigPathForEntryAt` 的 TOML fallback 改用 `pluginTOMLSourcePathForRootAt`：显式 home 时只扫描项目 `deepzora.toml` 与 `<deepzoraHome>/config.toml`，并使用 `LoadForEditWithoutCredentials`；不再遍历全局 `userConfigCandidatePaths()` 或调用 `LoadForEdit`；legacy 路径保持原行为。
- 新增 `TestMCPConfigPathForEntryAtUsesExplicitHomeFallback`：全局与显式 home 配置存在同名 MCP 条目时返回显式 home 配置路径。
- 验证：`go test ./internal/config -run 'TestMCPConfigPathForEntryAtUsesExplicitHomeFallback|TestMCPConfig|TestConfig' -count=1` 通过（0.577s）；`go test ./internal/config ./internal/capdiag -count=1` 通过（15.341s / 0.766s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.890s）。

## 已完成：显式 home 诊断不读取宿主 OS home（2026-12-19）

- `capdiag.Collect` 与 `displayPath` 仅在 legacy（`HomeDir`、`DeepzoraHomeDir` 均为空）时回退 `os.UserHomeDir()`；显式 `DeepzoraHomeDir` 且未传 `HomeDir` 时保持 home 为空，技能自定义 `~/...` 路径按实例跳过约定规则失败关闭，不在显式 home 报告中泄露宿主 home 展开结果。
- 新增 `TestCollectExplicitDeepzoraHomeDoesNotReadHostHome`。
- 验证：`go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeDoesNotReadHostHome|TestCollectExplicit' -count=1` 通过（0.615s）；`go test ./internal/capdiag -count=1` 通过（0.398s）；`go test ./desktop -run 'TestCapabilityDiagnostics' -count=1` 通过（0.793s）。

## 引擎依赖图实例路径审计（2026-12-19）

- 以 `go list -deps ./engine` 列出全部引擎依赖包，逐包检索全局配置/缓存/统计/凭据读取、`os.Getenv`/`os.LookupEnv`/`os.Environ`/`os.UserHomeDir`/`ExpandVars` 与全局 `secrets.ProcessEnv`，并人工核对实例分支与 legacy 分支。
- 确认实例分支已覆盖：配置快照与 `.env` 展开、模型能力与凭据冻结、MCP 激活/缓存/启动统计、历史私有索引、统计 JSONL 无 catalog、记忆/指令/技能/输出风格/钩子/写授权/模块解析、`install_source` 实例路径、插件 `BaseEnv` 与 shell PATH、sandbox/hook/PDF/clipboard/LSP/git 子进程环境、共享 Host 视图按控制器准入/启用过滤。
- 剩余读取均为以下类别，不属于新增实例状态泄漏：legacy 兼容包装或 CLI/桌面宿主入口（如 `config/paths.go`、`config.ResolveCredentialForRoot`、`config.CanonicalSkillPath`、非 `At` 的 plugin cache/stats 包装、`stats.NewRecorder`、`boot.AgentPresetDirs`、`control` 的 `paths == nil` 分支）；`secrets.Policy.ProcessEnv()` 以宿主进程环境为基线后按实例策略过滤（实例凭据键不互串）；扩展 sidecar `runtimeEnv` 文档化的 full-trust `os.Environ()` 例外；宿主级安全 denylist（`confine.sensitiveReadPath`/`protected_dirs_darwin`/seatbelt 宿主缓存目录）；仅 CLI/桌面调用的宿主 UI 或插件中心环境读取（`i18n.DetectLanguage`、`plugincatalog.location`、telemetry）。
- 仍未解决：进程级 `secrets.Masker()` 注册表仍为全局共享；上述 legacy 兼容入口在宿主模式保留旧行为；Windows/Linux 运行与非宿主平台验收未完成。

## 宿主安全 denylist 实例 home 注入（2026-12-20）

- `secrets.Policy` 新增 `UserHomeDir` 与 `HostHomeInjected`：`boot.Build` 以 `opts.userHomeDir()` 写入并标记注入，实例（`Paths != nil`）未注入 home 时为空而不是读取进程环境；legacy CLI/桌面策略（未标记注入）保留 `os.UserHomeDir` 回退。
- `internal/tool/builtin/confine.go` 的敏感路径检查改为 `sensitiveReadPathWithPolicy`：注入 home 非空时按该 home 的 `.ssh` 判断（并解析符号链接 home 的物理路径）；注入 home 为空时失败关闭，拒绝任何 `.ssh` 路径段，不再探测进程环境；legacy nil/未注入策略保持原行为。`confineReadWithPolicy` 在 `ProtectSensitiveFiles` 下使用策略化检查。
- `protected_dirs_darwin.go` 改为按 home 构造受保护目录表并新增 `isProtectedDirFor(abs, policy)`：注入 home 时按实例 home 的 Music/Pictures/Movies/Library 剪枝，注入空 home 不剪枝且不读进程 home；legacy 保留原映射。`glob` 与 `gitignore` walk 传入实例 `secretPolicy`，`workspace.skipWalkDir` 保留 legacy 包装并新增 `skipWalkDirFor`。
- 验证：新增 `TestBootInjectedHomeControlsSensitiveFileDenylist`（`internal/boot/denylist_home_test.go`，真实 Boot + `LookupEnv HOME` + 用户配置 `[secrets] protect_sensitive_files=true` + mock provider 调 `read_file` 读取注入 home `.ssh/id_rsa`，确认工具结果不把密钥内容带到下一次模型请求）；新增 `TestSensitiveReadPathsUseInjectedPolicyHome`（实例 home `.ssh` 拒绝、项目 `.ssh` 允许、注入空 home 失败关闭）与 `TestProtectedDirsUseInjectedPolicyHome`（实例 home 四个受保护目录剪枝、项目 Music 不误剪、空 home 不读进程 home、legacy 策略不采用任意注入 home）；`go build ./...`、`go test ./internal/secrets ./internal/tool/builtin -count=1`（12.746s / 11.233s）、`go test ./internal/boot -run TestBootInjectedHomeControlsSensitiveFileDenylist -count=1`（1.375s）与 `go test ./engine -count=1`（9.527s）通过。
- 继续注入 sandbox 宿主缓存目录（2026-12-20）：`sandbox.Spec` 新增 `HostHomeDir`/`HostHomeInjected`，`boot.Build` 的 `bashSpec` 使用 `opts.userHomeDir()` 注入；macOS `hostWriteDirsForSpec` 与 Linux `hostWriteDirCandidatesForSpec` 按注入 home 生成 `Library/Caches/.cache/.npm/.cargo/go`（Linux 不含 `Library/Caches`）等缓存允许目录，注入空 home 不读取进程 env 且不添加缓存目录，`MinimalWrites` 仍排除宿主缓存；legacy `Spec{}`/`HostWritableDirs()` 保持进程 home 行为。新增 `TestHostWriteDirsUseInjectedHome`（darwin 注入目录存在、空 home 不泄漏进程缓存、MinimalWrites 排除注入缓存）与 `TestLinuxHostWriteDirCandidatesUseInjectedHome`（Linux 源码交叉编译通过）。`go test ./internal/sandbox -run 'TestHostWriteDirsUseInjectedHome|TestWriteAllowDirs|TestMinimalWrites|TestSeatbeltProfile' -count=1`、`GOOS=linux GOARCH=arm64 go test -c ./internal/sandbox`、`go build ./...`、`go test ./engine -count=1` 通过。
- 项目程序摘要可写根一致性（2026-12-20）：`Config.newProjectProgram` 与 `workspaceFilesNamedWithRoots` 使用 `c.writableRoots(ws)`（含注入 home 缓存），providers/browser/LSP 的待审批程序摘要不再通过 legacy `hostWritableDirs()` 读取进程 home；公共 `NewProjectProgram`/`workspaceFilesNamed` 保留 legacy 包装（`newSingleProgram` 传 nil words 不触及缓存根）。新增 `TestProjectProgramFilesUseInjectedHostCaches`：注入 home 缓存中的程序文件进入摘要，进程 home 缓存文件不进入，legacy 公共函数保持原行为；`go test ./internal/config -run 'TestProjectProgramFilesUseInjectedHostCaches|TestWritableRootsUseInjectedHostHome|TestSetExpansionLookupScopesPluginAndSkillExpansion' -count=1`、`go build ./...`、`go test ./engine -count=1` 与 windows/linux 交叉编译通过。
- 配置可写根一致性（2026-12-20）：`Config.hostWritableDirs` 在绑定 `expansionLookup` 时调用新的 `sandbox.HostWritableDirsForSpec(Spec{HostHomeInjected: true, HostHomeDir: hostHomeFromLookup(lookup)})`，`writableRoots`（项目程序可写路径校验）按实例注入 home 的缓存目录判断而不是进程 home；空注入 home 不添加宿主缓存；`sandbox` 导出 `HostWritableDirsForSpec`（darwin/linux/windows），legacy `hostWritableDirs()` 包装保留给无配置上下文的 `workspaceFilesNamed`。新增 `TestWritableRootsUseInjectedHostHome`（注入 home 缓存进入可写根、进程 home 不泄漏、空 lookup 无宿主缓存）；`go test ./internal/config -run 'TestWritableRootsUseInjectedHostHome|TestSetExpansionLookupScopesPluginAndSkillExpansion' -count=1`、`go build ./...`、`go test ./engine -count=1` 与 windows/linux 交叉编译通过。
- 注入缓存目录钉扎（2026-12-20）：新增 `planWriteRootsWithPinned` 与 `injectedHostWritePins`（按首次规划的解析路径记录，后续解析路径变化即拒绝），darwin/linux 在 `HostHomeInjected` 且 home 非空时把缓存目录标记为 pinned extras；legacy `hostWritePins` 保持原进程级映射。新增 `TestPlanRefusesInjectedHostCacheWhoseEntryBecameALink`：首次允许注入缓存，缓存目录被替换为指向 `Library/LaunchAgents` 的符号链接后下一次规划拒绝该缓存。仍在限制：注入 home 的钉扎表进程内只增不删（按不同注入 home 缓存路径数量增长）；宿主未注入 home 时 macOS 受保护目录不剪枝（失败关闭为不读进程环境）；`HostWritableDirs()` legacy 入口仍按进程 home。

## 项目钩子待审批程序摘要使用实例可写根（2026-12-20）

- 新增 `config.NewProjectProgramWithRoots` 与 `(*Config).ProgramWritableRoots(ws)`：按实例配置的可写根（workspace、临时目录、注入 home 缓存、sandbox `allow_write`）计算项目程序摘要，legacy `NewProjectProgram` 包装保持原行为。
- `hook.LoadOptions` 新增 `WritableRoots`；`PendingProjectHooks`、`ApproveProjectHooks`、`ApproveProjectHooksAs`、`ProjectHooksProgramWithWritableRoots` 与内部加载/批准路径统一传递 roots，`ProjectHooksProgram` 保留 legacy 包装。项目钩子引用的实例缓存/allow_write 脚本文件现在进入待审批摘要，文件变化会使批准失效。
- `boot.Build` 的项目钩子加载与 `newBootHookRunner` 待审批提示传入 `cfg.ProgramWritableRoots(root)`；CLI `trust` 与 `hook list/status`、`capdiag` 钩子检查注入同一 roots；桌面 `HooksSettings`/`SaveHooksSettingsForRoot`/`TrustProjectHooksForRoot` 与 `trySubagentHookRunner` 使用配置 roots，避免批准摘要与 Boot 实际计算不一致。
- 测试：新增 `TestProjectHooksProgramUsesInjectedWritableRoots`（legacy roots 跳过注入缓存脚本、注入 roots 纳入摘要、批准后可加载、legacy roots 不认可、修改脚本后拒绝）与真实 Boot 集成 `TestBootHookProgramUsesInstanceWritableRoots`（用户配置 `[sandbox] allow_write` 指向 fake 缓存，批准后 Boot 不报待审批，脚本修改后 Boot 重新发出待审批提示）。
- 验证：`go test ./internal/hook -count=1`、`go test ./internal/boot -run TestBootHookProgramUsesInstanceWritableRoots -count=1`、`go test ./desktop -run 'TestHooks|TestTrustProjectHooks|TestHook|TestTrySubagent' -count=1`、`go test ./internal/cli -run 'TestTrust|TestPendingProjectPrograms' -count=1`、`go test ./internal/config -run 'TestProjectProgram|TestSetExpansionLookup|TestWritableRoots' -count=1` 通过。

## 密钥边界错误按实例策略隔离（2026-12-20）

- `secrets` 新增 `BoundaryErrorFor(policy)`：非 nil 策略仅检查 key 路径与 `policy.HostSecretPaths` 树重叠的 failed source，兄弟实例不可读的凭据源不再阻塞当前实例；`BoundaryError()` 保持 nil 的进程级兼容检查。
- `provider.StreamForModel` 与新增 `CheckSecretSignedReplayContext`（OpenAI/Anthropic/Responses 客户端及 `providerext` 调用）改用 `PolicyFromContext(ctx)`；`team.Seat.CommandSecretEnvironment` 同样按上下文策略检查。
- 新增 `TestBoundaryErrorForInstancePolicyIgnoresOtherSources`（策略 A 被自身失败源阻塞、策略 B 不受影响、nil 仍阻塞）与 `TestStreamForModelBoundaryUsesInstanceSecretPolicy`（策略 A 在触达 provider 前被拒绝，策略 B 正常触达）。
- 验证：`go test ./internal/secrets ./internal/provider ./internal/provider/openai ./internal/provider/anthropic ./internal/provider/responses ./internal/extension/providerext ./internal/team -count=1` 全部通过。

## 空 words 项目程序不读取宿主缓存（2026-12-20）

- `workspaceFilesNamedWithRoots` 先计算 `namedWords`，为空时直接返回，不再为了确定可写根调用 legacy `hostWritableDirs()`；同时移除未使用的 legacy `workspaceFilesNamed` 包装。
- `NewProjectProgram`/`newSingleProgram` 的无 words 摘要路径不再触达进程 home 的缓存目录；带 words 的 legacy 包装与 `NewProjectProgramWithRoots` 行为保持不变。
- 新增 `TestProjectProgramWithoutWordsHasNoFilesOrHostReads`（无 words 文件列表为空、显式空 roots 摘要一致）并通过 `go test ./internal/config -run 'TestProjectProgramWithoutWordsHasNoFilesOrHostReads|TestProjectProgramFilesUseInjectedHostCaches' -count=1`。

## 模型出站脱敏使用实例策略快照（2026-12-20）

- `secrets` 新增 `MaskerFor(policy)`：来源读取结果按来源键记录归属；非 nil 策略只扫描并脱敏 `HostSecretTree` 覆盖来源的 held 值，同时包含无归属 `RememberValues` 兼容值；nil 策略保持 `Masker()` 进程级行为；`ForgetValues` 同步清理归属与策略快照。
- `provider` 新增 `MaskOutboundContext`/`MaskOutboundWithPolicy`，OpenAI/Anthropic/Responses/`providerext` 的 `Stream` 使用上下文实例策略；`ServerSearch` 投影改用同一快照 `secrets.ProjectWithMask`；`StreamForModel`/`CheckSecretSignedReplayContext` 刷新策略快照后再做边界检查。
- 新增 `TestMaskerForPolicyScopesSourceValues` 与 `TestMaskOutboundContextUsesInstanceSecretPolicy`：策略 A/B 只脱敏各自 bot-channels 来源，互不掩盖对方值，nil 策略仍掩盖全部。
- 验证：`go test ./internal/secrets ./internal/provider ./internal/provider/openai ./internal/provider/anthropic ./internal/provider/responses ./internal/extension/providerext -count=1`、`go test ./engine -count=1` 与 `go test ./internal/boot -run 'Secret|Credential|BotCredential|InjectedHome|TwoInstances' -count=1` 通过。
- 仍存在：`RememberValues` 无归属 botchannels 值仍全局共享，会话/宿主投影仍多使用全局 `Masker()`；进程级 mask 快照缓存仍保留 legacy 入口。

## 事件 sink 脱敏使用实例策略快照（2026-12-20）

- `event.SecretSink` 新增 `policy *secrets.Policy` 与 `NewSecretSinkForPolicy(inner, policy)`；旧 `NewSecretSink` 委托 nil 策略保留进程级兼容。`EmitChecked` 改用 `secrets.MaskerFor(s.policy)`。
- `maskEvent`/`maskStreamEvent` 改用 `secrets.ProjectWithMask`、`mask.JSONStrings` 与新增的 `provider.MaskMessagesWithMask` 处理 `CommittedMessage`，不再在事件投影中回退全局 `secrets.Masker()`/`provider.MaskOutbound`。
- `internal/boot/boot.go` 使用 `event.NewSecretSinkForPolicy(quoted, secretPolicy)` 为实例事件流装配策略化脱敏 sink。
- 新增 `TestSecretSinkPolicyScopesEventMasking`：策略 A/B 分别只脱敏自身来源值并保留对方值，nil 策略仍全局脱敏；`go test ./internal/secrets ./internal/provider/... ./internal/event ./engine ./internal/boot -count=1` 全部通过。
- 仍存在：会话投影/宿主投影等其他 `secrets.Masker()` 调用点与无归属 `RememberValues` 值尚未全部策略化。

## 事件审计、流式输出与会话/后台/扩展投影策略化（2026-12-20）

- `secrets.Stream` 新增 `NewStreamForPolicy(out, policy)`（旧 `NewStream` 委托 nil）；`SecretSink` 的增量 delta 流改用实例策略，避免流缓冲仍按全局 `Masker()` 切割/脱敏。
- `event.SecretSink` 的审计投影（`RuntimeStateChanged`、`Record*Audit`、`RecordWorkspaceMutation`、`RecordRunBudget`、`RecordSubagentLifecycle`）改用 `ProjectWithMask(..., MaskerFor(s.policy))`；新增 `TestSecretSinkAuditProjectionUsesInstancePolicy` 并扩展 `TestSecretSinkPolicyScopesEventMasking` 覆盖增量流。
- `internal/agent`：`executeOne`、`boundProviderVisibleResult` 与 `resolvedSkipOutcome` 使用 `secrets.PolicyFromContext(ctx)` 的 mask 快照；保留无 ctx 的 legacy 包装。新增 `TestToolResultMaskingUsesInstanceSecretPolicy`。
- `internal/jobs`：`Manager` 新增 `WithSecretPolicy`/`SetSecretPolicy`，作业上下文携带实例策略，流式输出与结果脱敏改用 `NewStreamForPolicy`/`MaskerFor`；`boot.acquireBackgroundScope` 传入实例策略。新增 `TestJobOutputMaskingUsesInstanceSecretPolicy`。
- `internal/session`：`maskSessionEventForContext`/`maskSessionEventWithMask`、`PrepareBatchContext`、`StreamExportCommits`、`projectHistoryContent`、历史窗口/大纲/搜索预览均按上下文策略脱敏；`provider.MaskMessagesWithMask` 处理提交消息。新增 `TestSessionEventMaskingUsesInstanceSecretPolicy`。
- `internal/control`：新增 `Controller.secretContext`，用于 `appendSessionBatch`、`replaceSessionModelContext`、`appendTerminationLocked`、`seedRuntimeSession`、`prepareAgentPresetPublication`、fork 标题、Goal 状态写入与 `TranscriptFollow`，确保实例策略进入会话持久化/读取脱敏。
- `internal/extension/sidecar`：`ClientOptions.SecretPolicy`（未设置时读取 `StartClient` 上下文策略），`newClient` 出站 `ProjectOutbound` 与子进程 `stderrMask` 使用实例策略；新增 `TestNewClientOutboundProjectionUsesSecretPolicy`。
- `internal/plugin`/`internal/boot`：`plugin.Spec.SecretPolicy` 与 `PluginSpecOptions.SecretPolicy` 传播到 stdio MCP，`stderrMask` 改用实例策略；扩展 `TestPluginSpecsCarryBaseEnv`/`TestControllerMCPSpecCarriesBaseEnv`，新增 `TestStdioTransportStderrMaskingUsesSpecSecretPolicy`。
- `internal/teamroster` 群日志与 `internal/boot` 启动预热改用上下文/`MaskerFor`；`go test ./internal/event ./internal/jobs ./internal/extension/sidecar ./internal/plugin ./internal/teamroster ./engine -count=1`、`internal/agent`/`internal/session` 新增测试、`internal/control -run Transcript` 与 `internal/boot` 定向测试通过。
- 仍存在：桌面宿主自身的全局 `secrets.Masker()` 调用（team/web/hostrpc/botchannels 等）与无归属 `RememberValues` 值仍共享，尚未按宿主实例策略化。

## 桌面宿主遮罩与 Bot 落盘前登记按实例策略化（2026-12-20）

- `secrets` 新增 `RememberBotChannelValues(dir, values)`（归属到 `bot-channels:<dir>` 源键）与 `RedactErrorFor(policy, err)`；`desktop/internal/botchannels.Store.Edit` 改为按渠道目录归属登记旧/新凭据，不再使用无归属 `RememberValues`。新增 `TestMaskerForPolicyScopesRememberedBotChannelValues` 验证仅对应目录策略脱敏、全局 `Masker()` 兼容包含、策略化错误脱敏不掩盖兄弟实例值。
- 桌面 `App` 新增惰性实例遮罩策略/快照（`desktopInstanceMaskPolicy` 仅包含本机 Team 槽/密钥与 bot-channels 宿主路径）、`secretMask()` 与 `redactError()`；`ensureTeamSecretMasking`、团队密钥恢复/检查/变更、团队记忆校验、Team review、心跳与延迟重建日志均改用实例策略，不再调用全局 `secrets.Masker()`/`RedactError`。
- `hostrpc.ServerConfig.Policy` 传入桌面实例策略：`Emit`、`InvokeProjected` 的结果/错误 data/错误消息/panic 日志全部使用 `ProjectWithMask`/`RedactErrorFor`/`MaskerFor`；`desktop/web_http.go` 的 Web 事件与命令上下文同样绑定实例策略；无 Policy 的旧测试夹具保留全局兼容。新增 `TestServerProjectionUsesConfiguredPolicy`（调用结果、业务错误、事件仅掩盖本实例值、保留兄弟实例值）。
- 桌面事件与审批投影：`toWireTabWithMask`、`toWireTabWithSubmissionAndMask`、`teamReviewFieldsWithMask`、`attachTeamReviewsWithMask` 使用 App 实例 mask；`tabs.go`、`transcript_api.go` 生产路径传入实例 mask，旧无 mask 包装保留给兼容测试。新增 `TestDesktopTeamReviewUsesInstancePolicyMask` 并覆盖 `toWireTabWithMask`。
- `internal/team.ReviewMemory` 与 `internal/teamctl.validateSharedMemoryRequest` 改为从上下文取实例策略；桌面 Team review 在 `reviewWithWriter` 绑定 `secrets.WithPolicy`。
- 验证：`go build ./...`、`go test ./internal/secrets ./internal/team ./internal/teamctl ./desktop/internal/hostrpc ./desktop/internal/botchannels -count=1`、`go test ./desktop -run '(Team|Bot|Secret|Transcript|Wire|TabEvent|Review)' -count=1`（45.738s）全部通过。
- 追加策略化：控制器 `WriteSessionDiagnostics`/`WriteColdSessionDiagnostics` 诊断错误使用 `RedactErrorFor(ctx policy)`，`team.Seat.CommandSecretEnvironment` 预热使用 `MaskerFor(ctx policy)`，扩展 sidecar `OnCrash` 日志使用上下文 `RedactErrorFor`；`go build ./...`、`go test ./internal/team ./internal/extension/sidecar -count=1` 与 `internal/control` 诊断定向测试通过。
- 仍存在：进程级 `secrets.Masker()`/`registered` 快照与 held 值继续为无上下文 legacy 兼容包装保留；`internal/cli/review.go`、sidecar/plugin `startupFailure` 与 `Query.History` 已在下一节改为实例策略；桌面 `App` 策略按单机 home 环境构造并缓存，跨 home 同进程实例仍需后续实例化。

## CLI review、sidecar/plugin 启动失败与会话历史查询策略化（2026-12-20）

- `internal/cli/review.go`：单次 review 不再在读取配置前调用全局 `botcredentials.Install`/`secrets.Masker()`/`secrets.RegisterCredentialEnvKeys`；配置校验后以用户级 `reviewToolConfig()` 构造 `reviewSecretPolicy`（含 `CredentialPath` 与实际用户 home），经 `botcredentials.InstallWithPolicy` 挂到实例策略并预热 `MaskerFor(policy)`；`ctx = secrets.WithPolicy(...)` 贯穿 provider 出站、hook 子进程与子代理工具；`buildReviewSubagentRegistryWithPolicy` 使用 `RuntimeForbidReadRootsWithPolicy` 与 `builtin.BindSecretPolicy` 绑定读/写/搜索工具；保留 3 参 `buildReviewSubagentRegistry` 作为无策略兼容包装供既有夹具。
- `internal/extension/sidecar`：`startupFailure` 保存 `Policy`，`Error()` 使用 `RedactErrorFor(policy, err)`，`newStartupFailure` 对 stderr 使用 `MaskerFor(policy).String(RedactCredentials(...))`；`startProcess` 与 `StartClient` 传递实例策略。新增 `TestStartupFailureUsesInstancePolicyForCauseAndStderr`（策略 A 只脱敏自有值、保留兄弟实例值与 `errors.Is` 原因身份）。
- `internal/plugin`：`startupFailure` 同样保存 `Policy` 并按实例脱敏 cause/stderr，`lazy.go`/`plugin.go` 全部创建点传入 `Spec.SecretPolicy`；新增 `TestStartupFailureUsesSpecSecretPolicy`。
- `internal/session/query.go`：`Query.History` 改用 `provider.MaskMessagesWithPolicy(..., secrets.PolicyFromContext(ctx))`；新增 `TestQueryHistoryUsesInstanceSecretPolicy`（策略 A/B 只脱敏各自来源、legacy 上下文全部脱敏）。
- 验证：`go test ./internal/extension/sidecar -count=1`（8.389s）、`go test ./internal/plugin -count=1`（19.366s）、`go test ./internal/cli -count=1`（83.490s）、`go test ./internal/botcredentials ./internal/secrets -count=1`、`go test ./internal/session ./internal/agent -count=1`（134.633s / 24.616s）全部通过；记录见 `evidence/startup-masking-policy.md`。
- 仍存在：进程级 `secrets.Masker()`/`registered` 快照与 held 值继续为无上下文 legacy 包装（agent/session/provider/desktop 无上下文兼容包装与测试夹具）保留；`RuntimeForbidReadRoots` 无策略入口不再调用 `RegisterHostSecretPath`/`RegisterCredentialEnvKeys` 或读取进程全局宿主秘密路径，仅使用当前 home 的 `bot-channels` 本地路径（新增 legacy 不污染全局登记表与显式策略过滤回归）；桌面 `App` 策略按单机 home 环境构造并缓存，跨 home 同进程实例仍需后续实例化；Windows/Linux 运行与真实多进程验收未完成。

## 桌面终端/剪贴板环境加载失败关闭（2026-12-20）

- `desktop/terminal.go` 的 `workspaceSecretsProcessEnv` 改为返回 `(func() []string, error)`：`config.LoadForRootReadOnly` 失败或策略为空时返回错误，`CreateTerminalForTab` 不再回退到进程全局 `secrets.ProcessEnv()`。
- `desktop/attachment_targets.go`、`desktop/attachments_app.go`、`desktop/composer_target.go` 的剪贴板图像保存入口同步处理该错误并失败关闭，不在配置不可读时用全局环境启动/读取工具。
- 新增 `desktop/terminal_env_test.go`（`TestWorkspaceSecretsProcessEnvFailsClosedOnInvalidConfig`，以不可用 home 路径触发加载失败）；`go test ./desktop -run 'TestWorkspaceSecretsProcessEnvFailsClosedOnInvalidConfig|TestInteractiveTerminalEntryHonorsControllerAdmission|TestResolveTerminal|TestTerminalEnvironment' -count=1` 与 `go test ./desktop -run 'Terminal|Clipboard|Attachment' -count=1` 通过。

## 设置页子代理试运行绑定实例密钥策略（2026-12-20）

- `desktop/subagents_app.go` 的 `TrySubagentProfile` 在加载配置后把 `desktopSecretPolicy(cfg)` 写入运行上下文（`secrets.WithPolicy`），使该直接宿主入口的 provider 出站脱敏与 hook 子进程环境使用桌面实例命名空间，而不再回退进程级全局 `Masker()`/`ProcessEnv()`。
- 新增 `desktop/subagents_try_secret_test.go` `TestTrySubagentProfileBindsInstanceSecretPolicy`：当前 home bot-channels 值被遮罩为 `[secret:OWNTRY]`，兄弟实例目录登记的值保持原样，经真实本地 OpenAI 兼容 SSE 请求验证；`go test ./desktop -run 'TestTrySubagent' -count=1` 通过。记录见 `evidence/try-subagent-secret-policy.md`。

## 技能监听辅助进程双实例并发隔离与退出（2026-12-20）

- 新增 `internal/skill/skillwatch/helper_concurrency_test.go` `TestConcurrentHelperServicesUseInstanceEnvAndExitCleanly`：两个真实 `ForceHelper` 服务各自注入不同 `HOME`/`DEEPZORA_WATCH_INSTANCE` 环境启动 helper 子进程，断言不同 PID、环境不泄漏宿主哨兵与兄弟实例值、事件只投递所属根、并发 `Close` 后两个进程均退出无残留。`go test ./internal/skill/skillwatch -run 'TestConcurrentHelperServicesUseInstanceEnvAndExitCleanly|TestHelperProcessEnvUsesInjectedEnvironment|TestDefaultHelperCommandServesTheRealBinaryEntry' -count=1` 通过。记录见 `evidence/helper-process-concurrency.md`。

## LSP 辅助进程双实例并发隔离与退出（2026-12-20）

- 新增 `internal/lsp/helper_process_test.go` `TestConcurrentManagersSpawnIsolatedLSPHelpersAndExit` 与 `internal/lsp/main_test.go` 测试辅助入口：两个 `lsp.Manager` 通过注入环境启动真实 LSP 辅助进程，验证不同 PID、仅含本实例环境、并发 `Close` 后均退出无残留。`go test ./internal/lsp -run 'TestConcurrentManagersSpawnIsolatedLSPHelpersAndExit|TestManagerUsesInjectedProcessEnv|TestManagerResolvesServerCommandThroughInjectedEnv' -count=1` 通过。记录见 `evidence/helper-process-concurrency.md`。

## MCP stdio 辅助进程双实例并发隔离与退出（2026-12-20）

- 新增 `internal/plugin/helper_concurrency_test.go` `TestConcurrentStdioHostsIsolateProcessesAndExitCleanly`：两个独立 `plugin.Host` 同时通过真实 `TestHelperProcess` 启动 MCP stdio 辅助子进程，各注入不同 `StateDir`、`GO_WANT_HELPER_LABEL` 与计数/PID 文件；断言不同 PID、工具命名空间仅含本实例服务器、并发工具调用由对应进程应答且计数不串、Phase B prompts 事件仅投递所属 sink、并发 `Close` 及时返回且两个子进程均被回收（辅助 liveness 检查分 unix/windows 构建）。`go test ./internal/plugin -count=1`（16.492s）及 `GOOS=windows GOARCH=amd64 go test -c ./internal/plugin` 通过。记录见 `evidence/helper-process-concurrency.md`。

## 浏览器辅助进程双实例并发隔离与退出（2026-12-20）

- 新增 `internal/browser/cdp/concurrent_live_test.go` `TestConcurrentExecutorsIsolateBrowsersAndExit`（`DEEPZORA_LIVE_CHROME=1` 时运行真实 Chrome，否则跳过）：两个 `cdp.Executor` 并发通过真实 `headless` Chrome 启动独立浏览器进程，断言不同 PID、不同临时 profile 目录且均存活；浏览器 A 写入同源 `localStorage` 标记后，浏览器 B 访问同源页面看不到该标记而 A 仍可见；两实例 `Tabs()` 各自计数互不混入；并发 `Shutdown` 在 15 秒内返回，两个浏览器进程均退出且 owned profile 目录被删除。`DEEPZORA_LIVE_CHROME=1 go test ./internal/browser/cdp -count=1 -timeout=3m` 通过（2.436s），Windows 测试交叉编译通过。记录见 `evidence/helper-process-concurrency.md`。

## Config 宿主可写目录快照隔离（2026-12-20）

- `Config` 保存加载/注入时的宿主 home 快照；`hostWritableDirs` 不再回退 `sandbox.HostWritableDirs()` 读取进程环境：`Default()`/SDK 快照未注入时不含宿主 home 缓存，`SetExpansionLookup` 与实例 `.env` 注入仅使用实例 home，加载后修改进程 HOME 不影响已加载配置。
- 新增 `internal/config/host_writable_roots_test.go`（默认配置不读进程 home、加载快照不随环境改变、`LoadForRootReadOnlyAt` 仅用实例 `.env` home）；`go test ./internal/config -count=1`（14.262s）与 boot 实例可写根测试通过。记录见 [evidence/host-home-writable-roots.md](evidence/host-home-writable-roots.md)。

## 桌面终端 PTY 双实例并发隔离（2026-12-20）

- 新增 `desktop/terminal_process_unix_test.go` `TestConcurrentTerminalProcessesIsolateEnvAndExitCleanly`：两个真实 `sh` PTY 进程并发启动，注入不同 HOME/实例标记，验证 PID 不同、环境输出不含宿主哨兵与兄弟实例标记、各自后台 `sleep` 子进程独立；并发 `Close()` 后 10 秒内 shell 与进程组子进程均退出（ESRCH）且 `Wait()` 正常结束。
- 验证：`go test ./desktop -run 'TestConcurrentTerminalProcessesIsolateEnvAndExitCleanly|TestUnixTerminalProcessPTYSmoke' -count=1 -v -timeout=120s` 通过（0.992s）。记录见 [evidence/helper-process-concurrency.md](evidence/helper-process-concurrency.md)。

## 通知发送辅助进程双实例并发隔离（2026-12-21）

- 新增 `internal/notify/sender_concurrency_unix_test.go` `TestConcurrentPlatformSendersIsolateEnvAndReapChildren`：临时 PATH 假 `osascript`/`notify-send`，两个 `NewPlatformSenderWithEnv` 并发发送通知，注入独立输出路径与实例标记；断言输出互不泄漏宿主/兄弟环境哨兵、子进程最终 ESRCH 回收、进程环境未变。
- 验证：`go test ./internal/notify -run 'TestConcurrentPlatformSendersIsolateEnvAndReapChildren' -count=3 -v -timeout=120s` 通过（0.805s），`go test ./internal/notify -count=1` 通过。记录见 [evidence/helper-process-concurrency.md](evidence/helper-process-concurrency.md)。

## CLI 外部链接启动器校验与回收（2026-12-21）

- 新增 `internal/cli/open_url.go`：MCP OAuth 授权页与 URL elicitation 在交给系统打开器前统一校验为无 userinfo 的 http(s) URL；平台打开器以 `Start` 启动后由后台 goroutine `Wait` 回收，避免交互式 CLI 残留僵尸辅助进程。
- 验证：`TestValidatedExternalHTTPURLAcceptsOnlyCredentialFreeHTTP`、`TestOpenMCPAuthorizationURLValidatesAndStarts`、`TestStartMCPOpenCommandReapsExitedChild`（真实 `sh` 子进程退出后 ESRCH）通过；`go test ./internal/cli -count=1 -timeout=240s` 通过（84.689s）。记录见 [evidence/helper-process-concurrency.md](evidence/helper-process-concurrency.md)。

## 冷会话诊断导出的实例密钥掩码（2026-12-21）

- `WriteColdSessionDiagnostics` 在导出附带 `extra` 字段时改用 `secrets.MaskerFor(secrets.PolicyFromContext(ctx))` 叠加模式级脱敏，避免携带实例密钥值的诊断字段漏过该实例策略（持久化 commits 已由 `StreamExportCommits` 按 context 策略掩码）。
- 新增 `TestWriteColdSessionDiagnosticsMasksOnlyInstanceSecrets` 证明实例 A 密钥被掩码、兄弟实例 B 值不被误掩码且输出为合法 JSON；聚焦测试通过（2.368s）。记录见 [evidence/cold-diagnostics-policy.md](evidence/cold-diagnostics-policy.md)。

## 能力诊断报告的实例密钥策略投影（2026-12-21）

- `internal/capdiag.Options` 新增 `SecretPolicy`；`Collect` 在静态发现与运行时合并完成后通过 `secrets.MaskerFor` 与 `secrets.ProjectWithMask` 对整份报告叠加实例密钥值投影，保留原模式级脱敏。桌面 `CapabilityDiagnostics` 传入 `a.secretMaskPolicy()`，使 MCP 失败文本绑定当前实例宿主密钥命名空间。
- 新增 `TestCollectMasksOnlyInstanceSecretValues`（仅掩码本实例 A 值、保留兄弟实例 B 值并带实例标记）与 `TestCapabilityDiagnosticsMasksInstanceSecretValues`；`go test ./internal/capdiag -count=1` 与桌面能力诊断测试通过。记录见 `evidence/capdiag-instance-secret-policy.md`。

## ACP 状态文本与错误响应的实例密钥策略（2026-12-21）

- `control.Controller` 新增 `SecretPolicy()` 访问器；ACP 通过可选接口读取并绑定到 `statusTelemetry`（创建、恢复、控制器替换时更新）：`status_text.go` 增加策略变体，在模式级脱敏后叠加 `secrets.MaskerFor` 值掩码，并保护既有 `[secret:LABEL]` 标记不被再次模式脱敏破坏；`finishTurn`、快照、持久化、恢复、目标文本与 `promptStopReason` 错误响应均使用策略版本。
- 新增 `TestACPStatusTextUsesInstanceSecretPolicy` 与 `TestControllerSecretPolicyAccessor`；`go test ./internal/acp ./internal/acpcommand -count=1` 通过；后续补充 `acpGoalRuntime` 对 `LastReason`/`StopCause` 的实例策略裁剪与测试断言。记录见 `evidence/acp-status-instance-secret-policy.md`。

## 记忆自动写入低风险判定的实例密钥策略（2026-12-21）

- `memory.AssessRememberWriteWithPolicy` 在模式规则外叠加 `secrets.MaskerFor(policy)` 值检测；控制器 `allowLowRiskRemember` 传入 `c.secretPolicy`，本实例密钥值不会被无确认自动写入，兄弟实例值不误伤。
- 新增 `TestAssessRememberWriteWithPolicyRejectsInstanceSecrets` 与 `TestLowRiskRememberUsesControllerSecretPolicy`；`internal/memory`、控制器聚焦测试通过。记录见 `evidence/remember-auto-allow-secret-policy.md`。

## npm 插件启动器解析子进程双实例并发隔离（2026-12-21）

- 新增 `internal/plugin/launcher_env_concurrency_test.go` 的两个并发测试：
  - `TestConcurrentLauncherResolutionsUseInstanceBaseEnvAndReap`：两个独立 `Spec`（`Command: npx`，`BaseEnv` 注入各自临时 PATH/HOME/SHELL/实例标记）并发调用 `resolveNPMPackage`；临时 PATH 中的假 `npm` 先写 PID 并等待彼此启动屏障后写环境与 JSON。断言两个真实子进程重叠运行且 PID 不同、解析结果 digest 不同、环境文件仅含本实例标记/HOME 且不含宿主哨兵或兄弟实例值，解析返回后两个子进程均已回收（ESRCH）。
  - `TestConcurrentGitLauncherResolutionsUseInstanceBaseEnvAndReap`：两个独立 `Spec` 并发调用 `resolveGitLocator`（`git+https://…@main`），临时 PATH 假 `git` 等待彼此启动屏障后写环境并输出各自 40 位 commit；假 `SHELL` 失败关闭 login-shell PATH 探测以保证隔离 PATH 优先。断言不同 commit/digest、重叠 PID、环境仅含本实例标记/HOME、无宿主/兄弟泄漏，解析后子进程全部回收。
- 验证：`go test ./internal/plugin -run 'TestConcurrent(LauncherResolutionsUseInstanceBaseEnvAndReap|GitLauncherResolutionsUseInstanceBaseEnvAndReap)' -count=1 -v` 通过（0.836s）；`go test ./internal/plugin -count=1` **16.569s** 通过；提交 `48fc9ef20`、`e505ba0b5`。记录见 [evidence/helper-process-concurrency.md](evidence/helper-process-concurrency.md)。
- 限定：POSIX 临时假 `npm`/`git` 脚本；未覆盖 Windows 或真实 npm registry/git 网络。

## 尚未完成（WP-04 验收前）

1. 进程级 `secrets.Masker()`/`secrets.registered` 快照与 held 值仍为跨实例共享，保留给无上下文 legacy 包装（桌面、引擎与 CLI review、sidecar/plugin `startupFailure`、`Query.History` 等生产路径已改用 `MaskerFor`/`RedactErrorFor` 实例策略，见上；failed source 阻塞判定已按实例策略过滤）；`internal/config/paths.go` 等 legacy 全局入口、旧 `confineRead`/`RuntimeForbidReadRoots`/无策略 secrets API 保留宿主机兼容回退。
2. `NewProjectProgram` 无显式根目录时不再读取进程 home 的 host cache（仅 workspace 与临时目录，新增回归断言进程与注入 host cache 文件均不进入旧构造器 digest）；`HostWritableDirs()` 公共入口仍保留供 legacy 调用，`config` 实例路径继续通过注入根；`Config.writableRoots` 与 `Config.newProjectProgram`（providers/browser/LSP 程序摘要）、builtin 的 `confine.sensitiveReadPath`/`protected_dirs_darwin` 与 sandbox `Spec` 宿主缓存目录已注入实例 home（见上），注入缓存目录已纳入首次路径钉扎（`injectedHostWritePins` 进程内只增不删）。
3. Windows/Linux 上的同进程双实例隔离、不同语言/凭据/数据目录与并发关闭运行验证；当前仅在 macOS arm64 实测。
4. 扩展 sidecar、技能监听、LSP、MCP stdio 与浏览器之外更多宿主辅助进程（渠道等）跨实例并发启动/关闭的运行验证与残留进程审计。
