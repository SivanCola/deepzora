# WP-08 统一插件中心

状态：核心安装/签名/依赖/事务/卸载能力与 CLI/桌面接线完成，macOS 测试通过；未打包 Electron 开发壳的官方插件中心 GUI 发现→预览→安装端到端已通过（13 项断言）；正式官方签名密钥、线上制品发布、打包候选 GUI 与三平台验收尚未完成。

## 交付

- 新增 `internal/plugincenter`：
  - 官方制品描述符 `Descriptor`：`schemaVersion`、`id`、`name`、`version`、`platform`、`arch`、`engineVersion`（semver 范围）、`hostProtocol`、`digest`（`sha256:<hex>`）、`signature`（对规范化描述符的 minisign 签名）、`bundleUrl`、`dependencies`。
  - 制品包为 tar.gz，内部仍是标准 `deepzora.com/plugin/v2` 清单 + 声明资源 + 可选独立程序（`runtime`），普通社区 v2 格式未改动。
  - `VerifyDescriptor` 使用受信任 minisign 公钥验签；`SignDescriptor` 规范化并签名；`extractBundle` 拒绝路径穿越、链接/设备、重复条目与超限展开，并在提取后校验摘要、v2 清单名称/版本与描述符一致。
  - 仓库来源：`HTTPRepository`（HTTPS，本机回环 HTTP 供本地镜像/测试）、`OfflineRepository`（目录内描述符+相对路径 bundle，无 Git/无网络）、`SingleFileRepository`（离线描述符+bundle 对）以及内存仓库。
  - 依赖解析与版本锁定：semver 约束（=、>=、>、<=、<、^、`、多条件 AND 与 ||）、传递依赖、已安装版本优先复用、版本冲突 `ErrVersionConflict`、依赖环 `ErrDependencyCycle`、缺失依赖 `ErrMissingDependency`、宿主不兼容 `ErrIncompatible`；锁定文件 `<home>/plugin-center.lock.json` 记录精确签名描述符与启用状态。
  - 安装预览 `Plan`：解析依赖闭包、验签、校验平台/架构/引擎/宿主协议、拉取校验摘要并解析包清单，输出依赖优先顺序、操作类型（install/update/reinstall/repair/keep）、执行摘要（hook/MCP/runtime）与绑定请求/主机/锁定描述符的 `planId`；预览不写入 home。
  - 原子安装 `Apply`：要求匹配 `planId`；暂存到事务目录并写日志；旧目录备份后原子替换；最后原子提交 lock 与 pluginpkg 状态；任何失败回滚，进程中断后 `Recover`/`RecoverAt` 幂等恢复目录与状态。
  - 卸载：`PlanUninstall` 列出直接依赖者、影响目标与 `configPreserved`；存在依赖者且未指定 `Cascade` 时拒绝；级联卸载原子移除；不删除用户配置与数据。
  - 原子启停 `SetEnabled`：启用时重新验签并校验已安装清单，失败不改状态；更新保留原禁用状态。
  - 同名保护：不同制品 ID 复用已安装名称、社区插件同名、制品 ID 改名均返回 `ErrNameConflict`；即使 `Replace` 也不能接管旧授权；修改已有制品需显式 `Replace` 并经过新计划审批。
- CLI（`internal/cli/plugin.go`）：
  - `deepzora plugin official <index-url-or-dir> <artifact-id>`：预览/安装官方制品（`--dry-run` / `--yes --plan-id`、`--version`、`--replace`、`--disabled`、`--engine-version`、`--public-key`）。
  - `deepzora plugin import <descriptor.json> <bundle.tar.gz>`：离线单包导入。
  - `deepzora plugin recover` 同时恢复社区目录事务与官方制品事务；`plugin enable/disable/remove` 对官方制品走插件中心，`remove` 支持 `--cascade`。
  - 受信任公钥来自 `--public-key`（文本或文件）或环境变量 `DEEPZORA_PLUGIN_PUBLIC_KEYS`。
- 桌面（`desktop/plugin_packages_app.go`）：官方制品的启停/卸载改为调用插件中心（社区插件仍走原 installsource）。
- 证据目录：`docs/plans/deepzora-refactor/wp-08/evidence/`（`plugincenter-test.txt`、`plugin-cli-test.txt`、`pluginpkg-test.txt`）。

## 验证结果（2026-12-18，macOS arm64）

- `make verify-wp08-plugincenter`（`internal/plugincenter`、官方插件 CLI 与 `internal/pluginpkg`）重跑通过。
- `go test ./internal/plugincenter -count=1 -v` 全部通过：
  - 签名/摘要：合法描述符通过；缺密钥、错误密钥、篡改字段拒绝；摘要不匹配拒绝；恶意路径穿越包拒绝。
  - 兼容性：platform / arch / hostProtocol / engineVersion 范围与未知宿主版本均按不兼容拒绝。
  - 依赖：兄弟版本冲突、根范围冲突、缺失依赖、依赖环均返回对应错误；依赖优先顺序正确。
  - 安装：预览不写盘；错误 planId 拒绝；安装后两个包目录与插件状态、锁文件一致；后续新根安装保留已锁定依赖版本（不升级到仓库新版本）；已安装根需 `Replace`。
  - 无 Git：离线目录导入与 HTTP 仓库安装均通过；离线单包仓库已提供。
  - 同名授权：不同 ID 同名即使 `Replace` 也拒绝；社区插件同名拒绝。
  - 更新保留禁用状态；禁用/启用持久化；损坏安装树启用失败。
  - 更新中断与卸载中断通过故障注入验证：`Recover` 恢复旧目录与旧状态；无日志残留事务目录被清理。
  - 卸载：依赖者拒绝与级联卸载、配置保留、未知包错误均通过。
- `go test ./internal/cli -run TestPluginOfficialCLI -count=1 -v` 通过：官方离线预览、planId 强制、安装、禁用后不再加载、启用、依赖卸载拒绝、级联卸载、中心锁清空；新增 `TestPluginOfficialCLIRejectsInvalidSignatureAndMissingKey` 验证不可信公钥（`signature verification failed`）、缺失受信任公钥（`no trusted signing key`）、篡改描述符（`signature verification failed`）与 bundle 摘要不匹配（`artifact digest mismatch`）四种情况离线 official/import 均非零退出，且不创建安装目录、不加载任何插件（`make verify-wp08-plugincenter` 已改为运行 `TestPluginOfficialCLI`）。
- `go test ./internal/pluginpkg -count=1` 通过，普通社区 v2 清单与安装格式保持兼容。

## 桌面前端官方插件中心页面（2026-12-18）

- `internal/plugincenter` 新增只读发现能力：`Lister` 接口与 `ListDescriptors`、`OpenRepository`（HTTP(S) 索引或离线目录），以及 `Center.Discover`（对每个描述符用受信任密钥验签，失败关闭、不写安装状态）；全部仓库实现 `List`。
- 桌面 App 新增并重新生成宿主契约/命令清单（671 entries）：
  - `DiscoverOfficialPlugins(source)`：列出签名描述符（含平台/架构/引擎/协议/摘要/依赖）。
  - `PlanOfficialPlugin(source, id, version, replace, disabled)`：仅预览依赖闭包与 planId，不写入 home。
  - `InstallOfficialPlugin(source, id, planId, version, replace, disabled)`：按 preview planId 应用，更新 extension generation/skill cache 并触发现有 rebuild/deferred rebuild warning 流程。
  - `desktopPluginCenter` 在非 dev 版本时把构建版本写入 `HostEnvironment.EngineVersion`。
- 前端 `PluginMarket` 新增官方插件中心面板：索引/离线目录发现列表、平台/摘要/依赖展示、制品 ID/版本约束/替换/停用表单，预览计划动作与安装按钮；安装成功后刷新插件列表。同步 `bridgeBindings`、mock capabilities 与中英文 i18n 键。
- 验证：`TestCenterDiscoverListsVerifiedDescriptors`、`TestOpenRepositoryAndHTTPDiscovery` 通过；`TestDesktopOfficialPluginDiscoverPlanInstall` 覆盖桌面 App 端到端离线签名仓库发现→预览（不写盘）→按 planId 安装→pluginpkg 状态与错误 planId 拒绝；`go test ./desktop -run 'TestHostContractGeneratedFilesAreCurrent|TestHostCommandOwners|TestDesktopOfficialPluginDiscoverPlanInstall'` 通过；`cd desktop/frontend && npx tsc --noEmit` 通过；`npx tsx src/__tests__/plugin-settings-actions.test.tsx` 与新增 `npx tsx src/__tests__/official-plugin-center.test.tsx` 通过（发现→展示描述/依赖→选择制品→预览计划/警告/依赖→按 planId 安装并刷新插件列表）。

## 真实 Electron 官方插件中心 GUI 端到端（2026-12-20）

- 新增 `scripts/official-plugin-fixture/main.go`：用临时 Ed25519 minisign 测试密钥生成离线签名仓库（`official-demo.artifact.json` + `official-demo-1.0.0.tar.gz`，含 v2 清单、skills 与可执行 `bin/runner`），只输出公钥与描述符元数据，不接触生产密钥或网络。
- 新增 `scripts/refactor-baseline-electron-plugin-center.mjs`：真实 Electron 45.6.2 壳 + Go 桌面服务 + 内置 React 渲染器，临时 home/workspace 与 `DEEPZORA_PLUGIN_PUBLIC_KEYS` 注入测试公钥。通过 Settings → Plugins → Discover 标签发现签名描述符，Use 选择制品，Preview plan 得到 `planId` 且 home 未写入安装树，点击 Install plan 后校验 UI 成功提示、安装目录清单/skill/可执行位、`plugin-packages.json` 来源 `plugincenter:official/demo` 且 enabled，以及 `Plugins` 命令输出包含 `official-demo`。
- 验证结果：13 项断言全部通过（用时约 9 秒；Electron 开发壳合同摘要 `sha256:e6cdc048…`）；壳关闭后 Go 服务子进程退出；无 pageerror（控制台含 Electron 开发模式 CSP 警告）。
- 同一脚本支持 `--packaged-app`，对候选 `Deepzora.app` 再跑一遍官方插件中心完整流程（不设置 `DEEPZORA_DEV`/`DEEPZORA_DESKTOP_SERVICE`，使用打包应用内置服务）：13/13 断言通过，`shell.packaged=true`，证据 `evidence/electron-official-plugin-center/packaged-app/`。
- 证据：`evidence/electron-official-plugin-center/`（`result.json`、`fixture.json`、`plugin-state.json`、`plugins-empty.png`、`plugins-discovered.png`、`plugins-plan-preview.png`、`plugins-installed.png`、`browser-errors.json`、`console.txt` 与 `packaged-app/`）。
- **限定说明**：未打包开发壳（`DEEPZORA_DEV=1`），不是签名/打包候选安装包验收；仍只覆盖 macOS arm64 与临时测试公钥，生产公钥/线上索引及 Linux/Windows 未验证。

## 官方仓库升级包下载中断回滚与重试（2026-12-21）

- `internal/plugincenter/center_test.go` 新增 `TestHTTPRepositoryInterruptedBundleDownloadPreservesInstalledVersion`：已安装 `official/mod@1.0.0` 后通过本地 HTTP 仓库完成 `2.0.0` 预览；升级 Apply 时服务器只发送一半 bundle 后关闭连接，失败关闭且事务目录无残留，安装锁/`plugin-packages.json`/已安装清单保持 `1.0.0` 字节不变；恢复连接后用同一 planId 重试升级 `2.0.0` 成功。
- 验证：`go test ./internal/plugincenter ./internal/migration -count=1` 通过；证据 `../wp-12/evidence/interrupted-download-upgrade.txt`（提交 `6a557dbed`）。
- **限定说明**：回环 HTTP 截断连接的可重复模拟，不等同于真实物理断网、安装器/更新器接线或 Windows/Linux 网络栈验收。

## 真实 CLI 离线包导入与 planId 门禁（2026-12-21）

- 新增 `scripts/verify-wp08-cli-offline.py`：现场构建 `deepzora` CLI 与临时 Ed25519 签名离线 fixture（资源型官方描述符 + bundle），把下载后的描述符/bundle 复制到独立目录后，以隔离 `DEEPZORA_HOME` 与**隔离 PATH**（仅放置会写标记并退出 99 的假 `git`/`npm`/`sh`/`node`/`curl`）运行真实 `deepzora plugin import` 子进程，并断言整个流程未调用任何外部辅助进程（标记文件不存在）。
- 验证 **15/15** 通过：不可信公钥拒绝；篡改描述符拒绝；预览返回 `planId` 且不写 `plugins/`/状态/锁；`--yes` 缺少 `--plan-id` 退出 2；错误 planId 拒绝；正确 planId 安装成功并返回 installed 锁条目；`plugin-packages.json` 记录 `official-demo` 来源 `plugincenter:official/demo`、enabled、`authorizedTier=basic`；`plugin-center.lock.json` 记录 `official/demo@1.0.0` enabled；安装目录仅落清单与技能资源、无 `bin/runner` 且无残留事务目录；`plugin list` 显示 `official-demo`。
- 证据：`evidence/cli-offline-import/result.json` 与 `verify.log`（提交 `76be01535`，提交指纹写入 result）；2026-12-21 用当前 CLI 构建在 `42ccf02b8` 上重跑仍 **15/15** 通过，结果已刷新。
- **限定说明**：macOS arm64 本地构建 CLI 与临时测试密钥；空 PATH 证明导入路径不调用外部 git/shell，但不替代正式签名发布包、安装器集成或 Windows/Linux 验证。

## 未完成 / 限制

- 尚未签发并配置正式官方插件的生产公钥与线上制品索引；已新增构建期注入变量 `plugincenter.BuiltinPublicKey`（可通过 `-ldflags "-X github.com/SivanCola/deepzora/internal/plugincenter.BuiltinPublicKey=<公钥文本或文件路径>"` 写入发布二进制）与统一入口 `plugincenter.TrustedPublicKeys`（合并内置公钥、`DEEPZORA_PLUGIN_PUBLIC_KEYS`、显式参数并支持内联文本或文件路径），CLI、桌面插件中心与 `deepzora-migrate` 共用该入口，`TestTrustedPublicKeysMergesBuiltinEnvAndFiles` 与桌面官方插件发现/安装回归通过；正式密钥材料、签名发布流程与线上索引托管仍待配置。
- 官方插件中心已在真实未打包 Electron 开发壳与本地未签名打包候选（重建候选 `70177a3dc`，`packaged-app/` 13/13，含 `authorizedTier=full_trust` 记录）完成发现/预览/安装 GUI 端到端验收；2026-12-21 在按 `e1a34b17e` 重建的新候选上重跑 `packaged-app/` 仍 **13/13** 通过（`shell.packaged=true`、567 commands、无 Node 全局）；正式签名/公证发布包上的 GUI 操作验收仍未完成。
- Linux/Windows 平台与真实离线包安装尚未验收；本轮仅在 macOS arm64 运行。
- 官方模块的具体资源/独立程序拆分与预装编程模块迁移由 WP-09 继续。
