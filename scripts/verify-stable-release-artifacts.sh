#!/usr/bin/env bash
# Verify the two immutable refs, every Desktop asset and the public updater.
set -euo pipefail
repository="${RELEASE_REPOSITORY:?RELEASE_REPOSITORY is required}"
version="${RELEASE_VERSION:?RELEASE_VERSION is required}"
desktop_tag="${DESKTOP_TAG:?DESKTOP_TAG is required}"
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
operation="${RELEASE_OPERATION:-publish}"
if [ "$repository" != SivanCola/deepzora ] || [[ ! "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] ||
	[ "$desktop_tag" != "desktop-v$version" ] || [[ ! "$operation" =~ ^(publish|recover)$ ]]; then
	echo "::error::invalid Desktop publication identity" >&2
	exit 1
fi

refs="$(git ls-remote --tags "https://github.com/$repository.git" "refs/tags/$desktop_tag" "refs/tags/v$version" "refs/tags/v$version^{}")"
desktop_sha="$(awk -v ref="refs/tags/$desktop_tag" '$2 == ref { print $1 }' <<<"$refs")"
if [ -n "${RELEASE_EXPECTED_SHA:-}" ] && [ "$desktop_sha" != "$RELEASE_EXPECTED_SHA" ]; then
	echo "::error::public release identity differs from the verified source SHA" >&2
	exit 1
fi
# Compatibility tags may be annotated. Compare their target commit.
notes_sha="$(awk -v ref="refs/tags/v$version" '$2 == ref { direct=$1 } $2 == ref "^{}" { peeled=$1 }
	END { if (direct) print (peeled ? peeled : direct) }' <<<"$refs")"
if [[ ! "$desktop_sha" =~ ^[0-9a-f]{40}$ ]] || [ "$notes_sha" != "$desktop_sha" ]; then
	echo "::error::Desktop and release notes refs must identify the same source commit" >&2
	exit 1
fi

tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/deepzora-release-postflight.XXXXXX")"
trap 'rm -rf -- "$tmp_dir"' EXIT
gh api "repos/$repository/releases/tags/$desktop_tag" >"$tmp_dir/release.json"
gh release download "$desktop_tag" --repo "$repository" --pattern latest.json --output "$tmp_dir/latest.json"
validate_manifest() {
	local file="$1" release_version="$2"
	bash "$script_dir/validate-desktop-release-manifest.sh" stable "$release_version" \
		"https://github.com/$repository/releases/download/desktop-$release_version/" "$file" "$release_version"
}
validate_manifest "$tmp_dir/latest.json" "v$version"
bash "$script_dir/fetch-stable-release-manifest.sh" "$version" "$tmp_dir/public.json"
public_version="$(jq -er '.version' "$tmp_dir/public.json")"
validate_manifest "$tmp_dir/public.json" "$public_version"
node "$script_dir/release-publication-ledger.mjs" "$version" "$desktop_sha" "$operation" \
	"$tmp_dir/release.json" "$tmp_dir/latest.json" "$tmp_dir/public.json" "${RELEASE_LEDGER_OUTPUT:-$tmp_dir/ledger.json}"
echo "Desktop postflight OK: release=$desktop_tag public=$public_version"
