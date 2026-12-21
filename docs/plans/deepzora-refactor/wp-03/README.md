# WP-03 模块与资源依赖整理

状态：**模块路径统一、桌面模块合并、Web 资源嵌入迁移、公开包依赖门禁归零、最终树全量测试重跑已完成（仅剩本机回收站环境测试待复核）；剩余三平台打包**。记录时间 2026-12-18。基线提交 `4cee6b178`。

## 改造前基线（实测）

| 项目 | 改造前 |
| --- | --- |
| 模块 | 根模块 `module deepzora`（153 包）与独立桌面模块 `module deepzora/desktop`（15 包），双方用本地 `replace` 互引 |
| 反向依赖 | `internal/cli/web.go` 导入 `deepzora/desktop`；其余根包不导入桌面模块 |
| Web 资源 | `desktop/web_enabled.go` 用 `//go:embed all:frontend/dist` 嵌入，导入 desktop 即携带前端产物 |
| 依赖门禁 | `internal/boot` + `internal/control` 共 483 个依赖包，5 个违规（internal/team、teamroster、browser、browser/cdp、botcredentials）；`./engine` 不存在（exit 2） |

## 已实施

1. **统一 Go 模块与可发布路径**：`go.mod` 改为 `module github.com/SivanCola/deepzora`；2822 个 Go 文件的 6778 处导入改为 `github.com/SivanCola/deepzora/...`；移除 `desktop/go.mod`、`desktop/go.sum` 与本地 `replace`，桌面 15 个包并入同一模块（`go mod tidy` 合并依赖，`go.sum` 仅新增 4 行）。
2. **同步工具与链接参数**：`.goreleaser.yaml`、`scripts/verify-embedded-docs.sh`、`scripts/desktop-build.sh`、`scripts/build-release-cli-candidate.mjs`、`npm/build.mjs`、`scripts/go-test-groups.mjs`、`scripts/ci-windows-root.mjs` 及测试夹具、`scripts/legacy-windows-update.gotest`、`tools/repolint`、`tools/testdup` 已更新为可发布模块路径。
3. **保留数据语义**：没有随导入路径改写历史契约字符串——Git worktree 分支前缀仍为 `deepzora/delivery-`/`deepzora/fork-`，团队密钥指纹域仍为 `deepzora/team/receipt-key/v1`，读取证据哈希盐仍为 `deepzora/read-window/v2`、`deepzora/read-source/v2`，配置显示路径后缀仍为 `deepzora/config.toml`。
4. **Web 资源嵌入移出宿主**：删除 `desktop/web_enabled.go` 的 `embed` 与 `//go:embed`；`RunWeb(ctx, options, assets fs.FS)` 改为接收调用方传入的静态资源根；新增 `desktop/frontend/embed.go`（`package frontend`，仅嵌入 `dist` 并由 `Dist()` 返回），由 `internal/cli/web.go` 导入并传入。桌面宿主包不再携带前端嵌入。
5. **公开包占位**：新增 `engine/doc.go`（`github.com/SivanCola/deepzora/engine`），实际 SDK API 留待 WP-06；新增 `engine/deps_test.go` 将依赖边界检查固化为测试。

## 验收门禁结果

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 全量构建（含桌面包） | `go build ./...` | **通过**（170 个包） |
| 公开包依赖门禁 | `python3 docs/plans/deepzora-refactor/wp-03/check_engine_deps.py ./engine` 与 `go test ./engine` | `packages=477 violations=0`，`engine` SDK 测试通过（WP-06 已实现真实公开 API） |
| 候选核心包依赖 | `check_engine_deps.py ./engine ./internal/boot ./internal/control ./internal/eventwire ./internal/config` | `packages=477 violations=0`（WP-05/09 解耦完成） |
| 桌面合同与生成器 | `go test ./desktop -run 'TestHostContractGeneratedFilesAreCurrent\|TestSharedServiceLifecycleAndContract'`、`go test ./internal/extension/protocolgen` | **通过**，生成契约逐字节一致 |
| 盘点与协议黄金测试 | `go run ./tools/desktopinventory -check`、`go test ./internal/boot -run Golden` | **通过**（668 条；golden 通过） |
| 定向 Go 测试 | `go test ./tools/repolint ./internal/cli ./internal/acp ./internal/eventwire ./internal/control ./internal/config ./internal/crashreport ./internal/worktree` | **全部通过** |
| CLI 构建与 Web 嵌入 | `make build` + `python3 scripts/test-web-workspace.py bin/deepzora --evidence /tmp/wp03-web-smoke` | **通过**：7 项 Web 工作台断言通过，证明迁移后的嵌入资源可正常服务 |
| CI 脚本测试 | `node --test scripts/ci-windows-root.test.mjs scripts/ci-collect.test.mjs` | **通过** |
| 全量 Go 测试（2026-12-20，排除本机已知 `internal/sandbox` `mavis-trash` 失败包） | `go list ./... \| grep -v internal/sandbox \| xargs go test -p 4 -timeout=30m -count=1` | **通过**：161 通过 / 19 无测试文件 / 0 失败，见 [evidence/full-go-test-2026-12-20.md](evidence/full-go-test-2026-12-20.md) |
| 全量 Go 测试（2026-12-21，最终树 `cb2872d45`） | `go test -p 2 -timeout=30m -count=1 ./...` | 退出码 1：**161 通过 / 19 无测试文件 / 仅 `internal/sandbox` 已知本机 `mavis-trash` OSStatus -5000/-2700 失败**；`desktop` 795.566s 通过，见 [evidence/full-go-test-2026-12-21.md](evidence/full-go-test-2026-12-21.md) |
| 近期改动包 race 测试（2026-12-21） | `go test -race ./internal/pluginpkg ./internal/plugincenter ./internal/installsource ./internal/memory ./internal/capdiag ./internal/modules ./internal/acp -count=1`；`go test -race ./desktop -run 'Test(BrowserTeamAgent|MCPOpenApp|MCPApp|AvailableSubagent|TrySubagent|TeamMemoryReview|TeamPresetPending|BotRunning|BotReceive|DesktopPluginViews|PluginTheme|DesktopTeamModuleGates|DesktopBrowserModuleGates|DesktopBotsModuleGates|CapabilityDiagnostics)' -count=1` | **通过**（exit 0；desktop 5.450s），见 [evidence/race-tests-2026-12-21.md](evidence/race-tests-2026-12-21.md) |

## 本地 macOS arm64 未签名打包与打包应用启动（2026-12-20）

- 执行 `bash scripts/desktop-build.sh darwin/arm64 v0.0.0`：通过 WP-14 统一 Web UI 产物校验、桌面合同漂移检查、Go 桌面服务/CLI sidecar 构建、Electron shell 打包、`verify.mjs` 候选校验与 DMG/ZIP 生成；产物在 ignored `dist/`（2026-12-20 22:08 按最新源码 `70177a3dc` 重新构建）：`Deepzora-0.0.0-macOS-arm64.dmg`（174,503,316 字节，SHA-256 `23b78140…`）与 `Deepzora-0.0.0-macOS-arm64.zip`（174,776,991 字节，SHA-256 `155c34e4…`）。
- 2026-12-21 按 `e1a34b17e` 重建新候选：`desktop-build.sh` 完成前端/合同/Go 服务与 CLI/Electron 打包及候选校验（791 项）；最后发布命名因旧 `dist/` 文件冲突退出 1，删除旧 0.0.0 下载件后重新命名得到 `Deepzora-0.0.0-macOS-arm64.dmg`（174,528,437 字节，SHA-256 `98c3b5f5…`）与 `.zip`（174,809,963 字节，SHA-256 `4be5f9d6…`）。新候选上已重跑：WP-03 打包校验 7/7（commit `e1a34b17e`、567 commands、protocolVersion 11、无 pageerror）、WP-08 官方插件中心 13/13、WP-10 organizer 10/10、WP-13 性能冒烟（`.app` 402,799,143 字节/777 文件、启动 6413 ms、RSS 638.3 MB、首包 204 ms、输入/滚动 P95 0.7/0.1 ms）、S1 13/13、S2 分页 19/19、Electron 迁移 11/11、旧版桌面服务迁移 18/18、旧版 Electron GUI 迁移 16/16 与官方模块 18/18。
- 注意：版本参数必须是纯数字 `X.Y.Z`；使用 `v0.0.0-dev` 时最终下载命名步骤被 `scripts/desktop-downloads.mjs` 拒绝（`invalid Desktop download version`），改用 `v0.0.0` 成功。
- 新增 `scripts/verify-wp03-desktop-package-darwin.mjs`：校验 `build.json`（version `v0.0.0`、channel `stable`、commit `70177a3dc…`、electron 45.6.2、darwin/arm64）、DMG/ZIP 存在/体积/SHA-256；真实启动打包后的 `Deepzora.app/Contents/MacOS/Deepzora`（临时 home），验证 `deepzora://app/index.html`、合同摘要 `sha256:fafeb862…`/567 commands/protocolVersion 11、`Version=v0.0.0`、`Platform=darwin`、无 Node 全局、无 pageerror、壳关闭后服务子进程退出。7 项断言全部通过（约 4 秒）。
- 复用 `scripts/refactor-baseline-electron-s1.mjs --packaged-app <候选可执行路径>` 对同一打包应用运行 S1 模块禁用同任务对照：关闭 coding 模块、审批前 `summary.md` 不存在、Confirm 后写入且 SHA-256 仍为 `92a32c0e…`、源文件不变、无 `.git`、通用提示词、实际工具 `read_file/read_file/write_file`、4 次模型请求、无 pageerror、壳关闭后服务子进程退出；13 项断言全部通过（使用打包应用本体，不设置 `DEEPZORA_DESKTOP_SERVICE`/`DEEPZORA_DEV`），证据 `evidence/desktop-package-darwin/s1-task/`。另在同一候选重跑官方插件中心 `refactor-baseline-electron-plugin-center.mjs --packaged-app`（13/13，`wp-08/evidence/electron-official-plugin-center/packaged-app/`）、organizer `refactor-baseline-electron-organizer.mjs --packaged-app`（10/10，`wp-10/evidence/electron-organizer/packaged-app/`）、S2 分页 `refactor-baseline-electron-s2-pagination.mjs --packaged-app`（19/19，`wp-01/evidence/electron-s2-pagination/packaged-app/`）、Electron 迁移 `refactor-baseline-electron-migration.mjs --packaged-app`（11/11，`wp-12/evidence/electron-migration/packaged-app/`）、真实旧版 v0.0.16 GUI 迁移 `verify-wp12-legacy-electron-gui-v0016.mjs --packaged-app`（常规 16/16 与 `--official-modules` 18/18，`wp-12/evidence/legacy-electron-gui-v0016*/packaged-app/`）与真实旧版桌面服务迁移 `verify-wp12-legacy-desktop-v0016.mjs --packaged-app`（18/18，`wp-12/evidence/legacy-desktop-v0016/packaged-app/`）。
- 证据：`evidence/desktop-package-darwin/`（`result.json`、`build.json`、`packaged-app.png`、`browser-errors.json`、`console.txt` 与 `s1-task/`）。
- **限定说明**：这是本地未签名开发包（ad-hoc 签名），不是 Developer ID 签名/公证/装订/Gatekeeper 隔离运行验收，也不是安装升级或 Windows/Linux 打包验收；打包对应提交 `70177a3dc`。候选版本 `v0.0.0` 低于官方模块描述符要求的 `engineVersion >=0.1.0`，因此打包应用未执行模块页直接安装 official 模块流程（该流程已在开发 Electron 壳 + 服务 `v0.1.0` 的 `wp-09/evidence/electron-modules/` 中 13/13 验证）。2026-12-20 在 `70177a3dc` 候选上重跑：WP-03 打包校验 7/7、S1 13/13、S2 分页 19/19、官方插件中心 13/13、organizer 10/10 与 Electron 迁移 11/11 均通过；旧版 v0.0.16 GUI 迁移 16/16（含官方模块自动补齐 18/18）与旧版桌面服务迁移 18/18 也已在本候选 `70177a3dc` 重跑通过。

## 尚未完成（WP-03 验收前）

- 全量 `go test ./...` 首轮已运行（2026-12-18，被测提交 `e25bfecd0`）：除 `desktop` 包并发超时（两个失败测试单独复现均通过）与 `internal/sandbox` 一个 seatbelt 测试受本机 `mavis-trash` OSStatus 失败影响外，其余包全部通过；详见 [evidence/full-go-test-2026-12-18.md](evidence/full-go-test-2026-12-18.md)。最终提交前需以更高超时/更低并行度重跑确认。
- 已在提交 `786a7e25a` 上以 `go test -p 2 -timeout=30m -count=1 ./...` 重跑最终树（2026-12-18）：161 个包 `ok`、18 个包无测试文件；`desktop` 783.122s 通过（首轮并发 MCP 失败未复现），`internal/boot` 163.753s、`internal/control` 253.652s、`internal/cli` 95.956s 均通过。唯一失败仍为 `internal/sandbox` 的 `TestSeatbeltCoversSubmoduleGitDirsByPattern`（本机 `mavis-trash` OSStatus -5000/-2700），详见 [evidence/full-go-test-2026-12-18.md](evidence/full-go-test-2026-12-18.md)。
- Windows/Linux 打包与签名/公证/安装升级未执行；macOS arm64 本地未签名打包与打包应用启动已验证（见上，7 项断言）；新增 `scripts/verify-cross-build.py` 与 `make verify-cross-build`，对 darwin/linux/windows × amd64/arm64 六个平台目标交叉编译 6 个主要 Go 入口（`deepzora`、`deepzora-engine`、`deepzora-migrate`、`deepzora-launcher`、`deepzora-plugin-example`、`desktop/cmd/desktop`），`CGO_ENABLED=0` 共 36 项全部 exit 0（仅编译，不代表非宿主平台运行验收或安装包），证据 [evidence/cross-build/result.json](evidence/cross-build/result.json)。2026-12-19 在 `4ccf32c1b` 重跑 36 项全部通过，覆盖 Windows shell 候选/PATH、hooks 实例环境解析（含 `cmd.exe`/batch）、bot-channels/输出风格实例分支、共享 Host MCP 过滤视图与锁顺序、ACP 命令过滤、`install_source` 计划过滤、实例 `ConfigSnapshot` 晚追加插件、控制器重载展开绑定与 `capdiag` 显式 home 隔离改动（仍仅编译，未在 Windows/Linux 运行）；2026-12-21 在 `5c47c5d64` 重跑 36 项全部通过（覆盖后续 WP-04/05/06/09 改动，仍仅编译，不代表非宿主平台运行验收）；2026-12-21 在 `c7ecc368c` 再次重跑 36/36 全部通过（`evidence/cross-build/result.json` 已刷新，仍仅编译）。桌面发布脚本（签名/打包）只做了文本更新与定向测试，未实际出包。
