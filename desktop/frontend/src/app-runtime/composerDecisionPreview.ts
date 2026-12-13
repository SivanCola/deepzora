import { decisionSurfaceMockFromInput } from "../lib/decisionSurfaceMock";
import { activeTabMirror } from "./activeTabMirror";
import type { ComposerRouterInput } from "./useComposerRouter";

export type MockWorkView = {
  running: true;
  pendingPrompt: false;
  cancellable: true;
  jobs: { id: string; kind: string; label: string; status: string; startedAt: number }[];
};

export function previewDecision(value: string, sourceTabId: string, { ports, t }: ComposerRouterInput): boolean {
  const decisionMock = decisionSurfaceMockFromInput(value);
  if (decisionMock === "workspace_conflict" || decisionMock === "mode_jobs" || decisionMock === "close_active" || decisionMock === "clear_context") {
    if (activeTabMirror().current !== sourceTabId) throw new Error("deepzora_error:inbox_not_submitted");
    ports.clearWorkspaceConflict();
    ports.setPendingClose(null);
    ports.setClearContextPending(false);
    const mockWork: MockWorkView = {
      running: true,
      pendingPrompt: false,
      cancellable: true,
      jobs: [
        { id: "mock-decision-build", kind: "bash", label: "pnpm build", status: "running", startedAt: Date.now() - 42_000 },
        { id: "mock-decision-test", kind: "bash", label: "go test ./...", status: "running", startedAt: Date.now() - 18_000 },
      ],
    };
    if (decisionMock === "workspace_conflict") {
      ports.setWorkspaceConflict({
        state: "local",
        ownerTabId: "mock-workspace-writer",
        ownerTitle: t("mock.topicDevStandard"),
        ownerWork: mockWork,
        canReveal: true,
        canCreateWorktree: true,
      });
    } else if (decisionMock === "close_active") {
      ports.setPendingClose({ tabId: sourceTabId, work: mockWork, stopping: false });
    } else {
      ports.setClearContextPending(true);
    }
    return true;
  }
  return false;
}
