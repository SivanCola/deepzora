# CI baseline / CI 基线

PRs and main pushes use the same path-based plan. **CI Gate** verifies the
plan against actual workflow and job results, including skipped jobs. The
application workflow expands only when needed. The optional timing collector
runs after application or release-contract checks. See [CI execution](../.github/CI_PERFORMANCE.md).

PR 和 main 推送共用一份按路径生成的计划。**CI Gate** 核验实际工作流与任务结果，
包括跳过的任务。按需展开应用验证，仅在执行应用或发布契约测试时采集耗时。
详见[CI 执行说明](../.github/CI_PERFORMANCE.zh-CN.md)。

| Owner / 检查 | Coverage / 范围 |
| --- | --- |
| `changes` | Plan checks and validate Markdown, local links and affected release notes / 生成计划，验证 Markdown、本地链接和相关发布说明 |
| `website` | Build both languages and verify downloads and deployment contracts / 双语构建、下载和部署契约 |
| `codeql` | Scan affected languages and retain weekly full coverage / 按语言扫描，保留每周全量 |
| `test` | Linux/macOS root full tests, which compile every package / Linux/macOS 根模块全量测试（编译全部包） |
| `windows-root` | Dynamically discovered complete root build/test coverage and both Windows PowerShell runtimes / 动态发现根模块全部包、完整构建与测试、两种 PowerShell |
| `root` | Workflow, signing and release contracts / 工作流、签名及发布契约 |
| `race` | Concurrency owners including agent, control, bot, session, inbox, and serve / 代理、控制器、机器人、会话、收件箱和服务等并发所有者 |
| `desktop-frontend` | Host contract drift check and one identified stable frontend build / 生成协议漂移校验和带身份的单次前端构建 |
| `desktop-tests` | Deduplicated frontend suites, Electron types/tests/build, packaging unit tests / 去重前端单测、Electron 和打包单测 |
| `desktop-browser` | Verify producer artifact; approval and transcript Chromium regressions / 校验产物身份后运行审批与 Transcript 浏览器回归 |
| `desktop-go` | Independent complete three-platform Go suites and lint; focused macOS races / 独立三平台整包验证，保留 macOS 并发检查 |
| `CI Gate` | Require successful detection and exact agreement with the plan / 唯一必需检查，要求检测成功且所有任务结果符合计划 |
| `lint` | Formatting, repository standards, pinned Go linter, and root platform build tags / 格式、仓库规范、固定版本 Go lint 和根模块平台构建标签 |

Changes to session queries, workspace state, startup settings or their benchmarks
also run one iteration of the affected benchmark suite in the existing Linux
`desktop-go` job. Full plans exercise it as well. The step checks that each
benchmark runs successfully and reports allocations. It sets no timing threshold.

会话查询、工作区状态、启动配置及相关基准发生变更时，现有 Linux `desktop-go`
任务会额外执行一轮基准。全量计划也包含此步骤。检查会确认各项基准实际执行成功，
并记录分配开销，不设置耗时阈值。

Windows desktop PRs execute the full module once after runner-volume temporary
storage made desktop sharding no longer cost-effective. Root PRs and main each
use one runner: the complete CLI package runs first, then the complete control
package, followed by every remaining package with at most two package processes.
The runner itself fails unless every discovered package passes or skips; the
protected aggregate requires successful detection and the planned result. Windows root and desktop tests
use `-count=1` to execute tests and avoid expensive result-cache input processing;
the compilation cache remains enabled. Both PowerShell runtime checks run before
the root suite with their unchanged two-minute limit. Root packages retain their
15-minute limit and share a 30-minute build/test budget within the existing
35-minute job. CI Gate checks the Windows result directly.
Windows 桌面采用 runner 工作卷临时目录后恢复整包，避免不再划算的分片开销。
根模块 PR 与 main 均采用一路全量执行：先独立运行完整 CLI 包，再运行完整 control
包，其余全部包最多两个包并发。执行器要求每个发现的包均 pass 或 skip，否则失败；
必需汇总核验路径检测成功及计划内结果。Windows 根模块与桌面使用 `-count=1` 实际执行测试，避免测试结果缓存的
昂贵输入处理；编译缓存保持启用。两种 PowerShell 检查先于根模块执行，仍各限两分钟。
根模块包级期限仍为15分钟，构建与测试共享30分钟预算，任务总上限仍为35分钟。
CI Gate 直接核验 Windows 结果，失败或缺失证据不能通过。

Remove obsolete historical-release partitions and credential-migration
acceptance, duplicate per-package selectors, stable/canary build duplication,
ordinary-CI installer packaging, and the large native capture/browser matrix.
Full Go suites replace the selectors; dedicated release workflows retain
signing, packaged startup, installer acceptance, and publication checks.
Manual diagnostic and app-memory workflows remain available; the unused Windows
benchmark tooling has been removed. A green ordinary
CI run is not packaged release qualification.

删除旧版本分片与旧凭据迁移验收、重复包选择器、稳定版与 canary 重复构建、
普通 CI 中的安装包构建，以及大型原生截图和浏览器矩阵。全量 Go 测试替代包
选择器；发布工作流继续承担签名、安装包启动、安装器验收和发布检查。
手动诊断与应用内存工作流仍可使用（已删除不再使用的 Windows 基准工具），普通 CI 通过不代表安装包已经完成发布验收。

Current platform tests use the registered native shell (`pwsh` on Windows),
the canonical `Deepzora.exe` entrypoint, and explicitly owned test services.
Remove fixtures requiring historical launcher migration, sandbox deny-marker
repair, or legacy sandbox mutexes. Keep current shortcut ownership, credential
ACL protection, durable-write errors, and full Windows package coverage.
Attachment integration tests await staging completion instead of assuming a
fixed delay is enough on a CI runner.
Native Windows desktop tests have a 35-minute package deadline and a 65-minute
job budget. Other desktop targets retain 15 minutes within a 35-minute job budget.

当前平台测试使用已注册的原生 Shell（Windows 为 `pwsh`）、规范入口
`Deepzora.exe` 和由测试明确管理的会话服务。删除要求迁移旧启动器、修复旧
沙箱拒绝标记或等待旧沙箱互斥锁的测试。保留当前快捷方式归属、凭据 ACL
保护、持久化写入错误及 Windows 全包覆盖。附件集成测试等待暂存完成，
避免用固定延时假定 CI 机器已经完成异步操作。
Windows 原生桌面全量测试包级期限为 35 分钟，任务预算为 65 分钟；
其他桌面平台包级期限仍为 15 分钟，任务总预算为 35 分钟。

The ProjectTree file budget increases by exactly two lines for explicit shared
query invalidation: refresh must observe the current title after a committed
identity-based rename. Oversized test files are split by responsibility instead
of increasing their budgets. No other repository budget is raised.

ProjectTree 文件预算仅增加两行，用于明确使共享查询失效，确保以不可变身份
重命名后能刷新已提交的标题。超长测试文件按职责拆分，没有提高它们的预算；
其余仓库预算没有上调。
