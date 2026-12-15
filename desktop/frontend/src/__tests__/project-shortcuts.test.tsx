import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import React, { act } from "react";
import type { DeepzoraDesktopHost } from "../lib/desktopHost";
import type { ProjectNode, ProjectTopicPage, ProjectTopicPageRequest } from "../lib/types";

const dom = new JSDOM('<html><body><div id="root"></div></body></html>', { url: "http://localhost/", pretendToBeVisual: true });
Object.assign(globalThis, {
  window: dom.window, document: dom.window.document, Element: dom.window.Element, HTMLElement: dom.window.HTMLElement,
  Node: dom.window.Node, Event: dom.window.Event, localStorage: dom.window.localStorage,
  IS_REACT_ACT_ENVIRONMENT: true,
});
Object.defineProperty(globalThis, "navigator", { value: dom.window.navigator, configurable: true });
window.matchMedia = (() => ({ matches: false, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;

const requests: ProjectTopicPageRequest[] = [];
const cancelled: string[] = [], released: string[] = [];
let answer: (request: ProjectTopicPageRequest) => Promise<ProjectTopicPage>;
const bindings = {
  CancelSessionListRead: async (id: string) => { cancelled.push(id); },
  ReleaseReadSnapshot: async (id: string) => { released.push(id); },
  ListProjectTopics: async (req: ProjectTopicPageRequest) => { requests.push(req); return answer(req); },
};
window.deepzoraDesktop = {
  kind: "electron", contract: { commands: Object.keys(bindings) }, platform: { os: "darwin" }, native: {},
  invoke: (method: string, args: unknown[]) => (bindings as unknown as Record<string, (...args: unknown[]) => Promise<unknown>>)[method](...args),
  on: () => () => {},
} as unknown as DeepzoraDesktopHost;
const { createRoot } = await import("react-dom/client");
const { ProjectShortcuts } = await import("../components/ProjectShortcuts");
const { LocaleProvider } = await import("../lib/i18n");
const { runtimeStateStore } = await import("../lib/runtimeStateStore");
const container = document.getElementById("root")!;
const root = createRoot(container);
const topic = (id: string, status?: ProjectNode["status"], extra?: Partial<ProjectNode>): ProjectNode => ({
  key: id, topicId: id, sessionPath: "session-id:" + id, kind: "topic", root: "/a", label: "● " + id, status, children: [], ...extra,
});
const attention = topic("approve", "waiting_confirmation", { runtimeOnly: true });
const group = topic("group", undefined, { children: [attention, topic("answer", "awaiting_delivery")] });
const project: ProjectNode = { key: "a", root: "/a", kind: "project", label: "A",
  children: [group, topic("also", "paused"), topic("archived", "error"), { ...attention }, topic("live", "streaming")] };
const other: ProjectNode = { key: "b", root: "/b", kind: "project", label: "B",
  children: [topic("problem", "error", { root: "/b" })] };
const global: ProjectNode = { key: "g", kind: "global_folder", root: "", label: "Global", children: [] };
const hidden = new Set(["archived"]);
const chosen: ProjectNode[] = [];
const draw = async (tree = [other, project, global], refreshKey = "1") => {
  await act(async () => root.render(<LocaleProvider>
    <ProjectShortcuts tree={tree} activeScope="project" activeWorkspaceRoot="/a" activeSessionPath="session-id:approve"
      refreshKey={refreshKey} excluded={() => hidden} onChoose={row => chosen.push(row)} />
  </LocaleProvider>));
};
const rows = () => [...container.querySelectorAll<HTMLButtonElement>(".project-shortcuts__item")];
const click = async (el: HTMLElement) => { await act(async () => el.click()); };
const key = async (target: Element, key: string) => { await act(async () => {
  target.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
}); };
const chooseFolder = async (id: string) => { await act(async () => {
  const select = container.querySelector("select")!;
  select.value = id;
  select.dispatchEvent(new dom.window.Event("change", { bubbles: true }));
}); };
const page = (snapshotId: string, items: ProjectNode[], complete = true) => ({ revision: 1, snapshotId, items, complete });

try {
  await draw();
  const [recent, pending] = container.querySelectorAll<HTMLButtonElement>(".project-shortcuts__buttons button");
  assert.match(recent.getAttribute("aria-label")!, / · A$/);
  assert.equal(pending.querySelector("strong")?.textContent, "4", "duplicate and retired rows don't count");
  await click(pending);
  assert.equal(requests.length, 0, "mount and attention reuse the runtime projection");
  assert.deepEqual(rows().map(row => row.querySelector("span")!.firstChild!.textContent), ["approve", "answer", "also", "problem"]);
  assert.equal(rows()[0].getAttribute("aria-current"), "page");
  assert.equal(rows()[3].querySelector("span small")?.textContent, "B");
  await key(pending, "ArrowUp");
  assert.equal(document.activeElement, rows()[3]);
  await key(rows()[3], "Home");
  assert.equal(document.activeElement, rows()[0]);
  await key(rows()[0], "End");
  await key(rows()[3], "ArrowDown");
  assert.equal(document.activeElement, rows()[0]);
  await key(rows()[0], "Escape");
  assert.equal(document.activeElement, pending);
  assert.equal(rows().length, 0);
  await click(pending);
  await click(rows()[3]);
  assert.equal(chosen[0].root, "/b");
  assert.equal(pending.getAttribute("aria-expanded"), "false");

  let resolveA!: (page: ProjectTopicPage) => void;
  answer = async () => new Promise<ProjectTopicPage>(resolve => { resolveA = resolve; });
  await click(recent);
  assert.equal(requests[0].workspaceRoot, "/a", "defaults to the active project");
  assert.equal(requests[0].sortMode, "recent");
  assert.equal(requests[0].groupFilter, "all");
  assert.equal(requests[0].limit, 10);
  assert.ok(requests[0].requestId);
  answer = async () => page("b", [topic("from-b", undefined, { root: "/b" })]);
  await chooseFolder("b");
  assert.deepEqual(cancelled, [requests[0].requestId]);
  assert.equal(requests[1].workspaceRoot, "/b");
  await act(async () => resolveA(page("stale", [attention])));
  assert.deepEqual(released, ["b", "stale"]);
  assert.equal(rows().length, 1);
  assert.equal(rows()[0].textContent, "from-b", "a late response cannot replace the chosen scope");
  answer = async () => { throw new Error("offline"); };
  await chooseFolder("g");
  assert.equal(requests.at(-1)!.scope, "global");
  assert.equal(requests.at(-1)!.workspaceRoot, "");
  const retry = () => container.querySelector<HTMLButtonElement>(".project-shortcuts__panel button:not(.project-shortcuts__item)")!;
  assert.ok(retry(), "load failure offers retry");
  answer = async () => page("partial", [topic("limited", undefined, { kind: "global_topic", root: "" })], false);
  await click(retry());
  assert.equal(rows()[0].textContent, "limited");
  assert.ok(retry(), "partial results remain actionable and retryable");
  answer = async () => page("full", [topic("archived")]);
  await click(retry());
  assert.equal(rows().length, 0);
  assert.ok(container.querySelector("[role=status]"), "filtered-out pages still explain emptiness");
  answer = async () => new Promise<ProjectTopicPage>(resolve => { resolveA = resolve; });
  await draw(undefined, "2");
  assert.equal(requests.at(-1)!.scope, "global", "refresh preserves the chosen project");
  await click(recent);
  assert.equal(cancelled.at(-1), requests.at(-1)!.requestId);
  await act(async () => resolveA(page("closed", [attention])));
  assert.equal(released.at(-1), "closed");
  assert.equal(rows().length, 0);
  await draw([{ ...project, children: [topic("archived", "error")] }]);
  await click(pending);
  assert.equal(pending.querySelector("strong"), null);
  assert.ok(container.querySelector("[role=status]"));
  const detached = topic("detached", "waiting_confirmation", { kind: "global_session", root: "" });
  const runtime = { epoch: "runtime-1", revision: 1, sessions: [], topics: [
    { scope: "global", node: detached },
    { scope: "global", node: { ...detached, identityAliases: ["archived"], topicId: "old", sessionPath: "session-id:retired" } },
    { scope: "project", workspaceRoot: "/a", node: topic("superseded", "error") },
    { scope: "project", workspaceRoot: "/detached", node: topic("another", "paused", { root: "" }) },
  ] };
  await act(async () => runtimeStateStore.commit(runtime));
  assert.equal(pending.querySelector("strong")?.textContent, "2", "missing folders keep live prompts, but not archived aliases or superseded rows");
  assert.match(rows()[0].textContent!, /detachedDefault workspace/);
  assert.match(rows()[1].textContent!, /another\/detached/);
  await act(async () => runtimeStateStore.fail());
  assert.equal(rows().length, 0);
  assert.match(container.querySelector("[role=status]")!.textContent!, /Disconnected/);
  await act(async () => runtimeStateStore.commit(runtime));
  await click(rows()[1]);
  assert.equal(chosen.at(-1)!.root, "/detached", "the host supplies the project root even if its shell has not arrived");
  console.log("project shortcuts: scoped recent reads, attention priority, identity, keyboard, retry and cancellation passed");
} finally {
  await act(async () => root.unmount());
  dom.window.close();
}
