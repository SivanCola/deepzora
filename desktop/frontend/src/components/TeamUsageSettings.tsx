import { useEffect, useRef, useState } from "react";
import type { TeamUsage, TeamView } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useT, type Translator } from "../lib/i18n";
import { formatMoneyAmount } from "../lib/money";
import { SettingsFeedback } from "./SettingsExperience";
import { SettingsField, SettingsSection } from "./SettingsForm";
import { SettingsSelect } from "./SettingsSelect";

function localDay(date: Date) {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

function recentDays(days: number) {
  const now = new Date();
  const to = localDay(now);
  now.setDate(now.getDate() - days + 1);
  return { from: localDay(now), to };
}

function sourceLabel(source: string, t: Translator) {
  switch (source) {
    case "executor": return t("context.sourceExecutor");
    case "planner": return t("context.sourcePlanner");
    case "subagent": return t("context.sourceSubagent");
    case "compaction": return t("context.sourceCompaction");
    case "classifier": return t("context.sourceClassifier");
    case "title": return t("context.sourceTitle");
    case "memory-review": return t("team.memoryReview");
    case "web-search": return t("chat.tool.search");
    case "goal-evaluator": return t("team.usageGoal");
    case "capability-router": return t("team.usageRouter");
    case "recovery-reviewer": return t("team.usageRecovery");
    default: return source;
  }
}

function UsageRecord({ team, row }: { team: TeamView; row: TeamUsage }) {
  const t = useT();
  const { agents, retiredAgents, groups, retiredGroups } = team.roster;
  const member = [...agents, ...retiredAgents].find(a => a.id === row.agentId);
  const group = [...groups, ...retiredGroups].find(g => g.id === row.groupId);
  const money = row.cost.originalTotals?.length ? row.cost.originalTotals : [row.cost.original];
  const cost = money.filter(item => item.currency).map(item => formatMoneyAmount(item.amount, item.currency)).join(" + ");
  const chat = row.groupId ? `${t("team.groupChat")} · ${group?.name || t("team.activityRemovedGroup")}`
    : row.agentId ? t("team.privateChat") : "";
  return (
    <article className="cap-skill-card team-usage-row">
      <h3>{member?.name || t(row.agentId ? "team.activityOther" : "team.usageUnattributed")}</h3>
      {chat && <p>{chat}</p>}
      {(row.usageSource || row.model) && <p className="team-settings__hint">
        {[row.usageSource && `${t("context.sourceBreakdown")} · ${sourceLabel(row.usageSource, t)}`, row.model].filter(Boolean).join(" · ")}
      </p>}
      <p>{t("team.usageTotals", { tokens: row.tokens.toLocaleString(), requests: row.requests.toLocaleString() })}</p>
      <p>{cost && row.cost.estimated ? "≈ " : ""}{cost || t("team.usageUnpriced")}{!row.cost.costComplete && cost ? ` · ${t("team.usageIncomplete")}` : ""}</p>
    </article>
  );
}

export function TeamUsageSettings({ team }: { team: TeamView }) {
  const t = useT();
  const [period, setPeriod] = useState("30");
  const [{ from, to }, setDates] = useState(() => recentDays(30));
  const [agent, setAgent] = useState("all");
  const [version, setVersion] = useState(0);
  const [rows, setRows] = useState<TeamUsage[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(true);
  const generation = useRef(0);
  const range = Date.parse(to) - Date.parse(from);
  const valid = range >= 0 && range <= 366 * 86400000;
  useEffect(() => {
    const own = ++generation.current;
    setRows([]);
    setError("");
    setBusy(valid);
    if (!valid) return;
    void app.GetTeamUsage({ from, to, agentId: "" }).then(list => {
      if (own === generation.current) setRows(list ?? []);
    }, cause => {
      if (own === generation.current) setError(String(cause));
    }).finally(() => {
      if (own === generation.current) setBusy(false);
    });
    return () => { generation.current++; };
  }, [from, to, version, valid]);

  const members = [...team.roster.agents, ...team.roster.retiredAgents];
  const visible = rows.filter(row => agent === "all" || (agent === "unattributed" ? !row.agentId : row.agentId === agent));
  const options = [
    { value: "all", label: t("team.usageAll") },
    { value: "unattributed", label: t("team.usageUnattributed") },
    ...members.map(member => ({ value: member.id, label: member.name })),
  ];
  const periods = [
    { value: "1", label: t("history.today") },
    ...[7, 30].map(count => ({ value: String(count), label: t("team.usageDays", { count }) })),
    { value: "custom", label: t("team.usageCustom") },
  ];
  return (
    <SettingsSection title={t("team.usage")} description={t("team.usageHint")}
      actions={<button className="btn btn--small" type="button" disabled={busy || !valid} onClick={() => {
        if (period !== "custom") setDates(recentDays(Number(period)));
        setVersion(v => v + 1);
      }}>{t("summary.refresh")}</button>}>
      {valid && !busy && !error && visible.length > 0 && <strong role="status">{t("team.usageTotals", {
        tokens: visible.reduce((sum, row) => sum + row.tokens, 0).toLocaleString(),
        requests: visible.reduce((sum, row) => sum + row.requests, 0).toLocaleString(),
      })}</strong>}
      <SettingsField label={t("team.usagePeriod")}>
        <SettingsSelect value={period} options={periods} onValueChange={value => {
          setPeriod(value);
          if (value !== "custom") setDates(recentDays(Number(value)));
        }} />
      </SettingsField>
      {period === "custom" && <>
        <SettingsField label={t("team.usageFrom")}><input className="mem-input" type="date" value={from} onChange={e => setDates({ from: e.target.value, to })} /></SettingsField>
        <SettingsField label={t("team.usageTo")}><input className="mem-input" type="date" value={to} onChange={e => setDates({ from, to: e.target.value })} /></SettingsField>
      </>}
      <SettingsField label={t("team.members")}><SettingsSelect value={agent} options={options} onValueChange={setAgent} /></SettingsField>
      {!valid && <SettingsFeedback kind="error">{t("team.usageInvalid")}</SettingsFeedback>}
      {error && <SettingsFeedback kind="error">{error}</SettingsFeedback>}
      {busy && <SettingsFeedback kind="loading" />}
      {valid && !busy && !error && !visible.length && <SettingsFeedback kind="empty">{t("team.usageEmpty")}</SettingsFeedback>}
      {visible.map(row => <UsageRecord key={JSON.stringify([row.agentId, row.groupId, row.seatId, row.model, row.usageSource])} row={row} team={team} />)}
    </SettingsSection>
  );
}
