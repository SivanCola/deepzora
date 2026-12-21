# 全量 Go 测试（2026-12-21，最终树）

## 首轮（`e075165d9`）

- 被测 HEAD：`e075165d9`（Go 代码对应含 `232c7de6e` 等本轮 WP-04/05/09/14 改动；该提交之后仅文档/证据变化）。
- 命令：`go test -p 2 -timeout=30m -count=1 ./...`
- 结果：退出码 1；**161 个包 `ok`，19 个包无测试文件，仅 `internal/sandbox` 失败**（1 个失败包）。
- 主要耗时：`desktop` 778.861s、`internal/control` 246.173s、`internal/boot` 167.700s、`internal/worktree` 99.015s、`internal/cli` 94.132s、`internal/acp` 16.710s、`internal/capdiag` 0.821s、`internal/memory` 3.310s。
- 唯一失败为既有本机回收站环境问题：`internal/sandbox` / `TestSeatbeltCoversSubmoduleGitDirsByPattern` 报 `mavis-trash: failed to trash ... OSStatus -5000 (-2700)`；无其他失败、panic 或测试超时。
- 本轮覆盖的改动包括：WP-04 能力诊断/ACP 状态/记忆自动写入实例密钥策略，WP-05 MCP 授权与变更入口准入，WP-09 Team 只读/后台循环/回合/Browser 预览入口模块门禁，以及此前 WP-14 OAuth 与真实服务验证。
- 日志位于本机 `/tmp/deepzora-full-go-test.log`（未纳入仓库）。

## 第二轮（`cb2872d45`，含后续 WP-04/05/09 修复）

- 被测 HEAD：`cb2872d45`（Go 代码含 WP-04 记忆自动写入/ACP Goal runtime 实例密钥策略、WP-05 子代理候选/MCP App 链接/未知授权等级/损坏清单启用失败关闭、WP-09 Team 审查调度/浏览器作用域等门禁）。
- 命令：`go test -p 2 -timeout=30m -count=1 ./...`
- 结果：退出码 1；**161 个包 `ok`，19 个包无测试文件，仅 `internal/sandbox` 失败**。
- 主要耗时：`desktop` 795.566s、`internal/control` 253.151s、`internal/boot` 169.751s、`internal/cli` 96.039s、`internal/acp` 17.605s、`internal/memory` 5.401s、`internal/pluginpkg` 1.619s、`internal/capdiag` 0.929s、`internal/plugincenter` 0.877s。
- 唯一失败仍为本机回收站环境问题：`internal/sandbox` / `TestSeatbeltCoversSubmoduleGitDirsByPattern` 报 `mavis-trash` OSStatus -5000 (-2700)；无其他失败、panic 或超时。
- 日志位于本机 `/tmp/deepzora-full-go-test.log`（未纳入仓库）。
## 第三轮（`7084399dd`，含 WP-09 Team stop 门禁顺序修复与最新 WP-14/共享工作台改动）
- 被测 HEAD：`7084399dd`（Go 代码含 `ce556fae3` 的 `StopTeamSeat`/`StopTeamGroup` 门禁前移及此前 WP-04/05/09/14 全部改动）。
- 命令：`go test -p 2 -timeout=30m -count=1 ./...`
- 结果：退出码 1；**161 个包 `ok`，19 个包无测试文件，仅 `internal/sandbox` 失败**（1 个失败包）。
- 主要耗时：`desktop` 884.470s、`internal/control` 305.411s、`internal/boot` 183.805s、`internal/cli` 102.503s、`internal/acp` 16.467s、`internal/memory` 4.897s、`internal/pluginpkg` 1.459s、`internal/capdiag` 0.864s、`internal/plugincenter` 0.996s、`internal/sandbox` 11.260s。
- 唯一失败仍为本机回收站环境问题：`internal/sandbox` / `TestSeatbeltCoversSubmoduleGitDirsByPattern` 报 `mavis-trash` OSStatus -5000 (-2700)；无其他失败、panic 或超时。
- 日志位于本机 `/tmp/deepzora-full-go-test.log`（未纳入仓库）。

## 第四轮（起点 `54a9733fc`，运行中加入 `48fc9ef20` 启动器测试，2026-12-21）

- 被测起点 HEAD：`54a9733fc`；运行到第 13 分钟时新增 `internal/plugin/launcher_env_concurrency_test.go`（提交 `48fc9ef20`，`internal/plugin` 尚未被调度，随后全包 18.499s 通过，另单独复跑 `go test ./internal/plugin -count=1` 18.109s 通过）；之后提交仅为文档与 SDK 证据。
- 命令：`go test -p 2 -timeout=30m -count=1 ./...`
- 结果：退出码 1；**160 个包 `ok`，19 个包无测试文件，2 个失败包**。
  - `desktop`（870.861s）：`TestAuditCanonicalIdleClearRegistry` 的 `TempDir RemoveAll cleanup` 竞态（`desktop-sessions-v5/by-id: directory not empty`）；单独复跑 `go test ./desktop -run '^TestAuditCanonicalIdleClearRegistry$' -count=1 -v` 通过（1.95s）。
  - `internal/sandbox`：既有本机回收站环境问题 `TestSeatbeltCoversSubmoduleGitDirsByPattern`（`mavis-trash` OSStatus -5000/-2700）。
- 无其他失败、panic 或测试超时。
- 主要耗时：`internal/control` 255.682s、`internal/boot` 180.227s、`internal/session` 138.496s、`internal/worktree` 115.583s、`internal/cli` 99.364s、`internal/history` 38.378s、`internal/agent` 36.961s、`internal/gitcmd` 21.557s、`internal/plugin` 18.499s、`internal/config` 19.068s、`internal/acp` 17.501s、`engine` 16.978s、`internal/team` 15.139s、`internal/plugincenter` 0.923s、`internal/sandbox` 12.301s。
- 日志位于本机 `/tmp/deepzora-full-go-test.log`（未纳入仓库）。
