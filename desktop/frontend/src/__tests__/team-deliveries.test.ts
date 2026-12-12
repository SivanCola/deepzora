import assert from "node:assert/strict";
import { test } from "node:test";
import { canonicalMessage } from "../lib/canonicalTranscriptBackend";
import { historyMessagesToItems } from "../lib/historyItems";
import { teamInputFrame } from "../lib/teamInput";
import { mountedDeliveryKey } from "../lib/teamNavigation";
import { ChatSource } from "../lib/chatViewSource";
import { TeamGroupProjection } from "../lib/teamGroupProjection";
import { resolveScheduleTime, scheduleLocalValue } from "../lib/teamScheduleTime";
import { t } from "../lib/i18n";
import { declinedTeamTool, exchangeRecipient, exchangeSource, teamToolLabel } from "../lib/teamActivity";
import type { Item } from "../lib/useController";
import { approvalToolLabel } from "../components/approvalToolLabel";
import type { GroupLine, PersistentMessage } from "../generated/desktopContract.generated";

const record: PersistentMessage = {
  role: "user",
  messageId: "host-input",
  position: 1,
  version: 1,
  eventSequence: 1,
  visibleTurn: 1,
};

test("team tool calls and approval cards identify the same change", () => {
  assert.equal(teamToolLabel("update_agent", t), t("team.toolSettings"));
  assert.equal(teamToolLabel("update_agent", t), approvalToolLabel("team_change", t));
  assert.equal(teamToolLabel("remember_shared", t), approvalToolLabel("team_shared_memory", t));
  assert.equal(approvalToolLabel("request_secret", t), t("team.toolRequestSecret"));
  assert.equal(approvalToolLabel("unrelated", t), "unrelated");
  assert.equal(teamToolLabel("constructor", t), "");
});
const from = 'from="Ada" agent="a-0000000000000001" exchange="x-0000000000000002"';
const header = "<agent-message " + from + ' reply="me">';
const request = header + "\nPlease check this\n</agent-message>\nprivate delivery context";
const task =
  '<scheduled-task id="s-0000000000000003" name="Review \\"A\\"">\nChecklist\n</scheduled-task>\ninternal instructions';

test("only a host delivery becomes a non-editable assignment", () => {
  const raw = { role: "user", origin: "host", raw_content: request, createdAt: 101, content: "message from Ada" };
  const row = canonicalMessage(record, raw);
  assert.equal(row.code, "team.input");
  assert.equal(row.detail, header);
  assert.equal(row.content, "Please check this");
  assert.equal(row.createdAt, 101);
  const { items } = historyMessagesToItems([row], "test:");
  assert.equal(items.length, 1);
  const item = items[0];
  assert.equal(item.kind, "notice");
  assert.deepEqual(item.teamInput, {
    kind: "request",
    name: "Ada",
    agent: "a-0000000000000001",
    exchange: "x-0000000000000002",
    replyTo: "me",
  });
  assert.equal(item.text, "Please check this");
  for (const other of [
    { origin: "user", content: request },
    { origin: undefined },
    { local_only: true },
    { role: "assistant" },
  ]) {
    assert.notEqual(canonicalMessage(record, { ...raw, ...other }).code, "team.input");
  }
  for (const malformed of [
    "prefix" + request,
    request.split("</agent-message>")[0],
    request.replace("reply=", "private="),
    request.replace("agent-message", "group-turn"),
  ]) {
    assert.equal(teamInputFrame(malformed), undefined);
    assert.notEqual(canonicalMessage(record, { ...raw, raw_content: malformed }).code, "team.input");
  }
  assert.deepEqual(historyMessagesToItems([{ ...row, detail: "<unknown>" }], "test:").items, []);
});

test("failed replies survive an empty body without exposing host commentary", () => {
  const text =
    "<agent-reply " + from + ' status="interrupted" code="canceled">\n\n</agent-reply>\ninternal instructions';
  const row = canonicalMessage(record, { role: "user", origin: "host", raw_content: text });
  const item = historyMessagesToItems([row], "test:").items[0];
  assert.equal(item.kind, "notice");
  assert.equal(item.teamInput?.kind, "reply");
  assert.equal(item.teamInput.status, "interrupted");
  assert.equal(item.text, "");
});

test("all speakers and scheduled posts remain visible in group history", () => {
  const line: GroupLine = {
    seq: 1,
    kind: "post",
    from: "user",
    text: "hello",
    everyone: true,
    at: "2026-12-12T00:00:00Z",
  };
  const lines: GroupLine[] = [
    line,
    { ...line, seq: 2, from: "a-0000000000000001", text: "First", everyone: false },
    { ...line, seq: 3, from: "a-0000000000000002", text: "Second", everyone: false },
    { ...line, seq: 4, source: "scheduler", text: task, everyone: false },
    { ...line, seq: 5, text: task, everyone: false },
    { ...line, seq: 6, kind: "event", event: "stopped", code: "turn.cancelled", everyone: false },
  ];
  const items = new TeamGroupProjection().update("group", lines, [], t);
  assert.ok(items[5].kind === "notice" && items[5].text.endsWith(t("team.event.stopped")));
  assert.ok(items[0].speaker?.name.includes("@" + t("team.everyone")));
  const posted = items[3];
  assert.equal(posted.kind, "notice");
  assert.deepEqual(posted.teamInput, { kind: "schedule", id: "s-0000000000000003", name: 'Review "A"' });
  assert.equal(posted.text, "Checklist");
  assert.equal(items[4].kind, "user");
  const source = new ChatSource("group");
  source.update({ items, running: false, hydrating: false, hasOlder: false, loadingOlder: false });
  const nodes = source.getOrderSnapshot().map((key) => source.getNodeSnapshot(key));
  const speakers = nodes.filter((node) => node?.kind === "assistant");
  assert.equal(speakers.length, 2);
  assert.notEqual(speakers[0]?.turnKey, speakers[1]?.turnKey);
  assert.ok(nodes.some((node) => node?.kind === "notice" && node.item.teamInput?.kind === "schedule"));
  for (const node of nodes) if (node?.kind === "process") assert.ok(!node.members.includes(posted.id));
});

test("the same schedule can repeat without moving a jump to the wrong private or group card", () => {
  const source = new ChatSource("team");
  const delivery = { kind:"schedule", id:"s-0000000000000003", occurrence:"second" } as const;
  const row = canonicalMessage(record, { role:"user", origin:"host", raw_content:task });
  const privateItems = ["first","second"].map(id => ({
    ...historyMessagesToItems([row], "test:").items[0], id:"he:m:"+id,
  }));
  const options = { running:false, hydrating:false, hasOlder:false, loadingOlder:false };
  source.update({...options, items:privateItems});
  const locate = (messageId:string) => mountedDeliveryKey(source.getOrderSnapshot(), source, {messageId, delivery});
  assert.equal(locate("second"),"he:m:second");
  assert.equal(locate("missing"),undefined);
  const group = new TeamGroupProjection();
  const lines:GroupLine[] = ["first","second"].map((requestId,i)=>({
    seq:i+1, kind:"post", from:"user", source:"scheduler", requestId, text:task, at:"2026-12-12T00:00:00Z",
  }));
  const items = group.update("group",lines,[],t);
  source.update({...options, items});
  assert.equal(locate("second"),items[1].id);
  const replaced = group.update("group",[lines[0],{...lines[1],requestId:"third"}],[],t);
  source.update({...options, items:replaced});
  assert.equal(locate("second"),undefined,"replaced occurrence must not reuse the old card");
});

test("team receipts are deduplicated per call, even with prompt ID reuse after restart", () => {
  const receipt = { id: "1", tool: "team_shared_memory", kind: "tool", outcome: "deny", subject: "team:" };
  const notice = (id: string): Item => ({ kind: "notice", id, level: "info", text: "", decisionReceipt: receipt });
  const refusal = { kind: "tool", id: "call-a", name: "remember_shared", args: "{}", readOnly: false,
    status: "error", output: "error: team.declined: The user declined this shared memory change." } as const;
  assert.equal(declinedTeamTool(refusal), true);
  assert.equal(declinedTeamTool({ ...refusal, name: "shell" }), false);
  assert.equal(declinedTeamTool({ ...refusal, status: "done" }), false);
  assert.equal(declinedTeamTool({ ...refusal, output: "error: team.memory_conflict: changed" }), false);
  const items: Item[] = [refusal, notice("n0"), notice("he:m:1:notice:1"),
    { ...refusal, id: "call-b" }, notice("n1"), notice("he:m:2:notice:1"),
    { ...refusal, id: "call-c", output: "error: team.memory_conflict: changed" }];
  const source = new ChatSource("team");
  source.update({ items, running: false, hydrating: false, hasOlder: false, loadingOlder: false });
  const nodes = source.getOrderSnapshot().map(key => source.getNodeSnapshot(key));
  assert.equal(nodes.filter(n => n?.kind === "notice").length, 2);
  assert.equal(nodes.find(n => n?.kind === "process")?.failureCount, 1, "only real failures count");
});

test("handoff navigation follows the correct side and never invents an undelivered reply", () => {
  const exchange = { id: "x-1234567890abcdef", to: "a-to", from: "a-from", at: "", state: "replied", returned: true, replyTo: "me" };
  assert.deepEqual(exchangeRecipient(exchange.to, exchange.id).delivery, { kind: "request", id: exchange.id });
  assert.deepEqual(exchangeSource(exchange).delivery, { kind: "reply", id: exchange.id });
  assert.equal(exchangeSource({ ...exchange, returned: false }).delivery, undefined);
  assert.equal(exchangeSource({ ...exchange, replyTo: "user" }).delivery, undefined);
  assert.deepEqual(exchangeSource({ ...exchange, group: "g-group" }), { kind: "group", id: "g-group" });
});

test("scheduled wall time round trips in its selected zone and rejects ambiguous minutes", () => {
  const date = "2027-01-08T02:35:00.000Z";
  assert.equal(scheduleLocalValue(date, "Asia/Singapore"), "2027-01-08T10:35");
  assert.equal(resolveScheduleTime("2027-01-08T10:35", "Asia/Singapore").instant, date);
  assert.equal(resolveScheduleTime("2027-01-08T08:20", "Asia/Kathmandu").instant, date);
  assert.equal(resolveScheduleTime("2027-03-14T02:30", "America/New_York").error, "gap");
  assert.equal(resolveScheduleTime("2027-11-07T01:30", "America/New_York").error, "overlap");
  assert.equal(resolveScheduleTime("", "UTC").error, "missing");
  assert.equal(scheduleLocalValue("0001-01-01T00:00:00Z", "UTC"), "");
});
