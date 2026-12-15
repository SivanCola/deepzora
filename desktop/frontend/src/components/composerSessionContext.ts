import type { HistoryMessage, SessionReference } from "../lib/types";
import type { Translator } from "../lib/i18n";
import { app } from "../lib/bridge";
import { asArray } from "../lib/array";

// Resolve attached sessions only when sending. Display labels stay compact
// and the model receives a bounded slice of each conversation.
const SESSION_REF_MAX_MESSAGES = 30;

const SESSION_REF_MAX_CHARS = 20_000;

// limitSessionMessages keeps the most recent useful messages within a char budget.
// Walks from the end so the truncation is always "drop the oldest", which matches
// the intuition that the latest turns are the relevant ones for follow-up.
function limitSessionMessages(
  messages: HistoryMessage[],
  maxMessages = SESSION_REF_MAX_MESSAGES,
  maxChars = SESSION_REF_MAX_CHARS,
): { messages: HistoryMessage[]; truncated: boolean } {
  const useful = messages
    .filter(
      (m) =>
        (m.role === "user" || m.role === "assistant") &&
        typeof m.content === "string" &&
        m.content.trim().length > 0,
    )
    .slice(-maxMessages);
  const result: HistoryMessage[] = [];
  let total = 0;
  let truncated = useful.length >= maxMessages;
  for (let i = useful.length - 1; i >= 0; i--) {
    const msg = useful[i];
    const content = msg.content.trim();
    if (total + content.length > maxChars) {
      truncated = true;
      break;
    }
    result.unshift({ ...msg, content });
    total += content.length;
  }
  if (result.length < useful.length) truncated = true;
  return { messages: result, truncated };
}

// formatSessionContext renders one referenced session as a labelled transcript.
// Falls back to a "no usable messages" note when filtering empties the list so
// the model still sees that something was referenced.
function formatSessionContext(
  ref: SessionReference,
  messages: HistoryMessage[],
  truncated: boolean,
  t: Translator,
): string {
  const body = messages
    .map((m) => `${m.role === "user" ? t("composer.sessionContextUser") : t("composer.sessionContextAssistant")}: ${m.content.trim()}`)
    .join("\n\n");
  return [
    `[${t("composer.sessionContextSession", { title: ref.title })}]`,
    truncated ? t("composer.sessionContextTruncated") : "",
    body || t("composer.sessionContextEmpty"),
  ]
    .filter(Boolean)
    .join("\n");
}

// buildSessionContext reads each referenced session, formats the most recent
// slice, and joins them with a separator. A single failed read must not block
// the others; a localized read-failure note marks the bad one and the
// remaining refs still flow through.
export async function buildSessionContext(refs: SessionReference[], t: Translator): Promise<string> {
  if (refs.length === 0) return "";
  let context = `${t("composer.sessionContextHeader")}\n\n`;
  for (const ref of refs) {
    try {
      const raw = await app.PreviewSession(ref.path);
      const limited = limitSessionMessages(asArray(raw));
      context += `${formatSessionContext(ref, limited.messages, limited.truncated, t)}\n\n---\n\n`;
    } catch {
      console.warn("[composer] failed to preview a referenced session");
      context += `[${t("composer.sessionContextSession", { title: ref.title })}]\n${t("composer.sessionContextReadFailed")}\n\n---\n\n`;
    }
  }
  context += `${t("composer.sessionContextFooter")}\n`;
  return context;
}
