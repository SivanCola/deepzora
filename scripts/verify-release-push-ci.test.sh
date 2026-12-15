#!/usr/bin/env bash
set -euo pipefail

scratch="$(mktemp -d "${TMPDIR:-/tmp}/deepzora-push-ci-test.XXXXXX")"
trap 'rm -rf -- "$scratch"' EXIT
export PATH="$scratch:$PATH"
export RELEASE_CI_WAIT_SECONDS=0
export FIXTURE="$scratch"
sha=0123456789abcdef0123456789abcdef01234567

cat >"$scratch/gh" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
if [ "$1" = api ]; then
	case "$2" in
		*/actions/runs/1/jobs\?filter=latest\&per_page=100) cat "$FIXTURE/push.jobs" ;;
		*/actions/runs/2/jobs\?filter=latest\&per_page=100) cat "$FIXTURE/workflow_dispatch.jobs" ;;
		*) exit 2 ;;
	esac
	exit
fi
[[ "$*" = "run list "*"--workflow ci.yml --branch main --commit "* ]]
while [ "$#" -gt 0 ]; do
	if [ "$1" = --event ]; then
		echo "$2" >> "$FIXTURE/queries"
		cat "$FIXTURE/$2.runs"
		exit
	fi
	shift
done
exit 2
SH
chmod +x "$scratch/gh"

run_verify() {
	: >"$scratch/queries"
	if bash scripts/verify-release-push-ci.sh "$sha" >"$scratch/log" 2>&1; then
		actual=pass
	else
		actual=fail
	fi
	if [ "$1" != "$actual" ]; then
		cat "$scratch/log" >&2
		echo "expected $1 for $2" >&2
		exit 1
	fi
}
jq -n --arg sha "$sha" '[{headSha:$sha,headBranch:"main",databaseId:1,event:"push",status:"completed",conclusion:"success"}]' >"$scratch/green"
jq -n '{jobs: ([["root","test (ubuntu-latest)","test (macos-latest)","windows-root","lint","race",
	"desktop-frontend","desktop-tests","desktop-browser","desktop-go (ubuntu-latest)",
	"desktop-go (windows-latest)","desktop-go (macos-latest)"][] |
	{name:("checks / " + .),conclusion:"success"}] +
	[{name:"CI Gate",conclusion:"success",steps:[{name:"Confirm full application validation",conclusion:"success"}]}])}' >"$scratch/full"
cp "$scratch/green" "$scratch/push.runs"
cp "$scratch/full" "$scratch/push.jobs"
echo '[]' >"$scratch/workflow_dispatch.runs"
run_verify pass "full push"
[ "$(cat "$scratch/queries")" = push ]

jq '
	def proof($name; $step):
		{name:$name,conclusion:"success",steps:[{name:$step,conclusion:"success"}]};
	.jobs |= (map(select(.name != "CI Gate") | .name |= sub("^checks / "; "")) |
		map(if (.name | startswith("test (")) then proof(.name; "Build and test root module")
			elif .name == "lint" then proof(.name; "Lint root platform tags")
			elif .name == "root" then proof(.name; "Verify CI and release contracts")
			else . end) + [proof("desktop"; "Require complete desktop evidence"),
				proof("test (windows-latest)"; "Require successful detection and planned execution")])
' "$scratch/full" >"$scratch/legacy"
cp "$scratch/legacy" "$scratch/push.jobs"
run_verify pass "historical push with both aggregators and real test steps"
jq '(.jobs[] | select(.name == "test (macos-latest)") | .steps[0].conclusion) = "skipped"' \
	"$scratch/legacy" >"$scratch/push.jobs"
run_verify fail "historical green no-op jobs cannot qualify"

for edit in '.jobs |= map(select(.name != "CI Gate"))' '.jobs[-1].steps[0].conclusion="skipped"' \
	'.jobs[3].conclusion="failure"' '.jobs[10].conclusion="skipped"' '.jobs[2].conclusion="cancelled"' \
	'.jobs |= map(select(.name != "checks / desktop-browser"))'; do
	jq "$edit" "$scratch/full" >"$scratch/push.jobs"
	run_verify fail "$edit"
done
jq '.jobs |= [last] | .jobs[0].steps[0].conclusion="skipped"' "$scratch/full" >"$scratch/push.jobs"
run_verify fail "a light push cannot qualify an app release"
jq '.[0] |= (.event="workflow_dispatch" | .databaseId=2)' "$scratch/green" >"$scratch/dispatch"
cp "$scratch/full" "$scratch/workflow_dispatch.jobs"
for edit in '.[0].headSha="another"' '.[0].headBranch="other"' '.[0].conclusion="cancelled"'; do
	jq "$edit" "$scratch/dispatch" >"$scratch/workflow_dispatch.runs"
	run_verify fail "$edit"
done
cp "$scratch/dispatch" "$scratch/workflow_dispatch.runs"
run_verify pass "green push and exact manual full validation"
[ "$(paste -sd ',' "$scratch/queries")" = push,workflow_dispatch ]
for edit in '.[0].headSha="ancestor"' '.[0].event="pull_request"' '.[0].conclusion="failure"' \
	'.[0].status="queued"' '. + . | .[0].status="in_progress"' '[]'; do
	jq "$edit" "$scratch/green" >"$scratch/push.runs"
	run_verify fail "$edit"
done
echo 'Exact release CI evidence: PASS'
