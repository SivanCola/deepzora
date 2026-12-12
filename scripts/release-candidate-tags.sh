#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 4 ] || [[ ! "$1" =~ ^(check|activate)$ ]] || [[ ! "$2" =~ ^(publish|recover)$ ]] ||
	[[ ! "$3" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || [[ ! "$4" =~ ^[0-9a-f]{40}$ ]]; then
	echo "usage: release-candidate-tags.sh check|activate publish|recover VERSION FULL_SHA" >&2
	exit 2
fi

stage="$1"
operation="$2"
version="$3"
source_sha="$4"
remote="${RELEASE_REMOTE:-origin}"
# Old updaters require /releases/tag/vX.Y.Z/ even though every binary is
# hosted by desktop-vX.Y.Z. Give the source tag a link to the actual release.
tags=("v$version" "desktop-v$version")
refs=()
for tag in "${tags[@]}"; do refs+=("refs/tags/$tag" "refs/tags/$tag^{}"); done

observe() {
	local listing tag oid peeled
	present=0
	listing="$(git ls-remote --tags "$remote" "${refs[@]}")"
	for tag in "${tags[@]}"; do
		oid="$(awk -v ref="refs/tags/$tag" '$2 == ref { print $1 }' <<<"$listing")"
		peeled="$(awk -v ref="refs/tags/$tag^{}" '$2 == ref { print $1 }' <<<"$listing")"
		if [ -n "$oid" ]; then
			if [ "$tag" = "desktop-v$version" ] && [ -n "$peeled" ]; then
				echo "desktop release tag must point directly to a commit" >&2
				return 1
			fi
			present=$((present + 1))
			test "${peeled:-$oid}" = "$source_sha" || {
				echo "release tag content conflict: $tag" >&2
				return 1
			}
		fi
	done
	if [ "$present" -ne 0 ] && [ "$present" -ne "${#tags[@]}" ]; then
		echo "partial release tag identity; refusing to create or move tags" >&2
		return 1
	fi
}

observe
if [ "$operation" = publish ] && [ "$present" -ne 0 ]; then
	echo "release tags already exist; use recover for this candidate" >&2
	exit 1
fi
if [ "$stage" = activate ] && [ "$present" -eq 0 ]; then
	git cat-file -e "$source_sha^{commit}"
	source_time="$(git show -s --format=%ct "$source_sha")"
	notes_tag="$(git mktag <<EOF
object $source_sha
type commit
tag v$version
tagger Deepzora release workflow <github-actions[bot]@users.noreply.github.com> $source_time +0000

Deepzora Desktop v$version

Release notes and downloads / 发布说明与下载
https://github.com/SivanCola/deepzora/releases/tag/desktop-v$version
EOF
)"
	git push --atomic "$remote" \
		"$notes_tag:refs/tags/v$version" \
		"$source_sha:refs/tags/desktop-v$version"
	observe
	test "$present" -eq "${#tags[@]}"
fi
echo "release tag identity verified: stage=$stage operation=$operation present=$present sha=$source_sha"
