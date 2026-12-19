#!/usr/bin/env node
import assert from "node:assert/strict";
import { appendFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import path from "node:path";

export function desktopPlan(flags) {
  return { schemaVersion: 1, build: flags.desktop, tests: flags.desktop, browser: flags.desktop, native: flags.native };
}

export function validateDesktopPlan(plan) {
  assert.deepEqual(Object.keys(plan).sort(), ["schemaVersion", "build", "tests", "browser", "native"].sort(), "invalid desktop plan fields");
  assert.equal(plan.schemaVersion, 1, "unsupported desktop plan");
  for (const field of ["build", "tests", "browser", "native"]) assert.equal(typeof plan[field], "boolean", `invalid ${field}`);
  assert.equal(plan.build, plan.tests, "tests must cover the built frontend");
  assert.equal(plan.build, plan.browser, "browser validation must cover the built frontend");
  assert.ok(!plan.native || plan.build, "native inputs require frontend validation");
  return plan;
}

export function verifyDesktopResults(plan, needs) {
  validateDesktopPlan(plan);
  const owners = { "desktop-frontend": "build", "workbench-web": "build", "desktop-tests": "tests", "desktop-browser": "browser", "desktop-go": "native" };
  for (const [job, flag] of Object.entries(owners)) {
    assert.equal(needs[job]?.result, plan[flag] ? "success" : "skipped", `${job}: missing, failed, cancelled or unexpectedly skipped check`);
  }
}

export function validationPlan(flags, { website, notes, languages, benchmarks }) {
  const contracts = flags.code || flags.sdk || flags.release_control;
  const lint = flags.code || flags.sdk || flags.native;
  return {
    schemaVersion: 1, code: flags.code, contracts, lint, desktop: desktopPlan(flags),
    checks: contracts || lint || flags.desktop, website, notes, languages, benchmarks,
  };
}

export function verifyResults(plan, needs) {
  assert.equal(needs.changes?.result, "success", "path detection and document checks must succeed");
  assert.equal(plan.schemaVersion, 1, "unsupported validation plan");
  validateDesktopPlan(plan.desktop);
  for (const field of ["code", "contracts", "lint", "checks", "website", "notes", "benchmarks"]) {
    assert.equal(typeof plan[field], "boolean", `invalid ${field}`);
  }
  assert.ok(!plan.code || (plan.contracts && plan.lint), "root tests require lint and contracts");
  assert.ok(!plan.benchmarks || plan.desktop.native, "benchmark smoke requires desktop Go checks");
  assert.ok(!plan.desktop.native || plan.lint, "native checks require lint");
  assert.equal(plan.checks, plan.contracts || plan.lint || plan.desktop.build, "inconsistent check selection");
  assert.ok(Array.isArray(plan.languages) && plan.languages.every(language =>
    ["go", "javascript-typescript", "actions"].includes(language)), "invalid CodeQL languages");
  const expect = (jobs, name, selected) => assert.equal(jobs[name]?.result, selected ? "success" : "skipped",
    `${name}: expected ${selected ? "success" : "skipped"}, received ${jobs[name]?.result ?? "no result"}`);
  expect(needs, "website", plan.website);
  expect(needs, "codeql", plan.languages.length > 0);
  expect(needs, "checks", plan.checks);
  if (!plan.checks) return false;

  // Check the reusable workflow's actual job results, not just its conclusion.
  // A dependency that was skipped unexpectedly must not authorize a merge.
  const jobs = JSON.parse(needs.checks.outputs.results);
  for (const name of ["test", "windows-root", "race"]) expect(jobs, name, plan.code);
  expect(jobs, "root", plan.contracts);
  expect(jobs, "lint", plan.lint);
  verifyDesktopResults(plan.desktop, jobs);
  return plan.code && plan.desktop.native;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  try {
    const needs = JSON.parse(process.env.CI_NEEDS);
    const full = verifyResults(JSON.parse(needs.changes.outputs.plan), needs);
    console.log("All planned CI checks passed");
    if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `full=${full}\n`);
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
  }
}
