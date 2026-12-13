import { useEffect, useRef, useState } from "react";
import { app } from "../lib/bridge";
import { useI18n } from "../lib/i18n";
import type { ProviderView } from "../lib/types";
import { SettingsFeedback } from "./SettingsExperience";

// These strings ship with the lazy settings page, including the verification
// statuses which are only shown after a deliberate request.
const en = {
  advanced: "Advanced settings", independent: "Each connection uses its own key.",
  enterKey: "Enter a new key", optional: "Optional API Key", later: "Save and configure later",
  only: "Save only", saveVerify: "Save and verify", verify: "Verify connection",
  retry: "Retry verification", edit: "Edit connection", verified: "Connection verified",
  verifying: "Verifying connection…", unverified: "Saved · Not verified",
  failed: "Verification failed. Check the service address and model, then retry.",
  auth: "Verification failed. Check this connection’s key and model access.",
  savedUnknown: "Saved. Open the connection to check its current settings before verifying.",
  request: "Verification sends a short test request to the selected model.",
  defaultHint: "Starting a conversation sets this model as the default.",
  startFailed: "Could not start the conversation. The connection is saved. Try again.",
  invalidURL: "Enter a valid HTTP or HTTPS service address.",
};
const zh: Record<keyof typeof en, string> = {
  advanced: "高级设置", independent: "新连接单独保存密钥，不会沿用已有密钥。",
  enterKey: "输入此连接的密钥", optional: "API Key（可选）", later: "仅保存，稍后配置",
  only: "仅保存", saveVerify: "保存并验证", verify: "验证连接", retry: "重试验证", edit: "修改连接",
  verified: "连接验证成功", verifying: "正在验证连接…", unverified: "已保存，尚未验证",
  failed: "验证失败，请检查服务地址和模型后重试。", auth: "验证失败，请检查此连接的密钥和模型访问权限。",
  savedUnknown: "已保存，请打开连接核对当前配置后再验证。",
  request: "验证会向所选模型发送一条简短的测试请求。", defaultHint: "开始会话时将此模型设为默认。",
  startFailed: "连接已保存，未能开始对话，请重试。",
  invalidURL: "请输入有效的 HTTP 或 HTTPS 服务地址。",
};

export function useProviderSetupText() {
  return useI18n().locale === "zh" ? zh : en;
}

export type ProbeStatus = "idle" | "verifying" | "verified" | "failed" | "auth";

export function useProviderProbe() {
  const [status, setStatus] = useState<ProbeStatus>("idle");
  const current = useRef(0);
  const inFlight = useRef(false);
  useEffect(() => () => { current.current++; }, []);

  const verify = async (provider: ProviderView, model: string) => {
    if (inFlight.current) return false;
    const request = ++current.current;
    inFlight.current = true;
    setStatus("verifying");
    try {
      // The host resolves the saved connection's own credential. Do not pass
      // a UI draft or fall back to a template when a credential is missing.
      await app.TestProviderModel(provider, model, "");
      if (current.current !== request) return false;
      setStatus("verified");
      return true;
    } catch (error) {
      if (current.current === request) {
        // A provider response may quote credentials, so never echo its body.
        setStatus(/401|403|api.?key|unauthorized|forbidden/i.test(String(error)) ? "auth" : "failed");
      }
      return false;
    } finally {
      inFlight.current = false;
    }
  };
  return { status, verify };
}

export function ProbeFeedback({ status, model }: { status: ProbeStatus; model: string }) {
  const copy = useProviderSetupText();
  if (status === "idle") return <span role="status">{copy.unverified}</span>;
  const kind = status === "verified" ? "success" : status === "verifying" ? "loading" : "error";
  return <SettingsFeedback kind={kind}><span>{copy[status]} · {model}</span></SettingsFeedback>;
}

export function SavedProviderVerification({ provider, model, busy, onStart, onLater }: {
  provider: ProviderView;
  model: string;
  busy: boolean;
  onStart?: () => Promise<void>;
  onLater?: () => void;
}) {
  const { t } = useI18n();
  const copy = useProviderSetupText();
  const probe = useProviderProbe();
  const checking = probe.status === "verifying";
  const ready = probe.status === "verified" && !!onStart;
  const failed = probe.status === "failed" || probe.status === "auth";
  return <div data-provider-onboarding={onStart ? "" : undefined}
    className={onStart ? "provider-editor-footer provider-onboarding-footer" : "provider-saved-verification"}>
    <div className="provider-verification__message">
      <ProbeFeedback status={probe.status} model={model}/>
      {probe.status === "idle" && <span className="mem-hint">{copy.request}</span>}
      {ready && <span className="mem-hint">{copy.defaultHint}</span>}
    </div>
    <div className={onStart ? "provider-onboarding-footer__actions" : "provider-verification__actions"}>
      {onLater && <button type="button" className="provider-onboarding-footer__later" disabled={busy || checking} onClick={onLater}>{t("onboarding.later")}</button>}
      <button type="button" className={onStart ? "btn btn--primary" : "btn btn--small"} disabled={busy || checking}
        onClick={() => ready ? void onStart() : void probe.verify(provider, model)}>
        {ready ? t("onboarding.startUsing") : checking ? copy.verifying : failed ? copy.retry : copy.verify}
      </button>
    </div>
  </div>;
}
