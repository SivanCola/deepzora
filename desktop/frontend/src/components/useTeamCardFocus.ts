import { useEffect, useRef, useState } from "react";

// A settings link can arrive before its list has loaded. Consume the request
// once so that background roster refreshes never steal the reader's focus.
export function useTeamCardFocus(requestedId: string | undefined, ready: boolean) {
  const [target, setTarget] = useState(requestedId);
  const [missing, setMissing] = useState(false);
  const card = useRef<HTMLElement>(null);
  useEffect(() => {
    setTarget(requestedId);
    setMissing(false);
  }, [requestedId]);
  useEffect(() => {
    if (!target || !ready) return;
    const element = card.current;
    setTarget(undefined);
    setMissing(!element);
    if (!element) return;
    element.focus({ preventScroll: true });
    element.scrollIntoView?.({ block: "center" });
  }, [target, ready]);
  return {
    missing,
    focus: setTarget,
    props: (id: string) => ({ "data-team-id": id, tabIndex: -1, ref: id === target ? card : undefined }),
  };
}
