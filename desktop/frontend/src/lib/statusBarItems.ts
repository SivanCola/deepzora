import type { Translator } from "./i18n";

export const STATUS_BAR_ITEM_IDS = [
  "workspace",
  "cache",
  "cache_avg",
  "session_tokens",
  "turn_tokens",
  "turn_tps",
  "turn_output_tokens",
  "turn_cache_tokens",
  "turn_cost",
  "session_turns",
  "context",
  "compact",
  "cost",
  "balance",
] as const;

export type StatusBarItemId = typeof STATUS_BAR_ITEM_IDS[number];

export const DEFAULT_STATUS_BAR_ITEMS: StatusBarItemId[] = ["workspace", "context"];

const statusBarItemSet = new Set<string>(STATUS_BAR_ITEM_IDS);

export function normalizeStatusBarItems(items: readonly string[] | null | undefined): StatusBarItemId[] {
  const out: StatusBarItemId[] = [];
  const seen = new Set<string>();
  let removedModel = false;
  for (const raw of items ?? []) {
    const value = String(raw ?? "").trim();
    if (value === "model") removedModel = true;
    // Older preferences stored workspace and branch independently. Keep their
    // first configured position while rendering one combined workspace item.
    const id = value === "git_branch" ? "workspace" : value;
    if (!statusBarItemSet.has(id) || seen.has(id)) continue;
    out.push(id as StatusBarItemId);
    seen.add(id);
  }
  return out.length > 0 ? out : removedModel ? ["workspace"] : [...DEFAULT_STATUS_BAR_ITEMS];
}

export function statusBarItemLabel(id: StatusBarItemId, t: Translator): string {
  switch (id) {
    case "workspace":
      return t("settings.statusBarItem.workspace");
    case "cache":
      return t("status.cacheLabel");
    case "cache_avg":
      return t("status.cacheAvgLabel");
    case "session_tokens":
      return t("status.sessionTokensLabel");
    case "turn_tokens":
      return t("status.turnTokensLabel");
    case "turn_tps":
      return t("status.tpsLabel");
    case "turn_output_tokens":
      return t("status.outputTokensLabel");
    case "turn_cache_tokens":
      return t("status.cacheTokensLabel");
    case "turn_cost":
      return t("status.turnCostLabel");
    case "session_turns":
      return t("status.sessionTurnsLabel");
    case "context":
      return t("status.ctxLabel");
    case "compact":
      return t("status.compactLabel");
    case "cost":
      return t("status.costLabel");
    case "balance":
      return t("status.balanceLabel");
  }
}
