// Run: tsx src/__tests__/bridge-breadcrumbs.test.ts

import { snapshotBreadcrumbs } from "../lib/breadcrumbs";
import { app } from "../lib/bridge";
import { traceBridgeCall } from "../lib/bridgeDiagnostics";
import { installDesktopHostStub } from "./desktopHostStub";

let passed = 0;
let failed = 0;

function ok(value: boolean, label: string) {
  if (value) {
    process.stdout.write(`  PASS  ${label}\n`);
    passed += 1;
  } else {
    process.stdout.write(`  FAIL  ${label}\n`);
    failed += 1;
  }
}

function ensureWindow() {
  if (typeof window === "undefined") {
    (globalThis as Record<string, unknown>).window = {} as Window & typeof globalThis;
  }
}

function newBreadcrumbMessages(since: number, cat: string): string[] {
  return snapshotBreadcrumbs()
    .slice(since)
    .filter((crumb) => crumb.cat === cat)
    .map((crumb) => crumb.msg);
}

console.log("\nbridge breadcrumbs");

const previousPerformance = (globalThis as { performance?: Performance }).performance;
let now = 0;
(globalThis as Record<string, unknown>).performance = { now: () => now };

ensureWindow();
const desktopStub = installDesktopHostStub(({
  main: {
    App: {
      async CheckUpdate() {
        if (now === 10) { now = 42; return null; }
        now = 125;
        throw new Error("offline");
      },
    } as never,
  },
}).main.App);

const successStart = snapshotBreadcrumbs().length;
now = 10;
await app.CheckUpdate("");
const successBridge = newBreadcrumbMessages(successStart, "bridge");
ok(
  successBridge.includes("update CheckUpdate") &&
    successBridge.includes("update CheckUpdate done ms=32"),
  "records bridge start and completion timing breadcrumbs",
);

const errorStart = snapshotBreadcrumbs().length;
now = 100;
try {
  await app.CheckUpdate("");
} catch {
  // Expected: this branch verifies the breadcrumb emitted by the proxy rejection path.
}
const errorBridge = newBreadcrumbMessages(errorStart, "bridge");
const bridgeErrors = newBreadcrumbMessages(errorStart, "bridge.error");
ok(errorBridge.includes("update CheckUpdate"), "records bridge start breadcrumb before failed calls");
ok(bridgeErrors.includes("CheckUpdate ms=25"), "records bridge failure timing breadcrumbs");

const sample = "fixture-value-never-log";
const failure = new Error(sample);
const before = snapshotBreadcrumbs().length;
ok(traceBridgeCall("SaveProviderWithKey", () => sample) === sample, "synchronous results pass through");
for (const invoke of [() => { throw failure; }, async () => { throw failure; }]) {
  let caught: unknown;
  try { await traceBridgeCall("SaveProviderWithKey", invoke); } catch (error) { caught=error; }
  ok(caught === failure, "native errors preserve their identities");
}
ok(newBreadcrumbMessages(before,"bridge.error").length === 2 && !JSON.stringify(snapshotBreadcrumbs()).includes(sample),
  "diagnostics retain timing without provider keys, responses or error details");

desktopStub.uninstall();
if (previousPerformance) {
  (globalThis as Record<string, unknown>).performance = previousPerformance;
} else {
  delete (globalThis as { performance?: Performance }).performance;
}
if (failed) process.exitCode = 1;

console.log(`\n${passed} passed, ${failed} failed`);
if (failed > 0) process.exit(1);
