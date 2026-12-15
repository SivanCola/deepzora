# Deepzora independence / Deepzora 独立维护

Deepzora is independently maintained at [SivanCola/deepzora](https://github.com/SivanCola/deepzora).
Deepzora uses the [MIT License](../LICENSE). The upstream MIT text is
preserved in [LICENSE-MIT](../LICENSE-MIT), and upstream authorship remains in
[NOTICE](../NOTICE). See [LICENSING.md](../LICENSING.md) and the
[brand policy](../TRADEMARK_POLICY.md).
`release-notes/`, `CHANGELOG.md`, and recorded historical evidence describe upstream
history; retaining them does not authorize publishing a Deepzora release with the
same historical identity. Prepare and review new Deepzora release notes first.

Deepzora 在自己的仓库独立维护，采用 [MIT 许可证](../LICENSE)。上游 MIT 许可证、提交作者
及历史记录完整保留，品牌另受[品牌政策](../TRADEMARK_POLICY.zh-CN.md)约束。
历史发布说明仍属于上游历史，不代表 Deepzora 已发布相同版本。

| Surface / 项目 | Deepzora identity / 独立身份 |
| --- | --- |
| Repository / 仓库 | `SivanCola/deepzora`, branch `main` |
| Product / 应用名称 | `Deepzora` |
| CLI / 命令 | `deepzora` (distinct from the Nix package manager) |
| Desktop application ID | `com.deepzora.desktop` |
| macOS/Linux home / 数据目录 | `~/.deepzora` |
| Windows home / 数据目录 | `%APPDATA%/deepzora` |
| Explicit home / 自定义目录 | `DEEPZORA_HOME`, `DEEPZORA_STATE_HOME`, `DEEPZORA_CACHE_HOME` |
| Project settings / 项目设置 | `.deepzora/`, `deepzora.toml`, `DEEPZORA.md` |
| npm root / npm 主包 | `@sivancola/deepzora` |
| npm platform packages / 平台包 | `@sivancola/deepzora-cli-{darwin,linux,win32}-{arm64,x64}` |
| Homebrew release tap / 发布 tap | `SivanCola/homebrew-deepzora` |

## Current version baseline / 当前版本基线

The current Deepzora implementation is the first supported baseline. Its
configuration, session storage, desktop RPC and update manifests have one
current contract. Reasonix/Deeper identities, earlier Deepzora formats,
automatic migrations, historical imports and deprecated source aliases are
not supported. Unsupported input is rejected without rewriting the source.

本项目将当前 Deepzora 实现视为第一个受支持版本。配置、会话、桌面接口和更新
清单只使用当前契约，不读取或迁移 Reasonix/Deeper 及过去 Deepzora 版本的数据。
没有历史导入入口；旧格式和旧设置必须明确拒绝，不能自动转换或悄悄忽略。

| Contract / 契约 | Supported baseline / 支持基线 |
| --- | --- |
| Configuration / 配置 | `config_version = 12`; current fields only / 仅当前字段 |
| Canonical session / 统一会话 | `deepzora.session.linear/v4`, schema 4, storage revision 3 |
| Agent session log / Agent 日志 | Current schema-2 DAG with stable message/head identities / 当前 schema-2 DAG |
| Native plugin manifest / 原生插件 | Current manifest v2 / 当前 v2 清单 |
| Permission preset / 权限预设 | `read-only`, `workspace-write`, `danger-full-access` |
| Collaboration mode / 协作模式 | `normal`, `plan` |
| Desktop RPC / 桌面接口 | Generated current contract / 自动生成的当前契约 |
| Update artifacts / 更新产物 | Current immutable signed manifests and supported install layouts / 当前不可变签名清单与安装布局 |

“第一个版本”指兼容性边界，并不把内部 schema 数字改成 1，也不重写 Git 历史、
MIT 许可证、NOTICE 或上游作者信息。当前 Claude/Codex/MCP、供应商协议以及
操作系统适配属于产品功能，继续维护。会话持久化、崩溃恢复、归档与恢复、远端
接管和安装事务恢复同样属于当前功能，不能当成历史兼容代码删除。

For the removal scope and maintenance rule, see
[Current contract](current-version-baseline.md).

## CI and release setup / CI 和发布配置

The frontend and Electron use the shared `desktop/pnpm-lock.yaml`; dependency
updates must refresh that workspace lockfile. Keep TypeScript 6 while the
architecture checks depend on its compiler API. React and its type packages
stay on the 19.2 patch line until a newer runtime passes the existing startup
bundle budget. Dependency upgrades do not relax performance or security gates.

前端和 Electron 共用 `desktop/pnpm-lock.yaml`，升级依赖时必须同步更新工作区锁文件。
架构检查仍依赖 TypeScript 6 的编译器 API；React 及其类型包暂时保持 19.2 补丁版本，
后续运行时通过现有首屏体积预算后再升级。依赖升级不放宽性能或安全检查门槛。

The root and desktop modules use Go 1.26.9 and `golang.org/x/net` 0.60.0
to address the reachable standard-library and HTTP/2 vulnerabilities reported
by the release validation scanner. When a local Go configuration disables
automatic toolchain selection, run validation with `GOTOOLCHAIN=go1.26.9`.

根模块和桌面模块使用 Go 1.26.9 与 `golang.org/x/net` 0.60.0，修复发布验证
扫描器发现的可达标准库与 HTTP/2 漏洞。本地 Go 配置若关闭自动工具链选择，
验证时应显式设置 `GOTOOLCHAIN=go1.26.9`。

The compact CI runs the root and desktop Go suites once on each of Linux,
macOS, and Windows. It builds the frontend once, reuses its verified artifact,
and keeps lint, race, SDK, renderer, and release-control checks. Packaged release
qualification stays in the release workflows; see [CI baseline](CI_BASELINE.md).

精简后的 CI 在 Linux、macOS 和 Windows 各执行一次根模块和桌面 Go 测试，
前端只构建一次并复用经过校验的产物。lint、race、SDK、渲染器及发布控制检查
仍然保留，正式安装包验收由发布工作流负责，详见 [CI 基线](CI_BASELINE.md)。

Push and PR CI runs against `main`. CI checks do not require publishing keys.
Protect `main` and create a GitHub environment named `release` with required
reviewers. The candidate/promotion workflows preserve protected-branch checks,
immutable tag creation, artifact verification, and release approval.
Do not disable these checks to compensate for missing credentials.

CI 对 `main` 的推送和 PR 生效，不需要发布凭据。正式发布前，启用 `main`
分支保护并配置带审批人的 `release` Environment；候选构建和发布保留来源校验、
原子标签、产物校验与审批要求。

Configure the following in this repository's Actions settings, using your own
accounts and keys. Never copy credentials from the upstream project.

For the standard release pipeline, create the separate `SivanCola/homebrew-deepzora`
repository and obtain publishing rights for the npm `@sivancola` user or organization.
普通 CI 和本次代码推送不需要这些发布凭据；首次正式发布前需要准备自有 tap 仓库、npm scope、
签名证书，以及下表中的 Secrets 和 Variables。

| Secret / 凭据 | Required for / 用途 |
| --- | --- |
| `MINISIGN_PRIVATE_KEY` | Deepzora's encrypted artifact signing key / 加密产物签名私钥 |
| `MINISIGN_PASSWORD` | Password for that key / 私钥密码 |
| `APPLE_CERT_P12` | Base64 Developer ID Application certificate / macOS 签名证书 |
| `APPLE_CERT_PASSWORD` | P12 password / 证书密码 |
| `APPLE_API_KEY_P8` | Base64 App Store Connect API private key / 公证 API 私钥 |
| `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID` | Notarization identity / 公证 API 身份 |
| `CERTUM_USERNAME`, `CERTUM_OTP_URI`, `CERTUM_KEY_ID` | Your Certum SimplySign account, OTP URI and certificate SHA-1 thumbprint / Windows 签名 |
| npm trusted publishing (OIDC) | Authorize `release-promote.yml` in `release` for publish and dist-tag on all seven packages / 七个 npm 包分别授权发布和标签管理，无需长期令牌 |
| `HOMEBREW_TAP_TOKEN` | Write access to your separate `homebrew-deepzora` tap / 自有 tap 写入权限 |
| `RELEASE_TAG_TOKEN` | Dedicated token allowed by your tag rules and allowed to read attestations / 发布标签身份 |

### Release identity and protection rules / 发布身份和保护规则

Use a dedicated fine-grained token owned by `SivanCola`, restricted to
`SivanCola/deepzora`, with **Contents: Read and write**, **Actions: Read-only**,
**Attestations: Read-only**, and required **Metadata: Read-only**. Save it as
`RELEASE_TAG_TOKEN`; set the repository variable `RELEASE_TAG_ACTOR` to `SivanCola`.
No account, administration, secret-management, or workflow-write permission is
granted. The current token expires on **2027-01-08**; replace it before expiry.
Contents permission covers repository content as well as tags, so branch and tag
rules remain essential. Never reuse a broadly scoped local GitHub credential.

专用 fine-grained Token 仅授权 `SivanCola/deepzora`：Contents 读写，Actions、
Attestations 和 Metadata 只读。保存在 `RELEASE_TAG_TOKEN`，发布身份变量填
`SivanCola`。不授予账号、管理设置、Secrets 或工作流写入权限；当前 Token
于 **2027-01-08** 到期。Contents 权限也涵盖仓库内容，因此必须保留分支和标签规则。

The target `main` ruleset requires a PR, resolved review conversations and
one GitHub Actions result, **CI Gate**. It blocks deletion and force pushes
and has no bypass actors. Single-maintainer mode requires zero external
approvals. CI Gate verifies the selected application, website and CodeQL results.
The [CI baseline](CI_BASELINE.md) maps the work behind this check.

For the one-time migration, run `node scripts/ci-required-checks.mjs` to preview
the change. Once the migration PR has completed full validation, an authorized
administrator can run `node scripts/ci-required-checks.mjs --apply PR_NUMBER`
before merging it. The script verifies the latest PR revision and GitHub Actions
identity, replaces the seven existing contexts in a single ruleset update and
checks the effective protection. Refresh older open PRs against the new main
before merging them so they also report CI Gate.

`main` 的目标规则要求通过 PR 合入、解决所有评审讨论，并通过 GitHub Actions 提供的
**CI Gate**。禁止删除和强推，不设置绕过名单。单人维护模式不强制他人批准。
[CI 基线](CI_BASELINE.md) 列出了这项检查核验的工作。

迁移时先用 `node scripts/ci-required-checks.mjs` 只读预演。迁移 PR 的最新提交通过
全量验证后，由获授权的管理员在合并前执行
`node scripts/ci-required-checks.mjs --apply PR_NUMBER`。脚本核对提交和检查来源，
一次性将原有七项检查替换为一项，并复核实际生效的规则。旧 PR 在合并前需同步新
main，生成 CI Gate 结果。

Two active tag rulesets cover `v*`, `npm-v*`, and `desktop-v*`. The creation
ruleset authorizes only the `SivanCola` user to create matching tags. A separate
immutable ruleset blocks all updates and deletions with no bypass actors,
including the publisher. This permits atomic first publication without granting
permission to rewrite an existing release identity.

发布标签使用两套规则：仅 `SivanCola` 可创建，另一套无绕过名单的规则禁止任何人
修改或删除既有标签，包括发布身份本身；因此可原子创建，但不能改写已有发布身份。

The `release` environment accepts only the `main` branch and requires approval
by `SivanCola`. Single-maintainer mode permits the workflow initiator to approve
their own run; it still pauses for explicit manual approval. Administrators
cannot bypass the environment's configured approval. When a second maintainer
joins, enable prevention of self-review and require an independent PR approval.
Credential and policy setup does not publish tags, packages, or releases.

`release` 仅允许 `main` 分支部署，由 `SivanCola` 人工审批。单人维护时允许批准
自己发起的流程，但仍需明确手动批准；管理员不能跳过环境审批。增加第二位维护者后，
可开启禁止自审和独立 PR 审批。配置凭据与规则本身不会创建发布标签或发布软件。

Repository Variables / 仓库变量:

- `MINISIGN_PUBLIC_KEY`: the single base64 key line from `deepzora.pub`, matching the
  private key above. It is public, not a secret. Desktop and privileged update
  helpers share the committed [Deepzora public key](../desktop/internal/update/deepzora.pub).
  Builds embed this key by default; `MINISIGN_PUBLIC_KEY` can override it at link
  time. Empty or invalid keys reject updates; the upstream key is never used.
- `RELEASE_TAG_ACTOR`: GitHub login for `RELEASE_TAG_TOKEN`.
- `RELEASE_SIGNING_ATTESTATION`: optional fingerprint only after your
  standalone Windows signing check succeeds; orchestrated same-run checks can
  provide their own verified evidence.

### Update signing key / 更新签名密钥

Deepzora's update signing key ID is **`98F231C2F91824B7`**. Its public key is
committed in `desktop/internal/update/deepzora.pub` and embedded by the shared
verification package, including local builds. Configure the same single base64
key line as the repository variable `MINISIGN_PUBLIC_KEY`; the CI signer checks
that its private key matches this public key before writing a signature.

Deepzora 更新签名密钥 ID 为 **`98F231C2F91824B7`**。公钥随项目提交，应用和更新助手
默认使用共享校验模块中嵌入的公钥，本地构建也生效。Actions 的 `MINISIGN_PUBLIC_KEY`
变量填同一把公钥的单行 base64；签名工具会先检查私钥与该公钥是否匹配。

Save the complete encrypted `deepzora.key` text as `MINISIGN_PRIVATE_KEY` and its
password as `MINISIGN_PASSWORD` in this repository's Actions Secrets. Use a
cryptographically random password. Keep a recovery copy of both outside Git in
owner-only storage (directory mode `0700`, private files `0600`) and back them up
in a secure password manager or offline store. GitHub does not return secret
values after saving them. Never commit or print private material.

将加密的 `deepzora.key` 完整文本保存到 `MINISIGN_PRIVATE_KEY`，随机密码保存到
`MINISIGN_PASSWORD`。恢复备份放在 Git 仓库外，仅允许当前用户读取；还应备份到
安全密码管理器或离线介质。GitHub 保存后无法取回 Secret 原文，私钥和密码不提交、不输出。

The repository's `desktop/cmd/sign` tool can generate a pair with
`go run ./cmd/sign genkey /a/private/directory`, with `MINISIGN_PASSWORD` supplied
only through the process environment. Do not generate a replacement for a
released key without a migration plan: existing clients trust the key embedded
in their installed version. MINISIGN authenticates update artifacts; Apple
notarization and Windows code signing still require their separate credentials.

可通过项目签名工具生成密钥，密码只经进程环境传入。首次发布后，不应随意重生成密钥：
已安装客户端只信任其内嵌公钥，换钥需要更新迁移方案。MINISIGN 负责更新产物验签，
macOS 公证与 Windows 代码签名仍需各自的凭据。

品牌重命名会改变发送给模型的静态系统提示和工具说明，因此第一次请求可能需要
重新建立缓存；新的静态前缀与 schema 已重录并通过稳定性测试，逐回合保持不变。

## GitHub updates / GitHub 更新

Publish signed assets and the Stable `latest.json` manifest on the
`desktop-vX.Y.Z` release in `SivanCola/deepzora`. The annotated `vX.Y.Z` tag
links older clients to that release. Updates prefer
`https://downloads.deepzora.app/desktop/latest.json` and immutable R2 files,
with GitHub latest and GitHub downloads as fallback. Both sources require
Minisign and SHA-256 checks. Recovery preserves newer pointers.

桌面应用及内置工具统一更新。GitHub latest 指向桌面 Release，应用优先从已验证的
R2 镜像获取更新，失败时回退到 GitHub。两个渠道均要求 Minisign 和 SHA-256 校验。
旧客户端仍可通过兼容标签找到新版本说明。恢复不会覆盖更新的指针。

`GITHUB_TOKEN` is provided by GitHub automatically. Optional maintenance secrets
are `DEEPSEEK_API_KEY` (live E2E and AI issue labels), `ACKNOWLEDGMENTS_TOKEN`
(acknowledgments PRs), and `STAR_HISTORY_GITHUB_TOKEN` (optional chart quota override;
otherwise the chart uses GitHub's automatic token). They are not
needed for ordinary compilation and tests.
Optional mirror diagnostics require your own `CLOUDFLARE_API_TOKEN` and
`CLOUDFLARE_ZONE_NAME`, `CLOUDFLARE_DOWNLOAD_HOST`, `CLOUDFLARE_MANIFEST_URL`
variables; mirror publishing additionally needs `R2_ACCESS_KEY_ID`,
`R2_SECRET_ACCESS_KEY`, `R2_ACCOUNT_ID`, `R2_BUCKET`, and `R2_PUBLIC_BASE`.
Leave `ENABLE_R2_MIRROR` unset unless intentionally maintaining the legacy mirror.
Upstream artifact-run reuse and unsigned legacy exceptions are rejected.
The legacy R2 mirror is opt-in only
and is separate from the current `ENABLE_R2_DOWNLOADS` workflow that publishes
the verified download mirror, App pointer, and website pointer.

Crash/metrics uploads are disabled until explicitly configured via
`DEEPZORA_REPORT_ENDPOINT`, `DEEPZORA_TELEMETRY_ENDPOINT`, `DEEPZORA_PING_ENDPOINT`, or
`DEEPZORA_METRICS_ENDPOINT`. These optional backends are yours to operate; no
upstream collector or guessed Deepzora domain is contacted by default.

崩溃报告仍可本地保存；未配置自有服务时不上传。此代码修改不等于发布已签名软件：
证书、受保护分支及跨平台正式产物验收须在首次发布前完成。

## Deepzora rename and CI / 改名与 CI

The official website is [deepzora.app](https://deepzora.app), hosted on Cloudflare
Pages; see [website configuration](../website/README.md). GitHub remains the
canonical release source, with verified downloads and the App update mirror on
`downloads.deepzora.app`; see [the mirror runbook](R2_DOWNLOAD_MIRROR.md).

Root and desktop Go modules, commands, installers, app ID,
project files, user directories, protocol handlers, and release links
use Deepzora. The existing independent MINISIGN public key is retained byte for
byte.

明确导入的旧 Deeper 会话及 `deeper-plugin.json` / `deeper.io/plugin/v2`
仍可读取；新数据使用 Deepzora 标识，不自动搬迁旧用户目录。中断的 Deeper
会话清理仅接受精确匹配会话 ID 的旧凭据，未知格式仍拒绝。

CI Gate covers the planned functional regressions,
platform checks, startup budgets, CodeQL, and update/signing/publication guards.
The duplicate full-Go coverage report (without a threshold or report consumer)
was removed. Timing evidence is collected only for application and contract jobs. PR-body cache/docs formatting guards
and upstream v1/v2/v3 labeling were removed. App memory soak and diagnostic
performance monitoring remain available by manual dispatch; they no longer run
on every PR, main push, or daily schedule. Functional ownership regressions stay
in ordinary CI. Automatic star-history commits were removed.
