import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { Translator } from "../lib/i18n";
import type { ToastContextValue } from "../lib/toast";
import { teamDecisionMessage } from "../lib/teamActivity";
import type { useSessionPromptCommands } from "./useSessionPromptCommands";

type Prompts = ReturnType<typeof useSessionPromptCommands>;
type Decision = { seat: string; tool: string; allowed: boolean; expires: number };

// Only the approving desktop sees this acknowledgement. Never copy the
// proposal or a prompt ID into the shared timeline or a member's input.
export function useTeamDecisionReturn(prompts: Prompts, { seat, group, tool, t, showToast }: {
  seat?: string;
  group?: string;
  tool?: string;
  t: Translator;
  showToast: ToastContextValue["showToast"];
}): Prompts {
  const [decision, setDecision] = useState<Decision>();
  const latest = useRef(0);
  const notice = useRef<AbortController | undefined>(undefined);
  // Revoke this group's acknowledgement before painting the next approval.
  useLayoutEffect(() => () => {
    notice.current?.abort();
    notice.current = undefined;
  }, [group]);
  useEffect(() => {
    if (!decision) return;
    if (!group && seat === decision.seat) return;
    if (group === decision.seat && Date.now() < decision.expires && !notice.current) {
      notice.current = new AbortController();
      showToast(teamDecisionMessage(decision.tool, decision.allowed, t), "info", { signal: notice.current.signal });
    }
    setDecision(undefined);
  }, [decision, seat, group, showToast, t]);

  return useMemo(() => {
    if (!seat || group || (tool !== "team_shared_memory" && tool !== "team_change")) return prompts;
    return {
      ...prompts,
      handleApprovalAnswer: async (allow, session, persist) => {
        const seq = ++latest.current;
        setDecision(undefined);
        await prompts.handleApprovalAnswer(allow, session, persist);
        if (seq === latest.current) setDecision({ seat, tool, allowed: allow, expires: Date.now() + 120_000 });
      },
    };
  }, [prompts, seat, tool, group]);
}
