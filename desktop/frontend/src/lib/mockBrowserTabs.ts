import type { AppBindings } from "./bridge";
import { previewEvents } from "./browserPreviewEvents";
import type { SessionMutationResult, SessionSelector } from "../generated/desktopContract.generated";
import { t } from "./i18n";
import { makeMockWorktreeMergeBindings } from "./worktreeMergeMock";
import { normalizeMode, normalizeToolApprovalMode } from "./types";
import { makeMockProjectTreeOrganizationBindings } from "./mockProjectTreeOrganization";
import { mockAIRenameSession, mockSessionTitleTarget } from "./mockSessionTitle";
import { sessionTitleTarget } from "./sessionTitleOperation";
import type { TopicActivationRequest, TopicActivationTicket, ProjectNode, TabMeta, TerminalSessionView } from "./types";
import { notifyMockProjectTreeChanged } from "./mockBrowserRuntime";
import type { BrowserWorkspace } from "./mockBrowserWorkspace";
import { mockTopicIdentity } from "./browserMockInteractionIdentity";

export function makeMockTabs(workspace: BrowserWorkspace) {
  const {
    settings, ensureMockGlobalFolder, mockProjectTree, findMockTopic, projectChildren,
    mockTopicRunsInScenario, mockInteractions, restoreMockPrunedTab, topicLabel,
    mockModelLabel, navigation, pruneMockTabsTo, setMockActiveTab, queueMockTopicRuntime,
    setMockProjectPinned, deleteMockTopic, setMockTopicPinned,
  } = workspace;
  const GLOBAL_PROJECT_ORDER_KEY = "__global__";
  let mockPendingTopicActivation: { requestId: string; tabId: string } | undefined;
  let mockTopicActivationCounter = 0;
  let mockTerminalSessions: TerminalSessionView[] = [];
  const mockTerminalOutput = new Map<string, string>();
  const mockTerminalTabIDs = new Map<string, string>();
  const mockTerminalBytes = (text: string): string => {
    if (typeof btoa === "function") return btoa(unescape(encodeURIComponent(text)));
    return "";
  };
  return {
    // Tab management mocks.
    async ListTabs() {
      return workspace.tabs.map((tab) => ({ ...tab, ...mockInteractions.turnIdentity(tab.id) }));
    },
    async OpenProjectTab(workspaceRoot: string, _topicID: string) {
      const existing = workspace.tabs.find((tab) => tab.scope === "project" && tab.workspaceRoot === workspaceRoot && tab.topicId === _topicID);
      if (existing) {
        const active = { ...existing, active: true, running: mockTopicRunsInScenario(_topicID) };
        workspace.tabs = workspace.tabs.map((tab) => (tab.id === existing.id ? active : { ...tab, active: false }));
        return { ...active };
      }
      const pruned = restoreMockPrunedTab("project", workspaceRoot, _topicID);
      if (pruned) {
        const restored = { ...pruned, active: true, running: mockTopicRunsInScenario(_topicID) };
        workspace.tabs = [...workspace.tabs.map((item) => ({ ...item, active: false })), restored];
        return { ...restored };
      }
      const defaultToolApprovalMode = normalizeToolApprovalMode(settings.defaultToolApprovalMode);
      const tab: TabMeta = {
        id: "tab_" + Date.now(),
        scope: "project",
        workspaceRoot,
        workspaceName: workspaceRoot.split("/").filter(Boolean).pop() ?? workspaceRoot,
        workspacePath: workspaceRoot,
        gitBranch: "main",
        topicId: _topicID,
        topicTitle: topicLabel(_topicID, t("mock.newSession")),
        ...mockTopicIdentity(_topicID),
        projectColor: mockProjectTree.find((node) => node.root === workspaceRoot)?.projectColor,
        label: mockModelLabel(settings.defaultModel),
        ready: true,
        running: mockTopicRunsInScenario(_topicID),
        mode: normalizeMode("normal"),
        collaborationMode: "normal",
        toolApprovalMode: defaultToolApprovalMode,
        active: true,
        cwd: workspaceRoot,
      };
      workspace.tabs = [...workspace.tabs.map((item) => ({ ...item, active: false })), tab];
      return { ...tab };
    },
    async IsolatedWorktreeAvailability(workspaceRoot: string) {
      return workspaceRoot
        ? { available: true, repoRoot: workspaceRoot, branch: "main", sourceDirty: false }
        : { available: false, reason: "project folder is required" };
    },
    async CreateIsolatedWorktree(workspaceRoot: string) {
      if (!workspaceRoot) throw new Error("project folder is required");
      const suffix = Date.now().toString(36);
      const isolatedRoot = `/mock/deepzora-worktrees/${suffix}/${workspaceRoot.split("/").filter(Boolean).pop() ?? "project"}`;
      const topicID = `topic_worktree_${suffix}`;
      const tab = await this.OpenProjectTab(isolatedRoot, topicID);
      tab.isolatedWorktree = true;
      tab.gitBranch = `deepzora/isolated-${suffix}`;
      workspace.tabs = workspace.tabs.map((candidate) => candidate.id === tab.id ? { ...tab } : candidate);
      return {
        workspaceRoot: isolatedRoot,
        worktreeRoot: isolatedRoot,
        sourceRoot: workspaceRoot,
        branch: tab.gitBranch,
        sourceDirty: false,
        tab,
      };
    },
    ...makeMockWorktreeMergeBindings(() => workspace.tabs, (next) => { workspace.tabs = next; }),
    async StartTopicActivation(req: TopicActivationRequest): Promise<TopicActivationTicket> {
      // Publish identity first; terminal runtime events arrive asynchronously.
      const tab = req.sessionPath
        ? await navigation.openTopicSession(req.scope, req.workspaceRoot, req.topicId, req.sessionPath)
        : req.scope === "project"
          ? await this.OpenProjectTab(req.workspaceRoot, req.topicId)
          : await navigation.openGlobalSession(req.topicId);
      pruneMockTabsTo(tab.id);
      const requestId = req.requestId?.trim() || `mock-act-${++mockTopicActivationCounter}`;
      const previous = mockPendingTopicActivation;
      mockPendingTopicActivation = { requestId, tabId: tab.id };
      if (previous && previous.requestId !== requestId) {
        previewEvents.topic.emit({ requestId: previous.requestId, tabId: previous.tabId, phase: "cancelled" });
      }
      previewEvents.topic.emit({ requestId, tabId: tab.id, phase: "starting" });
      const meta = { ...workspace.tabs[0] };
      window.setTimeout(() => {
        if (mockPendingTopicActivation?.requestId !== requestId) return;
        mockPendingTopicActivation = undefined;
        previewEvents.topic.emit({ requestId, tabId: tab.id, phase: "ready" });
      }, 0);
      return { requestId, tabId: tab.id, meta };
    },
    async EnsureBlankSurface(scope: string, workspaceRoot: string) {
      const tab = await navigation.ensureBlankSession(scope, workspaceRoot);
      pruneMockTabsTo(tab.id);
      return { ...workspace.tabs[0] };
    },
    async SetActiveTab(_tabID: string) {
      const tab = workspace.tabs.find((item) => item.id === _tabID);
      if (!tab) throw new Error(`tab ${_tabID} not found`);
      setMockActiveTab(_tabID);
      queueMockTopicRuntime(tab);
    },
    async ReorderTabs(_tabIDs: string[]) {
      const byId = new Map(workspace.tabs.map((tab) => [tab.id, tab]));
      const ordered = _tabIDs.map((id) => byId.get(id)).filter((tab): tab is TabMeta => Boolean(tab));
      if (ordered.length === workspace.tabs.length) workspace.tabs = ordered;
    },
    async CloseTab(_tabID: string) {
      if (workspace.tabs.length <= 1) return;
      const terminalIDs = mockTerminalSessions
        .filter((session) => mockTerminalTabIDs.get(session.id) === _tabID)
        .map((session) => session.id);
      mockTerminalSessions = mockTerminalSessions.filter((session) => !terminalIDs.includes(session.id));
      terminalIDs.forEach((id) => {
        mockTerminalOutput.delete(id);
        mockTerminalTabIDs.delete(id);
        previewEvents.terminalExit.emit({ id, exitCode: 0, removed: true });
      });
      const wasActive = workspace.tabs.some((tab) => tab.id === _tabID && tab.active);
      workspace.tabs = workspace.tabs.filter((tab) => tab.id !== _tabID);
      if (wasActive && workspace.tabs.length > 0 && !workspace.tabs.some((tab) => tab.active)) {
        workspace.tabs[workspace.tabs.length - 1] = { ...workspace.tabs[workspace.tabs.length - 1], active: true };
      }
    },
    async TerminalWorkspaceForTab(tabID: string) {
      const tab = workspace.tabs.find((candidate) => candidate.id === tabID) ?? workspace.tabs.find((candidate) => candidate.active);
      const sessions = tab ? mockTerminalSessions.filter((session) => mockTerminalTabIDs.get(session.id) === tab.id) : [];
      return {
        available: true,
        readOnly: Boolean(tab?.readOnly),
        sessions: sessions.map((session) => ({ ...session })),
        shells: [
          { id: "default", label: "Default shell" },
          { id: "bash", label: "bash" },
          { id: "zsh", label: "zsh" },
        ],
      };
    },
    async TerminalOutputForTab(tabID: string, sessionID: string) {
      if (mockTerminalTabIDs.get(sessionID) !== tabID) return "";
      return mockTerminalOutput.get(sessionID) ?? "";
    },
    async CreateTerminalForTab(tabID: string, relativePath: string, shellID: string) {
      const tab = workspace.tabs.find((candidate) => candidate.id === tabID) ?? workspace.tabs.find((candidate) => candidate.active);
      if (tab?.readOnly) throw new Error("channel session is read-only");
      const id = `term-mock-${Date.now()}-${Math.random().toString(16).slice(2)}`;
      const session: TerminalSessionView = {
        id,
        title: shellID || "Default shell",
        shell: shellID || "default",
        cwd: `${tab?.cwd || workspace.cwd}/${relativePath || "."}`.replace(/\/\.\/?$/, ""),
        createdAt: Date.now(),
        running: true,
      };
      mockTerminalSessions = [...mockTerminalSessions, session];
      mockTerminalOutput.set(id, "Deepzora terminal ready\r\n");
      mockTerminalTabIDs.set(id, tabID);
      window.setTimeout(() => previewEvents.terminalOutput.emit({ id, data: mockTerminalBytes("Deepzora terminal ready\r\n") }), 0);
      return { ...session };
    },
    async WriteTerminalForTab(_tabID: string, sessionID: string, data: string) {
      const session = mockTerminalSessions.find((candidate) => candidate.id === sessionID);
      if (!session?.running) throw new Error("terminal session has exited");
      mockTerminalOutput.set(sessionID, `${mockTerminalOutput.get(sessionID) ?? ""}${data}`);
      window.setTimeout(() => previewEvents.terminalOutput.emit({ id: sessionID, data: mockTerminalBytes(data) }), 0);
    },
    async ResizeTerminalForTab() { },
    async CloseTerminalForTab(_tabID: string, sessionID: string) {
      mockTerminalSessions = mockTerminalSessions.filter((session) => session.id !== sessionID);
      mockTerminalOutput.delete(sessionID);
      mockTerminalTabIDs.delete(sessionID);
      previewEvents.terminalExit.emit({ id: sessionID, exitCode: 0, removed: true });
    },
    async RenameTerminalForTab(_tabID: string, sessionID: string, title: string) {
      mockTerminalSessions = mockTerminalSessions.map((session) => session.id === sessionID ? { ...session, title } : session);
    },

    async RenameProject(workspaceRoot: string, title: string) {
      const node = workspaceRoot
        ? mockProjectTree.find((item) => item.root === workspaceRoot)
        : mockProjectTree.find((item) => item.kind === "global_folder");
      if (node) node.label = title.trim() || (node.kind === "global_folder" ? "Global" : node.label);
    },
    async SetProjectColor(workspaceRoot: string, color: string) {
      const node = workspaceRoot
        ? mockProjectTree.find((item) => item.root === workspaceRoot)
        : mockProjectTree.find((item) => item.kind === "global_folder");
      if (!node) return;
      node.projectColor = color || undefined;
      for (const child of projectChildren(node)) child.projectColor = node.projectColor;
      workspace.tabs = workspace.tabs.map((tab) =>
        (workspaceRoot ? tab.workspaceRoot === workspaceRoot : tab.scope === "global")
          ? { ...tab, projectColor: node.projectColor }
          : tab,
      );
    },
    async SetProjectPinned(workspaceRoot: string, pinned: boolean) {
      setMockProjectPinned(workspaceRoot, pinned);
    },
    async ReorderProjects(workspaceRoots: string[]) {
      const projects = mockProjectTree.filter((node) => node.kind === "project");
      const globals = mockProjectTree.filter((node) => node.kind === "global_folder");
      if (!workspaceRoots.includes(GLOBAL_PROJECT_ORDER_KEY)) {
        if (workspaceRoots.length !== projects.length) return;
        const byRoot = new Map(projects.map((node) => [node.root, node]));
        const ordered = workspaceRoots.map((root) => byRoot.get(root)).filter((node): node is ProjectNode => Boolean(node));
        if (ordered.length !== projects.length) return;
        mockProjectTree.splice(0, mockProjectTree.length, ...globals, ...ordered);
        return;
      }
      const byKey = new Map<string, ProjectNode>();
      for (const node of projects) {
        if (node.root) byKey.set(node.root, node);
      }
      for (const node of globals) byKey.set(GLOBAL_PROJECT_ORDER_KEY, node);
      const seen = new Set<string>();
      const ordered: ProjectNode[] = [];
      for (const key of workspaceRoots) {
        if (seen.has(key)) return;
        const node = byKey.get(key);
        if (!node) return;
        seen.add(key);
        ordered.push(node);
      }
      if (ordered.length !== projects.length + globals.length) return;
      mockProjectTree.splice(0, mockProjectTree.length, ...ordered);
    },
    async CreateTopic(_scope: string, _workspaceRoot: string, title: string) {
      const now = Date.now();
      const id = "topic_" + crypto.randomUUID();
      const topicTitle = title.trim() || t("mock.newSession");
      const parent = _scope === "global"
        ? ensureMockGlobalFolder()
        : mockProjectTree.find((node) => node.root === _workspaceRoot);
      if (parent) {
        const global = parent.kind === "global_folder";
        parent.children = [{
          key: parent.kind === "global_folder" ? "global_topic_" + id : "topic_" + id,
          kind: global ? "global_topic" : "topic",
          label: topicTitle,
          root: parent.root,
          topicId: id,
          session: { hostId: "local", sessionId: id },
          projectColor: parent.projectColor,
          createdAt: now,
        }, ...projectChildren(parent)];
      }
      return { id, title: topicTitle, createdAt: now };
    },
    async RenameTopic(topicID: string, title: string) {
      const topic = findMockTopic(topicID);
      const nextTitle = title.trim();
      if (!topic || !nextTitle) return;
      const activePrefix = topic.label?.startsWith("● ") ? "● " : "";
      topic.label = `${activePrefix}${nextTitle}`;
      workspace.tabs = workspace.tabs.map((tab) =>
        tab.topicId === topicID ? { ...tab, topicTitle: nextTitle } : tab,
      );
    },
    async AIRenameSessionTarget(selector: SessionSelector): Promise<SessionMutationResult> {
      const node = mockSessionTitleTarget(mockProjectTree, selector);
      const title = mockAIRenameSession(node);
      if (node?.topicId && title) {
        workspace.tabs = workspace.tabs.map((tab) => tab.topicId === node.topicId ? { ...tab, topicTitle: title } : tab);
        notifyMockProjectTreeChanged();
      }
      return { targetKey: sessionTitleTarget(node ?? { key: "", kind: "topic", label: "" }), operationId: `mock-title-${Date.now()}`, committed: true, title, lifecycleGeneration: 1 };
    },
    async RenameSessionTarget(selector: SessionSelector, title: string): Promise<SessionMutationResult> {
      const node = mockSessionTitleTarget(mockProjectTree, selector);
      const nextTitle = title.trim();
      if (node && nextTitle) {
        const activePrefix = node.label?.startsWith("● ") ? "● " : "";
        node.label = `${activePrefix}${nextTitle}`;
        workspace.tabs = workspace.tabs.map((tab) => tab.topicId === node.topicId ? { ...tab, topicTitle: nextTitle } : tab);
        notifyMockProjectTreeChanged();
      }
      return { targetKey: node ? sessionTitleTarget(node) : "", operationId: `mock-title-${Date.now()}`, committed: Boolean(node), title: nextTitle, lifecycleGeneration: 1 };
    },
    async TrashTopic(topicID: string) {
      deleteMockTopic(topicID);
    },
    async SetTopicPinned(topicID: string, pinned: boolean) {
      setMockTopicPinned(topicID, pinned);
    },
    ...makeMockProjectTreeOrganizationBindings(mockProjectTree),
    async SaveWindowState(_state) {
      // no-op in browser dev — no real window geometry to persist
    },
  } satisfies Partial<AppBindings> & ThisType<AppBindings>;
}
