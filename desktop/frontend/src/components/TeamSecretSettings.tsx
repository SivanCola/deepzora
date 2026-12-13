import { useEffect, useState } from "react";
import type { TeamSecretMetadata, TeamSecretRequest, TeamView } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useTeamT } from "../lib/teamSettings.i18n";
import { notifyTeamChanged } from "../lib/useTeam";
import { useTeamSecrets } from "../lib/useTeamSecrets";
import { useTeamOperation } from "../lib/useTeamOperation";
import { SettingsFeedback } from "./SettingsExperience";
import { SettingsSection } from "./SettingsForm";
import { useTeamCardFocus } from "./useTeamCardFocus";
import { TeamSecretEditor } from "./TeamSecretEditor";
import { TeamSecretProtection, useTeamStorage } from "./TeamSecretStorage";
import { InlineConfirmButton } from "./InlineConfirmButton";

export function TeamSecretSettings({ team, recordId }: { team: TeamView; recordId?: string }) {
  const t = useTeamT(),
    secrets = useTeamSecrets(),
    operation = useTeamOperation();
  const [editing, setEditing] = useState<{
    secret: TeamSecretMetadata;
    request?: TeamSecretRequest;
    revision: number;
    rosterRevision: number;
  } | null>(null);
  const [saved, setSaved] = useState("");
  const view = secrets.view?.available && !secrets.error ? secrets.view : null;
  const { storage, check } = useTeamStorage(!!view);
  const [migrated, setMigrated] = useState(false);
  const retry = () => {
    void check();
    void secrets.reload();
  };
  const focus = useTeamCardFocus(recordId, !!view && !editing);
  const begin = (secret: TeamSecretMetadata, request?: TeamSecretRequest) => {
    setSaved("");
    setMigrated(false);
    operation.clearError();
    if (view) setEditing({ secret, request, revision: view.revision, rosterRevision: view.rosterRevision });
  };
  const done = async () => {
    await secrets.reload();
    setSaved("");
    setEditing(null);
    notifyTeamChanged();
  };
  const savedSecret = async (name?: string) => {
    await done();
    if (name) {
      setSaved(name);
      focus.focus(name);
    }
  };
  const remove = (secret: TeamSecretMetadata) =>
    view &&
    operation.run(
      { name: secret.name, revision: view.revision },
      (requestId) =>
        app.SaveTeamSecret({
          expectedRevision: view.revision,
          expectedRosterRevision: view.rosterRevision,
          requestId,
          operation: "delete",
          name: secret.name,
          purpose: "",
          value: "",
          agents: [],
          secretRequestId: "",
          confirmForget: false,
        }),
      done,
    );
  const migrate = async () => {
    if (!view || editing || !team.writable) return;
    const input = {
      expectedRevision: view.revision,
      expectedRosterRevision: view.rosterRevision,
      operation: "migrate",
      name: "",
      purpose: "",
      value: "",
      agents: [],
      secretRequestId: "",
      confirmForget: false,
      confirmMigration: true,
    };
    await operation.run(
      input,
      (requestId) => app.SaveTeamSecret({ ...input, requestId }),
      async () => {
        await done();
        setMigrated(true);
        void check();
      },
    );
  };
  return (
    <SettingsSection title={t("team.secrets")}>
      {view && (
        <TeamSecretProtection
          view={view}
          storage={storage}
          retry={retry}
          migrate={migrate}
          disabled={!team.writable || operation.busy || !!editing}
          migrated={migrated}
        />
      )}
      {!secrets.view && !secrets.error && <SettingsFeedback kind="loading" />}
      {((secrets.view && !secrets.view.available) || secrets.error) && (
        <SettingsFeedback kind="error" onRetry={() => void secrets.reload()}>
          {t("team.secretsUnavailable")}
        </SettingsFeedback>
      )}
      {focus.missing && <SettingsFeedback kind="info">{t("team.secretRequestUnavailable")}</SettingsFeedback>}
      {view && view.pendingCleanup > 0 && <SettingsFeedback kind="info">{t("team.secretCleanupPending")}</SettingsFeedback>}
      {operation.error && (
        <SettingsFeedback
          kind="error"
          onRetry={() => {
            operation.clearError();
            retry();
          }}
        >
          {operation.error === "conflict"
            ? t("team.conflict")
            : operation.error === "damaged"
              ? t("team.secretStorageDamaged")
              : operation.error === "locked"
                ? t("team.secretStorageLocked")
                : t("team.secretFailed")}
        </SettingsFeedback>
      )}
      {editing ? (
        <TeamSecretEditor
          key={`${editing.secret.name}:${editing.revision}`}
          initial={editing.secret}
          request={editing.request}
          revision={editing.revision}
          rosterRevision={editing.rosterRevision}
          team={view ? team : { ...team, writable: false }}
          protectedReady={storage?.status === "ready"}
          names={view?.secrets.map((s) => s.name) ?? []}
          retry={retry}
          onSaved={savedSecret}
          onCancel={() => setEditing(null)}
        />
      ) : (
        view && (
          <>
            <button
              className="btn btn--small"
              type="button"
              disabled={!team.writable || operation.busy}
              onClick={() => begin({ name: "", purpose: "", agents: [], updatedAt: new Date().toISOString() })}
            >
              {t("team.secretAdd")}
            </button>
            {view.requests.map((request) => (
              <article className="cap-skill-card" key={request.id} {...focus.props(request.id)}>
                <h3>{request.name}</h3>
                <p>
                  {team.roster.agents.find((a) => a.id === request.agent)?.name ?? request.agent} · {request.purpose}
                </p>
                <button
                  className="btn"
                  type="button"
                  disabled={!team.writable || operation.busy}
                  onClick={() => {
                    const prior = view.secrets.find((s) => s.name === request.name);
                    begin(
                      prior
                        ? { ...prior, agents: [...new Set([...prior.agents, request.agent])] }
                        : { name: request.name, purpose: request.purpose, agents: [request.agent], updatedAt: request.at },
                      request,
                    );
                  }}
                >
                  {t("team.secretRespond")}
                </button>
              </article>
            ))}
            {view.secrets.map((secret) => (
              <article className="cap-skill-card" key={secret.name} {...focus.props(secret.name)}>
                <h3>{secret.name}</h3>
                <p className="team-settings__preview">
                  {secret.expired
                    ? t("team.secretStorageExpired")
                    : secret.storage === "system"
                      ? t("team.secretStorageProtected")
                      : secret.storage === "session"
                        ? t("team.secretStorageTemporary")
                        : t("team.secretStorageLegacy")}
                </p>
                {saved === secret.name && <SettingsFeedback kind="success">{t("settings.changesSaved")}</SettingsFeedback>}
                <p>{secret.purpose}</p>
                <p>
                  {secret.agents.map((id) => team.roster.agents.find((a) => a.id === id)?.name ?? id).join(", ") ||
                    t("team.secretNobody")}
                </p>
                <div className="agent-preset-row__actions">
                  <button
                    className="btn"
                    type="button"
                    disabled={!team.writable || operation.busy}
                    onClick={() => begin(secret)}
                  >
                    {t("common.edit")}
                  </button>
                  <InlineConfirmButton
                    label={t("common.delete")}
                    confirmLabel={t("common.delete")}
                    cancelLabel={t("common.cancel")}
                    danger
                    disabled={!team.writable || operation.busy}
                    onConfirm={async () => {
                      await remove(secret);
                    }}
                  />
                </div>
              </article>
            ))}
            {view.retiredCount > 0 && (
              <InlineConfirmButton
                label={t("team.secretForget")}
                confirmLabel={t("team.secretForgetConfirm")}
                cancelLabel={t("common.cancel")}
                danger
                disabled={!team.writable || operation.busy}
                onConfirm={async () => {
                  await operation.run(
                    { revision: view.revision, forget: true },
                    (requestId) =>
                      app.SaveTeamSecret({
                        expectedRevision: view.revision,
                        expectedRosterRevision: view.rosterRevision,
                        requestId,
                        operation: "forget_retired",
                        name: "",
                        purpose: "",
                        value: "",
                        agents: [],
                        secretRequestId: "",
                        confirmForget: true,
                      }),
                    done,
                  );
                }}
              />
            )}
          </>
        )
      )}
    </SettingsSection>
  );
}

export function TeamSecretRequestCards({ tabID, onManage }: { tabID: string; onManage: (recordId: string) => void }) {
  const t = useTeamT(),
    secrets = useTeamSecrets();
  const [agent, setAgent] = useState("");
  useEffect(() => {
    let active = true;
    setAgent("");
    void app.TeamSecretSeatForTab(tabID).then(
      (seat) => {
        if (active && !seat.groupId) setAgent(seat.agentId);
      },
      () => {},
    );
    return () => {
      active = false;
    };
  }, [tabID]);
  if (!agent || !secrets.view?.available) return null;
  const requests = secrets.view.requests.filter((request) => request.agent === agent);
  return requests.length ? (
    <aside aria-label={t("team.secretRequests")}>
      {requests.map((request) => (
        <article className="cap-skill-card" key={request.id}>
          <h3>{request.name}</h3>
          <p>{request.purpose}</p>
          <button className="btn" type="button" onClick={() => onManage(request.id)}>
            {t("team.secretRespond")}
          </button>
        </article>
      ))}
    </aside>
  ) : null;
}
