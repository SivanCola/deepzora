import type { AppBindings } from "./bridge";
import { t } from "./i18n";
import { modeForPlan, normalizeCollaborationMode, normalizeMode, normalizeToolApprovalMode } from "./types";
import { decisionSurfaceMockFromInput, isLongDecisionOptionsMockInput } from "./decisionSurfaceMock";
import { makeMockMCPAppBindings } from "./mcpAppBridge";
import { makeMockPinnedContextBindings } from "./pinnedContextBridge";
import type { TabMeta, ToolApprovalMode } from "./types";
import { editMockGoalTab } from "./mockGoalLifecycle";
import { emit, withMockTabScope, delay } from "./mockBrowserRuntime";
import type { BrowserWorkspace } from "./mockBrowserWorkspace";

export function makeMockTurns(workspace: BrowserWorkspace) {
  const {
    settings, setMockTabRunning, currentMockTurnTabId, emitMockTurnStarted, emitMockTurnDone,
    emitMockPrompt, inboxQueuePreview, recoveryMock, mockInteractions, drainMockApprovalPreviews,
    approvals,
  } = workspace;
  let cancelled = false, pendingAskPreview = false;
  const submitMock = async (input: string, submissionID?: string): Promise<void> => {
    cancelled = false;
    emitMockTurnStarted(submissionID);
    const trimmedInput = input.trim().toLowerCase();
    // Deterministic browser QA for the real recovery/source components.
    if (trimmedInput === "/mock-protocol-recovery") {
      setMockTabRunning(currentMockTurnTabId(), false);
      emit({ kind: "turn_done", err: "上游拒绝了请求，但未提供具体原因", protocolRecovery: { id: "mock-protocol-once" } });
      return;
    }
    if (trimmedInput === "/recover-context mock-protocol-once") {
      await delay(1500);
      if (cancelled) return;
      emit({ kind: "tool_dispatch", tool: { id: "mock-search", name: "web_search", args: '{"query":"OpenCode documentation"}', readOnly: true } });
      emit({ kind: "tool_result", tool: { id: "mock-search", name: "web_search", args: '{"query":"OpenCode documentation"}', readOnly: true, output: JSON.stringify({ summary: "搜索摘要仍然可读。", sources: [], sources_status: "not_provided" }) } });
      emit({ kind: "notice", level: "info", code: "search_sources_not_provided", text: "搜索已完成，供应商未提供可用的结构化来源" });
      emitMockTurnDone(submissionID);
      return;
    }
    const decisionSurfaceMock = decisionSurfaceMockFromInput(trimmedInput);
    const goalMatch = /^\/goal(?:\s+([\s\S]*))?$/.exec(input.trim());
    if (goalMatch) {
      const arg = (goalMatch[1] ?? "").trim();
      const lowered = arg.toLowerCase();
      const active = workspace.tabs.find((tab) => tab.active);
      if (!arg || lowered === "status") {
        emit({ kind: "notice", level: "info", text: active?.goal ? `goal: ${active.goal}` : "goal: none" });
        emitMockTurnDone(submissionID);
        return;
      }
      if (["clear", "off", "stop", "done"].includes(lowered)) {
        workspace.tabs = workspace.tabs.map((tab) => (tab.active ? { ...tab, goal: "", goalStatus: "stopped", collaborationMode: "normal" } : tab));
        emit({ kind: "notice", level: "info", text: "goal cleared" });
        emitMockTurnDone(submissionID);
        return;
      }
      workspace.tabs = workspace.tabs.map((tab) => (tab.active ? { ...tab, goal: arg, goalStatus: "running", collaborationMode: "goal" } : tab));
      emit({ kind: "notice", level: "info", text: `goal set: ${arg}` });
      await delay(350);
      if (cancelled) return;
      const reply = `Autonomous goal run started for: **${arg}**\n\nMock run completed.\n\n[goal:complete]`;
      emit({ kind: "message", text: reply });
      workspace.tabs = workspace.tabs.map((tab) => (tab.active ? { ...tab, goal: "", goalStatus: "complete", collaborationMode: "normal" } : tab));
      emit({ kind: "notice", level: "info", text: "goal complete" });
      emitMockTurnDone(submissionID);
      return;
    }
    if (decisionSurfaceMock === "mcp_interaction") return (await import("./mockMCPInteraction")).showMockMCPInteraction(delay, () => cancelled, emitMockPrompt);
    if (decisionSurfaceMock === "tool_approval") {
      approvals.pending = true;
      approvals.prompt = { id: "mock-approval-preview", tool: "bash" };
      await delay(250);
      if (cancelled) return;
      emitMockPrompt({
        kind: "approval_request",
        approval: {
          id: "mock-approval-preview",
          tool: "bash",
          subject: t("mock.approvalSubject"),
        },
      });
      return;
    }
    if (
      trimmedInput === "/sandbox-escape-preview" ||
      trimmedInput === "sandbox escape preview" ||
      trimmedInput === "sandbox_escape preview" ||
      trimmedInput === "sandbox escape预览"
    ) {
      approvals.pending = true;
      approvals.prompt = { id: "mock-sandbox-escape-preview", tool: "sandbox_escape" };
      await delay(250);
      if (cancelled) return;
      emitMockPrompt({
        kind: "approval_request",
        approval: {
          id: "mock-sandbox-escape-preview",
          tool: "sandbox_escape",
          subject: t("mock.sandboxEscapeSubject"),
          reason: t("mock.sandboxEscapeReason"),
        },
      });
      return;
    }
    if (decisionSurfaceMock === "plan_approval") {
      approvals.pending = true;
      approvals.prompt = { id: "mock-plan-approval-preview", tool: "exit_plan_mode" };
      await delay(250);
      if (cancelled) return;
      emitMockPrompt({
        kind: "approval_request",
        approval: {
          id: "mock-plan-approval-preview",
          tool: "exit_plan_mode",
          subject: "",
        },
      });
      return;
    }
    if (isLongDecisionOptionsMockInput(trimmedInput)) {
      pendingAskPreview = true;
      await delay(250);
      if (cancelled) return;

      const longDescription = (...parts: string[]) => [...parts, ...parts, ...parts].join(" ");
      const longLabel = (...parts: string[]) => [...parts, ...parts, ...parts].join(" · ");
      const q1Option1Description = t("mock.askQ1Opt1Desc");
      const q1Option2Description = t("mock.askQ1Opt2Desc");
      const q1Option3Description = t("mock.askQ1Opt3Desc");
      const q2Option1Description = t("mock.askQ2Opt1Desc");
      const q2Option2Description = t("mock.askQ2Opt2Desc");
      const q2Option3Description = t("mock.askQ2Opt3Desc");
      const allowOnceDescription = t("approval.allowOnceDesc");
      const denyDescription = t("approval.denyDesc");

      emitMockPrompt({
        kind: "ask_request",
        ask: {
          id: "mock-long-options",
          questions: [
            {
              id: "long-options",
              header: `${t("mock.askQ1Header")} · QA`,
              prompt: `${t("mock.askQ1Prompt")} ${t("mock.askQ2Prompt")}`,
              options: [
                {
                  label: t("mock.askQ1Opt1Label"),
                  description: longDescription(q1Option1Description, q2Option1Description, allowOnceDescription),
                },
                {
                  label: t("mock.askQ1Opt2Label"),
                  description: longDescription(q1Option2Description, q2Option2Description, denyDescription),
                },
                {
                  label: t("mock.askQ1Opt3Label"),
                  description: longDescription(q1Option3Description, q2Option3Description, allowOnceDescription),
                },
                {
                  // Deliberately omit description here: this exercises the
                  // legacy/malformed payload fallback where the complete
                  // decision was placed in label instead of split into a
                  // short label plus supporting description.
                  label: longLabel(
                    t("mock.askQ2Opt1Label"),
                    t("mock.askQ1Opt3Label"),
                    t("mock.askQ2Opt3Label"),
                    t("mock.askQ1Opt1Label"),
                  ),
                },
                {
                  label: t("mock.askQ2Opt2Label"),
                  description: longDescription(
                    q2Option2Description,
                    "DecisionSurfacePreviewWithAnExtremelyLongUnbrokenIdentifierForOverflowVerification0123456789",
                    q1Option1Description,
                  ),
                },
                {
                  label: t("mock.askQ2Opt3Label"),
                  description: longDescription(q2Option3Description, q1Option1Description, q2Option2Description),
                },
                {
                  label: t("approval.deny"),
                  description: longDescription(denyDescription, q1Option2Description, q2Option1Description),
                },
              ],
            },
          ],
        },
      });
      return;
    }
    if (decisionSurfaceMock === "ask") {
      pendingAskPreview = true;
      await delay(250);
      if (cancelled) return;
      emitMockPrompt({
        kind: "ask_request",
        ask: {
          id: `mock-ask-preview-${Date.now()}`,
          questions: [
            {
              id: "q1",
              header: t("mock.askQ1Header"),
              prompt: t("mock.askQ1Prompt"),
              options: [
                { label: t("mock.askQ1Opt1Label"), description: t("mock.askQ1Opt1Desc") },
                { label: t("mock.askQ1Opt2Label"), description: t("mock.askQ1Opt2Desc") },
                { label: t("mock.askQ1Opt3Label"), description: t("mock.askQ1Opt3Desc") },
              ],
            },
            {
              id: "q2",
              header: t("mock.askQ2Header"),
              prompt: t("mock.askQ2Prompt"),
              options: [
                { label: t("mock.askQ2Opt1Label"), description: t("mock.askQ2Opt1Desc") },
                { label: t("mock.askQ2Opt2Label"), description: t("mock.askQ2Opt2Desc") },
                { label: t("mock.askQ2Opt3Label"), description: t("mock.askQ2Opt3Desc") },
              ],
            },
          ],
        },
      });
      return;
    }
    if (trimmedInput === "/todo-preview" || trimmedInput === "todo preview" || trimmedInput === "todo预览") {
      await delay(250);
      if (cancelled) return;
      emit({
        kind: "tool_dispatch",
        tool: {
          id: "mock-todo-preview",
          name: "todo_write",
          args: JSON.stringify({
            todos: [
              { content: t("mock.todo1"), status: "completed" },
              { content: t("mock.todo2"), status: "in_progress" },
              { content: t("mock.todo3"), status: "pending" },
            ],
          }),
          readOnly: false,
        },
      });
      await delay(150);
      emit({
        kind: "tool_result",
        tool: {
          id: "mock-todo-preview",
          name: "todo_write",
          args: JSON.stringify({
            todos: [
              { content: t("mock.todo1"), status: "completed" },
              { content: t("mock.todo2"), status: "in_progress" },
              { content: t("mock.todo3"), status: "pending" },
            ],
          }),
          output: "todo list updated",
          readOnly: false,
          durationMs: 150,
        },
      });
      emitMockTurnDone(submissionID);
      return;
    }
    if (trimmedInput === "/process-preview" || trimmedInput === "process preview" || trimmedInput === "过程预览") {
      await delay(200);
      if (cancelled) return;
      emit({ kind: "phase", text: "Preparing context" });
      await delay(120);
      emit({ kind: "notice", level: "info", text: "Loaded project instructions from AGENTS.md." });
      await delay(120);
      emit({ kind: "notice", level: "warn", text: "Network access is enabled; external results may change over time." });
      await delay(120);
      emit({ kind: "compaction_started", compaction: { trigger: "manual" } });
      await delay(320);
      emit({
        kind: "compaction_done",
        compaction: {
          trigger: "manual",
          messages: 6,
          summary: "Preserved the active task, relevant files, and UI decisions while trimming earlier exploratory context.",
        },
      });
      emit({ kind: "message", text: "Process card preview complete." });
      emitMockTurnDone(submissionID);
      return;
    }
    if (trimmedInput === "/nested-preview" || trimmedInput === "nested preview" || trimmedInput === "嵌套预览") {
      const parentId = "mock-nested-explore";
      await delay(180);
      if (cancelled) return;
      emit({
        kind: "reasoning",
        text: "我先快速探索相关文件，再整理这个工具行的视觉层级。",
      });
      emit({
        kind: "message",
        text: "",
        reasoning: "我先快速探索相关文件，再整理这个工具行的视觉层级。",
      });
      emit({
        kind: "tool_dispatch",
        tool: {
          id: parentId,
          name: "explore",
          args: JSON.stringify({ task: "在 Deepzora 前端中检查工具调用图标和嵌套调用展示" }),
          readOnly: true,
          profile: { model: "mock-deepzora", effort: "high" },
        },
      });
      for (let i = 1; i <= 30; i += 1) {
        if (cancelled) return;
        const id = `mock-nested-${i}`;
        const isSearch = i % 3 === 0;
        const name = isSearch ? "grep" : "read_file";
        const args = isSearch
          ? { pattern: i % 2 === 0 ? "tool__nested-count" : "explore", path: "desktop/frontend/src" }
          : { path: `desktop/frontend/src/${i % 2 === 0 ? "components/ToolCard.tsx" : "styles.css"}`, offset: i * 10, limit: 40 };
        emit({ kind: "tool_dispatch", tool: { id, name, args: JSON.stringify(args), readOnly: true, parentId } });
        emit({
          kind: "tool_result",
          tool: {
            id,
            name,
            readOnly: true,
            output: isSearch ? "3 matches" : "read 40 lines",
            durationMs: 24 + i,
          },
        });
        await delay(18);
      }
      emit({
        kind: "tool_result",
        tool: {
          id: parentId,
          name: "explore",
          readOnly: true,
          output: "已读 20 个文件 · 搜索 10 个文件",
          durationMs: 61510,
        },
      });
      emit({
        kind: "message",
        text: "Mock nested tool preview complete. The explore row now shows the compass count marker.",
      });
      emitMockTurnDone(submissionID);
      return;
    }
    // Simulate the server's pre-first-token latency so the deferred user bubble
    // and the "un-send on Esc before any reply" path are observable in browser
    // dev. Bail if cancelled during the wait — nothing was streamed yet.
    await delay(700);
    if (cancelled) return;
    const reasoningChunks = [
      "我先判断这是浏览器预览环境，所以不会调用真实 kernel。\n",
      "接着模拟 provider 的 reasoning delta：先展示思考过程，再切到正式回复。\n",
      "完成后前端应该把过程区折叠成“已工作 N 秒”。\n",
    ];
    for (const chunk of reasoningChunks) {
      if (cancelled) return;
      emit({ kind: "reasoning", reasoning: chunk });
      await delay(520);
    }
    if (cancelled) return;
    await delay(260);
    const reply =
      `You said: **${input}**\n\n` +
      "This is the browser dev mock — the real reply comes from the kernel " +
      "inside the desktop shell. Here's a fenced block to exercise the editor seam:\n\n" +
      "```go\nfunc main() {\n    println(\"hello from the mock\")\n}\n```\n";
    for (const ch of reply) {
      if (cancelled) break;
      emit({ kind: "text", text: ch });
      await delay(6);
    }
    emit({ kind: "message", text: reply });
    emit({
      kind: "tool_dispatch",
      tool: {
        id: "t1",
        name: "edit_file",
        args: '{"path":"main.go","old_string":"println(\\"hi\\")","new_string":"println(\\"hello\\")"}',
        readOnly: false,
      },
    });
    await delay(350);
    emit({
      kind: "tool_result",
      tool: { id: "t1", name: "edit_file", output: "edited main.go", readOnly: false, durationMs: 350 },
    });
    emit({
      kind: "usage",
      usage: {
        promptTokens: 1280,
        completionTokens: 64,
        totalTokens: 1344,
        cacheHitTokens: 1024,
        cacheMissTokens: 256,
        sessionCacheHitTokens: 1024,
        sessionCacheMissTokens: 256,
        cost: 0.0064,
        currency: "¥",
        currencyCode: "CNY",
        costComplete: true,
        displayComplete: true,
        displayStatus: "matched",
        costQuote: {
          original: { amount: "0.0064", currency: "CNY" },
          selected: { amount: "0.0064", currency: "CNY" },
          estimated: true,
          costComplete: true,
          displayComplete: true,
          complete: true,
          displayStatus: "matched",
          aggregateMode: "single_currency",
          modelRef: "deepseek-official/deepseek-v4-flash",
          rateBand: "off_peak",
          ratedAt: "2026-08-17T00:30:00Z",
        },
      },
    });
    emitMockTurnDone(submissionID);
  };

  const requireMockSubmissionIdentity = (tabID: string, submissionID: string): void => {
    if (!tabID?.trim()) throw new Error("tabId is required");
    if (!submissionID?.trim()) throw new Error("submissionId is required");
  };
  return {
    async SubmitToTabWithID(_tabID, input, submissionID) { requireMockSubmissionIdentity(_tabID, submissionID); const submit = submitMock; await withMockTabScope(_tabID, () => submit(input, submissionID)); },
    async StartTurnForTab(_tabID, input, submissionID) {
      requireMockSubmissionIdentity(_tabID, submissionID);
      const turnId = `mock-turn-${submissionID}`;
      const submit = submitMock;
      void withMockTabScope(_tabID, () => submit(input, submissionID)).catch((error) => {
        console.error("mock turn failed", error);
      });
      return { turnId, status: "started", disposition: "turn_started", runtimeEpoch: "mock", submissionId: submissionID };
    },
    async SubmitDisplayToTabWithID(_tabID, _display, input, submissionID) { requireMockSubmissionIdentity(_tabID, submissionID); await this.SubmitToTabWithID(_tabID, input, submissionID); },
    async SubmitInvocationsToTabWithID(_tabID, _display, input, _invocations, submissionID) { requireMockSubmissionIdentity(_tabID, submissionID); await this.SubmitToTabWithID(_tabID, input, submissionID); },
    async SubmitInitialGoalToTabWithID(_tabID, goal, display, input, invocations, _collaborationMode, _toolApprovalMode, submissionID) { requireMockSubmissionIdentity(_tabID, submissionID); await this.SetGoalForTab(_tabID, goal); if (invocations.length > 0) await this.SubmitInvocationsToTabWithID(_tabID, display, input, invocations, submissionID); else await this.SubmitDisplayToTabWithID(_tabID, display, input, submissionID); return []; },
    async SubmitEditedDisplayToTabWithID(_tabID, display, input, _original, submissionID) { requireMockSubmissionIdentity(_tabID, submissionID); await this.SubmitDisplayToTabWithID(_tabID, display, input, submissionID); },
    async RunShellForTab(_tabID, command) {
      await withMockTabScope(_tabID, async () => {
        cancelled = false;
        emitMockTurnStarted();
        await delay(100);
        if (cancelled) return;
        const id = `shell-${command.slice(0, 32)}`;
        emit({ kind: "tool_dispatch", tool: { id, name: "bash", args: JSON.stringify({ command }), readOnly: false } });
        await delay(200);
        if (cancelled) return;
        emit({ kind: "tool_progress", tool: { id, name: "bash", output: `$ ${command}\n(mock output)\n`, readOnly: false } });
        await delay(100);
        if (cancelled) return;
        emit({ kind: "tool_result", tool: { id, name: "bash", output: `$ ${command}\n(mock output)\n`, readOnly: false, durationMs: 300 } });
        emitMockTurnDone();
      });
    },
    async Steer(_text) {
      // Mock: emit a steer event as confirmation in the transcript.
      emit({ kind: "steer", text: _text });
    },
    async SteerForTab(_tabID, _text) {
      await this.Steer(_text);
    },
    async CaptureInboxTarget(tabID, sessionPath) {
      if (inboxQueuePreview) return (await inboxQueuePreview).CaptureInboxTarget(tabID, sessionPath);
      return { tabId: tabID, sessionPath, generation: 1, selection: 0 };
    },
    async InboxQueueForTarget(target, request) {
      if (inboxQueuePreview) return (await inboxQueuePreview).InboxQueueForTarget(target, request);
      const snapshot = await this.InboxSnapshot(target.tabId);
      if (request.kind !== "enqueue_steer") return { outcome: "unchanged" as const, snapshot };
      const itemId = `mock-steer-${Date.now()}`;
      emit({ kind: "steer", text: request.text || request.display || "", itemId });
      return { outcome: "applied" as const, snapshot, receipt: { itemId, disposition: "steer_accepted", position: 1, paused: false } };
    },
    async EnqueueInboxFollowupForTarget(target, display, submit, invocations, key) {
      if (inboxQueuePreview) return (await inboxQueuePreview).EnqueueInboxFollowupForTarget(target, display, submit, invocations, key);
      return { itemId: `mock-${Date.now()}`, disposition: "queued_followup", position: 1, paused: false };
    },
    async LookupInboxFollowupForTarget(target, key) {
      if (inboxQueuePreview) return (await inboxQueuePreview).LookupInboxFollowupForTarget(target, key);
      return { itemId: `mock-${key}`, disposition: "queued_followup", position: 1, paused: false, idempotent: true };
    },
    async InboxSnapshot(_tabID) {
      if (inboxQueuePreview) return (await inboxQueuePreview).InboxSnapshot(_tabID); if (recoveryMock) return (await import("./inboxRecoveryPreview")).inboxRecoveryPreviewSnapshot();
      return {
        revision: 0,
        paused: false,
        recovered: false, sessionPath: "",
        items: [],
        itemsCount: 0,
        bytes: 0,
        maxItems: 64,
        maxBytes: 64 * 1024 * 1024,
      };
    },
    async SteerInboxItemForTurn(tabID, turnID, itemID) {
      if (!turnID || mockInteractions.turnIdentity(tabID)?.turnId !== turnID) {
        throw new Error(`turn ${turnID} is not the active turn for tab ${tabID}`);
      }
      await withMockTabScope(tabID, async () => emit({ kind: "steer", itemId: itemID, turnId: turnID }));
      return { itemId: itemID, disposition: "steer_accepted", position: 1, paused: false };
    },
    async ReadInboxItem(_tabID, id) {
      return { id, displayText: "", rawText: "", submitText: "" };
    },
    async UpdateInboxItem() { },
    async DeleteInboxItem() { },
    async MoveInboxItem() { },
    async SetInboxPaused(_tabID, paused) { if (recoveryMock) (await import("./inboxRecoveryPreview")).setInboxRecoveryPreviewPaused(paused); },
    async RetryInboxItem() { },
    async Cancel() {
      cancelled = true;
      emitMockTurnDone();
    },
    async CancelTab(_tabID) {
      await withMockTabScope(_tabID, () => this.Cancel());
    },
    async CancelSessionForTab(_tabID) {
      await withMockTabScope(_tabID, () => this.Cancel());
      return { sessionRef: "", runtimeEpoch: "mock", accepted: true, alreadyIdle: false, recoveryRequired: false };
    },
    async CancelTabWithInboxItemsResult(_tabID, itemIDs) { await withMockTabScope(_tabID, () => this.Cancel()); return { discardedItemIds: [...itemIDs] }; },
    async InterruptTurnForTab(tabID, _turnID) { await withMockTabScope(tabID, () => this.Cancel()); },
    async InterruptTurnWithInboxItemsForTab(tabID, _turnID, itemIDs) { return this.CancelTabWithInboxItemsResult(tabID, itemIDs); },
    async AcceptDeliveryToTab() { },
    ...makeMockMCPAppBindings(), ...makeMockPinnedContextBindings(),
    async ResolvePromptForTab(tabID, promptID, _turnID, _runtimeEpoch, kind, answer) {
      await withMockTabScope(tabID, async () => {
        if (kind === "ask") {
          if (!pendingAskPreview) return;
          pendingAskPreview = false;
          const summary = (answer.questions ?? [])
            .map((question) => `${question.questionId}: ${(question.selected ?? []).join(", ") || "(no answer)"}`)
            .join("\n");
          emit({ kind: "message", text: `ask preview answered:\n\n${summary}` });
          emitMockTurnDone();
          return;
        }
        if (kind === "approval" || kind === "plan") {
          if (!approvals.pending) return;
          approvals.pending = false;
          approvals.prompt = undefined;
          const suffix = answer.persist ? "grant saved" : answer.session ? "grant active this session" : "allowed once";
          const text = kind === "plan"
            ? `plan preview answered: ${answer.action ?? "exit_plan"}`
            : `approval preview answered: ${answer.allow ? suffix : "denied"}`;
          emit({ kind: "message", text });
          emitMockTurnDone();
          return;
        }
        if (kind === "mcp") {
          if (!cancelled && (await import("./mockMCPInteraction")).consumeMockMCPInteraction(promptID)) {
            emit({ kind: "prompt_answered", itemId: promptID });
            emitMockTurnDone();
          }
          return;
        }
        throw new Error(`unsupported prompt kind: ${kind}`);
      });
    },
    async ResolvePromptForSession(target, answer) { await this.ResolvePromptForTab?.(target.tabId, target.promptId, target.turnId, target.runtimeEpoch, target.kind, answer); },
    async ReplayPendingPromptsForTab(_tabID) { },
    async ConfirmAction(req) {
      void req;
      return false;
    },
    async SetModeForTab(tabID, mode) {
      const nextMode = normalizeMode(mode);
      let nextToolApprovalMode: ToolApprovalMode | "" = "";
      workspace.tabs = workspace.tabs.map((tab) => {
        if (tab.id !== tabID) return tab;
        nextToolApprovalMode = normalizeToolApprovalMode(tab.toolApprovalMode);
        return {
          ...tab,
          mode: nextMode,
          collaborationMode: nextMode,
          toolApprovalMode: nextToolApprovalMode,
        };
      });
      return drainMockApprovalPreviews(nextToolApprovalMode);
    },
    async SetCollaborationModeForTab(tabID, mode) {
      const next = normalizeCollaborationMode(mode);
      workspace.tabs = workspace.tabs.map((tab) => {
        if (tab.id !== tabID) return tab;
        return {
          ...tab,
          collaborationMode: next,
          goal: next === "normal" || next === "plan" ? "" : tab.goal,
          mode: modeForPlan(next === "plan"),
        };
      });
    },
    async SetToolApprovalModeForTab(tabID, mode) {
      const next = normalizeToolApprovalMode(mode);
      settings.autoApproveTools = next === "danger-full-access";
      workspace.tabs = workspace.tabs.map((tab) =>
        tab.id === tabID
          ? {
            ...tab,
            toolApprovalMode: next,
            mode: normalizeMode(normalizeMode(tab.mode)),
          }
          : tab,
      );
      return drainMockApprovalPreviews(next);
    },
    async PermissionSnapshotForTab(tabID) {
      const tab = workspace.tabs.find((candidate) => candidate.id === tabID);
      if (!tab) throw new Error("tab not found");
      return {
        sessionId: tab.sessionPath || tab.id,
        generation: 1,
        revision: Number((tab as TabMeta & { permissionRevision?: number }).permissionRevision ?? 1),
        preset: normalizeToolApprovalMode(tab.toolApprovalMode),
        workspaceRoot: tab.workspaceRoot || tab.cwd || "",
        grants: [],
        capabilities: {
          backend: "mock",
          enforcement: "full",
          supportedPresets: ["read-only", "workspace-write", "danger-full-access"],
        },
      };
    },
    async SetPermissionPresetForTab(tabID, expectedSessionID, preset, expectedRevision) {
      const current = await this.PermissionSnapshotForTab(tabID);
      if (current.sessionId !== expectedSessionID) throw new Error("deepzora_error:permission_session_changed");
      if (current.revision !== expectedRevision) throw new Error("permission revision changed");
      await this.SetToolApprovalModeForTab(tabID, preset);
      workspace.tabs = workspace.tabs.map((tab) => tab.id === tabID ? { ...tab, permissionRevision: current.revision + 1 } as TabMeta : tab);
      return { ...current, revision: current.revision + 1, preset: normalizeToolApprovalMode(preset) };
    },
    async RevokePermissionGrantForTab(tabID, _scope, _target, expectedRevision) {
      const current = await this.PermissionSnapshotForTab(tabID);
      if (current.revision !== expectedRevision) throw new Error("permission revision changed");
      return { ...current, revision: current.revision + 1, grants: [] };
    },
    async SetComposerProfileForTab(tabID, collaborationMode, toolApprovalMode, goal) {
      const nextCollaboration = normalizeCollaborationMode(collaborationMode);
      const nextToolApproval = normalizeToolApprovalMode(toolApprovalMode);
      const nextGoal = goal.trim();
      settings.autoApproveTools = nextToolApproval === "danger-full-access";
      workspace.tabs = workspace.tabs.map((tab) => {
        if (tab.id !== tabID) return tab;
        const plan = !nextGoal && nextCollaboration === "plan";
        return {
          ...tab,
          collaborationMode: nextGoal ? "goal" : plan ? "plan" : "normal",
          toolApprovalMode: nextToolApproval,
          goal: nextGoal,
          goalStatus: nextGoal ? "running" : "stopped",
          mode: normalizeMode(modeForPlan(plan)),
        };
      });
      return drainMockApprovalPreviews(nextToolApproval);
    },
    async SetGoalForTab(tabID, goal) {
      const nextGoal = goal.trim();
      workspace.tabs = workspace.tabs.map((tab) =>
        tab.id === tabID
          ? {
            ...tab,
            goal: nextGoal,
            goalStatus: nextGoal ? "running" : "stopped",
            collaborationMode: nextGoal ? "goal" : "normal",
            mode: modeForPlan(false),
          }
          : tab,
      );
    },
    async EditGoalForTab(tabID, objective, maxGoalRounds) { workspace.tabs = workspace.tabs.map((tab) => editMockGoalTab(tab, tabID, objective, maxGoalRounds)); },
    async ResumeGoalForTab(tabID) {
      let resumed = false;
      workspace.tabs = workspace.tabs.map((tab) => {
        if (tab.id !== tabID || !tab.goal || tab.goalStatus === "complete") return tab;
        resumed = true;
        return { ...tab, goalStatus: "running", collaborationMode: "goal", goalRuntime: undefined };
      });
      return resumed;
    },
    async PauseGoalForTab(tabID) {
      let paused = false;
      workspace.tabs = workspace.tabs.map((tab) => {
        if (tab.id !== tabID || !tab.goal || tab.goalStatus !== "running") return tab;
        paused = true;
        return { ...tab, goalStatus: "blocked", goalRuntime: undefined };
      });
      return paused;
    },
    async ClearGoalForTab(tabID) { await this.SetGoalForTab(tabID, ""); },
    async CompactForTab() { },
    async NewSession() { },
    async NewSessionForTab() { },
    async ClearSession() { return { sessionPath: "", sessionGeneration: 0 }; },
    async ClearSessionForTab() { return { sessionPath: "", sessionGeneration: 0 }; },
    async CheckpointsForTab() {
      return [
        { turn: 0, prompt: "你好呀", files: ["src/App.tsx"], fileCount: 1, turnFileCount: 1, time: Date.now() - 30_000, canCode: true, canConversation: true },
      ];
    },
    async PreviewRewindForTab() {
      return { ok: true, canFiles: true, canConversation: true, planId: "mock", fileCount: 0 };
    },
    async CommitRewindForTab() {
      return { ok: true, undoAvailable: true, transactionId: "mock-tx" };
    },
    async UndoRewindForTab() {
      return { ok: true, undoAvailable: false };
    },
    async PreviewWorkspaceFileRevertForTab(_tabID, path) {
      return { ok: true, canFiles: true, path, planId: "mock-file" };
    },
    async CommitWorkspaceFileRevertForTab() {
      return { ok: true, undoAvailable: true, transactionId: "mock-file-tx" };
    },
  } satisfies Partial<AppBindings> & ThisType<AppBindings>;
}
