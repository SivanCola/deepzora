import type { TabMeta, WireEvent } from "./types";

type MockTurnIdentity = { turnId: string; runtimeEpoch: string };

// Tabs, sidebar rows and turn events must identify the same formal session.
// An unbound first-launch surface has neither a topic nor an editable session.
export function mockTopicIdentity(topicId?: string, path?: string) {
  const sessionId = path?.startsWith("session-id:") ? path.slice("session-id:".length)
    : topicId?.replace(/[^a-zA-Z0-9._-]/g, "-");
  if (!sessionId) return {};
  return { sessionId, session: { hostId: "local", sessionId }, sessionPath: path || `session-id:${sessionId}`, sessionGeneration: 1 };
}

export function withMockSessionIdentity(tab: TabMeta | undefined): TabMeta | undefined {
  if (!tab) return undefined;
  const sessionId = tab.session?.sessionId || tab.sessionId || mockTopicIdentity(tab.topicId, tab.sessionPath).sessionId;
  if (!sessionId) return tab;
  return {
    ...tab,
    sessionId,
    session: tab.session ?? { hostId: "local", sessionId },
    sessionGeneration: tab.sessionGeneration ?? 1,
  };
}

export function mockSessionMeta(tab: TabMeta | undefined) {
  const identified = withMockSessionIdentity(tab);
  return {
    sessionPath: identified?.sessionPath,
    sessionId: identified?.sessionId,
    session: identified?.session,
    sessionGeneration: identified?.sessionGeneration,
  };
}

export function createBrowserMockInteractionIdentity(input: {
  emit: (event: WireEvent) => void;
  currentTabId: () => string | undefined;
  setRunning: (tabId: string | undefined, running: boolean) => void;
}) {
  let sequence = 0;
  const turns = new Map<string, MockTurnIdentity>();
  const current = (): MockTurnIdentity | undefined => {
    const tabId = input.currentTabId();
    return tabId ? turns.get(tabId) : undefined;
  };
  return {
    turnIdentity(tabId: string): MockTurnIdentity | undefined {
      const identity = turns.get(tabId);
      return identity && { ...identity };
    },
    emitPrompt(event: WireEvent) {
      input.emit({ ...current(), ...event });
    },
    turnStarted(submissionId?: string) {
      const tabId = input.currentTabId();
      const identity = { turnId: `mock-turn-${++sequence}`, runtimeEpoch: `mock-runtime:${tabId ?? "active"}` };
      if (tabId) turns.set(tabId, identity);
      input.setRunning(tabId, true);
      input.emit({ kind: "turn_started", submissionId, ...identity });
    },
    turnDone(submissionId?: string) {
      const tabId = input.currentTabId();
      const identity = current();
      input.setRunning(tabId, false);
      input.emit({ kind: "turn_done", submissionId, ...identity });
      if (tabId) turns.delete(tabId);
    },
  };
}
