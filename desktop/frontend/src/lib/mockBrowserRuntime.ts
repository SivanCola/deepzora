import { previewEvents } from "./browserPreviewEvents";
import { publishMockTranscriptEvent } from "./sessionReaderBridge";
import type { WireEvent } from "./types";
import { desktopHost } from "./desktopHost";

export const notifyMockProjectTreeChanged = previewEvents.tree.emit;
export const emitMockReady = previewEvents.ready.emit;
export const emitUpdater = previewEvents.updater.emit;

export let mockScopedTabId: string | undefined;

export function emit(e: WireEvent) {
  const event = mockScopedTabId && !e.tabId ? { ...e, tabId: mockScopedTabId } : e;
  publishMockTranscriptEvent(event);
  previewEvents.agent.emit(event);
}

export async function withMockTabScope<T>(tabId: string, fn: () => Promise<T>): Promise<T> {
  const previous = mockScopedTabId;
  mockScopedTabId = tabId || previous;
  try {
    return await fn();
  } finally {
    mockScopedTabId = previous;
  }
}

export function delay(ms: number): Promise<void> {
  return new Promise((r) => setTimeout(r, ms));
}

export function baseName(path: string): string {
  return path.replace(/[/\\]+$/, "").split(/[/\\]/).filter(Boolean).pop() ?? path;
}

export function browserPlatformOverride(): "darwin" | "windows" | "linux" | "" {
  if (typeof window === "undefined" || desktopHost().kind !== "none") return "";
  const value = new URLSearchParams(window.location.search).get("platform");
  return value === "darwin" || value === "windows" || value === "linux" ? value : "";
}

export function browserPreviewBashSandboxMode(): "enforce" | "off" {
  return browserPlatformOverride() === "windows" ? "off" : "enforce";
}

export function browserPreviewEffectiveShell(prefer = "auto"): "bash" | "git-bash" | "powershell" | "pwsh" {
  const normalized = prefer.trim().toLowerCase();
  if (normalized === "powershell" || normalized === "pwsh") return normalized;
  return browserPlatformOverride() === "windows" ? (normalized === "bash" ? "git-bash" : "pwsh") : "bash";
}

export function mockScenario(): "demo" | "fresh" | "running" | "guidance" | "recovery" | "sandbox_escape" | "notice" | "deepseek_upgrade" | "bench" {
  if (typeof window === "undefined") return "demo";
  const value = new URLSearchParams(window.location.search).get("mock")?.trim().toLowerCase();
  if (value === "fresh" || value === "empty" || value === "first-run") return "fresh";
  if (typeof import.meta.env !== "undefined" && import.meta.env.DEV && (value === "recovery" || value === "inbox-recovery")) return "recovery"; if (value === "guidance" || value === "guide" || value === "steer") return "guidance";
  if (value === "running" || value === "busy" || value === "streaming") return "running";
  if (value === "sandbox_escape" || value === "sandbox-escape" || value === "sandboxescape") return "sandbox_escape";
  if (value === "notice" || value === "notices" || value === "notice-preview") return "notice";
  if (value === "deepseek_upgrade" || value === "deepseek-upgrade") return "deepseek_upgrade";
  if (value === "bench" || value === "benchmark" || value === "perf") return "bench";
  return "demo";
}
