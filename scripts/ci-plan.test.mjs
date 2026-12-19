import assert from "node:assert/strict";
import test from "node:test";
import { desktopPlan, validateDesktopPlan, verifyDesktopResults, verifyResults } from "./ci-plan.mjs";
import { classifyEvent } from "./ci-paths.mjs";

test("desktop gate requires each planned desktop job", () => {
  for (const [desktop, native] of [[false, false], [true, false], [true, true]]) {
    const plan = desktopPlan({ desktop, native });
    const needs = {};
    for (const name of ["desktop-frontend", "workbench-web", "desktop-tests", "desktop-browser"]) needs[name] = { result: desktop ? "success" : "skipped" };
    needs["desktop-go"] = { result: native ? "success" : "skipped" };
    assert.doesNotThrow(() => verifyDesktopResults(plan, needs));
    for (const name of Object.keys(needs)) {
      for (const status of ["failure", "cancelled", "", "skipped", "success"]) {
        if (status === needs[name].result) continue;
        assert.throws(() => verifyDesktopResults(plan, { ...needs, [name]: { result: status } }), name);
      }
      assert.throws(() => verifyDesktopResults(plan, { ...needs, [name]: undefined }), name);
    }
  }
});

test("malformed, missing and inconsistent plans cannot approve skipped checks", () => {
  const plan = desktopPlan({ desktop: true, native: true });
  for (const value of [null, {}, { ...plan, schemaVersion: 2 }, { ...plan, native: "true" }, { ...plan, extra: true }, { ...plan, build: false }, { ...plan, tests: false }]) {
    assert.throws(() => validateDesktopPlan(value));
  }
});

test("missing job outputs cannot turn an otherwise valid execution plan into success", () => {
  for (const native of [false, true]) {
    const plan = desktopPlan({ desktop: true, native });
    for (const needs of [undefined, null, {}, { changes: { result: "success" } }]) {
      assert.throws(() => verifyDesktopResults(plan, needs));
    }
  }
});

test("a planned skip is the only acceptable skip, at both workflow and job level", () => {
  for (const [file, selected, full] of [
    ["README.md", [], false],
    ["website/public/app.js", [], false],
    ["desktop/frontend/src/styles.css", ["desktop-frontend", "workbench-web", "desktop-tests", "desktop-browser"], false],
    ["scripts/release-candidate.mjs", ["root"], false],
    ["desktop/electron/src/main.ts", ["lint", "desktop-frontend", "workbench-web", "desktop-tests", "desktop-browser", "desktop-go"], false],
    ["internal/agent/main.go", ["test", "windows-root", "root", "race", "lint", "desktop-frontend", "workbench-web", "desktop-tests", "desktop-browser", "desktop-go"], true],
  ]) {
    const { validation: plan } = classifyEvent([file]);
    const status = run => ({ result: run ? "success" : "skipped" });
    const jobs = Object.fromEntries(["test", "windows-root", "root", "race", "lint", "desktop-frontend", "workbench-web", "desktop-tests", "desktop-browser", "desktop-go"]
      .map(name => [name, status(selected.includes(name))]));
    const needs = {
      changes: status(true), website: status(plan.website), codeql: status(plan.languages.length),
      checks: { ...status(selected.length), outputs: selected.length ? { results: JSON.stringify(jobs) } : {} },
    };
    assert.equal(verifyResults(plan, needs), full, file);
    for (const group of [needs, ...(selected.length ? [jobs] : [])]) {
      for (const name of Object.keys(group)) {
        for (const result of [undefined, "", "failure", "cancelled", "skipped", "success"]) {
          if (result === group[name].result) continue;
          const invalid = { ...group, [name]: { ...group[name], result } };
          const input = group === needs ? invalid : { ...needs, checks: { result: "success", outputs: { results: JSON.stringify(invalid) } } };
          assert.throws(() => verifyResults(plan, input), `${file}: ${name} = ${result}`);
        }
      }
    }
    for (const invalid of [null, {}, { ...plan, checks: !plan.checks }, { ...plan, contracts: "" }, { ...plan, languages: ["other"] }]) {
      assert.throws(() => verifyResults(invalid, needs));
    }
    if (selected.length) {
      assert.throws(() => verifyResults(plan, { ...needs, checks: status(true) }));
    }
  }
});
