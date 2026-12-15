import { inboxQueueDrafts } from "./inboxQueueDrafts";
import { followupSessionKey, pendingFollowups } from "./pendingFollowup";
import type { SessionRef } from "./sessionRef";

// Module-level caches subscribe only when loaded. A delete notification
// should never mount a composer or load an old conversation to clean it up.
const listeners = new Set<(ref: SessionRef) => void>();

export function onLocalSessionPurged(listener: (ref: SessionRef) => void) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

export function forgetPurgedSession(ref: SessionRef) {
  if (ref.hostId !== "local" || !ref.sessionId) return;
  const pendingKey = followupSessionKey(`session-id:${ref.sessionId}`);
  const request = pendingFollowups.get(pendingKey);
  if (request) pendingFollowups.clear(pendingKey, request);
  inboxQueueDrafts.purge(pendingKey);
  listeners.forEach(fn => fn(ref));
}

export function handleSessionDeleted(payload: unknown) {
  if (!payload || typeof payload !== "object" || !("targetKey" in payload)) return;
  const { targetKey } = payload;
  const prefix = "ref:local:";
  if (typeof targetKey === "string" && targetKey.startsWith(prefix)) {
    forgetPurgedSession({ hostId: "local", sessionId: targetKey.slice(prefix.length) });
  }
}
