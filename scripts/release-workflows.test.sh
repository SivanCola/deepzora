#!/usr/bin/env bash
# Executable contracts for the supported release formats and protected caller.
set -euo pipefail
root="$(git rev-parse --show-toplevel)"
cd "$root"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
tag=desktop-v1.0.0
GITHUB_OUTPUT="$scratch/desktop.output" IN_TAG="$tag" IN_CHANNEL=stable bash scripts/resolve-desktop-release.sh
grep -Fxq "tag=$tag" "$scratch/desktop.output"
grep -Fxq 'prerelease=false' "$scratch/desktop.output"
for bad in "$tag-preview.1" "$tag-rc.1" v1.0.0 npm-v1.0.0 invalid; do
  if IN_TAG="$bad" bash scripts/resolve-desktop-release.sh >/dev/null 2>&1; then
    echo "unsupported release accepted: $bad" >&2; exit 1
  fi
done
ACTUAL_CALLER_WORKFLOW_REF='SivanCola/deepzora/.github/workflows/release-promote.yml@refs/heads/main' \
EXPECTED_CALLER_WORKFLOW_REF='SivanCola/deepzora/.github/workflows/release-promote.yml@refs/heads/main' \
CALLER_EVENT_NAME=workflow_dispatch CALLER_REF=refs/heads/main CALLER_REF_PROTECTED=true \
CALLER_WORKFLOW_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa CALLER_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa \
APPROVED_DESKTOP_TAG=desktop-v1.0.0 APPROVED_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa \
bash scripts/verify-release-authorization.sh
go run ./cmd/release-signing-contract validate
bash scripts/release-candidate-tags.test.sh
bash scripts/release-stable.test.sh
bash scripts/release-approve.test.sh
# Signed Windows bundles carry only versioned public names, so the acceptance
# steps must select the published Setup suffix, never the internal build name.
if grep -Fq "'*installer.exe'" .github/workflows/release-desktop.yml; then
  echo "Windows acceptance selects the internal installer build name" >&2; exit 1
fi
for arch in x64 arm64; do
  grep -Fq "\"suffix\": \"Windows-$arch-Setup.exe\"" internal/releaseassets/desktop.json
done
[ "$(grep -Fc -e "-Filter '*-Setup.exe' -File" .github/workflows/release-desktop.yml)" = 3 ]
grep -Fq 'test-windows-legacy-update.ps1 -InstallerPath $installer[0].FullName' .github/workflows/release-desktop.yml
grep -Fq '$receipt.legacyUpgrade = $upgrade' .github/workflows/release-desktop.yml
grep -Fq 'needs: [preflight, mirror]' .github/workflows/release-promote.yml
# Historical releases require portable startup; installer-only releases verify
# the exact compatibility notice. Both bind the final archive in their receipt.
[ "$(grep -Fc -e "-Filter '*-Portable.zip' -File" .github/workflows/release-desktop.yml)" = 2 ]
grep -Fq -- '-PortableZip $portable[0].FullName' .github/workflows/release-desktop.yml
grep -Fq '$receipt.portableStatus' .github/workflows/release-desktop.yml
grep -Fq '$receipt.compatibilitySha256 = $archiveHash' .github/workflows/release-desktop.yml
grep -Fq 'windows-distribution.mjs verify' .github/workflows/release-desktop.yml
# Parallel provenance checks must share one prefetched trusted root; separate
# TUF initializations race on hosted runners and fail random payload files.
for workflow in release-promote release-candidate-verify; do
  file=".github/workflows/$workflow.yml"
  grep -Fq 'gh attestation trusted-root > "$RUNNER_TEMP/trusted_root.jsonl"' "$file"
  grep -A5 -F 'xargs -0 -P 8' "$file" | grep -Fq -e '--custom-trusted-root "$RUNNER_TEMP/trusted_root.jsonl"'
done
echo 'current release workflow contracts: PASS'
