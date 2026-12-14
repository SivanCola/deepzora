import { useCallback, useEffect, useRef } from "react";
import { projectSessionExcluded } from "../lib/projectSessionIdentity";
import {
  projectTreeShouldSuppressOpenForRename, projectTreeTopicOpenRequest,
  type ProjectTreePendingTopicOpen, type ProjectTreeTopicClickTarget,
} from "../lib/projectTreeTopic";
import { useToast } from "../lib/toast";
import type { ProjectNode } from "../lib/types";
import type { ProjectTreeProps } from "./ProjectTreeProps";

/** Tree rows defer a pointer click to allow double-click rename. Keyboard
 * activation and shortcuts open immediately, superseding any queued click. */
export function useProjectSessionOpening(
  onOpenTopic: ProjectTreeProps["onOpenTopic"],
  markNodeRead: (node: ProjectNode) => void,
  excluded: () => ReadonlySet<string>,
) {
  const pending = useRef<ProjectTreePendingTopicOpen | null>(null);
  const { showToast } = useToast();
  const cancel = useCallback(() => {
    if (pending.current === null) return;
    clearTimeout(pending.current.timer);
    pending.current = null;
  }, []);

  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      if (!pending.current) return;
      const target = event.target instanceof Element ? event.target.closest<HTMLElement>("[data-topic-open-key]") : null;
      if (target?.dataset.topicOpenKey !== pending.current.rowKey) cancel();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.metaKey || event.ctrlKey || event.key === "Escape") cancel();
    };
    document.addEventListener("click", onClick, true);
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("click", onClick, true);
      document.removeEventListener("keydown", onKeyDown, true);
      cancel();
    };
  }, [cancel]);

  const open = async (node: ProjectNode) => {
    cancel();
    const request = projectTreeTopicOpenRequest(node);
    if (!request || projectSessionExcluded(node, excluded())) return;
    try {
      await onOpenTopic(request.scope, request.workspaceRoot, request.topicId, request.sessionPath);
      markNodeRead(node);
    } catch (error) {
      showToast(String(error), "error");
    }
  };

  const schedule = (node: ProjectNode, next: ProjectTreeTopicClickTarget) => {
    const previous = pending.current;
    cancel();
    if (projectTreeShouldSuppressOpenForRename(previous, next)) return;
    const timer = setTimeout(() => {
      if (pending.current?.timer === timer) void open(node);
    }, 200);
    pending.current = { ...next, timer };
  };

  return { open, schedule, cancel };
}
