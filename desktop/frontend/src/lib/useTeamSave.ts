import { useEffect, useRef, useState } from "react";
import type { TeamMutationResult } from "../generated/desktopContract.generated";

// One retry identity for unchanged roster input, including failed RPCs.
export function useTeamSave(onSaved: (result: TeamMutationResult) => Promise<boolean>) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<{ reason?: string; message: string } | null>(null);
  const pending = useRef(false),
    alive = useRef(true);
  const request = useRef({ digest: "", id: "" });
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  const save = async (value: unknown, operation: (id: string) => Promise<TeamMutationResult>) => {
    if (pending.current) return false;
    const digest = JSON.stringify(value);
    if (request.current.digest !== digest) request.current = { digest, id: crypto.randomUUID() };
    pending.current = true;
    setBusy(true);
    setFailure(null);
    try {
      const result = await operation(request.current.id);
      if (!alive.current) return false;
      if (result.outcome !== "applied") {
        const reason = result.reason;
        const message =
          reason === "conflict" || reason === "busy" || reason === "name_taken"
            ? reason
            : result.message || reason || "Save failed";
        setFailure({ reason, message });
      }
      return await onSaved(result);
    } catch (cause) {
      if (alive.current) setFailure({ message: cause instanceof Error ? cause.message : String(cause) });
      return false;
    } finally {
      pending.current = false;
      if (alive.current) setBusy(false);
    }
  };
  return { save, busy, error: failure?.message ?? null, reason: failure?.reason, clearError: () => setFailure(null) };
}
