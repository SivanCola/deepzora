import type { InboxQueueEdit } from "./inboxQueueCommands";
import type { InboxTarget } from "./pendingFollowup";

export type QueueEditDraft = InboxQueueEdit & { target: InboxTarget; value: string; reason?: string };
export type QueueDraftState = { edit?: QueueEditDraft; recovered: QueueEditDraft[] };
const empty: QueueDraftState = { recovered: [] };
const states = new Map<string, QueueDraftState>();
const listeners = new Set<() => void>();
const storageKey = (scope: string) => `deepzora.inbox-edit.v1:${scope}`;

function matchesSession(scope: string, pendingKey: string): boolean {
  try {
    const parts: unknown = JSON.parse(scope);
    return Array.isArray(parts) && parts.length === 2 && parts[1] === pendingKey;
  } catch { return false; }
}

// Separate from the main composer draft: switching tasks or closing the edit
// view cannot overwrite either piece of user input. No requests are replayed.
export const inboxQueueDrafts = {
  subscribe(fn: () => void) { listeners.add(fn); return () => { listeners.delete(fn); }; },
  get(scope: string): QueueDraftState {
    if (!scope) return empty;
    if (!states.has(scope)) {
      let state = empty;
      try {
        const parsed = JSON.parse(sessionStorage.getItem(storageKey(scope)) || "null");
        if (parsed && Array.isArray(parsed.recovered) && (!parsed.edit || (typeof parsed.edit.value === "string" && parsed.edit.target))) state = parsed;
      } catch { /* The in-memory draft remains available when storage is disabled. */ }
      states.set(scope, state);
    }
    return states.get(scope)!;
  },
  set(scope: string, state: QueueDraftState) {
    if (!scope) return;
    states.set(scope, state);
    try { sessionStorage.setItem(storageKey(scope), JSON.stringify(state)); } catch { /* Keep the live draft. */ }
    listeners.forEach(fn => fn());
  },
  purge(pendingKey: string) {
    if (!pendingKey) return;
    let changed = false;
    for (const scope of states.keys()) {
      if (matchesSession(scope, pendingKey)) {
        states.delete(scope);
        changed = true;
      }
    }
    // Closed tabs may still have an edit in sessionStorage. Match the
    // canonical key in the scope tuple, never a substring of the text.
    const prefix = storageKey("");
    try {
      for (let i = sessionStorage.length - 1; i >= 0; i--) {
        const key = sessionStorage.key(i);
        if (key?.startsWith(prefix) && matchesSession(key.slice(prefix.length), pendingKey)) {
          sessionStorage.removeItem(key);
        }
      }
    } catch { /* Storage is unavailable in some hosts. */ }
    if (changed) listeners.forEach(fn => fn());
  },
};
