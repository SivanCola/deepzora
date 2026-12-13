import { ok, strictEqual as eq } from "node:assert/strict";
import { act } from "react";
import { deferred, flushTimers, installBridgeApp, installDom, renderComposer, textarea, updateTextareaFromUser } from "./composerDraftHarness";

const historyRows = Array.from({ length: 100 }, (_, index) => ({
  path: `session:record-${index + 1}`,
  title: index === 50 ? "Review 51 needle" : `Review ${index + 1}`,
  preview: index === 99 ? "older summary" : "",
  topicTitle: index === 99 ? "archival discussion" : "",
  turns: 1,
  createdAt: 100 - index,
  lastActivityAt: 100 - index,
  current: false,
  open: false,
}));

async function typeHistoryToken(value: string) {
  await act(async () => {
    updateTextareaFromUser(value, "insertText");
    await flushTimers();
  });
}

async function selectHistoryResult(input: HTMLElement) {
  await act(async () => {
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    await flushTimers();
  });
}

{
  const dom = installDom();
  installBridgeApp({ ListSessionReferencesForTarget: async () => ({ sessions: historyRows, incomplete: false }) });
  const { root } = await renderComposer();
  await typeHistoryToken("#");
  const recent = document.querySelector(".slashmenu")?.textContent ?? "";
  eq(recent.match(/Review \d+/g)?.length, 50, "the initial recent-session list is bounded to 50 entries");
  ok(recent.includes("Review 50") && !recent.includes("Review 51"), "recent sessions stop at the 50th most recent entry");

  const list = document.querySelector('[role="listbox"]');
  eq(textarea().getAttribute("aria-controls"), list?.id, "the text input owns the session suggestions");
  ok(!document.querySelector(".slashmenu input"), "a typed reference has one editable query");
  const activeHistory = () => document.querySelector('[role="option"][aria-selected="true"]');
  eq(textarea().getAttribute("aria-activedescendant"), activeHistory()?.id, "keyboard highlight is announced on the composer");
  ok(activeHistory()?.textContent?.includes("Review 1 ") === true, "the first recent entry is selected");
  const page = async (key: string) => act(async () => {
    textarea().dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
    await flushTimers();
  });
  await page("PageDown");
  eq(activeHistory()?.getAttribute("aria-posinset"), "51", "PageDown opens the next 50 matches");
  eq(document.querySelectorAll('[role="option"]').length, 50, "paging never mounts more than 50 sessions");
  await page("ArrowUp");
  eq(activeHistory()?.getAttribute("aria-posinset"), "50", "ArrowUp crosses the page boundary");
  await typeHistoryToken("#record");
  eq(document.querySelectorAll('[role="option"]').length, 0, "opaque session paths must not return unrelated matches");
  await typeHistoryToken("#archival");
  eq(document.querySelector('[role="option"] mark')?.textContent, "archival", "a matching topic is visible even if a different summary exists");
  await typeHistoryToken("#unmatched");
  ok(document.querySelector(".slashmenu")?.textContent?.includes("No matching sessions") === true, "a valid empty filter is distinct from an empty history");
  await typeHistoryToken("#NEEDLE");
  eq(document.querySelector('[role="option"] mark')?.textContent, "needle", "a case-insensitive title match keeps its original text");
  await selectHistoryResult(textarea());
  ok(document.querySelector(".composer-context__item--session")?.textContent?.includes("Review 51 needle") === true,
    "typed # searches beyond the recent list and Enter adds the matching title at rank 51");
  await act(async () => root.unmount());
  dom.window.close();
}

{
  const dom = installDom();
  installBridgeApp({ ListSessionReferencesForTarget: async () => ({ sessions: historyRows, incomplete: false }) });
  const { root } = await renderComposer();
  await typeHistoryToken("@past:chats");
  await selectHistoryResult(textarea());
  const search = document.querySelector<HTMLInputElement>(".slashmenu input");
  if (!search) throw new Error("the @ session-reference picker needs an editable search field");
  eq(document.activeElement, search, "the explicit session picker moves focus to its editable search field");
  await act(async () => {
    search.focus();
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")?.set;
    if (!setter) throw new Error("search value setter is unavailable");
    setter.call(search, "older summary");
    search.dispatchEvent(new window.InputEvent("input", { bubbles: true }));
    search.dispatchEvent(new window.KeyboardEvent("keyup", { key: "y", bubbles: true }));
    await flushTimers();
  });
  ok(!/Review 2\b/.test(document.querySelector(".slashmenu")?.textContent ?? ""),
    "entering a preview query removes unrelated recent sessions");
  eq(document.querySelector('[role="option"] mark')?.textContent, "older summary", "a summary hit shows why the title matched");
  await act(async () => {
    search.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", bubbles: true, isComposing: true }));
    await flushTimers();
  });
  ok(document.body.contains(search) && !document.querySelector(".composer-context__item--session"), "IME confirmation does not select a session");
  await selectHistoryResult(search);
  ok(document.querySelector(".composer-context__item--session")?.textContent?.includes("Review 100") === true,
    "explicit history search includes previews at rank 100 and can select the match");
  await act(async () => root.unmount());
  dom.window.close();
}

{
  const dom = installDom();
  let offline = true;
  installBridgeApp({
    ListSessionReferencesForTarget: async () => {
      if (offline) throw new Error("offline");
      return { sessions: historyRows, incomplete: false };
    },
  });
  const { root } = await renderComposer();
  await typeHistoryToken("#needle");
  const retry = Array.from(document.querySelectorAll<HTMLButtonElement>(".slashmenu button"))
    .find(button => /retry|try again/i.test(button.textContent ?? ""));
  ok(Boolean(retry) && !document.querySelector(".slashmenu")?.textContent?.includes("No past sessions"),
    "a failed history read offers retry instead of reporting empty history");
  offline = false;
  await act(async () => { retry?.click(); await flushTimers(); });
  eq(textarea().value, "#needle", "retry preserves the typed query");
  ok(document.querySelector(".slashmenu")?.textContent?.includes("Review 51 needle") === true,
    "retry restores matching results without retyping");
  await act(async () => root.unmount());
  dom.window.close();
}

{
  const dom = installDom();
  const firstProject = deferred<typeof historyRows>();
  let project = "A";
  const cancelled: string[] = [];
  const requested: string[] = [];
  let activeTicket = "";
  installBridgeApp({
    ListSessionReferencesForTarget: async (target: { tabId: string }, requestID: string) => {
      requested.push(target.tabId);
      if (project === "A") {
        activeTicket = requestID;
        eq(target.tabId, "single-surface-tab", "history snapshot is requested for its source tab");
        return { sessions: await firstProject.promise, incomplete: false };
      }
      return { sessions: [historyRows[1]], incomplete: false };
    },
    CancelSessionReferenceRead: async (requestID: string) => { cancelled.push(requestID); },
  });
  const { root, rerender } = await renderComposer();
  await typeHistoryToken("#");
  project = "B";
  await rerender({ cwd: "/other", tabId: "tab-b", sessionKey: "session:project:/other:topic-b:session-b" });
  await typeHistoryToken("#");
  eq(requested.join(","), "single-surface-tab,tab-b", "one read per opening, none from transient drafts");
  eq(cancelled.join(","), activeTicket, "changing project cancels only the pending source read");
  await act(async () => { firstProject.resolve([historyRows[0]]); await flushTimers(); });
  await selectHistoryResult(textarea());
  ok(document.querySelector(".composer-context__item--session")?.textContent?.includes("Review 2") === true,
    "a late history response from another project cannot replace the current project's selection");
  await act(async () => root.unmount());
  dom.window.close();
}

{
  const dom = installDom();
  const slow = deferred<typeof historyRows>();
  let reads = 0;
  installBridgeApp({ ListSessionReferencesForTarget: async () => ({
    sessions: ++reads === 1 ? await slow.promise : [historyRows[49]], incomplete: false,
  }) });
  const { root } = await renderComposer();
  await typeHistoryToken("#");
  await typeHistoryToken("");
  await typeHistoryToken("#");
  await act(async () => { slow.resolve([historyRows[99]]); await flushTimers(); });
  ok(document.querySelector('[role="option"]')?.textContent?.includes("Review 50") === true, "reopening within the same draft never accepts the older response");
  await act(async () => root.unmount());
  dom.window.close();
}

{
  const dom = installDom();
  let unavailable = true;
  installBridgeApp({ ListSessionReferencesForTarget: async () => ({
    sessions: unavailable ? [historyRows[49]] : [], incomplete: unavailable,
  }) });
  const { root } = await renderComposer();
  await typeHistoryToken("#");
  ok(document.querySelector('[role="option"]')?.textContent?.includes("Review 50"), "readable history remains available after a partial read");
  const retry = Array.from(document.querySelectorAll(".session-reference-picker button")).find(el => el.textContent === "Retry");
  ok(retry, "partial reads can be retried");
  unavailable = false;
  await act(async () => { (retry as HTMLButtonElement).click(); await flushTimers(); });
  ok(document.querySelector(".session-reference-picker")?.textContent?.includes("No past sessions"), "a successful empty read has a distinct state");
  await act(async () => root.unmount());
  dom.window.close();
}

console.log("PASS session reference boundaries, paging, focus, retry, cancellation and request ownership");
