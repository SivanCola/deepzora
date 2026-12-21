#!/usr/bin/env bash
# Offline contracts only. Live public reachability is a separate runner check.
set -euo pipefail
root="${1:-$(git rev-parse --show-toplevel)}"
cd "$root"
node --test scripts/release-candidate.test.mjs scripts/resolve-release-candidate.test.mjs \
	scripts/verify-release-artifact-archive.test.mjs scripts/release-publication-ledger.test.mjs \
	scripts/reconcile-release-publication.test.mjs
node --test scripts/release-baseline.test.mjs scripts/release-manifest.test.mjs \
	scripts/publish-github-update-pointer.test.mjs scripts/github-release-bootstrap.test.mjs \
	scripts/build-release-cli-candidate.test.mjs scripts/prepare-web-ui.test.mjs scripts/publish-homebrew-cask.test.mjs \
	scripts/finalize-npm-official-release.test.mjs scripts/release-cli-publication.test.mjs npm/*.test.mjs
bash scripts/release-candidate-tags.test.sh
bash scripts/release-stable.test.sh
bash scripts/release-approve.test.sh
echo 'release executable contracts: PASS'
