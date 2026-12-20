# WP-12 桌面启动前自动升级证据

由 `python3 scripts/verify-wp12-desktop-startup-upgrade.py` 在 macOS arm64 生成，13/13 断言通过（`result.json`/`verify.log`）。

- `result.json` / `verify.log`：真实 `deepzora-desktop --host-rpc` 进程启动前自动迁移、模块安装、幂等重启、旧写者锁失败关闭与无仓库警告。
- `manifest.json` / `upgrade-receipt.json` / `plugin-center.lock.json`：首次启动完成迁移与 4 个使用中官方模块（bots/browser/scheduler/team）安装状态，回执 0600。
- `host-first-stderr.txt` / `host-second-stderr.txt` / `host-busy-stderr.txt` / `host-norepo-stderr.txt`：各场景真实桌面进程 stderr。
- `official-modules.txt`：临时测试签名模块仓库构建输出（仅测试密钥）。

**限定说明**：模块仓库为临时测试签名密钥与本地离线目录，非生产公钥/公网索引；旧 home 为测试脚本写入的旧版布局与使用标记（非真实 v0.0.16 安装）；未验证打包安装器/更新器接线、Windows/Linux 与真实断电。
