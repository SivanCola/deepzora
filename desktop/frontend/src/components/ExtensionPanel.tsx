import { useMemo, useState } from "react";
import { GripVertical, Puzzle } from "lucide-react";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import { useToast } from "../lib/toast";
import type { ExtensionItem } from "../lib/useController";

// ExtensionPanel renders a host-drawn panel surface. It never hosts extension
// HTML/JS: drag-and-drop only reorders items between declared buckets, and
// every mutation is requested through the extension's handshake-declared UI
// action via the host bridge. Items and buckets are re-rendered per surface
// generation, so disabled plugins, reloaded runtimes and switched sessions
// drop stale panel state with their owning transcript tab.
export function ExtensionPanel({ item, tabId }: { item: ExtensionItem; tabId?: string }) {
  const t = useT();
  const { showToast } = useToast();
  const panel = item.panel;
  const initial = useMemo(() => {
    const buckets: Record<string, string> = {};
    for (const row of panel?.items ?? []) buckets[row.id] = row.bucket ?? "";
    return buckets;
  }, [panel]);
  const [assignments, setAssignments] = useState<Record<string, string>>(initial);
  const [dragId, setDragId] = useState<string | null>(null);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [result, setResult] = useState<{ text: string; error: boolean } | null>(null);
  if (!panel) return null;
  const bucketList = panel.buckets && panel.buckets.length > 0
    ? panel.buckets
    : [{ id: "", label: panel.draggable ? t("ext.panel.unsorted") : "" }];
  const bucketLabel = (id: string) => panel.buckets?.find((bucket) => bucket.id === id)?.label || id || t("ext.panel.unsorted");
  const itemsIn = (bucket: string) => panel.items.filter((row) => (assignments[row.id] || "") === bucket);
  const move = (itemId: string, bucket: string) => {
    if (!panel.draggable) return;
    setAssignments((current) => current[itemId] === bucket ? current : { ...current, [itemId]: bucket });
  };
  const invoke = async (actionId: string) => {
    if (busyAction) return;
    setBusyAction(actionId);
    try {
      const args: Record<string, string> = {
        surfaceId: item.surfaceId,
        items: JSON.stringify(panel.items.map((row) => ({ id: row.id, bucket: assignments[row.id] || row.bucket || "" }))),
      };
      const message = await app.InvokeExtensionAction(tabId ?? "", `/${item.pluginId}:${actionId}`, args);
      if (message) {
        setResult({ text: message, error: false });
        showToast(message, "info");
      }
    } catch (err) {
      const text = err instanceof Error ? err.message : String(err);
      setResult({ text, error: true });
      showToast(text, "error");
    } finally {
      setBusyAction(null);
    }
  };
  return (
    <section className="extension-panel" data-entrance={item.id} data-extension-surface={item.surfaceKey} data-panel-generation={item.generation ?? ""}>
      <header className="extension-panel__header">
        <Puzzle size={14} className="extension-card__icon" aria-hidden="true" />
        <span className="extension-card__title">{panel.title || item.pluginId}</span>
        <span className="extension-card__plugin">{item.pluginId}</span>
      </header>
      {panel.description ? <p className="extension-panel__description">{panel.description}</p> : null}
      <div className="extension-panel__buckets">
        {bucketList.map((bucket) => (
          <div
            key={bucket.id || "unsorted"}
            className="extension-panel__bucket"
            data-bucket={bucket.id}
            onDragOver={(event) => { if (panel.draggable) event.preventDefault(); }}
            onDrop={(event) => {
              event.preventDefault();
              const id = event.dataTransfer.getData("text/plain") || dragId;
              if (id) move(id, bucket.id);
              setDragId(null);
            }}
          >
            {bucket.label || bucket.id ? <h4 className="extension-panel__bucket-title">{bucket.label || bucket.id}</h4> : null}
            <ul className="extension-panel__list">
              {itemsIn(bucket.id).map((row) => (
                <li
                  key={row.id}
                  className="extension-panel__item"
                  draggable={Boolean(panel.draggable)}
                  onDragStart={(event) => {
                    if (!panel.draggable) return;
                    event.dataTransfer.setData("text/plain", row.id);
                    setDragId(row.id);
                  }}
                  onDragEnd={() => setDragId(null)}
                >
                  {panel.draggable ? <GripVertical size={14} className="extension-panel__grip" aria-hidden="true" /> : null}
                  <span className="extension-panel__label">{row.label || row.id}</span>
                  {row.detail ? <span className="extension-panel__detail">{row.detail}</span> : null}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>
      <div className="extension-panel__summary">
        {panel.items.map((row, index) => (
          <span key={row.id} className="extension-panel__summary-row">
            {index + 1}. {row.label || row.id} [{bucketLabel(assignments[row.id] || "")}]
          </span>
        ))}
      </div>
      {panel.actions && panel.actions.length > 0 ? (
        <div className="extension-card__actions">
          {panel.actions.map((action) => (
            <button
              key={action.actionId}
              type="button"
              className="btn btn--small"
              disabled={busyAction !== null}
              onClick={() => void invoke(action.actionId)}
            >
              {action.label || action.actionId}
            </button>
          ))}
        </div>
      ) : null}
      {result ? (
        <div className={`extension-card__result${result.error ? " extension-card__result--error" : ""}`}>{result.text}</div>
      ) : null}
    </section>
  );
}
