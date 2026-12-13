import { useState, useRef, useEffect, useMemo } from "react";
import { useLiveTurnMetrics } from "../lib/useLiveTurnMetrics";
import { turnPhaseStatusLabel, readStatusLabel } from "../lib/readStatus";
import { recoveryStatusText } from "../lib/recoveryStatus";
import { turnMetrics, formatElapsedMs } from "../lib/turnMetrics";
import { formatTokens, formatTps } from "../lib/format";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";

export function useComposerStatus({ session, surfaces, draft }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
}) {
  const {
    suspendedByDecision, pendingApprovalLabel, pendingAsk, running, retry, finishing, runtimeState,
    disabled, promptWaitStartedAt, turnWaitAccumMs, now, draftKey, turnStartAt, liveStore, tabId,
    turnPhase, t, readStatuses, turnDoneAt, maintenanceActive, lastTurnWaitAccumMs, turnTokens,
    turnOutputTokens, lastTurnOutputTokens, turnOutputCharsAtUsage, turnArgChars, turnModelActiveMs,
    turnModelActiveAt, turnRateOutputQuarters, turnOutputEstimated, lastTurnOutputEstimated,
  } = session;
  const { setDismissed, setContentMenuOpen, setReferencePicker, closeIntentMenu } = surfaces;
  const { submission } = draft;

  // When the run strip is visible inside a user-resized card, the card grows
  // by the strip's reserved height so the meta row stays fully visible.
  // --composer-height stays in logical card-height space. It may be the saved
  // manual floor or a larger content-derived height; the run-strip reservation
  // remains separate so the live resize writer uses the same coordinate space.
  const waitingPrompt = suspendedByDecision
    ? null
    : pendingApprovalLabel
      ? "approval"
      : pendingAsk
        ? "ask"
        : null;

  // Ordinary work keeps the strip too: it carries the live token/throughput
  // readout, so it is no longer reserved for states the glow ring cannot name.
  // `!suspendedByDecision` mirrors the run-state chain, which yields no label
  // while a decision surface owns the footer; without it the reservation would
  // hold a strip's height open with nothing to draw in it.
  const compactSubmitting = submission === "compact" && !running;
  const showRunStrip = Boolean(compactSubmitting || (running && !suspendedByDecision) || retry || waitingPrompt || finishing || runtimeState.unknown || runtimeState.kind === "background_job" || runtimeState.kind === "cancelling");

  // Run-strip state machine: retry > waiting-approval > waiting-ask > streaming.
  // Decision surfaces own the "waiting on user" UI; while suspendedByDecision
  // is true we still pause the work clock but do not render a waiting strip.
  const pauseWorkClock = suspendedByDecision || Boolean(waitingPrompt);

  // Decision surfaces hide the whole composer, so mode controls stay disabled.
  // Legacy tests that pass pendingApprovalLabel without suspendedByDecision
  // still keep the approval bar usable mid-prompt.
  const approvalBarDisabled = Boolean(disabled) && !(pendingApprovalLabel && !suspendedByDecision);

  // Waiting on the user is not model work. Approval/ask wait is owned by the
  // per-tab controller (turnWaitAccumMs + promptWaitStartedAt) so background
  // tabs keep accumulating. Composer only tracks local pauses for surfaces the
  // controller does not know about (clear-context, legacy strip tests).
  const controllerTracksWait = typeof promptWaitStartedAt === "number" && promptWaitStartedAt > 0;
  const controllerWaitMs = Math.max(0, turnWaitAccumMs || 0)
    + (controllerTracksWait ? Math.max(0, now - promptWaitStartedAt) : 0);
  const trackLocalPause = pauseWorkClock && !controllerTracksWait;
  const [localWaitAccumMs, setLocalWaitAccumMs] = useState(0);
  const localPauseSinceRef = useRef<number | null>(null);
  useEffect(() => {
    localPauseSinceRef.current = null;
    setLocalWaitAccumMs(0);
    if (trackLocalPause) localPauseSinceRef.current = Date.now();
    // trackLocalPause is read from the render that changed draft/turn.
    // eslint-disable-next-line react-hooks/exhaustive-deps -- intentional scope-only reset
  }, [draftKey, turnStartAt]);
  useEffect(() => {
    if (trackLocalPause) {
      if (localPauseSinceRef.current == null) localPauseSinceRef.current = Date.now();
      return;
    }
    if (localPauseSinceRef.current == null) return;
    const delta = Date.now() - localPauseSinceRef.current;
    localPauseSinceRef.current = null;
    if (delta > 0) setLocalWaitAccumMs((total) => total + delta);
  }, [trackLocalPause]);
  const localOpenWaitMs = localPauseSinceRef.current != null
    ? Math.max(0, now - localPauseSinceRef.current)
    : 0;
  const waitAccumMs = controllerWaitMs + localWaitAccumMs + localOpenWaitMs;

  // Close menus/popovers while a decision surface owns the footer.
  useEffect(() => {
    if (!suspendedByDecision) return;
    setDismissed(true);
    setContentMenuOpen(false);
    setReferencePicker(null);
    closeIntentMenu();
  }, [suspendedByDecision, closeIntentMenu]);
  const { liveOutput, liveModelActiveAt, liveRateOutputQuarters } = useLiveTurnMetrics(liveStore, tabId);
  const turnPhaseLabel = turnPhaseStatusLabel(turnPhase, t);
  const readStatusText = readStatusLabel(readStatuses, t);
  const runStateText = runtimeState.unknown ? t("runtime.unknown") : compactSubmitting ? t("compaction.preparing") : runtimeState.kind === "maintenance_finalizing" ? t("compaction.saving") : runtimeState.kind === "maintenance_cancelling" ? t("compaction.stopping") : runtimeState.kind === "maintenance_running" ? t("compaction.working") : finishing ? t("runtime.finishing") : runtimeState.kind === "cancelling" ? t("status.jobStopping") : runtimeState.kind === "background_job" ? t("runtime.background", { count: runtimeState.state?.backgroundJobs ?? 0 }) : retry
    ? recoveryStatusText(t, retry, now)
    : waitingPrompt === "approval"
      ? t("composer.runWaitingApproval", { tool: pendingApprovalLabel ?? "" })
      : waitingPrompt === "ask"
        ? t("composer.runWaitingAsk")
        : running && !suspendedByDecision
          ? turnPhaseLabel
          : null;

  // Second-quantized: the run strip has no sub-second resolution, and `now` is
  // a fresh Date.now() every render, so keying the memo on it would never hit.
  const metricsTick = Math.floor(now / 1000);
  const runMetrics = useMemo(() => {
    const metrics = turnMetrics({
      now, turnStartAt, turnDoneAt, running: running && !maintenanceActive, waitAccumMs, lastTurnWaitAccumMs,
      turnTokens, turnOutputTokens, lastTurnOutputTokens, turnOutputCharsAtUsage,
      turnArgChars, turnModelActiveMs, turnModelActiveAt, liveModelActiveAt,
      turnRateOutputQuarters: liveRateOutputQuarters ?? turnRateOutputQuarters,
      live: liveOutput, turnOutputEstimated, lastTurnOutputEstimated,
    });
    if (!metrics) return null;
    // The parenthesised group reads as a subordinate clause, so the state word
    // keeps its own sentence. Elapsed leads because the strip's real job is
    // answering "is this stuck?". Only the token reading carries the estimate
    // cue: the clock is exact, and throughput is derived from it. The popover
    // keeps a per-value cue because it also shows settled, exact readings.
    const estimate = metrics.estimated ? "≈" : "";
    const live = metrics.tokens > 0 && !turnDoneAt;
    // Punctuation is not what groups these: the readings are pinned right and
    // dimmed, so a long state word ellipsises instead of cutting them. The
    // throughput is returned apart because it is the one reading the strip may
    // shed whole when the composer is narrow.
    const stripParts = live
      ? [formatElapsedMs(metrics.elapsedMs),
        `${estimate}${formatTokens(metrics.tokens)} ${t("status.tokens")}`]
      : [];
    const stripSpeed = live && (liveModelActiveAt ?? turnModelActiveAt) && metrics.tps !== null
      ? formatTps(metrics.tps)
      : "";
    return {
      elapsed: formatElapsedMs(metrics.elapsedMs),
      tokens: metrics.tokens > 0
        ? `${metrics.estimated ? "≈" : ""}${formatTokens(metrics.tokens)} ${t("status.tokens")}`
        : null,
      tps: formatTps(metrics.tps, metrics.estimated || (liveRateOutputQuarters ?? turnRateOutputQuarters) !== undefined),
      stripParts,
      stripSpeed,
    };
  }, [metricsTick, running, maintenanceActive, turnStartAt, turnDoneAt, waitAccumMs, lastTurnWaitAccumMs,
    turnTokens, turnOutputTokens, lastTurnOutputTokens, turnOutputCharsAtUsage, turnArgChars,
    turnModelActiveMs, turnModelActiveAt, liveModelActiveAt, liveOutput, turnOutputEstimated,
    turnRateOutputQuarters, liveRateOutputQuarters,
    lastTurnOutputEstimated, t]);

  // The strip's own sr-only sibling keeps announcing the stable state alone, so
  // these churning numbers stay out of the live region.
  const runStrip = runMetrics?.stripParts.length ? runMetrics : null;

  return {
    showRunStrip, waitingPrompt, readStatusText, runStateText, runStrip, compactSubmitting,
    approvalBarDisabled, runMetrics,
  };
}

export type ComposerStatusState = ReturnType<typeof useComposerStatus>;
