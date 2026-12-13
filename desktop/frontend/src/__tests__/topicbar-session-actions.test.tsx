// Run: tsx src/__tests__/topicbar-session-actions.test.tsx

import { JSDOM } from "jsdom";
import React from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { TopicbarSessionActions } from "../components/TopicbarSessionActions";
import { LocaleProvider } from "../lib/i18n";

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

function flushTimers(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

async function waitFor(label: string, predicate: () => boolean) {
  for (let attempt = 0; attempt < 30; attempt += 1) {
    await act(async () => {
      await flushTimers();
    });
    if (predicate()) return;
  }
  throw new Error(`timed out waiting for ${label}`);
}

const dom = new JSDOM("<!doctype html><html><body><div id=\"root\"></div></body></html>", {
  pretendToBeVisual: true,
  url: "http://localhost/",
});
(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
globalThis.window = dom.window as unknown as Window & typeof globalThis;
globalThis.document = dom.window.document;
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
globalThis.Node = dom.window.Node;
globalThis.HTMLElement = dom.window.HTMLElement;
globalThis.Event = dom.window.Event;
globalThis.KeyboardEvent = dom.window.KeyboardEvent;
globalThis.MouseEvent = dom.window.MouseEvent;
globalThis.PointerEvent = dom.window.MouseEvent as unknown as typeof PointerEvent;
globalThis.requestAnimationFrame = dom.window.requestAnimationFrame.bind(dom.window);
globalThis.cancelAnimationFrame = dom.window.cancelAnimationFrame.bind(dom.window);

function press(target: Element, key: string) {
  target.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
}

console.log("\ntopicbar session menu, copy, export and keyboard navigation");
const rootElement = document.getElementById("root")!;
const root = createRoot(rootElement);
const calls: string[] = [];
Object.defineProperty(navigator, "clipboard", { configurable: true, value: {
  writeText: async (value: string) => { calls.push(`copy:${value}`); },
} });

async function render(sessionHasContent = true, tabID = "one", getText = async () => "# Session", dismissSignal = 0) {
  await act(async () => {
    root.render(<LocaleProvider><TopicbarSessionActions
      key={tabID} dismissSignal={dismissSignal} sessionHasContent={sessionHasContent}
      getSessionMarkdown={getText}
      exportSession={(format) => { calls.push(`export:${format}`); }}
      toggleTerminal={() => { calls.push("terminal"); }} terminalOpen={false}
      prefetchTerminal={() => { calls.push("prefetch"); }}
      openSessionSummary={() => { calls.push("summary"); }} tasksOpen={false}
    /></LocaleProvider>);
  });
}
await render();
const buttons = Array.from(rootElement.querySelectorAll<HTMLButtonElement>("button"));
ok(buttons.length === 2 && !rootElement.querySelector('[role="menu"]'), "terminal and one session menu keep the initial action group compact");
const [terminal, trigger] = buttons as [HTMLButtonElement, HTMLButtonElement];
await act(async () => { terminal.focus(); terminal.click(); });
ok(calls.includes("terminal") && calls.includes("prefetch"), "terminal remains direct and prefetches on focus");

async function openMenu(key?: string) {
  const current = rootElement.querySelector<HTMLButtonElement>('button[aria-haspopup="menu"]')!;
  await act(async () => { if (key) press(current, key); else current.click(); });
  await waitFor("session menu", () => rootElement.querySelector('[role="menu"]') !== null);
  return Array.from(rootElement.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
}
let items = await openMenu();
ok(items.length === 7 && document.activeElement === items[0], "all actions and formats are one menu away");
await act(async () => { items[0]!.click(); });
ok(calls.includes("summary") && document.activeElement === trigger, "session summary closes the menu and keeps a return target");
items = await openMenu();
await act(async () => { items[1]!.click(); });
ok(calls.includes("copy:# Session") && document.activeElement === trigger && !rootElement.querySelector('[role="menu"]'),
  "asynchronous copy resolves content and closes only after success");
items = await openMenu();
await act(async () => { press(items[0]!, "ArrowUp"); });
ok(document.activeElement === items[6], "ArrowUp wraps to the last format");
await act(async () => { press(items[6]!, "Home"); });
ok(document.activeElement === items[0], "Home focuses the first action");
await act(async () => { press(items[0]!, "ArrowDown"); });
ok(document.activeElement === items[1], "ArrowDown advances to copy");
await act(async () => { press(items[1]!, "End"); });
ok(document.activeElement === items[6], "End focuses the final format");
await act(async () => { press(items[6]!, "Escape"); });
ok(!rootElement.querySelector('[role="menu"]') && document.activeElement === trigger, "Escape restores trigger focus");
items = await openMenu("ArrowUp");
ok(document.activeElement === items[6], "ArrowUp on the trigger opens at the final format");
await act(async () => { items[6]!.click(); });
ok(calls.includes("export:diagnostic") && !rootElement.querySelector('[role="menu"]') && document.activeElement === trigger,
  "diagnostic export dispatches, closes the menu and restores focus");
for (const [index, format] of ["markdown", "json", "pdf", "image"].entries()) {
  items = await openMenu("ArrowDown");
  await act(async () => { items[index + 2]!.click(); });
  ok(calls.includes(`export:${format}`), `${format} export retains its callback`);
}
await openMenu();
await act(async () => { terminal.focus(); });
ok(!rootElement.querySelector('[role="menu"]') && document.activeElement === terminal, "outside focus dismisses without stealing focus");
await openMenu();
await act(async () => { document.body.dispatchEvent(new dom.window.MouseEvent("pointerdown", { bubbles: true })); });
ok(!rootElement.querySelector('[role="menu"]'), "outside click dismisses menu");
await openMenu();
await render(true, "one", undefined, 1);
ok(!rootElement.querySelector('[role="menu"]'), "navigation can dismiss a session menu even when the tab stays mounted");
let finish!: (value: string) => void;
await render(true, "one", () => new Promise<string>(resolve => { finish = resolve; }));
items = await openMenu();
await act(async () => { items[1]!.click(); });
ok(items[1]!.getAttribute("aria-busy") === "true", "pending copy is announced");
await render(true, "two");
await act(async () => { finish("stale"); });
ok(!rootElement.querySelector('[role="menu"]') && !calls.includes("copy:stale"), "switching sessions retires menu and pending copy");
await render(false, "two");
const callCount = calls.length;
items = await openMenu();
ok(items.length === 1 && items[0]?.getAttribute("aria-haspopup") === "dialog" && !rootElement.querySelector(".copybtn"),
  "empty sessions keep summary available and offer no invalid copy/export actions");
ok(calls.length === callCount, "opening a menu never runs an action");
await act(async () => { root.unmount(); });
dom.window.close();
console.log(`\n${passed} passed, ${failed} failed`);
if (failed > 0) process.exit(1);
