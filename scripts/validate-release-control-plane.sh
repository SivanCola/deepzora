#!/usr/bin/env bash
set -euo pipefail

root="${1:-$(git rev-parse --show-toplevel)}"
required=(
	.github/workflows/release.yml
	.github/workflows/release-npm.yml
	npm/publish-candidate.mjs
	npm/release.sh
	npm/trusted-publishing.mjs
	npm/trusted-publishing.test.mjs
	npm/publish.mjs
	npm/build.mjs
	npm/publish.test.mjs
	scripts/decide-cli-release-publication.sh
	scripts/resolve-cli-release.sh
	scripts/resolve-npm-release.sh
	npm/deepzora/package.json
	npm/deepzora/bin/deepzora.js
	scripts/build-release-cli-candidate.mjs
	scripts/build-web-ui.mjs
	scripts/prepare-web-ui.mjs
	scripts/finalize-npm-official-release.mjs
	scripts/publish-homebrew-cask.mjs
	.github/actions/setup-certum/action.yml
	.github/workflows/release-candidate.yml
	.github/workflows/release-candidate-verify.yml
	.github/workflows/release-promote.yml
	.github/workflows/release-mirror.yml
	.github/workflows/release-desktop.yml
	.github/workflows/verify-windows-auto-update.yml
	.github/release-signing.yml
	scripts/publish-github-update-pointer.mjs
	scripts/publish-desktop-github-release.sh
	scripts/verify-stable-release-artifacts.sh
	scripts/release-event.mjs
	scripts/desktop-release-files.mjs
	scripts/release-entrypoint.mjs
	scripts/fixtures/desktop-release.mjs
	scripts/release-baseline.test.mjs
	scripts/release-manifest.test.mjs
	scripts/desktop-release-artifacts.mjs
	scripts/desktop-downloads.mjs
	scripts/windows-distribution.mjs
	internal/releaseassets/desktop.json
	scripts/finalize-windows-signed-candidate.sh
	scripts/install-nsis.ps1
	scripts/package-windows-desktop.sh
	scripts/release-candidate.mjs
	scripts/release-r2-mirror.mjs
	scripts/release-website-deploy.mjs
	website/release.mjs
	scripts/release-windows-policy.mjs
	scripts/release-candidate-tags.sh
	scripts/test-release-control-contracts.sh
	scripts/reconcile-release-publication.sh
	scripts/release-publication-ledger.mjs
	scripts/check-release-public-access.sh
	scripts/github-release-bootstrap.mjs
	scripts/fetch-stable-release-manifest.sh
	scripts/release-manifest-fetch/main.go
	scripts/resolve-release-candidate.mjs
	scripts/sign-certum.ps1
	scripts/test-windows-installer-startup.ps1
	scripts/test-windows-legacy-update.ps1
	scripts/legacy-windows-update.gotest
	scripts/test-windows-startup-recovery.ps1
	scripts/test-windows-upgrade-startup.ps1
	scripts/verify-windows-authenticode.ps1
	scripts/verify-release-authorization.sh
	scripts/verify-release-artifact-archive.mjs
	scripts/windows-acceptance-environment.ps1
	scripts/windows-upgrade-ui-evidence.ps1
)

for file in "${required[@]}"; do
	if [ ! -s "$root/$file" ]; then
		echo "missing release control file: $file" >&2
		exit 1
	fi
done

for file in \
	scripts/finalize-windows-signed-candidate.sh \
	scripts/package-windows-desktop.sh; do
	if [ ! -x "$root/$file" ]; then
		echo "release control helper is not executable: $file" >&2
		exit 1
	fi
done

node --check "$root/scripts/release-candidate.mjs"
node --check "$root/scripts/build-release-cli-candidate.mjs"
node --check "$root/scripts/prepare-web-ui.mjs"
node --check "$root/npm/publish-candidate.mjs"
node --check "$root/npm/trusted-publishing.mjs"
bash -n "$root/npm/release.sh"
node --check "$root/scripts/finalize-npm-official-release.mjs"
node --check "$root/scripts/publish-homebrew-cask.mjs"
node --check "$root/scripts/release-r2-mirror.mjs"
node --check "$root/scripts/release-website-deploy.mjs"
node --check "$root/website/release.mjs"
node --check "$root/scripts/desktop-downloads.mjs"
node --check "$root/scripts/desktop-release-files.mjs"
node --check "$root/scripts/verify-release-artifact-archive.mjs"
node --check "$root/scripts/resolve-release-candidate.mjs"
node --check "$root/scripts/publish-github-update-pointer.mjs"
node --check "$root/scripts/release-event.mjs"
bash -n "$root/scripts/publish-desktop-github-release.sh"
bash -n "$root/scripts/verify-stable-release-artifacts.sh"
bash -n "$root/scripts/finalize-windows-signed-candidate.sh"
bash -n "$root/scripts/release-candidate-tags.sh"
bash -n "$root/scripts/package-windows-desktop.sh"

bash "$root/scripts/test-release-control-contracts.sh" "$root"
echo "release control preflight: PASS"
