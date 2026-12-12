# 发版候选

实际操作请使用[中文发布手册](RELEASE_HANDBOOK.zh-CN.md)，其中包含发版前检查、
逐步命令、审批、R2/官网自动更新和失败恢复。本页补充候选封存及验证机制。

发布／下载页须链接[代码签名政策](../CODE_SIGNING_POLICY.zh-CN.md)及
[隐私政策](../PRIVACY.zh-CN.md)，`scripts/release-notes.mjs` 会包含两个链接。
应持续更新授权状态及数据流说明。独立 SignPath 授权仍待审核，见
[审核材料](SIGNPATH_REVIEW.zh-CN.md)。

`scripts/release-windows-policy.mjs` 仅为 Windows v0.0.1、v0.0.2、v0.0.3、v0.0.4、v0.0.5 和 v0.0.6 Stable 设置临时 Authenticode 例外；
后续版本不会因缺少凭据自动采用未签名模式。Windows 制品身份及候选记录明确保存
`windowsAuthenticode=unsigned`。Minisign 完整性、来源验证和最终安装包验收仍须通过，
macOS 签名及公证要求不变。

受保护的 `main` 控制工作流在 Stable 发布说明审核并嵌入后准备不可变候选。
`Prepare release candidate` 使用 `version` 构建桌面端及其内置工具，签名
桌面文件、执行最终安装包的原生验收并封存记录。`Publish release candidate`
只接受该记录，验证来源与文件字节，经过一次 `release` 批准后原子创建 `desktop-vX.Y.Z` 与兼容标签 `vX.Y.Z`。
从 v0.0.11 起只在桌面标签下发布安装包和 `release-event.json`。
`recover` 复用相同的封存文件，不重新构建或签名。

从 v0.0.8 起，Windows 只提供安装包。最终 x64、ARM64 安装包在原生 runner 上验收
启动、重复启动、正常退出、卸载及用户数据保留。schema 3 回执绑定安装包与纯文本
迁移 ZIP 的 SHA-256；封存时再次独立检查迁移 ZIP 的精确内容。
回执还要求从已发布的 v0.0.7 安装包和便携包分别执行原生升级：运行真实旧客户端，
使用它自带的已签名更新助手，正常退出、激活并重启当前候选，验证新版本启动、
重复启动、正常退出和数据保留。公开发布及 R2 推进后，固定检出的 v0.0.7 源码
还会在原生 x64、ARM64 上，用原有清单校验、安装包选择、下载、Minisign 校验和
缓存代码访问真实公开更新通道。该验收属于发布工作流；恢复已被新版替代的历史
版本时不会倒退公开更新指针来测试旧目标。

v0.0.7 及更早更新器会在任意平台更新前严格校验全部 11 个下载条目，包括两个
`*-Portable.zip` 名称；Windows 更新路线实际已经指向 `*-Setup.exe`，现有便携
安装也使用该安装器更新。因此保留旧 ZIP 条目和真实的 Minisign 签名文件，从
v0.0.8 起 ZIP 仅含 `WINDOWS-INSTALLER-ONLY.txt`，列出对应版本和架构的安装包
链接，不含程序。不能删条目、把 ZIP URL 改指向 EXE、伪造摘要或放宽清单校验。
官网及 v0.0.8 起的下载导航只展示 Windows 安装包，历史发布文件和不可变镜像索引
保持字节不变。v0.0.7 继续要求
schema 2 的安装包和便携版原生验收，历史未签名例外继续使用 schema 1。

渲染发布说明时会为贡献者署名：`refs` 中属于合并请求的编号后面加上
`by @作者`；属于 issue 的编号，对 GitHub 记录为关闭它的每个已合并请求加上
`fixed in #M by @作者`。结尾的「贡献者」列表按首次出现顺序列出这些真人作者，
每人一次。直接推送修复的 issue 和机器人作者保持原样。查询需要 GitHub 令牌（`GH_TOKEN`，
本地没有时用 `gh auth token`），以及 `issues: read` 和 `pull-requests: read` 权限。
暂时性失败（5xx、限流、连接中断）会退避重试；重试后仍失败或鉴权失败时，渲染以
`release_credits.*` 错误码失败，而不是发布缺少署名的说明。指向讨论或不存在的编号保持原样并给出警告。

封存任务只渲染一次，写进候选包的 `evidence/release-notes.md`，记录为
`notes.renderedPath` 并与 `notes.renderedSha256` 绑定。发布时校验候选包后直接发布这份
内容，不再访问 GitHub，因此封存之后作者改名、issue 新关联了修复或接口故障都不会改变或
阻塞发布内容。本改动之前封存的候选没有 `renderedPath`，仍按原方式从自身源码离线渲染。

需要验收但不发布时，在受保护的 `main` 上调度 `Prepare release candidate`，
填写 `version` 和 `rehearsal=true`。可使用已有审核完成的版本进行隔离演练。
它使用独立的 `release-candidate-rehearsal-*` 产物，记录
`purpose=rehearsal`，无法通过正式发布的解析和文件验证入口。Desktop 子流程
仅在这个不发布的模式下接受已存在的版本标签。该运行仍须完成源码 CI、签名和
原生验收。演练不会创建标签、GitHub Release 或更新 R2 指针及官网。

封存后以候选 ID 在 `main` 上运行 `Verify release candidate rehearsal`。
这个独立工作流按精确的记录和文件 artifact ID 下载，验证 GitHub 归档摘要、
受保护的生产 run、OIDC 文件证明、封存文件摘要和原生验收凭据。保留 90 天的
报告绑定生产和复核 run；复核过程不需要编译器或签名凭证。它证明同一份签名
文件可以跨 run 复用，不等于公开发布，也不能代替下一次正式发布的公开验收。

候选文件保留 30 天，记录和验收证据保留 90 天。尚未发布时若文件过期，需
重新准备候选。正式发布后的标签、桌面安装包和更新清单以产品公开
postflight 为准；通过后自动同步并完整校验 R2，再触发官网 `main` 构建及中英文
生产页面验收。完整交付需确认这两个阶段都成功，见[发布手册](RELEASE_HANDBOOK.zh-CN.md)。
