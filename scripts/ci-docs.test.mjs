import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { checkDocs } from "./ci-docs.mjs";

test("local links, references and images must resolve, including when their target was deleted", t => {
  const cwd = mkdtempSync(join(tmpdir(), "ci-docs-"));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  const git = (...args) => execFileSync("git", args, { cwd });
  git("init", "-q");
  mkdirSync(join(cwd, "docs"));
  const write = text => writeFileSync(join(cwd, "docs/guide.md"), text);
  writeFileSync(join(cwd, "README.md"), "[guide](docs/guide.md#intro)\n[docs](docs/)");
  writeFileSync(join(cwd, "docs", "a b.png"), "test");
  write(["[Home](../README.md#intro)", "![image](a%20b.png)", "[doc]: /README.md",
    "[external](https://example.org/) [in-page](#intro)", "`[code](ignored.md)`", "~~~", "![code](ignored)", "~~~"].join("\n"));
  git("add", ".");
  assert.doesNotThrow(() => checkDocs(cwd));
  mkdirSync(join(cwd, "website"));
  const nested = join(cwd, "website", "README.md");
  writeFileSync(nested, "[missing](../missing-page.md)");
  git("add", "website/README.md");
  assert.throws(() => checkDocs(cwd), /website\/README.md points to missing file/);
  writeFileSync(nested, "[Guide](../docs/guide.md)");
  assert.doesNotThrow(() => checkDocs(cwd));
  git("rm", "--cached", "-f", "docs/a b.png");
  assert.throws(() => checkDocs(cwd), /missing file a b\.png/);
  for (const text of ["", "  \n", "[outside](../../README.md)", "[missing]: missing.md", "[file](absent.md)"]) {
    write(text);
    assert.throws(() => checkDocs(cwd));
  }
});
