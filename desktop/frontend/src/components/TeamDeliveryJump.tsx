import { useContext, useEffect, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { app } from "../lib/bridge";
import type { ChatTurnJump, TurnJumpState } from "../lib/chatTurnJump";
import { HistoryPreparingError, loadPreparedHistory } from "../lib/historyPreparation";
import { useT } from "../lib/i18n";
import type { TeamDeliveryTarget } from "../lib/teamNavigation";
import { useAppNavigationStore } from "../store/appNavigation";
import { TeamDeliveryContext } from "./TeamDelivery";

// The group log already carries a durable occurrence ID. A private chat uses
// its canonical message ID and the fixed snapshot from the history index.
async function locate(delivery: TeamDeliveryTarget, tabId: string | undefined, current: () => boolean) {
  if (!tabId) {
    if (delivery.kind === "schedule") return { messageId: delivery.occurrence, delivery };
    return;
  }
  return loadPreparedHistory(async () => {
    const result = await app.LocateTeamDeliveryForTab(
      tabId, delivery.kind, delivery.id, delivery.kind === "schedule" ? delivery.occurrence : "",
    );
    if (result.status === "preparing") throw new HistoryPreparingError();
    if (result.status !== "ready" || !result.messageId) return;
    const { messageId, generation, snapshotSequence } = result;
    return { messageId, generation, snapshotSequence, delivery };
  }, current);
}

type Props = {
  jump: ChatTurnJump;
  state: TurnJumpState;
  tabId?: string;
  hydrating: boolean;
  scroller: RefObject<HTMLDivElement | null>;
};

export function TeamDeliveryJump({ jump, state, tabId, hydrating, scroller }: Props) {
  const navigation = useContext(TeamDeliveryContext);
  const intent = navigation?.intent;
  const t = useT();
  const [attempt, retry] = useState(0);
  const turn = intent && `team-delivery:${intent.requestId}`;
  useEffect(() => {
    if (hydrating || !intent || !turn) return;
    let live = true;
    void jump.jump({
      turn,
      resolve: (current) => locate(intent.delivery, tabId, current),
      onArrive(key) {
        const selector = `[data-chat-anchor-key="${CSS.escape(key)}"] .team-delivery`;
        scroller.current?.querySelector<HTMLElement>(selector)?.focus({ preventScroll: true });
      },
    }).then(() => {
      if (live && jump.getSnapshot().status !== "failed") useAppNavigationStore.getState().clearTeamDelivery(intent);
    });
    return () => {
      live = false;
      if (jump.getSnapshot().turn === turn) jump.cancel();
    };
  }, [attempt, hydrating, intent, jump, scroller, tabId, turn]);
  if (!intent || !navigation?.statusHost || state.turn !== turn) return null;
  const failed = state.status === "failed";
  return createPortal(
    <div className="team-delivery-status" role="status">
      <span>{t(failed ? "team.deliveryMissing" : "team.deliveryLoading")}</span>
      {failed && <button type="button" className="btn btn--small" onClick={() => retry((n) => n + 1)}>{t("common.retry")}</button>}
      <button type="button" className="btn btn--small" onClick={() => useAppNavigationStore.getState().clearTeamDelivery(intent)}>
        {t(failed ? "common.close" : "common.cancel")}
      </button>
    </div>,
    navigation.statusHost,
  );
}
