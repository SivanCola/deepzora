import type { HistoryWindowRequestView } from "./types";
import type { Action, State } from "./useController";
import { getTranscriptStore } from "./transcriptStore";
import { hydrateIdentityCurrent, transcriptSessionPath } from "./sessionIdentity";
import type { TeamDeliveryTarget } from "./teamNavigation";

export type TurnNavigationTarget = { messageId: string; generation?: string; snapshotSequence?: number; delivery?: TeamDeliveryTarget };
export type TurnNavigationOutcome = "loaded" | "cancelled" | "stale" | "unavailable";
export type NavigateToTurn = (target: TurnNavigationTarget, current: () => boolean) => Promise<TurnNavigationOutcome>;

/** Shared state boundary for local and remote owners; the view never dispatches. */
export async function navigateHistoryTurn(tabId: string, state: State, getState: () => State | undefined,
  dispatch: (action: Action) => void, target: TurnNavigationTarget, current: () => boolean): Promise<TurnNavigationOutcome> {
  const identity = state.meta;
  const valid = () => current() && getState()?.sessionGen === state.sessionGen && hydrateIdentityCurrent(identity ?? {}, getState()?.meta);
  const request: HistoryWindowRequestView = { messageId: target.messageId, generation: target.generation, snapshotSequence: target.snapshotSequence, anchor: "message", direction: "newer", limit: 32 };
  const result = await getTranscriptStore().prepareTargetWindow(tabId, transcriptSessionPath(identity), request, valid);
  if (!valid() || result.status === "cancelled") return "cancelled";
  if (result.status !== "loaded") return result.status;
  if (!result.current()) return "cancelled";
  result.prepared.commit();
  const projection = result.prepared.projection;
  dispatch({ type: "transcript_records", projection: { ...projection, removeIds: [] }, confirmedUsers: [] });
  return "loaded";
}
