import type { BotChannelBindings } from "./botChannels";
import type { SessionExportBindings } from "./sessionExportBridge";
import type { AttachmentBindings } from "./attachmentBindings";
import type { SessionLifecycleBindings } from "./sessionLifecycleBindings";
import type { ModelSettingsBindings } from "./modelSettingsBridge";
import type { AgentPresetBindings } from "./agentPresets";
import type { TeamHostBindings } from "./teamBindings";
import type {
  BackgroundJobInspection,
  SubagentRunView,
  CancelReceipt,
  ChatFileReferenceRequest,
  ChatFileReferenceResult,
  DesktopCommandName,
  HistoryWindowPage,
  HistoryWindowRequest,
  FileBrowserPreviewRequest,
  FileBrowserPreviewResult,
  MarkdownSVGView,
  MessageFieldPage,
  MessageHistoryPage,
  MessageLocation,
  Ref as SessionContentRef,
  SearchHistoryPage,
  SessionArchitectureDiagnostics,
  SessionCreationResult,
  SessionHistoryContentChunk,
  SessionMutationResult,
  SessionRef,
  SessionReferenceList,
  SessionSelector,
  ComposerTarget,
  WorkspaceSessionPage,
  WorkspaceSnapshot,
} from "../generated/desktopContract.generated";
import type { ExactInteractionBindings } from "./exactInteractionBindings";
import type { InvocationRequest } from "./invocationDisplay";
import type { FollowupBindings } from "./pendingFollowup";
import type { InboxQueueBindings } from "./inboxQueueCommands";
import { addBreadcrumb } from "./breadcrumbs";
import { maybeShare } from "./queryCoalesce";
import type { HistoryCatalogBindings } from "./historyCatalogBridge";
import type { TaskCatalogBindings } from "./taskCatalogBridge";
import type { BlankProjectBindings } from "./blankProjectBridge";
import type { SessionTitleBindings } from "./mockSessionTitle";
import type { ForkTargetsBindings } from "./forkTargets";
import type { ToolRecoveryBindings } from "./toolRecovery";
import type { ScrollDiagnosticBindings } from "./scrollDiagnosticBridge";
import type { TranscriptProtocolBindings } from "./transcriptProtocol";
import type { SessionReaderBindings } from "./sessionReaderBridge";
import type { MCPAppBindings } from "./mcpAppBridge";
import type { PinnedContextBindings } from "./pinnedContextBridge";
import type {
  TurnChanges,
  TurnFileChange,
  BalanceInfo,
  UsageStatsRange,
  UsageStatsRequest,
  CapabilitiesView,
  CapabilityDiagnosticsReport,
  CredentialDiagnosticReport,
  RuntimeDoctorReport,
  CheckpointMeta,
  CommandInfo,
  ControlResult,
  ContextInfo,
  ContextPanelInfo,
  DirEntry,
  DesktopStartupSettingsView,
  DeliveryWorktreeAvailability,
  IsolatedWorktreeOpenResult,
  WorktreeMergeInspection,
  WorktreeMergeRequest,
  WorktreeMergeResult,
  WorktreeCleanupRequest,
  WorktreeCleanupResult,
  CloseMergedWorktreeTabRequest,
  CloseMergedWorktreeTabResult,
  DroppedItem,
  EffortInfo,
  ExtensionActionView,
  FilePreview,
  ExternalOpenersView,
  HistoryMessage,
  HistoryPage,
  TopicActivationRequest,
  TopicActivationTicket,
  HookConfigView,
  HooksSettingsView,
  JobView,
  ActiveWorkView,
  BackgroundRuntimeView,
  JobCancelBatchView,
  WorkspaceConflictView,
  MCPMarketplaceEntry,
  MCPServerInput,
  MCPInstallResult,
  MCPMarketplaceView,
  MCPToolView,
  MemoryFact,
  MemorySuggestion,
  MemorySuggestionsView,
  MemoryView,
  Meta,
  ModelInfo,
  NetworkView,
  PluginInstallOptions,
  PluginView,
  PermissionSnapshot,
  ProjectTreeOrganizationBindings,
  SessionCatalogBindings,
  PromptHistoryResult,
  ProviderModelCapabilityView,
  ProviderModelCatalogUpdate,
  ProviderView,
  QuestionAnswer,
  ServerView,
  SessionMeta,
  ShellInstallResult,
  SkillsSettingsView,
  SkillSuggestion,
  SlashArgsResult,
  SubagentProfileInput,
  TabMeta,
  TerminalSessionView,
  TerminalWorkspaceView,
  TopicMeta,
  UpdateInfo,
  WorkspaceChangeDetailView,
  WorkspaceChangesView,
  WorkspaceRevisions,
  GitCommitView,
  GitCommitDetailView,
  WorkspaceView,
  SessionClearResult,
} from "./types";
import { desktopHost } from "./desktopHost";
import type { MarkdownImageView } from "./markdownImage";
import type { SessionUIBindings } from "./sessionUIBindings";
import { DESKTOP_COMMANDS } from "../generated/desktopContract.generated";

// The Electron host and the browser mock share this React-to-Go contract.
export type { FileBrowserPreviewRequest, FileBrowserPreviewResult } from "../generated/desktopContract.generated";
export const COMPACT_RATIO_MIN_PERCENT = 30, COMPACT_RATIO_MAX_PERCENT = 85;

export interface DesktopShellStatusView {
  trayState: "probing" | "ready" | "unavailable";
  backgroundCloseAvailable: boolean;
  reason?: string;
}

// AppBindings is checked against the generated desktop host contract (see
// src/generated/desktopContract.generated.ts), so the compiler catches drift
// between the Go binding surface and the frontend mock. After adding or
// renaming a bound method on App, run `cd desktop && go run ./cmd/desktop -emit-contract
// frontend/src/generated`, then `pnpm typecheck` to verify the mock still
// satisfies the contract.
//
// Types for native-feel bindings, used only by AppBindings and the dev mock.
interface NativeConfirmRequest {
  title: string;
  message: string;
  detail: string;
  confirmLabel: string;
  cancelLabel: string;
  destructive: boolean;
}
interface DesktopWindowState {
  width: number;
  height: number;
  x: number;
  y: number;
  maximised: boolean;
}

export interface AppBindings extends SessionUIBindings, AgentPresetBindings, BotChannelBindings, TeamHostBindings {}
// AppBindings is the hand-written React-to-Go contract. _CheckGeneratedBindings
// catches generated methods missing here; update this interface and typecheck.
export interface AppBindings extends AttachmentBindings, SessionExportBindings, SessionLifecycleBindings, ForkTargetsBindings, ToolRecoveryBindings, ModelSettingsBindings, SessionCatalogBindings, ProjectTreeOrganizationBindings, HistoryCatalogBindings, TaskCatalogBindings, BlankProjectBindings, SessionTitleBindings, ScrollDiagnosticBindings, MCPAppBindings, PinnedContextBindings, FollowupBindings, InboxQueueBindings, TranscriptProtocolBindings, SessionReaderBindings, ExactInteractionBindings {
  SavePastedImageForComposerTarget(target: ComposerTarget, dataUrl: string): Promise<string>;
  SavePastedFileForComposerTarget(target: ComposerTarget, name: string, dataUrl: string): Promise<string>;
  SaveClipboardImageForComposerTarget(target: ComposerTarget): Promise<string>;
  AttachDroppedForComposerTarget(target: ComposerTarget, path: string): Promise<DroppedItem>;
  ListDirForTarget(target: ComposerTarget, rel: string): Promise<DirEntry[]>;
  SearchFileRefsForTarget(target: ComposerTarget, query: string): Promise<DirEntry[]>;
  AttachmentDataURLForComposerTarget(target: ComposerTarget, path: string): Promise<string>;
  GetSessionActivityBaseline(selector: SessionSelector): Promise<import("../generated/desktopContract.generated").SessionActivityBaseline>;
  GetWorkspaceSnapshot(): Promise<WorkspaceSnapshot>;
  CreateSession(workspaceId: string): Promise<SessionRef>;
  ForkSession(ref: SessionRef, turnBoundary: string): Promise<SessionRef>;
  ForkSessionTarget(selector: SessionSelector, turnBoundary: string): Promise<SessionRef>;
  CopySessionTarget(selector: SessionSelector, operationId: string): Promise<SessionCreationResult>;
  SessionHistoryPageForTarget(selector: SessionSelector, cursor: string, limit: number): Promise<MessageHistoryPage>;
  SessionHistoryContentForTarget(selector: SessionSelector, ref: SessionContentRef, offset: number): Promise<SessionHistoryContentChunk>;
  LocateSessionMessageForTarget(selector: SessionSelector, messageId: string, snapshot: number): Promise<MessageLocation>;
  SessionMessageFieldForTarget(selector: SessionSelector, messageId: string, version: number, field: string, offset: number, length: number): Promise<MessageFieldPage>;
  SearchSessionHistoryForTarget(selector: SessionSelector, query: string, cursor: string, limit: number): Promise<SearchHistoryPage>;
  SessionHistoryWindowForTarget(selector: SessionSelector, request: HistoryWindowRequest): Promise<HistoryWindowPage>;
  ListWorkspaceSessions(workspaceId: string, query: string, cursor: string, limit: number, includeArchived: boolean): Promise<WorkspaceSessionPage>;
  OpenSession(ref: SessionRef): Promise<HistoryPage>;
  ReadSessionHistory(ref: SessionRef, cursor: string, limit: number): Promise<HistoryPage>;
  RenameCanonicalSession(ref: SessionRef, title: string): Promise<void>;
  SetSessionPinned(selector: SessionSelector, pinned: boolean): Promise<void>;
  ArchiveCanonicalSession(ref: SessionRef): Promise<void>;
  ArchiveSessionTarget(selector: SessionSelector): Promise<SessionMutationResult>;
  RestoreCanonicalSession(ref: SessionRef): Promise<void>;
  RestoreSessionTarget(selector: SessionSelector): Promise<SessionMutationResult>;
  DeleteSessionTarget(selector: SessionSelector): Promise<SessionMutationResult>;
  MoveWorkspaceSession(workspaceId: string, sessionId: string, beforeSessionId: string): Promise<void>;
  MoveSessionTarget(selector: SessionSelector, workspaceId: string, beforeSessionId: string): Promise<SessionMutationResult>;
  RenameWorkspace(workspaceId: string, title: string): Promise<void>;
  SetWorkspaceVisible(workspaceId: string, visible: boolean): Promise<void>;
  MoveWorkspace(workspaceId: string, beforeWorkspaceId: string): Promise<void>;
  GetSessionArchitectureDiagnostics(): Promise<SessionArchitectureDiagnostics>;
  Platform(): Promise<string>;
  // ── Heartbeat ──
  HeartbeatListTasks(): Promise<unknown>;
  HeartbeatReloadTasks(): Promise<unknown>;
  HeartbeatSaveTasks(tasks: unknown): Promise<void>;
  HeartbeatReloadConfig(): Promise<unknown>;
  HeartbeatSaveConfig(update: unknown): Promise<unknown>;
  HeartbeatTriggerNow(id: string): Promise<void>;
  HeartbeatGenerateID(): Promise<string>;
  SubmitToTabWithID(tabID: string, input: string, submissionID: string): Promise<void>;
  StartTurnForTab?(tabID: string, input: string, submissionID: string): Promise<{ turnId: string; status: string; disposition?: "turn_started" | "management_handled"; operationId?: string; runtimeEpoch?: string; submissionId?: string }>;
  SubmitDisplayToTabWithID(tabID: string, display: string, input: string, submissionID: string): Promise<void>;
  SubmitInvocationsToTabWithID(tabID: string, display: string, input: string, invocations: InvocationRequest[], submissionID: string): Promise<void>;
  SubmitInitialGoalToTabWithID(tabID: string, goal: string, display: string, input: string, invocations: InvocationRequest[], collaborationMode: string, toolApprovalMode: string, submissionID: string): Promise<string[]>;
  SubmitEditedDisplayToTabWithID(tabID: string, display: string, input: string, original: string, submissionID: string): Promise<void>;
  RunShellForTab(tabID: string, command: string): Promise<void>;
  Steer(text: string): Promise<void>;
  SteerForTab(tabID: string, text: string): Promise<void>;
  InboxSnapshot(tabID: string): Promise<{
    revision: number;
    paused: boolean;
    recovered: boolean;
    recoveredCount?: number; sessionPath?: string;
    items: Array<{
      id: string;
      intent: string;
      state: string;
      preview: string;
      byteSize: number;
      source?: string;
      position: number;
      blockReason?: string;
    }>;
    itemsCount: number;
    bytes: number;
    maxItems: number;
    maxBytes: number;
  }>;
  SteerInboxItemForTurn(tabID: string, turnID: string, itemID: string): Promise<{
    itemId: string; disposition: string; position: number; paused: boolean; idempotent?: boolean; error?: string;
  }>;
  ReadInboxItem(tabID: string, id: string): Promise<{ id: string; displayText: string; rawText: string; submitText: string }>;
  UpdateInboxItem(tabID: string, id: string, display: string, submit: string): Promise<void>;
  DeleteInboxItem(tabID: string, id: string): Promise<void>;
  MoveInboxItem(tabID: string, id: string, toIndex: number): Promise<void>;
  SetInboxPaused(tabID: string, paused: boolean): Promise<void>;
  RetryInboxItem(tabID: string, id: string): Promise<void>;
  Cancel(): Promise<void>;
  CancelTab(tabID: string): Promise<void>;
  CancelSessionForTab(tabID: string): Promise<CancelReceipt>;
  CancelTabWithInboxItemsResult(tabID: string, itemIDs: string[]): Promise<{ discardedItemIds: string[]; warning?: string }>;
  InterruptTurnForTab(tabID: string, turnID: string): Promise<void>;
  InterruptTurnWithInboxItemsForTab(tabID: string, turnID: string, itemIDs: string[]): Promise<{ discardedItemIds: string[]; warning?: string }>;
  AcceptDeliveryToTab(tabID: string): Promise<void>;
  ResolvePromptForTab?(tabID: string, promptID: string, turnID: string, runtimeEpoch: string, kind: string, answer: {
    questions?: QuestionAnswer[]; allow?: boolean; session?: boolean; persist?: boolean;
    action?: string; feedback?: string; content?: Record<string, unknown> | null;
    generation?: number; permissionRevision?: number;
  }): Promise<void>;
  PendingPromptIdentitiesForTab?(tabID: string): Promise<Array<{ promptId: string; turnId: string; runtimeEpoch?: string; kind: string }>>;
  ReplayPendingPromptsForTab(tabID: string): Promise<void>;
  // Returns auto-allowed prompt ids; unlisted prompts remain pending (#6432).
  SetModeForTab(tabID: string, mode: string): Promise<string[] | void>;
  SetCollaborationModeForTab(tabID: string, mode: string): Promise<void>;
    // Same drained-prompt-id contract as SetModeForTab.
  SetToolApprovalModeForTab(tabID: string, mode: string): Promise<string[] | void>;
  PermissionSnapshotForTab(tabID: string): Promise<PermissionSnapshot>;
  SetPermissionPresetForTab(tabID: string, expectedSessionID: string, preset: string, expectedRevision: number): Promise<PermissionSnapshot>;
  RevokePermissionGrantForTab(tabID: string, scope: string, target: string, expectedRevision: number): Promise<PermissionSnapshot>;
  // Atomically applies the controller-facing composer profile and reports any
  // approval prompts drained by the resulting tool-approval posture.
  SetComposerProfileForTab(tabID: string, collaborationMode: string, toolApprovalMode: string, goal: string): Promise<string[] | void>;
    SetGoalForTab(tabID: string, goal: string): Promise<void>;
  EditGoalForTab(tabID: string, objective: string, maxGoalRounds: number | null): Promise<void>;
  ResumeGoalForTab(tabID: string): Promise<boolean>;
  PauseGoalForTab(tabID: string): Promise<boolean>;
  ClearGoalForTab(tabID: string): Promise<void>;
    CompactForTab(tabID: string): Promise<void>;
  NewSession(): Promise<void>;
  NewSessionForTab(tabID: string): Promise<void>;
  ClearSession(): Promise<SessionClearResult>;
  ClearSessionForTab(tabID: string): Promise<SessionClearResult>;
  // Windowed history paging.
    CheckpointsForTab(tabID: string): Promise<CheckpointMeta[]>;
  PreviewRewindForTab(tabID: string, turn: number, scope: string): Promise<import("./types").RewindPlanView>;
  CommitRewindForTab(tabID: string, planID: string, turn: number, scope: string): Promise<import("./types").RewindResultView>;
  UndoRewindForTab(tabID: string, transactionID: string): Promise<import("./types").RewindResultView>;
  PreviewWorkspaceFileRevertForTab(tabID: string, path: string): Promise<import("./types").RewindPlanView>;
  CommitWorkspaceFileRevertForTab(tabID: string, planID: string, resolution: string): Promise<import("./types").RewindResultView>;
    ForkForTab(tabID: string, turn: number): Promise<TabMeta>;
  ForkWorktreeForTab(tabID: string, turn: number): Promise<import("./forkWorktree").ForkWorktreeResultView>;
    SummarizeFromForTab(tabID: string, turn: number): Promise<void>;
    SummarizeUpToForTab(tabID: string, turn: number): Promise<void>;
  ListSessionReferencesForTarget(target: ComposerTarget, requestID: string): Promise<SessionReferenceList>;
  CancelSessionReferenceRead(requestID: string): Promise<void>;
  ListSessions(): Promise<SessionMeta[]>;
  ListSessionsForTab(tabID: string): Promise<SessionMeta[]>;
  PreviewSession(path: string): Promise<HistoryMessage[]>;
  RenameSession(path: string, title: string): Promise<void>;
  ScanPromptHistory(nonce: string): Promise<PromptHistoryResult>;
  ListWorkspaces(): Promise<WorkspaceView[]>;
  PickWorkspace(): Promise<string>;
  SwitchWorkspace(path: string): Promise<string>;
  RemoveWorkspace(path: string): Promise<void>;
  ContextUsageForTab(tabID: string): Promise<ContextInfo>;
  Balance(): Promise<BalanceInfo>;
  BalanceForTab(tabID: string): Promise<BalanceInfo>;
  UsageStats(req: UsageStatsRequest): Promise<UsageStatsRange>;
  Jobs(): Promise<JobView[]>;
  OpenTaskSessionForTab(tabID: string, taskID: string): Promise<ControlResult>;
  JobsForTab(tabID: string): Promise<JobView[]>;
  InspectBackgroundJobForTab(tabID: string, jobID: string): Promise<BackgroundJobInspection>;
  ListSubagentRunsForTab(tabID: string): Promise<SubagentRunView[]>;
  ReadSubagentHistoryForTab(tabID: string, childRef: string, request: HistoryWindowRequest): Promise<HistoryWindowPage>;
  ReadSubagentMessageForTab(tabID: string, childRef: string, messageID: string, version: number, offset: number): Promise<{ text: string; nextOffset: number }>;
  CancelSubagentForTab(tabID: string, childRef: string): Promise<boolean>;
  RunWorkspaceGitActionForTab(tabID: string, workspaceRoot: string, action: string, message: string): Promise<string>;
  CancelJob(jobID: string): Promise<boolean>;
  CancelJobForTab(tabID: string, jobID: string): Promise<boolean>;
  CancelJobsForTab(tabID: string, jobIDs: string[]): Promise<JobCancelBatchView>;
  ActiveWorkForTab(tabID: string): Promise<ActiveWorkView>;
  BackgroundRuntimes(): Promise<BackgroundRuntimeView[]>;
  RevealBackgroundRuntime(tabID: string): Promise<TabMeta>;
  WorkspaceConflictForTab(tabID: string): Promise<WorkspaceConflictView>;
  RevealWorkspaceWriterForTab(tabID: string): Promise<TabMeta>;
  CloseTabWithPolicy(tabID: string, policy: "keep_running" | "stop_and_close"): Promise<void>;
  ToolResultForTab(tabID: string, toolID: string): Promise<{ name?: string; args: string; output: string; execution?: import("./types").WireShellExecution; mcpApp?: import("./types").MCPAppPresentation; presentedFiles?: import("./types").PresentedFile[] } | null>;
  Meta(): Promise<Meta>;
  MetaForTab(tabID: string): Promise<Meta>;
  Commands(): Promise<CommandInfo[]>;
  Capabilities(): Promise<CapabilitiesView>;
  MCPServers(): Promise<ServerView[]>;
  MCPCapabilityMatrix(): Promise<{
    views: Array<{ id: string; layer: string; state: string; negotiated: boolean; detail: string }>;
    hostProfile: string;
  }>;
  MCPMarketplace(query: string): Promise<MCPMarketplaceView>;
  MCPMarketplaceResolve(registryName: string): Promise<MCPMarketplaceEntry>;
  SkillsSettings(): Promise<SkillsSettingsView>;
  CapabilityDiagnostics(includeSessionRuntime: boolean): Promise<CapabilityDiagnosticsReport>;
  CredentialDiagnostics(probe: boolean): Promise<CredentialDiagnosticReport>;
  RepairCredentials(dryRun: boolean): Promise<CredentialDiagnosticReport>;
  RetryAuthenticationForTab(tabId: string): Promise<NonNullable<TabMeta["authentication"]>>;
  RuntimeDoctor(): Promise<RuntimeDoctorReport>;
  Plugins(): Promise<PluginView[]>;
  SearchPluginCatalog(query: string, topics: boolean): Promise<string>;
  PlanPluginInstall(source: string, options: PluginInstallOptions): Promise<string>;
  InstallPlugin(source: string, options: PluginInstallOptions): Promise<string>;
  RemovePlugin(name: string): Promise<void>;
  SetPluginEnabled(name: string, enabled: boolean): Promise<void>;
  UpdatePlugin(name: string): Promise<string>;
  PluginDoctor(name: string): Promise<PluginView>;
  // Extension UI (stage 8b2): enumerate handshake-declared extension actions
  // for the command palette, invoke one, and deliver a form surface's values
  // (or {cancelled: true} on dismissal) back to the owning sidecar.
  ExtensionActions(tabID: string): Promise<ExtensionActionView[]>;
  InvokeExtensionAction(tabID: string, name: string, args: Record<string, string>): Promise<string>;
  SubmitExtensionForm(tabID: string, pluginID: string, surfaceID: string, values: Record<string, unknown>): Promise<void>;
  InstallMCPServer(input: MCPServerInput): Promise<MCPInstallResult>;
  UpdateMCPServer(name: string, input: MCPServerInput): Promise<void>;
  RemoveMCPServer(name: string): Promise<void>;
  AuthenticateMCPServer(name: string): Promise<void>;
  ReconnectMCPServer(name: string): Promise<void>;
  ClearMCPServerAuthentication(name: string): Promise<void>;
  PickSkillFolder(): Promise<string>;
  PickPluginFolder(): Promise<string>;
  AddSkillPath(path: string): Promise<void>;
  RemoveSkillPath(path: string): Promise<void>;
  SetSkillPathEnabled(path: string, enabled: boolean): Promise<void>;
  RefreshSkills(): Promise<void>;
  ReloadCommands(): Promise<void>;
  SetSkillEnabled(name: string, enabled: boolean): Promise<void>;
  SetSkillImplicitInvocation(enabled: boolean): Promise<void>;
  AvailableSubagentTools(): Promise<MCPToolView[]>;
  CreateSubagentProfile(input: SubagentProfileInput): Promise<string>;
  UpdateSubagentProfile(name: string, scope: string, input: SubagentProfileInput): Promise<void>;
  DeleteSubagentProfile(name: string, scope: string): Promise<void>;
  SetSubagentProfileModel(name: string, ref: string): Promise<void>;
  SetSubagentProfileEffort(name: string, level: string): Promise<void>;
  TrySubagentProfile(input: SubagentProfileInput, task: string): Promise<string>;
  CancelTrySubagentProfile(): Promise<void>;
  SetMCPServerEnabled(name: string, enabled: boolean): Promise<void>;
  SlashArgs(input: string): Promise<SlashArgsResult>;
  ListDir(rel: string): Promise<DirEntry[]>;
  ListDirForTab(tabID: string, rel: string): Promise<DirEntry[]>;
  SearchFileRefs(query: string): Promise<DirEntry[]>;
  SearchFileRefsForTab(tabID: string, query: string): Promise<DirEntry[]>;
  ReadFile(rel: string): Promise<FilePreview>;
  ReadFileForTab(tabID: string, rel: string): Promise<FilePreview>;
  ReadPresentedFileForTab(tabID: string, toolCallID: string, path: string): Promise<FilePreview>;
  ReadPresentedFileSourceForTab(tabID: string, toolCallID: string, path: string): Promise<FilePreview>;
  ReadPresentedTextPageForTab(tabID: string, toolCallID: string, path: string, offset: number, expectedVersion: string): Promise<import("./types").PresentedTextPage>;
  ResolveChatFileReferencesForTab(tabID: string, turnKey: string, candidates: ChatFileReferenceRequest[]): Promise<ChatFileReferenceResult>;
  ReadReferenceFileForTab(tabID: string, path: string): Promise<FilePreview>;
  ReadReferenceFileSourceForTab(tabID: string, path: string): Promise<FilePreview>;
  SanitizeMarkdownSVG(content: string): Promise<MarkdownSVGView>;
  CreateWorkspaceBrowserPreviewForTab(tabID: string, rel: string): Promise<string>;
  CreatePresentedBrowserPreviewForTab(tabID: string, toolCallID: string, path: string): Promise<string>;
  OpenFileBrowserPreviewForTab?(tabID: string, request: FileBrowserPreviewRequest): Promise<FileBrowserPreviewResult>;
  RevokeWorkspaceBrowserPreview(url: string): Promise<void>;
  RevokeWorkspaceMediaPreview(url: string): Promise<void>;
  ResolveMarkdownImageForTab(tabID: string, source: string): Promise<MarkdownImageView>;
  WorkspaceRevisionForTab(tabID: string): Promise<{ revisions: WorkspaceRevisions; watchState: "active" | "degraded" | "unavailable" }>;
  WorkspaceChanges(tabID: string): Promise<WorkspaceChangesView>;
  WorkspaceChangeDetail(tabID: string, path: string): Promise<WorkspaceChangeDetailView>;
  WorkspaceTurnChanges(tabID: string, sessionPath: string, turn: number, resultID: string): Promise<TurnChanges>;
  WorkspaceTurnChangeDetail(tabID: string, sessionPath: string, turn: number, resultID: string, path: string): Promise<TurnFileChange | null>;
  TurnCheckLog(tabID: string, sessionPath: string, toolID: string, resultID: string): Promise<{ output: string; truncated: boolean } | null>;
  GitBranches(): Promise<string[]>;
  GitCheckout(branch: string): Promise<void>;
  GitCreateBranch(name: string): Promise<void>;
  GitBranchesForTab(tabID: string, workspaceRoot: string): Promise<string[]>;
  GitCheckoutForTab(tabID: string, workspaceRoot: string, branch: string): Promise<void>;
  GitCreateBranchForTab(tabID: string, workspaceRoot: string, name: string): Promise<void>;
  WorkspaceGitHistory(tabID: string, path: string): Promise<GitCommitView[]>;
  WorkspaceGitCommitDetail(tabID: string, hash: string, path: string): Promise<GitCommitDetailView>;
  OpenWorkspacePathForTab(tabID: string, rel: string): Promise<void>;
  OpenPresentedPathForTab(tabID: string, toolCallID: string, path: string): Promise<void>;
  OpenReferencePathForTab(tabID: string, path: string): Promise<void>;
  ResolvePresentedPathForTab(tabID: string, toolCallID: string, path: string): Promise<string>;
  ResolveReferencePathForTab(tabID: string, path: string): Promise<string>;
  ResolveWorkspacePathForTab(tabID: string, rel: string): Promise<string>;
  ExternalOpeners(): Promise<ExternalOpenersView>; ExternalOpenersForTab(tabID: string): Promise<ExternalOpenersView>;
  SetPreferredExternalOpener(id: string): Promise<void>;
  OpenWorkspaceInExternalOpenerForTab(tabID: string, id: string): Promise<void>; OpenLocalPathInExternalOpener(path: string, id: string): Promise<void>; SaveLocalPathAs(path: string): Promise<string>;
  RevealWorkspacePathForTab(tabID: string, rel: string): Promise<void>;
  RevealPresentedPathForTab(tabID: string, toolCallID: string, path: string): Promise<void>;
  RevealReferencePathForTab(tabID: string, path: string): Promise<void>;
  SaveWorkspacePathAsForTab(tabID: string, rel: string): Promise<string>;
  SavePresentedPathAsForTab(tabID: string, toolCallID: string, path: string): Promise<string>;
  SaveReferencePathAsForTab(tabID: string, path: string): Promise<string>;
  RevealPath(path: string): Promise<void>;
  OpenLocalPath(path: string): Promise<void>;
  SavePastedImage(dataUrl: string): Promise<string>;
  SaveClipboardImage(): Promise<string>;
  SavePastedFile(name: string, dataUrl: string): Promise<string>;
  PickExportFile(defaultFilename: string, mimeType: string): Promise<string>;
  ExportGoalDiagnostics(): Promise<string>;
  ExportManualCreationDiagnostics(): Promise<string>;
  SaveExportFile(path: string, payload: string, base64Encoded: boolean): Promise<void>;
  SaveSessionMarkdownForTab(tabID: string, path: string, title: string): Promise<void>;
  SaveExportImageFiles(path: string, payloads: string[]): Promise<void>;
  AttachDropped(path: string): Promise<DroppedItem>;
  AttachmentDataURL(path: string): Promise<string>;
  Models(): Promise<ModelInfo[]>;
  SetModel(name: string): Promise<void>;
  ModelsForTab(tabID: string): Promise<ModelInfo[]>;
  SetModelForTab(tabID: string, name: string): Promise<void>;
  Effort(): Promise<EffortInfo>;
  EffortForTab(tabID: string): Promise<EffortInfo>;
  SetEffortForTab(tabID: string, level: string): Promise<void>;
  // ReloadRuntime rebuilds the tab's agent runtime in place (tools, skills,
  // commands, hooks, providers, MCP servers) via boot.Rebuild, keeping the
  // session. Busy tabs queue one reload for when they go idle.
  ReloadRuntime(tabID: string): Promise<void>;
  Memory(): Promise<MemoryView>;
  MemorySuggestions(): Promise<MemorySuggestionsView>;
  AcceptMemorySuggestion(suggestion: MemorySuggestion): Promise<string>;
  AcceptSkillSuggestion(suggestion: SkillSuggestion): Promise<string>;
  MemoryForTab(tabID: string): Promise<MemoryView>;
  MemoryRevisions(ref: string): Promise<MemoryFact[]>;
  MemoryRevisionsForTab(tabID: string, ref: string): Promise<MemoryFact[]>;
  RestoreMemoryRevision(ref: string, revision: number): Promise<MemoryFact>;
  RestoreMemoryRevisionForTab(tabID: string, ref: string, revision: number): Promise<MemoryFact>;
  MemorySuggestionsForTab(tabID: string): Promise<MemorySuggestionsView>;
  AcceptMemorySuggestionForTab(tabID: string, suggestion: MemorySuggestion): Promise<string>;
  AcceptSkillSuggestionForTab(tabID: string, suggestion: SkillSuggestion): Promise<string>;
  Remember(scope: string, note: string): Promise<string>;
  RememberForTab(tabID: string, scope: string, note: string): Promise<string>;
  Forget(name: string): Promise<void>;
  ForgetForTab(tabID: string, name: string): Promise<void>;
  RestoreArchivedMemory(archivePath: string): Promise<MemoryFact>;
  RestoreArchivedMemoryForTab(tabID: string, archivePath: string): Promise<MemoryFact>;
  SaveDoc(path: string, body: string): Promise<string>;
  SaveDocForTab(tabID: string, path: string, body: string): Promise<string>;
  DesktopStartupSettings(): Promise<DesktopStartupSettingsView>;
  HooksSettings(scope: string): Promise<HooksSettingsView>;
  SaveHooksSettings(scope: string, hooks: HookConfigView[]): Promise<void>;
  SaveHooksSettingsForRoot(scope: string, projectRoot: string, hooks: HookConfigView[]): Promise<void>;
  TrustProjectHooks(): Promise<void>;
  TrustProjectHooksForRoot(projectRoot: string): Promise<void>;
  SetDefaultModel(ref: string): Promise<void>;
  SetPlannerModel(ref: string): Promise<void>;
  SetVisionModel(ref: string): Promise<void>;
  SetWebSearchModel(ref: string): Promise<void>;
  SetSubagentModel(ref: string): Promise<void>;
  SetSubagentEffort(level: string): Promise<void>;
  SetMaxSubagentDepth(depth: number): Promise<void>;
  SetMaxSubagentConcurrency(n: number): Promise<void>;
  SetMaxParallelWriters(n: number): Promise<void>;
  SetDefaultToolApprovalMode(mode: string): Promise<void>;
  RenameProviderConnections(names: string[], displayName: string): Promise<void>;
  SaveProvider(p: ProviderView): Promise<void>;
  SetProviderWebSearch(names: string[], enabled: boolean): Promise<void>;
  SaveProviderModelCatalogs(updates: ProviderModelCatalogUpdate[]): Promise<string[]>;
  SaveProviderWithKey(p: ProviderView, key: string): Promise<string>;
  AddOfficialProviderAccess(kind: string, key: string): Promise<string>;
  AddProviderPresetAccess(id: string, key: string): Promise<string>;
  ResetProviderPresetAccess(id: string): Promise<void>;
  FetchProviderModelCatalog(p: ProviderView): Promise<ProviderModelCapabilityView[]>;
  FetchProviderModelCatalogDraft(p: ProviderView, key: string): Promise<ProviderModelCapabilityView[]>;
  TestProviderModel(p: ProviderView, model: string, key: string): Promise<void>;
  FetchAllProviderModelCatalogs(providers: ProviderView[]): Promise<Record<string, ProviderModelCapabilityView[]>>;
  DeleteProvider(name: string): Promise<void>;
  RemoveProviderAccess(name: string): Promise<void>;
  RemoveProviderAccesses(names: string[]): Promise<void>;
  SaveProviderKey(apiKeyEnv: string, value: string): Promise<string>;
  SetConnectionKey(name: string, value: string): Promise<string>;
  AddProviderConnectionWithOptions(presetID: string, sourceName: string, key: string, baseURL: string, kind: string): Promise<string>;
  AddProviderConnectionWithURL(presetID: string, sourceName: string, key: string, baseURL: string): Promise<string>;
  AddProviderConnection(presetID: string, sourceName: string, key: string): Promise<string>;
  SetProviderKey(apiKeyEnv: string, value: string): Promise<string>;
  ClearProviderKey(apiKeyEnv: string): Promise<void>;
  SetPermissionMode(mode: string): Promise<void>;
  AddPermissionRule(list: string, rule: string): Promise<void>;
  RemovePermissionRule(list: string, rule: string): Promise<void>;
  ReloadSettings(): Promise<void>;
  SetShellPreference(prefer: string): Promise<void>;
  InstallShellSupport(id: string): Promise<ShellInstallResult>;
  SetSandbox(bash: string, network: boolean, workspaceRoot: string, allowWrite: string[], shell: string): Promise<void>;
  SetNetwork(n: NetworkView): Promise<void>;
  SetCloseBehavior(mode: string): Promise<void>;
  SetSessionExperience(mode: "standard" | "deep"): Promise<void>;
  SetStatusBarStyle(style: string): Promise<void>;
  SetStatusBarItems(items: string[]): Promise<void>;
  SetDesktopLanguage(lang: string): Promise<void>;
  SetDesktopCurrency(currency: string): Promise<void>;
  SetDesktopAppearance(theme: string, style: string): Promise<void>;
  SetDesktopTerminalTheme(theme: string): Promise<void>;
  ListThemePacks(): Promise<import("./themePack").ThemePackView[]>;
  GetActiveThemePack(): Promise<import("./themePack").ThemeActiveView>;
  GetThemeExperience(): Promise<import("./themeExperience").ThemeExperienceView>;
  ActivateThemePack(id: string): Promise<void>;
  ActivateBaseStyle(style: string): Promise<void>;
  DisableThemePack(): Promise<void>;
  RestoreGraphiteAppearance(): Promise<void>;
  SaveThemePack(input: import("./themePack").ThemeSaveInput): Promise<import("./themePack").ThemePackView>;
  DeleteThemePack(id: string): Promise<void>;
  CopyThemePack(sourceID: string, newID: string, newName: string): Promise<import("./themePack").ThemePackView>;
  ImportThemePack(sourcePath: string, replace: boolean): Promise<import("./themePack").ThemeImportResult>;
  ExportThemePack(id: string, destPath: string): Promise<string>;
  PickThemeBackground(): Promise<string>;
  SetDesktopLayoutStyle(style: string): Promise<void>;
  SetDesktopZoomFactor(factor: number): Promise<void>;
  GetDesktopZoomFactor(): Promise<number>;
  RestartApplication(): Promise<void>;
  ReportDesktopWebViewReady(): Promise<void>;
  GetDesktopShellStatus(): Promise<DesktopShellStatusView>;
  SetDesktopCheckUpdates(enabled: boolean): Promise<void>;
  SetDesktopTelemetry(enabled: boolean): Promise<void>;
  SetDesktopMetrics(enabled: boolean): Promise<void>;
  SetDesktopConversationWidth(width: string): Promise<void>;
  SetAgentParams(temperature: number, systemPrompt: string): Promise<void>;
  SetCompactRatio(ratio: number): Promise<void>;
  SetReasoningLanguage(lang: string): Promise<void>;
  SetTrayLocale(locale: "en" | "zh"): Promise<void>;
  Version(): Promise<string>;
  CheckUpdate(channel: string): Promise<UpdateInfo | null>;
  /** Single-action update: download, verify, install, relaunch. */
  ApplyUpdateRequest(channel: string, expectedVersion: string, requestId: string): Promise<void>;
  /** Discard a stuck previous update transaction so the next install can proceed. */
  AbandonPendingUpdate?(): Promise<void>;
  OpenDownloadPage(): Promise<void>;
  OpenUserConfigPath?(): Promise<void>;
  ReloadUserConfig?(): Promise<{ configWarnings?: string[]; configWarningsRevision?: number; configPath?: string } | null>;
  StorageSettings(): Promise<{ defaultWorkspace: string; statePath: string; cachePath: string; extensionsPath: string }>;
  NeedsOnboarding(): Promise<boolean>;
  ConnectKey(apiKey: string): Promise<string>;
  // Crash overlay "Send report" (desktop/crash_app.go): scrubs user paths, attaches
  // version/os/arch, POSTs to the collection endpoint. Only ever sent on user click.
  ReportCrash(kind: string, detail: string): Promise<void>;
  RecordUIPerf(signals: Record<string, string>): Promise<void>;
  ListTabs(): Promise<TabMeta[]>;
  OpenProjectTab(workspaceRoot: string, topicID: string): Promise<TabMeta>;
  IsolatedWorktreeAvailability(workspaceRoot: string): Promise<DeliveryWorktreeAvailability>;
  CreateIsolatedWorktree(workspaceRoot: string): Promise<IsolatedWorktreeOpenResult>;
  InspectWorktreeMerge(tabID: string): Promise<WorktreeMergeInspection>;
  GetWorktreeStatus(tabID: string): Promise<WorktreeMergeInspection>;
  PrepareWorktreeMerge(tabID: string): Promise<WorktreeMergeInspection>;
  MergeWorktreeBack(request: WorktreeMergeRequest): Promise<WorktreeMergeResult>;
  RegisterNavigationIntent(token: string): Promise<void>;
  CloseMergedWorktreeTab(request: CloseMergedWorktreeTabRequest): Promise<CloseMergedWorktreeTabResult>;
  FinalizeWorktreeMerge(request: WorktreeCleanupRequest): Promise<WorktreeCleanupResult>;
  // Two-phase ticketed topic activation for topic
  // navigation): returns a ticket after the surface switch; completion lands
  // on the "topic:activation" channel.
  StartTopicActivation(req: TopicActivationRequest): Promise<TopicActivationTicket>;
  EnsureBlankSurface(scope: string, workspaceRoot: string): Promise<TabMeta>;
  SetActiveTab(tabID: string): Promise<void>;
  ReorderTabs(tabIDs: string[]): Promise<void>;
  CloseTab(tabID: string): Promise<void>;
  TerminalWorkspaceForTab(tabID: string): Promise<TerminalWorkspaceView>;
  TerminalOutputForTab(tabID: string, sessionID: string): Promise<string>;
  CreateTerminalForTab(tabID: string, relativePath: string, shellID: string): Promise<TerminalSessionView>;
  WriteTerminalForTab(tabID: string, sessionID: string, data: string): Promise<void>;
  ResizeTerminalForTab(tabID: string, sessionID: string, cols: number, rows: number): Promise<void>;
  CloseTerminalForTab(tabID: string, sessionID: string): Promise<void>;
  RenameTerminalForTab(tabID: string, sessionID: string, title: string): Promise<void>;
  RenameProject(workspaceRoot: string, title: string): Promise<void>;
  SetProjectColor(workspaceRoot: string, color: string): Promise<void>;
  SetProjectPinned(workspaceRoot: string, pinned: boolean): Promise<void>;
  ReorderProjects(workspaceRoots: string[]): Promise<void>;
  CreateTopic(scope: string, workspaceRoot: string, title: string): Promise<TopicMeta>;
  RenameTopic(topicID: string, title: string): Promise<void>;
  TrashTopic(topicID: string): Promise<void>;
  InspectTopicRemoval(target: import("../generated/desktopContract.generated").TopicRemovalTarget): Promise<import("../generated/desktopContract.generated").TopicRemovalInspection>;
  RemoveTopic(request: import("../generated/desktopContract.generated").TopicRemovalRequest): Promise<import("../generated/desktopContract.generated").TopicRemovalResult>;
  SetTopicPinned(topicID: string, pinned: boolean): Promise<void>;
  ContextPanel(tabID: string): Promise<ContextPanelInfo>;
  // New native-feel bindings (added with the desktop native-feel plan).
  ConfirmAction(req: NativeConfirmRequest): Promise<boolean>;
  SaveWindowState(state: DesktopWindowState): Promise<void>;
}
// Compile-time drift check. Exclude<A, B> extracts keys in A that are missing
// from B. If that set is non-empty, AssertNever<non-never> fails with
// "Type 'X' does not satisfy the constraint 'never'".
// _CheckGenToApp errors mean a generated Go method has no TS counterpart.
// This compares method *names* only: the generated contract uses positional
// arg0/arg1 parameters and its own DTO interfaces, so full signature
// assignability would false-positive. Parameter drift is caught at the call
// sites by tsc when components invoke app.<method>(...).
type AssertNever<T extends never> = T;
export type _CheckGenToApp = AssertNever<Exclude<DesktopCommandName, keyof AppBindings>>;

export * from "./bridgeEvents";

function bridgeBreadcrumb(method: string): string {
  if (method === "ReportCrash" || method === "RecordUIPerf") return "";
  if (/^(Submit|SubmitDisplay|RunShell|Steer|Cancel|Approve|ReplayPendingPromptsForTab)/.test(method))
    return `turn ${method}`;
  if (/^(SetModel|SetEffort|SetDefaultModel|SetPlannerModel|SetVisionModel|SetWebSearchModel|SetSubagentModel|SetSubagentEffort|SetMaxSubagentDepth|SetMaxSubagentConcurrency|SetMaxParallelWriters)/.test(method))
    return `model ${method}`;
  if (/^(SetDesktop|SetCloseBehavior|SetStatusBar|SetDefaultToolApprovalMode|SetCompactRatio|SetReasoningLanguage)/.test(method))
    return `settings ${method}`;
  if (/^(SetConnectionKey|AddProviderConnection|RenameProviderConnections|SaveProvider|SetProviderWebSearch|SaveProviderModelCatalogs|AddOfficialProviderAccess|AddProviderPresetAccess|ResetProviderPresetAccess|RemoveProviderAccess|RemoveProviderAccesses|DeleteProvider|SaveProviderKey|SetProviderKey|ClearProviderKey|TestProviderModel|FetchProviderModelCatalog|FetchAllProviderModelCatalogs|ConnectKey)/.test(method))
    return `provider ${method}`;
  if (/^(CheckUpdate|ApplyUpdateRequest|OpenDownloadPage|OpenUserConfigPath|ReloadUserConfig)/.test(method)) return `update ${method}`;
  if (/^(InstallMCPServer|UpdateMCPServer|RemoveMCPServer|AuthenticateMCPServer|ReconnectMCPServer|ClearMCPServerAuthentication|SetMCPServer)/.test(method))
    return `mcp ${method}`;
  if (/^(AddSkillPath|RemoveSkillPath|SetSkillPathEnabled|RefreshSkills|SetSkillEnabled|SetSkillImplicitInvocation|AcceptSkillSuggestion|AvailableSubagentTools|CreateSubagentProfile|UpdateSubagentProfile|DeleteSubagentProfile|SetSubagentProfileModel|SetSubagentProfileEffort|TrySubagentProfile|CancelTrySubagentProfile)/.test(method))
    return `skill ${method}`;
  if (/^(MinimiseMainWindow|ToggleMaximiseMainWindow|IsMainWindowMaximised|CloseMainWindow)$/.test(method)) return `window ${method}`;
  if (/^(OpenProjectTab|StartTopicActivation|EnsureBlankSurface|SetActiveTab|CloseTab|RegisterNavigationIntent|CloseMergedWorktreeTab|ReorderTabs|CreateTopic|RenameTopic|TrashTopic|RenameProject|RemoveWorkspace|SwitchWorkspace|PickWorkspace|IsolatedWorktreeAvailability|CreateIsolatedWorktree|InspectWorktreeMerge|GetWorktreeStatus|PrepareWorktreeMerge|MergeWorktreeBack|FinalizeWorktreeMerge|DeliveryWorktreeAvailability|CreateDeliveryWorktree)/.test(method))
    return `nav ${method}`;
  return "";
}

function elapsedMs(startedAt: number): number {
  const now = typeof performance !== "undefined" ? performance.now() : Date.now();
  return Math.max(0, Math.round(now - startedAt));
}

function invokeHost(target: AppBindings, method: string, args: unknown[]): unknown {
  const fn = Reflect.get(target, method);
  if (typeof fn !== "function") return Promise.reject(new Error(`Desktop command unavailable: ${method}`));
  return Reflect.apply(fn, target, args);
}

let previewCommand: typeof import("./browserMock").invokeBrowserMock | undefined;

function invokeBinding(method: string, args: unknown[]): unknown {
  const host = desktopHost();
  if (host.app) return invokeHost(host.app, method, args);
  if (host.kind !== "none") return Promise.reject(new Error("Desktop service unavailable"));
  if (previewCommand) return previewCommand(method, args);
  return import("./browserMock").then(({ invokeBrowserMock }) => {
    previewCommand = invokeBrowserMock;
    // A preload can attach during the import. Never dispatch its command
    // to the sample workspace or use the preview to recover from host errors.
    const current = desktopHost();
    if (current.app) return invokeHost(current.app, method, args);
    if (current.kind !== "none") throw new Error("Desktop service unavailable");
    return invokeBrowserMock(method, args);
  });
}

export const app: AppBindings = new Proxy({} as AppBindings, {
  get(_t, prop) {
    if (typeof prop !== "string") return undefined;
    const host = desktopHost();
    if (host.kind === "none") {
      if (!(DESKTOP_COMMANDS as readonly string[]).includes(prop)) return undefined;
    } else if (!host.app || typeof Reflect.get(host.app, prop) !== "function") {
      return undefined;
    }
    return (...args: unknown[]) => {
      const method = prop, crumb = bridgeBreadcrumb(method);
      const startedAt = crumb ? (typeof performance !== "undefined" ? performance.now() : Date.now()) : 0;
      if (crumb) addBreadcrumb("bridge", crumb);
      try {
        const result = maybeShare(method, args, () => invokeBinding(method, args));
        if (result && typeof (result as Promise<unknown>).then === "function") {
          return (result as Promise<unknown>).then(
            (value) => {
              if (crumb) addBreadcrumb("bridge", `${crumb} done ms=${elapsedMs(startedAt)}`);
              return value;
            },
            (err) => {
              if (crumb) addBreadcrumb("bridge.error", `${method} ms=${elapsedMs(startedAt)}`);
              throw err;
            },
          );
        }
        if (crumb) addBreadcrumb("bridge", `${crumb} done ms=${elapsedMs(startedAt)}`);
        return result;
      } catch (err) {
        if (crumb) addBreadcrumb("bridge.error", `${method} ms=${elapsedMs(startedAt)}`);
        throw err;
      }
    };
  },
});

// openExternal opens a URL in the system browser (so links in rendered markdown
// don't navigate the webview away from the app). Falls back to window.open in the
// browser dev mock.
export function openExternal(url: string): void {
  desktopHost().native.openExternal(url);
}
