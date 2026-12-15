#!/usr/bin/env node
// One-time main ruleset migration. Read only unless explicitly passed --apply PR_NUMBER.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

const repository = "SivanCola/deepzora";
const gate = { context: "CI Gate", integration_id: 15368 };
const previous = ["lint", "root", "desktop", "race", "test (ubuntu-latest)", "test (macos-latest)", "test (windows-latest)"];

function rulesForGate(current) {
  assert.equal(current.target, "branch");
  assert.equal(current.enforcement, "active");
  assert.deepEqual(current.conditions, { ref_name: { include: ["refs/heads/main"], exclude: [] } });
  const rules = structuredClone(current.rules);
  const statuses = rules.filter(rule => rule.type === "required_status_checks");
  assert.equal(statuses.length, 1);
  const parameters = statuses[0].parameters;
  const existing = parameters.required_status_checks;
  if (existing.length === 1 && existing[0].context === gate.context) {
    assert.deepEqual(existing, [gate]);
    return null;
  }
  assert.deepEqual(existing.map(check => check.context).sort(), [...previous].sort(),
    "Required checks changed. Refusing to remove any other checks.");
  assert.ok(existing.every(check => check.integration_id === gate.integration_id));
  parameters.required_status_checks = [gate];
  return rules;
}

function confirmMigrationPR(api, number) {
  const pr = api(`pulls/${number}`);
  assert.equal(pr.state, "open");
  assert.equal(pr.base.ref, "main");
  assert.equal(pr.head.repo.full_name, repository);
  const sha = pr.head.sha;
  const runs = api(`actions/workflows/ci.yml/runs?event=pull_request&head_sha=${sha}`);
  // GitHub can return an empty pull_requests array. Bind the run to the
  // repository, branch, SHA and check suite even when that list is absent.
  const run = runs.workflow_runs.find(item => item.head_sha === sha &&
    item.head_branch === pr.head.ref && item.head_repository?.full_name === repository);
  assert.equal(run?.event, "pull_request", "No CI run for this PR revision");
  if (run.pull_requests?.length) assert.ok(run.pull_requests.some(pull => pull.number === number));
  assert.equal(run.status, "completed");
  assert.equal(run.conclusion, "success", "Wait for successful CI before migrating");
  const checks = api(`commits/${sha}/check-runs?check_name=CI%20Gate&app_id=${gate.integration_id}&filter=latest`);
  assert.ok(checks.check_runs.some(check => check.name === gate.context && check.app.id === gate.integration_id &&
    check.check_suite.id === run.check_suite_id && check.conclusion === "success"), "Missing GitHub Actions CI Gate");
  const { jobs } = api(`actions/runs/${run.id}/jobs?filter=latest&per_page=100`);
  assert.ok(jobs.some(job => job.name === gate.context && job.conclusion === "success" && job.steps.some(step =>
    step.name === "Confirm full application validation" && step.conclusion === "success")), "Migration requires a full CI run");
  const latest = api(`pulls/${number}`);
  assert.ok(latest.state === "open" && latest.head.sha === sha && latest.base.ref === "main", "PR changed during verification");
}

export function migrateChecks(api, number) {
  const active = api("rules/branches/main").filter(rule => rule.type === "required_status_checks");
  assert.equal(active.length, 1, "Expected one effective status check rule on main");
  assert.equal(active[0].ruleset_source, repository);
  const endpoint = `rulesets/${active[0].ruleset_id}`;
  const current = api(endpoint);
  const rules = rulesForGate(current);
  if (!rules) return "CI Gate is already the single required check";
  if (!number) return `Dry run: ${current.name} would require CI Gate instead of ${previous.length} checks. No changes made.`;
  confirmMigrationPR(api, number);
  assert.deepEqual(api(endpoint), current, "Ruleset changed during verification");
  // A single update preserves every other rule, option, actor and ref filter.
  api(endpoint, { rules });
  const updated = api(endpoint);
  assert.deepEqual(updated.rules, rules);
  for (const field of ["name", "target", "enforcement", "conditions", "bypass_actors"]) {
    assert.deepEqual(updated[field], current[field], field);
  }
  const effective = api("rules/branches/main").filter(rule => rule.type === "required_status_checks");
  assert.deepEqual(effective.map(rule => rule.parameters.required_status_checks), [[gate]]);
  return "Verified CI Gate as the only required check on main";
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const args = process.argv.slice(2);
  assert.ok(!args.length || (args.length === 2 && args[0] === "--apply" && /^[1-9]\d*$/.test(args[1])),
    "usage: node scripts/ci-required-checks.mjs [--apply PR_NUMBER]");
  const api = (endpoint, body) => JSON.parse(execFileSync("gh", [
    "api", `repos/${repository}/${endpoint}`, ...(body ? ["--method", "PUT", "--input", "-"] : []),
  ], { encoding: "utf8", input: body ? JSON.stringify(body) : undefined }));
  console.log(migrateChecks(api, Number(args[1])));
}
