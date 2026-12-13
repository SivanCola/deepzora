import assert from "node:assert/strict";
import { act } from "react";
import type { PersistentComposerDraft, PersistentComposerTarget } from "../lib/composerDraftTypes";
import { emptyComposerDraft } from "../components/composerDraftState";
import { deferred, flushTimers, installBridgeApp, installDom, renderComposer, textarea } from "./composerDraftHarness";

const dom = installDom();
const first: PersistentComposerDraft = {
  ...emptyComposerDraft(),
  text: "Review [paste]",
  attachments: [{ path: "/project-a/image.png", displayName: "image.png" }],
  workspaceRefs: [{ path: "/project-a/checklist.md" }],
  sessionRefs: [{ title: "Prior notes", path: "session-id:notes-a" }],
  pastedBlocks: [{ label: "[paste]", text: "first private paste" }],
};
const second: PersistentComposerDraft = {
  ...emptyComposerDraft(),
  text: "Other conversation",
  workspaceRefs: [{ path: "/project-b/notes.md" }],
  attachments: [{ path: "/project-b/image.png" }],
};
const target = (id: string, initial: PersistentComposerDraft): PersistentComposerTarget => ({
  draftId: id,
  generation: 1,
  revision: 1,
  initial,
  onChange: () => {},
});
const waiting = deferred<void>();
const preview = deferred<{ role: string; content: string }[]>();
const sent: { tab?: string; display: string; input?: string }[] = [];
let captured: PersistentComposerDraft | undefined;
installBridgeApp({
  PreviewSession: async (path: string) => {
    assert.equal(path, "session-id:notes-a");
    waiting.resolve();
    return preview.promise;
  },
});
const { root, rerender } = await renderComposer({
  tabId: "tab-a",
  sessionKey: "project-a",
  persistentDraft: target("draft-a", first),
  onCaptureSubmit(value) {
    captured = value;
    return "capture-a";
  },
  onSend(display, input, tab) {
    sent.push({ display, input, tab });
  },
});
try {
  await act(async () => {
    document.querySelector<HTMLButtonElement>(".composer__btn--send")!.click();
    await waiting.promise;
  });
  await rerender({ tabId: "tab-b", sessionKey: "project-b", persistentDraft: target("draft-b", second) });
  assert.equal(textarea().value, second.text);
  await act(async () => {
    preview.resolve([{ role: "user", content: "earlier context" }]);
    await flushTimers();
  });
  assert.equal(sent.length, 1);
  assert.equal(sent[0].tab, "tab-a");
  assert.deepEqual(captured?.attachments, first.attachments);
  assert.deepEqual(captured?.workspaceRefs, first.workspaceRefs);
  assert.deepEqual(captured?.sessionRefs, first.sessionRefs);
  assert.match(sent[0].display, /Review \[paste\]/);
  assert.doesNotMatch(sent[0].display, /earlier context|first private paste/);
  for (const value of ["earlier context", "first private paste", "project-a/checklist.md", "project-a/image.png"]) {
    assert.ok(sent[0].input?.includes(value), value);
  }
  assert.doesNotMatch(JSON.stringify(sent), /Other conversation|project-b/);
  assert.equal(textarea().value, second.text);
  assert.equal(document.querySelectorAll(".composer-context__item").length, 2);
  console.log("PASS submitted text, context and attachment use one source snapshot through a session switch");
} finally {
  await act(async () => root.unmount());
  dom.window.close();
}
