import assert from "node:assert/strict";
import type { ControlResult } from "../lib/types";
import { resolveTaskMonitorSession } from "../lib/taskMonitorNavigation";

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

const openResult: ControlResult = {
  schema_version: 1,
  command: "open_session",
  task_id: "session-a--task-1",
  session_id: "session-a.1",
  accepted: true,
  idempotent: false,
};

async function testLateOpenCompletionIsDiscarded() {
  const open = deferred<ControlResult>();
  let currentIntent = 1;
  const pending = resolveTaskMonitorSession({
    tabID: "tab-a", taskID: openResult.task_id, intentSeq: 1,
    isIntentCurrent: seq => seq === currentIntent,
    openTaskSessionForTab: () => open.promise,
  });
  currentIntent = 2;
  open.resolve(openResult);
  assert.equal(await pending, null);
}

async function testLateFailureIsDiscarded() {
  let current = true;
  const pending = resolveTaskMonitorSession({
    tabID: "tab-a", taskID: openResult.task_id, intentSeq: 2,
    isIntentCurrent: () => current,
    openTaskSessionForTab: async () => { throw new Error("stale failure"); },
  });
  current = false;
  assert.equal(await pending, null);
}

async function testSourceTabAndSessionStayBound() {
  const calls: string[][] = [];
  const inputs = {
    tabID: "tab-a", taskID: openResult.task_id, intentSeq: 7,
    isIntentCurrent: (seq: number) => seq === 7,
    openTaskSessionForTab: async (...args: string[]) => {
      calls.push(args);
      return openResult;
    },
  };
  assert.deepEqual(await resolveTaskMonitorSession(inputs), { hostId: "local", sessionId: "session-a.1" });
  assert.deepEqual(calls, [["tab-a", openResult.task_id]]);
  for (const change of [{ session_id: " " }, { accepted: false }, { task_id: "different-task" }]) {
    await assert.rejects(resolveTaskMonitorSession({
      ...inputs, openTaskSessionForTab: async () => ({ ...openResult, ...change }),
    }), /unavailable/);
  }
  await assert.rejects(resolveTaskMonitorSession({
    ...inputs, openTaskSessionForTab: async () => ({ ...openResult, error: { code: "missing", message: "not found" } }),
  }), /missing: not found/);
}

await testLateOpenCompletionIsDiscarded();
await testLateFailureIsDiscarded();
await testSourceTabAndSessionStayBound();
console.log("task monitor navigation: 3 passed");
