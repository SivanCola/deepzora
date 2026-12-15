import type { ComposerInvocation, StructuredInvocationSubmit } from "../lib/invocationDisplay";
import type { Attachment } from "../lib/composerAttachments";
import type {
  WorkspaceReference, PastedBlock, PersistentComposerDraft, PersistentComposerTarget,
} from "../lib/composerDraftTypes";
import type {
  SessionReference, CollaborationMode, ToolApprovalMode, WireReadStatus, GoalLifecycleView, GoalRuntime,
  CommandInfo, EffortInfo, Mode, ComposerInsertRequest, TabMeta, ContextInfo, BalanceInfo,
} from "../lib/types";
import type { SelectedTextReference, SelectedTextInsertRequest } from "../lib/selectedTextContext";
import type { PendingGuidance } from "../lib/pendingGuidance";
import type { CancelOutcome } from "../lib/inboxCancel";
import type { ControllerLiveStore } from "../lib/useController";
import type { RecoveryRetry } from "../lib/recoveryStatus";
import type { ComposerWorkspaceContext } from "./ComposerWorkspaceContextBar";
import type { TeamPrivateIdentity } from "./TeamPrivateIdentity";
import type { SessionRef } from "../lib/sessionRef";
import type { SessionIdentity } from "../lib/sessionIdentity";
import type { ComposerTarget } from "../generated/desktopContract.generated";

export interface AttachmentDedupKey {
  hash: string;
  source: string;
}

export type ComposerDraft = {
  text: string;
  invocations: ComposerInvocation[];
  attachments: Attachment[];
  workspaceRefs: WorkspaceReference[];
  pastedBlocks: PastedBlock[];
  openPastedLabels: string[];
  sessionRefs: SessionReference[];
  selectedTextRefs: SelectedTextReference[];
  attachmentDedupKeys: Record<string, AttachmentDedupKey>;
  nextPasteId: number;
  historyIndex: number;
  savedText: string;
  pendingGuidance: PendingGuidance[];
  pendingPaste: number;
  submitting: false | "message" | "compact";
};

export type ComposerProps = {
  running: boolean;
  collaborationMode: CollaborationMode;
  toolApprovalMode: ToolApprovalMode;
  /** Host turn phase: working | checking | verifying | reviewing */
  turnPhase?: string;
  /** Live read progress keyed by read id; rendered as one status line. */
  readStatuses?: Record<string, WireReadStatus>;
  goal?: string;
  goalStatus?: string;
  goalView?: GoalLifecycleView;
  goalRuntime?: GoalRuntime;
  cwd?: string;
  workspaceRoot?: string;
  modelLabel: string;
  commandCatalog?: readonly CommandInfo[];
  imageInputEnabled?: boolean;
  /** True when text-only image turns are preprocessed by a configured vision model. */
  imageUnderstandingEnabled?: boolean;
  tabId?: string; turnId?: string;
  agentPreset?: string;
  agentPresetLocked?: boolean;
  effort?: EffortInfo;
  onSend: (displayText: string, submitText?: string, tabId?: string, structured?: StructuredInvocationSubmit, capture?: unknown, submissionId?: string) => void | Promise<void>;
  onCaptureSubmit?: (content: PersistentComposerDraft) => unknown;
  onReleaseSubmit?: (capture: unknown) => void;
  onPrepareSubmit?: (capture: unknown) => Promise<void>;
  onInvocationMetadataChange?: (metadata: Record<string, { kind: "skill" | "subagent"; color?: string }>) => void;
  // Returns the un-sent text plus the exact durable queue IDs the backend
  // confirmed were withdrawn and are therefore safe to restore.
  onCancel: (queuedItemIDs?: string[]) => Promise<CancelOutcome>;
  onCycleMode: () => void;
  onSetMode: (mode: Mode) => void;
  onSetCollaborationMode: (mode: CollaborationMode) => void;
  onSetToolApprovalMode: (mode: ToolApprovalMode) => void;
  onClearGoal: () => void;
  onEditGoal: (objective: string, maxGoalRounds: number | null) => void;
  onPauseGoal: () => void;
  onResumeGoal: () => void;
  onSwitchModel: (name: string) => boolean | Promise<boolean>;
  onSetEffort: (level: string) => void;
  insertRequest?: ComposerInsertRequest | null;
  selectedTextRequest?: SelectedTextInsertRequest | null;
  disabled?: boolean;
  submitDisabled?: boolean;
  submitDisabledReason?: string;
  authentication?: TabMeta["authentication"];
  readOnly?: boolean;
  decisionPending?: boolean;
  // ready/cwd/running/workspaceScopeKey re-trigger the command fetch: Commands() returns only
  // built-ins until boot.Build finishes (the controller, hence skills/custom/MCP,
  // is nil before then), the available set changes when the workspace switches,
  // and a completed turn may have installed skills or MCP prompts.
  ready?: boolean;
  turnStartAt?: number;
  turnDoneAt?: number;
  lastTurnOutputTokens?: number;
  lastTurnWaitAccumMs?: number;
  // Tab-scoped user-wait from the controller (approval/ask). Counts while the
  // tab is in the background so Composer does not invent a wait start on focus.
  turnWaitAccumMs?: number;
  promptWaitStartedAt?: number;
  turnTokens?: number;
  // Completion + reasoning tokens accumulated this turn — feeds the streaming
  // TPS readout in the run ticker (composer-run-strip).
  turnOutputTokens?: number;
  // Live text+reasoning characters already covered by turnOutputTokens.
  turnOutputCharsAtUsage?: number;
  // Active provider-output time for the current turn; excludes tool gaps.
  turnModelActiveAt?: number;
  turnModelActiveMs?: number;
  turnRateOutputQuarters?: number;
  // Live-stream subscription for the character-density TPS fallback (see
  // lib/turnMetrics) when the provider does not emit per-chunk usage events
  // with token counts during streaming. Subscribing here keeps text deltas off
  // the main state tree — only the composer re-renders, matching the
  // controller's live-store contract (pure stream deltas must not re-render the
  // controller owner).
  liveStore?: ControllerLiveStore;
  // Streaming argument characters provide estimated progress before usage arrives.
  turnArgChars?: number;
  // Whether the provider flagged this turn's usage as reconstructed.
  turnOutputEstimated?: boolean;
  lastTurnOutputEstimated?: boolean;
  retry?: RecoveryRetry;
  // True while a footer decision surface (approval / ask / clear context) owns
  // the UI. Pauses the model-work ticker without rendering a "waiting approval"
  // run strip (the decision card already conveys that state).
  suspendedByDecision?: boolean;
  // Legacy strip labels kept for isolated unit tests; App prefers
  // suspendedByDecision so the decision card is not duplicated in the strip.
  pendingApprovalLabel?: string | null;
  pendingAsk?: boolean;
  transientDismissSignal?: number;
  sessionKey?: string;
  inboxSessionPath?: string;
  workspaceScopeKey?: string;
  fileRefRefreshKey?: number | string;
  guidanceConsumedKey?: string;
  guidanceConsumedItemId?: string;
  guidanceConsumedText?: string;
  showContextWindowRing?: boolean;
  // Creation empty-session hero: slim centered composer under the welcome
  // headline (hides task/approval chrome; keeps model + effort).
  heroMode?: boolean;
  context?: ContextInfo;
  turnCost?: number;
  turnRateBand?: string;
  currency?: string;
  cacheHitTokens?: number;
  cacheMissTokens?: number;
  balance?: BalanceInfo;
  pinnedFiles?: import("../lib/pinnedContextBridge").PinnedFileInfo[];
  workspaceContext?: ComposerWorkspaceContext;
  teamMember?: TeamPrivateIdentity;
  persistentDraft?: PersistentComposerTarget;
  formalSessionRef?: SessionRef;
  sessionIdentity?: SessionIdentity;
  composerTarget?: ComposerTarget;
};
