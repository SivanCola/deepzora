#!/usr/bin/env bash
# Release candidates must prove that this exact main SHA passed all product jobs.
set -euo pipefail

if [ "$#" -ne 1 ] || [[ ! "$1" =~ ^[0-9a-f]{40}$ ]]; then
	echo "usage: verify-release-push-ci.sh FULL_COMMIT_SHA" >&2
	exit 2
fi

candidate="$1"
repository="${RELEASE_REPOSITORY:-SivanCola/deepzora}"
wait_seconds="${RELEASE_CI_WAIT_SECONDS:-1800}"
poll_seconds="${RELEASE_CI_POLL_SECONDS:-10}"

if [[ ! "$wait_seconds" =~ ^[0-9]+$ ]] || [[ ! "$poll_seconds" =~ ^[1-9][0-9]*$ ]]; then
	echo "RELEASE_CI_WAIT_SECONDS must be non-negative and RELEASE_CI_POLL_SECONDS must be positive" >&2
	exit 2
fi
for command in gh jq; do
	command -v "$command" >/dev/null || {
		echo "required command is unavailable: $command" >&2
		exit 2
	}
done

# Check the latest attempt, including each OS leg. Before CI Gate, several
# required jobs succeeded with every step skipped. Require execution evidence
# for those jobs as well as both legacy aggregators on historical runs.
full_evidence() {
	jq -e '
		def ran($name; $step):
			any(.jobs[]; .name == $name and .conclusion == "success" and
				any(.steps[]?; .name == $step and .conclusion == "success"));
		[.jobs[] | select(.conclusion == "success") | .name | sub("^checks / "; "")] as $passed |
		["test (ubuntu-latest)", "test (macos-latest)", "windows-root", "root", "lint", "race",
		 "desktop-frontend", "desktop-tests", "desktop-browser",
		 "desktop-go (ubuntu-latest)", "desktop-go (macos-latest)", "desktop-go (windows-latest)"] as $required |
		(($required - $passed) | length == 0) and
		if any(.jobs[]; .name == "CI Gate" or (.name | startswith("checks / "))) then
			ran("CI Gate"; "Confirm full application validation")
		else
			ran("desktop"; "Require complete desktop evidence") and
			ran("test (windows-latest)"; "Require successful detection and planned execution") and
			ran("test (ubuntu-latest)"; "Build and test root module") and
			ran("test (macos-latest)"; "Build and test root module") and
			ran("root"; "Verify CI and release contracts") and
			ran("lint"; "Lint root platform tags")
		end
	' >/dev/null
}

deadline=$((SECONDS + wait_seconds))
event=push
while :; do
	runs="$(gh run list --repo "$repository" --workflow ci.yml --branch main --commit "$candidate" \
		--event "$event" --limit 20 --json databaseId,headSha,headBranch,event,status,conclusion)"
	run="$(jq -c --arg sha "$candidate" --arg event "$event" \
		'[.[] | select(.headSha == $sha and .headBranch == "main" and .event == $event)][0]' <<<"$runs")"
	status="$(jq -r '.status // "missing"' <<<"$run")"
	if [ "$status" = completed ]; then
		conclusion="$(jq -r '.conclusion' <<<"$run")"
		if [ "$conclusion" != success ]; then
			echo "$event CI for $candidate concluded $conclusion" >&2
			exit 1
		fi
		id="$(jq -er '.databaseId | numbers' <<<"$run")"
		jobs="$(gh api "repos/$repository/actions/runs/$id/jobs?filter=latest&per_page=100")"
		if full_evidence <<<"$jobs"; then
			echo "Full three-platform main CI verified for $candidate ($event run $id)"
			exit 0
		fi
		if [ "$event" = push ]; then
			# A manual full CI run can supplement a green, scoped push.
			event=workflow_dispatch
			continue
		fi
		echo "CI run $id lacks full three-platform evidence for $candidate" >&2
		exit 1
	fi
	if [ "$event" = workflow_dispatch ] && [ "$status" = missing ]; then
		echo "Missing full CI evidence for $candidate. Run gh workflow run ci.yml --ref main on this SHA before preparing a release." >&2
		exit 1
	fi
	if [ "$SECONDS" -ge "$deadline" ]; then
		echo "Timed out waiting for $event CI on $candidate (last status: $status)" >&2
		exit 1
	fi
	sleep "$poll_seconds"
done
