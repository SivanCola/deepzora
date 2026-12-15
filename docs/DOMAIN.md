# deepzora.app

[Deepzora 官网](https://deepzora.app/)使用 Cloudflare Pages，源码位于
[website](../website/README.md)，提供[中文](https://deepzora.app/#download)及
[英文](https://deepzora.app/en/#download)桌面端和 CLI 下载页面。

GitHub 上的 `SivanCola/deepzora` 是正式发布源。`downloads.deepzora.app`
提供已校验的 R2 下载镜像。桌面客户端先读取 `/desktop/latest.json`，
失败时回退到 GitHub。官网构建读取 `/website/latest.json` 指向的版本清单，
按清单展示桌面端和独立 CLI 下载。0.0.11 和 0.0.12 仅提供桌面端。

`deepzora.com` 在腾讯云 DNSPod 管理，桌面发布流程不依赖这个域名。若后续需要接入，
先在托管平台绑定根域和 `www`，按该平台提供的记录类型和值配置 DNSPod，
验证域名并启用 HTTPS 后再设置重定向。

详细配置与恢复步骤见 [R2 镜像手册](R2_DOWNLOAD_MIRROR.md)和
[发布手册](RELEASE_HANDBOOK.zh-CN.md)。域名调整时保留签名密钥和旧版更新路径，
核验 HTTPS、安装包签名和实际下载。请勿把 DNS、R2 或部署凭据写入源码或聊天。
