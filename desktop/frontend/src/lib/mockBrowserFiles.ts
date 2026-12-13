import type { AppBindings } from "./bridge";
import type { ChatFileReferenceRequest, ChatFileReferenceResult, MarkdownSVGView, ComposerTarget } from "../generated/desktopContract.generated";
import { t } from "./i18n";
import { mockWorkspaceFile } from "./mockWorkspaceFile";
import type { ExternalOpenersView, MemorySuggestion, SkillSuggestion } from "./types";
import { emit } from "./mockBrowserRuntime";
import type { BrowserWorkspace } from "./mockBrowserWorkspace";

export function makeMockFiles(workspace: BrowserWorkspace) {
  const {
    mockModelsForTab, setMockTabModel,
  } = workspace;
  function mockExternalOpenerIconDataURL(color: string, label: string): string {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="${color}"/><text x="32" y="40" text-anchor="middle" font-family="system-ui" font-size="25" font-weight="700" fill="white">${label}</text></svg>`;
    return `data:image/svg+xml,${encodeURIComponent(svg)}`;
  }
  let mockEffort = "auto";
  return {
    async ListDir(rel: string) {
      // A tiny fake tree so the @ menu is navigable in browser dev.
      if (rel === "" || rel === "./") {
        return [
          { name: "internal", isDir: true },
          { name: "desktop", isDir: true },
          { name: "README.md", isDir: false },
          { name: "go.mod", isDir: false },
        ];
      }
      if (rel === "internal/") {
        return [
          { name: "control", isDir: true },
          { name: "boot", isDir: true },
          { name: "event.go", isDir: false },
        ];
      }
      return [{ name: "file.go", isDir: false }];
    },
    async ListDirForTab(_tabID: string, rel: string) {
      return this.ListDir(rel);
    },
    async ListDirForTarget(_target: ComposerTarget, rel: string) {
      return this.ListDir(rel);
    },
    async SearchFileRefs(query: string) {
      const q = query.toLowerCase();
      return ["desktop/frontend/src/lib/bridge.ts", "desktop/frontend/src/main.tsx", "internal/control/refs.go"]
        .filter((path) => path.split("/").pop()?.toLowerCase().includes(q))
        .map((name) => ({ name, isDir: false }));
    },
    async SearchFileRefsForTab(_tabID: string, query: string) {
      return this.SearchFileRefs(query);
    },
    async SearchFileRefsForTarget(_target: ComposerTarget, query: string) {
      return this.SearchFileRefs(query);
    },
    async ReadFile(rel: string) {
      return mockWorkspaceFile(rel);
    },
    async ReadFileForTab(_tabID: string, rel: string) {
      return this.ReadFile(rel);
    },
    async CreateWorkspaceBrowserPreviewForTab(_tabID: string, rel: string) {
      return `http://127.0.0.1:0/__deepzora_workspace_media/mock/${encodeURIComponent(rel)}`;
    },
    async ReadPresentedFileForTab(tabID: string, _toolCallID: string, path: string) {
      return this.ReadFileForTab(tabID, path);
    },
    async ReadPresentedFileSourceForTab(tabID: string, _toolCallID: string, path: string) {
      return this.ReadFileForTab(tabID, path);
    },
    async ReadPresentedTextPageForTab(_tabID: string, _toolCallID: string, path: string, offset: number, expectedVersion: string) {
      return { path, body: "", offset, nextOffset: offset, size: offset, hasMore: false, version: expectedVersion };
    },
    async ResolveChatFileReferencesForTab(_tabID: string, turnKey: string, candidates: ChatFileReferenceRequest[]): Promise<ChatFileReferenceResult> {
      return {
        turnKey,
        references: candidates.map(candidate => ({
          key: candidate.key,
          path: candidate.path,
          status: "unavailable" as const,
          actions: [],
          reason: "not-found" as const,
        })),
      };
    },
    async ReadReferenceFileForTab(tabID: string, path: string) {
      return this.ReadFileForTab(tabID, path);
    },
    async ReadReferenceFileSourceForTab(tabID: string, path: string) {
      return this.ReadFileForTab(tabID, path);
    },
    async SanitizeMarkdownSVG(): Promise<MarkdownSVGView> {
      return { ok: false, reason: "unsupported" };
    },
    async CreatePresentedBrowserPreviewForTab(tabID: string, _toolCallID: string, path: string) {
      return this.CreateWorkspaceBrowserPreviewForTab(tabID, path);
    },
    async RevokeWorkspaceBrowserPreview() { },
    async RevokeWorkspaceMediaPreview() { },

    async ResolveMarkdownImageForTab(_tabID: string, source: string) {
      return { url: source, openHref: source };
    },
    async WorkspaceRevisionForTab(_tabID: string) {
      return { revisions: { content: 0, tree: 0, workingTree: 0, gitMeta: 0, session: 0 }, watchState: "active" as const };
    },
    async WorkspaceChanges(_tabID: string) {
      return {
        gitAvailable: true,
        gitBranch: "main",
        added: 223,
        removed: 0,
        files: [
          {
            path: "desktop/frontend/src/components/WorkspacePanel.tsx",
            sources: ["session", "git"],
            gitStatus: "M",
            turns: [0, 2],
            latestPrompt: "Mock session edited the workspace panel.",
            latestTime: Date.now() - 60_000,
          },
          { path: "README.md", sources: ["git"], gitStatus: "??" },
          { path: "internal/control/controller.go", sources: ["session"], turns: [1], latestTime: Date.now() - 120_000 },
        ],
      };
    },
    async WorkspaceTurnChanges(_tabID: string, _sessionPath: string, turn: number, _resultID: string) {
      return { turn, coverage: "unknown" as const, files: [], reasons: [], added: 0, removed: 0 };
    },
    async WorkspaceTurnChangeDetail() { return null; },
    async TurnCheckLog() { return null; },
    async WorkspaceChangeDetail(_tabID: string, path: string) {
      return {
        source: "git" as const,
        added: 2,
        removed: 1,
        diff: `diff --git a/${path} b/${path}\n--- a/${path}\n+++ b/${path}\n@@ -1,2 +1,3 @@\n-old line\n+new line\n context\n+another line`,
      };
    },
    async GitBranches() {
      return ["main", "dev", "feature/branch-switcher"];
    },
    async GitBranchesForTab(_tabID: string, _workspaceRoot: string) { return this.GitBranches(); },
    async GitCheckoutForTab(_tabID: string, _workspaceRoot: string, branch: string) { await this.GitCheckout(branch); },
    async GitCreateBranchForTab(_tabID: string, _workspaceRoot: string, name: string) { await this.GitCreateBranch(name); },
    async GitCheckout(_branch: string) {
      console.info("mock GitCheckout", _branch);
    },
    async GitCreateBranch(_name: string) {
      console.info("mock GitCreateBranch", _name);
    },
    async WorkspaceGitHistory(_tabID: string, path: string) {
      return [
        { hash: "abcdef123456", author: "Mock Author", date: new Date().toISOString(), message: "Mock commit message for " + path },
      ];
    },
    async WorkspaceGitCommitDetail(_tabID: string, _hash: string, path: string) {
      if (path) {
        return { diff: "--- a/mock\n+++ b/mock\n@@ -1,1 +1,1 @@\n-mock\n+mock diff" };
      }
      return { files: ["mock_file_1.ts", "mock_file_2.ts"] };
    },
    async OpenLocalPath(path: string) {
      console.info("mock OpenLocalPath", path);
    },
    async OpenWorkspacePathForTab(_tabID: string, rel: string) {
      console.info("mock OpenWorkspacePath", rel);
    },
    async OpenPresentedPathForTab(tabID: string, _toolCallID: string, path: string) {
      return this.OpenWorkspacePathForTab(tabID, path);
    },
    async OpenReferencePathForTab(_tabID: string, path: string) {
      console.info("mock OpenReferencePathForTab", path);
    },
    async ResolvePresentedPathForTab(tabID: string, _toolCallID: string, path: string) {
      return this.ResolveWorkspacePathForTab(tabID, path);
    },
    async ResolveReferencePathForTab(_tabID: string, path: string) {
      return path;
    },
    async ResolveWorkspacePathForTab(_tabID: string, rel: string) { return `${workspace.cwd.replace(/[\\/]+$/, "")}/${rel.replace(/^[/\\]+/, "").replace(/[\\/]+$/, "")}`; },
    async ExternalOpeners() {
      return {
        openers: [
          { id: "vscode", name: "VS Code", kind: "editor", iconDataUrl: mockExternalOpenerIconDataURL("#1684d6", "V") },
          { id: "cursor", name: "Cursor", kind: "editor", iconDataUrl: mockExternalOpenerIconDataURL("#25262a", "C") },
          { id: "finder", name: "Finder", kind: "file-manager", iconDataUrl: mockExternalOpenerIconDataURL("#36aaf4", "F") },
          { id: "ghostty", name: "Ghostty", kind: "terminal", iconDataUrl: mockExternalOpenerIconDataURL("#264db6", ">") },
        ],
        preferred: "vscode",
      } as ExternalOpenersView;
    }, async ExternalOpenersForTab(_tabID: string) { return { ...(await this.ExternalOpeners()), workspaceOpenable: true }; },
    async SetPreferredExternalOpener(_id: string) { },
    async OpenWorkspaceInExternalOpenerForTab(_tabID: string, _id: string) { }, async OpenLocalPathInExternalOpener(path: string, id: string) { console.info("mock OpenLocalPathInExternalOpener", path, id); }, async SaveLocalPathAs(path: string) { console.info("mock SaveLocalPathAs", path); return path; },
    async RevealWorkspacePathForTab(_tabID: string, rel: string) {
      console.info("mock RevealWorkspacePath", rel);
    },
    async RevealPresentedPathForTab(tabID: string, _toolCallID: string, path: string) {
      return this.RevealWorkspacePathForTab(tabID, path);
    },
    async RevealReferencePathForTab(_tabID: string, path: string) {
      console.info("mock RevealReferencePathForTab", path);
    },
    async SaveWorkspacePathAsForTab(_tabID: string, rel: string) {
      console.info("mock SaveWorkspacePathAsForTab", rel);
      return rel;
    },
    async SavePresentedPathAsForTab(tabID: string, _toolCallID: string, path: string) {
      return this.SaveWorkspacePathAsForTab(tabID, path);
    },
    async SaveReferencePathAsForTab(_tabID: string, path: string) {
      return path;
    },
    async RevealPath(path: string) {
      console.info("mock RevealPath", path);
    },
    async PickExportFile(defaultFilename: string, _mimeType: string) {
      return defaultFilename;
    },
    async ExportGoalDiagnostics() {
      return "goal-diagnostics.json";
    },
    async ExportManualCreationDiagnostics() {
      return "deepzora-creation-diagnostics.json";
    },
    async SaveExportFile(path: string, payload: string, base64Encoded: boolean) {
      const a = document.createElement("a");
      let url = "";
      if (base64Encoded) {
        url = `data:application/octet-stream;base64,${payload}`;
      } else {
        url = URL.createObjectURL(new Blob([payload], { type: "text/plain;charset=utf-8" }));
      }
      a.href = url;
      a.download = path;
      document.body.appendChild(a);
      a.click();
      a.remove();
      if (!base64Encoded) URL.revokeObjectURL(url);
    },
    async SaveSessionMarkdownForTab(_tabID: string, path: string, title: string) {
      await this.SaveExportFile(path, `# ${title || "Deepzora session"}\n`, false);
    },
    async SaveExportImageFiles(path: string, payloads: string[]) {
      if (payloads.length === 0) throw new Error("No image payloads to export");
      const slash = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
      const dot = path.lastIndexOf(".");
      const extensionStart = dot > slash ? dot : path.length;
      const stem = path.slice(0, extensionStart);
      const extension = path.slice(extensionStart);
      for (let index = 0; index < payloads.length; index++) {
        const partPath = payloads.length > 1
          ? `${stem}-${index + 1}-of-${payloads.length}${extension}`
          : path;
        await this.SaveExportFile(partPath, payloads[index], true);
      }
    },
    async Models() {
      const active = workspace.tabs.find((tab) => tab.active) ?? workspace.tabs[0];
      return mockModelsForTab(active);
    },
    async ModelsForTab(tabID) {
      const tab = workspace.tabs.find((item) => item.id === tabID) ?? workspace.tabs.find((item) => item.active) ?? workspace.tabs[0];
      return mockModelsForTab(tab);
    },
    async SetModel(name) {
      setMockTabModel(undefined, name);
    },
    async SetModelForTab(tabID, name) {
      setMockTabModel(tabID, name);
    },
    async Effort() {
      return { supported: true, current: mockEffort, default: "high", levels: ["auto", "high", "max"] };
    },
    async EffortForTab() {
      return this.Effort();
    },
    async SetEffortForTab(_tabID, level) {
      mockEffort = level || "auto";
    },
    async ReloadRuntime(_tabID) { },
    async Memory() {
      return {
        available: true,
        storeDir: "~/.deepzora/projects/-mock/memory",
        storeGlobalDir: "~/.deepzora/memory/global",
        docs: [
          {
            path: "DEEPZORA.md",
            scope: "project",
            directory: ".",
            body: "# Deepzora project memory\n\nMock doc shown in the browser dev seam.\n\n## Notes\n\n- prefers concise replies",
            imports: [],
            depth: 0,
            order: 0,
            precedence: 0,
          },
          {
            path: "~/.deepzora/DEEPZORA.md",
            scope: "user",
            body: t("mock.memoryBody"),
            imports: [],
            depth: -1,
            order: 1,
            precedence: 1,
          },
        ],
        instructionDiagnostics: [],
        facts: [
          {
            name: "prefers-tabs",
            description: "User prefers tabs",
            type: "user",
            scope: "project",
            body: "Indent with tabs.",
            freshness: "fresh",
          },
        ],
        archives: [
          {
            name: "old-plan",
            description: "Superseded planning note",
            type: "project",
            scope: "project",
            body: "This plan was archived after the implementation changed.",
            path: "~/.deepzora/projects/-mock/memory/.archive/20260612-021500.000-old-plan.md",
            archivedAt: "2026-06-12T02:15:00Z",
            freshness: "current",
          },
        ],
        scopes: [
          { scope: "user", path: "~/.deepzora/DEEPZORA.md" },
          { scope: "project", path: "DEEPZORA.md" },
          { scope: "local", path: "DEEPZORA.local.md" },
        ],
        conflicts: [],
        lastRecall: {
          query: "",
          hits: [],
          omitted: 0,
          charBudget: 2400,
          usedChars: 0,
          suppressed: "no user turn yet",
        },
      };
    },
    async MemorySuggestions() {
      return {
        memories: [
          {
            id: "memory-prefers-concise-replies",
            name: "prefers-concise-replies",
            title: "Prefers concise replies",
            description: "User prefers concise replies unless detail is requested.",
            type: "user",
            scope: "project",
            body: "User prefers concise replies unless detail is requested.\n\n**Why:** Suggested from recent local history.\n**How to apply:** Keep answers brief by default.",
            reason: "future-facing preference",
            evidence: ["mock-session: always keep replies concise"],
          },
        ],
        skills: [
          {
            id: "skill-deepzora-pr-followup",
            name: "deepzora-pr-followup",
            description: "Review or update a Deepzora GitHub PR, address feedback, verify, and publish safely.",
            scope: "project",
            body: "# Deepzora PR Followup\n\nUse this skill for repeated Deepzora PR work.\n\n## Workflow\n\n1. Confirm branch and PR state.\n2. Inspect the diff.\n3. Fix actionable feedback.\n4. Verify and update the PR.\n",
            reason: "recent history repeatedly touched PR workflows",
            evidence: ["mock-pr-session: 提交到pr，并更新内容", "mock-review-session: 解决该pr下机器人提出来的问题"],
          },
        ],
        generatedAt: new Date().toISOString(),
        available: true,
        source: "mock",
      };
    },
    async AcceptMemorySuggestion(suggestion: MemorySuggestion) {
      emit({ kind: "notice", level: "info", text: `saved suggested memory → ${suggestion.name}` });
      return `${suggestion.name}.md`;
    },
    async AcceptSkillSuggestion(suggestion: SkillSuggestion) {
      emit({ kind: "notice", level: "info", text: `created suggested skill → ${suggestion.name}` });
      return `.deepzora/skills/${suggestion.name}/SKILL.md`;
    },
    async MemorySuggestionsForTab(_tabID: string) {
      return this.MemorySuggestions();
    },
    async AcceptMemorySuggestionForTab(_tabID: string, suggestion: MemorySuggestion) {
      return this.AcceptMemorySuggestion(suggestion);
    },
    async AcceptSkillSuggestionForTab(_tabID: string, suggestion: SkillSuggestion) {
      return this.AcceptSkillSuggestion(suggestion);
    },
    async MemoryForTab(_tabID: string) {
      return this.Memory();
    },
    async MemoryRevisions(_ref: string) {
      return [];
    },
    async MemoryRevisionsForTab(_tabID: string, ref: string) {
      return this.MemoryRevisions(ref);
    },
    async RestoreMemoryRevision(ref: string, revision: number) {
      emit({ kind: "notice", level: "info", text: `restored revision → ${ref}@${revision}` });
      return {
        id: ref,
        revision: revision + 1,
        name: ref,
        description: "Restored memory revision",
        type: "project",
        scope: "project",
        body: "Restored guidance.",
        freshness: "fresh",
      };
    },
    async RestoreMemoryRevisionForTab(_tabID: string, ref: string, revision: number) {
      return this.RestoreMemoryRevision(ref, revision);
    },
    async Remember(_scope: string, _note: string) {
      emit({ kind: "notice", level: "info", text: `remembered → ${_scope}` });
      return `${_scope} DEEPZORA.md (mock): ${_note}`;
    },
    async RememberForTab(_tabID: string, scope: string, note: string) {
      return this.Remember(scope, note);
    },
    async Forget(_name: string) {
      emit({ kind: "notice", level: "info", text: `forgot → ${_name}` });
    },
    async ForgetForTab(_tabID: string, name: string) {
      return this.Forget(name);
    },
    async RestoreArchivedMemory(archivePath: string) {
      emit({ kind: "notice", level: "info", text: `restored → ${archivePath}` });
      return {
        id: "mock-restored-memory",
        revision: 2,
        name: "restored-memory",
        description: "Recovered archived memory",
        type: "project",
        scope: "project",
        body: "Recovered guidance.",
        freshness: "fresh",
      };
    },
    async RestoreArchivedMemoryForTab(_tabID: string, archivePath: string) {
      return this.RestoreArchivedMemory(archivePath);
    },
    async SaveDoc(_path: string, _body: string) {
      emit({ kind: "notice", level: "info", text: `saved → ${_path}` });
      return _path;
    },
    async SaveDocForTab(_tabID: string, path: string, body: string) {
      return this.SaveDoc(path, body);
    },
  } satisfies Partial<AppBindings> & ThisType<AppBindings>;
}
