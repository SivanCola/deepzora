#!/usr/bin/env bash
# Verify release refs, signed Desktop downloads, the public updater and CLI distribution.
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

refs="$(git ls-remote --tags "https://github.com/$repository.git" "refs/tags/$desktop_tag" "refs/tags/npm-v$version" "refs/tags/v$version" "refs/tags/v$version^{}")"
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

has_cli=true
if [[ "$version" = 0.0.11 || "$version" = 0.0.12 ]]; then
	has_cli=false
else
	npm_sha="$(awk -v ref="refs/tags/npm-v$version" '$2 == ref {print $1}' <<<"$refs")"
	if [ "$npm_sha" != "$desktop_sha" ] || [ "${CLI_TAG:-v$version}" != "v$version" ]; then
		echo "::error::CLI, Desktop and npm tags must identify one source commit" >&2
		exit 1
	fi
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
output="${RELEASE_LEDGER_OUTPUT:-$tmp_dir/ledger.json}"
node "$script_dir/release-publication-ledger.mjs" desktop "$version" "$desktop_sha" "$operation" \
	"$tmp_dir/release.json" "$tmp_dir/latest.json" "$tmp_dir/public.json" "$tmp_dir/desktop-ledger.json"
if [ "$has_cli" = false ]; then
	cp "$tmp_dir/desktop-ledger.json" "$output"
	echo "Desktop postflight OK: release=$desktop_tag public=$public_version"
	exit 0
fi

cli_tag="v$version"
attempts="${VERIFY_ATTEMPTS:-6}"
delay="${VERIFY_DELAY_SECONDS:-10}"
gh release view "$cli_tag" --repo "$repository" --json isDraft,isPrerelease,assets >"$tmp_dir/cli.json"
jq -e '
  .isDraft == false and .isPrerelease == false and
  ([.assets[].name] as $names |
    ["SHA256SUMS", "deepzora-darwin-amd64.tar.gz", "deepzora-darwin-arm64.tar.gz",
     "deepzora-linux-amd64.tar.gz", "deepzora-linux-arm64.tar.gz",
     "deepzora-windows-amd64.zip", "deepzora-windows-arm64.zip"] |
    all(. as $required | $names | index($required)))
' "$tmp_dir/cli.json" >/dev/null

npm_names=(
	"@sivancola/deepzora"
	"@sivancola/deepzora-cli-darwin-arm64"
	"@sivancola/deepzora-cli-darwin-x64"
	"@sivancola/deepzora-cli-linux-arm64"
	"@sivancola/deepzora-cli-linux-x64"
	"@sivancola/deepzora-cli-win32-arm64"
	"@sivancola/deepzora-cli-win32-x64"
)
for attempt in $(seq 1 "$attempts"); do
	rm -rf "$tmp_dir/npm"
	mkdir -p "$tmp_dir/npm"
	visible=true
	for index in "${!npm_names[@]}"; do
		package="${npm_names[$index]}"
		raw="$tmp_dir/npm/$index.raw.json"
		if ! npm view "$package@$version" name version deepzoraCandidateSha gitHead dist.integrity "dist-tags.latest" --json >"$raw" 2>/dev/null; then
			visible=false
			continue
		fi
		jq --arg name "$package" --arg tag "latest" '
			(."dist-tags.\($tag)" // ."dist-tags"[$tag]) as $tagged |
			{
				name: (.name // $name),
				version,
				deepzoraCandidateSha,
				gitHead,
				integrity: (."dist.integrity" // .dist.integrity)
			} + {latest: $tagged}
		' "$raw" >"$tmp_dir/npm/$index.json"
		jq -e --arg name "$package" --arg version "$version" --arg sha "$desktop_sha" '
			.name == $name and .version == $version and
			((.deepzoraCandidateSha == null or .deepzoraCandidateSha == $sha) and
			 (.gitHead == null or .gitHead == $sha) and
			 (.deepzoraCandidateSha == $sha)) and
			(.integrity | type == "string" and length > 0) and
			((.latest) | type == "string" and length > 0)
		' "$tmp_dir/npm/$index.json" >/dev/null || {
			echo "::error::npm package identity differs from the release candidate: $package@$version" >&2
			exit 1
		}
	done
	if [ "$visible" = "true" ]; then
		jq -s '.' "$tmp_dir"/npm/[0-9].json >"$tmp_dir/npm.json"
		if node "$script_dir/release-publication-ledger.mjs" core "$version" "$desktop_sha" "$operation" \
			"$tmp_dir/cli.json" "$tmp_dir/desktop-ledger.json" "$tmp_dir/npm.json" "$tmp_dir/core-ledger.json"; then
			break
		fi
	fi
	echo "npm publication has not converged (attempt $attempt/$attempts)"
	if [ "$attempt" -lt "$attempts" ]; then sleep "$delay"; fi
done
if [ ! -s "$tmp_dir/core-ledger.json" ]; then
	echo "::error::npm package set or public pointers did not converge for $version" >&2
	exit 1
fi
if jq -e '.surfaces.stableManifest' "$tmp_dir/desktop-ledger.json" >/dev/null; then
	cask="$tmp_dir/deepzora.rb"
	gh api -H 'Accept: application/vnd.github.raw' \
		repos/SivanCola/homebrew-deepzora/contents/Casks/deepzora.rb >"$cask"
	gh release download "$cli_tag" --repo "$repository" --pattern SHA256SUMS --output "$tmp_dir/CLI-SHA256SUMS"
	node "$script_dir/publish-homebrew-cask.mjs" verify "$cask" "$version" "$tmp_dir/CLI-SHA256SUMS"
	jq '.surfaces.homebrew = {state:"public-entry-updated",version:.version}' "$tmp_dir/core-ledger.json" >"$output"
else
	cp "$tmp_dir/core-ledger.json" "$output"
fi
echo "stable release postflight OK: cli=$cli_tag desktop=$desktop_tag npm-packages=${#npm_names[@]}"
