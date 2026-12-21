import assert from "node:assert/strict";
import React, { act } from "react";
import { createRoot } from "react-dom/client";
import { JSDOM } from "jsdom";
import { installDesktopHostStub } from "./desktopHostStub";
import { DesktopCloseBehaviorHint } from "../components/DesktopCloseBehaviorHint";
import { onFilesDropped, onUpdaterProgress } from "../lib/bridgeEvents";

const dom = new JSDOM(
  "<!doctype html><html><body><div id='root'></div><div id='outside'></div>" +
  "<div data-native-drop-target=''><span id='inside'></span></div></body></html>",
);
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  IS_REACT_ACT_ENVIRONMENT: true,
});

const stub = installDesktopHostStub(
  {
    GetDesktopShellStatus: async () => ({
      trayState: "ready",
      backgroundCloseAvailable: false,
      reason: "unsupported",
    }),
  },
  { getPathForFile: (file: File) => "/tmp/" + file.name },
);

const root = createRoot(document.getElementById("root")!);
try {
  await act(async () => {
    root.render(
      <DesktopCloseBehaviorHint
        backgroundSelected
        hint="Close to background"
        unavailableHint="Background close unavailable"
      />,
    );
  });
  await act(async () => {
    await Promise.resolve();
  });
  assert.match(
    document.getElementById("root")?.textContent ?? "",
    /Background close unavailable/,
    "unavailable shell status shows the fallback hint",
  );
  assert.ok(
    stub.events.has("desktop:shell-status"),
    "close-behavior hint subscribes to desktop:shell-status",
  );
  await act(async () => {
    stub.emit("desktop:shell-status", {
      trayState: "ready",
      backgroundCloseAvailable: true,
    });
  });
  assert.ok(
    !(document.getElementById("root")?.textContent ?? "").includes("Background close unavailable"),
    "desktop:shell-status event clears the unavailable hint",
  );

  const progress: number[] = [];
  const offProgress = onUpdaterProgress((event) => progress.push(event.percent));
  assert.ok(stub.events.has("updater:progress"), "updater bridge subscribes to updater:progress");
  stub.emit("updater:progress", { phase: "downloading", percent: 42 });
  assert.deepEqual(progress, [42], "updater:progress payload reaches the subscriber");
  offProgress();

  const dropped: string[][] = [];
  const offDrop = onFilesDropped((paths) => dropped.push(paths));
  const dropFile = (target: Element): Event => {
    const event = new dom.window.Event("drop", { bubbles: true, cancelable: true });
    const file = new dom.window.File(["payload"], "note.txt", { type: "text/plain" });
    Object.defineProperty(event, "dataTransfer", {
      value: { files: [file], types: ["Files"], dropEffect: "" },
    });
    target.dispatchEvent(event);
    return event;
  };
  const inside = document.getElementById("inside")!;
  const outside = document.getElementById("outside")!;
  assert.equal(dropFile(outside).defaultPrevented, true, "file drops are intercepted document-wide");
  assert.equal(dropped.length, 0, "drops outside data-native-drop-target are ignored");
  assert.equal(dropFile(inside).defaultPrevented, true, "targeted drops are intercepted");
  assert.deepEqual(dropped, [["/tmp/note.txt"]], "drops inside data-native-drop-target deliver native paths");
  offDrop();

  console.log("host event markers: shell status, updater progress and native drop target passed");
} finally {
  await act(async () => root.unmount());
  stub.uninstall();
  dom.window.close();
}
