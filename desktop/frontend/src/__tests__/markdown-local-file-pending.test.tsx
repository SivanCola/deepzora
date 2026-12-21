import assert from "node:assert/strict";
import { JSDOM } from "jsdom";
import React, { Fragment, act } from "react";
import { createRoot } from "react-dom/client";
import type { AppBindings } from "../lib/bridge";
import { installDesktopHostStub } from "./desktopHostStub";
import { parseMarkdownToBlocks } from "../lib/markdownPipeline";
import { hastBlockToJsx } from "../lib/hastJsx";
import { createComponents } from "../components/markdownComponents";
import { LocaleProvider } from "../lib/i18n";

const dom = new JSDOM("<!doctype html><html><body><div id=\"root\"></div></body></html>", { url: "http://localhost/" });
Object.assign(globalThis, {
  window: dom.window, document: dom.window.document, Node: dom.window.Node,
  HTMLElement: dom.window.HTMLElement, MouseEvent: dom.window.MouseEvent,
  Event: dom.window.Event, IS_REACT_ACT_ENVIRONMENT: true,
});

let resolveReferences!: (value: {
  turnKey: string;
  references: Array<{ key: string; path: string; status: "resolved"; displayPath: string; kind: string; actions: string[] }>;
}) => void;
let pendingCandidates: Array<{ key: string; path: string }> = [];
let nativeOpens = 0;
const resolvedPaths: string[] = [];

const stub = installDesktopHostStub(({
  main: { App: {
    ResolveChatFileReferencesForTab: async (_tabId: string, turnKey: string, candidates: Array<{ key: string; path: string }>) => {
      pendingCandidates = candidates;
      return new Promise((resolve) => { resolveReferences = resolve; });
    },
    ResolveReferencePathForTab: async (_tabId: string, path: string) => {
      resolvedPaths.push(path);
      return `/repo/${path}`;
    },
    OpenLocalPath: async () => { nativeOpens += 1; },
  } as Partial<AppBindings> as AppBindings },
}).main.App);

const { useActivityBarStore } = await import("../store/activityBar");
const { fileNavigationOwner } = await import("../lib/fileNavigationCommands");
const { fileNavigationKey } = await import("../lib/fileNavigationOwner");

const blocks = parseMarkdownToBlocks("[Open the page](file:///repo/out/index.html)");
const components = createComponents(false);
const { ChatFileScopeProvider, ChatFileTurnProvider, useChatFileCandidateReport } = await import("../components/ChatFileLinkContext");
function Reporter() {
  useChatFileCandidateReport(blocks, 1);
  return null;
}

const rootElement = document.getElementById("root")!;
const root = createRoot(rootElement);
await act(async () => {
  root.render(<LocaleProvider>
    <ChatFileScopeProvider scopeKey="session-a" tabId="tab-a">
      <ChatFileTurnProvider turnKey="turn-a" factsVersion={1} presentedFiles={[]} modifiedFiles={[]} tabId="tab-a">
        <Reporter />
        {blocks.map((block) => <Fragment key={block.key}>{hastBlockToJsx(block, components)}</Fragment>)}
      </ChatFileTurnProvider>
    </ChatFileScopeProvider>
  </LocaleProvider>);
});
await act(async () => { await Promise.resolve(); await Promise.resolve(); });

const pendingLink = rootElement.querySelector<HTMLAnchorElement>("a");
assert.ok(pendingLink, "the explicit local file remains a pending in-app link");
await act(async () => {
  pendingLink.dispatchEvent(new dom.window.MouseEvent("click", { bubbles: true, cancelable: true }));
});
assert.equal(nativeOpens, 0, "the first click never falls through to the OS opener");
assert.deepEqual(resolvedPaths, [], "opening waits for host verification");

await act(async () => {
  resolveReferences({
    turnKey: "turn-a",
    references: pendingCandidates.map((candidate) => ({
      key: candidate.key, path: candidate.path, status: "resolved", displayPath: "out/index.html",
      kind: "html", actions: ["preview", "source", "reveal-tree", "copy-path", "save-copy"],
    })),
  });
  await Promise.resolve(); await Promise.resolve(); await Promise.resolve();
  await Promise.resolve(); await Promise.resolve();
});

const dockTabId = useActivityBarStore.getState().activeTabId;
const dockTab = useActivityBarStore.getState().tabs.find((tab) => tab.id === dockTabId);
assert.equal(dockTab?.type, "file", "the verified preview opens in the file dock instead of a built-in browser");
const snapshot = dockTabId ? fileNavigationOwner().getSnapshot(fileNavigationKey({ sessionTabId: "tab-a", dockTabId })) : null;
assert.equal(snapshot?.selected?.resource.identityPath, "/repo/out/index.html", "the verified local file becomes the selected preview");
assert.equal(nativeOpens, 0);

await act(async () => { root.unmount(); });
stub.uninstall();
dom.window.close();
console.log("PASS unresolved local HTML clicks wait for verification and stay in-app");
