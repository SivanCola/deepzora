# WP-13 原生候选发布与切换

状态：**进行中（未完成验收）**。现有 macOS arm64 Electron 打包候选与 WP-12 升级链路已有多轮端到端证据；Rust 原生桌面替换未完成，正式签名/公证/装订、Windows/Linux 安装升级、三平台性能基线与 Electron 分发停止仍未完成。

## 已有可复用基础

- 打包候选：`desktop/build/candidate/darwin-arm64/Deepzora.app`（本地未签名构建，不入库）；打包与真实启动证据见 `wp-03/evidence/desktop-package-darwin/`（真实启动候选壳、契约摘要、`Version`、`Platform`、壳关闭后 Go 服务退出）。
- 官方插件中心 GUI 与 organizer 在打包候选上的端到端证据见 `wp-08/evidence/electron-official-plugin-center/packaged-app/` 与 `wp-10/evidence/electron-organizer/packaged-app/`。
- 旧版 v0.0.16 数据迁移、启动前自动升级、旧写者锁、磁盘满/SIGKILL/权限错误与回退演练见 `wp-12/README.md` 及 `wp-12/evidence/`。
- 共享 Rune 工作台与四引擎 Web 证据见 `wp-11/README.md`、`wp-14/README.md`、`wp-15/README.md`。

## 新增性能基线测量脚本

- 新增 `scripts/refactor-performance-baseline.mjs`：用 Playwright Electron 启动打包应用，隔离临时 user-data/home/workspace，等待 `deepzora://app/index.html`、`window.deepzoraDesktop`、`Version` 及 composer 可输入（无初始会话时创建手动项目会话并激活），记录启动到可输入毫秒数、空闲指定秒数后进程树 RSS/进程数、子进程退出结果；默认参数为 `--runs 10 --idle-seconds 300`（验收规模），可传较小值快速冒烟。
- 冒烟验证：`node scripts/refactor-performance-baseline.mjs --runs 1 --idle-seconds 2 --evidence docs/plans/deepzora-refactor/wp-13/evidence/performance-baseline` 通过，输出 `evidence/performance-baseline/pilot.json`（打包 Electron 候选：启动到可输入 6414 ms、2 秒空闲进程树 RSS 628 MB、5 个进程、壳关闭后子进程全部退出）。`acceptanceReady=false`，仅为脚本冒烟，不是性能验收或阈值冻结依据。
- 正式验收仍待：同机同数据 10 次启动中位数（启动到可输入与空闲 5 分钟进程树内存）、固定回放至少 200 次输入/滚动事件 P95 延迟、以及与稳定版的 30% 改善/5% 不退化比较；Rust 原生候选尚未完成，尚无法替换 Electron 测量。

## 验收缺口

- Rust 原生客户端尚未完整替换 Electron（真实窗口交互、内嵌浏览器、原生对话框/托盘/DevTools、团队密钥保护等见 WP-11/12）。
- 未完成 Developer ID 签名、公证、装订、Gatekeeper 隔离运行与正式更新清单/线上发布索引；Windows/Linux 打包、安装、升级、回退仅交叉编译通过，未实际运行。
- 未实际执行旧版 → 原生、原生 → 下一候选两次升级；未停止分发 Electron；React Web 保留回退入口。
