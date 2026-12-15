import { useLayoutEffect, useRef, type KeyboardEvent } from "react";
import { ChevronLeft, ChevronRight, MessageSquare, Search } from "lucide-react";
import { isImeKeyEvent } from "../lib/composerKeyboard";
import { useT } from "../lib/i18n";
import { sessionTurnsLabel } from "../lib/sessionTurnsPresentation";
import type { SessionMeta } from "../lib/types";
import { REFERENCE_PAGE_SIZE, type useSessionReferences } from "../lib/useSessionReferences";
import { Tooltip } from "./Tooltip";

// --- past:chats hover preview helpers (PR-C2) ---
// Pure formatting helpers used by the past:chats list tooltip. They never read
// from disk, never call PreviewSession — they only shape the data that already
// lives in the SessionMeta snapshot we fetched on entry.
const PAST_CHAT_PREVIEW_MAX = 200;

function truncatePreview(value?: string, max = PAST_CHAT_PREVIEW_MAX): string {
  const text = (value || "").trim();
  if (text.length <= max) return text;
  return `${text.slice(0, max)}...`;
}

function fmtSessionTime(value?: number): string {
  if (!value) return "";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return "";
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const mi = String(d.getMinutes()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd} ${hh}:${mi}`;
}

function pastChatTitle(session: SessionMeta): string {
  return session.title || session.topicTitle || session.preview || "Untitled";
}

function highlighted(text: string, needle: string, snippet = false) {
  const start = needle ? text.toLowerCase().indexOf(needle) : -1;
  if (start < 0) return snippet ? null : text;
  const end = start + needle.length;
  const before = snippet ? Math.max(0, start - 12) : 0;
  const after = snippet ? Math.min(text.length, end + 64) : text.length;
  return <>{before > 0 && "…"}{text.slice(before, start)}<mark>{text.slice(start, end)}</mark>
    {text.slice(end, after)}{after < text.length && "…"}</>;
}

export function SessionReferencePicker({ search, direct, query, listId, active, onHighlight, onPick, onQuery,
  onNavigate, onClose, onRetry }: {
  search: ReturnType<typeof useSessionReferences>;
  direct: boolean; query: string; listId: string; active: number;
  onHighlight: (index: number) => void;
  onPick: (session: SessionMeta) => void;
  onQuery: (query: string) => void;
  onNavigate: (event: KeyboardEvent) => boolean;
  onClose: () => void;
  onRetry: () => void;
}) {
  const t = useT();
  const composing = useRef(false);
  const lastComposition = useRef(0);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const { matches, loading, empty, failed, incomplete } = search;
  const needle = query.trim().toLowerCase();
  const offset = Math.floor(active / REFERENCE_PAGE_SIZE) * REFERENCE_PAGE_SIZE;
  const end = Math.min(matches.length, offset + REFERENCE_PAGE_SIZE);
  const selected = matches[active] ? `${listId}-${active}` : undefined;
  const message = loading ? t("composer.pastChatsLoading") : failed ? t("composer.pastChatsFailed")
    : empty ? t("composer.pastChatsEmpty") : !matches.length ? t("composer.pastChatsNoMatches") : "";
  useLayoutEffect(() => {
    const option = list.current?.querySelector<HTMLElement>('[aria-selected="true"]');
    if (option) option.scrollIntoView?.({ block: "nearest" });
  }, [active, matches]);

  const focusInput = () => (direct ? document.getElementById("composer-input") : input.current)?.focus({ preventScroll: true });
  const changePage = (index: number) => {
    onHighlight(index);
    focusInput();
  };
  return <div className="slashmenu session-reference-picker">
    <div className="session-reference-picker__header">
      <Search size={14} aria-hidden="true" />
      {direct ? <span>{t("composer.pastChatsScope")}</span> : <input ref={input}
        className="slashmenu__search" type="text" placeholder={t("composer.pastChatsSearch")} value={query}
        autoFocus aria-label={t("composer.pastChatsSearch")} aria-autocomplete="list"
        aria-controls={listId} aria-activedescendant={selected}
        onChange={event => onQuery(event.target.value)}
        onCompositionStart={() => { composing.current = true; }}
        onCompositionEnd={() => { composing.current = false; lastComposition.current = Date.now(); }}
        onBlur={() => { composing.current = false; }}
        onKeyDown={event => {
          if (!isImeKeyEvent(event.nativeEvent, composing.current, lastComposition.current)) onNavigate(event);
        }} />}
      <span role="status" className="session-reference-picker__count">
        {matches.length > REFERENCE_PAGE_SIZE ? `${offset + 1}–${end} / ${matches.length}`
          : matches.length > 0 && t("composer.pastChatsCount", { n: matches.length })}
      </span>
    </div>
    {message && <div className="session-reference-picker__notice" role={failed ? "alert" : "status"}>{message}</div>}
    {(failed || incomplete) && <div className="session-reference-picker__notice">
      {!failed && <span role="status">{t("composer.pastChatsPartial")}</span>}
      <button type="button" onClick={() => { onRetry(); focusInput(); }}>{t("common.retry")}</button>
    </div>}
    <div ref={list} role="listbox" id={listId} aria-label={t("composer.pastChatsScope")} aria-busy={loading}>
      {matches.slice(offset, end).map((session, index) => {
        const i = index + offset;
        // Hover preview stays on SessionMeta and never reads the transcript.
        const title = pastChatTitle(session);
        const snippet = needle && !title.toLowerCase().includes(needle)
          ? highlighted(session.preview || "", needle, true) ?? highlighted(session.topicTitle || "", needle, true)
          : null;
        const turnsLabel = sessionTurnsLabel(session, t);
        const ts = session.lastActivityAt || session.createdAt;
        const preview = truncatePreview(session.preview);
        const pathText = session.workspaceRoot || session.path;
        const tooltipLabel =
          turnsLabel || ts || preview || pathText ? (
            <div className="past-chat-hover">
              <div className="past-chat-hover__title">{title}</div>
              {preview && <div className="past-chat-hover__preview">{preview}</div>}
              {(turnsLabel || ts) && (
                <div className="past-chat-hover__meta">
                  {turnsLabel && <span>{turnsLabel}</span>}
                  {ts && <span>· {fmtSessionTime(ts)}</span>}
                </div>
              )}
              {pathText && <div className="past-chat-hover__path">{pathText}</div>}
            </div>
          ) : null;
        return <Tooltip key={session.path} block label={tooltipLabel}>
          <button type="button" id={`${listId}-${i}`} role="option" aria-selected={i === active} tabIndex={-1}
            aria-posinset={i + 1} aria-setsize={matches.length}
            className={`slashmenu__item ${i === active ? "slashmenu__item--active" : ""}`}
            onMouseDown={event => event.preventDefault()} onClick={() => onPick(session)} onMouseMove={() => onHighlight(i)}>
            <MessageSquare size={13} className="filemenu__icon" />
            <span className="slashmenu__name slashmenu__name--file">
              {highlighted(title, needle)}{turnsLabel ? ` (${turnsLabel})` : ""}
              {snippet && <small>{snippet}</small>}
            </span>
          </button>
        </Tooltip>;
      })}
    </div>
    <div className="session-reference-picker__footer">
      <button type="button" onClick={onClose}>
        {direct ? t("composer.contentCloseSessions") : t("composer.backToFiles")}
      </button>
      {matches.length > REFERENCE_PAGE_SIZE && <>
        <button type="button" aria-label={t("composer.pastChatsPrevious")} disabled={offset === 0}
          onClick={() => changePage(offset - REFERENCE_PAGE_SIZE)}><ChevronLeft size={15} /></button>
        <button type="button" aria-label={t("composer.pastChatsNext")} disabled={end === matches.length}
          onClick={() => changePage(end)}><ChevronRight size={15} /></button>
      </>}
    </div>
  </div>;
}
