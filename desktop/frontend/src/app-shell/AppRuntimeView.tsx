import { lazy, Suspense, useMemo, useState, useLayoutEffect, type CSSProperties } from "react";
import { ArrowLeft, ListChecks, Settings } from "lucide-react";
import { DockNavigation } from "./dockNavigation";
import { useTeamSeat } from "../lib/useTeamSpeaker";
import { isPendingExchange } from "../lib/teamActivity";
import { TeamDeliveryProvider } from "../components/TeamDelivery";
import { useFileNavigationRuntime } from "../app-runtime/useFileNavigationRuntime";
import { fileNavigationKey } from "../lib/fileNavigationOwner";
import { useActivityBarStore } from "../store/activityBar";
import { ShellExpandProvider } from "../lib/shellExpand";
import { UpdaterProvider } from "../lib/useUpdater";
import type { State } from "../lib/useController";
import type { TabMeta } from "../lib/types";
import type { Translator } from "../lib/i18n";
import type { useAppRuntimeAdapter } from "../app-runtime/useAppRuntimeAdapter";
import type { useNavigationSurface } from "../lib/useNavigationSurface";
import type { useAppShellStores } from "../app-runtime/useAppShellStores";
import type { useAppSessionComposition } from "../app-runtime/useAppSessionComposition";
import type { useAppNavigationComposition } from "../app-runtime/useAppNavigationComposition";
import type { HistoryViewState } from "../app-runtime/historyViewProjection";
import { ShellHotkeys, TextSizeHotkeys } from "./HotkeyRegistrations";
import { WindowChromeLifecycle } from "../app-runtime/WindowChromeLifecycle";
import { StartupGateLifecycle } from "../app-runtime/StartupGateLifecycle";
import { AppRuntimeEffects } from "../app-runtime/AppRuntimeEffects";
import { ThemeBackground } from "../components/ThemeBackground";
import { useTopicbarHeightVar } from "../lib/useTopicbarHeightVar";
import { SidebarRegion } from "./SidebarRegion";
import { TopicbarRegion } from "./TopicbarRegion";
import { buildTopicbarView, TopicbarActionsStack } from "./TopicbarActionsStack";
import { DockToggleButton } from "./DockToggleButton";
import { SessionStatusBanners } from "./SessionStatusBanners";
import { ChatPaneRegion } from "./ChatPaneRegion";
import { WorkspaceChangesProvider } from "../components/WorkspaceChangesProvider";
import { DecisionFooterRegion } from "./DecisionFooterRegion";
import { WorkspaceDockRegion } from "./WorkspaceDockRegion";
import { AppBottomRegions } from "./AppBottomRegions";
import { AppOverlayHost } from "./AppOverlayHost";
import { buildAppShellClassNames, buildSessionStatusBannerProps, buildSidebarRegionProps } from "./chromeRegionBuilders";
import { buildBottomRegionsProps, buildWorkspaceDockProps } from "./dockRegionBuilders";
import { buildOverlayHostProps } from "./overlayBuilders";
import { buildComposerSurface, buildDecisionFooterSurface, buildFooterTodo, buildFooterUndo } from "./decisionFooterBuilders";
import { submitBlockReason } from "../lib/sessionAvailability";

const WindowsWindowControls = lazy(() => import("./WindowsWindowControls").then((module) => ({ default: module.WindowsWindowControls })));
const ConversationStatusPanel = lazy(() => import("../components/ConversationStatusPanel").then(module => ({ default: module.ConversationStatusPanel })));
const TeamGroupChat=lazy(()=>import("../components/TeamGroupChat").then(module=>({default:module.TeamGroupChat})));
const TeamSecretRequestCards=lazy(()=>import("../components/TeamSecretSettings").then(module=>({default:module.TeamSecretRequestCards})));

const WORKSPACE_RESIZER_WIDTH = 8;
const SHOW_CONTEXT_DOCK = true;

const ManualSessionRecovery = lazy(() => import("../components/ManualSessionRecovery").then(module => ({ default: module.ManualSessionRecovery })));
type Runtime = ReturnType<typeof useAppRuntimeAdapter>;
type Shell = ReturnType<typeof useAppShellStores>;
type SessionComposition = ReturnType<typeof useAppSessionComposition>;
type NavigationComposition = ReturnType<typeof useAppNavigationComposition>;
type LiveStore = Runtime["snapshot"]["liveStore"];

export type AppRuntimeViewProps = {
  core: {
    state: State;
    activeTab: TabMeta | undefined;
    activeTabId: string | undefined;
    liveStore: LiveStore;
    surface: ReturnType<typeof useNavigationSurface>;
    t: Translator;
    locale: string;
    onOpenLink: (url: string) => void;
  };
  shell: Shell;
  session: SessionComposition;
  navigation: NavigationComposition;
  runtime: Runtime;
  local: {
    tasksOpen: false | "session" | "all";
    setTasksOpen: React.Dispatch<React.SetStateAction<false | "session" | "all">>;
    tabRevealSignal: number;
    histView: HistoryViewState | null;
    projectRevision: number;
    dockRefreshKey: number;
    composerFileRefRefreshKey: string;
    refreshComposerFileRefs: () => void;
    terminalContentVisible: boolean;
    terminalFitEnabled: boolean;
    prefetchTerminalPanel: () => void;
  };
};

/**
 * Pure assembly of the App shell tree: every region receives its props from
 * the session/navigation composition bags and the caller's stores. No hooks
 * beyond value memoization live here; ownership stays in the compositions.
 */
export function AppRuntimeView(props: AppRuntimeViewProps) {
  const [dockNavigation] = useState(() => new DockNavigation());
  const fileNavigation = useFileNavigationRuntime();
  useLayoutEffect(() => dockNavigation.attach(), [dockNavigation]);
  useLayoutEffect(() => useActivityBarStore.subscribe(state => dockNavigation.reconcile(state.tabs.map(tab => tab.id))), [dockNavigation]);
  // The open dock tabs are the set of live records: closing a tab, or switching
  // to a project whose tab list has none of them, ends those records. A session
  // change inside one project keeps the dock and only rebinds its credentials.
  useLayoutEffect(() => {
    const retain = () => fileNavigation.retain(
      useActivityBarStore.getState().tabs.map(tab => fileNavigationKey({ sessionTabId: "", dockTabId: tab.id })),
    );
    retain();
    return useActivityBarStore.subscribe(retain);
  }, [fileNavigation]);
  useTopicbarHeightVar();
  const { core, shell, session, navigation, runtime, local } = props;
  const { state, activeTab, activeTabId, t, locale } = core;
  const { windowsFramelessChrome, mainWindowMaximised } = shell;
  const {
    conversationView, visibleRuntimeState,
    surfaceWorkspacePanelRenderable, surfaceWorkspacePanelGridOpen, surfaceWorkspacePanelOverlay, terminalSurfaceOpen,
    controllerReady, decisionSurface, visibleDecisionSurface, composerSurfaceHidden,
    shellGeometry, appRef, layoutRef, footerHeight, footerRef,
  } = session;
  const { chromeCommands, navigationCommands } = navigation;
  const activeTeamGroup=shell.page.kind==="workspace"?shell.page.teamGroupID:undefined;
  const teamDelivery = shell.page.kind === "workspace" ? shell.page.teamDelivery : undefined;
  const deliveryChat = activeTeamGroup || (!activeTab?.teamGroupId ? activeTab?.teamAgentId : undefined);
  const teamSeat = useTeamSeat(activeTab?.teamAgentId,activeTeamGroup);
  const {speaker:memberSpeaker,view:memberTeam}=teamSeat;
  const group = activeTeamGroup && memberTeam
    ? [...memberTeam.roster.groups,...memberTeam.roster.retiredGroups].find(g=>g.id===activeTeamGroup) : undefined;
  const seatGroup=activeTab?.teamGroupId;
  const groupBackLabel=t(activeTabId?"team.backFromGroup":"settings.backToWorkspace");
  const seatLabel=seatGroup?t("team.groupSeat",{name:memberTeam?.roster.groups.find(g=>g.id===seatGroup)?.name||t("team.groupChat")}):undefined;
  const managedGroup=group&&memberTeam?.roster.groups.includes(group);
  const teamMember = activeTab?.teamAgentId ? {
    groupLabel:seatLabel,
    ...(memberSpeaker ?? { id: activeTab.teamAgentId, name: t("team.member") }),
    onManage: () => chromeCommands.openTeamSettings({kind:"agent",id:activeTab.teamAgentId!}),
    onActivity: () => chromeCommands.openTeamSettings({kind:"section",section:"activity"}),
    pending: memberTeam?.exchanges?.filter(x=>(x.from===activeTab.teamAgentId||x.to===activeTab.teamAgentId)&&isPendingExchange(x)).length,
  } : undefined;
  const runtimeTransitioning = core.surface.transitioning;
  const showFirstLaunchWelcome = session.transcript.emptyHero && (shell.providerSetupNeeded || !activeTabId);
  const browserPreviewChrome = navigation.browserPreviewChrome;
  const workspaceContextProject = Boolean(activeTab?.scope === "project" && activeTab.workspaceRoot);
  const workspaceContextRoot = workspaceContextProject
    ? (activeTab?.workspaceRoot ?? state.meta?.workspaceRoot ?? state.meta?.cwd ?? "")
    : "";

  const workbenchChromeHidden = true;
  const sidebarClassName = [
    "sidebar",
    shell.sidebarCollapsed ? "sidebar--collapsed" : "",
    "sidebar--workbench",
  ].filter(Boolean).join(" ");
  const startupSplashHold = !activeTabId && state.meta?.ready !== true && !state.meta?.startupErr;

  const layoutStyle = useMemo(
    () =>
      ({
        "--sidebar-expanded-width": `${shellGeometry.sidebarRenderWidth}px`,
        "--chat-min-width": `${shellGeometry.chatReservedWidth}px`,
        "--workspace-width": `${shellGeometry.workspacePanelRenderWidth}px`,
        "--workspace-resizer-width": `${WORKSPACE_RESIZER_WIDTH}px`,
        "--terminal-height": `${terminalSurfaceOpen ? shell.liveTerminalHeight ?? shellGeometry.terminalRenderHeight : 0}px`,
      }) as CSSProperties,
    [shellGeometry.chatReservedWidth, shell.liveTerminalHeight, shellGeometry.sidebarRenderWidth, shellGeometry.terminalRenderHeight, terminalSurfaceOpen, shellGeometry.workspacePanelRenderWidth],
  );

  const shellClassNames = buildAppShellClassNames({
    platform: shell.desktopPlatform,
    windowsFrameless: windowsFramelessChrome,
    browserPreview: browserPreviewChrome,
    sidebarCollapsed: shell.sidebarCollapsed,
    sidebarResizing: shell.sidebarResizing,
    dockGridOpen: surfaceWorkspacePanelGridOpen&&!activeTeamGroup,
    dockOverlay: surfaceWorkspacePanelOverlay&&!activeTeamGroup,
    terminalOpen: terminalSurfaceOpen,
    terminalResizing: shell.terminalResizing,
    dockOpen: shell.workspacePanelOpen,
    dockMaximized: shell.workspacePanelMaximized,
    dockResizing: shell.workspacePanelResizing,
  });
  const footerTodo = buildFooterTodo({
    show: session.todoPanel.showTodos,
    identity: session.todoPanel.scopedTodoBatch,
    todos: session.todoPanel.todos,
    running: visibleRuntimeState.running,
    pendingPrompt: visibleRuntimeState.pendingPrompt,
    continueReady: Boolean(activeTabId && !activeTab?.readOnly && controllerReady),
    onContinue: session.todoPanel.handleTodoContinue,
    onDismiss: session.todoPanel.dismissTodos,
  });
  const footerUndo = buildFooterUndo({ rewindState: session.sessionUndo.rewindState, activeTabId, onUndo: session.sessionUndo.handleUndoRewind });
  const decisionFooterSurface = buildDecisionFooterSurface({
    view: {
      surface: visibleDecisionSurface,
      activeTabId,
      cwd: state.meta?.cwd,
      workspaceScopeKey: session.workspaceScopeKey,
      approval: state.approval,
      ask: state.ask,
      mcpInteraction: state.mcpInteraction,
      extensionForm: state.extensionForm,
      workspaceConflict: session.workspaceConflict,
      toolApprovalMode: session.profileProjection.toolApprovalMode,
      insertRequest: session.insertCommands.activePlanRevisionInsertRequest,
    },
    prompts: session.promptCommands,
    extension: session.extensionSurface,
    tabs: session.tabBarCommands,
    clear: session.clearCommands,
    onStop: session.controlCommands.handleStopActive,
    cancelWorkspaceConflict: session.controlCommands.cancelWorkspaceConflict,
    onOpenLink: core.onOpenLink,
    onRevisionActiveChange: session.insertCommands.handleRevisionActiveChange,
    t,
  });

  return (
    <ShellExpandProvider>
    <UpdaterProvider>
    <WorkspaceChangesProvider tabId={activeTabId ?? ""} scopeKey={session.workspaceScopeKey}
      enabled={Boolean(activeTabId && controllerReady && !runtimeTransitioning && state.meta?.cwd && !shell.managementActive && !session.transcript.emptyHero&&!activeTeamGroup)}
      running={state.running}>
    <ShellHotkeys enabled={!activeTeamGroup}/>
    <TextSizeHotkeys />
    <WindowChromeLifecycle />
    <StartupGateLifecycle />
    <AppRuntimeEffects
      running={state.running && !state.runtimeStateSnapshot?.maintenance}
      onEvent={session.runtimeEventCommands.handleRuntimeEvent}
      onReady={session.runtimeEventCommands.handleRuntimeReady}
      onRebuilt={session.runtimeEventCommands.handleRuntimeRebuilt}
    />
      <div
        ref={appRef}
        onDoubleClickCapture={chromeCommands.handleChromeTitlebarDoubleClick}
        className={shellClassNames.app}
    >
      <ThemeBackground />
      <div
        ref={layoutRef}
        className={shellClassNames.layout}
        style={layoutStyle}
      >
        {(!activeTeamGroup || (managedGroup && !group?.archived && memberTeam?.writable)) && <a className="skip-to-composer" href="#composer-input">
          {t("shortcuts.skipToComposer")}
        </a>}

        <SidebarRegion {...buildSidebarRegionProps({
          className: sidebarClassName,
          shell,
          t,
          geometry: shellGeometry,
          projectTree: {
            activeTab: activeTab,
            refreshSignal: local.projectRevision,
            searchExpanded: shell.sidebarSearchOpen, searchFocusSignal: shell.sidebarSearchFocusSignal,
            onSearchExpandedChange: chromeCommands.setSidebarSearchVisible,
            showShortcutBadges: navigation.topicShortcuts.showTopicBadges, shortcutPlatform: shell.desktopPlatform,
            onVisibleTopicsChange: navigation.topicShortcuts.handleVisibleTopicsChange,
          },
          topics: navigation.projectTopicCommands,
          paletteShortcut: navigation.commandPaletteShortcut,
          commands: {
            onNewSession: () => void navigationCommands.handleNewTab(),
            onOpenPalette: () => void navigation.paletteCommands.openPalette(),
            onOpenTrash: () => void navigation.historyCommands.openTrash(),
            onOpenAutomation: () => shell.openPage({ kind: "automation" }),
            onOpenSettings: chromeCommands.openSidebarSettings,
            onOpenTopic: navigationCommands.handleOpenTopic,
            onOpenTeamAgent:id=>void navigationCommands.handleOpenTeamAgent(id),
            onCreateTeamAgent:()=>chromeCommands.openTeamSettings({kind:"agent",id:""}),
            onOpenTeamGroup:navigationCommands.handleOpenTeamGroup,
          },
        })} />

        <TopicbarRegion view={buildTopicbarView({
            t, locale, activeTab: activeTeamGroup?undefined:activeTab, cwd: state.meta?.cwd,
            teamMemberName: activeTeamGroup?undefined:teamMember?.name, teamSeatLabel:seatLabel,
            draft:activeTeamGroup?{title:group?.name||t("team.groups"),workspaceLabel:t("team.groupChat")}:undefined,
            chromeHidden: workbenchChromeHidden||!!activeTeamGroup, windowsBrand: windowsFramelessChrome,
            automationReturn: shell.automationReturn,
            sidebar: { title: navigation.sidebarToggleTitle, blocked: navigation.sidebarExpandBlocked, pressed: shell.sidebarTogglePressed, collapsed: shell.sidebarCollapsed },
            rename: { editing: !activeTeamGroup&&navigation.projectTopicCommands.topicbarEditing, draft: navigation.projectTopicCommands.topicTitleDraft },
          })} commands={{
            openAutomation: () => shell.openPage({ kind: "automation" }), toggleSidebar: shellGeometry.toggleSidebar,
            setTitleDraft: navigation.projectTopicCommands.setTopicTitleDraft, commitRename: navigation.projectTopicCommands.commitActiveTopicRename, cancelRename: navigation.projectTopicCommands.cancelActiveTopicRename,
            startRename: navigation.projectTopicCommands.startActiveTopicRename, openWorktree: navigation.worktreeMergeCommands.openWorktreeMerge,
          }}>
            {activeTeamGroup?<div className="team-chat__actions team-topic-actions">
              {seatGroup!==activeTeamGroup&&<button className="btn btn--small" type="button"
                title={groupBackLabel} aria-label={groupBackLabel} onClick={()=>shell.enterConversation()}>
                <ArrowLeft size={15} aria-hidden="true"/><span>{groupBackLabel}</span>
              </button>}
              <button className="btn btn--small" type="button" title={t("team.tabActivity")} aria-label={t("team.tabActivity")} onClick={()=>chromeCommands.openTeamSettings({kind:"section",section:"activity"})}>
                <ListChecks size={15} aria-hidden="true"/><span>{t("team.tabActivity")}</span>
              </button>
              <button className="btn btn--small" type="button" title={t(managedGroup?"team.groupSettings":"team.manage")} aria-label={t(managedGroup?"team.groupSettings":"team.manage")}
                onClick={()=>chromeCommands.openTeamSettings(managedGroup?{kind:"group",id:activeTeamGroup}:{kind:"section",section:"roster"})}>
                <Settings size={15} aria-hidden="true"/><span>{t(managedGroup?"team.groupSettings":"team.manage")}</span>
              </button>
            </div>:seatGroup?<button type="button" className="btn btn--small" onClick={()=>navigationCommands.handleOpenTeamGroup(seatGroup)}>
              <ArrowLeft size={15} aria-hidden="true"/>{t("team.returnGroup")}
            </button>:<TopicbarActionsStack
              t={t}
              activeTab={activeTab}
              activeTabId={activeTabId}
              dismissSignal={shell.transientOverlayDismissSignal}
              sessionHasContent={session.sessionHasContent}
              exportCommands={session.sessionExportCommands}
              terminal={{ toggle: session.terminalPanelCommands.toggleTerminalPanel, open: shell.terminalPanelOpen, prefetch: local.prefetchTerminalPanel }}
              tasksOpen={local.tasksOpen}
              setTasksOpen={local.setTasksOpen}
              onCloseTasks={() => local.setTasksOpen(false)}
              onOpenTaskSession={navigationCommands.openTaskMonitorSession}
              dockToggle={<DockToggleButton renderable={surfaceWorkspacePanelRenderable} t={t} onToggle={session.workspacePanelCommands.toggleWorkspacePanel} />}
            />}
          </TopicbarRegion>

        <section className={`chat-pane${session.transcript.emptyHero&&!activeTeamGroup ? " chat-pane--creation-empty" : ""}`}>
          <TeamDeliveryProvider value={{
            team:memberTeam,
            intent:teamDelivery?.chatId === deliveryChat ? teamDelivery : undefined,
            openChat:target=>target.kind==="group"?navigationCommands.handleOpenTeamGroup(target.id, target.delivery):void navigationCommands.handleOpenTeamAgent(target.id, target.delivery),
            openSection:(section,recordId)=>chromeCommands.openTeamSettings({kind:"section",section,recordId}),
          }}>
          {!activeTeamGroup&&activeTabId&&activeTab?.sessionId?.startsWith("desktop-team-")&&<Suspense fallback={null}><TeamSecretRequestCards key={activeTabId} tabID={activeTabId} onManage={recordId=>chromeCommands.openTeamSettings({kind:"section",section:"secrets",recordId})}/></Suspense>}
          {activeTeamGroup?<Suspense fallback={<p role="status">{t("settings.loading")}</p>}><TeamGroupChat key={activeTeamGroup} groupID={activeTeamGroup} team={teamSeat} onRevealSeat={id=>void session.tabBarCommands.revealBackgroundRuntime(id)}/></Suspense>:<>
          <SessionStatusBanners {...buildSessionStatusBannerProps({
            t,
            activeTab,
            leaseBlocked: session.leaseBlockedTab ? { tabId: session.leaseBlockedTab.id, message: session.leaseBlockedTab.runtime!.issue!.message } : null,
            meta: state.meta,
            configWarnings: shell.preferences.configLoadWarnings,
            dismissConfigWarnings: shell.preferences.dismissConfigWarnings,
            updateChecksEnabled: shell.preferences.startupUpdateChecksEnabled === true,
            shell,
            banners: session.bannerCommands,
            onboarding: navigation.onboardingCommands,
          })} providerSetupInWelcome={showFirstLaunchWelcome && !composerSurfaceHidden && !decisionSurface}
          startupError={navigationCommands.manualCreation && navigationCommands.manualCreation.operation?.phase !== "ready" ? undefined : state.meta?.startupErr}
          />

          {!session.transcript.emptyHero && controllerReady && !runtimeTransitioning && <Suspense fallback={null}><ConversationStatusPanel
            key={session.workspaceScopeKey}
            tabId={activeTabId ?? ""}
            scopeKey={session.workspaceScopeKey}
            workspaceRoot={activeTab?.workspaceRoot || state.meta?.cwd || ""}
            readOnly={Boolean(activeTab?.readOnly)}
            running={state.running}
            dockOpen={shell.workspacePanelOpen}
            approvalPending={Boolean(state.approval)}
            goal={state.meta?.goal || ""}
            goalView={state.meta?.goalView}
            goalRuntime={state.meta?.goalRuntime}
            todos={session.todoPanel.todos}
            planText={state.approval?.kind === "plan" ? state.approval.subject : undefined}
            jobs={state.jobs}
            tabs={session.tabMetas}
            onPauseGoal={session.goalActions.pauseGoal}
            onResumeGoal={session.goalActions.resumeGoal}
            onContinueTodos={session.todoPanel.handleTodoContinue}
            onOpenAutomation={() => shell.openPage({ kind: "automation" })}
            onOpenTopic={(...args) => { void navigationCommands.handleOpenTopic(...args); }}
            onCancelJob={session.controlCommands.cancelRuntimeJob}
            onOpenChanges={() => session.turnVerificationCommands.openTurnChanges()}
          /></Suspense>}
          <ChatPaneRegion
            t={t}
            transcript={{
              state,
              items: session.transcript.visibleTranscriptItems,
              assistantSpeaker:session.transcript.assistantSpeaker,
              tabId: session.transcript.visibleTranscriptTabId,
              geometrySessionKey: session.transcript.visibleTranscriptGeometryKey,
              footerHeight,
              invocationMetadata: session.transcript.visibleTranscriptTabId ? session.invocation.invocationMetadataByTab[session.transcript.visibleTranscriptTabId] : undefined,
              surfaceCommitToken: core.surface.surfaceCommitToken,
              liveStore: core.liveStore,
              transcriptHydrating: session.transcript.transcriptHydrating,
              readOnly: Boolean(activeTab?.readOnly),
              controllerReady,
              hydratePlaceholderActive: session.hydratePlaceholderActive,
              clearContextPending: session.clearCommands.clearContextPending,
              emptyHero: session.transcript.emptyHero,
              availability: session.transcript.availability,
              rewind: { stateActive: session.sessionUndo.rewindState != null, committing: session.sessionUndo.rewindCommitting },
            }}
            onRetryHistory={() => runtime.sessionActions.retrySessionHistory(activeTabId)}
            commands={{
              onPrompt: session.transcript.handleTranscriptPrompt,
              onFork: (turnId) => session.sessionUndo.handleForkTurn(turnId),
              onOpenTurnChanges: session.turnVerificationCommands.openTurnChanges,
              onLoadOlderHistory: session.transcript.handleLoadOlderHistory,
              onLoadNewerHistory: session.transcript.handleLoadNewerHistory,
              onNavigateToTurn: session.transcript.handleNavigateToTurn,
              onSurfacePaintReady: session.transcript.handleSurfacePaintReady,
            }}
          />
          <DecisionFooterRegion
            hidden={false}
            firstLaunch={showFirstLaunchWelcome ? {
              configured: !shell.providerSetupNeeded,
              addingProject: navigation.projectTopicCommands.addingProject,
              onConfigureProvider: shell.providerSetupNeeded ? navigation.onboardingCommands.chooseOnboardingProvider : () => void navigationCommands.startInitialConversation(),
              onChooseProject: () => void navigation.projectTopicCommands.onAddProject(),
            } : undefined}
            creationNotice={<Suspense fallback={null}>
              <ManualSessionRecovery
                key={`${runtime.navigation.currentNavigationIntent()}:${activeTab?.session?.sessionId ?? ""}`}
                sessionId={core.surface.surface?.phase === "source-retained" ? undefined : activeTab?.session?.sessionId}
                attempt={navigationCommands.manualCreation}
                onRetry={navigationCommands.retryCreation}
                onNew={navigationCommands.handleNewTab}
                onChooseProject={navigation.projectTopicCommands.onAddProject}
              />
            </Suspense>}
            className={["footer", terminalSurfaceOpen ? "footer--compact" : "", visibleDecisionSurface ? "footer--decision" : "" ].filter(Boolean).join(" ")}
            footerRef={footerRef}
            style={core.surface.surface?.phase === "source-retained" && footerHeight > 0 ? { height: footerHeight, minHeight: footerHeight, boxSizing: "border-box" } : undefined}
            todo={footerTodo}
            undo={footerUndo}
            decision={decisionFooterSurface}
            composer={buildComposerSurface({
              teamMember,
              empty: { onCreate: () => void navigationCommands.handleNewTab(), onChooseProject: () => void navigation.projectTopicCommands.onAddProject(), addingProject: navigation.projectTopicCommands.addingProject },
              view: {
                hidden: composerSurfaceHidden,
                inert: runtimeTransitioning,
                targetInputReady: Boolean(activeTab?.session) && core.surface.surface?.phase === "target-masked"
                  && !state.backendActivationPending,
                hero: session.transcript.emptyHero,
                headline: t("welcome.setup.title"),
                rewindCommitting: session.sessionUndo.rewindCommitting,
                messageActionPending: state.messageAction != null,
                decisionActive: Boolean(decisionSurface),
                controllerReady: controllerReady && session.transcript.availability.kind === "ready",
                submitDisabledReason: submitBlockReason(session.transcript.availability, t),
                showContextWindowRing: false,
              },
              base: conversationView.composer,
              tab: activeTab,
              tabId: activeTabId,
              profile: session.profileProjection,
              router: session.routerCommands,
              modes: session.modeActions,
              goals: session.goalCommands,
              goalActions: session.goalActions,
              modelSwitch: session.controllerProfileCommands,
              inserts: session.insertCommands,
              control: session.controlCommands,
              localLiveStore: core.liveStore,
              onInvocationMetadataChange: session.invocation.handleInvocationMetadataChange,
              onCycleMode: session.cycleMode,
              transientDismissSignal: shell.transientOverlayDismissSignal,
              sessionKey: session.composerSessionKey,
              workspaceScopeKey: session.workspaceScopeKey,
              workspaceContext: {
                scope: workspaceContextProject ? "project" : "global",
                workspaceRoot: workspaceContextRoot,
                workspaceName: workspaceContextProject
                  ? activeTab?.workspaceName ?? state.meta?.workspaceName
                  : undefined,
                defaultWorkspaceName: activeTab?.scope === "global" ? activeTab.workspaceName : undefined,
                gitBranch: workspaceContextProject ? state.meta?.gitBranch : undefined,
                tabId: activeTabId,
                scopeKey: session.workspaceScopeKey,
                onSwitchWorkspace: navigation.projectTopicCommands.onAddProject,
                onWorkWithoutProject: () => navigationCommands.openBlankSession("global", ""),
                onRefreshProjects: navigation.projectTopicCommands.refreshProjectsAndTabs,
              },
              fileRefRefreshKey: local.composerFileRefRefreshKey,
              guidance: session.transcript.latestGuidanceConsumed,
            })}
          />
          </>}
          </TeamDeliveryProvider>
        </section>

        <WorkspaceDockRegion navigation={dockNavigation} fileNavigation={fileNavigation} workspaceRoot={activeTab?.workspaceRoot ?? state.meta?.cwd ?? ""} {...buildWorkspaceDockProps({
          surface: { renderable: surfaceWorkspacePanelRenderable&&!activeTeamGroup, overlay: surfaceWorkspacePanelOverlay&&!activeTeamGroup, gridOpen: surfaceWorkspacePanelGridOpen&&!activeTeamGroup },
          showContext: SHOW_CONTEXT_DOCK,
          t,
          context: conversationView.context,
          sessionTurns: session.sessionTurns,
          contextRefreshKey: local.dockRefreshKey + visibleRuntimeState.contextPanelSeq,
          workspaceKey: session.workspaceTreeMemoryKey,
          workspaceScopeKey: session.workspaceScopeKey,
          mode: shell.rightDockMode,
          meta: state.meta,
          tabId: activeTabId,
          completionSummary: state.completionSummary,
          turnStartAt: state.turnStartAt,
          layout: { treeWidth: shell.rightDockTreeWidth, previewWidth: shell.rightDockPreviewWidth, maximized: shell.workspacePanelMaximized },
          geometry: shellGeometry,
          panels: session.workspacePanelCommands,
          inserts: session.insertCommands,
          verification: session.turnVerificationCommands,
          onFileTreeRefresh: local.refreshComposerFileRefs,
          onSessionRevertCommitted: session.sessionUndo.handleSessionRevertCommitted,
          onOpenInTerminal: session.terminalPanelCommands.openTerminalForPath,
        })} />
        <AppBottomRegions {...buildBottomRegionsProps({
          t,
          chatSurfaceVisible: session.chatSurfaceVisible&&!activeTeamGroup,
          surfaceOpen: terminalSurfaceOpen&&!activeTeamGroup,
          contentVisible: local.terminalContentVisible,
          readOnly: Boolean(activeTab?.readOnly),
          tabId: activeTabId,
          meta: state.meta,
          fitEnabled: local.terminalFitEnabled,
          liveTerminalHeight: shell.liveTerminalHeight,
          geometry: shellGeometry,
          terminal: {
            onClose: session.terminalPanelCommands.closeTerminalPanel,
            onAddOutput: (sessionId) => void session.insertCommands.addTerminalOutputToComposer(sessionId),
            onAddToChat: session.insertCommands.addTerminalSelectionToComposer,
          },
          status: !session.statusBarVisible||activeTeamGroup ? undefined : {
            base: conversationView.status,
            rewindCommitting: session.sessionUndo.rewindCommitting,
            sessionTurns: session.sessionTurns,
            labelStyle: shell.preferences.statusBarStyle,
            items: shell.preferences.statusBarItems,
            extensionStatuses: session.extensionStatusList,
            onCancelJob: runtime.composer.cancelJob,
            onCancelRuntimeJob: session.controlCommands.cancelRuntimeJob,
            onRevealRuntime: session.tabBarCommands.revealBackgroundRuntime,
          },
        })} />
      </div>

      <AppOverlayHost {...buildOverlayHostProps({
        t,
        running: state.running,
        histView: local.histView,
        pageKind: shell.page.kind,
        activeTab,
        activeTabId,
        cwd: state.meta?.cwd,
        paletteItems: navigation.paletteCommands.paletteItems,
        startupSplashHold,
        automationTopic: session.automation.openAutomationTopic,
        shell,
        history: navigation.historyCommands,
        navigation: navigationCommands,
        chrome: chromeCommands,
        onboarding: navigation.onboardingCommands,
        worktree: navigation.worktreeMergeCommands,
        prefillSubagentCommand: session.insertCommands.prefillSubagentCommand,
        sessionActions: {
          previewSession: runtime.sessionActions.previewSession,
        },
        setSettingsTarget: shell.setSettingsTarget,
      })} />
      {windowsFramelessChrome && !browserPreviewChrome && (
        <WindowsWindowControls
          maximised={mainWindowMaximised}
          onMinimize={chromeCommands.minimizeMainWindow}
          onToggleMaximize={chromeCommands.toggleMainWindowMaximized}
          onClose={chromeCommands.closeMainWindow}
        />
      )}
    </div>
    </WorkspaceChangesProvider>
    </UpdaterProvider>
    </ShellExpandProvider>
  );
}
