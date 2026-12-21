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

## 最终树重跑（commit `786a7e25a`）

命令：

```sh
go test -p 2 -timeout=30m -count=1 ./... > /tmp/wp03-go-test-all-3.log 2>&1
```

结果（日志 186 行，退出码 1）：

- 161 个包含测试的包 `ok`，18 个包无测试文件，仅 `internal/sandbox` 失败。
- `desktop` **通过**（783.122s）：首轮的 `TestReconnectMCPServerKeepsInvokingWorkspaceWhenActiveTabChanges` 并发失败未复现；提高测试超时到 30m 后桌面全套完成。
- 关键包耗时：`internal/boot` 163.753s、`internal/control` 253.652s、`internal/cli` 95.956s、`internal/weboptions` 0.333s，全部通过。
- 唯一失败仍为本机回收站环境问题：`TestSeatbeltCoversSubmoduleGitDirsByPattern` 报 `mavis-trash: failed to trash ... OSStatus -5000 (-2700)`，与代码改动无关，需在有正常回收站辅助工具的环境复核。
- 该次重跑启动于提交 `786a7e25a`；之后工作树只追加了不改变 Go 代码的文档与证据记录。

## 最终树重跑（commit `fce3f0630`，2026-12-21）

命令：

```sh
go test -p 2 -timeout=30m -count=1 ./...
```

结果（退出码 1）：

- 161 个包含测试的包 `ok`，19 个包无测试文件，仅 `internal/sandbox` 失败。
- `desktop` **通过**（788.574s）。首轮在同一提交上曾出现一次既有清理竞态 `TestAuditCanonicalIdleClearRegistry`（TempDir RemoveAll 时后台写入 `.query-cache`），单独运行 3/3 通过，随后全套重跑未复现；日志与结论记录于本次重跑。
- 唯一失败仍为本机环境问题：`TestSeatbeltCoversSubmoduleGitDirsByPattern` 报 `mavis-trash` OSStatus -5000 (-2700)，与代码改动无关。
- 本轮提交 `f40997edc`（Web OAuth 回环）、`762697d59`（CLI 打开器校验/回收）、`418708e5a`（Bots 模块门禁）与 `d8ed6b078`（锁内夹具/生成号修复）均包含在此树中；之后只追加不改 Go 代码的文档与证据。

