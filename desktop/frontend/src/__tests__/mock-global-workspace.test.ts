import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import { app } from "../lib/bridge";

const dom = new JSDOM("", { url: "http://localhost/?mock=1" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage });
try {
  const globalRoot = (await app.GetProjectTreeSnapshot()).projects.find(node => node.kind === "global_folder")?.root;
  assert.ok(globalRoot, "the global folder exposes its actual directory");
  const initial = (await app.ListTabs()).find(tab => tab.scope === "global");
  const active = (await app.ListTabs()).find(tab => tab.active)!;
  const row = (await app.ListProjectTopics({scope: active.scope,workspaceRoot:active.workspaceRoot})).items.find(item => item.topicId === active.topicId);
  assert.ok(row?.session?.sessionId);
  assert.deepEqual(active.session, row.session, "the first tab and its sidebar row have one draft owner");
  assert.equal(active.sessionId, row.session.sessionId);
  assert.equal(active.sessionPath, "session-id:" + row.session.sessionId);
  const opened = (await app.StartTopicActivation({scope:"global", workspaceRoot:"", topicId:"fixture-global", sessionPath:"", requestId:"fixture-activation"})).meta;
  const blank = await app.EnsureBlankSurface("global", "");
  for (const tab of [initial, opened, blank]) {
    assert.equal(tab?.workspaceRoot, globalRoot, "mock global tabs match the native directory identity");
    assert.equal(tab?.workspacePath, globalRoot);
    assert.equal(tab?.cwd, globalRoot);
    assert.ok(tab?.session?.sessionId);
    assert.equal(tab.sessionId,tab.session.sessionId);
    assert.equal(tab.sessionPath, "session-id:" + tab.session.sessionId);
  }
  console.log("mock global workspace: initial, opened and blank tabs preserve the native directory identity");
} finally { dom.window.close(); }
