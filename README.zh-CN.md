<p align="center">
  <img src="desktop/branding/logo-ribbon.png" alt="Deepzora 橙色缎带 Logo" width="112" />
</p>

<h1 align="center">Deepzora</h1>

<p align="center">
  <strong>Reasonix 1.x 系列的独立衍生版本，可以理解为 Reasonix Mini。</strong>
</p>

<p align="center">
  适用于 macOS、Windows 和 Linux 的 AI 编程工作区。<br />
  自选模型，阅读代码、完成修改、运行测试。
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://github.com/SivanCola/deepzora/releases"><img src="https://img.shields.io/github/v/release/SivanCola/deepzora?style=flat-square&amp;color=f97316&amp;label=release" alt="最新发布版本" /></a>
  <a href="https://github.com/SivanCola/deepzora/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/SivanCola/deepzora/ci.yml?branch=main&amp;style=flat-square&amp;label=CI" alt="main 分支 CI" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-64748b?style=flat-square" alt="许可证：MIT" /></a>
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="#桌面版下载">桌面版下载</a> ·
  <a href="docs/GUIDE.zh-CN.md">使用指南</a> ·
  <a href="#文档导航">文档导航</a> ·
  <a href="https://github.com/SivanCola/deepzora/issues">反馈问题</a>
</p>

---

## 从 Reasonix 1.x 出发，独立演进

Deepzora 源自 **Reasonix 1.x 系列**（`main-v2`），使用独立品牌，持续维护并独立发布。你可以把它理解为 **Reasonix Mini**；这是对项目定位的说明，不是 Reasonix 官方的另一个产品版本，也不属于 Reasonix Studio 2.x 发布线。

选好项目，用自然语言描述任务，Agent 就能阅读文件、修改代码、执行命令和运行测试。你可以在桌面端查看改动和测试结果。内置 DeepSeek 预设，也支持自定义 OpenAI 兼容和 Anthropic 兼容供应商，自行选择模型连接。

Agent 在本机运行；模型请求所需的上下文会发送给你配置的供应商。数据存储、网络访问与可选诊断的说明见[隐私政策](PRIVACY.zh-CN.md)。

## 你可以用它做什么

| 理解项目并完成修改 | 掌握执行过程 | 接入自己的工作流 |
| --- | --- | --- |
| 阅读仓库、编辑文件、执行命令与测试，查看修改差异和检查结果。 | 先预览计划再实施，自选工具权限，按对话轮次回退受支持编辑工具的修改。 | 连接 MCP 工具、添加技能与扩展，通过 ACP 编辑器集成。 |
| [回合结果](docs/TURN_RESULTS.zh-CN.md) | [权限模式](docs/TOOL_APPROVAL_MODES.zh-CN.md) · [检查点](docs/CHECKPOINTS.zh-CN.md) | [扩展](docs/EXTENSIONS.zh-CN.md) |

检查点覆盖受支持的文件编辑工具，不覆盖 Shell 命令产生的文件副作用。

## 快速开始

1. [下载并安装](#桌面版下载)适合你系统的 Deepzora。
2. 打开应用，连接模型供应商并填写 API Key。
3. 选择项目目录，输入任务，例如：**“给 HTTP 客户端增加失败重试，并运行相关测试。”**
4. 查看修改和测试结果，在出现审批请求时决定是否继续。

从 v0.0.11 起只发布桌面版，内置命令行工具随应用一起更新。独立 CLI、npm 和 Homebrew 保留历史版本，后续更新请使用桌面端。

## 桌面版下载

**[加速下载 Deepzora 桌面版 →](https://downloads.deepzora.app/)** · [GitHub 下载与发布说明](https://github.com/SivanCola/deepzora/releases?q=%22Deepzora%20Desktop%22&expanded=true)

在发布页选择适合你系统和架构的安装包。可用安装包、安装说明及各版本的签名状态以对应发布说明为准，另见[代码签名政策](CODE_SIGNING_POLICY.zh-CN.md)。

支持的数据格式与兼容范围见[当前基线](docs/current-version-baseline.md)。

## 文档导航

维护者发版请按[中文发布手册](docs/RELEASE_HANDBOOK.zh-CN.md)操作，覆盖无人值守 Windows 签名与 Apple 公证、候选验收、正式审批、R2/官网更新、人工维护及失败恢复。

| 开始使用 | 配置与集成 | 开发与贡献 |
| --- | --- | --- |
| [使用指南](docs/GUIDE.zh-CN.md) | [模型设置](docs/MODEL_SETTINGS.zh-CN.md) | [贡献指南（English）](CONTRIBUTING.md) |
| [内置命令行工具](docs/CLI.zh-CN.md) | [配置路径](docs/CONFIG_PATHS.zh-CN.md) | [架构与规范（English）](docs/SPEC.md) |
| [计划与目标](docs/COLLABORATION_MODES.zh-CN.md) | [插件包](docs/PLUGIN_PACKAGES.zh-CN.md) | [桌面端开发（English）](desktop/README.md) |
| [权限与沙箱](docs/TOOL_APPROVAL_MODES.zh-CN.md) | [ACP 编辑器集成](docs/ACP.zh-CN.md) | [扩展协议](docs/EXTENSION_PROTOCOL.zh-CN.md) |
| [检查点与回退](docs/CHECKPOINTS.zh-CN.md) | [扩展与 MCP](docs/EXTENSIONS.zh-CN.md) | [发布候选](docs/RELEASE_CANDIDATES.zh-CN.md) |
| [上下文与记忆](docs/SESSION_MEMORY_RETRIEVAL.zh-CN.md) | [主题包](docs/THEME_PACK.zh-CN.md) | [可选反馈接收服务](supabase/README.md) |
| [团队快速开始](docs/TEAM.zh-CN.md#快速开始) | [智能体预设](docs/AGENT_PRESETS.zh-CN.md) · 按会话选择人设和工具白名单 | |

## 从源码构建

使用 [go.mod](go.mod) 固定的 Go 工具链、[.node-version](.node-version) 指定的 Node，以及 [desktop/package.json](desktop/package.json) 指定的 pnpm 版本。

```sh
git clone https://github.com/SivanCola/deepzora.git
cd deepzora
```

在仓库根目录执行以下命令，安装工作区指定的 pnpm 和依赖，然后启动桌面端。

```sh
cd desktop
npm install -g "$(node --print 'require("./package.json").packageManager')"
pnpm install --frozen-lockfile
pnpm dev:desktop
```

生产构建与原生安装包打包方式见[桌面端构建指南](desktop/README.md#build)。验证命令统一维护在[贡献指南](CONTRIBUTING.md#development-workflow)和[桌面端测试指南](desktop/README.md#test)中。

## 项目来源、许可与政策

Deepzora 基于 [DeepSeek-Reasonix 的 **1.x 系列**](https://github.com/esengine/DeepSeek-Reasonix/tree/main-v2)演进，感谢 Reasonix 作者与贡献者提供的基础。上游署名和来源完整保留在 [NOTICE](NOTICE)，原 MIT 许可原文保留在 [LICENSE-MIT](LICENSE-MIT)。Deepzora 使用独立的发布和更新渠道。

Deepzora 采用 [MIT 许可证](LICENSE)，允许商用、修改和再分发。软件的所有副本或实质性部分均须保留版权声明和许可声明。各组件的许可详见[许可说明](LICENSING.md)。独立的[品牌政策](TRADEMARK_POLICY.zh-CN.md)不限制软件许可证授予的权利。

[隐私政策](PRIVACY.zh-CN.md) · [代码签名政策](CODE_SIGNING_POLICY.zh-CN.md) · [SignPath 审核材料](docs/SIGNPATH_REVIEW.zh-CN.md) · [安全政策（English）](SECURITY.md)

---

<p align="center">
  <sub>源自 Reasonix 1.x，以 Deepzora 之名独立维护。</sub>
</p>
