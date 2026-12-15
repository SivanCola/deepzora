import { asArray } from "./array";
import { desktopHost } from "./desktopHost";
import type { ProjectTreeChangedV2 } from "./types";

export function onProjectTreeChangedV2(cb: (event: ProjectTreeChangedV2) => void): () => void {
  const host = desktopHost();
  if (host.kind !== "none") {
    return host.events.on("project-tree:changed-v2", (payload?: unknown) => {
      if (!payload || typeof payload !== "object") return;
      const event = payload as Partial<ProjectTreeChangedV2>;
      cb({
        revision: typeof event.revision === "number" ? event.revision : 0,
        roots: asArray(event.roots).filter((root): root is string => typeof root === "string"),
        reason: typeof event.reason === "string" ? event.reason : "changed",
      });
    });
  }
  return () => {};
}
