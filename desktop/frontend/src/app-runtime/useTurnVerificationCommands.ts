import { useRef, useState } from "react";
import { useCommittedCommand } from "../lib/useCommittedCommand";
import type { WireCompletionSummary } from "../lib/types";
import type { WorkspaceChangeListRequest, WorkspaceVerificationRevealRequest } from "../lib/dockDelivery";
import { useVerificationRevealReset } from "./useLocalUiLifecycles";

export type TurnVerificationCommandsInput = {
  activeTabId: string | undefined;
  turnStartAt: number;
  completionSummary: WireCompletionSummary | undefined;
  sessionPath?: string;
  openChangedDock(): void;
};

/**
 * Owns the turn-verification reveal chain: opening the changed-files dock,
 * issuing a monotonically sequenced reveal request bound to the tab and turn
 * that published it, and resetting the request whenever the tab, turn or
 * session changes. Summary updates preserve the selected result. WorkspacePanel consumes the request;
 * only the reveal lifecycle lives here.
 */
export function useTurnVerificationCommands(input: TurnVerificationCommandsInput) {
  const revealSequenceRef = useRef(0);
  const [request, setRequest] = useState<WorkspaceVerificationRevealRequest | WorkspaceChangeListRequest | null>(null);

  const openTurnResult = useCommittedCommand((summary: WireCompletionSummary, view: "changes" | "checks", initialPath?: string) => {
    input.openChangedDock();
    revealSequenceRef.current += 1;
    setRequest({
      id: revealSequenceRef.current,
      summary,
      tabId: input.activeTabId ?? "",
      turnStartAt: input.turnStartAt,
      currentSummary: input.completionSummary,
      sessionPath: input.sessionPath,
      view,
      ...(initialPath ? { initialPath } : {}),
    });
  });

  const openTurnVerification = useCommittedCommand((summary: WireCompletionSummary) => openTurnResult(summary, "checks"));
  const openTurnChanges = useCommittedCommand((summary?: WireCompletionSummary, initialPath?: string) => {
    if (summary) openTurnResult(summary, "changes", initialPath);
    else {
      // An explicit review request must also exit a previously opened diff.
      input.openChangedDock();
      setRequest({ id: ++revealSequenceRef.current, changes: [] });
    }
  });
  const closeTurnResult = useCommittedCommand(() => setRequest(null));

  useVerificationRevealReset({
    activeTabId: input.activeTabId,
    completionSummary: input.completionSummary,
    sessionPath: input.sessionPath,
    turnStartAt: input.turnStartAt,
    reset: setRequest,
  });

  return {
    verificationRevealRequest: request && "summary" in request ? request : null,
    changeListRequest: request && "changes" in request ? request : null,
    openTurnVerification, openTurnChanges, closeTurnResult,
  };
}
