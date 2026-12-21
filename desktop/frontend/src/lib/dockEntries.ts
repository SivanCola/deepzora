// Entry configuration for the workspace tab picker and tab labels. Kept
// icon-free so the composition layer can import it synchronously.

import type { TabType } from "../store/activityBar";

export interface DockEntryConfig {
  id: string;
  labelKey: string;
  defaultTab: TabType;
}

export const DOCK_ENTRIES: DockEntryConfig[] = [
  { id: "context", labelKey: "rightDock.overview", defaultTab: "context" },
  { id: "files", labelKey: "workspace.filesTab", defaultTab: "file" },
  { id: "changed", labelKey: "workspace.changedTab", defaultTab: "changed" },
];

export function availableDockEntries(): DockEntryConfig[] {
  return DOCK_ENTRIES;
}
