import { useEffect, useMemo, useState } from "react";
import { app } from "./bridge";
import type { ModelInfo } from "./types";
import { useTeamT } from "./teamSettings.i18n";

// displayName belongs to the connection. Multiple models can share it, and
// distinct connections can have the same user-facing name.
export function teamModelOptions(models: ModelInfo[]) {
  const labels = models.map(model => {
    const family = model.modelDisplayName?.trim() || model.model || model.ref;
    const connection = model.displayName?.trim() || model.provider;
    return connection ? `${family} · ${connection}` : family;
  });
  const counts = new Map<string, number>();
  for (const label of labels) counts.set(label, (counts.get(label) ?? 0) + 1);
  return models.map(({ ref }, index) => ({
    value: ref,
    label: counts.get(labels[index]) === 1 ? labels[index] : `${labels[index]} (${ref})`,
    hint: ref,
    searchText: ref,
  }));
}

export function useTeamModels() {
  const t = useTeamT();
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let current = true;
    async function load() {
      setFailed(false);
      try {
        const next = await app.Models();
        if (current) setModels(next);
      } catch {
        if (current) setFailed(true);
      }
    }
    void load();
    return () => { current = false; };
  }, [attempt]);
  const options = useMemo(() => [
    { value: "", label: t("agentPresets.default") },
    ...teamModelOptions(models),
  ], [models, t]);
  return { options, failed, retry: () => setAttempt(n => n + 1) };
}
