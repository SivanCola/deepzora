# WP-11 迁移 Rust 桌面工作台

状态：契约类型与回放种子已落地，桌面工作台 UI 迁移尚未完成。

## 已完成

- 在现有宿主契约生成器中新增 Rust 代码生成：
  - `desktop/internal/hostrpc/rust.go` 生成确定性 Rust 类型文件，包含 `PROTOCOL_VERSION`、`CONTRACT_DIGEST`、`EVENTS`、`COMMAND_NAMES` 与全部契约 DTO 的 serde 结构体（JSON 字段名用 rename 保留，可选字段映射 Option 并跳过 None）。
  - `host_rpc.go` 的 `-emit-contract` 同时输出 `desktop/frontend/src/generated/hostContract.generated.rs`，保持私有宿主协议为唯一事实源。
  - `TestHostContractGeneratedFilesAreCurrent` 将 Rust 生成文件纳入一致性检查：手改或漂移会被拒绝。
- 新增 Rust crate `desktop-rust/contract`（`deepzora-host-contract`）：
  - 直接 `include!` 生成的契约类型，供后续 Rune 桌面/ WASM 工作台共享。
  - 使用锁定工具链 Rust 1.99.1 与 serde/serde_json，`cargo test -p deepzora-host-contract` 通过 3 项测试：协议版本/摘要/事件/命令常量、`BillingValuation` JSON 往返、录制面板事件 `desktop-rust/contract/tests/fixtures/event_panel.json` 回放为 `EventwireEvent`（校验 extension panel、items、actions）。
- 工作区 `desktop-rust/Cargo.toml` 加入 `contract` 成员，`Cargo.lock` 记录 serde/serde_json 依赖。

## 验证结果（2026-12-18，macOS arm64）

- `go test ./desktop -run TestHostContractGeneratedFilesAreCurrent -count=1` 通过。
- `cd desktop-rust && CARGO_NET_OFFLINE=true cargo test -p deepzora-host-contract` 通过（3 passed）。
- 证据：`evidence/desktop-contract-test.txt`、`evidence/rust-contract-test.txt`。

## 未完成（WP-11 验收前必须补齐）

- Rune 桌面工作台 UI 尚未按使用路径迁移：会话/草稿/审批、Markdown/差异/终端/设置、插件页/托盘/通知/更新/崩溃恢复/内嵌浏览器。
- 反向宿主请求录制回放、模块安装能力协商、完整滚动与历史契约（小上滑停止跟随、双向翻页回收、跨会话迟到事件、组合输入、长表格复制）尚未在 Rust 工作台实现与验证。
- 尚未替换 Electron 或完成三平台构建验收。
