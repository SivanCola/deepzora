import { useCallback, useRef, useState } from "react";
import { app } from "./bridge";
import type { ProjectTopicPageRequest } from "./sessionCatalogTypes";
import { releaseReadSnapshot } from "./readSnapshot";
import { invalidateProjectTreeTopicLoads } from "./projectTreeTopic";
import {
  createProjectTreeRequestLimiter,
  projectTreeRuntimeWindowLimits,
  resetProjectTreeRuntimeWindowLimits,
  type ProjectTreeListPageState,
} from "./projectTreeWindow";

export function useProjectTreeListRuntime() {
  const topicRevisionRef = useRef<Record<string, number>>({});
  const topicCompletePageRef = useRef<Record<string, { signature: string; revision: number }>>({});
  const [topicPageState, setTopicPageState] = useState<Record<string, ProjectTreeListPageState>>({});
  const topicPageStateRef = useRef(topicPageState);
  const updateTopicPageState = useCallback((key: string, next: ProjectTreeListPageState) => {
    // Publish synchronously so sibling effects see the same request/cache state
    // before React commits the corresponding render.
    const updated = { ...topicPageStateRef.current, [key]: { ...next, refreshing: Boolean(next.loading && next.refreshing) } };
    topicPageStateRef.current = updated;
    setTopicPageState(updated);
  }, []);

  const [topicWindowLimits, setTopicWindowLimits] = useState<Record<string, number>>(projectTreeRuntimeWindowLimits);
  const topicWindowLimitsRef = useRef(topicWindowLimits);
  topicWindowLimitsRef.current = topicWindowLimits;
  const resetTopicWindowLimits = useCallback((projectKey?: string) => {
    resetProjectTreeRuntimeWindowLimits(projectKey);
    setTopicWindowLimits((current) => {
      const prefix = projectKey ? `${projectKey}\u001f` : "";
      const next = projectKey
        ? Object.fromEntries(Object.entries(current).filter(([key]) => !key.startsWith(prefix)))
        : {};
      if (Object.keys(next).length === Object.keys(current).length) return current;
      topicWindowLimitsRef.current = next;
      return next;
    });
  }, []);

  const topicLoadSeqRef = useRef<Record<string, number>>({});
  const topicLoadPendingRef = useRef<Record<string, number>>({});
  const topicRequestLimiterRef = useRef(createProjectTreeRequestLimiter(4));
  const topicLoadErrorRef = useRef<Record<string, string>>({});
  const activeReads = useRef(new Map<string, string>());
  const cancelTopicRead = useCallback((key: string) => {
    const id = activeReads.current.get(key);
    if (!id) return;
    activeReads.current.delete(key);
    void app.CancelSessionListRead?.(id).catch(() => {});
  }, []);
  const readTopicPage = useCallback(async (key: string, sequence: number, request: ProjectTopicPageRequest) => {
    // A window can require several backend pages or retry a stale cursor.
    // Do not start another RPC after this list has been retired.
    if (topicLoadSeqRef.current[key] !== sequence) throw new Error("Obsolete project topic request");
    const requestId = crypto.randomUUID();
    activeReads.current.set(key, requestId);
    try {
      return await app.ListProjectTopics({ ...request, requestId });
    } finally {
      if (activeReads.current.get(key) === requestId) activeReads.current.delete(key);
    }
  }, []);

  const invalidateLists = useCallback((projectKey?: string, dropSearch = false) => {
    const prefix = projectKey === undefined ? "" : `${projectKey}\u001f`;
    if (projectKey === undefined) {
      for (const key of Object.keys(topicLoadSeqRef.current)) topicLoadSeqRef.current[key]++;
    } else {
      invalidateProjectTreeTopicLoads(topicLoadSeqRef.current, [projectKey]);
    }
    for (const key of activeReads.current.keys()) if (key.startsWith(prefix)) cancelTopicRead(key);
    for (const records of [topicLoadPendingRef.current, topicRevisionRef.current, topicCompletePageRef.current, topicLoadErrorRef.current]) {
      for (const key of Object.keys(records)) if (key.startsWith(prefix)) delete records[key];
    }
    const next = { ...topicPageStateRef.current };
    for (const [key, state] of Object.entries(next)) {
      if (!key.startsWith(prefix)) continue;
      releaseReadSnapshot(state.snapshotId);
      if (dropSearch && key.endsWith("\u001fsearch")) delete next[key];
      else next[key] = { itemKeys: state.itemKeys, loading: false, initialized: false };
    }
    topicPageStateRef.current = next;
    setTopicPageState(next);
  }, [cancelTopicRead]);
  const invalidateProjectTopicLists = useCallback((projectKey: string) => invalidateLists(projectKey), [invalidateLists]);
  const invalidateAllTopicLists = useCallback((dropSearch: boolean) => invalidateLists(undefined, dropSearch), [invalidateLists]);
  const retirePendingProject = useCallback((projectKey: string) => {
    const prefix = `${projectKey}\u001f`;
    if (Object.keys(topicLoadPendingRef.current).some(key => key.startsWith(prefix))) {
      invalidateProjectTopicLists(projectKey);
    }
  }, [invalidateProjectTopicLists]);

  return {
    readTopicPage,
    cancelTopicRead,
    retirePendingProject,
    topicRevisionRef,
    topicCompletePageRef,
    topicPageState,
    setTopicPageState,
    topicPageStateRef,
    updateTopicPageState,
    topicWindowLimits,
    setTopicWindowLimits,
    topicWindowLimitsRef,
    resetTopicWindowLimits,
    topicLoadSeqRef,
    topicLoadPendingRef,
    topicRequestLimiterRef,
    topicLoadErrorRef,
    invalidateProjectTopicLists,
    invalidateAllTopicLists,
  };
}
