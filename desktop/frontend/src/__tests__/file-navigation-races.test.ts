import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import { installDesktopHostStub } from "./desktopHostStub";
import { createFileNavigationOwner, openResource, performResourceAction, setFileNavigationOwner } from "../lib/fileNavigationCommands";
import { fileNavigationKey, type FileNavigationSnapshot } from "../lib/fileNavigationOwner";
import { useActivityBarStore } from "../store/activityBar";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
const dom = new JSDOM("", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document });
const paths = new Map<string, ReturnType<typeof deferred<string>>>();
const stub = installDesktopHostStub({
  ResolveWorkspacePathForTab: (_tab: string, path: string) => {
    if (path === "INDEX.HTML") return Promise.resolve("/repo/INDEX.HTML");
    const pending = deferred<string>(); paths.set(path, pending); return pending.promise;
  },
});
const owner = createFileNavigationOwner();
setFileNavigationOwner(owner);
// A workspace reference targets the file dock; retaining only the changes dock
// closes it.
const otherDockTabId = useActivityBarStore.getState().openEntry("changed", "Changes");
const dockTabId = useActivityBarStore.getState().openEntry("file", "Files");
const ref = { tabId: "session", source: "workspace" as const, toolCallId: "tool" };
const snapshot = (): FileNavigationSnapshot | null =>
  owner.getSnapshot(fileNavigationKey({ sessionTabId: "session", dockTabId }));

// A resolves after B: the late result of the superseded command must not win.
const first = performResourceAction({ ...ref, path: "first" }, "preview");
const second = performResourceAction({ ...ref, path: "second" }, "source");
paths.get("second")!.resolve("/second"); await second;
const current = snapshot();
paths.get("first")!.resolve("/first"); await first;
assert.equal(snapshot(), current, "a superseded resolution must not produce a new snapshot");
assert.equal(current?.selected?.resource.identityPath, "/second");
assert.equal(current?.selected?.source, true);

// Closing the target dock ends the record: a late rejection is a cancellation,
// not a failure reported back to the row that asked.
const cancelled = performResourceAction({ ...ref, path: "cancelled" }, "preview");
owner.retain([fileNavigationKey({ sessionTabId: "session", dockTabId: otherDockTabId })]);
paths.get("cancelled")!.reject(new Error("obsolete failure"));
assert.deepEqual(await cancelled, { status: "cancelled", reason: "superseded" });
assert.equal(snapshot(), null, "a closed dock keeps no record to restore");

// A resolution that lands after its dock was closed is a cancellation too: the
// record it belonged to is gone, and nothing restores it.
const switched = performResourceAction({ ...ref, path: "switched" }, "preview");
owner.retain([fileNavigationKey({ sessionTabId: "session", dockTabId: otherDockTabId })]);
paths.get("switched")!.resolve("/switched");
assert.deepEqual(await switched, { status: "cancelled", reason: "superseded" });
assert.equal(snapshot(), null, "a closed dock leaves no record behind");

// Direct bridge actions keep the public outcome contract even when the host
// rejects: callers receive `failed` instead of an escaping promise rejection.
Object.assign(stub.commands, {
  OpenWorkspacePathForTab: async () => { throw new Error("open denied"); },
  RevealWorkspacePathForTab: async () => { throw new Error("reveal denied"); },
  SaveWorkspacePathAsForTab: async () => { throw new Error("save denied"); },
});
for (const [action, message] of [
  ["open-native", "open denied"],
  ["reveal-native", "reveal denied"],
  ["save-copy", "save denied"],
] as const) {
  const outcome = await performResourceAction(
    { tabId: "session", source: "workspace", path: "failed.txt" },
    action,
  );
  assert.equal(outcome.status, "failed");
  assert.equal((outcome as { error: Error }).error.message, message);
}

// Answer-named references join the same owner, but preserve their dedicated
// host revalidation path for navigation and every direct action.
const referenceCalls: string[] = [];
Object.assign(stub.commands, {
  ResolveReferencePathForTab: async (_tab: string, path: string) => {
    referenceCalls.push(`resolve:${path}`);
    return `/repo/${path}`;
  },
  OpenReferencePathForTab: async (_tab: string, path: string) => { referenceCalls.push(`open:${path}`); },
  RevealReferencePathForTab: async (_tab: string, path: string) => { referenceCalls.push(`reveal:${path}`); },
  SaveReferencePathAsForTab: async (_tab: string, path: string) => { referenceCalls.push(`save:${path}`); return `/copy/${path}`; },
});
const reference = { tabId: "session", source: "reference" as const, path: "answer.md" };
const referenceOpen = await performResourceAction(reference, "preview");
assert.equal(referenceOpen.status, "opened");
assert.equal(referenceOpen.status === "opened" ? referenceOpen.resource.identityPath : "", "/repo/answer.md");
const referenceSnapshot = owner.getSnapshot(fileNavigationKey({ sessionTabId: "session", dockTabId }));
assert.equal(referenceSnapshot?.selected?.resource.access.source, "reference");
for (const action of ["open-native", "reveal-native", "save-copy"] as const) {
  assert.equal((await performResourceAction(reference, action)).status, "opened");
}
assert.deepEqual(referenceCalls, ["resolve:answer.md", "open:answer.md", "reveal:answer.md", "save:answer.md"]);

// HTML previews share the ordinary file-dock navigation path instead of a
// dedicated built-in browser surface.
const htmlDefault = await openResource({ tabId: "session", source: "workspace", path: "INDEX.HTML" }, { view: "preview" });
assert.equal(htmlDefault.status, "opened");
assert.equal(owner.getSnapshot(fileNavigationKey({ sessionTabId: "session", dockTabId }))?.selected?.resource.identityPath, "/repo/INDEX.HTML");

stub.uninstall(); dom.window.close();
console.log("PASS navigation ordering, cancellation and failed outcomes");
