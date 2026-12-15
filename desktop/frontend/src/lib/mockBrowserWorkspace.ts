import type { WorkspaceSnapshot } from "../generated/desktopContract.generated";
import { t } from "./i18n";
import { withMockHistoryIds } from "./mockForkWorktree";
import { providerIsConfigured } from "./providerModels";
import { DEFAULT_STATUS_BAR_ITEMS } from "./statusBarItems";
import { normalizeMode, normalizeToolApprovalMode } from "./types";
import { mockTopicHistory as topicHistoryFixture } from "./bridgeHistoryFixtures";
import { createBrowserMockInteractionIdentity, mockTopicIdentity } from "./browserMockInteractionIdentity";
import type { HistoryMessage, HistoryPage, ModelInfo, ProjectNode, SessionMeta, SettingsView, TabMeta } from "./types";
import { browserPreviewShellSupport } from "./shellSupportPreview";
import {
  mockScopedTabId,
  emit,
  withMockTabScope,
  delay,
  baseName,
  browserPlatformOverride,
  browserPreviewBashSandboxMode,
  browserPreviewEffectiveShell,
  mockScenario,
} from "./mockBrowserRuntime";
import { mockProviderPresetViews } from "./mockPresetCatalog";
import type { MockAppBindings } from "./browserMock";

export type BrowserWorkspace = ReturnType<typeof createBrowserWorkspace>;

// A preview window has a single set of tabs and settings. Every feature sees
// the current tab list even when another command has replaced it.
export function createBrowserWorkspace(getApp: () => MockAppBindings) {
  const scenario = mockScenario();
  const freshMock = scenario === "fresh";
  const devPreview = typeof import.meta.env !== "undefined" && import.meta.env.DEV;
  const guidanceMock = scenario === "guidance", recoveryMock = devPreview && scenario === "recovery";
  const inboxQueuePreview = devPreview && guidanceMock ? import("./inboxQueuePreview").then(module => module.createInboxQueuePreviewBindings()) : undefined;
  const runningMock = scenario === "running" || guidanceMock;
  const sandboxEscapeMock = scenario === "sandbox_escape";
  const noticePreviewMock = scenario === "notice";
  const deepSeekUpgradeMock = scenario === "deepseek_upgrade";
  const benchMock = scenario === "bench";
  const approvals = { pending: false, prompt: undefined as { id: string; tool: string } | undefined };
  const globalWorkspaceRoot = "~/Library/Application Support/deepzora/global-workspace";
  let cwd = freshMock ? globalWorkspaceRoot : browserPlatformOverride() === "windows" ? "C:\\Projects\\joyquant-db" : "~/projects/joyquant-db"; // mutable so PickWorkspace is visible in dev
  let workspaces = freshMock ? [] : ["~/projects/joyquant-db", "~/projects/joyquant-sys", "~/projects/deepzora", "~/projects/blade"];
  const day = 86_400_000;
  const t0 = Date.now();
  async function readMockHistory(tabID: string): Promise<HistoryMessage[]> {
    const tab = mockTabs.find((item) => item.id === tabID) ?? mockTabs.find((item) => item.active);
    if (!tab?.topicId) return [];
    queueMockTopicRuntime(tab);
    if (benchFixturesPromise) {
      const history = (await benchFixturesPromise).benchTopicHistory(tab.topicId);
      if (history) return history;
    }
    return withMockHistoryIds(tab.id, topicHistoryFixture(t0, tab.topicId));
  }
  // Mutable so MCP add/remove/retry are observable in browser dev.
  const mockSwitchWorkspace = async (path: string) => {
    cwd = path || "~";
    workspaces = [cwd, ...workspaces.filter((p) => p !== cwd)].slice(0, 12);
    if (!mockProjectTree.some((node) => node.kind === "project" && node.root === cwd)) {
      mockProjectTree.unshift({
        key: `project_${cwd}`,
        kind: "project",
        label: baseName(cwd),
        root: cwd,
        children: [],
      });
    }
    return cwd;
  };
  // Mutable so delete/rename are observable in browser dev.
  const sessions: SessionMeta[] = [
    { path: "session-id:a", preview: "fix the login bug in auth.go", turns: 12, createdAt: t0 - 2 * day, lastActivityAt: t0 - 3_600_000, current: true, open: true },
    { path: "session-id:b", preview: "refactor the payment module", turns: 5, createdAt: t0 - 3 * day, lastActivityAt: t0 - 6 * 3_600_000, current: false, open: true },
    { path: "session-id:c", preview: "write the README and badges", turns: 8, createdAt: t0 - 4 * day, lastActivityAt: t0 - day - 3_600_000, current: false, open: false },
    { path: "session-id:d", preview: "explain the plugin host design", turns: 3, createdAt: t0 - 5 * day, lastActivityAt: t0 - 4 * day, current: false, open: false },
  ];
  const trashedSessions: SessionMeta[] = [
    {
      path: "session-id:trash-dev-standard",
      title: t("mock.trashDevStandardTitle"),
      preview: t("mock.trashDevStandardPreview"),
      turns: 4,
      createdAt: t0 - 8 * day,
      lastActivityAt: t0 - 7 * day,
      deletedAt: t0 - 20 * 60_000,
      current: false,
      open: false,
      scope: "project",
      workspaceRoot: "~/projects/joyquant-db",
      topicId: "topic_dev_standard",
      topicTitle: t("mock.trashDevStandardTitle"),
    },
    {
      path: "session-id:trash-p3a-review",
      title: t("mock.trashP3aTitle"),
      preview: t("mock.trashP3aPreview"),
      turns: 7,
      createdAt: t0 - 6 * day,
      lastActivityAt: t0 - 5 * day,
      deletedAt: t0 - 2 * 3_600_000,
      current: false,
      open: false,
      scope: "project",
      workspaceRoot: "~/projects/joyquant-sys",
      topicId: "topic_p3a_pd",
      topicTitle: t("mock.trashP3aTitle"),
    },
    {
      path: "session-id:trash-global-product",
      title: t("mock.trashGlobalProductTitle"),
      preview: t("mock.trashGlobalProductPreview"),
      turns: 2,
      createdAt: t0 - 4 * day,
      lastActivityAt: t0 - 3 * day,
      deletedAt: t0 - day,
      current: false,
      open: false,
      scope: "global",
      topicId: "topic_product",
      topicTitle: t("mock.trashGlobalProductTitle"),
    },
  ];
  if (freshMock) {
    sessions.splice(0);
    trashedSessions.splice(0);
  }
  // Mutable settings so the Settings panel's edits are observable in browser dev.
  const settings: SettingsView = {
    modelSettingsFingerprint: "mock-model-settings-0",
    defaultModel: "deepseek",
    plannerModel: "",
    visionModel: "",
    webSearchModel: "auto",
    webSearchModels: ["deepseek/deepseek-v4-flash", "deepseek/deepseek-v4-pro"],
    webSearchModelStatus: "ready",
    subagentModel: "",
    subagentEffort: "",
    providers: [
      { name: "deepseek", builtIn: true, added: deepSeekUpgradeMock, kind: "openai", baseUrl: "https://api.deepseek.com", modelsUrl: "", models: ["deepseek-v4-flash"], visionModels: [], default: "deepseek-v4-flash", apiKeyEnv: "DEEPSEEK_API_KEY", headers: deepSeekUpgradeMock ? { "X-Route": "official-custom" } : undefined, keySet: true, balanceUrl: "https://api.deepseek.com/user/balance", contextWindow: 1_000_000, reasoningProtocol: "", thinking: "enabled", webSearch: true, serverWebSearchCapability: true, supportedEfforts: ["disabled", "low", "high", "max"], defaultEffort: "high" },
    ],
    officialProviders: [
      { name: "deepseek", builtIn: true, added: false, kind: "openai", baseUrl: "https://api.deepseek.com", modelsUrl: "", models: ["deepseek-v4-flash", "deepseek-v4-pro"], visionModels: [], default: "deepseek-v4-flash", apiKeyEnv: "DEEPSEEK_API_KEY", keySet: true, balanceUrl: "https://api.deepseek.com/user/balance", contextWindow: 1_000_000, reasoningProtocol: "", thinking: "enabled", webSearch: true, serverWebSearchCapability: true, supportedEfforts: ["disabled", "low", "high", "max"], defaultEffort: "high" },
    ],
    providerPresets: mockProviderPresetViews(),
    permissions: { mode: "ask", allow: ["ls", "read_file"], ask: [], deny: ["Bash(rm:*)"] },
    sandbox: { bash: browserPreviewBashSandboxMode(), network: true, workspaceRoot: "", allowWrite: [], effectiveWorkspaceRoot: cwd, effectiveWriteRoots: [cwd], shell: "auto", effectiveShell: browserPreviewEffectiveShell("auto"), resolvedShell: browserPreviewEffectiveShell("auto"), shellReloadRequired: false, ...browserPreviewShellSupport(browserPlatformOverride()) },
    network: {
      proxyMode: "auto",
      proxyUrl: "",
      noProxy: "",
      proxy: { type: "socks5", server: "127.0.0.1", port: 7890, username: "", password: "" },
    },
    agent: { temperature: 0.2, maxSteps: 0, plannerMaxSteps: 0, maxSubagentDepth: 2, maxSubagentConcurrency: 6, maxParallelWriters: 3, systemPrompt: "You are Deepzora, a coding agent.", reasoningLanguage: "auto", compactRatio: 0.8 },
    desktopLanguage: "",
    desktopCurrency: "",
    desktopTheme: "auto",
    desktopThemeStyle: "graphite",
    desktopTerminalTheme: "auto",
    conversationWidth: "standard",
    closeBehavior: "background",
    sessionExperience: "standard",
    statusBarStyle: "icon",
    statusBarItems: [...DEFAULT_STATUS_BAR_ITEMS],
    defaultToolApprovalMode: "workspace-write",
    checkUpdates: true,
    updaterEnabled: true,
    updateChannel: "stable",
    telemetry: true,
    metrics: true,
    configPath: "~/.deepzora/config.toml",
    shadowedByPath: "~/projects/deepzora/deepzora.toml",
    providerKinds: ["openai", "anthropic", "responses"],
    autoApproveTools: false,
  };
  settings.providers = settings.providers.map((provider) =>
    provider.apiKeyEnv === "DEEPSEEK_API_KEY" ? { ...provider, keySet: !freshMock } : provider,
  );
  if (freshMock) {
    settings.configPath = "~/.deepzora/config.toml";
    settings.shadowedByPath = "";
  }
  const mockNow = Date.now();
  const mockProjectTree: ProjectNode[] = freshMock ? [] : benchMock ? [
    {
      key: "project_~/projects/deepzora",
      kind: "project",
      label: "deepzora",
      root: "~/projects/deepzora",
      projectColor: "purple",
      children: [
        { key: "topic_bench_markdown", kind: "topic", label: "● bench:markdown-46t", root: "~/projects/deepzora", topicId: "topic_bench_markdown", projectColor: "purple", turns: 46, lastActivityAt: mockNow - 60_000, open: true },
        { key: "topic_bench_tools", kind: "topic", label: "● bench:tools-38t", root: "~/projects/deepzora", topicId: "topic_bench_tools", projectColor: "blue", turns: 38, lastActivityAt: mockNow - 120_000, open: true },
        { key: "topic_bench_small", kind: "topic", label: "bench:small-6t", root: "~/projects/deepzora", topicId: "topic_bench_small", projectColor: "green", turns: 6, lastActivityAt: mockNow - 180_000 },
        { key: "topic_bench_giant_turn", kind: "topic", label: "bench:giant-turn", root: "~/projects/deepzora", topicId: "topic_bench_giant_turn", projectColor: "amber", turns: 1, lastActivityAt: mockNow - 240_000 },
        { key: "topic_bench_windowed", kind: "topic", label: "bench:windowed-1000t", root: "~/projects/deepzora", topicId: "topic_bench_windowed", projectColor: "blue", turns: 1000, lastActivityAt: mockNow - 270_000 },
        { key: "topic_bench_reported_long_turn", kind: "topic", label: "bench:reported-long-turn", root: "~/projects/deepzora", topicId: "topic_bench_reported_long_turn", projectColor: "amber", turns: 1, lastActivityAt: mockNow - 300_000 },
        { key: "topic_bench_geometry_contract", kind: "topic", label: "bench:geometry-blocks", root: "~/projects/deepzora", topicId: "topic_bench_geometry_contract", projectColor: "amber", turns: 1, lastActivityAt: mockNow - 330_000 },
        { key: "topic_bench_storm", kind: "topic", label: "bench:storm-40t", root: "~/projects/deepzora", topicId: "topic_bench_storm", projectColor: "red", turns: 40, lastActivityAt: mockNow - 360_000 },
        { key: "topic_bench_selection_table", kind: "topic", label: "bench:selection-table", root: "~/projects/deepzora", topicId: "topic_bench_selection_table" },
      ],
    },
  ] : [
    {
      key: "project_~/projects/joyquant-db",
      kind: "project",
      label: t("mock.projectJoyquantDb"),
      root: "~/projects/joyquant-db",
      projectColor: "blue",
      children: [
        { key: "topic_dev_standard", kind: "topic", label: `● ${t("mock.topicDevStandard")}`, root: "~/projects/joyquant-db", topicId: "topic_dev_standard", projectColor: "blue", turns: 18, createdAt: mockNow - 3 * 24 * 60 * 60_000, lastActivityAt: mockNow - 8 * 60_000, open: true, running: runningMock },
        { key: "topic_db_maint", kind: "topic", label: t("mock.topicDbMaint"), root: "~/projects/joyquant-db", topicId: "topic_db_maint", projectColor: "blue", turns: 7, createdAt: mockNow - 2 * 24 * 60 * 60_000, lastActivityAt: mockNow - 2 * 60 * 60_000 },
        { key: "topic_env", kind: "topic", label: t("mock.topicEnv"), root: "~/projects/joyquant-db", topicId: "topic_env", projectColor: "blue", turns: 3, createdAt: mockNow - 24 * 60 * 60_000, lastActivityAt: mockNow - 26 * 60 * 60_000 },
      ],
    },
    {
      key: "project_~/projects/joyquant-sys",
      kind: "project",
      label: t("mock.projectJoyquantSys"),
      root: "~/projects/joyquant-sys",
      projectColor: "purple",
      children: [
        { key: "topic_p3b_pd", kind: "topic", label: `● ${t("mock.topicP3b")}`, root: "~/projects/joyquant-sys", topicId: "topic_p3b_pd", projectColor: "purple", turns: 11, lastActivityAt: mockNow - 3 * 24 * 60 * 60_000, status: runningMock ? "streaming" : undefined },
        { key: "topic_p3a_pd", kind: "topic", label: t("mock.topicP3a"), root: "~/projects/joyquant-sys", topicId: "topic_p3a_pd", projectColor: "purple", turns: 9, lastActivityAt: mockNow - 4 * 24 * 60 * 60_000, status: runningMock ? "thinking" : undefined },
        { key: "topic_hotfix", kind: "topic", label: t("mock.topicHotfix"), root: "~/projects/joyquant-sys", topicId: "topic_hotfix", projectColor: "purple", turns: 4, lastActivityAt: mockNow - 5 * 24 * 60 * 60_000, status: runningMock ? "thinking" : undefined },
        { key: "topic_sys_coord", kind: "topic", label: t("mock.topicSysCoord"), root: "~/projects/joyquant-sys", topicId: "topic_sys_coord", projectColor: "purple", turns: 14, lastActivityAt: mockNow - 6 * 24 * 60 * 60_000, status: runningMock ? "waiting_confirmation" : undefined },
        { key: "topic_sys_standard", kind: "topic", label: t("mock.topicSysStandard"), root: "~/projects/joyquant-sys", topicId: "topic_sys_standard", projectColor: "purple", turns: 6, lastActivityAt: mockNow - 7 * 24 * 60 * 60_000, status: "paused" },
        { key: "topic_sys_exception", kind: "topic", label: t("mock.topicSysException"), root: "~/projects/joyquant-sys", topicId: "topic_sys_exception", projectColor: "purple", turns: 2, lastActivityAt: mockNow - 8 * 24 * 60 * 60_000, status: "error" },
      ],
    },
    {
      key: "global_folder",
      kind: "global_folder",
      label: "Global",
      root: globalWorkspaceRoot,
      children: [
        { key: "global_topic_product", kind: "global_topic", label: t("mock.topicProduct"), topicId: "topic_product", turns: 5, lastActivityAt: mockNow - 8 * 24 * 60 * 60_000 },
        { key: "global_topic_ai", kind: "global_topic", label: t("mock.topicAi"), topicId: "topic_ai", turns: 8, lastActivityAt: mockNow - 10 * 24 * 60 * 60_000 },
        { key: "global_topic_lab", kind: "global_topic", label: t("mock.topicLab"), topicId: "topic_lab", turns: 2, lastActivityAt: mockNow - 12 * 24 * 60 * 60_000 },
      ],
    },
  ];
  const ensureMockGlobalFolder = (): ProjectNode => {
    let node = mockProjectTree.find((item) => item.kind === "global_folder");
    if (!node) {
      node = {
        key: "global_folder",
        kind: "global_folder",
        label: "Global",
        root: globalWorkspaceRoot,
        children: [],
      };
      mockProjectTree.push(node);
    }
    return node;
  };
  const mockProjectTreeForDisplay = () => {
    const pinnedProjects = mockProjectTree.filter((node) => node.kind === "project" && node.pinned);
    if (pinnedProjects.length === 0) return mockProjectTree;
    const rest = mockProjectTree.filter((node) => !(node.kind === "project" && node.pinned));
    return [...pinnedProjects, ...rest];
  };
  const cloneProjectTree = () => {
    if (mockProjectTree.length === 0) ensureMockGlobalFolder();
    return JSON.parse(JSON.stringify(mockProjectTreeForDisplay())) as ProjectNode[];
  };
  const projectChildren = (node: ProjectNode): ProjectNode[] => Array.isArray(node.children) ? node.children : [];
  const findMockTopic = (topicId: string): ProjectNode | null => {
    for (const parent of mockProjectTree) {
      const found = projectChildren(parent).find((child) => child.topicId === topicId);
      if (found) return found;
    }
    return null;
  };
  const setMockTopicPinned = (topicId: string, pinned: boolean) => {
    for (const parent of mockProjectTree) {
      const children = projectChildren(parent);
      const index = children.findIndex((child) => child.topicId === topicId);
      if (index < 0) continue;
      const topic = { ...children[index], pinned: pinned || undefined };
      if (!pinned) {
        parent.children = children.map((child, i) => (i === index ? topic : child));
        return;
      }
      const remaining = children.filter((_, i) => i !== index);
      parent.children = [topic, ...remaining];
      return;
    }
  };
  const setMockProjectPinned = (workspaceRoot: string, pinned: boolean) => {
    const index = mockProjectTree.findIndex((node) => node.kind === "project" && node.root === workspaceRoot);
    if (index < 0) return;
    mockProjectTree[index] = { ...mockProjectTree[index], pinned: pinned || undefined };
  };
  const deleteMockTopic = (topicId: string) => {
    for (const parent of mockProjectTree) {
      parent.children = projectChildren(parent).filter((child) => child.topicId !== topicId);
    }
  };
  const topicLabel = (topicId: string, fallback: string) => (findMockTopic(topicId)?.label || fallback).replace(/^●\s*/, "");
  const mockTopicStatus = (topicId: string) => findMockTopic(topicId)?.status ?? "";
  const mockTopicIsRunning = (topicId: string) => {
    const status = mockTopicStatus(topicId);
    return status === "streaming" || status === "thinking" || status === "waiting_confirmation";
  };
  const mockTopicIsBlank = (topicId: string) => {
    const topic = findMockTopic(topicId);
    return Boolean(topic && topic.label === t("mock.newSession") && !topic.turns && !topic.lastActivityAt && !topic.status);
  };
  const mockTopicRunsInScenario = (topicId: string) => runningMock && mockTopicIsRunning(topicId);
  // Benchmark fixtures (?mock=bench) live in a lazily imported module: the
  // generators build ~1MiB of mock content and must stay out of the eager
  // bundle (initial-chunk gzip budget). See bridgeBenchFixtures.ts.
  const benchFixturesPromise = benchMock ? import("./bridgeBenchFixtures") : null;
  const mockHistoryPage = (messages: HistoryMessage[], beforeTurn = 0, limit = 60): HistoryPage => {
    const totalTurns = messages.reduce((count, message) => count + (message.role === "user" ? 1 : 0), 0);
    const safeLimit = Math.max(1, Math.min(200, Math.floor(limit || 60)));
    const endTurn = beforeTurn > 0 && beforeTurn <= totalTurns ? beforeTurn : totalTurns;
    const startTurn = Math.max(0, endTurn - safeLimit);
    let turn = -1;
    const pageMessages = messages.filter((message) => {
      if (message.role === "user") turn += 1;
      if (turn < 0) return startTurn === 0;
      return turn >= startTurn && turn < endTurn;
    });
    return { messages: pageMessages, startTurn, endTurn, totalTurns, hasOlder: startTurn > 0 };
  };
  const mockRuntimeInjected = new Set<string>();
  const queueMockTopicRuntime = (tab: TabMeta) => {
    if (!runningMock) return;
    const status = mockTopicStatus(tab.topicId);
    if (status !== "streaming" && status !== "thinking" && status !== "waiting_confirmation") return;
    const key = `${tab.id}:${tab.topicId}:${status}`;
    if (mockRuntimeInjected.has(key)) return;
    mockRuntimeInjected.add(key);
    window.setTimeout(() => {
      void withMockTabScope(tab.id, async () => {
        emitMockTurnStarted();
        await delay(120);
        if (tab.topicId === "topic_p3b_pd") {
          const text = "我会先把范围拆成三层：目标、依赖、风险。当前已经确认 p3b 的交付边界，接下来补充每个模块的验收口径...";
          for (const ch of text) {
            emit({ kind: "text", text: ch });
            await delay(5);
          }
          return;
        }
        if (tab.topicId === "topic_p3a_pd") {
          emit({ kind: "reasoning", text: "我正在对比 p3a 和 p3b 的差异：先看约束，再看变更风险，最后判断是否需要拆成独立任务。\n\n" });
          await delay(220);
          emit({ kind: "reasoning", text: "当前倾向：先保留 p3a 的兼容路径，不急于删除旧逻辑。" });
          return;
        }
        if (tab.topicId === "topic_hotfix") {
          const id = "mock-hotfix-shell";
          emit({ kind: "tool_dispatch", tool: { id, name: "bash", args: JSON.stringify({ command: "git status --short && npm test" }), readOnly: true } });
          await delay(180);
          emit({ kind: "tool_progress", tool: { id, name: "bash", readOnly: true, output: "$ git status --short\n M internal/sys/runner.go\n\n$ npm test\nrunning targeted regression tests...\n" } });
          return;
        }
        if (tab.topicId === "topic_sys_coord") {
          approvals.pending = true;
          approvals.prompt = { id: "mock-sys-confirm", tool: "bash" };
          emit({ kind: "reasoning", text: "我已经准备好执行同步脚本，但这个操作会影响本地 workspace，需要用户确认。" });
          await delay(160);
          emitMockPrompt({
            kind: "approval_request",
            approval: {
              id: "mock-sys-confirm",
              tool: "bash",
              subject: "npm run sync:joyquant-sys\n\n该命令会同步 SYS 项目配置并刷新本地缓存。",
            },
          });
        }
      });
    }, 180);
  };
  const setMockActiveTab = (tabId: string) => {
    mockTabs = mockTabs.map((tab) => ({ ...tab, active: tab.id === tabId }));
  };
  // Single-surface prunes stash removed tabs so a later re-activation restores
  // the SAME tab identity (the real backend "opens or reuses" the topic's
  // tab), keeping the transcript store's (tabId, sessionPath) cache warm.
  const mockPrunedTabs = new Map<string, TabMeta>();
  const mockTabGraveyardKey = (tab: Pick<TabMeta, "scope" | "workspaceRoot" | "topicId">) =>
    `${tab.scope}:${tab.workspaceRoot}:${tab.topicId}`;
  const pruneMockTabsTo = (keepTabId: string) => {
    for (const tab of mockTabs) {
      if (tab.id !== keepTabId) mockPrunedTabs.set(mockTabGraveyardKey(tab), tab);
    }
    mockTabs = mockTabs.filter((item) => item.id === keepTabId).map((item) => ({ ...item, active: true }));
  };
  const restoreMockPrunedTab = (scope: string, workspaceRoot: string, topicId: string): TabMeta | undefined => {
    const key = mockTabGraveyardKey({ scope, workspaceRoot, topicId });
    const tab = mockPrunedTabs.get(key);
    if (!tab) return undefined;
    mockPrunedTabs.delete(key);
    return tab;
  };
  const currentMockTurnTabId = () => mockScopedTabId || mockTabs.find((tab) => tab.active)?.id;
  const setMockTabRunning = (tabId: string | undefined, running: boolean) => {
    if (!tabId) return;
    mockTabs = mockTabs.map((tab) => (tab.id === tabId ? { ...tab, running, agentPresetLocked: tab.agentPresetLocked || running } : tab));
  };
  const mockInteractions = createBrowserMockInteractionIdentity({ emit, currentTabId: currentMockTurnTabId, setRunning: setMockTabRunning });
  const { emitPrompt: emitMockPrompt, turnStarted: emitMockTurnStarted, turnDone: emitMockTurnDone } = mockInteractions;
  // Fresh user decisions never auto-allow on a posture switch (mirrors the
  // backend's requiresFreshApprovalTool set).
  const mockFreshApprovalTools = new Set(["exit_plan_mode", "sandbox_escape", "memory_remember", "memory_forget", "managed_config_write"]);
  // Mirrors the backend drain contract for the mode-switch bindings: returns
  // the prompt ids the new posture auto-allowed; fresh prompts stay pending.
  const drainMockApprovalPreviews = (toolApprovalMode: string): string[] => {
    const preset = normalizeToolApprovalMode(toolApprovalMode);
    if (preset !== "workspace-write" && preset !== "danger-full-access") return [];
    const prompt = approvals.prompt;
    if (!approvals.pending || !prompt || mockFreshApprovalTools.has(prompt.tool)) return [];
    approvals.pending = false;
    approvals.prompt = undefined;
    emit({ kind: "message", text: `approval preview auto-allowed (${toolApprovalMode})` });
    emitMockTurnDone();
    return [prompt.id];
  };
  let mockTabs: TabMeta[] = benchMock ? [
    // Phase F benchmark scenario: the two heaviest sessions pre-opened, the
    // markdown-heavy one active (cold open renders the 500KiB answer).
    {
      id: "tab_bench_markdown",
      scope: "project",
      workspaceRoot: "~/projects/deepzora",
      workspaceName: "deepzora",
      workspacePath: "~/projects/deepzora",
      gitBranch: "bench",
      topicId: "topic_bench_markdown",
      topicTitle: "bench:markdown-46t",
      projectColor: "purple",
      label: "DeepSeek-R1",
      ready: true,
      running: false,
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: true,
      cwd: "~/projects/deepzora",
    },
    {
      id: "tab_bench_tools",
      scope: "project",
      workspaceRoot: "~/projects/deepzora",
      workspaceName: "deepzora",
      workspacePath: "~/projects/deepzora",
      gitBranch: "bench",
      topicId: "topic_bench_tools",
      topicTitle: "bench:tools-38t",
      projectColor: "blue",
      label: "DeepSeek-R1",
      ready: true,
      running: false,
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: false,
      cwd: "~/projects/deepzora",
    },
  ] : noticePreviewMock ? [
    {
      id: "tab_notice_preview",
      scope: "project",
      workspaceRoot: "~/projects/deepzora",
      workspaceName: "deepzora",
      workspacePath: "~/projects/deepzora",
      gitBranch: "codex/compact-chat-notices-i18n",
      topicId: "topic_notice_preview",
      topicTitle: "Compact notice preview",
      projectColor: "green",
      label: "DeepSeek-R1",
      ready: true,
      running: false,
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: true,
      cwd: "~/projects/deepzora",
    },
  ] : freshMock ? [
    {
      id: "tab_global",
      scope: "global",
      workspaceRoot: globalWorkspaceRoot,
      workspaceName: "Global",
      workspacePath: globalWorkspaceRoot,
      topicId: "",
      topicTitle: "Global",
      label: "DeepSeek-R1",
      ready: true,
      running: false,
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: true,
      cwd: globalWorkspaceRoot,
    },
  ] : [
    {
      id: "tab_joyquant_db",
      scope: "project",
      workspaceRoot: "~/projects/joyquant-db",
      workspaceName: "joyquant-db",
      workspacePath: "~/projects/joyquant-db",
      gitBranch: "main",
      topicId: "topic_dev_standard",
      topicTitle: t("mock.trashDevStandardTitle"),
      projectColor: "blue",
      label: "DeepSeek-R1",
      ready: true,
      running: false,
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: !guidanceMock,
      cwd: "~/projects/joyquant-db",
    },
    {
      id: "tab_joyquant_sys",
      scope: "project",
      workspaceRoot: "~/projects/joyquant-sys",
      workspaceName: "joyquant-sys",
      workspacePath: "~/projects/joyquant-sys",
      gitBranch: "feature/p3b",
      topicId: "topic_p3b_pd",
      topicTitle: "p3b P&D",
      projectColor: "purple",
      label: "DeepSeek-R1",
      ready: true,
      running: runningMock && mockTopicIsRunning("topic_p3b_pd"),
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: guidanceMock,
      cwd: "~/projects/joyquant-sys",
    },
    {
      id: "tab_global",
      scope: "global",
      workspaceRoot: globalWorkspaceRoot,
      workspaceName: "Global",
      workspacePath: globalWorkspaceRoot,
      topicId: "topic_global",
      topicTitle: "Global",
      label: "DeepSeek-R1",
      ready: true,
      running: false,
      mode: "normal",
      collaborationMode: "normal",
      toolApprovalMode: "read-only",
      active: false,
      cwd: globalWorkspaceRoot,
    },
  ];
  if (sandboxEscapeMock) {
    window.setTimeout(() => {
      if (approvals.pending) return;
      approvals.pending = true;
      approvals.prompt = { id: "mock-sandbox-escape-preview", tool: "sandbox_escape" };
      emitMockTurnStarted();
      emit({ kind: "reasoning", text: t("mock.sandboxEscapeReasoning") });
      emitMockPrompt({
        kind: "approval_request",
        approval: {
          id: "mock-sandbox-escape-preview",
          tool: "sandbox_escape",
          subject: t("mock.sandboxEscapeSubject"),
          reason: t("mock.sandboxEscapeReason"),
        },
      });
    }, 800);
  }
  const mockModelCatalog = [
    { ref: "deepseek/deepseek-v4-flash", provider: "deepseek", model: "deepseek-v4-flash", modelDisplayName: "DeepSeek-V4.1-Flash" },
    { ref: "deepseek/deepseek-v4-pro", provider: "deepseek", model: "deepseek-v4-pro", modelDisplayName: "DeepSeek-V4-Pro" },
  ];
  const defaultMockModelRef = mockModelCatalog[0].ref;
  const mockModelRef = (name: string): string => {
    const trimmed = name.trim();
    if (!trimmed || trimmed === "DeepSeek-R1") return defaultMockModelRef;
    const exact = mockModelCatalog.find((model) => model.ref === trimmed);
    if (exact) return exact.ref;
    const byModel = mockModelCatalog.find((model) => model.model === trimmed);
    return byModel?.ref ?? trimmed;
  };
  const mockModelLabel = (ref: string): string => mockModelCatalog.find((model) => model.ref === mockModelRef(ref))?.model ?? ref.split("/").pop() ?? ref;
  const mockModelsForTab = (tab?: TabMeta): ModelInfo[] => {
    const current = mockModelRef(tab?.label ?? "");
    const connections = settings.providers.filter(p => p.added && providerIsConfigured(p) && p.apiKeyEnv?.startsWith("DEEPZORA_CONNECTION_"));
    const models = connections.flatMap(p => p.models.map(model => ({
      ref: `${p.name}/${model}`, model, provider: p.name, displayName: p.displayName,
    })));
    return [...mockModelCatalog, ...models].map(model => ({ ...model, current: model.ref === current }));
  };
  const setMockTabModel = (tabID: string | undefined, name: string) => {
    const ref = mockModelRef(name);
    const label = mockModelLabel(ref);
    let applied = false;
    mockTabs = mockTabs.map((tab) => {
      const match = tabID ? tab.id === tabID : tab.active;
      if (!match) return tab;
      applied = true;
      return { ...tab, label };
    });
    if (!applied && mockTabs.length > 0) {
      mockTabs = mockTabs.map((tab, index) => (index === 0 ? { ...tab, label } : tab));
    }
  };
  const mockArchivedSessionIDs = new Set<string>();
  const mockPurgedSessionIDs = new Set<string>();
  mockTabs = mockTabs.map(tab => ({ ...tab, ...mockTopicIdentity(tab.topicId, tab.sessionPath) }));
  const mockSessionIDForNode = (node: ProjectNode) => {
    // Dynamically added fixture rows allocate the same immutable mock identity
    // as the initial fixture tree.
    node.session ??= mockTopicIdentity(node.topicId || node.key, node.sessionPath).session!;
    return node.session.sessionId;
  };
  for (const parent of mockProjectTree) {
    for (const node of projectChildren(parent)) mockSessionIDForNode(node);
  }
  const mockWorkspaceID = (node: ProjectNode) => node.kind === "global_folder" ? "global" : `project-${(node.root || node.key).replace(/[^a-zA-Z0-9._-]/g, "-")}`;
  const mockWorkspaceSnapshot = (): WorkspaceSnapshot => ({
    generation: 1,
    workspaces: mockProjectTreeForDisplay().filter((node) => node.kind === "project" || node.kind === "global_folder").map((node) => ({
      id: mockWorkspaceID(node), root: node.root || "", title: node.label,
      sessionIds: projectChildren(node).map(mockSessionIDForNode), visible: true, createdAt: 0, updatedAt: 0,
    })),
    archivedSessionIds: [...mockArchivedSessionIDs], pendingCreates: [],
  });
  const navigation = {
    async openGlobalSession(_topicID: string) {
      const existing = mockTabs.find((tab) => tab.scope === "global" && tab.topicId === _topicID);
      if (existing) {
        setMockActiveTab(existing.id);
        return { ...existing, active: true };
      }
      const defaultToolApprovalMode = normalizeToolApprovalMode(settings.defaultToolApprovalMode);
      const tab: TabMeta = {
        id: "tab_" + Date.now(),
        scope: "global",
        workspaceRoot: globalWorkspaceRoot,
        workspaceName: "Global",
        workspacePath: globalWorkspaceRoot,
        topicId: _topicID,
        topicTitle: topicLabel(_topicID, "Global"),
        ...mockTopicIdentity(_topicID),
        label: mockModelLabel(settings.defaultModel),
        ready: true,
        running: false,
        mode: normalizeMode("normal"),
        collaborationMode: "normal",
        toolApprovalMode: defaultToolApprovalMode,
        active: true,
        cwd: globalWorkspaceRoot,
      };
      mockTabs = [...mockTabs.map((item) => ({ ...item, active: false })), tab];
      return { ...tab };
    },
    async openTopicSession(scope: string, workspaceRoot: string, topicID: string, sessionPath: string) {
      const tab = scope === "project"
        ? await getApp().OpenProjectTab(workspaceRoot, topicID)
        : await this.openGlobalSession(topicID);
      const active = { ...tab, sessionPath, ...mockTopicIdentity(topicID, sessionPath) };
      mockTabs = mockTabs.map((item) => (item.id === tab.id ? active : item));
      return { ...active };
    },
    async ensureBlankSession(scope: string, workspaceRoot: string) {
      const targetScope = scope === "project" && workspaceRoot ? "project" : "global";
      const targetRoot = targetScope === "project" ? workspaceRoot : "";
      const existing = mockTabs.find((tab) =>
        tab.scope === targetScope &&
        (targetScope === "global" || tab.workspaceRoot === targetRoot) &&
        !tab.running &&
        mockTopicIsBlank(tab.topicId)
      );
      if (existing) {
        setMockActiveTab(existing.id);
        return { ...existing, active: true };
      }
      const topic = await getApp().CreateTopic(targetScope, targetRoot, "");
      return targetScope === "global" ? this.openGlobalSession(topic.id) : getApp().OpenProjectTab(targetRoot, topic.id);
    },
  };

  return {
    get tabs() { return mockTabs; },
    set tabs(next: TabMeta[]) { mockTabs = next; },
    get cwd() { return cwd; },
    removeWorkspace(path: string) { workspaces = workspaces.filter(p => p !== path); },
    globalWorkspaceRoot, settings, ensureMockGlobalFolder, mockProjectTree, cloneProjectTree,
    mockTopicIsBlank, findMockTopic, mockWorkspaceSnapshot, mockArchivedSessionIDs,
    mockPurgedSessionIDs, mockProjectTreeForDisplay, mockWorkspaceID, projectChildren,
    mockSessionIDForNode, mockTopicRunsInScenario, mockHistoryPage, readMockHistory,
    setMockTabRunning, currentMockTurnTabId, emitMockTurnStarted, emitMockTurnDone, emitMockPrompt,
    inboxQueuePreview, recoveryMock, mockInteractions, drainMockApprovalPreviews, benchMock,
    benchFixturesPromise, sessions, trashedSessions, mockSwitchWorkspace, mockModelsForTab,
    setMockTabModel, restoreMockPrunedTab, topicLabel, mockModelLabel, navigation, pruneMockTabsTo,
    setMockActiveTab, queueMockTopicRuntime, setMockProjectPinned, deleteMockTopic,
    setMockTopicPinned, approvals,
  };
}
