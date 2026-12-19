# WP-14 统一 Web UI 产物流水线证据（2026-12-19）

## 改动

- 新增 `scripts/prepare-web-ui.mjs` 与 `scripts/prepare-web-ui.test.mjs`。
  - 默认 `react` 模式调用既有 `buildWebUI()`；校验 `desktop/frontend/dist` 的 `index.html` 相对引用与 JS 资源，计算完整文件清单摘要并写入 `desktop/frontend/.deepzora-web-ui-artifact.json`。
  - `shared-wasm` 模式读取 `DEEPZORA_SHARED_WEB_DIST`（默认 `desktop-rust/target/wp-14-web-release`）：校验 `assets.json` schema `rune-web-assets-v1`、`wasm_features` 非空、逐文件路径安全/大小/SHA-256、`app.js` 加载器、`app_bg.wasm` 魔数 `0061736d` 且大于 10 MiB、`index.html` 只引用 `./app.js`/`./app_bg.wasm` 且无外部 URL；通过后清空并暂存 `desktop/frontend/dist`（保留 tracked `.gitkeep`），写入并校验同一清单。
  - `verify` 子命令只读复核清单与产物字节，拒绝额外文件、缺失文件、篡改文件与模式不匹配。
- 统一接入：`Makefile`（`build`/`cross`/`web-ui`/`web-ui-verify`/`workbench-web-stage`，支持 `WEB_UI` 与 `DEEPZORA_WEB_UI`）、`.goreleaser.yaml` before hook、`npm/build.mjs`、`scripts/build-release-cli-candidate.mjs`、`scripts/desktop-build.sh`、`.github/workflows/ci-checks.yml` 的 `desktop-frontend` 记录/上传清单与 `desktop-browser` 校验步骤；`scripts/ci-paths.mjs` 将新脚本与 `build-workbench-web.sh` 归入 Web 变更面并纳入 release control；`scripts/validate-release-control-plane.sh` 与 `scripts/test-release-control-contracts.sh` 纳入检查；`desktop/frontend/.gitignore` 忽略生成的清单。
- 新增 CI `workbench-web` 作业（`.github/workflows/ci-checks.yml`，条件 `fromJSON(inputs.plan).desktop.build`）：检出固定 Rune rev `1a448ef30f12dd184af88e7b753473687bc35b0e`（`anomalyco/rune`，`${GITHUB_WORKSPACE}/.rune-source`），安装 Rust `1.99.1`（minimal + clippy/rustfmt + `wasm32-unknown-unknown`），从 `desktop-rust/Cargo.lock` 读取 `wasm-bindgen` 版本并安装匹配 `wasm-bindgen-cli`（`0.2.129`），执行 `RUNE_SOURCE="$GITHUB_WORKSPACE/.rune-source" ./scripts/build-workbench-web.sh`，再以 `node scripts/prepare-web-ui.mjs --mode shared-wasm` 校验并暂存 `desktop/frontend/dist`，运行 `node --test scripts/prepare-web-ui.test.mjs`，上传 `desktop-rust/target/wp-14-web-release` 与共享产物清单（7 天）；`scripts/ci-plan.mjs` 将该作业纳入 `desktop.build` 门禁（未成功即阻断合并）。

## 本地验证

- `node --test scripts/prepare-web-ui.test.mjs`：3 项通过（共享产物暂存/清单/篡改拒绝、路径穿越/外部 URL/小 WASM 拒绝、React 默认构建/复用/校验）。
- `node --test scripts/prepare-web-ui.test.mjs scripts/build-web-ui.test.mjs scripts/ci-paths.test.mjs scripts/ci-workflow.test.mjs scripts/build-release-cli-candidate.test.mjs`：共 62 项相关测试通过（含 release contracts 全量 `scripts/test-release-control-contracts.sh` 与 `scripts/validate-release-control-plane.sh`）。
- 实际 React 产物：`node scripts/prepare-web-ui.mjs --mode react --reuse-dist` 生成 digest `eeaaf3c9…`（497 files）并 `verify` 通过；通过本地默认路径构建后，`desktop/frontend/dist` 已恢复 React 产物。
- 实际共享 Rune 产物：`node scripts/prepare-web-ui.mjs --mode shared-wasm --wasm-dist desktop-rust/target/wp-14-web-release --dist <tmp>/dist --manifest <tmp>/manifest.json` 生成 digest `1ffaf435…`（30 files）并 `verify` 通过；暂存真实共享产物到 `desktop/frontend/dist` 后 `CGO_ENABLED=0 go build ./cmd/deepzora` 成功，`python3 scripts/verify-wp14-workbench-web.py --dist desktop/frontend/dist --manifest docs/plans/deepzora-refactor/wp-14/evidence/web-build.json` 14 项全部通过；随后恢复 React dist。
- CI 作业契约本地验证（2026-12-20）：`node --test scripts/ci-workflow.test.mjs scripts/ci-plan.test.mjs scripts/ci-baseline.test.mjs scripts/prepare-web-ui.test.mjs` 34 项通过，`node desktop/frontend/scripts/check-motion-ci-contract.mjs` 通过，`actionlint`（忽略两个未知 runner label）退出 0；本地按 CI 步骤用 `RUNE_SOURCE=/tmp/rune-ref` 重跑 `build-workbench-web.sh` 输出 `app_bg.wasm` 19,242,794 字节 / SHA-256 `8dd8e68d…`（与已记录产物一致），`prepare-web-ui.mjs --mode shared-wasm` 暂存 30 个文件、digest `dacc039d…`，`prepare-web-ui.test.mjs` 通过。
- 未验证：GitHub 托管 runner 上实际运行 `workbench-web` 作业（本机按步骤实测与 actionlint/契约测试已通过）、WP-13 后正式默认切换；默认仍为 React，浏览器兼容性/OS 交互验收仍按 WP-14/15 未完成项保留。
