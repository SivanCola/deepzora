# WP-12 真实 v0.0.16 桌面锁与启动前自动升级证据

由 `node scripts/verify-wp12-desktop-startup-v0016.mjs` 在 macOS arm64 生成，**15/15** 断言通过（`result.json`/`verify.log`）。

- `result.json` / `verify.log`：从 tag `desktop-v0.0.16` 构建真实旧桌面服务并生成两轮会话；旧服务持锁时当前 `deepzora-desktop --host-rpc` 启动前升级失败关闭且不创建目标；旧服务停写并加入合成模块使用标记后，当前桌面自动迁移（`resumed`）、安装 4 个使用中官方模块、恢复旧会话历史并可重复启动。
- `running-legacy-guard.json`：旧写者锁活跃时当前桌面启动的真实 stdout/stderr 与目标目录状态。
- `old-home-files.json`：迁移前旧 home 的逐文件 SHA-256/权限快照。
- `manifest.json` / `upgrade-receipt.json` / `plugin-center.lock.json`：迁移清单、0600 成功回执与 4 个官方模块安装锁。
- `stderr-first.txt` / `stderr-second.txt`：首次与重复启动的桌面服务 stderr。

**限定说明**：模块使用标记为合成文件（叠加在真实 v0.0.16 桌面服务生成的旧 home 上）；旧 home 通过旧桌面服务 `--host-rpc` 生成而非旧 Electron GUI；官方模块仓库使用临时测试签名密钥；未验证打包安装器/更新器接线、Windows/Linux、真实断电与真实磁盘满。
