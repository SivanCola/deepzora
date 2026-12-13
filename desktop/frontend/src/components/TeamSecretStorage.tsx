import { useCallback, useEffect, useRef, useState } from "react";
import type { TeamSecretStorageView, TeamSecretsView } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useTeamT } from "../lib/teamSettings.i18n";
import { InlineConfirmButton } from "./InlineConfirmButton";
import { SettingsFeedback } from "./SettingsExperience";

export function useTeamStorage(enabled: boolean) {
  const [storage, setStorage] = useState<TeamSecretStorageView | null>(null);
  const generation = useRef(0);
  const check = useCallback(async () => {
    const own = ++generation.current;
    setStorage(null);
    try {
      const next = await app.CheckTeamSecretStorage();
      if (own === generation.current) setStorage(next);
    } catch {
      if (own === generation.current) setStorage({ status: "unavailable", backend: "" });
    }
  }, []);
  useEffect(() => {
    if (enabled) void check();
    return () => {
      generation.current++;
    };
  }, [enabled, check]);
  return { storage, check };
}

export function TeamSecretProtection({
  storage,
  view,
  retry,
  migrate,
  disabled,
  migrated,
}: {
  storage: TeamSecretStorageView | null;
  view: TeamSecretsView;
  retry: () => void;
  migrate: () => Promise<void>;
  disabled: boolean;
  migrated: boolean;
}) {
  const t = useTeamT();
  const ready = storage?.status === "ready";
  const provider =
    storage?.backend === "keychain"
      ? t("team.secretStorageKeychain")
      : storage?.backend === "secret_service"
        ? t("team.secretStorageService")
        : storage?.backend === "kwallet"
          ? "KWallet"
          : "Windows DPAPI";
  return (
    <>
      {!storage ? (
        <SettingsFeedback kind="loading" />
      ) : ready ? (
        <SettingsFeedback kind="info">
          <strong>{t("team.secretStorageTitle", { provider })}</strong>
          <div>{t("team.secretStorageHint")}</div>
        </SettingsFeedback>
      ) : (
        <SettingsFeedback kind={view.hasProtected ? "error" : "info"} onRetry={retry}>
          {storage.status === "damaged"
            ? t("team.secretStorageDamaged")
            : view.hasProtected
              ? t("team.secretStorageLocked")
              : t("team.secretStorageUnavailable")}
        </SettingsFeedback>
      )}
      {!!view.legacyCount && (
        <SettingsFeedback kind="info">
          <p>{t("team.secretLegacyNotice", { count: view.legacyCount })}</p>
          <InlineConfirmButton
            label={t("team.secretMigrate")}
            confirmLabel={t("team.secretMigrateConfirm")}
            cancelLabel={t("common.cancel")}
            disabled={!ready || disabled}
            onConfirm={migrate}
          />
        </SettingsFeedback>
      )}
      {!!view.pendingMigration && (
        <SettingsFeedback kind="info" onRetry={retry}>
          {t("team.secretMigrationPending")}
        </SettingsFeedback>
      )}
      {migrated && !view.pendingMigration && !view.legacyCount && (
        <SettingsFeedback kind="success">{t("team.secretMigrated")}</SettingsFeedback>
      )}
    </>
  );
}
