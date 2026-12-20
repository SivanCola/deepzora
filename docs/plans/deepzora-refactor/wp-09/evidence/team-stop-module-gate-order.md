# 桌面 Team 停止入口模块门禁顺序（2026-12-21）

- 问题：`desktop/team_group_api.go` 的 `StopTeamSeat` 与 `StopTeamGroup` 在 `withTeamWriter` 的 `requireTeamModule` 门禁之前调用 `cancelTeamMemoryReviewTarget`，Team 模块缺失或被 `[modules] team=false` 收窄时仍会修改 memory review worker 的待处理队列或取消运行中的 review。
- 修复：两个入口在取消 review 目标前先执行 `requireTeamModule()`，模块禁用时直接返回 `ErrDesktopModuleDisabled`，不读取 Team 存储、不停止 worker、不启动 Team host。
- 新增回归测试 `desktop/team_group_module_gate_test.go` 的 `TestStopTeamEntriesDoNotCancelReviewWorkerWhenModuleDisabled`：构造本地 `teamMemoryReviews` 并预置待处理任务，断言两个入口返回 ErrDesktopModuleDisabled 且 pending 队列保持 1 项。
- 验证：`gofmt -w desktop/team_group_api.go desktop/team_group_module_gate_test.go`；`go test ./desktop -run 'TestStopTeamEntriesDoNotCancelReviewWorkerWhenModuleDisabled|TestDesktopTeamModuleGatesDirectHostActions|TestDesktopTeamModuleGatesReadOnlyHostActions' -count=1 -timeout=180s` 通过（0.948s）。
- 限定：仅 macOS arm64 运行；未运行 Windows/Linux。
