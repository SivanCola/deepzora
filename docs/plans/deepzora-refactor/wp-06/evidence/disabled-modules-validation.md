# 公开 SDK DisabledModules 未知名称校验（2026-12-21）

- 问题：`engine.Options.DisabledModules` 之前静默忽略未知名称，拼写错误会让模块保持启用。
- 修复：`buildEngineConfig` 对未知模块名返回 `engine: unknown disabled module` 错误；`Options.DisabledModules` 注释说明拒绝未知名称。
- 测试：新增 `TestEngineRejectsUnknownDisabledModule`；`go test ./engine -count=1 -timeout=180s` 通过。
- 限定：可选模块仍由宿主显式装配，SDK 默认不链接可选模块实现。
