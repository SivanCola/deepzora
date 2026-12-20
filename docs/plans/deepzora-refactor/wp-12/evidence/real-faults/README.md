# WP-12 真实 APFS 磁盘满与 SIGKILL 中断演练证据

由 `python3 scripts/verify-wp12-real-faults.py` 在 macOS arm64 生成，**14/14** 断言通过（`result.json`/`verify.log`）。

- 32 MiB APFS 磁盘镜像挂载成功并用于真实 ENOSPC：填充卷后仅留约 1–2.4 MiB 可用空间。
- staging 复制期间真实 ENOSPC：`deepzora-migrate -action run` 非零退出，stderr 含 `no space left on device`；未创建目标、无残留 staging/manifest，源文件逐字节与权限不变；移除填充文件后重试到达 `completed`，目标与源一致且 `.env` 为 0600。见 `staging-enospc-stderr.txt`。
- 回退备份期间真实 ENOSPC：非零退出并含 `no space left on device`；manifest 仍为 `completed` 且无 rollback 记录，目标（含新写入 `rust-desktop/new-state.bin`）不变；移除填充文件后重试到达 `rolled_back`，`rollback/new-version` 保留新版本数据，`rollback/legacy-compatible` 不含新版专有目录。见 `rollback-enospc-stderr.txt`。
- staging 复制期间真实 `SIGKILL`：观察到 staging 目录后杀掉进程（返回码 -9），目标未创建、源不变、残留部分 staging；重试清理 staging 并到达 `completed`，目标与源一致。见 `staging-sigkill-stderr.txt`。
- 回退备份复制期间真实 `SIGKILL`：返回码 -9，manifest 仍为 `completed` 且无 rollback 记录，目标不变；重试到达 `rolled_back` 并生成新版本备份与旧版兼容副本。见 `rollback-sigkill-stderr.txt`。

**限定说明**：APFS 磁盘镜像模拟真实写满错误，SIGKILL 模拟进程被突然终止；两者不等同于主机真实断电/重启或硬件掉电；未验证权限异常、旧版/新版真实并发交接与 Windows/Linux。
