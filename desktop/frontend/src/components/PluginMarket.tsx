import { useEffect, useState } from "react";
import { app, openExternal } from "../lib/bridge";
import { useI18n } from "../lib/i18n";
import type { PluginView } from "../lib/types";
import { SettingsFeedback } from "./SettingsExperience";
import { ErrorMessage } from "./ErrorMessage";

type Entry = {
  id: string;
  spec: string;
  name: string;
  version: string;
  commit: string;
  repo: string;
  path?: string;
  summary: Record<string, string>;
  channel: string;
  upstream?: { spec: string; version: string };
  capabilities?: string[];
};
type OfficialDependency = { id: string; version: string };
type OfficialDescriptor = {
  schemaVersion: number;
  id: string;
  name: string;
  version: string;
  description?: string;
  platform: string;
  arch: string;
  engineVersion?: string;
  hostProtocol: string;
  digest: string;
  bundleUrl?: string;
  dependencies?: OfficialDependency[];
};
type OfficialAction = {
  id: string;
  name: string;
  version: string;
  operation: string;
  enabled: boolean;
  manifestKind?: string;
  permissionTier?: string;
  execution?: string[];
  descriptor: OfficialDescriptor;
};
type OfficialPlan = {
  planId: string;
  rootId: string;
  actions: OfficialAction[];
  warnings?: string[];
};
function sameSource(p: PluginView, e: Entry) {
  const match =
    /^(?:https?:\/\/|git:)github\.com\/([^/]+\/[^/]+?)(?:\.git)?(?:\/tree\/[^/]+(?:\/(.+))?)?\/?$/i.exec(
      p.source || "",
    );
  return (
    !!match &&
    match[1].toLowerCase() === e.repo.toLowerCase() &&
    (match[2] || "") === (e.path || "")
  );
}
export function PluginMarket({
  installed,
  choose,
  onInstalled,
}: {
  installed: PluginView[];
  choose: (spec: string, p?: PluginView) => void;
  onInstalled?: () => void;
}) {
  const { t, locale } = useI18n();
  const [officialSource, setOfficialSource] = useState("");
  const [officialID, setOfficialID] = useState("");
  const [officialVersion, setOfficialVersion] = useState("");
  const [officialReplace, setOfficialReplace] = useState(false);
  const [officialDisabled, setOfficialDisabled] = useState(false);
  const [officialEntries, setOfficialEntries] = useState<OfficialDescriptor[]>([]);
  const [officialPlan, setOfficialPlan] = useState<OfficialPlan | null>(null);
  const [officialBusy, setOfficialBusy] = useState(false);
  const [officialError, setOfficialError] = useState("");
  const [officialDone, setOfficialDone] = useState("");
  const [officialDiscovered, setOfficialDiscovered] = useState(false);

  const discoverOfficial = async () => {
    setOfficialBusy(true);
    setOfficialError("");
    setOfficialDone("");
    setOfficialPlan(null);
    try {
      const raw = await app.DiscoverOfficialPlugins(officialSource.trim());
      const parsed = JSON.parse(raw);
      setOfficialEntries(Array.isArray(parsed) ? parsed : []);
      setOfficialDiscovered(true);
    } catch (error) {
      setOfficialError(String(error));
      setOfficialEntries([]);
      setOfficialDiscovered(true);
    } finally {
      setOfficialBusy(false);
    }
  };
  const planOfficial = async () => {
    setOfficialBusy(true);
    setOfficialError("");
    setOfficialDone("");
    try {
      const raw = await app.PlanOfficialPlugin(
        officialSource.trim(),
        officialID.trim(),
        officialVersion.trim(),
        officialReplace,
        officialDisabled,
      );
      setOfficialPlan(JSON.parse(raw));
    } catch (error) {
      setOfficialError(String(error));
      setOfficialPlan(null);
    } finally {
      setOfficialBusy(false);
    }
  };
  const installOfficial = async () => {
    if (!officialPlan) return;
    setOfficialBusy(true);
    setOfficialError("");
    setOfficialDone("");
    try {
      await app.InstallOfficialPlugin(
        officialSource.trim(),
        officialID.trim(),
        officialPlan.planId,
        officialVersion.trim(),
        officialReplace,
        officialDisabled,
      );
      setOfficialDone(t("official.installed"));
      setOfficialPlan(null);
      onInstalled?.();
    } catch (error) {
      setOfficialError(String(error));
    } finally {
      setOfficialBusy(false);
    }
  };
  const [topics, setTopics] = useState(false);
  const [q, setQ] = useState("");
  const [retry, setRetry] = useState(0);
  const [data, setData] = useState<{
    entries: Entry[];
    warning?: string;
  } | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setData(null);
    setError("");
    app
      .SearchPluginCatalog("", topics)
      .then((raw) => {
        if (live) setData(JSON.parse(raw));
      })
      .catch((e) => {
        if (live) setError(String(e));
      });
    return () => {
      live = false;
    };
  }, [topics, retry]);
  const rows = (data?.entries || []).filter((e) =>
    [
      e.id,
      e.name,
      e.repo,
      ...Object.values(e.summary),
      ...(e.capabilities || []),
    ]
      .join(" ")
      .toLowerCase()
      .includes(q.trim().toLowerCase()),
  );
  return (
    <>
    <section aria-label={t("market.discover")}>
      <div className="settings-toolbar">
        <input
          className="mem-input"
          aria-label={t("market.search")}
          placeholder={t("market.search")}
          value={q}
          onChange={(ev) => setQ(ev.target.value)}
        />
        <label>
          <input
            type="checkbox"
            checked={topics}
            onChange={(ev) => setTopics(ev.target.checked)}
          />
          {t("market.include")}
        </label>
        <button
          className="btn btn--small"
          type="button"
          onClick={() =>
            openExternal("https://github.com/SivanCola/deepzora-plugins#readme")
          }
        >
          {t("market.submit")}
        </button>
      </div>
      {error ? (
        <SettingsFeedback kind="error" onRetry={() => setRetry((i) => i + 1)}>
          {error}
        </SettingsFeedback>
      ) : !data ? (
        <SettingsFeedback kind="loading" />
      ) : null}
      {data?.warning && <p role="status">{data.warning}</p>}
      {data && !rows.length && <p className="mem-empty">{t("market.empty")}</p>}
      {rows.map((e) => {
        const p = installed.find((x) => sameSource(x, e));
        const current = p?.commit === e.commit;
        return (
          <article key={e.spec} className="cap-plugin-installer">
            <div className="settings-toolbar">
              <strong>{e.name}</strong>
              <span className="cap-source-badge">
                {t(
                  e.channel === "community"
                    ? "market.reviewed"
                    : e.channel === "unreviewed"
                      ? "market.unreviewed"
                      : "market.custom",
                )}
              </span>
            </div>
            <p>{e.summary[locale] || e.summary.en}</p>
            <button
              type="button"
              className="btn btn--small"
              onClick={() =>
                openExternal(
                  "https://github.com/" +
                    e.repo +
                    "/tree/" +
                    e.commit +
                    (e.path ? "/" + e.path : ""),
                )
              }
            >
              {t("market.source")}
            </button>
            <div className="drawer__summary">
              {e.repo} · v{e.version} · {e.commit.slice(0, 10)}
              {e.capabilities?.length ? " · " + e.capabilities.join(", ") : ""}
            </div>
            <button
              className="btn btn--small"
              type="button"
              disabled={current}
              onClick={() => choose(e.spec, p)}
            >
              {t(
                current
                  ? "caps.installedPlugins"
                  : p
                    ? "market.reviewUpdate"
                    : "caps.pluginPreview",
              )}
            </button>
            {e.upstream && (
              <button
                type="button"
                className="btn btn--small"
                onClick={() => choose(e.upstream!.spec)}
              >
                {t("market.unreviewed")} · v{e.upstream.version}
              </button>
            )}
          </article>
        );
      })}
    </section>
    <section aria-label={t("official.title")}>
      <h3>{t("official.title")}</h3>
      <div className="settings-toolbar">
        <input
          className="mem-input"
          aria-label={t("official.source")}
          placeholder={t("official.source")}
          value={officialSource}
          onInput={(ev) => setOfficialSource(ev.currentTarget.value)}
          onChange={(ev) => setOfficialSource(ev.target.value)}
        />
        <button
          type="button"
          className="btn btn--small"
          disabled={officialBusy || !officialSource.trim()}
          onClick={() => void discoverOfficial()}
        >
          {t("official.discover")}
        </button>
      </div>
      {officialDiscovered && !officialEntries.length && <p className="mem-empty">{t("official.empty")}</p>}
      {officialEntries.map((entry) => (
        <article key={entry.id + "@" + entry.version} className="cap-plugin-installer">
          <div className="settings-toolbar">
            <strong>
              {entry.name} <small>{entry.id}@{entry.version}</small>
            </strong>
            <button
              type="button"
              className="btn btn--small"
              onClick={() => {
                setOfficialID(entry.id);
                setOfficialVersion("");
                setOfficialPlan(null);
              }}
            >
              {t("official.use")}
            </button>
          </div>
          {entry.description && <p>{entry.description}</p>}
          <div className="drawer__summary">
            {entry.platform}/{entry.arch} · {entry.hostProtocol}
            {entry.engineVersion ? " · engine " + entry.engineVersion : ""} · {entry.digest.slice(0, 20)}…
          </div>
          <div className="drawer__summary">
            {t("official.deps")}:{" "}
            {entry.dependencies?.length
              ? entry.dependencies.map((dep) => dep.id + " " + dep.version).join(", ")
              : t("official.none")}
          </div>
        </article>
      ))}
      <div className="settings-toolbar">
        <input
          className="mem-input"
          aria-label={t("official.artifact")}
          placeholder={t("official.artifact")}
          value={officialID}
          onInput={(ev) => {
            setOfficialID(ev.currentTarget.value);
            setOfficialPlan(null);
          }}
          onChange={(ev) => {
            setOfficialID(ev.target.value);
            setOfficialPlan(null);
          }}
        />
        <input
          className="mem-input"
          aria-label={t("official.version")}
          placeholder={t("official.version")}
          value={officialVersion}
          onInput={(ev) => {
            setOfficialVersion(ev.currentTarget.value);
            setOfficialPlan(null);
          }}
          onChange={(ev) => {
            setOfficialVersion(ev.target.value);
            setOfficialPlan(null);
          }}
        />
        <label>
          <input type="checkbox" checked={officialReplace} onChange={(ev) => setOfficialReplace(ev.target.checked)} />
          {t("official.replace")}
        </label>
        <label>
          <input type="checkbox" checked={officialDisabled} onChange={(ev) => setOfficialDisabled(ev.target.checked)} />
          {t("official.disabled")}
        </label>
        <button
          type="button"
          className="btn btn--small"
          disabled={officialBusy || !officialSource.trim() || !officialID.trim()}
          onClick={() => void planOfficial()}
        >
          {t("official.preview")}
        </button>
      </div>
      {officialPlan && (
        <div className="cap-plugin-installer">
          <div className="drawer__summary">
            {t("official.planId")}: {officialPlan.planId}
          </div>
          {officialPlan.actions.map((action) => (
            <div key={action.id} className="drawer__summary">
              {action.operation} · {action.name} {action.id}@{action.version}
              {action.permissionTier ? " · " + t("official.permissionTier") + ": " + action.permissionTier : ""}
              {action.enabled ? "" : " · " + t("official.disabled")} · {t("official.deps")}:{" "}
              {action.descriptor.dependencies?.length
                ? action.descriptor.dependencies.map((dep) => dep.id + " " + dep.version).join(", ")
                : t("official.none")}
            </div>
          ))}
          {officialPlan.warnings?.map((warning) => (
            <p key={warning} role="status">
              {warning}
            </p>
          ))}
          <button type="button" className="btn btn--primary btn--small" disabled={officialBusy} onClick={() => void installOfficial()}>
            {t("official.install")}
          </button>
        </div>
      )}
      {officialError && <p role="alert"><ErrorMessage error={officialError} /></p>}
      {officialDone && <p role="status">{officialDone}</p>}
    </section>
    </>
  );
}
