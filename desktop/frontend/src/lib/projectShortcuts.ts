import { projectSessionIdentity, reconcileProjectSessionRows } from "./projectSessionIdentity";
import { projectTreeTopicOpenRequest, topicActivityAt, topicStatus } from "./projectTreeTopic";
import type { ProjectNode, ProjectRuntimeTopic } from "./types";

const priority = ["waiting_confirmation", "awaiting_delivery", "paused", "error"];

/** Runtime overlays can contain waiting sessions outside the loaded page, a
 * collapsed group or the active folder. Never depend on the current DOM. */
export function pendingProjectSessions(tree: ProjectNode[], runtime: ProjectRuntimeTopic[] = []): ProjectNode[] {
  const pending: ProjectNode[] = [];
  function collect(nodes: ProjectNode[]) {
    for (const node of nodes) {
      if (priority.includes(topicStatus(node)) && projectTreeTopicOpenRequest(node)) pending.push(node);
      if (node.children?.length) collect(node.children);
    }
  }
  collect(tree);
  // A detached session can ask for input before the corresponding folder
  // appears (notably in the default workspace). The tree owns all rows
  // for folders it already projects, including lifecycle generation checks.
  if (runtime.length) {
    const hasGlobal = tree.some(row => row.kind === "global_folder");
    const projects = new Set(tree.filter(row => row.kind === "project").map(row => row.root));
    for (const { scope, workspaceRoot, node } of runtime) {
      if (!node.session?.sessionId && !node.sessionPath) continue;
      if (scope === "global" && !hasGlobal) collect([node]);
      if (scope === "project") {
        const root = workspaceRoot || node.root;
        if (root && !projects.has(root)) collect([{ ...node, root }]);
      }
    }
  }
  return reconcileProjectSessionRows(pending).sort((a, b) =>
    priority.indexOf(topicStatus(a)) - priority.indexOf(topicStatus(b))
    || topicActivityAt(b) - topicActivityAt(a)
    || projectSessionIdentity(a).localeCompare(projectSessionIdentity(b)));
}

export function shortcutWorkspace(folders: ProjectNode[], scope?: string, root?: string) {
  return folders.find(node => scope === "global" ? node.kind === "global_folder"
    : scope === "project" && node.kind === "project" && node.root === root) ?? folders[0];
}
