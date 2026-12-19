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

## 后续修复：官方视觉上传不读全局配置

`uploadOfficialVisionFile` 原先调用 `config.LoadForRoot(c.workspaceRoot)`，在本地 `@image` 大图上传路径会读取全局
`config.toml`/`.env` 并 `os.Setenv`。现改用 `imageRequestRoute(c.selection.ref)` 的实例路由快照。

`TestOfficialVisionUploadUsesInstanceRouteWithoutGlobalConfigEnv` 预置临时全局 home（provider 引用
`DEEPZORA_CONNECTION_WP04VISION_KEY` + `.env` 哨兵值），创建带 `ImageRouteConfig` 的控制器并替换
`uploadVisionFile` 捕获参数：断言上传路由为 `https://api.deepseek.com/v1` / `ds-key` / `openai`，
进程环境不变且哨兵凭据未进入环境。

```sh
go test ./internal/control -count=1 -run 'TestOfficialVisionUploadUsesInstanceRouteWithoutGlobalConfigEnv|TestAttachmentUploadUsesRequestRouteAndCancellation' -v
# PASS

go build ./... && go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 144.214s
```

## 后续修复：SDK 显式 ConfigPath 绑定实例路径

`engine.New` 原先创建 `config.NewInstancePaths(dataDir)` 后未覆盖 `Paths.ConfigPath`，显式 `Options.ConfigPath` 只用于配置快照加载；控制器的实例配置路径与受保护配置路径仍指向 `DataDir/config.toml`。现已在规范化显式路径后赋值 `paths.ConfigPath = opts.ConfigPath`，`CredentialsPath` 保持 `DataDir/.env`。

`TestNewBindsExplicitConfigPathToInstancePaths`（`engine/instance_config_path_test.go`）验证引擎路径与真实会话控制器的 `Paths().ConfigPath` 均为显式配置文件、凭据路径仍为 `DataDir/.env`：

```sh
go test ./engine -count=1
# ok github.com/SivanCola/deepzora/engine 11.384s
```

## 后续修复：MCP schema 缓存与启动统计绑定实例缓存目录

`internal/plugin` 的 schema 缓存与启动统计新增显式缓存目录函数，`plugin.Host` 支持 `NewHostWithProfileAndCacheDir`；`boot`、`control`、`capability`、`agent` 的 MCP 缓存读写均传入实例缓存目录。新增 `TestSchemaCacheAndStartupStatsUseInjectedCacheDir` 与 `TestLoadCachedToolsForSpecsUsesExplicitCacheDir`。

```sh
go test ./internal/plugin ./internal/capability ./internal/agent ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/plugin 20.875s
# ok github.com/SivanCola/deepzora/internal/capability 0.207s
# ok github.com/SivanCola/deepzora/internal/agent 35.243s
# ok github.com/SivanCola/deepzora/engine 15.479s
```

## 后续修复：嵌入实例钩子加载绑定实例 home

`boot.Build` 的 `hook.Load` 与 `newBootHookRunner` 的项目钩子待审批检查传入实例 `opts.homeDir()`，避免嵌入引擎从全局 `DEEPZORA_HOME` 读取全局/插件钩子或审批记录。`TestInstanceBootLoadsHooksFromItsOwnHome` 验证全局哨兵钩子不进入实例控制器且进程环境不变。

```sh
go test ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/boot 126.800s

go test ./engine -count=1
# ok github.com/SivanCola/deepzora/engine 17.353s
```

## 后续修复：实例命令根目录隔离

`config.CommandRootsForRootWithPaths` 支持按实例 `Paths` 解析命令根：实例 home 的插件包命令、`<HomeDir>/commands` 和工作区约定目录；不再读取全局 `DEEPZORA_HOME` 插件包/命令目录或 OS home 约定目录。`boot.Build` 与 `Controller.ReloadCommands` 已接入。`TestCommandRootsForInstanceIsolateGlobalHome` 验证全局哨兵插件命令不会进入实例命令根。

```sh
go test ./internal/config ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 16.808s
# ok github.com/SivanCola/deepzora/engine 13.378s

go test ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/boot 121.684s
```

## 后续修复：嵌入实例跳过 OS home 技能约定目录

`skill.Options.SkipUserHomeConventions` 由 `boot.Build` 在 `opts.Paths != nil` 时启用，实例技能发现不再读取 OS home 的约定目录。`TestSkipUserHomeConventionsKeepsInstanceSkillsOnly` 验证隔离模式只发现实例/项目技能，旧模式仍发现 OS home 技能。

```sh
go test ./internal/skill ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.140s
# ok github.com/SivanCola/deepzora/engine 11.262s

go test ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/boot 120.698s
```

## 后续修复：控制器技能偏好读写绑定实例配置

控制器 `DisabledSkills`/`SkillEnabled` 在实例 `Paths` 非空时使用 `LoadForEditWithoutCredentialsReadOnlyStrict(Paths.ConfigPath)`；`SetSkillEnabled` 实例模式使用 `LoadForEditWithoutCredentials`，不读取全局配置、不将实例 `.env` 写入进程环境。`TestSkillPreferencesUseInstanceConfigWithoutEnvMutation` 验证实例/全局禁用状态隔离、哨兵环境变量缺失及实例配置持久化。

```sh
go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 189.129s
```

## 后续修复：嵌入实例模型设置观察不读全局配置

`boot.Build` 原先无论是否嵌入实例，都把控制器的 `ModelSettingsCurrent`、`ModelSettingsContinuation`、`ImageCapabilityChanged` 绑定到会调用 `config.LoadModelRuntimeSnapshot` / `config.LoadForRootReadOnly` 的读取器，嵌入引擎入场检查会读取宿主全局 `config.toml`（并解析全局凭据）。

现当 `opts.Paths != nil` 时改用构造快照冻结实现：`ModelSettingsCurrent` 返回当前 `ModelRuntimeFingerprint(modelRef)`、`ModelSettingsContinuation` 返回 `nil`、`ImageCapabilityChanged` 固定返回 `false`；配置变更需显式重建实例。CLI/桌面旧路径保持实时比较。

`TestInstanceBootModelSettingsIgnoreGlobalConfig` 在全局 `DEEPZORA_HOME/config.toml` 写入不同的哨兵默认模型与 provider，实例使用独立 `Paths` 与 `ConfigSnapshot` 构建：断言 `ModelSettingsState()` applied == desired、`ValidateModelContinuation()` 为 nil、`ImageCapabilityChanged()` 为 false，进程 `DEEPZORA_HOME` 不变。

```sh
go test ./internal/boot -count=1 -run TestInstanceBootModelSettingsIgnoreGlobalConfig
# ok github.com/SivanCola/deepzora/internal/boot 0.754s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 126.896s
# ok github.com/SivanCola/deepzora/engine 16.482s
```

## 后续修复：嵌入实例提示词、输出风格与 MCP 激活隔离

- `Config.ResolveSystemPromptForRootWithHome(root, home)` 显式指定相对 `system_prompt_file` 的 home 回退；`boot.Build` 使用 `opts.homeDir()`。
- `outputstyle.DirsForRoot(root, deepzoraHome)` 只返回实例 home 与工作区根约定目录；`boot.Build` 在 `opts.Paths != nil` 时使用，`outputstyle.Dirs()` 保留旧行为。
- `boot.Build` 使用 `config.NewMCPActivationStore(opts.homeDir())` 读取自动启动状态，`emitProjectMCPDecisionNotice` 经 `config.MCPServerDecisionWithStore` 使用同一实例 home 的激活存储。

回归测试：

- `TestDirsForRootUsesExplicitInstanceAndWorkspace`：断言目录顺序仅为实例 home 与工作区根，不受 `DEEPZORA_HOME` 哨兵影响。
- `TestInstanceBootScopesPromptStyleAndMCPActivation`：全局 home 写入 `prompts/system.md` 哨兵与项目 MCP 的 `mcp-activation.json` 批准；实例 home 写入 `INSTANCE PROMPT`，工作区写入 `.deepzora/output-styles/instance-style.md`；断言控制器系统提示包含实例提示词与工作区风格、不包含全局提示词；全局批准不抑制项目 MCP 待决策提示；实例构建不把激活状态写入实例 home。

```sh
go test ./internal/outputstyle ./internal/config -run 'TestDirsForRootUsesExplicitInstanceAndWorkspace|TestResolveSystemPromptForRoot' -count=1
# ok github.com/SivanCola/deepzora/internal/outputstyle 0.442s
# ok github.com/SivanCola/deepzora/internal/config 0.416s

go test ./internal/boot -run TestInstanceBootScopesPromptStyleAndMCPActivation -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.657s

go test ./internal/outputstyle ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/outputstyle 0.088s
# ok github.com/SivanCola/deepzora/internal/config 25.269s
# ok github.com/SivanCola/deepzora/internal/boot 130.263s
# ok github.com/SivanCola/deepzora/engine 19.451s
```

## 后续修复：实例控制器斜杠配置与图像路由失败关闭

控制器斜杠模型/提供方列表原先直接 `config.Load()`（读取全局配置与凭据），实例控制器在未注入图像路由快照时也会回退 `config.LoadForRootReadOnly(workspaceRoot)`。现新增 `Controller.commandConfig()`（实例 `Paths` 非空时仅无凭据只读加载 `Paths.ConfigPath`），`/model` 与 `/provider` 报告改用它；`imageRequestRoute` 对实例模式缺少快照时失败关闭。

`TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig`：全局 home 写入引用哨兵环境变量的 provider 配置与 `.env`，实例写入自己的配置；断言 `modelListText` 只列实例模型、不包含全局哨兵、实例图像路由返回错误、哨兵环境变量未进入进程环境。

```sh
go test ./internal/control -run TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.717s

go test ./internal/control ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 193.710s
# ok github.com/SivanCola/deepzora/engine 15.732s
```

## 后续修复：实例控制器 MCP 配置读取与写操作隔离

控制器 `ConfiguredMCPNames`/`DisconnectedMCPNames`/`configuredMCPServer`/`syncCapabilityRuntimeFromConfig` 原先读取全局 `config.LoadForRoot(workspaceRoot)`，`ConnectConfiguredMCPServer` 与移除清理使用全局激活存储，`AddMCPServer`/`RemoveMCPServer`/`ImportMCPEntries` 会读写全局配置。现实例模式通过 `rootConfig()` 只读实例 `Paths.ConfigPath`、通过 `mcpActivationStore()` 使用实例 home 激活存储，并让三类写操作在实例模式明确返回错误；旧 CLI/桌面路径保持不变。

`TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig` 扩展断言：`ConfiguredMCPNames` 与 `DisconnectedMCPNames` 只列出实例配置中的 `instance-mcp`（全局 `global-mcp` 不出现），`AddMCPServer`/`RemoveMCPServer`/`ImportMCPEntries` 全部返回错误，全局 `.env` 哨兵未进入进程环境。

```sh
go test ./internal/control -run TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.715s

go test ./internal/control ./internal/config ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 196.995s
# ok github.com/SivanCola/deepzora/internal/config 24.343s
# ok github.com/SivanCola/deepzora/engine 18.043s
```

## 后续修复：实例模型能力缓存、凭据修订与配置指纹隔离

嵌入式启动原先经 `config.NewModelCapabilityResolver()` 读取全局 `model-capabilities-v2.json` 与全局凭据文件修订号；provider 构造中的 `config.EffectiveVision`、缺失凭据认证诊断 `authenticationStateForModelEntry` 与运行时配置指纹 `runtimeConfigFingerprint` 也会读取全局凭据修订号或全局提示词 home。

修复：

- `CredentialsRevisionAt(path)` 与 `NewModelCapabilityResolverAt(cacheDir, credentialsRevision)` 显式绑定缓存与凭据修订，空修订固定为 `missing` 而非回退全局。
- `boot.Options.modelCapabilityResolver()` 在实例模式使用 `opts.cacheDir()` 与 `opts.credentialRevision()`；该 resolver 传入本地 provider resolver、provider 构造、`web_search` 工厂与 auxiliary provider。
- `EffectiveVisionWithResolver`/`VisionCapabilityForModelWithResolver` 避免 provider 构造读取全局缓存。
- `authenticationStateForModelEntryAt`/`authenticationReaderWithRevision` 与 `runtimeConfigFingerprintForOptions` 使用实例凭据修订；配置指纹使用 `ResolveSystemPromptForRootWithHome` 绑定实例 home。

回归测试：

- `TestModelCapabilityResolverAtIsolatesCacheAndCredentialRevision`：全局缓存写入支持图像的哨兵条目；实例 resolver 读取不到它且分辨率/视觉为 unknown；实例写入自己的 text-only 条目后仅实例缓存变化，全局缓存仍为哨兵条目；空显式修订不回退全局。
- `TestInstanceBootModelCapabilitiesIgnoreGlobalCache`：全局缓存写入 text-only 哨兵条目，实例真实 `BuildRuntime` 后 `ImageInputEnabled()` 仍为 true（未读取全局缓存），全局哨兵缓存文件保留。

```sh
go test ./internal/config -run TestModelCapabilityResolverAtIsolatesCacheAndCredentialRevision -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.434s

go test ./internal/boot -run TestInstanceBootModelCapabilitiesIgnoreGlobalCache -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.639s

go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 24.967s
# ok github.com/SivanCola/deepzora/internal/boot 130.080s
# ok github.com/SivanCola/deepzora/engine 19.517s
```

## 后续修复：实例图像能力与 SHELL 环境回退失败关闭

`Controller.imageInputEnabled` 原先在缺少冻结快照时调用 `config.LoadForRoot(c.workspaceRoot)`；实例模式现直接失败关闭为 `false`。`boot.Build` 的环境段在实例模式且 `LookupEnv == nil` 时不再读取进程 `SHELL`。

`TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig` 增加工作区 `deepzora.toml` 与 `ImageInputEnabled()` 断言：实例控制器无冻结快照时不得加载工作区/全局配置。

```sh
go test ./internal/control -run TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.629s

go test ./internal/control ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 254.140s
# ok github.com/SivanCola/deepzora/engine 25.570s
# 首次 boot 运行时既有 TestInstanceBootLoadsHooksFromItsOwnHome 临时目录清理出现后台 history-search 写入竞争

go test ./internal/boot -run TestInstanceBootLoadsHooksFromItsOwnHome -count=5
# ok github.com/SivanCola/deepzora/internal/boot 0.572s

go test ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/boot 120.286s
```

## 后续修复：实例凭据键名枚举绑定实例 .env

`Config.CredentialEnvNames()` 会直接读取全局 `UserCredentialsPath()` 来补入已存但未引用的凭据键名；`boot.Build` 的 secret policy 与 `projectRuntimeConfig` 指纹在实例模式仍调用它。现拆出 `CredentialEnvNamesAt(credentialsPath)`：`boot.Build` 使用 `opts.credentialsPath()`，配置指纹通过 `runtimeConfigFingerprintWithPaths` 传入显式凭据路径与修订号。

回归测试：

- `TestCredentialEnvNamesAtUsesExplicitCredentialFile`：全局 `.env` 的 `GLOBAL_STALE_API_KEY` 只出现在旧入口；显式实例 `.env` 返回 provider 键与 `INSTANCE_STORED_API_KEY`，不含全局键。
- `TestInstanceRuntimeConfigFingerprintUsesInstanceCredentialNames`：向全局 `.env` 追加键后实例配置指纹不变；向实例 `.env` 追加键后指纹改变。

```sh
go test ./internal/config -run TestCredentialEnvNamesAtUsesExplicitCredentialFile -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.512s

go test ./internal/boot -run TestInstanceRuntimeConfigFingerprintUsesInstanceCredentialNames -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.597s

go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 25.744s
# ok github.com/SivanCola/deepzora/internal/boot 135.123s
# ok github.com/SivanCola/deepzora/engine 19.933s
```

## 后续修复：运行期 MCP 可用性判断绑定实例激活存储

`internal/agent/mcp_availability.go` 的 `serverDecision` 原先调用 `config.MCPServerDecision`（默认全局 home），在嵌入实例检查被禁用 MCP 的声明状态时读取全局 `mcp-activation.json`。现 `MCPCapabilityRuntime` 支持注入 `config.MCPActivationStore`，`ConfigureServers` 与 `UpsertServer` 均通过该存储解析 pending/changed 决策；`boot.Build` 注入实例 home 的激活存储。

`TestMCPCapabilityRuntimeUsesInjectedActivationStore`：全局 home 批准项目声明 MCP，注入实例 home 激活存储后 `ConfigureServers` 与 `UpsertServer` 决策均为 `pending`，证明未读取全局批准状态。

```sh
go test ./internal/agent -run TestMCPCapabilityRuntimeUsesInjectedActivationStore -count=1
# ok github.com/SivanCola/deepzora/internal/agent 0.648s

go test ./internal/agent ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/agent 48.451s
# ok github.com/SivanCola/deepzora/internal/boot 139.015s
# ok github.com/SivanCola/deepzora/engine 21.426s
```

## 后续修复：实例 home 插件包合并绑定显式 home

此前嵌入实例只从实例 home 启动扩展 sidecar，却未把同一 home 下已启用插件包声明的 MCP/Skills/Agents 合并进实例配置快照。现 `config.MergeInstalledPluginPackagesAt(cfg, home, root)` 支持显式 home，`boot.Build` 在 `Paths != nil` 时调用；全局 home 插件包不会被合并。

回归测试：

- `TestMergeInstalledPluginPackagesAtUsesExplicitHome`：全局/实例 home 分别安装插件包，显式实例 home 合并只含实例 MCP、归属与 skill 根。
- `TestInstanceBootMergesOnlyInstancePluginPackages`：真实 `BuildRuntime` 后实例配置仅含实例 MCP，控制器 `AllSkills()` 仅见实例插件 skill，不见全局插件条目。

```sh
go test ./internal/config -run TestMergeInstalledPluginPackagesAtUsesExplicitHome -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.560s

go test ./internal/boot -run TestInstanceBootMergesOnlyInstancePluginPackages -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.684s

go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 24.986s
# ok github.com/SivanCola/deepzora/internal/boot 129.230s
# ok github.com/SivanCola/deepzora/engine 19.394s
```

## 后续修复：实例缺失配置快照时只读实例 ConfigPath

`boot.resolveBuildSelection` 原先在 `opts.Paths != nil` 但调用方未提供 `ConfigSnapshot` 时调用 `config.LoadModelRuntimeSnapshot`，会读取全局用户配置与凭据。现实例模式改为读取 `opts.userConfigPath()` 的显式快照文件，文件缺失失败关闭；非实例路径保持旧加载。

`TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed`：全局 home 放入哨兵模型配置；实例缺失 `config.toml` 时 `BuildRuntime` 返回含 `instance config` 的错误；写入实例 `config.toml` 后构建成功且 `ModelRef()` 为 `instance/instance-model`。

```sh
go test ./internal/boot -run TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.895s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 126.438s
# ok github.com/SivanCola/deepzora/engine 17.163s
```

## 后续修复：实例禁读根不再读取全局宿主秘密路径登记表

`runtimeForbidReadRootsForInstanceWithCredential` 原先在 `policy != nil` 时仍先调用 `secrets.HostSecretPaths()` 再覆盖，虽然结果只用实例策略路径，但仍读取进程全局登记表。现仅 `policy == nil` 时读取全局登记表，实例策略路径完全独立。

`TestInstanceForbidReadRootsIgnoresGlobalHostSecretPaths`：注册存在的全局哨兵宿主秘密目录后，实例策略生成的禁读根不含该路径。

```sh
go test ./internal/boot -run 'TestInstanceForbidReadRootsIgnoresGlobalHostSecretPaths|TestForbidReadRootsUsesInstancePolicyWithoutGlobalBotRegistration' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.715s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 125.927s
# ok github.com/SivanCola/deepzora/engine 16.566s
```

## 后续修复：实例控制器只读查询使用启动配置快照

实例控制器的斜杠模型/提供方列表与 `ConfiguredMCPNames`/`DisconnectedMCPNames` 原先读取磁盘 `ConfigPath`，会遗漏 `Options.Providers` 覆盖和实例插件包合并等仅存在于启动快照中的配置。现 `control.Options.ConfigSnapshot` 由 `boot.Build` 传入，`commandConfig()`/`rootConfig()` 在实例模式优先使用快照；无快照时仍只读实例配置文件。

`TestInstanceControllerReadsBootConfigSnapshot`：磁盘配置为 `disk` provider/`disk-mcp`，启动快照为 `snapshot` provider/`snapshot-mcp`；断言斜杠模型列表与 MCP 名称查询只反映快照内容。

```sh
go test ./internal/control -run 'TestInstanceControllerReadsBootConfigSnapshot|TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig' -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.789s

go test ./internal/control ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 251.499s
# ok github.com/SivanCola/deepzora/internal/boot 209.568s
# ok github.com/SivanCola/deepzora/engine 21.997s
```

## 后续修复：实例技能发现不读取进程 DEEPZORA_HOME

`internal/skill/skill.go` 原条件 `config.IsolatedHomeDir() == "" && !s.skipHomeConventions` 在短路前先调用 `IsolatedHomeDir()` 读取进程环境变量，实例模式虽忽略结果仍发生环境读取。现改为 `!s.skipHomeConventions && config.IsolatedHomeDir() == ""`，实例模式完全不读取该变量。

```sh
go test ./internal/skill -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.104s

go test ./engine -count=1
# ok github.com/SivanCola/deepzora/engine 11.456s
```

## 后续修复：能力目录缓存读取不再无条件读取全局 CacheDir

`capability.LoadCachedToolsForSpecs` 原实现先调用 `config.CacheDir()` 再按显式 `cacheDir` 覆盖，导致嵌入式实例每次读取 MCP 缓存时都读取进程缓存环境。现先取显式参数，仅其为空时才回退 `config.CacheDir()`。

```sh
go test ./internal/capability ./internal/agent ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/capability 0.217s
# ok github.com/SivanCola/deepzora/internal/agent 50.697s
# ok github.com/SivanCola/deepzora/internal/boot 140.375s
# ok github.com/SivanCola/deepzora/engine 21.246s
```

## 后续修复：嵌入实例使用独立历史搜索索引

`history.NewIndexedSearcher` 构造时即向进程级 `processHistoryCatalog` 注册根并异步打开 `historycatalog.Open`，默认路径来自全局 `config.CacheDir()`；嵌入实例启动 `history` 工具会打开/写入宿主全局历史索引并与其它实例共享。

现 `history.Options.CatalogPath` 非空时创建私有 `indexedCatalogManager`（显式路径、独立生命周期），`IndexedSearcher.Close`/`historyTool.Close` 在控制器清理时关闭；`boot.Build` 实例模式传入 `<CacheDir>/history-search/v1.sqlite`。`processHistoryCatalog` 仅服务未指定路径的 CLI/桌面。

回归测试：

- `TestIndexedSearcherUsesExplicitCatalogPath`：设置全局 `DEEPZORA_CACHE_HOME` 哨兵，显式 `CatalogPath` 在目标目录创建数据库，全局缓存不创建 `history-search/v1.sqlite`。
- `TestInstanceBootUsesPrivateHistoryCatalog`：全局 home 哨兵下真实实例 `BuildRuntime` 在实例缓存创建历史索引，全局 home 缓存无历史索引。

```sh
go test ./internal/history -run TestIndexedSearcherUsesExplicitCatalogPath -count=1
# ok github.com/SivanCola/deepzora/internal/history 0.581s

go test ./internal/boot -run TestInstanceBootUsesPrivateHistoryCatalog -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.628s

go test ./internal/history ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/history 53.881s
# ok github.com/SivanCola/deepzora/internal/boot 148.414s
# ok github.com/SivanCola/deepzora/engine 26.791s
```

## 后续修复：嵌入实例统计记录不读取全局 StatsDir

`stats.NewRecorder` 通过 `managerForUsage` 比较全局 `config.StatsDir()` 决定是否启用共享用量投影；嵌入实例路径会读取全局状态目录且因目录不同禁用投影。新增 `NewRecorderWithoutCatalog` 明确只写实例 JSONL，`boot.Build` 实例模式启用 `StatsSource` 时使用，CLI/桌面保持原逻辑。

`TestNewRecorderWithoutCatalogSkipsUsageManager`：全局 home 哨兵下构造的隔离 recorder 不启动 `usageManager`。

```sh
go test ./internal/stats -run TestNewRecorderWithoutCatalogSkipsUsageManager -count=1
# ok github.com/SivanCola/deepzora/internal/stats 0.552s

go test ./internal/stats ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/stats 0.272s
# ok github.com/SivanCola/deepzora/internal/boot 123.965s
```

## 后续修复：MCP stdio shell PATH 缓存键包含实例环境指纹

`enrichStdioShellPATHFor` 的 `stdioShellPATHForCache` 原键为 `shell + "\x00" + currentPath`，两个实例的 `SHELL/PATH` 相同但 `HOME/ZDOTDIR` 不同时可能复用另一实例的登录 shell PATH 探测结果。现 `stdioShellPATHCacheKey` 对环境切片排序后与 shell/currentPath 计算 SHA-256 十六进制指纹，缓存键按完整实例环境隔离且不存原始值。

`TestStdioShellPATHCacheKeyIncludesInstanceEnvironment`：不同 `HOME` 生成不同缓存键，同一环境不同顺序生成相同键。

```sh
go test ./internal/plugin -run TestStdioShellPATHCacheKeyIncludesInstanceEnvironment -count=1
# ok github.com/SivanCola/deepzora/internal/plugin 0.626s

go test ./internal/plugin ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/plugin 17.894s
# ok github.com/SivanCola/deepzora/internal/boot 122.308s
```

## 后续验证：SDK 边界全局 home 哨兵隔离回归测试

`TestEngineSessionIgnoresGlobalHomeArtifacts`（`engine/instance_global_isolation_test.go`）通过公开 SDK API 运行真实会话：全局 home 写入哨兵 `config.toml`、`.env`、`settings.json` 钩子命令、全局技能/命令、全局插件包与全局提示词；实例 DataDir 写入实例 `config.toml` 与 `prompts/system.md`。断言 provider 请求包含 `INSTANCE PROMPT`、不含全局提示词/技能/命令/插件技能哨兵，全局钩子 marker 未创建，哨兵凭据环境变量未出现。

```sh
go test ./engine -run TestEngineSessionIgnoresGlobalHomeArtifacts -count=1
# ok github.com/SivanCola/deepzora/engine 1.063s

go test ./engine -count=1
# ok github.com/SivanCola/deepzora/engine 11.091s
```

## 后续修复：实例记忆加载不读取进程实验开关环境变量

`memory.Load` 原先直接调用 `os.Getenv("DEEPZORA_EXPERIMENT_NO_MEMORY")`。现 `memory.Options.LookupEnv` 可注入，`boot.Build` 实例模式注入 `opts.LookupEnv`（nil 时返回空串），不读取宿主进程环境；旧调用方 nil 保持 `os.Getenv`。

`TestLoadInstanceLookupEnvOverridesProcessExperimentSwitch`：进程设置 `DEEPZORA_EXPERIMENT_NO_MEMORY=1` 时，显式空 LookupEnv 仍加载记忆 store，旧调用返回空 store。

```sh
go test ./internal/memory -run TestLoadInstanceLookupEnvOverridesProcessExperimentSwitch -count=1
# ok github.com/SivanCola/deepzora/internal/memory 0.430s

go test ./internal/memory ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/memory 3.143s
# ok github.com/SivanCola/deepzora/internal/boot 129.305s
# ok github.com/SivanCola/deepzora/engine 17.590s
```

## 后续修复：实例内置工具默认不读取进程 SHELL

`addBuiltins` 直接接收 `opts.LookupEnv`；嵌入实例未显式提供 `LookupEnv` 时 `bash` 的 `loginShellWithEnv(nil)` 回退 `os.Getenv("SHELL")`。现 `Options.toolLookupEnv()` 在实例模式且未显式注入时返回空查找函数，`addBuiltins` 使用该值；CLI/桌面模式仍为 nil 保留旧行为。

`TestInstanceToolLookupEnvDefaultsToEmpty`：验证 legacy 为 nil、实例默认返回空字符串、显式 `LookupEnv` 原样保留。

```sh
go test ./internal/boot -run TestInstanceToolLookupEnvDefaultsToEmpty -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.698s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.470s
# ok github.com/SivanCola/deepzora/engine 17.809s
```

## 后续修复：bash 登录 shell PATH 缓存键包含实例策略环境指纹

`cachedBashShellPATHWith` 的 `bashPathCache` 键仅由 `loginShellWithEnv` 的 shell 路径组成，不同实例若使用同一 shell 但 secret policy 过滤的凭据环境不同（例如配置的凭据键恰好影响环境），会复用彼此的登录 shell PATH 结果。现 `bashShellPATHCacheKey` 对实例 `policy.ProcessEnv()` 排序后与 shell 计算 SHA-256 十六进制指纹；legacy nil policy 保持原行为。

`TestBashShellPATHCacheKeyIncludesPolicyEnvironment`：不同凭据过滤策略生成不同键，nil policy 键保持 `/bin/sh`。

```sh
go test ./internal/tool/builtin -run TestBashShellPATHCacheKeyIncludesPolicyEnvironment -count=1
# ok github.com/SivanCola/deepzora/internal/tool/builtin 0.574s

go test ./internal/tool/builtin ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/tool/builtin 10.500s
# ok github.com/SivanCola/deepzora/internal/boot 121.144s
```

## 后续修复：控制器技能偏好写入绑定实例配置锁

`Controller.SetSkillEnabled` 原先在实例模式仍先调用 `config.LockUserConfigEdits()`，该函数解析全局 `UserConfigPath()` 并锁定全局配置编辑路径。现实例模式改用 `config.LockConfigFileEdits(c.userConfigPath())`（失败返回错误），只读写并按实例配置路径加锁；旧 CLI/桌面路径保持 `LockUserConfigEdits()`。

`TestSetSkillEnabledInstanceLockDoesNotUseGlobalConfigLock`：启动独立测试进程持有全局配置编辑锁并输出 `locked`，随后调用实例控制器的 `SetSkillEnabled`，断言 2 秒内成功且实例配置文件被更新。

```sh
go test ./internal/control -run 'TestSkillPreferencesUseInstanceConfigWithoutEnvMutation|TestSetSkillEnabledInstanceLockDoesNotUseGlobalConfigLock|TestInstanceControllerReadsBootConfigSnapshot' -count=1 -v
# ok github.com/SivanCola/deepzora/internal/control 0.802s

go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 227.993s

go test ./engine -count=1
# ok github.com/SivanCola/deepzora/engine 11.678s
```

## 后续修复：写目录归属与授权持久化使用注入的宿主用户目录

写目录规范化与 `${HOME}` 授权持久化原先在实例模式仍调用 `os.UserHomeDir()`（读取进程 `$HOME`）。现 `boot.Options.userHomeDir()` 优先使用注入的 `LookupEnv`，实例默认返回空字符串而不读进程环境；boot 的 executor/planner `HomeDir`、`control.Options.UserHomeDir` 和 `projectWriteAccessPersister` 都使用该值。控制器 `CheckWriteAccess` 使用注入的 `UserHomeDir`；新增 `config.PersistWorkspaceWriteAccessAt` 接收显式宿主用户目录。

`TestInstanceUserHomeDirUsesInjectedLookup` 验证 legacy 回退、实例默认空值、注入值与空查找；`TestControllerUserHomeDirScopesInstanceEnvironment` 设置进程 `HOME` 哨兵并验证实例控制器不读取它、显式注入优先、legacy 控制器保持回退；`TestPersistWorkspaceWriteAccessAtUsesExplicitUserHome` 验证授权路径按显式用户目录保存为 `${HOME}/granted`。

```sh
go test ./internal/boot -run TestInstanceUserHomeDirUsesInjectedLookup -count=1 -v
go test ./internal/control -run TestControllerUserHomeDirScopesInstanceEnvironment -count=1 -v
go test ./internal/config -run TestPersistWorkspaceWriteAccessAtUsesExplicitUserHome -count=1 -v

go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 24.536s
# ok github.com/SivanCola/deepzora/internal/boot 130.781s
# ok github.com/SivanCola/deepzora/engine 19.647s

go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 189.425s

go test ./internal/agent -count=1
# ok github.com/SivanCola/deepzora/internal/agent 31.737s
```

## 后续修复：实例记忆文档导入与重载保持实例发现选项

实例记忆加载 `memory.Load` 调用的 `instruction.Resolve` 会把宿主 OS home 的 `.deepzora/.agents/.agent/.claude` 加入用户指令导入边界，并在 `@~` 导入时读取进程 `$HOME`；同时控制器记忆写入后的 `applyWrite` 重载只传 `CWD`/`UserDir`，丢失了注入的 `LookupEnv` 与跳过选项。

现 `instruction.ResolveOptions.SkipUserHomeConventions` 启用时只保留 `UserDir` 导入边界并拒绝 `~` 导入（不调用 `os.UserHomeDir()`）；`memory.Options` 与 `memory.Set` 保留 `SkipUserHomeConventions`/`LookupEnv`，`boot.Build` 实例模式启用，控制器记忆重载和引用指令解析沿用快照字段。

- `TestSkipUserHomeConventionsRejectsHostHomeImports`：验证旧路径可导入宿主 `~/.deepzora/sentinel.md`，跳过模式拒绝相对与绝对宿主路径并产生 `import_outside_source`，实例文档正文仍加载。
- `TestLoadInstanceSkipsHostHomeConventionImports`：验证实例记忆不导入宿主 `~/.claude` 哨兵且保留跳过标记。
- `TestMemoryReloadPreservesInstanceDiscoveryOptions`：进程设置 `DEEPZORA_EXPERIMENT_NO_MEMORY=1` 且宿主放置哨兵，重载后仍保留实例 Store 与跳过标记且不导入哨兵。
- `TestInstanceBootSkipsHostInstructionConventions`：真实实例 `BuildRuntime` 后控制器 `Memory()` 含实例工作区文档、不含宿主哨兵且启用跳过标记。

```sh
go test ./internal/instruction -run TestSkipUserHomeConventionsRejectsHostHomeImports -count=1 -v
go test ./internal/memory -run TestLoadInstanceSkipsHostHomeConventionImports -count=1 -v
go test ./internal/control -run TestMemoryReloadPreservesInstanceDiscoveryOptions -count=1 -v
go test ./internal/boot -run TestInstanceBootSkipsHostInstructionConventions -count=1 -v

go test ./internal/instruction ./internal/memory ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/instruction 0.113s
# ok github.com/SivanCola/deepzora/internal/memory 4.807s
# ok github.com/SivanCola/deepzora/internal/boot 129.233s
# ok github.com/SivanCola/deepzora/engine 17.933s

go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 188.233s
```

## 后续修复：实例技能目录与配置指纹不再预读进程环境

`skill.New` 原先即使启用 `SkipUserHomeConventions` 且未传 `HomeDir`，也在构造开头调用 `os.UserHomeDir()` 读取进程主目录；`boot.runtimeConfigFingerprintForOptions` 也先调用 `config.DeepzoraHomeDir()` 再在实例分支覆盖。现技能 store 在跳过模式且无显式 `HomeDir` 时保持空值，boot 三处构造传入 `opts.userHomeDir()`；配置指纹实例分支直接使用 `opts.homeDir()`。

`TestSkipUserHomeConventionsDoesNotReadProcessHome` 设置进程 `HOME` 哨兵并验证实例 store `homeDir` 为空、显式注入优先。

```sh
go test ./internal/skill -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.195s

go test ./internal/boot -run 'TestInstanceRuntimeConfigFingerprintUsesInstanceCredentialNames|TestSkipUserHomeConventions' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.590s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.864s
# ok github.com/SivanCola/deepzora/engine 17.818s
```

## 后续修复：实例策略禁读凭据路径不再回退全局

`RuntimeForbidReadRootsWithPolicy`/实例禁读根原先无论策略来源都调用 `config.UserCredentialsPath()` 读取全局凭据文件路径。现 `secrets.Policy` 携带 `CredentialPath`，`boot.Build` 写入当前实例凭据路径，`runtimeForbidReadRootsForInstance` 在策略非空时只使用该字段（为空则不加全局凭据根）；`policy == nil` 旧路径保持原行为，桌面 `desktopSecretPolicy` 显式填入全局凭据路径。

`TestPolicyForbidReadRootsUsesInstanceCredentialPath` 在全局 home `.env` 与实例 `.env` 同时存在时验证禁读根只包含实例路径、不含全局路径，并验证未设置 `CredentialPath` 的策略不会解析全局路径。

```sh
go test ./internal/boot -run 'TestPolicyForbidReadRootsUsesInstanceCredentialPath|TestInstanceForbidReadRootsIgnoresGlobalHostSecretPaths|TestRuntimeForbidReadRoots' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.725s

go test ./internal/secrets -count=1
# ok github.com/SivanCola/deepzora/internal/secrets 9.836s

go test ./desktop -run 'Secret' -count=1
# ok github.com/SivanCola/deepzora/desktop 4.077s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 129.907s
# ok github.com/SivanCola/deepzora/engine 17.920s
```

## 后续修复：实例配置环境变量展开绑定实例查找函数

实例配置里的 `${VAR}` 展开原先经 `scopedEnvLookup` 总是先读取进程环境，引擎注入的 `LookupEnv`/实例 `.env` 不参与，且宿主环境会覆盖实例值。现 `Config.SetExpansionLookup` 为配置与插件条目绑定查找函数，`engine.buildEngineConfig` 写入引擎查找，`boot.resolveBuildSelection` 实例无快照路径使用注入查找（缺省空）；插件包合并与 `setExpansionEnv` 同步条目查找。未设置查找的旧路径保持原有行为。

- `TestSetExpansionLookupScopesPluginAndSkillExpansion`：进程 `WP04_EXPAND_TOKEN=host-sentinel` 时，注入查找使插件 URL/Authorization 与技能自定义路径使用 `injected-token`；旧配置仍展开为宿主哨兵。
- `TestEngineConfigExpansionUsesInjectedLookup`：通过 `buildEngineConfig` 验证显式 `LookupEnv` 与实例 `DataDir/.env` 均优先于宿主哨兵。
- `expandSandboxPath` 在 `Config.expansionLookup != nil` 时使用注入展开，沙箱 `allow_write`/`forbid_read` 同样不受宿主环境覆盖（扩展 `TestSetExpansionLookupScopesPluginAndSkillExpansion` 断言，旧配置保持进程环境展开）。

```sh
go test ./internal/config -run TestSetExpansionLookupScopesPluginAndSkillExpansion -count=1 -v
go test ./engine -run TestEngineConfigExpansionUsesInjectedLookup -count=1 -v

go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 26.324s
# ok github.com/SivanCola/deepzora/internal/boot 132.245s
# ok github.com/SivanCola/deepzora/engine 21.027s

go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 189.977s

go test ./internal/config -count=1
# ok github.com/SivanCola/deepzora/internal/config 14.328s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 130.877s
# ok github.com/SivanCola/deepzora/engine 18.426s
```

## 后续修复：实例技能自定义路径的 `~` 未注入时失败关闭

`skill.resolveCustomPaths` 在 `homeDir == ""` 时遇到 `~` 会把 `trimmed` 置空并回退到工作区目录，把未解析的宿主路径误当作项目内路径。现无注入 home 时直接跳过 `~`/`~/...` 条目；显式注入 home 时保持展开，普通相对路径不变。

`TestSkipUserHomeConventionsDoesNotReadProcessHome` 追加断言：实例 store 的 `~/skills` 被跳过、`relative-skills` 正确解析到工作区；注入 `/injected/home` 时 `~/skills` 展开为该目录下 `skills`。

```sh
go test ./internal/skill -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.149s

go test ./internal/boot -run 'TestInstance|TestEffect' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 39.239s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 129.133s
# ok github.com/SivanCola/deepzora/engine 18.022s
```

## 后续修复：实例宿主设置展开统一使用注入查找

`NetworkProxySpec`、`writableRoots` 与沙箱路径此前直接调用进程 `ExpandVars`。现统一经 `Config.expandHostVars`（实例绑定 `expansionLookup` 时用注入查找，旧配置保持进程环境、不吸收工作区 `.env`）。

`TestSetExpansionLookupScopesPluginAndSkillExpansion` 追加断言：`writableRoots` 与 `NetworkProxySpec().Password` 使用 `injected-token` 且不含宿主哨兵，旧配置仍展开为宿主哨兵。

```sh
go test ./internal/config -count=1
# ok github.com/SivanCola/deepzora/internal/config 13.441s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 129.392s
# ok github.com/SivanCola/deepzora/engine 18.065s
```

## 后续修复：无配置快照的实例启动绑定实例 `.env` 展开

`boot.resolveBuildSelection` 在实例模式加载显式配置时此前只把 `opts.LookupEnv`（或空查找）作为展开函数，未使用引擎同路径的实例 `.env`。现 `Options.expansionLookup()` 优先注入 `LookupEnv`、其次读取 `Paths.CredentialsPath`（不存在则跳过，不可读/损坏报错），不读取宿主进程环境。

`TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed` 增加场景：进程设置 `WP04_BOOT_EXPAND=from-host`，实例配置技能路径为 `skills-${WP04_BOOT_EXPAND}`，实例 `.env` 提供 `from-dotenv`，真实 `BuildRuntime` 发现对应技能；随后注入返回 `from-lookup` 的 `LookupEnv` 覆盖实例值，宿主 `from-host` 技能始终不被发现。

```sh
go test ./internal/boot -run TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed -count=1 -v
# ok github.com/SivanCola/deepzora/internal/boot 0.969s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.326s
# ok github.com/SivanCola/deepzora/engine 17.663s
```

## 后续修复：插件包技能根去重使用实例展开查找

插件包合并调用 `stringSliceContainsPath` 时，对已有技能路径使用进程 `ExpandVars` 与 `CanonicalSkillPath`，会在实例配置含 `${VAR}` 或 `~` 时读取宿主环境/主目录。现改为 `Config` 方法：绑定实例查找时用 `c.expandVars`，跳过无法安全解析的 `~` 条目，旧配置保持进程环境行为。

`TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup` 验证：进程哨兵 `host-sentinel` 存在时，已有路径 `${WP04_PLUGIN_ROOT_TOKEN}` 按注入值 `injected-token` 比较，因此与 `host-sentinel` 插件根不重复并成功追加；实例查找下 `~/plugins/skills` 不读取宿主 home 且保留插件根。

```sh
go test ./internal/config -run TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup -count=1 -v
# ok github.com/SivanCola/deepzora/internal/config 0.531s

go test ./internal/config -count=1
# ok github.com/SivanCola/deepzora/internal/config 13.396s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.646s
# ok github.com/SivanCola/deepzora/engine 17.987s
```

## 后续修复：内置 grep 的 Git 忽略规则使用注入环境查找

`walkIgnorer` 的全局忽略文件解析原先直接读取进程 `XDG_CONFIG_HOME`、`GIT_CONFIG_GLOBAL` 与 `os.UserHomeDir()`。现 `grepTool` 从 `Workspace.LookupEnv` 注入查找并传给 `walkIgnorer`；`globalExcludesFile`/`gitConfigPaths`/`gitConfigExcludesFile`/`expandHomeWith` 在注入查找非 nil 时只使用该查找（HOME/USERPROFILE），不再读取宿主环境；旧调用保持原行为。

`TestWalkIgnorerUsesInjectedGitConfigEnvironment`：进程设置指向宿主 `core.excludesFile` 的 `GIT_CONFIG_GLOBAL`，旧 walkIgnorer 会忽略 `ignored.txt`；注入空查找的实例 walkIgnorer 不读取宿主配置，因此不忽略目标。

```sh
go test ./internal/tool/builtin -run TestWalkIgnorerUsesInjectedGitConfigEnvironment -count=1 -v
# ok github.com/SivanCola/deepzora/internal/tool/builtin 0.554s

go test ./internal/tool/builtin -count=1
# ok github.com/SivanCola/deepzora/internal/tool/builtin 10.702s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.006s
# ok github.com/SivanCola/deepzora/engine 18.209s
```

## 后续修复：SessionDataGuard 提示路径使用注入环境查找

`NewSessionDataGuard` 在 boot 构建期间调用 `os.UserHomeDir()` 与 `os.UserConfigDir()` 生成 bash 警告提示路径，实例模式也会读取宿主环境。现新增 `NewSessionDataGuardWithEnv`，boot 传入 `opts.toolLookupEnv()`；注入查找非 nil 时只使用其 HOME/USERPROFILE/XDG_CONFIG_HOME/APPDATA 值，旧 `NewSessionDataGuard` 保留原行为。

`TestSessionGuardHintPathsUseInjectedLookup` 验证旧 guard 生成 `~/.deepzora/...` 缩写，实例空查找不生成宿主 home 缩写，注入 HOME 后按注入值缩写。

```sh
go test ./internal/tool/builtin -run TestSessionGuardHintPathsUseInjectedLookup -count=1 -v
# ok github.com/SivanCola/deepzora/internal/tool/builtin 0.411s

go test ./internal/tool/builtin -count=1
# ok github.com/SivanCola/deepzora/internal/tool/builtin 9.412s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 129.143s
# ok github.com/SivanCola/deepzora/engine 17.712s
```

## 后续修复：环境探测的 home 展开与脱敏使用注入环境查找

`environment` 的 `expandHome`/`redactHome` 原先直接调用 `os.UserHomeDir()`，boot 环境探测与 `FormatSection` 在实例模式也会读取宿主 home。现 `ProbeOptions.LookupEnv` 与 `FormatSectionWithLookup` 支持注入查找（HOME/USERPROFILE），boot 传入 `opts.toolLookupEnv()`；注入查找非 nil 时不再回退进程 home，旧调用保持原行为。

`TestProbeHomeUsesInjectedEnvironmentLookup` 验证：旧格式将宿主 home 缩写为 `~`；实例空查找保留绝对 shell 路径且不把覆盖项 `~` 展开为宿主路径；注入 home 后按注入值缩写与展开。

```sh
go test ./internal/environment -run TestProbeHomeUsesInjectedEnvironmentLookup -count=1 -v
# ok github.com/SivanCola/deepzora/internal/environment 0.312s

go test ./internal/environment -count=1
# ok github.com/SivanCola/deepzora/internal/environment 3.265s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.257s
# ok github.com/SivanCola/deepzora/engine 16.591s
```

## 后续修复：环境探测内存缓存按实例 SnapshotDir 隔离

`environment` 的进程级 `probeCache`/`probeInflightCalls` 键仅来自命令、覆盖项与禁止根，不同实例尽管各自有 `SnapshotDir` 仍会共享同一内存结果。现 `probeCacheKey` 在存在 `SnapshotDir` 时加入目录前缀用于内存缓存/in-flight，持久化快照仍使用原指纹，未配置目录的旧调用不变。

`TestProbeMemoryCacheIsScopedToSnapshotDir`：实例 A 探测 `version one` 后工具改为 `version two`，A 在 TTL 内仍返回缓存值；不同 SnapshotDir 的实例 B 重新探测返回 `version two`。

```sh
go test ./internal/environment -run TestProbeMemoryCacheIsScopedToSnapshotDir -count=1 -v
# ok github.com/SivanCola/deepzora/internal/environment 0.594s

go test ./internal/environment -count=1
# ok github.com/SivanCola/deepzora/internal/environment 3.183s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 129.453s
# ok github.com/SivanCola/deepzora/engine 17.973s
```

## 后续修复：部分 InstancePaths 不再回退全局目录

此前路径辅助在 `Paths != nil` 但字段为空时会回退全局 `config.*` 目录，可能把缺少配置的实例悄悄接到宿主全局状态。现 boot/control 的路径辅助对非 nil `Paths` 直接返回实例字段（空即空），`managedConfigPaths` 实例缺少 ConfigPath 时返回 nil，`MissingReasoningWarnStateDir` 在 StateDir 为空时返回空串；`Paths == nil` 旧行为不变。

- `TestPartialInstancePathsDoNotFallBackToGlobal`（boot/control）在全局 home 哨兵存在时断言空 `InstancePaths` 的 home/state/cache/session/stats/memory/archive/credentials/config/warn 路径均为空，legacy 选项仍使用全局路径。
- `TestPartialInstancePathsMissingWarnStateDirFailsClosed` 验证空 StateDir 不拼接相对 `state`。

```sh
go test ./internal/boot -run TestPartialInstancePathsDoNotFallBackToGlobal -count=1 -v
go test ./internal/control -run TestPartialInstancePathsDoNotFallBackToGlobal -count=1 -v
go test ./internal/config -run TestPartialInstancePathsMissingWarnStateDirFailsClosed -count=1 -v

go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 25.027s
# ok github.com/SivanCola/deepzora/internal/boot 133.972s
# ok github.com/SivanCola/deepzora/engine 20.351s

go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 189.750s
```

## 后续修复：跳过宿主技能约定时不再回退全局 Deepzora home

`skill.New` 在 `DeepzoraHomeDir == ""` 且 `HomeDir == ""` 时会调用 `config.DeepzoraHomeDir()`，即使 `SkipUserHomeConventions=true` 也读取全局 `DEEPZORA_HOME`。现跳过模式下缺少显式 home 时保持 `deepzoraHomeDir` 为空，旧模式不变。

`TestSkipUserHomeConventionsDoesNotReadProcessHome` 追加断言：设置全局 `DEEPZORA_HOME` 哨兵后，未提供 home 的实例 store `deepzoraHomeDir` 为空且不等于全局 home。

```sh
go test ./internal/skill -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.262s

go test ./internal/boot -run 'TestInstance|TestEffect' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 39.097s

go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.976s
# ok github.com/SivanCola/deepzora/engine 17.732s
```

## 后续修复：实例子代理写目录 home 回退失败关闭

`Agent.homeDir` 在写目录归一化时若 HomeDir 为空会调用 `os.UserHomeDir()`；boot 创建的子代理此前也未继承 HomeDir/StateRoot，实例子代理可能读取宿主 home。现 `agent.Options.DisableUserHomeFallback` 允许实例显式关闭回退，`SubagentRunnerOptions` 增加 HomeDir/StateRoot/DisableUserHomeFallback 并在 `subagentOptions` 传递给子代理，boot 的 executor/planner/subagent runner 均按 `opts.Paths != nil` 接线。

`TestDisableUserHomeFallbackKeepsInstanceHomeEmpty` 验证关闭回退的实例 agent `homeDir()` 为空、legacy agent 仍返回进程 home、SubagentRunner 子选项保留标记与空 HomeDir。

```sh
go test ./internal/agent -run TestDisableUserHomeFallbackKeepsInstanceHomeEmpty -count=1 -v
# ok github.com/SivanCola/deepzora/internal/agent 0.644s

go test ./internal/agent ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/agent 36.411s
# ok github.com/SivanCola/deepzora/engine 15.594s

go test ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/internal/boot 122.232s
```

## 后续修复：部分实例 home 的写授权/MCP 通知/运行计划失败关闭

`projectWriteAccessPersister`、`rememberPermissionRuleAt`、`emitProjectMCPDecisionNotice`、`finalizeBuildResult` 与 `planForPreflight` 在 home 为空时仍回退 `config.DeepzoraHomeDir()` 或全局 MCP 激活存储，部分实例（`Paths != nil` 且字段缺失）会重新读取/写入宿主全局状态；`MCPActivationPath("")` 还会生成 cwd 相对文件路径。现移除空 home 全局回退：写授权/权限授予因空路径失败关闭，MCP 通知使用空路径存储并忽略全局激活，运行计划在空 home 时跳过；`MCPActivationPath` 空 home 返回空串，`MCPActivationStore` 空路径写入/加锁返回错误。legacy 调用仍通过 `opts.homeDir()` 或显式全局 home 保持原行为。

`TestPartialInstanceHomeHelpersFailClosed`、`TestProjectMCPDecisionNoticeIgnoresGlobalActivationOnPartialInstance` 与 `TestMCPActivationPathEmptyHomeFailsClosed` 覆盖上述失败关闭路径。

```sh
go test ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/config 27.785s
# ok github.com/SivanCola/deepzora/internal/boot 208.201s
# ok github.com/SivanCola/deepzora/engine 23.637s
# ok github.com/SivanCola/deepzora/internal/control 248.113s
```

## 后续修复：插件包状态存储空 home 失败关闭

`pluginpkg.StatePath("")` 原先通过 `filepath.Join` 生成 cwd 相对路径 `plugin-packages.json`，部分实例（`Paths != nil` 且 `HomeDir` 为空）在 `/plugins` 列表或插件读取时会读到工作目录中的同名文件。现空 home 返回空路径，`LoadState`/`SaveState` 返回 `errPluginStateUnavailable`，`LoadInstalled`/`Upsert`/`SetEnabled` 失败关闭；正常实例与 legacy 非空 home 行为不变。

`TestStatePathEmptyHomeFailsClosed` 覆盖空 home 的 StatePath、LoadState、SaveState、Upsert、SetEnabled 与 LoadInstalled。

```sh
go test ./internal/pluginpkg ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/pluginpkg 1.361s
# ok github.com/SivanCola/deepzora/internal/config 23.776s
# ok github.com/SivanCola/deepzora/internal/boot 211.235s
# ok github.com/SivanCola/deepzora/engine 24.607s
# ok github.com/SivanCola/deepzora/internal/control 253.072s
```

## 后续修复：插件 Host 与动态 MCP 能力缓存限定实例目录

`Host.CacheDir()` 在缓存目录为空时总是回退全局 `config.CacheDir()`，部分实例的 scoped Host 会读取宿主缓存；`capability.LoadCachedToolsForSpecs` 在显式传入空缓存目录时也回退全局；`MCPCapabilityRuntime.UpsertServer` 读取缓存工具时完全未传缓存目录，即使完整实例也会读取宿主全局缓存。现 scoped Host 显式空目录返回空、显式空缓存目录的 catalog 返回空集、UpsertServer 传入 `r.host.CacheDir()`；legacy Host 与无参数调用保留原有全局回退。

相关测试通过：

```sh
go test ./internal/plugin ./internal/capability ./internal/agent ./engine ./internal/boot ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/plugin 26.009s
# ok github.com/SivanCola/deepzora/internal/capability 0.243s
# ok github.com/SivanCola/deepzora/internal/agent 63.686s
# ok github.com/SivanCola/deepzora/engine 27.562s
# ok github.com/SivanCola/deepzora/internal/boot 220.725s
# ok github.com/SivanCola/deepzora/internal/control 260.586s
```

## 后续修复：实例钩子加载空 home 失败关闭

`hook.deepzoraHomeForOptions` 在 `DeepzoraHomeDir` 为空时回退全局 `config.DeepzoraHomeDir()` 或 OS home，部分实例可能加载宿主全局 settings.json 与全局插件钩子。现 `LoadOptions.FailClosedGlobalHome` 禁用该回退，`Load`/`Inspect` 在空 home 时不读取全局设置；boot 对实例传入该标记。legacy 调用保持原行为。

```sh
go test ./internal/hook ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/hook 0.652s
# ok github.com/SivanCola/deepzora/internal/boot 210.146s
# ok github.com/SivanCola/deepzora/engine 22.651s
# ok github.com/SivanCola/deepzora/internal/control 251.181s
```

## 后续修复：实例 install_source 路径与配置写入绑定实例

`install_source` 在 boot 中无条件注册，但此前只传 `ProjectRoot`，NewTool 会按进程环境解析 `os.UserHomeDir`/`config.DeepzoraHomeDir()`/`config.UserConfigPath()`，导致嵌入实例可通过工具安装技能/插件或写入宿主全局 `config.toml`；且实例自定义配置路径不在 `isUserConfigPath` 候选列表，`SaveTo` 会按 project delta 渲染并丢弃 user-source 插件。现实例选项显式绑定实例 Deepzora home 与配置路径（空值失败关闭），全局 MCP/技能/插件写入落到实例目录，配置编辑使用 `RenderScopeUser` 的无凭据变体，不把宿主 `.env` 凭据加载进进程环境；控制器技能偏好实例写入同样按用户作用域保存。

`TestInstanceInstallScopesGlobalSkillAndConfigToInstancePaths`、`TestInstanceInstallWritesGlobalMCPToInstanceConfig`、`TestPartialInstanceInstallDoesNotFallBackToGlobalConfig` 覆盖上述行为。另外 `install_source` 的已注册技能根展开改用导出方法 `Config.ExpandVars`，实例加载配置后绑定 `Options.LookupEnv`（boot 传入实例展开查找），不再读取宿主进程环境变量。

```sh
go test ./internal/installsource ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/installsource 2.522s
# ok github.com/SivanCola/deepzora/internal/config 24.461s
# ok github.com/SivanCola/deepzora/internal/boot 215.752s
# ok github.com/SivanCola/deepzora/engine 25.021s
# ok github.com/SivanCola/deepzora/internal/control 256.842s
```

## 后续修复：实例技能路径规范化不读取宿主环境

`skill.New` 与 `Store.roots` 之前对所有路径调用 `config.CanonicalSkillPath`，该方法会通过 `ExpandVars` 读取宿主进程环境并用 `os.UserHomeDir` 展开 `~`；实例模式下传入 `${VAR}` 插件根或排除路径时会读取宿主环境。现跳过宿主约定目录的 store 使用本地 `canonicalSkillPathNoHost`（只做绝对化、符号链接与清理），`normalizePluginPaths` 与 `roots` 使用同一绑定函数；legacy store 仍保持 `CanonicalSkillPath` 行为。

```sh
go test ./internal/skill ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.341s
# ok github.com/SivanCola/deepzora/internal/boot 211.489s
# ok github.com/SivanCola/deepzora/engine 23.232s
# ok github.com/SivanCola/deepzora/internal/control 251.775s
```

## 后续修复：实例历史搜索缺少缓存目录时失败关闭

boot 在实例模式使用 `filepath.Join(opts.cacheDir(), "history-search", "v1.sqlite")` 作为私有历史索引路径；部分实例缓存目录为空时会得到 cwd 相对路径，空目录回退还可能使用进程共享索引。现 `history.Options.RequirePrivateCatalog` 禁止空目录回退 `processHistoryCatalog`，`NewIndexedSearcher` 返回 initErr 实例，`Search`/`Around` 失败、`IndexStatus` 为 `unavailable`，`Close` 不触碰共享索引；boot 实例接线并仅在缓存目录非空时设置私有路径。

```sh
go test ./internal/history ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/history 66.889s
# ok github.com/SivanCola/deepzora/internal/boot 227.604s
# ok github.com/SivanCola/deepzora/engine 32.290s
# ok github.com/SivanCola/deepzora/internal/control 272.306s
```

## 后续修复：无 home 实例创建全局技能失败关闭

`skill.Store.globalSkillsRoot` 在两个 home 均为空时通过 `filepath.Join("", ".deepzora", "skills")` 得到 cwd 相对路径，bare 实例创建技能会写进当前工作目录。现空 home 返回空串并由 `CreateWithContent` 报错失败关闭；显式 `DeepzoraHomeDir` 或 `HomeDir` 保持原路径。

```sh
go test ./internal/skill ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/skill 2.313s
# ok github.com/SivanCola/deepzora/internal/boot 207.191s
# ok github.com/SivanCola/deepzora/engine 22.660s
# ok github.com/SivanCola/deepzora/internal/control 248.931s
```

## 后续修复：boot 动态 MCP 插件规格携带实例 BaseEnv

`PluginSpecOptions` 之前没有携带实例子进程环境，`pluginSpecFromEntryWithOptions` 构造的 spec `BaseEnv` 为空；boot 仅在启动配置/额外 spec 批次时补写 `BaseEnv`，`install_source` 的动态 `ConnectMCP` 回调等之后构造的 spec 会落回 legacy 进程环境与全局 stdio shell PATH。现把 `secretPolicy.ProcessEnv()` 放入 `PluginSpecOptions.BaseEnv` 并在构造 spec 时复制，动态回调与实例缓存键隔离路径一致；legacy 选项保持原行为。

```sh
go test ./internal/boot ./engine ./internal/control ./internal/installsource -count=1
# ok github.com/SivanCola/deepzora/internal/boot 210.586s
# ok github.com/SivanCola/deepzora/engine 23.356s
# ok github.com/SivanCola/deepzora/internal/control 253.170s
# ok github.com/SivanCola/deepzora/internal/installsource 8.032s
```

## 后续修复：install_source 实例 MCP 条目绑定实例变量展开

`install_source` 在实例模式构造的 MCP `PluginEntry` 没有绑定实例展开查找，`ConnectMCP` 回调中的 `pluginSpecFromEntryWithOptions` 调用 `ExpandedPlugin()` 时会读取宿主进程环境变量。现新增 `PluginEntry.WithExpansionLookup`，`mcpEntryAction` 在实例模式绑定工具的 `LookupEnv`（缺省空查找），连接时按实例值展开、落盘保留原始 `${VAR}` 占位；legacy 条目保持原行为。

```sh
go test ./internal/installsource ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/installsource 1.971s
# ok github.com/SivanCola/deepzora/internal/config 23.004s
# ok github.com/SivanCola/deepzora/internal/boot 210.569s
# ok github.com/SivanCola/deepzora/engine 24.470s
# ok github.com/SivanCola/deepzora/internal/control 253.109s
```

## 后续修复：控制器直接 MCP spec 携带实例 BaseEnv

`control.mcpSpec` 构造的 spec 经 boot `MCPConfigureSpec` 补充了 LaunchManager、ConfigSource、超时与隔离策略，但未设置 `BaseEnv`；`ConnectConfiguredMCPServer` 等实例控制器动态路径启动 stdio MCP 时会回退 legacy 进程环境。现抽出 `configureControllerMCPSpec` 统一应用这些字段并复制实例 `BaseEnv`，boot 回调使用该函数。

```sh
go test ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/boot 209.067s
# ok github.com/SivanCola/deepzora/engine 23.591s
# ok github.com/SivanCola/deepzora/internal/control 251.710s
```

## 后续修复：boot 装配期 git 子进程使用实例 secrets 策略

boot 的 `workspaceRepo` 在配置加载与 `secretPolicy` 填充之前执行，装配上下文没有携带实例策略，`gitcmd.envFromContext` 回退到进程级 legacy 策略。现把 `workspaceRepo` 移到策略填充之后，并在执行前 `ctx = secrets.WithPolicy(ctx, secretPolicy)`；后续装配期子进程同样继承该上下文策略。

```sh
go test ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/boot 209.237s
# ok github.com/SivanCola/deepzora/engine 23.393s
# ok github.com/SivanCola/deepzora/internal/control 252.121s
```

## 后续修复：boot 钩子运行器绑定实例 secrets 策略

控制器部分钩子调用（`SessionStart`、`SessionEnd`、`StopResult` 等）使用 `context.Background()`，`hookProcessEnv` 未发现上下文策略时会回退进程级 legacy 策略。现 `hook.RuntimeOptions.ProcessEnv` 允许 boot 在创建钩子运行器时绑定实例 `secretPolicy.ProcessEnv`，默认 spawner 通过 `hookRuntimeEnv` 优先使用绑定环境；legacy 命令钩子运行器不绑定，保持原行为。

```sh
go test ./internal/hook ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/hook 0.656s
# ok github.com/SivanCola/deepzora/internal/boot 206.900s
# ok github.com/SivanCola/deepzora/engine 22.237s
# ok github.com/SivanCola/deepzora/internal/control 248.165s
```

## 后续修复：控制器直接入口附加实例 secrets 策略

`RunTurnWithRaw` 和 `RunSubagentProfile` 是绕过 `startTurnLocked` 的直接入口，之前未将控制器持有的 `secretPolicy` 写入上下文；直接调用的同步回合与 headless 子代理工具子进程会回退进程级 legacy 策略。现两个入口都执行 `secrets.WithPolicy(ctx, c.secretPolicy)`。

```sh
go test ./internal/control ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 195.814s
# ok github.com/SivanCola/deepzora/engine 17.528s
```

## 后续修复：维护回合上下文附加实例 secrets 策略

`beginMaintenance` 直接接收调用方上下文，未附加控制器 `secretPolicy`；直接调用 `Compact`/`SummarizeFrom` 等维护入口时子进程策略可能回退 legacy。现在入口统一执行 `parent = secrets.WithPolicy(parent, c.secretPolicy)`。

```sh
go test ./internal/control ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 194.260s
# ok github.com/SivanCola/deepzora/engine 17.614s
```

## 后续修复：环境探测命令解析使用注入 PATH

环境探测 `runProbe` 之前通过 `exec.LookPath` 解析探针命令，实例即使注入 `LookupEnv` 仍会命中宿主 PATH。现新增 `lookPathInLookup`：注入查找非 nil 时仅按注入 `PATH`/`PATHEXT` 查找；为空则返回 not found；legacy `LookupEnv == nil` 保持 `exec.LookPath`。

```sh
go test ./internal/environment ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/environment 1.773s
# ok github.com/SivanCola/deepzora/internal/boot 207.025s
# ok github.com/SivanCola/deepzora/engine 23.160s
# ok github.com/SivanCola/deepzora/internal/control 249.969s
```

## 后续修复：LSP 语言服务器解析使用实例环境 PATH

`lsp.resolveCommand` 之前仅调用 `exec.LookPath`，嵌入式实例的 LSP 管理器即使绑定了实例 `processEnv` 仍会从宿主 PATH 查找语言服务器。现在有 `processEnv` 时按实例环境中的 `PATH`/`PATHEXT` 查找并校验可执行文件，缺失时返回原有 `notInstalledError`；legacy 管理器保持原行为。

```sh
go test ./internal/lsp ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/lsp 0.141s
# ok github.com/SivanCola/deepzora/internal/boot 208.274s
# ok github.com/SivanCola/deepzora/engine 22.869s
# ok github.com/SivanCola/deepzora/internal/control 250.574s
```

## 后续修复：内置 grep 的 ripgrep 解析使用注入 PATH

`builtin.ResolveSearch` 在未配置 `rg_path` 时通过 `exec.LookPath("rg")` 读取宿主 PATH，实例即使注入 `LookupEnv` 也会命中宿主 rg。现在新增 `ResolveSearchWithEnv`，boot 实例传入 `opts.toolLookupEnv()`；注入查找非 nil 且 PATH 为空时返回未找到并回退 native scanner，legacy 保持原行为。

```sh
go test ./internal/tool/builtin ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/tool/builtin 17.138s
# ok github.com/SivanCola/deepzora/internal/boot 207.117s
# ok github.com/SivanCola/deepzora/engine 22.803s
# ok github.com/SivanCola/deepzora/internal/control 249.746s
```

## 后续修复：bash 登录 shell 解析使用注入 PATH

`loginShellWithEnv` 在注入 `lookupEnv` 时仍对裸 `SHELL` 值调用 `exec.LookPath`，实例查找覆盖只影响环境变量读取而不影响宿主 PATH 解析。现在新增 `lookPathWithEnvLookup`，按注入的 `PATH`/`PATHEXT` 查找 `SHELL`，为空时落入标准 shell 兜底；legacy `lookupEnv == nil` 保持原行为。

```sh
go test ./internal/tool/builtin ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/tool/builtin 14.441s
# ok github.com/SivanCola/deepzora/internal/boot 210.488s
# ok github.com/SivanCola/deepzora/engine 23.298s
# ok github.com/SivanCola/deepzora/internal/control 252.624s
```

## 后续修复：PDF 提取工具解析使用实例环境 PATH

`extractPDFTextDefaultEnv` 在提供实例 `processEnv` 时运行子进程已使用实例环境，但 `pdftotext` 与 Python 的可执行文件仍通过 `exec.LookPath` 从宿主 PATH 解析。现在新增 `lookPathInProcessEnv` 与 `findPythonWithLookup`，按实例环境的 `PATH`/`PATHEXT` 查找并校验可执行文件；无 `processEnv` 的 legacy 路径保持原行为。

```sh
go test ./internal/control ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 196.527s
# ok github.com/SivanCola/deepzora/engine 17.399s
```

## 后续修复：Linux 剪贴板工具解析使用实例环境 PATH

Linux 剪贴板图像读取在传入实例 `processEnv` 时子进程环境已使用实例策略，但 `wl-paste`/`xclip` 仍由 `lookClipboardTool`（宿主 `exec.LookPath`）解析。现 `processEnv != nil` 时复用 `lookPathInProcessEnv` 按实例 `PATH`/`PATHEXT` 解析，legacy 与测试替身保持原路径。

```sh
go test ./internal/control ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 195.149s
# ok github.com/SivanCola/deepzora/engine 17.655s
```

## 后续修复：技能监听 helper 子进程绑定实例环境

技能监听 helper（Windows 默认与 ForceHelper 测试路径）以 `append(os.Environ(), watchHelperEnv+"=1")` 启动，嵌入式实例的 helper 进程会继承完整宿主环境。现 `skillwatch.Options.ProcessEnv` 可绑定实例环境，`helperProcessEnv` 复制后追加标记，`helperStarter` 统一供原生/Windows 后端使用；boot 自建服务传入 `secretPolicy.ProcessEnv`，legacy 与宿主共享服务保持原行为。

```sh
go test ./internal/skill/... ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/skill 7.607s
# ok github.com/SivanCola/deepzora/internal/skill/skillwatch 7.201s
# ok github.com/SivanCola/deepzora/internal/boot 205.702s
# ok github.com/SivanCola/deepzora/engine 22.000s
# ok github.com/SivanCola/deepzora/internal/control 247.850s
```

## 后续修复：配置技能路径变更使用实例展开查找

`Config.AddSkillPath` 等技能路径变更此前调用包级 `CanonicalSkillPath`，会通过 `ExpandVars` 与 `os.UserHomeDir` 读取宿主进程环境；实例配置（尤其 `install_source` 写入）在含 `${VAR}`/`~` 时可能展开宿主值或丢弃写入。现新增绑定 `Config.canonicalSkillPath`，使用实例 `c.expandVars` 并跳过无法解析的 `~` 路径，全部相关方法和插件技能根归属统一使用；legacy 配置保持原行为。

```sh
go test ./internal/config ./internal/installsource ./internal/skill ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/config 21.543s
# ok github.com/SivanCola/deepzora/internal/installsource 3.038s
# ok github.com/SivanCola/deepzora/internal/skill 4.618s
# ok github.com/SivanCola/deepzora/internal/boot 209.761s
# ok github.com/SivanCola/deepzora/engine 23.564s
# ok github.com/SivanCola/deepzora/internal/control 252.797s
```

## 后续修复：插件包技能根去重候选路径使用实例查找

`Config.stringSliceContainsPath` 实例分支此前仅对已有条目使用实例展开，候选路径仍调用包级 `CanonicalSkillPath`（内部 `ExpandVars` 读取进程环境、`os.UserHomeDir` 读取宿主 home）。现实例分支对候选与已有路径统一调用 `Config.canonicalSkillPath`，无法解析的 `~` 路径回落为精确字符串比较；legacy 分支保持原行为。`TestPluginPackageSkillRootDedupUsesInstanceExpansionLookup` 新增候选 `${VAR}` 命中与宿主哨兵不命中断言。

```sh
go test ./internal/config ./internal/installsource ./internal/skill ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/config 22.461s
# ok github.com/SivanCola/deepzora/internal/installsource 2.817s
# ok github.com/SivanCola/deepzora/internal/skill 4.218s
# ok github.com/SivanCola/deepzora/internal/boot 211.285s
# ok github.com/SivanCola/deepzora/engine 23.967s
# ok github.com/SivanCola/deepzora/internal/control 253.390s
```

## 后续修复：实例 ConfigSnapshot 绑定实例展开查找

`resolveBuildSelection` 仅在加载实例配置文件时绑定 `expansionLookup`；当宿主直接传入 `ConfigSnapshot` 且 `Paths != nil` 时快照可能保持未绑定，`PluginEntry.ExpandedPlugin` 等 `${VAR}` 展开会回退宿主进程环境。现在对带实例路径的快照统一补齐绑定（调用方已绑定的查找不覆盖），并新增 `TestInstanceConfigSnapshotBindsInstanceExpansionLookup` 覆盖未绑定快照按实例查找展开、已绑定快照保持调用方查找。

```sh
go test ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/config 33.335s
# ok github.com/SivanCola/deepzora/internal/boot 212.058s
# ok github.com/SivanCola/deepzora/engine 25.778s
# ok github.com/SivanCola/deepzora/internal/control 254.839s
```

## 后续修复：重建保留宿主秘密路径保护

`boot.Rebuild` 继承应用上限、内置工具选择与环境查找，但未携带旧控制器的宿主秘密命名空间（例如桌面团队槽与 Bot 凭据），宿主仅提供配置派生选项时会丢失实例读保护。现新增 `Controller.HostSecretPaths()` 并在 `inheritRuntimeLimits` 合并进 `opts.HostSecretPaths`，由 boot 构建实例策略时解析去重；扩展 `TestInheritRuntimeLimitsPreservesExplicitEmptyAndLookup` 覆盖继承断言。

```sh
go test ./internal/control ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 252.503s
# ok github.com/SivanCola/deepzora/internal/boot 208.335s
# ok github.com/SivanCola/deepzora/engine 22.253s
```

## 后续修复：Windows shell 候选发现使用注入环境

`buildShellSnapshotWithEnv` 在 Windows 分支此前仍让 `windowsPowerShellCandidates()` 与 `windowsStandardGitRoots()` 直接 `os.Getenv` 读取宿主 `ProgramFiles`/`ProgramW6432`/`ProgramFiles(x86)`/`LOCALAPPDATA`/`SystemRoot`/`windir`/`ProgramData`/`USERPROFILE`。现新增 `windowsPowerShellCandidatesWithEnv`、`windowsStandardGitRootsWithEnv`、`windowsBashCandidateSourcesWithEnv` 与 `windowsEnvValue`，实例传入的 `processEnv` 优先且不回退宿主环境；legacy 包装保持 nil 回退。`TestWindowsShellCandidatesUseInjectedEnvironment` 断言注入根路径进入候选、宿主临时哨兵不进入。

```sh
go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestShell|TestWindows' -count=1
# ok github.com/SivanCola/deepzora/internal/sandbox 0.429s
go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 127.938s
# ok github.com/SivanCola/deepzora/engine 17.259s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/sandbox
# compiled（仅编译，未在 Windows 运行）
```

## 后续修复：实例 shell 查找使用注入 PATH

`buildShellSnapshotWithEnv` 之前无论是否注入 `processEnv` 都使用宿主 `exec.LookPath`（并传给 Windows bash/git 候选发现与 PowerShell 查找），实例可能命中宿主 PATH。现新增 `lookPathInProcessEnv` 按注入 `PATH`/`PATHEXT` 解析（带可执行位检查），在 `processEnv` 非 nil 时替换 `snap.lookPath` 与候选查找；空注入 PATH 返回 `exec.ErrNotFound`，不回退宿主。`TestShellLookPathUsesInjectedPath` 覆盖 Windows/Linux 模拟查找与空 PATH 失败关闭。

```sh
go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestShellLookPathUsesInjectedPath|TestShell|TestWindows' -count=1
# ok github.com/SivanCola/deepzora/internal/sandbox 0.328s
go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 129.534s
# ok github.com/SivanCola/deepzora/engine 17.398s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/sandbox
# compiled（仅编译，未在 Windows 运行）
```

## 后续修复：直接 shell 入口绑定实例 secrets 策略环境

`Controller.runShell`（`!` 命令与桌面 `RunShellForTab`）此前未给 `shellrun.Request.Env` 赋值，`os/exec` 在 `cmd.Env == nil` 时继承宿主完整环境，绕过实例 `secrets.Policy`。现绑定 `c.secretPolicy.ProcessEnv()`，与 bash 工具一致过滤实例凭据键与 `filter_subprocess_env`；`TestRunShellUsesInstanceSecretPolicyEnv` 验证宿主哨兵与实例哨兵均不进入直接 shell 子进程。

```sh
go test ./internal/control -run 'TestRunShellUsesInstanceSecretPolicyEnv|TestRunShell_EmitsEvents|TestSubmit_BangPrefix' -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.712s
go test ./internal/control ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 252.887s
# ok github.com/SivanCola/deepzora/internal/boot 210.996s
# ok github.com/SivanCola/deepzora/engine 23.669s
```

## 后续修复：Windows 树杀子进程复用实例环境

`setShellKillTree` 在 Windows 启动 `taskkill /F /T` 时未设置 `Env`，取消实例 PDF 子进程时 `taskkill` 会继承宿主完整环境。现复用父命令环境 `kill.Env = cmd.Env`（父命令已绑定实例 `secrets.Policy` 环境时同样过滤凭据）。本机仅做交叉编译：

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/control
# compiled（仅编译，未在 Windows 运行）
go test ./internal/control -run 'TestRunShellUsesInstanceSecretPolicyEnv' -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.658s
```

## 后续修复：部分实例路径命令根失败关闭

`CommandRootsForRootWithPaths` 此前只在 `paths != nil && paths.HomeDir != ""` 时启用实例分支，部分实例路径（`InstancePaths{}`、缺 `HomeDir`）会落入 legacy 分支读取全局插件包命令、宿主 home 约定目录与用户配置/支持目录。现任意 `paths != nil` 都走实例分支：`HomeDir` 为空时只保留工作区约定命令目录；测试扩展断言无全局路径、无插件命令且保留工作区目录。

```sh
go test ./internal/config -run 'TestCommandRootsForInstanceIsolateGlobalHome|TestCommandDirsWithoutPluginState' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.422s
go test ./internal/config ./internal/boot ./internal/control ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 19.327s
# ok github.com/SivanCola/deepzora/internal/boot 209.021s
# ok github.com/SivanCola/deepzora/internal/control 251.647s
# ok github.com/SivanCola/deepzora/engine 24.484s
```

## 后续修复：空白实例根路径失败关闭

`NewInstancePaths("")` 此前经 `filepath.Clean` 得到 `.`，会把 Root/HomeDir/StateDir/MemoryDir 等解析为相对宿主当前目录的路径。现空或纯空白 root 返回空 `InstancePaths{}`，下游按缺失字段失败关闭；`TestNewInstancePathsBlankRootFailsClosed` 覆盖空与空白输入。

```sh
go test ./internal/config -run 'TestPartialInstancePathsMissingWarnStateDirFailsClosed|TestNewInstancePathsBlankRootFailsClosed' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.571s
go test ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/config 19.273s
# ok github.com/SivanCola/deepzora/internal/boot 206.754s
# ok github.com/SivanCola/deepzora/engine 23.623s
# ok github.com/SivanCola/deepzora/internal/control 250.237s
```

## 后续修复：hook 解释器解析使用实例环境

hook `spawnShellCommand` 此前对 POSIX `sh`/`bash` 直接按名称启动、PowerShell 与 Windows 默认 shell 调用全局 `sandbox.ResolveShell`/缓存，实例 hooks 会按宿主 PATH 选择解释器。现 sandbox 导出 `LookPathWithEnv`/`ResolveExplicitBashWithEnv`，hook 在 `RuntimeOptions.ProcessEnv` 非 nil 时按实例环境解析 sh/bash/PowerShell/Windows 默认 shell；空注入 PATH 失败关闭。`TestHookShellResolutionUsesInjectedEnvironment` 通过临时 `bash` 脚本验证实例 PATH 命中与空 PATH 拒绝。

```sh
go test ./internal/hook ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/hook 0.728s
# ok github.com/SivanCola/deepzora/internal/boot 129.710s
# ok github.com/SivanCola/deepzora/engine 18.046s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook ./internal/sandbox
# compiled（仅编译，未在 Windows 运行）
```

## 后续修复：hook exec 模式命令与 Windows 兼容分支使用实例环境

`spawnExecCommand` 对 exec 模式裸命令此前直接 `proc.CommandContext`，`os/exec` 会按宿主 PATH 解析；Windows 的 POSIX-shell 兼容分支也调用全局 `resolveWindowsHookBash`。现实例 `ProcessEnv` 非 nil 时统一经 `sandbox.LookPathWithEnv`/`resolveWindowsHookBashWithEnv` 解析，空 PATH 失败关闭；扩展 `TestHookShellResolutionUsesInjectedEnvironment` 覆盖注入工具执行与空 PATH 拒绝。

```sh
go test ./internal/hook -count=1
# ok github.com/SivanCola/deepzora/internal/hook 1.278s
go test ./internal/hook ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/hook 0.862s
# ok github.com/SivanCola/deepzora/internal/boot 130.921s
# ok github.com/SivanCola/deepzora/engine 18.155s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook
# compiled（仅编译，未在 Windows 运行）
```

## 后续修复：Windows hook 批处理路径 cmd.exe 使用实例环境

Windows hook 的批处理/argv 批处理与 `cmd` 兼容分支此前用 `proc.CommandContext(ctx, "cmd.exe")` 按宿主 PATH 解析。现新增 WithEnv 变体并在实例 `ProcessEnv` 非 nil 时经 `sandbox.LookPathWithEnv("cmd.exe", ...)` 解析；空环境返回未匹配/拒绝，legacy 包装保持 nil 行为。本机仅交叉编译：

```sh
go test ./internal/hook -count=1
# ok github.com/SivanCola/deepzora/internal/hook 1.276s
go test ./internal/hook ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/hook 0.782s
# ok github.com/SivanCola/deepzora/internal/boot 127.769s
# ok github.com/SivanCola/deepzora/engine 17.831s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook
# compiled（仅编译，未在 Windows 运行）
```

## 后续修复：hook CheckRuntime 使用实例环境

`CheckRuntime` 对 Windows Bash 依赖的预检此前固定传入全局 `resolveWindowsHookBash`。现 `RuntimeOptions.ProcessEnv` 非 nil 时改用 `resolveWindowsHookBashWithEnv`，预检与执行使用同一实例环境判定；legacy nil 保持原缓存行为。

```sh
go test ./internal/hook -count=1
# ok github.com/SivanCola/deepzora/internal/hook 1.230s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/hook
# compiled（仅编译，未在 Windows 运行）
```

## 后续修复：相对实例根路径失败关闭

`NewInstancePaths` 对相对 root 仍会生成相对实例路径，违反绝对路径契约并依赖宿主 cwd。现非绝对 root 返回空布局失败关闭；测试覆盖相对根输入。

```sh
go test ./internal/config -run 'TestNewInstancePathsBlankRootFailsClosed|TestPartialInstancePathsMissingWarnStateDirFailsClosed' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.459s
go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 18.459s
# ok github.com/SivanCola/deepzora/internal/boot 129.770s
# ok github.com/SivanCola/deepzora/engine 18.679s
```

## 后续修复：RunShell 实例回退不使用全局 shell 缓存

`Controller.runShell` 在未持有预解析 shell 时此前无条件调用全局 `sandbox.ResolveShell`（读取进程级 inventory 缓存）。现实例控制器（`c.paths != nil`）改用 `ResolveShellWithEnv(..., c.secretPolicy.ProcessEnv)` 现场按实例策略环境解析；legacy 保持原回退。

```sh
go test ./internal/control -run 'TestRunShellUsesInstanceSecretPolicyEnv|TestRunShell_EmitsEvents' -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.782s
go test ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/control 189.288s
```

## 后续修复：部分实例空 home 的 bot-channels 路径失败关闭

`boot.build` 对 `Paths != nil` 且 `HomeDir == ""` 的部分实例仍执行 `filepath.Join("", "bot-channels")` 得到相对路径，注册为宿主秘密路径并从 cwd 相对路径读取 bot 凭据。现 `botChannelsDir` 对空/空白 home 返回空，boot 跳过 bot-channels 安装与登记；`TestPartialInstanceBotChannelsFailClosed` 覆盖空输入与实例路径。

```sh
go test ./internal/boot -run 'TestPartialInstanceBotChannelsFailClosed|TestPartialInstancePathsDoNotFallBackToGlobal|TestPartialInstanceHomeHelpersFailClosed' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.730s
go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 130.892s
# ok github.com/SivanCola/deepzora/engine 17.807s
```

## 后续修复：实例启动不预热全局输出风格目录

`boot.build` 先无条件调用 `outputstyle.Dirs()` 再在实例路径下覆盖为 `DirsForRoot`，导致实例启动仍读取宿主 `DEEPZORA_HOME`/OS home。现按 `opts.Paths` 分支直接选择 `DirsForRoot` 或 legacy `Dirs`。

```sh
go test ./internal/boot -run 'TestInstanceBootScopesPromptStyleAndMCPActivation|TestDirsForRootUsesExplicitInstanceAndWorkspace|TestPartialInstance' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.766s
go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 128.378s
# ok github.com/SivanCola/deepzora/engine 16.694s
```

## 后续修复：实例 ConfigSnapshot 晚追加插件同步展开查找

调用方先 `SetExpansionLookup` 再追加 `PluginEntry` 时，追加条目未绑定实例查找，`ExpandedPlugin` 会读取宿主 env；`resolveBuildSelection` 早先仅在快照未绑定时设置。现对已有 lookup 也重新 `SetExpansionLookup` 同步插件，扩展测试验证 late plugin 使用调用方查找。

```sh
go test ./internal/boot -run 'TestInstanceConfigSnapshotBindsInstanceExpansionLookup|TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.818s
go test ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/boot 134.335s
# ok github.com/SivanCola/deepzora/engine 17.938s
```

## 后续修复：实例控制器重载配置绑定展开查找

实例控制器在无 `ConfigSnapshot` 时从 `ConfigPath` 重新加载配置，此前未绑定实例展开查找，`configuredMCPServer` 等条目的 `ExpandedPlugin` 会读取宿主 env。现 `control.Options.ExpansionLookup` 由 boot 传入 `cfg.ExpansionLookup()`，`commandConfig`/`skillPreferenceConfig` 加载后绑定；测试覆盖注入 URL 展开与宿主哨兵隔离。

```sh
go test ./internal/control -run 'TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig' -count=1
# ok github.com/SivanCola/deepzora/internal/control 0.797s
go test ./internal/control ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/control 224.301s
# ok github.com/SivanCola/deepzora/internal/boot 193.187s
# ok github.com/SivanCola/deepzora/engine 22.280s
```

## 后续修复：引擎 SDK 通用展开不回落宿主进程环境

`engine.buildEngineConfig` 此前用同一个 `lookup` 解析 `Provider.APIKeyEnv` 和 `${VAR}` 展开，二者都在未注入 `LookupEnv` 且无 `.env` 值或值缺失时回退 `os.Getenv`。现拆分为 `credentialLookup`（仅 `Provider.APIKeyEnv` 保留文档化的宿主进程 env 回退）与 `expansionLookup`（只读 `Options.LookupEnv` 与实例 `DataDir/.env`，绑定到 `Config.SetExpansionLookup`），宿主 env 不再泄漏到插件 URL/Headers 或技能路径。新增 `TestEngineConfigExpansionNeverFallsBackToHostProcessEnv` 同时覆盖两条语义。

```sh
go test ./engine -run 'TestEngineConfigExpansion|TestEngineLoadsExplicitConfigFile|TestEngineAutoLoadsDataDirConfig' -count=1
# ok github.com/SivanCola/deepzora/engine 2.635s
go test ./engine ./internal/boot -count=1
# ok github.com/SivanCola/deepzora/engine 17.041s
# ok github.com/SivanCola/deepzora/internal/boot 157.243s
```

## 后续修复：插件 Host 安装缓存写入遵循实例缓存作用域

`plugin.Host.InstallAndConnectWithLifecycle` 此前在连接成功后调用 `SaveCachedSchema`，即使 Host 由 `NewHostWithProfileAndCacheDir` 创建或实例缓存目录为空，也会写入进程全局 `config.CacheDir()`。现改为 `SaveCachedSchemaForProfileAt(h.CacheDir(), h.Profile(), ...)`：实例 Host 只写自己的缓存且空目录失败关闭，legacy/CLI Host 的 `h.CacheDir()` 回退全局缓存保持原位置。新增 `TestScopedHostInstallWritesOnlyInstanceSchemaCache` 使用真实本地 HTTP MCP 夹具验证实例写入与全局零写入。

```sh
go test ./internal/plugin -run 'TestSchemaCacheAndStartupStatsUseInjectedCacheDir|TestScopedHostInstallWritesOnlyInstanceSchemaCache' -count=1
# ok github.com/SivanCola/deepzora/internal/plugin 0.799s
go test ./internal/plugin ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/plugin 36.801s
# ok github.com/SivanCola/deepzora/internal/boot 190.729s
# ok github.com/SivanCola/deepzora/engine 17.886s
```

## 后续修复：实例配置 Provider 凭据按实例查找解析并冻结

实例无 `ConfigSnapshot` 时从 `ConfigPath` 经 `LoadConfigFileSnapshot` 装载的快照 Provider 凭据未解析；`resolveBuildConfiguration` 随后调用 `FreezeProviderCredentials`，其中 `ProviderEntry.APIKey()` 会经 `storedCredentialValue` 读取进程全局 `~/.deepzora/.env`，既忽略实例 `.env`，又会把宿主全局密钥带入实例认证判断。现新增 `Config.FreezeProviderCredentialsWithLookup(lookup)`，并在 `resolveBuildSelection` 的实例分支于原冻结前按实例 `LookupEnv`/实例 `.env` 解析未固定凭据并冻结；SDK 已固定凭据保持不变。新增 `TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly`：仅全局 `.env` 有密钥时实例认证缺失，写入实例 `.env` 后认证就绪。

```sh
go test ./internal/boot -run 'TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly|TestInstanceBootWithoutSnapshotUsesInstanceConfigOrFailsClosed|TestInstanceConfigSnapshotBindsInstanceExpansionLookup' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 3.192s
go test ./internal/config ./internal/boot ./engine ./internal/control -count=1
# ok github.com/SivanCola/deepzora/internal/config 46.353s
# ok github.com/SivanCola/deepzora/internal/boot 338.667s
# ok github.com/SivanCola/deepzora/engine 42.305s
# ok github.com/SivanCola/deepzora/internal/control 357.560s
```

## 后续修复：冻结 Provider 凭据源标签不回查全局凭据库

`ProviderEntry.APIKeySourceLabel` 在 `APIKeyEnv` 非空且已解析 key 为空时会调用 `ResolveCredentialForRootGlobalFirst`；实例 Provider 冻结缺失凭据后，模型工厂仍会因此读取宿主全局 `.env` 获取来源标签。现冻结条目直接按 `resolvedAPIKey`/`resolvedSource` 返回（缺失返回空），并新增 `TestFrozenProviderAPIKeySourceLabelIgnoresGlobalCredentialStore` 验证全局哨兵文件不被读取、实例来源标签正确。

```sh
go test ./internal/config -run 'TestFrozenProviderAPIKeySourceLabelIgnoresGlobalCredentialStore' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.573s
go test ./internal/boot -run 'TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.740s
go test ./internal/config ./internal/boot ./engine -count=1
# ok github.com/SivanCola/deepzora/internal/config 26.864s
# ok github.com/SivanCola/deepzora/internal/boot 124.268s
# ok github.com/SivanCola/deepzora/engine 20.923s
```

## 后续修复：Windows WSL 别名判断使用注入环境

`isWindowsWSLBash` 此前始终读取宿主 `SystemRoot`/`windir`，即使 `buildShellSnapshotWithEnv` 与 `windowsBashCandidateSourcesWithEnv` 已在注入环境模式下运行。现新增 `isWindowsWSLBashWithEnv(path, goos, processEnv)`：非 nil 注入环境通过 `windowsEnvValue` 读取注入 `SystemRoot`/`windir`，legacy nil 保持宿主读取；snapshot 与候选过滤都改用注入版本。新增纯函数测试 `TestWindowsWSLClassificationUsesInjectedEnvironment` 验证不读宿主 root 且继续识别注入 WSL launcher/WindowsApps 别名。

```sh
go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestWindowsWSLClassificationUsesInjectedEnvironment|TestShellLookPathUsesInjectedPath' -count=1
# ok github.com/SivanCola/deepzora/internal/sandbox 0.515s
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/sandbox
# ok（仅交叉编译，未在 Windows 运行）
go test ./internal/sandbox ./internal/hook ./internal/tool/builtin ./internal/boot ./engine -count=1
# ok hook 1.572s / builtin 16.035s / boot 127.101s / engine 17.276s
# sandbox full suite: known local mavis-trash OSStatus -5000/-2700 failure in TestSeatbeltCoversSubmoduleGitDirsByPattern
```

## 后续修复：实例 install_source 无注入 home 时 `~` 路径失败关闭

`installSourceTool.resolvePath` 此前在 `t.home == ""` 时把 `~/secret.md` 经 `filepath.Join("", "secret.md")` 变成相对路径，随后按工作区根拼接，静默读取工作区同名文件。现实例无 home 时 `resolvePath` 返回空，`preparePluginSource` 报 `ErrSourceUnreadable`，已注册技能根跳过空路径；legacy/非实例仍按原 HomeDir 回退解析。新增 `TestInstanceInstallTildePathWithoutHomeFailsClosed` 验证工作区诱饵文件不会被解析或安装。

```sh
go test ./internal/installsource -run 'TestInstanceInstallTildePathWithoutHomeFailsClosed|TestInstanceInstall|TestPartialInstanceInstall' -count=1
# ok github.com/SivanCola/deepzora/internal/installsource 0.551s
go test ./internal/installsource -count=1
# ok github.com/SivanCola/deepzora/internal/installsource 1.558s
go test ./internal/boot -run 'TestInstance|TestPartialInstance|TestPluginSpecs' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 0.913s
```

## 后续修复：能力诊断显式 home 限定用户指令发现

`capdiag.Collect` 计算了 `DeepzoraHomeDir` 却让 `collectInstructions` 固定读取 `config.MemoryUserDir()`；显式 home 诊断会把宿主全局 `DEEPZORA.md` 带入报告。现显式 `Options.DeepzoraHomeDir` 直接作为 `memory.Options.UserDir`，未显式提供时保持原全局状态根与 `HomeDir/.deepzora` 回退。新增 `TestCollectExplicitDeepzoraHomeScopesUserInstructions` 验证全局哨兵指令不被读取。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesUserInstructions|TestMergeRuntimeHostHonorsServerFilter' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 1.142s
go test ./internal/capdiag -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.550s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 1.096s
```

## 后续修复：能力诊断显式 home 限定命令发现

`capdiag.collectCommands` 此前固定调用全局 `config.CommandDirsForRoot`，显式 `DeepzoraHomeDir` 诊断仍会扫描宿主 home 约定命令目录与全局插件包命令。现显式 home 分支使用 `CommandRootsForRootWithPaths(root, &InstancePaths{HomeDir: instanceHome})`，只读该 home 的 commands/插件包与工作区约定目录；未显式提供时保持旧行为。新增 `TestCollectExplicitDeepzoraHomeScopesCommands` 验证全局与宿主 `~/.claude/commands` 哨兵命令不进入显式 home 报告。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesCommands|TestCollectExplicitDeepzoraHomeScopesUserInstructions|TestPluginPackageCommandsAreReported|TestCollect' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.630s
go test ./internal/capdiag -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.401s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.790s
```

## 后续修复：部分实例技能写入不回退注入用户 home

`skill.Store.globalSkillsRoot` 在 `deepzoraHomeDir == ""` 时即使 `skipHomeConventions` 为 true 也会使用 `homeDir/.deepzora/skills`；boot 部分实例把注入 `LookupEnv` 的 HOME 作为 `HomeDir` 传入技能 store，导致实例创建全局技能落到宿主用户 home。现 skip 模式仅在显式 `DeepzoraHomeDir` 下允许全局技能写入，否则失败关闭。扩展 `TestSkipUserHomeConventionsDoesNotReadProcessHome` 覆盖仅注入 HomeDir 的部分实例。

```sh
go test ./internal/skill -run 'TestSkipUserHomeConventions' -count=1
# ok github.com/SivanCola/deepzora/internal/skill 0.558s
go test ./internal/skill -count=1
# ok github.com/SivanCola/deepzora/internal/skill 3.239s
go test ./internal/boot -run 'TestInstance|TestPartialInstance' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 1.259s
```

## 后续修复：显式 home 配置加载与能力诊断接线

`capdiag.Collect` 此前固定调用 `LoadForRootReadOnly(root)`，显式 `DeepzoraHomeDir` 诊断仍读取进程全局用户配置、凭据与宿主插件包。现新增 `config.LoadForRootReadOnlyAt(root, deepzoraHome)`：使用显式 home 的 `config.toml`、项目配置和插件包，跳过全局凭据/凭据 `.env`/last-known-good，并通过 `loadProjectDotEnvForExpansionExcept` 避免比较全局凭据路径；`capdiag` 显式 home 分支接入该加载器。新增 `TestCollectExplicitDeepzoraHomeScopesConfigLoading` 验证全局配置中的 MCP 哨兵不进入报告、显式 home 配置中的 MCP 可见。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfigLoading|TestCollect' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.676s
go test ./internal/config ./internal/capdiag -count=1
# ok github.com/SivanCola/deepzora/internal/config 15.690s
# ok github.com/SivanCola/deepzora/internal/capdiag 0.486s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 1.112s
```

## 后续修复：能力诊断仅 HomeDir 时限定用户指令与激活存储

`capdiag.Collect` 在仅传 `Options.HomeDir` 时，指令根仍取全局 `config.MemoryUserDir()`；同时 `enabledMCPNames` 即使显式 `deepzoraHome` 也先调用 `DefaultMCPActivationStore()`，提前解析宿主全局 home。现显式 `HomeDir` 与显式 `DeepzoraHomeDir` 都使用计算后的 `deepzoraHome` 作为用户指令根，激活存储仅在无显式 home 时才用默认全局存储。新增 `TestCollectExplicitHomeScopesUserInstructions` 覆盖仅 HomeDir 的全局哨兵隔离。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitHomeScopesUserInstructions|TestCollectExplicitDeepzoraHomeScopes|TestCollect' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.682s
go test ./internal/capdiag -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.423s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.868s
```

## 后续修复：实例子进程环境构造不预读全局 ProcessEnv

多处构造子进程环境的代码先前采用 `env := secrets.ProcessEnv(); if processEnv != nil { env = processEnv() }`，导致实例路径仍会先读取/规范化宿主完整环境（甚至已注册凭据过滤）。现改为条件分支：实例环境/策略存在时只调用实例函数，不触碰全局 `secrets.ProcessEnv()`；legacy nil 路径保持原回退。涉及 `bash` 登录 shell PATH 探针、`control` PDF 提取、`sandbox` PowerShell/可执行探针、`notify` darwin/linux 发送器与 `gitcmd` 上下文环境。

```sh
go test ./internal/tool/builtin ./internal/notify ./internal/gitcmd -count=1
# ok builtin 15.209s / notify 0.598s / gitcmd 31.812s
go test ./internal/sandbox -run 'TestWindowsShellCandidatesUseInjectedEnvironment|TestWindowsWSLClassificationUsesInjectedEnvironment|TestShellLookPathUsesInjectedPath' -count=1
# ok github.com/SivanCola/deepzora/internal/sandbox 0.102s
go test ./internal/control -run 'TestPDF|TestRunShell' -count=1
# ok github.com/SivanCola/deepzora/internal/control 1.369s
# sandbox full suite: known local mavis-trash OSStatus -5000/-2700 failure in TestSeatbeltCoversSubmoduleGitDirsByPattern
```

## 后续修复：技能监听辅助进程环境不预读宿主 os.Environ

`skillwatch.helperProcessEnv` 此前始终先读取 `os.Environ()`，即使调用方注入了实例 `Options.ProcessEnv`。现改为条件分支：注入环境非 nil 时直接复制实例环境并追加 `DEEPZORA_SKILL_WATCH_HELPER=1`，legacy 路径保持宿主环境回退。

```sh
go test ./internal/skill/skillwatch -count=1
# ok github.com/SivanCola/deepzora/internal/skill/skillwatch 7.533s
go test ./internal/skill -count=1
# ok github.com/SivanCola/deepzora/internal/skill 5.403s
go test ./internal/boot -run 'TestInstance' -count=1
# ok github.com/SivanCola/deepzora/internal/boot 1.103s
```

## 后续修复：能力诊断显式 home 跳过宿主约定技能目录

`skill.DiagnosticStore` 先前未暴露 `SkipUserHomeConventions`，`capdiag` 显式 `DeepzoraHomeDir` 诊断仍会扫描宿主 `HomeDir/.claude`、`.agents` 等约定技能目录。现 `DiagnosticStore` 增加可选 `skipUserHome` 参数，`capdiag` 在显式 home 分支传入 true；默认 CLI 行为保持不变。新增 `TestCollectExplicitDeepzoraHomeScopesConventionSkills` 验证宿主约定哨兵技能不进入显式 home 报告。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopes|TestCollectExplicitHomeScopes|TestCollect' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.656s
go test ./internal/skill -run 'TestSkipUserHomeConventions|TestDiagnostic' -count=1
# ok github.com/SivanCola/deepzora/internal/skill 0.455s
go test ./internal/capdiag ./internal/skill -count=1
# ok capdiag 0.807s / skill 2.802s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.814s
```

## 后续修复：显式 home 指令导入拒绝宿主 `~` 展开

`capdiag.collectInstructions` 先前以 `memory.Options{CWD, UserDir}` 加载指令，未启用 `SkipUserHomeConventions`，显式 home 诊断中工作区的 `@~/secret.md` 会按宿主 OS home 展开，且 `memory.Load` 会读取进程实验开关。现在显式 `DeepzoraHomeDir`/`HomeDir` 分支启用跳过宿主约定与空 `LookupEnv`。新增 `TestCollectExplicitHomeRejectsTildeInstructionImports` 验证返回 `instruction.import_outside_source` 且不导入宿主文档。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitHomeRejectsTildeInstructionImports|TestCollectExplicit|TestCollect' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.695s
go test ./internal/capdiag -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.429s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.838s
```

## 后续修复：显式 home 的 MCP 配置来源路径隔离

`capdiag.collectMCP` 调用 `MCPConfigPathForEntry` 时，`MCPSourceUserConfig` 条目会遍历进程全局 `userConfigCandidatePaths()` 并回退 `UserConfigPath()`，显式 home 诊断仍探测宿主全局配置路径。现新增 `MCPConfigPathForEntryAt(root, deepzoraHome, entry)`，显式 home 下直接返回 `<deepzoraHome>/config.toml`；`capdiag` 传入 `deepzoraHome`，并扩展 `TestCollectExplicitDeepzoraHomeScopesConfigLoading` 断言来源路径不泄漏全局 home。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfigLoading' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.581s
go test ./internal/config -run 'TestMCPConfig|TestConfig' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.455s
go test ./internal/config ./internal/capdiag -count=1
# ok config 15.121s / capdiag 0.703s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.810s
```

## 后续修复：显式 home 配置 `${VAR}` 展开绑定实例 `.env`

`LoadForRootReadOnlyAt` 原先虽不读凭据库，但配置仍走 legacy `SetExpansionEnv`/`scopedEnvLookup`，`skills.paths` 等字段的 `${VAR}` 会优先读取宿主进程环境。现该加载器读取显式 home `.env` 并通过 `SetExpansionLookup` 绑定，只使用实例 `.env` 值；legacy `LoadForRootReadOnly` 保持原查找。新增 `TestCollectExplicitDeepzoraHomeScopesConfigExpansion` 验证宿主哨兵不进入显式 home 诊断且实例 `.env` 值生效。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfigExpansion|TestCollectExplicitDeepzoraHomeScopesConfigLoading' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.577s
go test ./internal/config ./internal/capdiag -count=1
# ok config 15.180s / capdiag 0.427s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.822s
```

## 后续修复：显式 home 配置加载不预读全局凭据路径

`loadForRoot` 先前无条件执行 `credentialsPath := UserCredentialsPath()` 后再在显式 `userConfigPath` 分支覆盖，显式 home 配置加载仍提前解析宿主全局 home 路径。现改为分支赋值，显式 home 仅由配置目录构造 `.env` 路径，legacy 分支保持 `UserCredentialsPath()`。

```sh
go test ./internal/config -run 'TestConfig|TestMCPConfig' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.577s
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeScopesConfig' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.471s
```

## 后续修复：显式 home 的 MCP 来源 fallback 不扫描全局用户配置

`MCPConfigPathForEntryAt` fallback 仍调用 `pluginTOMLSourcePathForRoot`，会遍历全局 `userConfigCandidatePaths()` 并用 `LoadForEdit` 加载全局配置。现新增 `pluginTOMLSourcePathForRootAt`：显式 home 时只扫描项目 `deepzora.toml` 与显式 home `config.toml`，且不加载凭据；legacy 保持原路径扫描。新增 `TestMCPConfigPathForEntryAtUsesExplicitHomeFallback` 验证同名条目优先返回显式 home 配置。

```sh
go test ./internal/config -run 'TestMCPConfigPathForEntryAtUsesExplicitHomeFallback|TestMCPConfig|TestConfig' -count=1
# ok github.com/SivanCola/deepzora/internal/config 0.577s
go test ./internal/config ./internal/capdiag -count=1
# ok config 15.341s / capdiag 0.766s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.890s
```

## 后续修复：显式 home 诊断不读取宿主 OS home

`capdiag.Collect` 与 `displayPath` 在 `home` 为空时总会调用 `os.UserHomeDir()`，显式 `DeepzoraHomeDir` 诊断仍读取宿主 OS home 并可能把配置中的 `~/...` 技能根展开到宿主 home。现在仅在 legacy（`HomeDir`/`DeepzoraHomeDir` 均为空）时回退 OS home，显式 home 保持为空并失败关闭。新增 `TestCollectExplicitDeepzoraHomeDoesNotReadHostHome` 验证宿主 home 下的技能文件不进入根列表。

```sh
go test ./internal/capdiag -run 'TestCollectExplicitDeepzoraHomeDoesNotReadHostHome|TestCollectExplicit' -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.615s
go test ./internal/capdiag -count=1
# ok github.com/SivanCola/deepzora/internal/capdiag 0.398s
go test ./desktop -run 'TestCapabilityDiagnostics' -count=1
# ok github.com/SivanCola/deepzora/desktop 0.793s
```

## 限制

Windows/Linux 未运行；其他仍直接读取全局 `config`/`.env` 的宿主兼容入口（如旧 `LoadForRoot` 调用点）
继续按 WP-04 剩余项审计。
