import assert from "node:assert/strict";
import test from "node:test";
import { migrateChecks } from "./ci-required-checks.mjs";

function fixture() {
  const repository = "SivanCola/deepzora";
  const sha = "a".repeat(40);
  const checks = ["lint", "root", "desktop", "race", "test (ubuntu-latest)", "test (macos-latest)", "test (windows-latest)"]
    .map(context => ({ context, integration_id: 15368 }));
  const parameters = { strict_required_status_checks_policy: false, do_not_enforce_on_create: false, required_status_checks: checks };
  const state = {
    writes: 0,
    ruleset: { name: "main", target: "branch", enforcement: "active", bypass_actors: [],
      conditions: { ref_name: { include: ["refs/heads/main"], exclude: [] } },
      rules: [{ type: "deletion" }, { type: "non_fast_forward" },
        { type: "pull_request", parameters: { required_review_thread_resolution: true } },
        { type: "required_status_checks", parameters }] },
    pr: { state: "open", head: { sha, ref: "codex/ci", repo: { full_name: repository } }, base: { ref: "main" } },
    run: { id: 25, head_sha: sha, head_branch: "codex/ci", head_repository: { full_name: repository }, event: "pull_request",
      pull_requests: [], status: "completed", conclusion: "success", check_suite_id: 1234 },
    gate: { name: "CI Gate", app: { id: 15368 }, check_suite: { id: 1234 }, conclusion: "success" },
    proof: { name: "Confirm full application validation", conclusion: "success" },
  };
  state.api = (endpoint, payload) => {
    if (payload) {
      state.writes++;
      assert.equal(endpoint, "rulesets/7");
      assert.deepEqual(Object.keys(payload), ["rules"]);
      state.ruleset.rules = structuredClone(payload.rules);
    }
    if (endpoint === "rules/branches/main") return [{ ruleset_id: 7, ruleset_source: repository, ...state.ruleset.rules[3] }];
    if (endpoint === "rulesets/7") return structuredClone(state.ruleset);
    if (endpoint === "pulls/12") return structuredClone(state.pr);
    if (endpoint.startsWith("actions/workflows/ci.yml/runs?")) return { workflow_runs: [state.run] };
    if (endpoint.startsWith(`commits/${sha}/check-runs?`)) return { check_runs: [state.gate] };
    if (endpoint.startsWith("actions/runs/25/jobs?")) return { jobs: [{ ...state.gate, steps: [state.proof] }] };
    assert.fail(endpoint);
  };
  return state;
}

test("read-only by default, single update constrained to the required checks and idempotent", () => {
  const state = fixture();
  const expected = structuredClone(state.ruleset);
  assert.match(migrateChecks(state.api), /Dry run/);
  assert.equal(state.writes, 0);
  assert.match(migrateChecks(state.api, 12), /Verified/);
  expected.rules[3].parameters.required_status_checks = [{ context: "CI Gate", integration_id: 15368 }];
  assert.deepEqual(state.ruleset, expected);
  assert.match(migrateChecks(state.api, 12), /already/);
  assert.equal(state.writes, 1);
});

test("a light, stale, untrusted or failed run cannot replace live protection", () => {
  for (const edit of [
    state => { state.pr.head.repo.full_name = "fork/repo"; },
    state => { state.pr.base.ref = "other"; },
    state => { state.run.head_sha = "b".repeat(40); },
    state => { state.run.pull_requests = [{ number: 13 }]; },
    state => { state.run.head_branch = "other"; },
    state => { state.run.status = "queued"; },
    state => { state.run.event = "workflow_dispatch"; },
    state => { state.run.conclusion = "failure"; },
    state => { state.gate.app.id = 123; },
    state => { state.gate.check_suite.id++; },
    state => { state.gate.conclusion = "skipped"; },
    state => { state.proof.conclusion = "skipped"; },
    state => { state.ruleset.conditions.ref_name.include.push("refs/heads/another"); },
    state => { state.ruleset.rules[3].parameters.required_status_checks.push({ context: "extra" }); },
  ]) {
    const state = fixture();
    edit(state);
    assert.throws(() => migrateChecks(state.api, 12));
    assert.equal(state.writes, 0);
  }
});
