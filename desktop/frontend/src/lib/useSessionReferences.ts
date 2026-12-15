import { useEffect, useMemo, useState } from "react";
import type { ComposerTarget } from "../generated/desktopContract.generated";
import { app } from "./bridge";
import type { SessionMeta } from "./types";

type ReferenceSnapshot = {
  owner: object;
  sessions: SessionMeta[];
  incomplete: boolean;
  failed: boolean;
};

export const REFERENCE_PAGE_SIZE = 50;

// One metadata read per opening. Typing never re-reads the workspace or the
// referenced transcripts, and only the page containing the highlight mounts.
export function useSessionReferences(open: boolean, target: ComposerTarget, query: string) {
  const [attempt, setAttempt] = useState(0);
  const [snapshot, setSnapshot] = useState<ReferenceSnapshot | null>(null);
  const owner = useMemo(() => ({}), [open, target, attempt]);

  useEffect(() => {
    if (!open) {
      setSnapshot(null);
      return;
    }
    const requestID = crypto.randomUUID();
    let pending = true;
    void app.ListSessionReferencesForTarget(target, requestID).then(result => {
      if (!pending) return;
      const sessions = result.sessions.filter(row => row.path && !row.current && !row.deletedAt
        && !row.error && row.turnsState !== "corrupt" && !row.sessionId?.startsWith("desktop-team-")
        && (!target.session?.sessionId || target.session.sessionId !== row.sessionId));
      setSnapshot({ owner, sessions, incomplete: result.incomplete, failed: false });
    }).catch(() => {
      if (pending) setSnapshot({ owner, sessions: [], incomplete: false, failed: true });
    }).finally(() => { pending = false; });
    return () => {
      if (!pending) return;
      pending = false;
      // A late completion (including one racing cancellation) cannot publish.
      void app.CancelSessionReferenceRead(requestID).catch(() => {});
    };
  }, [open, owner, target]);

  const current = open && snapshot?.owner === owner ? snapshot : null;
  const matches = useMemo(() => {
    if (!current) return [];
    const needle = query.trim().toLowerCase();
    return current.sessions.filter(row => !needle ||
      [row.title, row.topicTitle, row.preview].some(field => field?.toLowerCase().includes(needle)))
      .sort((a, b) => (b.lastActivityAt || b.createdAt || 0) - (a.lastActivityAt || a.createdAt || 0));
  }, [current, query]);

  return {
    matches,
    loading: open && !current,
    empty: current?.sessions.length === 0,
    failed: current?.failed || (current?.incomplete && current.sessions.length === 0),
    incomplete: current?.incomplete,
    retry: () => setAttempt(n => n + 1),
  };
}
