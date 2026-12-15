import { useEffect, useState, type ReactNode } from "react";
import { app } from "../lib/bridge";
import { asArray } from "../lib/array";
import { useT } from "../lib/i18n";
import { assertReadPage, releaseReadSnapshot } from "../lib/readSnapshot";
import type { ProjectNode } from "../lib/types";

type Page = { items: ProjectNode[]; partial: boolean };

/** Mounted only while the recent list is open, keyed by the selected workspace.
 * One page across all its groups is independent of pinned and manual ordering. */
export function RecentProjectSessions({ folder, renderRows, refreshKey }: {
  folder: ProjectNode;
  refreshKey?: string;
  renderRows: (rows: ProjectNode[]) => ReactNode[];
}) {
  const t = useT();
  const [page, setPage] = useState<Page | "failed">();
  const [attempt, setAttempt] = useState(0);
  const scope = folder.kind === "global_folder" ? "global" : "project";
  const workspaceRoot = scope === "global" ? "" : folder.root;
  useEffect(() => {
    const requestId = crypto.randomUUID();
    let live = true;
    let settled = false;
    const read = async () => {
      try {
        const result = await app.ListProjectTopics({
          scope, workspaceRoot, requestId, sortMode: "recent", groupFilter: "all", limit: 10,
        });
        releaseReadSnapshot(result.snapshotId);
        assertReadPage(result);
        if (live) setPage({ items: asArray(result.items), partial: result.complete === false });
      } catch {
        if (live) setPage("failed");
      } finally {
        settled = true;
      }
    };
    void read();
    return () => {
      live = false;
      if (!settled) void app.CancelSessionListRead?.(requestId).catch(() => {});
    };
  }, [attempt, scope, workspaceRoot, refreshKey]);

  if (!page) return <p role="status">{t("common.loading")}</p>;
  const retry = () => { setPage(undefined); setAttempt(n => n + 1); };
  if (page === "failed") return <button type="button" onClick={retry}>{t("projectTree.loadFailedRetry")}</button>;
  const rows = renderRows(page.items);
  return <>
    {page.partial && <button type="button" onClick={retry}>{t("projectTree.partialRecent")} · {t("common.retry")}</button>}
    {rows.length ? rows : !page.partial && <p role="status">{t("history.empty")}</p>}
  </>;
}
