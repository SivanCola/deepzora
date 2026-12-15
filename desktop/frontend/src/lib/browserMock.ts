// Dynamically loaded by hostless browser previews and mock tests. The
// command table and all feature owners share one workspace per module.
import type { AppBindings } from "./bridge";
import { EVENT_CHANNEL } from "./bridgeEvents";
import { previewEvents } from "./browserPreviewEvents";
import { makeMockBotChannels } from "./botChannels";
import { makeMockSessionExportBindings } from "./sessionExportBridge";
import type { AttachmentBindings } from "./attachmentBindings";
import { makeMockSessionLifecycleBindings } from "./sessionLifecycleBindings";
import { makeMockTeamBindings } from "./teamMock";
import { makeMockAgentPresetBindings } from "./agentPresetMock";
import type {
  HistoryWindowPage,
  HistoryWindowRequest,
  MessageFieldPage,
  MessageHistoryPage,
  MessageLocation,
  Ref as SessionContentRef,
  SearchHistoryPage,
  SessionCreationResult,
  SessionHistoryContentChunk,
  SessionMutationResult,
  SessionRef,
  SessionSelector,
} from "../generated/desktopContract.generated";
import { makeMockSessionCatalogBindings } from "./mockSessionCatalog";
import { makeMockHistoryCatalogBindings } from "./historyCatalogBridge";
import { makeMockBlankProjectBindings } from "./blankProjectBridge";
import { t } from "./i18n";
import { makeMockForkBindings } from "./mockForkWorktree";
import { normalizeCollaborationMode, normalizeToolApprovalMode } from "./types";
import { mockSessionTitleTarget } from "./mockSessionTitle";
import { sessionTitleTarget } from "./sessionTitleOperation";
import { mockHistoryContentField, mockHistorySlice } from "./bridgeHistoryFixtures";
import { mockSessionMeta, withMockSessionIdentity } from "./browserMockInteractionIdentity";
import { makeMockSessionReaderBindings } from "./sessionReaderBridge";
import type {
  UsageStatsRange,
  HistoryContentChunk,
  HistoryContentRef,
  HistorySliceRequest,
  PromptHistoryEntry,
} from "./types";
import { makeLazySessionUIMock } from "./sessionUIBindings";
import { notifyMockProjectTreeChanged, emitMockReady, delay, baseName, browserPlatformOverride } from "./mockBrowserRuntime";
import { makeMockTurns } from "./mockBrowserTurns";
import { makeMockCapabilities } from "./mockBrowserCapabilities";
import { makeMockFiles } from "./mockBrowserFiles";
import { makeMockSettings } from "./mockBrowserSettings";
import { makeMockTabs } from "./mockBrowserTabs";
import { createBrowserWorkspace } from "./mockBrowserWorkspace";

type LazyMockAttachmentCommand = keyof AttachmentBindings
  | "SavePastedImage"
  | "SavePastedImageForComposerTarget"
  | "SaveClipboardImage"
  | "SaveClipboardImageForComposerTarget"
  | "SavePastedFile"
  | "SavePastedFileForComposerTarget"
  | "AttachDropped"
  | "AttachDroppedForComposerTarget"
  | "AttachmentDataURL"
  | "AttachmentDataURLForComposerTarget";
export type MockAppBindings = Omit<AppBindings, LazyMockAttachmentCommand>;

let mockSingleton: AppBindings | undefined;

export async function invokeBrowserMock(method: string, args: unknown[]): Promise<unknown> {
  const target = mockSingleton ??= makeMockApp() as AppBindings;
  const command = Reflect.get(target, method);
  if (typeof command === "function") return Reflect.apply(command, target, args);
  if (method.includes("Inbox")) throw new Error(`Unsupported preview command: ${method}`);
  return import("./attachmentBindings").then(module =>
    module.callMockAttachment(target, method as keyof AttachmentBindings, args));
}

function makeMockApp(): MockAppBindings {
  const workspace = createBrowserWorkspace(() => mockApi);
  const {
    globalWorkspaceRoot, settings, ensureMockGlobalFolder, mockProjectTree, cloneProjectTree,
    mockTopicIsBlank, findMockTopic, mockWorkspaceSnapshot, mockArchivedSessionIDs,
    mockPurgedSessionIDs, mockProjectTreeForDisplay, mockWorkspaceID, projectChildren,
    mockSessionIDForNode, mockTopicRunsInScenario, mockHistoryPage, readMockHistory, benchMock,
    benchFixturesPromise, sessions, trashedSessions, mockSwitchWorkspace,
  } = workspace;
  const mockTeamSessionAgents = new Map<string, string>();
  const mockApi: MockAppBindings = {
    ...({} as AttachmentBindings), ...makeMockBotChannels(async () => { const team = await mockApi.GetTeam(); return team.roster.agents.map(m => ({ id: m.id, name: m.name, model: m.initialModel || "", permission: m.permission || "read-only", folder: m.folder || "" })); }),
    ...makeLazySessionUIMock(async (scope, root, id) => {
      const tab = {
        ...workspace.tabs[0], id: `tab-${id}`, topicId: id, scope, workspaceRoot: root,
        sessionId: id, session: { hostId: "local", sessionId: id }, ready: true, active: false, running: false,
        agentPreset: "default", agentPresetLocked: false,
        sessionPath: `session-id:${id}`, label: settings.defaultModel || "deepseek/deepseek-chat", topicTitle: "New conversation"
      };
      workspace.tabs = [...workspace.tabs, tab];
      let parent = scope === "global" ? ensureMockGlobalFolder() : mockProjectTree.find(node => node.kind === "project" && node.root === root);
      if (!parent) { parent = { key: `project_${root}`, kind: "project", root, label: root, children: [] }; mockProjectTree.push(parent); }
      parent.children = [...(parent.children || []), { key: `session_${id}`, kind: "session", root, session: { hostId: "local", sessionId: id }, topicId: id, label: "New conversation", sessionPath: `session-id:${id}`, open: true, turns: 0 }];
      notifyMockProjectTreeChanged();
    }),
    ...makeMockSessionExportBindings(),
    ...makeMockSessionCatalogBindings(cloneProjectTree),
    ...makeMockBlankProjectBindings(),
    ...makeMockTeamBindings({
      presets: () => mockApi.ListAgentPresets(""), createSession: async agentID => {
        const created = await mockApi.BeginManualSessionCreation({ operationId: `team-${agentID}`, workspaceId: "global", scope: "global", workspaceRoot: "" });
        mockTeamSessionAgents.set(created.ref.sessionId, agentID);
        workspace.tabs = workspace.tabs.map(tab => tab.sessionId === created.ref.sessionId ? { ...tab, teamAgentId: agentID } : tab);
        return created.ref;
      }
    }),
    ...makeMockAgentPresetBindings({
      tabs: () => workspace.tabs,
      update: tab => { workspace.tabs = workspace.tabs.map(item => item.id === tab.id ? tab : item); },
      isBlank: topicId => mockTopicIsBlank(topicId) || Boolean(findMockTopic(topicId)?.turns === 0 && !findMockTopic(topicId)?.status),
      changed: async tabId => previewEvents.tabMeta.emit({ tabId, meta: await mockApi.MetaForTab(tabId) }),
    }),
    async GetWorkspaceSnapshot() { return mockWorkspaceSnapshot(); },
    ...makeMockSessionLifecycleBindings(mockWorkspaceSnapshot, mockArchivedSessionIDs, mockPurgedSessionIDs, notifyMockProjectTreeChanged, mockProjectTree),
    async CreateSession(_workspaceId: string) { return { hostId: "local", sessionId: `mock-${Date.now()}` }; },
    async ForkSession(_ref: SessionRef, _turnBoundary: string) { return { hostId: "local", sessionId: `mock-fork-${Date.now()}` }; },
    async ForkSessionTarget(_selector: SessionSelector, _turnBoundary: string) { return { hostId: "local", sessionId: `mock-fork-${Date.now()}` }; },
    async GetSessionActivityBaseline(selector: SessionSelector) {
      return { ref: selector.ref ?? { hostId: "local", sessionId: "" }, resultSequence: 0, eventVersion: "", lifecycleGeneration: 0, complete: false };
    },
    async CopySessionTarget(_selector: SessionSelector, operationId: string): Promise<SessionCreationResult> {
      return {
        ref: { hostId: "local", sessionId: `mock-copy-${operationId || Date.now()}` },
        operationId: operationId || `mock-copy-operation-${Date.now()}`,
        committed: true,
      };
    },
    async SessionHistoryPageForTarget(_selector: SessionSelector, _cursor: string, _limit: number): Promise<MessageHistoryPage> {
      return { messages: [], snapshotSequence: 0, coverageSequence: 0, status: "ready", totalTurns: 0, generation: "mock", hasMore: false };
    },
    async SessionHistoryContentForTarget(_selector: SessionSelector, ref: SessionContentRef, offset: number): Promise<SessionHistoryContentChunk> {
      return { data: "", nextOffset: Math.min(Math.max(0, offset), ref.bytes), done: offset >= ref.bytes };
    },
    async LocateSessionMessageForTarget(_selector: SessionSelector, messageId: string, snapshot: number): Promise<MessageLocation> {
      return { messageId, snapshotSequence: snapshot, coverageSequence: snapshot, status: "ready", position: 0, visibleTurn: 0 };
    },
    async SessionMessageFieldForTarget(
      _selector: SessionSelector,
      messageId: string,
      version: number,
      field: string,
      offset: number,
      _length: number,
    ): Promise<MessageFieldPage> {
      return { status: "ready", messageId, version, field, totalBytes: 0, offset, data: "", nextOffset: offset, encoding: "utf8" };
    },
    async SearchSessionHistoryForTarget(_selector: SessionSelector, _query: string, _cursor: string, _limit: number): Promise<SearchHistoryPage> {
      return { hits: [], snapshotSequence: 0, coverageSequence: 0, status: "ready", hasMore: false };
    },
    async SessionHistoryWindowForTarget(_selector: SessionSelector, _request: HistoryWindowRequest): Promise<HistoryWindowPage> {
      return { messages: [], status: "ready", snapshotSequence: 0, coverageSequence: 0, totalTurns: 0, hasOlder: false, hasNewer: false };
    },
    async ListWorkspaceSessions(workspaceId: string, query: string, _cursor: string, limit: number, includeArchived: boolean) {
      const parent = mockProjectTreeForDisplay().find((node) => mockWorkspaceID(node) === workspaceId);
      const needle = query.trim().toLowerCase();
      const sessions = projectChildren(parent ?? { key: "", kind: "global_folder", label: "", children: [] }).map((node) => {
        const sessionId = mockSessionIDForNode(node), isArchived = mockArchivedSessionIDs.has(sessionId);
        return {
          ref: { hostId: "local", sessionId }, workspaceId, title: node.label, preview: node.preview || "", turns: node.turns || 0,
          createdAt: node.createdAt || 0, updatedAt: node.lastActivityAt || 0, blank: !node.turns && !node.preview,
          archived: isArchived, running: Boolean(node.running), metadataStatus: "ready", health: "healthy",
        };
      }).filter((row) => !mockPurgedSessionIDs.has(row.ref.sessionId) && (includeArchived || !row.archived) && (!needle || `${row.title}\n${row.preview}`.toLowerCase().includes(needle))).slice(0, limit);
      return { sessions, registryGeneration: 1 };
    },
    async OpenSession(ref: SessionRef) {
      if (ref.hostId !== "local") throw new Error(`unsupported mock session host: ${ref.hostId}`);
      const { rebindMockSessionTab } = await import("./bridgeMockSessionNavigation");
      const localTab = workspace.tabs.find((candidate) => candidate.active) ?? workspace.tabs[0];
      const rebound = rebindMockSessionTab(ref, localTab, mockProjectTreeForDisplay(), globalWorkspaceRoot, mockTopicRunsInScenario);
      // Manual creation records the new default on its reserved tab. Opening
      // that session reuses a surface, not the previous surface's model.
      const destination = workspace.tabs.find(tab => tab.sessionId === ref.sessionId && tab.id !== rebound.id);
      if (destination) rebound.label = destination.label;
      rebound.teamAgentId = mockTeamSessionAgents.get(ref.sessionId);
      rebound.teamGroupId = undefined;
      workspace.tabs = workspace.tabs.map((tab) => tab.id === rebound.id ? rebound : { ...tab, active: false });
      emitMockReady(rebound.id);
      return mockHistoryPage(await readMockHistory(rebound.id), 0, 60);
    },
    async ReadSessionHistory(_ref: SessionRef, _cursor: string, _limit: number) { return { messages: [], startTurn: 0, endTurn: 0, totalTurns: 0, hasOlder: false }; },
    async RenameCanonicalSession(_ref: SessionRef, _title: string) { },
    async SetSessionPinned(_selector: SessionSelector, _pinned: boolean) { notifyMockProjectTreeChanged(); },
    async ArchiveCanonicalSession(ref: SessionRef) { mockArchivedSessionIDs.add(ref.sessionId); notifyMockProjectTreeChanged(); },
    async ArchiveSessionTarget(selector: SessionSelector): Promise<SessionMutationResult> {
      const node = mockSessionTitleTarget(mockProjectTree, selector);
      const targetKey = node ? sessionTitleTarget(node) : selector.sessionPath?.trim() || selector.topicId?.trim() || selector.ref?.sessionId || "";
      if (selector.ref?.sessionId) mockArchivedSessionIDs.add(selector.ref.sessionId);
      notifyMockProjectTreeChanged();
      return { targetKey, operationId: `mock-archive-${Date.now()}`, committed: true, lifecycleGeneration: 2 };
    },
    async RestoreCanonicalSession(ref: SessionRef) { mockArchivedSessionIDs.delete(ref.sessionId); notifyMockProjectTreeChanged(); },
    async RestoreSessionTarget(selector: SessionSelector): Promise<SessionMutationResult> {
      const node = mockSessionTitleTarget(mockProjectTree, selector);
      const targetKey = node ? sessionTitleTarget(node) : selector.sessionPath?.trim() || selector.topicId?.trim() || selector.ref?.sessionId || "";
      if (selector.ref?.sessionId) mockArchivedSessionIDs.delete(selector.ref.sessionId);
      notifyMockProjectTreeChanged();
      return { targetKey, operationId: `mock-restore-${Date.now()}`, committed: true, lifecycleGeneration: 3 };
    },
    async DeleteSessionTarget(selector: SessionSelector): Promise<SessionMutationResult> {
      const node = mockSessionTitleTarget(mockProjectTree, selector);
      const sessionId = selector.ref?.sessionId || (node ? mockSessionIDForNode(node) : "");
      if (sessionId) mockPurgedSessionIDs.add(sessionId);
      notifyMockProjectTreeChanged();
      return { targetKey: node ? sessionTitleTarget(node) : sessionId, operationId: `mock-delete-${Date.now()}`, committed: true, lifecycleGeneration: 4 };
    },
    async MoveWorkspaceSession(_workspaceId: string, _sessionId: string, _beforeSessionId: string) { },
    async MoveSessionTarget(selector: SessionSelector, _workspaceId: string, _beforeSessionId: string): Promise<SessionMutationResult> {
      const node = mockSessionTitleTarget(mockProjectTree, selector);
      return { targetKey: node ? sessionTitleTarget(node) : "", operationId: `mock-move-${Date.now()}`, committed: true, lifecycleGeneration: 1 };
    },
    async RenameWorkspace(_workspaceId: string, _title: string) { },
    async SetWorkspaceVisible(_workspaceId: string, _visible: boolean) { },
    async MoveWorkspace(_workspaceId: string, _beforeWorkspaceId: string) { },
    async GetSessionArchitectureDiagnostics() {
      return {
        pending_operations: 0, missing_members: 0, identity_mismatches: 0,
        source_conflicts: 0, recovery_entries: 0,
        session_headers_total: 0, workspace_members_total: 0, unassigned_sessions: 0,
        projection_pending: 0, projection_failed: 0, pending_create_recovered: 0,
        prune_blocked_persistence: 0,
      };
    },
    async Platform() {
      const override = browserPlatformOverride();
      if (override) return override;
      // Mirror the OS the browser dev mock runs on.
      const ua = typeof navigator !== "undefined" ? navigator.userAgent : "";
      if (/Win/i.test(ua)) return "windows";
      if (/Mac/i.test(ua)) return "darwin";
      return "linux";
    },
    ...makeMockTurns(workspace),
    ...makeMockCapabilities(),
    ...makeMockFiles(workspace),
    ...makeMockSettings(workspace),
    ...makeMockTabs(workspace),
    ...makeMockForkBindings(
      () => workspace.tabs,
      (tabs) => { workspace.tabs = tabs; },
      t("rewind.fork"),
      readMockHistory,
    ),
    async SummarizeFromForTab() { },
    async SummarizeUpToForTab() { },
    ...makeMockSessionReaderBindings(readMockHistory, {
      async slice(tabID: string, req: HistorySliceRequest) {
        return mockHistorySlice(tabID, await readMockHistory(tabID), req, benchMock);
      },
      async content(tabID: string, ref: HistoryContentRef, chunkIndex: number): Promise<HistoryContentChunk> {
        const out: HistoryContentChunk = { entryId: ref.entryId, field: ref.field, chunk: Math.max(0, chunkIndex), chunks: 1, data: "", done: true, stale: false };
        const match = /:m(\d+):o\d+$/.exec(ref.entryId);
        if (!match) return out;
        const messages = await readMockHistory(tabID);
        const message = messages[Number(match[1])];
        if (benchMock && message?.content?.includes("ASYNC LAYOUT EXPANSION COMPLETE")) await delay((await benchFixturesPromise)!.benchHydrationDelay());
        // Storm fixture: pace ref resolutions deterministically by entry
        // index so opening the session produces a seconds-long patch storm
        // instead of a single burst (#8657).
        if (benchMock && (message?.content?.includes("BENCH STORM HYDRATION RESOLVED") || message?.reasoning?.includes("BENCH STORM HYDRATION RESOLVED"))) {
          await delay(50 + (Number(match[1]) % 24) * 120);
        }
        if (!message) return { ...out, stale: true };
        out.data = mockHistoryContentField(message, ref);
        out.chunks = 1;
        return out;
      },
    }),
    async ListSessionReferencesForTarget(target) {
      return {
        sessions: sessions.filter(s => !s.current && !s.deletedAt && s.path !== `session-id:${target.session?.sessionId}`)
          .map(s => ({ ...s, turnsState: s.turnsState ?? "valid" })),
        incomplete: false,
      };
    },
    async CancelSessionReferenceRead() { },
    async ListSessions() {
      return sessions.map((s) => ({ ...s }));
    },
    async ListSessionsForTab() {
      return sessions.map((s) => ({ ...s }));
    },
    ...makeMockHistoryCatalogBindings(sessions),
    async PreviewSession(path: string) {
      const s = sessions.find((x) => x.path === path) ?? trashedSessions.find((x) => x.path === path);
      return [
        { role: "user", content: s?.preview || `(mock) preview ${path}` },
        { role: "phase", content: "Preparing read-only preview" },
        {
          role: "assistant",
          content: "This is a read-only mock preview. The active conversation is unchanged.",
          reasoning: "Preview reads the saved session without resuming it.",
        },
        { role: "notice", level: "info", content: "Preview mode keeps the active conversation untouched." },
        { role: "compaction", content: "", trigger: "manual", messages: 3, summary: "Mock preview preserved the latest task, tool result, and answer summary." },
      ];
    },
    async RenameSession(path: string, title: string) {
      const s = sessions.find((x) => x.path === path);
      if (s) s.title = title.trim() || undefined;
    },
    async ScanPromptHistory(nonce: string) {
      // Dev mock returns a static set of sample prompts for UI development.
      const entries: PromptHistoryEntry[] = [
        { text: "Explain the architecture of this project", at: Date.now() - 60000, sessionPath: "session-id:arch", turn: 0 },
        { text: "Fix the login button styling", at: Date.now() - 120000, sessionPath: "session-id:arch", turn: 1 },
        { text: "What is the capital of France?", at: Date.now() - 300000, sessionPath: "session-id:general", turn: 0 },
      ];
      return { entries, nonce: "mock-" + nonce, olderCursor: "", hasOlder: false };
    },
    async ListWorkspaces() {
      return mockProjectTree
        .filter((node) => node.kind === "project" && node.root)
        .map((node) => ({
          path: node.root!,
          name: node.label || baseName(node.root!),
          current: node.root === workspace.cwd,
        }));
    },
    async PickWorkspace() {
      // Browser dev has no native dialog; simulate picking a folder and re-root so
      // the topbar folder chip visibly changes.
      return mockSwitchWorkspace(workspace.cwd.endsWith("another-project") ? "~/projects/deepzora" : "~/projects/another-project");
    },
    async SwitchWorkspace(path: string) {
      return mockSwitchWorkspace(path);
    },
    async RemoveWorkspace(path: string) {
      workspace.removeWorkspace(path);
      const index = mockProjectTree.findIndex((node) => node.root === path);
      if (index >= 0) mockProjectTree.splice(index, 1);
    },
    async ContextUsageForTab() {
      return {
        used: 42124,
        window: 128000,
        sessionTokens: 34479,
        compactRatio: 0.8,
        sessionCost: 0.1287,
        sessionCurrency: "CNY",
        sessionCostQuote: {
          original: { amount: "0.1287", currency: "CNY" },
          selected: { amount: "0.1287", currency: "CNY" },
          estimated: true,
          costComplete: true,
          displayComplete: true,
          complete: true,
          displayStatus: "matched",
          aggregateMode: "single_currency",
          rateBand: "mixed",
        },
      };
    },
    async Balance() {
      // Mirror the active mock provider: deepseek-flash carries a balance_url.
      const p = settings.providers.find((x) => x.name === settings.defaultModel);
      if (!p?.balanceUrl) return { available: false, display: "" };
      return { available: true, display: "¥128.50" };
    },
    async BalanceForTab() {
      return this.Balance();
    },
    async UsageStats() {
      // Browser dev mock has no stats files; the panel does not consume
      // provider aggregates, so keep this initial-bundle fallback lean.
      return { from: "", to: "", tokens: 0, requests: 0, turns: 0, cacheHit: 0, cacheMiss: 0, activeDays: 0, topModel: "", daily: [], models: [] } as unknown as UsageStatsRange;
    },
    async Jobs() {
      return []; // browser dev mock has no background jobs
    },
    async JobsForTab() {
      return this.Jobs();
    },
    async InspectBackgroundJobForTab(_tabID: string, jobID: string) {
      return { id: jobID, kind: "bash", label: "Background command", status: "done", output: "Command completed successfully.\n" };
    },
    async ListSubagentRunsForTab() { return []; },
    async ReadSubagentHistoryForTab() {
      return { messages: [], status: "ready", snapshotSequence: 0, coverageSequence: 0, totalTurns: 0, hasOlder: false, hasNewer: false };
    },
    async CancelSubagentForTab() { return true; },
    async ReadSubagentMessageForTab() { return { text: "Child conversation message", nextOffset: 0 }; },
    async RunWorkspaceGitActionForTab(_tabID: string, _root: string, action: string) { return `Git ${action} completed`; },
    async CancelJob() {
      return false;
    },
    async CancelJobForTab(_tabID, jobID) {
      return this.CancelJob(jobID);
    },
    async CancelJobsForTab(_tabID, jobIDs) {
      return { cancelled: [], notRunning: [...jobIDs] };
    },
    async ActiveWorkForTab() {
      return { running: false, pendingPrompt: false, cancellable: false, jobs: [] };
    },
    async BackgroundRuntimes() {
      return [];
    },
    async RevealBackgroundRuntime() {
      throw new Error("background runtime is unavailable in browser preview");
    },
    async WorkspaceConflictForTab() {
      return {
        state: "none", ownerWork: { running: false, pendingPrompt: false, cancellable: false, jobs: [] },
        canReveal: false, canCreateWorktree: false,
      };
    },
    async RevealWorkspaceWriterForTab() {
      throw new Error("workspace writer is unavailable in browser preview");
    },
    async CloseTabWithPolicy(tabID) {
      return this.CloseTab(tabID);
    },
    async ToolResultForTab() {
      return null;
    },
    async Meta() {
      const active = withMockSessionIdentity(workspace.tabs.find((tab) => tab.active) ?? workspace.tabs[0]);
      const toolApprovalMode = normalizeToolApprovalMode(active?.toolApprovalMode);
      const autoApproveTools = toolApprovalMode === "danger-full-access";
      const collaborationMode = normalizeCollaborationMode(active?.collaborationMode);
      const workspacePath = active?.workspacePath || active?.workspaceRoot || active?.cwd || workspace.cwd;
      return {
        label: active?.label ?? "DeepSeek-R1",
        ready: active?.ready ?? true,
        eventChannel: EVENT_CHANNEL,
        cwd: active?.cwd || workspace.cwd,
        workspaceRoot: active?.workspaceRoot || workspacePath,
        workspaceName: active?.workspaceName,
        workspacePath,
        ...mockSessionMeta(active),
        sandboxPath: settings.sandbox.workspaceRoot,
        gitBranch: active?.gitBranch || (active?.scope === "project" ? "main" : ""),
        imageInputEnabled: true,
        autoApproveTools,
        collaborationMode,
        toolApprovalMode,
        goal: active?.goal ?? "",
        goalStatus: active?.goalStatus ?? (active?.goal ? "running" : "stopped"),
      };
    },
    async MetaForTab(tabID) {
      const tab = withMockSessionIdentity(workspace.tabs.find((item) => item.id === tabID) ?? workspace.tabs.find((item) => item.active) ?? workspace.tabs[0]);
      const toolApprovalMode = normalizeToolApprovalMode(tab?.toolApprovalMode);
      const autoApproveTools = toolApprovalMode === "danger-full-access";
      const collaborationMode = normalizeCollaborationMode(tab?.collaborationMode);
      const workspacePath = tab?.workspacePath || tab?.workspaceRoot || tab?.cwd || workspace.cwd;
      return {
        label: tab?.label ?? "DeepSeek-R1",
        ready: tab?.ready ?? true,
        eventChannel: EVENT_CHANNEL,
        cwd: tab?.cwd || workspace.cwd,
        workspaceRoot: tab?.workspaceRoot || workspacePath,
        workspaceName: tab?.workspaceName,
        workspacePath,
        ...mockSessionMeta(tab),
        sandboxPath: settings.sandbox.workspaceRoot,
        gitBranch: tab?.gitBranch || (tab?.scope === "project" ? "main" : ""),
        autoApproveTools,
        collaborationMode,
        toolApprovalMode,
        goal: tab?.goal ?? "",
        goalStatus: tab?.goalStatus ?? (tab?.goal ? "running" : "stopped"),
      };
    },
    async ContextPanel(_tabID: string) {
      const now = Date.now();
      const currency = "¥";
      const cost = (usd: number) => currency === "¥" ? Number((usd * 7.15).toFixed(4)) : usd;
      return {
        usedTokens: 42124,
        windowTokens: 128000,
        promptTokens: 22134,
        completionTokens: 12345,
        totalTokens: 34479,
        reasoningTokens: 7521,
        cacheHitTokens: 87000,
        cacheMissTokens: 13000,
        sessionCacheHitTokens: 87000,
        sessionCacheMissTokens: 13000,
        sessionCompletionTokens: 12345,
        requestCount: 10,
        elapsedMs: 33 * 60 * 1000,
        sessionCost: cost(0.018),
        sessionCurrency: currency,
        sessionCostQuote: {
          original: { amount: String(cost(0.018)), currency: "CNY" },
          selected: { amount: String(cost(0.018)), currency: "CNY" },
          estimated: true,
          costComplete: true,
          displayComplete: true,
          complete: true,
          displayStatus: "matched",
          aggregateMode: "single_currency",
          rateBand: "mixed",
        },
        sources: {
          executor: {
            promptTokens: 24100,
            completionTokens: 8300,
            totalTokens: 32400,
            reasoningTokens: 5200,
            cacheHitTokens: 76000,
            cacheMissTokens: 9000,
            requestCount: 4,
            sessionCost: cost(0.0124),
            sessionCurrency: currency,
          },
          planner: {
            promptTokens: 1800,
            completionTokens: 600,
            totalTokens: 2400,
            reasoningTokens: 420,
            cacheHitTokens: 3400,
            cacheMissTokens: 700,
            requestCount: 1,
            sessionCost: cost(0.0011),
            sessionCurrency: currency,
          },
          subagent: {
            promptTokens: 4200,
            completionTokens: 2100,
            totalTokens: 6300,
            reasoningTokens: 1500,
            cacheHitTokens: 6100,
            cacheMissTokens: 2100,
            requestCount: 2,
            sessionCost: cost(0.0032),
            sessionCurrency: currency,
          },
          compaction: {
            promptTokens: 2600,
            completionTokens: 700,
            totalTokens: 3300,
            reasoningTokens: 260,
            cacheHitTokens: 1100,
            cacheMissTokens: 900,
            requestCount: 1,
            sessionCost: cost(0.0009),
            sessionCurrency: currency,
          },
          classifier: {
            promptTokens: 900,
            completionTokens: 120,
            totalTokens: 1020,
            reasoningTokens: 70,
            cacheHitTokens: 300,
            cacheMissTokens: 250,
            requestCount: 1,
            sessionCost: cost(0.0003),
            sessionCurrency: currency,
          },
          title: {
            promptTokens: 420,
            completionTokens: 80,
            totalTokens: 500,
            reasoningTokens: 20,
            cacheHitTokens: 100,
            cacheMissTokens: 50,
            requestCount: 1,
            sessionCost: cost(0.0001),
            sessionCurrency: currency,
          },
        },
        mock: true,
        readFiles: [
          { path: "README.md", turn: 2, time: now - 34 * 60 * 1000 },
          { path: "go.mod", turn: 3, time: now - 30 * 60 * 1000 },
          { path: "desktop/file.go", turn: 5, time: now - 13 * 60 * 1000, offset: 0, limit: 180 },
          { path: "internal/event.go", turn: 6, time: now - 4 * 60 * 1000, offset: 120, limit: 80, truncated: true },
        ],
        changedFiles: [
          { path: t("mock.changedFile1Path"), sources: ["session"], gitStatus: "modified", turns: [5, 6], latestPrompt: t("mock.changedFile1Prompt"), latestTime: now - 2 * 60 * 1000 },
          { path: t("mock.changedFile2Path"), sources: ["session"], gitStatus: "added", turns: [6], latestPrompt: t("mock.changedFile2Prompt"), latestTime: now - 60 * 1000 },
        ],
      };
    },
    async ExtensionActions() {
      return [];
    },
    async InvokeExtensionAction() {
      return "";
    },
    async SubmitExtensionForm() { },
    async SubmitExtensionFormExact() { },
  };
  return mockApi;
}
