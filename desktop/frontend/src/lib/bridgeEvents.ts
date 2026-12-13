import { previewEvents } from "./browserPreviewEvents";
import { desktopHost } from "./desktopHost";
import type { TabMetaRefreshEvent, TopicActivationEvent, UpdateProgress, WireEvent } from "./types";

// Must match desktop/app.go's eventChannel constant.
export const EVENT_CHANNEL = "agent:event";

function hostEvents(name: string, cb: (...args: unknown[]) => void): (() => void) | null {
  const host = desktopHost();
  return host.kind === "none" ? null : host.events.on(name, cb);
}

// onEvent subscribes to the agent's typed event stream; returns an unsubscribe.
export function onEvent(cb: (e: WireEvent) => void): () => void {
  return hostEvents(EVENT_CHANNEL, (payload) => cb(payload as WireEvent)) ?? previewEvents.agent.subscribe(cb);
}

export interface TerminalOutputEvent {
  id: string;
  data: string;
}

export interface TerminalExitEvent {
  id: string;
  exitCode: number;
  removed?: boolean;
}

function terminalEventPayload<T>(payload: unknown): T | null {
  if (!payload || typeof payload !== "object") return null;
  return payload as T;
}

export function onTerminalOutput(cb: (event: TerminalOutputEvent) => void): () => void {
  const off = hostEvents("terminal:output", (payload) => {
    const event = terminalEventPayload<TerminalOutputEvent>(payload);
    if (event?.id && typeof event.data === "string") cb(event);
  });
  return off ?? previewEvents.terminalOutput.subscribe(cb);
}

export function onTerminalExit(cb: (event: TerminalExitEvent) => void): () => void {
  const off = hostEvents("terminal:exit", (payload) => {
    const event = terminalEventPayload<TerminalExitEvent>(payload);
    if (event?.id && typeof event.exitCode === "number") cb(event);
  });
  return off ?? previewEvents.terminalExit.subscribe(cb);
}

// onUpdaterProgress subscribes to the auto-updater's progress events (a separate
// channel from the agent stream); returns an unsubscribe. Must match the event
// name emitted in desktop/updater_app.go.
export function onUpdaterProgress(cb: (p: UpdateProgress) => void): () => void {
  const off = hostEvents("updater:progress", (p) => cb(p as UpdateProgress));
  return off ?? previewEvents.updater.subscribe(cb);
}

// onFilesDropped subscribes to native OS file drops landing on the composer's
// drop target; the callback gets the dropped files' absolute paths. No-op in
// the browser dev mock.
export function onFilesDropped(cb: (paths: string[]) => void): () => void {
  return desktopHost().native.onFilesDropped(cb);
}

// onRuntimeRebuilt fires when a tab's controller is replaced in place
// (model/effort/token-mode switch, clear-while-running). The rebuilt
// controller restarts prompt ids, so per-tab id-keyed state must reset.
export function onRuntimeRebuilt(cb: (tabId?: string, runtimeEpoch?: string) => void): () => void {
  return hostEvents("runtime:rebuilt", (tabId?: unknown, runtimeEpoch?: unknown) =>
    cb(
      typeof tabId === "string" ? tabId : undefined,
      typeof runtimeEpoch === "string" ? runtimeEpoch : undefined,
    )
  ) ?? (() => {});
}

// The controller build publishes agent:ready before its first metadata refresh.
export function onReady(cb: (tabId?: string) => void): () => void {
  const off = hostEvents("agent:ready", (tabId?: unknown) => cb(typeof tabId === "string" ? tabId : undefined));
  if (off) return off;
  // The browser mock has no native event bridge, but SessionRef navigation
  // still needs the same reload semantics as the desktop host.
  const unsubscribe = previewEvents.ready.subscribe(cb);
  cb();
  return unsubscribe;
}

export function onProjectTreeChanged(cb: () => void): () => void {
  return hostEvents("project-tree:changed", (payload?: unknown) => {
    const reason = (payload as { reason?: unknown } | undefined)?.reason;
    if (reason !== "runtime" && reason !== "catalog-v2") cb();
  }) ?? previewEvents.tree.subscribe(cb);
}

// onTopicActivation subscribes to the "topic:activation" channel carrying the
// lifecycle of ticketed StartTopicActivation requests (starting/ready/failed/
// cancelled). Returns an unsubscribe.
export function onTopicActivation(cb: (event: TopicActivationEvent) => void): () => void {
  const off = hostEvents("topic:activation", (payload?: unknown) => {
    if (payload && typeof payload === "object") cb(payload as TopicActivationEvent);
  });
  return off ?? previewEvents.topic.subscribe(cb);
}

// onTabMeta subscribes to the "tab:meta" channel: a full refreshed Meta pushed
// after the backend recomputes the expensive MetaForTab fields (git branch,
// image-input capability) in the background.
export function onTabMeta(cb: (event: TabMetaRefreshEvent) => void): () => void {
  const off = hostEvents("tab:meta", (payload?: unknown) => {
    if (payload && typeof payload === "object") cb(payload as TabMetaRefreshEvent);
  });
  return off ?? previewEvents.tabMeta.subscribe(cb);
}

// Synchronous event injection for browser fixtures and tests.
export const __emitMockTerminalOutput = previewEvents.terminalOutput.emit;
export const __emitMockTerminalExit = previewEvents.terminalExit.emit;
export const __emitMockTopicActivation = previewEvents.topic.emit;
export const __emitMockTabMeta = previewEvents.tabMeta.emit;
export const __emitMockUpdater = previewEvents.updater.emit;
