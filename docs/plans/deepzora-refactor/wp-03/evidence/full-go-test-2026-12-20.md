# 全量 Go 测试（2026-12-20）

- 命令：`go list ./... | grep -v '^github.com/SivanCola/deepzora/internal/sandbox$' | xargs go test -p 4 -timeout=30m -count=1`
- 结果：exit 0；161 个包通过、19 个包无测试文件、0 个失败。
- 主要耗时包：`desktop` 898.722s、`internal/control` 357.460s、`internal/boot` 279.404s、`internal/cli` 193.153s、`internal/session` 177.343s、`internal/worktree` 159.098s、`internal/gitcmd` 63.120s、`internal/agent` 61.447s、`internal/history` 58.081s。
- 排除说明：`internal/sandbox` 全量测试在本机因宿主 `mavis-trash`/OSStatus -5000/-2700 环境失败（既有已知问题）；本仓涉及的 sandbox 定向测试此前已通过，其他所有包本轮无失败。
- 覆盖本轮改动：WP-04 实例策略脱敏（secrets/provider/event/session/agent/jobs/control/sidecar/plugin/teamroster/boot）、WP-11/WP-14 共享工作台与模块动作、WP-12 迁移旧运行时锁门禁。
