# WP-03 模块与资源依赖整理（启动记录）

状态：**已启动，未完成验收**。记录时间 2026-12-18。基线提交 `4cee6b178`。

## 当前结构（实测）

| 项目 | 现状 |
| --- | --- |
| 根模块 | `module deepzora`，153 个包，`go.mod` 用 `require deepzora/desktop v0.0.0` + `replace deepzora/desktop => ./desktop` 引用桌面模块 |
| 桌面模块 | `module deepzora/desktop`，15 个包，`replace deepzora => ../`；桌面 Go 文件导入 91 个根模块包 |
| 根模块反向引用桌面 | 唯一入口：`internal/cli/web.go` 导入 `service "deepzora/desktop"`，调用 `ConfigureBuildIdentity` 与 `RunWeb` |
| Web 资源嵌入 | `desktop/web_enabled.go:20` `//go:embed all:frontend/dist`，`RunWeb` 内 `fs.Sub(webAssets, "frontend/dist")`；因此导入 desktop 模块即携带前端产物 |
| 受模块路径影响的工具 | `scripts/verify-embedded-docs.sh`、`scripts/desktop-build.sh`、`scripts/build-release-cli-candidate.mjs`（`-X deepzora/internal/...` 链接参数）；`scripts/go-test-groups.mjs`（`deepzora/internal/` 包名）；生成器与桌面合同检查见 `tools/desktopinventory`、`desktop/host_contract_test.go` |

## 依赖门禁（已建立，基线未通过）

脚本：[check_engine_deps.py](check_engine_deps.py)。它用 `go list -deps -json` 检查公开包依赖中不得出现 `internal/cli`、`desktop` 宿主、`frontend/dist` 嵌入资源，以及可选模块 `internal/team`、`internal/teamroster`、`internal/browser`、`internal/botcredentials`。

基线运行结果：

```text
$ python3 docs/plans/deepzora-refactor/wp-03/check_engine_deps.py ./internal/boot ./internal/control
packages=483 violations=5
  deepzora/internal/botcredentials: optional module
  deepzora/internal/browser: optional module
  deepzora/internal/browser/cdp: optional module
  deepzora/internal/team: optional module
  deepzora/internal/teamroster: optional module
exit=1

$ python3 docs/plans/deepzora-refactor/wp-03/check_engine_deps.py
cannot resolve package: ./engine
stat /Users/work/Desktop/deepzora/engine: directory not found
exit=2
```

说明：`internal/boot` / `internal/control` 目前是内部包，外部无法导入；`./engine` 公开包尚未创建。依赖门禁先在基线上暴露两类缺口：boot 直接依赖 team/browser 可选模块；`internal/cli` 反向依赖 desktop 与嵌入前端产物的 Web 入口。

## 选定路线（待实施）

按 WP-03 “首选统一 Go 模块、保留按包分层”执行：

1. 根模块路径改为可发布路径 `github.com/SivanCola/deepzora`，新增公开包目录 `engine/`（导入路径 `github.com/SivanCola/deepzora/engine`）。
2. 将 `desktop/` 并入同一 Go 模块（移除 `desktop/go.mod` 与本地 replace，把桌面依赖并入根 `go.mod`），保留按包分层；同步改写所有 `deepzora/...` 导入、`-X` 链接参数、测试分组与生成器。
3. 将 Web 静态资源嵌入移到 CLI 入口（`cmd/deepzora` 或 `internal/cli`），由 Web 适配器接收 `fs.FS`；引擎/桌面包不再嵌入 `frontend/dist`。
4. `internal/boot` 对 team/browser 等可选模块的依赖改由模块注册/条件装配提供（与 WP-05、WP-09 衔接），使依赖门禁归零。
5. 迁移前后逐字节核对生成契约（`go run ./tools/desktopinventory -check`、`desktop/host_contract_test.go` 相关生成器），不因改包名改变协议或旧数据含义。

## 尚未完成

- 上述 1–4 项代码改造全部未实施；依赖门禁当前仍为 exit 1 / exit 2。
- 尚未执行统一模块后的 `go build ./...`、`cd desktop && go test` 等回归与 `go list -deps` 门禁归零验证。
