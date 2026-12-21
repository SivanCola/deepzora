# WP-09 桌面模块页直接安装动作（2026-12-20）

平台：macOS arm64。

## 实现

- `desktop/frontend/src/components/CapabilitiesPanel.tsx` Modules 页：
  - 存在未安装的可选模块（非 `coding`）时显示“官方模块仓库”输入框（`caps.modulesInstallSource`），源为空时预览按钮禁用，并提示 `caps.modulesSourceRequired`。
  - 每个未安装模块行提供“预览计划”按钮，调用既有 `app.PlanOfficialPlugin(source, "official/<id>", "", false, false)`，解析并展示 `planId` 与该计划的 `warnings`。
  - 预览后该行切换为“安装计划”/“取消”；确认安装调用既有 `app.InstallOfficialPlugin(source, "official/<id>", planId, "", false, false)`，成功后刷新 `Modules()` 与 `Plugins()` 并显示 `official.installed` 成功提示。
- 复用现有桌面契约方法，未新增字段/命令/契约摘要变更；locale 增补 `caps.modulesInstallSource`、`caps.modulesSourceRequired`（en/zh）。

## 测试

- `desktop/frontend/src/__tests__/module-settings-page.test.tsx` 扩展：无源时预览禁用；填写源后预览传参正确并展示 planId 与依赖警告；确认安装复用同一 planId；安装后 browser 模块行刷新为 Installed/Enabled/Source plugincenter:official/browser，摘要变为 2 of 3 installed modules enabled。
- 验证命令（cwd `desktop/frontend`）：
  - `node_modules/.bin/tsx src/__tests__/module-settings-page.test.tsx` 通过
  - `node_modules/.bin/tsx src/__tests__/official-plugin-center.test.tsx` 通过
  - `node_modules/.bin/tsx src/__tests__/plugin-settings-actions.test.tsx` 通过
  - `node_modules/.bin/tsc --noEmit -p tsconfig.test.json` 通过

## 限定

- 仅验证前端组件与模拟桌面绑定交互；使用真实签名仓库和真实桌面 GUI 的端到端安装仍待与 WP-03/13 候选打包一起验证。
- 未在 Windows/Linux 运行；未在真实 Rust 窗口验证（当前 Rust 工作台仍为只读 Modules 状态页）。
