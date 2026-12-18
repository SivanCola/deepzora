# WP-03 全量 `go test ./...` 首轮记录（2026-12-18）

被测提交：`e25bfecd0`（此后又提交了 provider/tool 实例目录与环境探测策略改动，最终验收前需重跑）。

命令：

```sh
go test ./... -count=1 > /tmp/wp03-go-test-all.log 2>&1
```

结果：总退出码 1（日志 3,983 行）。除以下两项外，全部包通过（含 `engine`、`internal/boot`、`internal/control`、`internal/cli`、`internal/plugincenter`、`internal/team`、`internal/worktree`、`desktop` 以外的所有包）。

## 失败 1：`desktop` 包测试超时 + 单个 MCP 授权断言失败

- `TestReconnectMCPServerKeepsInvokingWorkspaceWhenActiveTabChanges` 在全量并发运行时失败：`authorization operation drifted from its invoking workspace: no configured MCP server named "h"`。
- 包内测试运行到 10 分钟默认超时：`panic: test timed out after 10m0s`，超时点记录为 `TestModelSettingsRemovalRetryKeepsFailedTargetAndAppliesInactiveSibling`（全量并发资源竞争下执行缓慢）。
- 单独复现：

```sh
go test ./desktop -run 'TestReconnectMCPServerKeepsInvokingWorkspaceWhenActiveTabChanges|TestModelSettingsRemovalRetryKeepsFailedTargetAndAppliesInactiveSibling' -count=1 -v -timeout 3m
```

结果两个测试均通过（2.141s）。因此需在最终提交上以更高超时/更低并行度重跑 `desktop` 与全量套件确认。

## 失败 2：`internal/sandbox` 的 seatbelt 测试（环境工具问题）

- `TestSeatbeltCoversSubmoduleGitDirsByPattern` 失败：`mavis-trash: failed to trash ... OSStatus -5000 (-2700)`；本机回收站辅助工具导致测试清理失败，与改动无关。重复定向运行时同样复现。

## 交叉编译检查

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...   # exit 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./... # exit 0
```

两平台全部包可交叉编译（仅编译检查，不是三平台打包或运行验收）。

## 其他观察

- `go test ./internal/boot -count=1` 在全量运行之前曾单独通过（102s）；全量中 `internal/boot` 包亦无 FAIL 输出。
- 所有其余包输出 `ok` 或 `[no test files]`；详见本地 `/tmp/wp03-go-test-all.log`（未纳入仓库）。
