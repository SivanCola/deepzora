import { useCallback } from "react";
import { useI18n, type DictKey, type Locale } from "./i18n";

// Loaded with Team settings, not the application shell.
export const teamSettingsEn = {
  "team.secretStorageTitle": "System protection ready · {provider}",
  "team.secretGrantPreview": "Access after saving · {names}",
  "team.secretValueNew": "Use at least 4 characters. The value won’t be shown after saving.",
  "team.secretNameHint": "Start with an uppercase letter. Digits and underscores are allowed.",
  "team.secretsUnavailable": "Team secrets are unavailable in this desktop environment.",
  "team.secretRequestUnavailable": "This request was handled or is no longer available.",
  "team.secretStorageUnavailable": "System protection is unavailable here. Choose this session only to use a secret until you quit.",
  "team.secretStorageLocked": "Unlock the system credential store and retry. Outbound requests are paused until secrets can be masked again.",
  "team.secretStorageDamaged": "Restore the original key files and system credentials, then retry. Existing files will not be overwritten.",
  "team.secretStorageDenied": "Your input is still here. Unlock the credential store and retry, or choose this session only.",
  "team.secretStorageLegacy": "Legacy · unencrypted",
  "team.secretLegacyNotice": "{count} legacy values remain unencrypted, including values kept for masking. Migration verifies encrypted copies before removing originals and preserves member access.",
  "team.secretMigrate": "Protect existing secrets",
  "team.secretMigrateConfirm": "Confirm migration",
  "team.secretMigrated": "Secrets migrated and verified. Member access is unchanged.",
  "team.secretMigrationPending": "Encrypted copies saved. Remaining originals will be removed when protection is available.",
  "team.secretStorageMode": "Storage",
  "team.secretStorageProtected": "System protected",
  "team.secretStorageTemporary": "This session only",
  "team.secretSessionHint": "The value stays in memory and expires when the service exits.",
  "team.secretStorageExpired": "Session expired",
  "team.secretStorageKeychain": "macOS Keychain",
  "team.secretStorageService": "Linux Secret Service",
  "team.secretStorageNotReady": "Choose an available storage option.",
  "team.secretExists": "Edit the existing secret to change its value or access.",
  "team.secrets": "Team secrets",
  "team.secretCleanupPending": "Retired masking was forgotten. Some local credential files await cleanup; Desktop will retry automatically while open.",
  "team.secretStorageHint": "Secrets are encrypted on this device. Only authorized members can use them in commands. You can revoke access at any time.",
  "team.secretFailed": "The secret change could not be applied. Reload current authorizations and review before retrying.",
  "team.secretAdd": "Add secret",
  "team.secretRespond": "Review secret request",
  "team.secretRequests": "Private secret requests",
  "team.secretNobody": "No members authorized",
  "team.secretForget": "Forget retired masking values",
  "team.secretForgetConfirm": "Remove masking of old values, including in history?",
  "team.secretName": "Variable name",
  "team.secretPurpose": "Purpose",
  "team.secretValue": "Secret value",
  "team.secretValueHint": "Leave blank to keep the current value when changing the purpose or access.",
  "team.secretMembers": "Authorized members",
  "team.secretMembersHint": "An empty selection authorizes nobody. New members never inherit this grant.",
  "team.secretDecline": "Decline request",
};

export type TeamSettingsKey = keyof typeof teamSettingsEn;
export const teamSettingsZh = {
  "team.secretStorageTitle": "系统保护已就绪 · {provider}",
  "team.secretGrantPreview": "保存后可使用 · {names}",
  "team.secretValueNew": "至少 4 个字符。保存后不再显示。",
  "team.secretNameHint": "用大写字母开头，可包含数字和下划线。",
  "team.secretsUnavailable": "当前桌面环境未启用团队密钥。",
  "team.secretRequestUnavailable": "此请求已处理或不再可用。",
  "team.secretStorageUnavailable": "当前环境无法使用系统保护。可以选择仅本次使用，退出后需重新输入。",
  "team.secretStorageLocked": "无法解锁密钥。请解锁系统凭据服务并重试。恢复脱敏前会暂停外发请求。",
  "team.secretStorageDamaged": "无法验证密钥文件。请恢复原有文件和系统凭据后重试。旧文件不会被覆盖。",
  "team.secretStorageDenied": "系统保护不可用，输入已保留。请解锁后重试，或选择仅本次使用。",
  "team.secretStorageLegacy": "未加密 · 旧版",
  "team.secretLegacyNotice": "仍有 {count} 个旧版密钥值以明文保存在本机，包含用于历史脱敏的旧值。迁移会先验证加密副本，再移除明文，保留原有授权。",
  "team.secretMigrate": "迁移至系统保护",
  "team.secretMigrateConfirm": "确认迁移所有旧值",
  "team.secretMigrated": "旧密钥已迁移并核验，成员授权未变。",
  "team.secretMigrationPending": "加密副本已保存，仍有旧文件待清理。恢复系统保护后会自动重试。",
  "team.secretStorageMode": "保存方式",
  "team.secretStorageProtected": "系统保护",
  "team.secretStorageTemporary": "仅本次使用",
  "team.secretSessionHint": "密钥值仅保存在内存中，服务退出后失效。",
  "team.secretStorageExpired": "本次密钥已失效",
  "team.secretStorageKeychain": "macOS 钥匙串",
  "team.secretStorageService": "Linux 密钥服务",
  "team.secretStorageNotReady": "请选择可用的保存方式。",
  "team.secretExists": "已有同名密钥，请编辑原密钥以更换值或授权。",
  "team.secrets": "团队密钥",
  "team.secretCleanupPending": "已忘记退役遮罩。部分本地凭据文件尚待清理，桌面应用运行期间会自动重试。",
  "team.secretStorageHint": "密钥在本机加密保存。只有你授权的成员能在命令中使用，随时可撤回。",
  "team.secretFailed": "密钥变更未能应用。请重新载入当前授权并审阅后重试。",
  "team.secretAdd": "添加密钥",
  "team.secretRespond": "审阅密钥请求",
  "team.secretRequests": "私聊密钥请求",
  "team.secretNobody": "未授权任何成员",
  "team.secretForget": "忘记退役值的遮罩",
  "team.secretForgetConfirm": "清除旧值遮罩，包括历史记录中的内容？",
  "team.secretName": "变量名称",
  "team.secretPurpose": "用途",
  "team.secretValue": "密钥值",
  "team.secretValueHint": "留空可保留原值，只修改用途或授权。",
  "team.secretMembers": "授权成员",
  "team.secretMembersHint": "不选择成员表示不授权任何人，新增成员不会继承此授权。",
  "team.secretDecline": "拒绝请求",
 } satisfies Record<TeamSettingsKey, string>;

const dictionaries: Record<Locale, Record<TeamSettingsKey, string>> = {
  en: teamSettingsEn,
  zh: teamSettingsZh,
};

export function useTeamT() {
  const { locale, t } = useI18n();
  return useCallback((key: TeamSettingsKey | DictKey, vars?: Record<string, string | number>) => {
    const text = dictionaries[locale][key as TeamSettingsKey];
    if (text === undefined) return t(key as DictKey, vars);
    if (!vars) return text;
    return text.replace(/\{(\w+)\}/g, (whole, name) => vars[name] === undefined ? whole : String(vars[name]));
  }, [locale, t]);
}
