# WP-09 可选模块进程级门禁

- 脚本：`scripts/verify-wp09-module-process-gate.py`。
- 使用真实 `deepzora web --no-open` 进程、全新 home 与预置 `[browser] enabled=true` + 假 Chrome 可执行路径；`plugin-center.lock.json` 对 `official/browser/team/scheduler/bots` 写入卸载墓碑，阻止旧数据自动迁移补装模块。
- 同时放置启用的 `heartbeat-tasks.json` 任务；启动后确认没有 mock Chrome 标记、无 Chrome/假浏览器子进程、配置与心跳任务文件未改写、墓碑保留、SIGTERM 退出码 0。
- 结果：8/8 检查通过（`result.json`，服务日志脱敏在 `service.log`）。
