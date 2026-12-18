# Deepzora 通用引擎与功能重构实施方案

Deepzora 将提供一个可嵌入、可独立运行的 Go 引擎。官方产品用它提供精简的通用 Agent，第三方可用同一引擎开发插件和独立应用。先交付 Rust 原生桌面端，再把共享界面编译到 Web。

[Deepzora 工程拆分与验收清单（15 个工作包）](./work-packages.md)

## 已明确的范围

- **官方客户端。** Deepzora 定位为通用 AI Agent。全新安装只预装并启用编程模块，用户可以禁用或替换它。
- **通用能力。** 关闭编程模块后，官方客户端仍支持文件读写、搜索、联网、记忆和命令执行。各项权限分别控制，启用功能不等同于批准每次操作。
- **编程模块。** 代码理解、Git 工作流、语言服务（LSP）和代码审查归入编程模块。关闭模块会移除专用功能。若仍授权执行命令，用户依然可以通过命令行调用 Git。
- **通用引擎。** 独立应用可以省去官方编程模块。通用会话和扩展机制需要在没有编程模块时正常运行。
- **标准组件。** 插件可贡献命令、卡片、表单和操作按钮，由客户端统一绘制，保持默认界面精简。
- **可选自定义界面。** 复杂功能可以提供独立页面、面板和交互，用户打开时再加载。一般插件无需打包自定义界面。
- **独立进程。** 首版支持第三方应用启动本地引擎进程，通过跨语言协议管理会话、接收流式结果和处理审批，无需安装 Deepzora 桌面版。
- **Go SDK。** 首版同时提供可直接导入的 Go 包。开发者能把引擎编进自己的应用，无需另行启动引擎进程。
- **桌面端交付。** 引擎与 Rust 原生客户端并行推进，保留现有稳定版，完成全部约定功能和升级验收后淘汰 Electron。
- **官方 Web 工作台。** 保留 `deepzora web`。桌面先迁移到 Rust，随后 Web 使用 Rust 编译的 WebAssembly（WASM）界面，尽可能共用组件。过渡期保留 React Web。
- **按需安装。** 团队协作、定时任务、消息渠道和内置浏览器通过官方插件中心获取。未安装时不占用工作区，也不启动对应的后台服务。
- **无感升级。** 自动安装旧版用户已使用的官方模块和必要依赖，保留会话、配置、记忆、密钥、既有插件以及各自的启用状态。新安装仍然只预装编程模块。
- **分级授权。** 基础内容按声明接入，普通插件默认受限，本机代码保留完全信任模式。已有插件沿用能核实的原授权，新增权限须由用户确认。
- **开发者交付。** 提供可独立运行的接入示例、插件示例、接口与权限说明、升级指南和兼容性测试。

## 现有基础与设计建议

![共享界面与引擎的职责](./assets/architecture.png)

在 [main 4cee6b178](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/EXTENSIONS.zh-CN.md) 中，插件可以分发技能、工具、模型和界面卡片。独立应用可用 [ACP](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/ACP.zh-CN.md) 启动本地进程，接收流式消息和权限请求。两条入口都有基础。

[智能体预设](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/agentpreset/doc.go) 可以替换编程提示词、筛选工具。[ACP 新建会话](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/acp/protocol.go#L165-L173) 目前没有预设选择字段。历史预设丢失时还可能[回到默认智能体](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/agent_preset_select.go#L62-L68)。

**建议用资料整理助手验证两种用法。** 同一个功能包可在官方客户端安装，也可由独立应用加载。独立应用只开放资料检索和整理，即使恢复会话时找不到预设，也不能意外获得执行命令的权限。代码型扩展拥有本机进程权限，工具筛选无法限制它们直接访问系统。

### 编程模块的关闭与恢复

[工作区工具](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/tool/builtin/workspace.go#L63-L101)已分别注册文件、搜索、命令和代码索引。还需处理[子代理的编程指令](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/agent/task.go#L30-L44)、[仓库探测](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/workspace_repo.go#L18-L34)和[重载时保留的系统提示词](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/runtime_plan.go#L47-L70)。

**建议的切换规则。** 当前回合沿用已装配的模块，变更在下一回合生效。恢复旧会话时保留历史，按当前模块重新生成指令和可用工具，并让子代理、工具调用和客户端入口使用同一份权限配置。

**验收案例。** 关闭编程模块后，检索两份会议记录并写出摘要。允许命令执行时可以调用本地转换程序。另行禁用命令执行后，内置命令工具应拒绝调用，文件检索与摘要仍可完成。恢复旧编程会话后，历史可读，专用代码工具保持关闭。

**实现时需检查工具能否被实际调用。** 当前[工具注册逻辑](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/boot.go#L2106-L2153)把空清单解释为启用全部内置工具。[工具分发](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/boot.go#L654-L671)也区分模型可见范围和实际注册范围。建议为新接口区分“沿用默认配置”和“明确不启用任何工具”，保留旧配置语义。

### 插件在不同客户端中的表现

现有 [v2 扩展协议](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/EXTENSION_PROTOCOL.zh-CN.md#L94-L105) 将展示信息和请求输入分开，禁止在标准组件里注入脚本。命令行将[卡片按钮显示为命令](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/cli/extension_surface.go#L111-L127)，[ACP 提问](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/acp/dispatch.go#L497-L531)目前按问题返回单个选项。复杂表单需要提供简化交互。

**建议的自定义界面实现。** 保持标准组件协议不变。参考 [MCP Apps 的隔离与降级机制](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/mcp-2026-apps.md)，为面板单独定义打开、关闭和资源释放流程。现有 MCP App 展示的是工具结果卡片，独立面板仍要设计。面板只接收当前会话授权的数据，关闭、重载或卸载后拒绝旧请求。

#### 示例：资料整理插件

1. 用户运行 `/docs:organize`。插件先列出文件、建议分类和预期变更，保持源文件不动。
2. 支持面板的客户端可按需打开拖拽分类视图。只有标准组件时，用卡片和单选问题确认分类规则。命令行可用参数选择规则，缺少必要输入时只返回预览。
3. 用户确认分类后，引擎按文件权限决定是否写入，取消时不修改文件。[当前协议](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/EXTENSION_PROTOCOL.generated.md#L31-L33)没有通用写文件请求。建议先由引擎的文件工具执行，避免面板直接取得文件系统权限。
4. 写入成功后，各端返回相同的文件清单。关闭面板释放界面资源，保留任务结果。

### 独立应用如何复用引擎

**建议共用一套执行逻辑。** 以现有 [会话控制接口](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/control/port.go#L285-L301) 为基础，提取一个只负责启动与关闭、会话、任务、事件、审批和能力选择的引擎接口。两种接入方式共用它。窗口、托盘和浏览器布局仍由客户端负责。

**独立进程接入。** 优先复用 [deepzora acp](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/cli/acp.go#L29-L43) 的标准输入输出协议和[现有会话方法](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/acp/service.go#L134-L162)。通过能力协商增补应用允许的工具、模块和预设。若旧引擎不能执行应用要求的权限限制，直接说明缺失能力并停止创建受限会话。旧编辑器可继续走原有流程。

**Go SDK 接入。** [根模块](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/go.mod)和[桌面模块](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/go.mod)目前通过本地路径互相引用，[CLI 的 Web 命令](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/cli/web.go#L10)还导入桌面服务。建议先分清引擎与产品装配的依赖方向，再提供有正式版本的 Go 包。公开参数和返回值使用公开类型，不要求外部应用导入 internal 包或复制仓库的本地路径配置。

**应用数据边界。** 建议由应用指定配置、凭据来源、会话和缓存目录。SDK 运行时不修改宿主进程的环境变量、当前目录或信号处理。不同应用访问同一项目时，保留现有[跨进程写入保护](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/config/paths.go#L184-L196)。

**SDK 的独立构建。** 建议公开一个轻量的 `engine` 包。将[由 CLI 注册的模型和工具](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/cmd/deepzora/main.go#L15-L19)改为可按实例选择。检查[读取凭据时写入进程环境的路径](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/config/dotenv.go#L74-L92)。验收从仓库外的空 Go 模块执行，禁用本地工作区和路径替换，检查依赖中不含 CLI、Web 或桌面包。

#### 两种接入方式的共同验收

- 在干净环境分别运行跨语言示例和仓库外的 Go 示例。前者只携带引擎程序，后者只引用发布的 SDK。两者均能在未安装官方桌面版、未启用编程模块时完成资料整理。
- 用相同的本地测试数据验证检索、流式预览、批准后写入、拒绝后不写入、取消和恢复。重新连接或打开历史会话不能重复执行已经完成的写入。
- 在应用明确关闭命令工具后，预设变化、子代理或重载均不能重新启用该工具。分别测试进程断连与 SDK 关闭，确认资源释放且宿主应用继续运行。
- 用外部 Windows 程序验证 SDK 不会意外启动第二个宿主。现有[文件监听辅助进程](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/skill/skillwatch/backend_helper.go#L62-L86)会再次启动当前可执行文件，而[测试程序默认跳过监听](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/skill_watch.go#L11-L16)。建议 SDK 由宿主显式提供监听方式。
- 在同一进程中创建两个不同配置的实例，确认凭据、语言、日志和会话互不串用。关闭其中一个时，等待[资源释放信号](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/control/controller.go#L3685-L3694)或报告超时，另一个实例可继续处理任务。

## 分阶段实施与验收建议

[当前基线](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/DESKTOP_ARCHITECTURE.zh-CN.md) 为 main 的 4cee6b178。Go 引擎与原生桌面可以并行重构。桌面优先交付，Web 迁移放在桌面主流程稳定之后。早期仅验证同一 Rust 组件可在浏览器运行，避免选用只能在桌面工作的依赖。 配套清单将五阶段拆为 15 个工作包，逐项列出依赖、交付物与验收证据。

### 第一阶段 · 固定现有行为，验证两个关键风险

- 引擎侧列出功能、配置、数据归属和权限入口。用同一份本地任务回放记录事件、审批、取消和恢复结果，作为两种接入方式的对照。
- 桌面侧先验证 Rust 原生输入、长对话滚动、切换会话和一次审批。另做内嵌浏览器与自定义面板的可行性验证，尽早暴露输入法、焦点、隔离和跨平台问题。Rune 是候选框架，验收前不锁定具体渲染库。
- 在相同硬件、模型回放和数据集上记录启动到可输入、空闲进程树内存、输入与滚动延迟、首包及安装可选组件后的体积。分别测试打开浏览器前后，不把模型等待时间算成界面耗时。

### 第二阶段 · 独立交付引擎，打通原生会话

- 提取引擎接口和按实例配置，交付独立进程与 Go SDK。完成两类仓库外示例，并用现有 CLI、Web、ACP 和 Electron 回归同一任务。
- 原生端接入会话列表、输入草稿、流式回答、历史翻页、文件变更预览、审批、取消和恢复。断开重连不能重放写入，切换会话不能把旧事件送到新会话。

### 第三阶段 · 迁移模块和宿主能力

- 先打通模块发现、安装、依赖校验、停用和卸载，再迁移团队、消息渠道、定时任务和浏览器。让预装的编程模块也走同一套启停流程，并能用独立包替换。用资料整理插件覆盖标准组件、自定义面板和无图形界面调用。
- 逐项替换终端、窗口、托盘、通知、文件对话框、更新器和[团队密钥保护](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/electron/src/main/teamKey.ts)。按[浏览器契约](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/DESKTOP_BROWSER.zh-CN.md)验证登录分区、人工接管、授权撤销、下载与本地 HTML 预览。外部浏览器自动化通过后仍需验收窗口内的实际操作。

### 第四阶段 · 原生桌面升级和稳定版切换

- 在 macOS、Windows、Linux 上用真实安装包分别验证全新安装、旧版升级、二次升级、退出、卸载与数据保留。沿用[发布候选流程](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/RELEASE_CANDIDATES.zh-CN.md)核验签名、公证、安装包和更新清单。先做隔离演练。
- 切换前逐项核对功能、性能、历史数据及扩展兼容结果。在测试副本演练回退，旧版本无法安全读取新格式时恢复兼容副本，避免两个版本同时写入。验证完成后再停止分发 Electron，保留旧版升级所需的更新文件。

### 第五阶段 · 统一 Web 界面并结束过渡

- 复用桌面已验收的 Rust 组件，用浏览器适配层衔接 WASM 和现有本机服务。用相同的会话、审批、资料整理插件验证原生与浏览器结果。
- 先在候选版切换 Web 资源。验收官方 CLI 内嵌制品、浏览器兼容和旧数据恢复。稳定后移除旧 React 工作台及其专属构建依赖，保留插件自带网页资源的支持。

## 极简安装包与可选模块

**全新安装。** 通用能力、技能与 MCP 接入、插件管理和标准界面组件属于基础产品。安装包只附带编程模块。用户可在插件中心发现其他模块。

**模块依赖建议。** [消息渠道绑定团队成员](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/BOT_CHANNELS.md#L3-L14)。安装飞书等渠道时列出需要的成员管理能力与权限，一次展示完整安装清单。普通定时任务可独立使用，指定团队成员时才需要协作支持。若有依赖仍在使用，卸载前列出影响并保留配置。

**浏览器单独分发。** 普通网页抓取和搜索独立于内置浏览器。建议缺少浏览器模块时提供安装入口和 HTML 源码查看，避免[自动回退到外部 Chrome](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/browser_backend.go#L23-L40)。自定义插件面板的显示不应要求用户安装浏览器自动化模块。

**安装与更新建议。** 复用[插件预览、安装锁和中断恢复](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/installsource/catalog.go#L58-L92)。现有目录按 Git 提交获取源码。官方模块另走签名制品下载，按操作系统、处理器架构及协议版本匹配，禁用编程且未安装 Git 时也能获取。离线包执行相同校验。

**全新安装验收。** 检查包内文件、模块登记、可用工具和启动进程。断网启动时能使用本地基础功能，不自动安装其他模块。安装后出现对应入口，停用后不再接收新任务，卸载后重新启动也不会自行恢复。

### 旧版用户无感迁移

升级时自动识别并安装已使用的官方模块，不要求重新配置。[桌面启动](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/app.go#L322-L355)会恢复密钥、消息渠道和定时任务。要把识别、安装、启用分开，避免把从未用过的功能当作正在使用。

1. **在本地判断使用情况。** 建议依据用户创建的成员、群组、已绑定渠道、保存的任务、持久浏览器标签和明确的自定义配置识别模块。浏览器控制[原本默认开启](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/docs/DESKTOP_BROWSER.zh-CN.md#L33-L63)，单凭默认值不触发下载。仅有历史内容时保留可读记录。曾用但手动停用的模块安装后仍停用。
2. **切换前准备。** 生成本次升级清单，固定每个官方模块、依赖和版本。检查签名、兼容性、可用空间和备份可恢复性。准备失败时保持旧版本及其后台服务，提示重试或导入离线包。保留既有第三方插件，不因同名条目替换来源或扩大授权。
3. **交接后台任务。** 旧版先停止接收新任务，保存进度并释放写入锁。新版校验配置和密钥后再接管，只恢复原先启用的连接和调度。[团队任务投递中断时不重发](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/team_schedules.go#L41-L68)，[普通定时任务](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/heartbeat.go#L191-L212)保留原执行规则。
4. **反复升级和回退验证。** 覆盖首次安装、旧版未使用可选功能、已启用飞书及团队定时任务、手动停用、下载中断、签名失败和接管中断。重复执行迁移不能重复创建成员、重复投递或使停用项复活。回退前停止新服务，保留切换后产生的数据并校验旧版可读副本。
5. **核对用户可见结果。** 比对旧会话、附件和草稿，核对模型与记忆设置、密钥可解密性、已有插件及其开关。用隔离账号或本地测试服务验证渠道只回复原请求方，首次启动无需打开设置即可恢复任务。

## 插件授权和兼容

目前[扩展进程继承完整环境](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/extension/sidecar/process.go#L164-L184)，并且可能[覆盖宿主拒绝](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/extension/dispatch/dispatch.go#L239-L252)。建议插件中心按实际行为逐项展示权限，以需要的最高等级决定安装流程。

- **基础。** 主题、提示词和界面描述不直接获得文件或进程权限。技能触发的工具调用继续走引擎审批。
- **受限。** 文件、联网和工具请求由引擎代为执行。逐项核对应用上限、模块是否启用、插件授权、会话权限和当前操作审批。界面按钮或表单确认不能代替文件写入批准。
- **完全信任。** [本地 MCP 默认宿主模式](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/boot.go#L2272-L2298)、命令钩子和 v2 本机扩展可以绕过引擎直接操作系统。未能验证实际隔离时，按完全信任处理，不承诺文件或环境变量隔离。独立应用可禁止加载这类进程。

### 实施和验收建议

1. **在启动前执行授权检查。** 按应用生成允许加载的清单。覆盖[模型解析前启动](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/runtime.go#L169-L197)、[MCP 后台发现](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/boot.go#L783-L808)、[安装后连接](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/boot/boot.go#L1166-L1191)、[全局与插件钩子](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/hook/hook.go#L234-L251)、辅助模型、子代理、重载和恢复。SDK 默认不加载官方桌面端的全局插件。
2. **继承可验证的授权。** 对照安装记录、来源、命令和权限。来源变化、追加本机程序、扩大目录或网络范围时先展示差异。拒绝新增授权后维持原版本与原权限，无法确认原授权的高权限入口保持暂停并标明原因。
3. **约束引擎调用。** 应用禁止的能力及用户明确拒绝的操作，插件不能通过权限回调重新放行。依赖旧版放行行为的插件须列入兼容性说明。官方签名、社区审核与用户授权分别判断，开发目录链接不取得官方身份。
4. **覆盖升级与撤权。** [现有 v2 清单严格解码](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/internal/pluginpkg/manifest_v2.go#L77-L105)，新字段先做版本协商。分别验证新装、旧授权升级、拒绝扩权、禁用后重启、恢复旧会话和无缓存发现。用测试程序记录实际启动次数，未获授权时应为零。撤销后拒绝新调用并释放相应进程。

## CLI、编辑器与 Web 交付

**CLI。** 建议保留现有调用方式、退出码、机器可读输出和脚本的标准输出边界。以旧版的会话列表、任务监控、工具审批和取消用例核对。没有安装团队模块时，已保留的成员记录仍应能通过只读查询访问。

**ACP 编辑器。** 保留现有启动命令和协议。将新能力放在协商结果中，未声明支持的编辑器继续接收文本。旧客户端回归覆盖建立会话、流式回答、拒绝审批、取消、断开、恢复和关闭。

**本机 Web。** 延续 [CLI 内嵌资源](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/web_enabled.go#L20-L55) 和[版本校验](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/frontend/src/lib/webTransport.ts#L7-L43)。保留回环地址、浏览器认证、单控制页面、刷新恢复和断线不重放。沿用独立的 [web-ui 状态目录与共享会话](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/desktop/tabs.go#L3043-L3050)，不自动接管桌面后台任务。

**共享 Rust 界面。** 在桌面阶段就把会话列表、消息、输入、审批、差异视图和标准插件组件放入平台无关的 Rust 包。桌面用原生窗口与私有标准输入输出通道，浏览器用 WASM、浏览器事件和已认证的 WebSocket。两端都由 Go 决定工具权限和持久化写入。

### Web 切换条件

[OpenCode 的发布说明](https://opencode.ai/changelog/v2.6.0)列出新版 Web 对浏览器特性的要求。Deepzora 应在选型阶段实测 WASM 特性、图形后端、无障碍和输入法。不要假设浏览器均支持同一组能力。若目标浏览器缺少必要特性，先保留已有 React 入口，待兼容方案验证通过后再切换。

在未安装 Electron 的环境中，直接从发布候选 CLI 启动 Web。沿用[真实工作台用例](https://github.com/SivanCola/deepzora/blob/4cee6b17869e9744ac3f38335ef57391b702284d/scripts/test-web-workspace.py#L162-L225)，验证审批前文件未变、刷新不绕过审批、批准后只写一次、重启不重发模型请求。加测 WASM 资源加载、中文输入、键盘导航、复制粘贴、插件回退、弱图形环境和无 Git 的文档目录。
