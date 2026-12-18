# WP-03 模块与资源依赖整理（进行中）

状态：**模块路径统一、桌面模块合并、Web 资源嵌入迁移已完成；可选模块解耦待 WP-05/09**。记录时间 2026-12-18。基线提交 `4cee6b178`。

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
| 公开包依赖门禁 | `python3 docs/plans/deepzora-refactor/wp-03/check_engine_deps.py` 与 `go test ./engine` | `packages=1 violations=0`，测试通过（当前 `engine` 仅占位，待 WP-06 填充真实 API） |
| 候选核心包依赖 | `check_engine_deps.py ./internal/control ./internal/eventwire ./internal/config` | `packages=465 violations=2`：`internal/team`、`internal/teamroster`（待 WP-05/09 解耦）；`internal/boot` 仍有 5 个可选模块违规 |
| 桌面合同与生成器 | `go test ./desktop -run 'TestHostContractGeneratedFilesAreCurrent\|TestSharedServiceLifecycleAndContract'`、`go test ./internal/extension/protocolgen` | **通过**，生成契约逐字节一致 |
| 盘点与协议黄金测试 | `go run ./tools/desktopinventory -check`、`go test ./internal/boot -run Golden` | **通过**（668 条；golden 通过） |
| 定向 Go 测试 | `go test ./tools/repolint ./internal/cli ./internal/acp ./internal/eventwire ./internal/control ./internal/config ./internal/crashreport ./internal/worktree` | **全部通过** |
| CLI 构建与 Web 嵌入 | `make build` + `python3 scripts/test-web-workspace.py bin/deepzora --evidence /tmp/wp03-web-smoke` | **通过**：7 项 Web 工作台断言通过，证明迁移后的嵌入资源可正常服务 |
| CI 脚本测试 | `node --test scripts/ci-windows-root.test.mjs scripts/ci-collect.test.mjs` | **通过** |

## 尚未完成（WP-03 验收前）

- `internal/boot` / `internal/control` / `internal/config` 对 `internal/team`、`internal/teamroster`、`internal/browser`、`internal/botcredentials` 的直接依赖仍在，需要按模块注册/条件装配解耦（与 WP-05、WP-09 一起完成），使候选核心包门禁归零。
- `engine` 目前只有占位文档与门禁测试，真实 SDK 接口按 WP-06 在 WP-04/05 之后实现。
- 全量 `go test ./...` 首轮已运行（2026-12-18，被测提交 `e25bfecd0`）：除 `desktop` 包并发超时（两个失败测试单独复现均通过）与 `internal/sandbox` 一个 seatbelt 测试受本机 `mavis-trash` OSStatus 失败影响外，其余包全部通过；详见 [evidence/full-go-test-2026-12-18.md](evidence/full-go-test-2026-12-18.md)。最终提交前需以更高超时/更低并行度重跑确认。
- 三平台打包未执行；已做 Linux amd64 与 Windows amd64 的 `CGO_ENABLED=0 go build ./...` 交叉编译检查（均 exit 0，仅编译）；桌面发布脚本（签名/打包）只做了文本更新与定向测试，未实际出包。
