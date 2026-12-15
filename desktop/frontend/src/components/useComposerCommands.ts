import { useComposerCommandCatalog } from "../lib/useComposerCommandCatalog";
import { useEffect, useMemo, useCallback, useState, useRef } from "react";
import {
  commandUsesStructuredInvocation, commandAvailableAtSlashPosition, replaceInvocationTextRange,
  type ComposerInvocation,
} from "../lib/invocationDisplay";
import { slashQueryAt } from "./RichComposerInput";
import { sortSlashCommandsForMenu } from "./SlashMenu";
import type { CommandInfo, SlashArgsResult, SlashArgItem } from "../lib/types";
import { app } from "../lib/bridge";
import { asArray } from "../lib/array";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerEditHistoryState } from "./useComposerEditHistory";

export function useComposerCommands({ session, surfaces, draft, edits }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  edits: ComposerEditHistoryState;
}) {
  const { commandCatalog, ready, cwd, running, workspaceScopeKey, onInvocationMetadataChange } = session;
  const { setActive } = surfaces;
  const {
    text, plainSelection, invocations, richSlashQuery, invocationsRef, richInputRef, activeDraftKeyRef,
    textRef, setText, setComposerSelection, setRichSlashQuery, nextInvocationId, setInvocations,
    requestActiveDraftFrame,
  } = draft;
  const { composerEditSnapshot, recordComposerEdit, setTextCaretEnd } = edits;

  // --- slash commands ---
  const commands = useComposerCommandCatalog(commandCatalog, ready ?? false, cwd, running, workspaceScopeKey ?? "");
  useEffect(() => {
    onInvocationMetadataChange?.(Object.fromEntries(
      commands
        .filter(commandUsesStructuredInvocation)
        .map((command) => [command.name, {
          kind: command.kind === "subagent" ? "subagent" : "skill",
          color: command.color,
        }]),
    ));
  }, [commands, onInvocationMetadataChange]);

  const slashText = useMemo(() => text.replace(/[\r\n]+$/u, ""), [text]);
  const plainSlashQuery = useMemo(() => slashQueryAt(slashText, {
    start: Math.min(plainSelection.start, slashText.length),
    end: Math.min(plainSelection.end, slashText.length),
  }), [plainSelection, slashText]);
  const activeSlashQuery = invocations.length > 0 ? richSlashQuery : plainSlashQuery;
  const slashQuery = activeSlashQuery?.query ?? null;
  const slashMatches = useMemo(
    () => slashQuery === null
      ? []
      : sortSlashCommandsForMenu(commands.filter((c) => c.name.toLowerCase().includes(slashQuery))),
    [slashQuery, commands],
  );
  const slashCommandAtStart = Boolean(
    activeSlashQuery
    && invocations.length === 0
    && slashText.slice(0, activeSlashQuery.from).trim() === "",
  );
  const slashCommandDisabled = useCallback(
    (command: CommandInfo) => !commandAvailableAtSlashPosition(command, slashCommandAtStart),
    [slashCommandAtStart],
  );
  const slashSelectableIndices = useMemo(
    () => slashMatches.flatMap((command, index) => slashCommandDisabled(command) ? [] : [index]),
    [slashCommandDisabled, slashMatches],
  );
  const slashQueryKey = activeSlashQuery
    ? `${activeSlashQuery.from}:${activeSlashQuery.to}:${activeSlashQuery.query}`
    : "";

  // --- slash argument completion ("/cmd <args>") --- mirrors the CLI: once past
  // the command word, the backend suggests sub-commands (/skill → list/show/…,
  // /mcp → add/remove, /model → refs). Fetched from app.SlashArgs. Debounced
  // by 120ms so rapid typing doesn't flood the backend with IPC calls — the
  // menu only updates after the user pauses.
  const [argRes, setArgRes] = useState<SlashArgsResult | null>(null);
  const debounceRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => {
    if (invocations.length > 0 || !slashText.startsWith("/") || !/\s/.test(slashText)) {
      setArgRes(null);
      return;
    }
    let live = true;
    clearTimeout(debounceRef.current);
    debounceRef.current = setTimeout(() => {
      app
        .SlashArgs(slashText)
        .then((r) => {
          if (!live) return;
          // Drop suggestions that wouldn't change the input — the token is already
          // fully typed (e.g. "/skill list" offering "list"). Otherwise the menu
          // lingers on a complete command and Enter keeps "accepting" a no-op
          // instead of sending. (Defense-in-depth: the backend filters these too.)
          // r.items can arrive as null (an empty Go slice serializes to JSON null),
          // so guard before filtering — otherwise the throw is swallowed and the
          // stale menu from the previous keystroke lingers (the /skill list bug).
          const items = asArray(r?.items);
          const from = r?.from ?? 0;
          const useful = items.filter((it) => slashText.slice(0, from) + it.insert !== slashText);
          setArgRes(useful.length > 0 ? { items: useful, from } : null);
          setActive(0);
        })
        .catch(() => {});
    }, 120);
    return () => {
      live = false;
      clearTimeout(debounceRef.current);
    };
  }, [invocations.length, slashText]);

  const pickCommand = (c: CommandInfo) => {
    const query = activeSlashQuery;
    if (!query || slashCommandDisabled(c)) return;
    if (!commandUsesStructuredInvocation(c)) {
      if (invocationsRef.current.length > 0 && richSlashQuery) {
        richInputRef.current?.replaceRange(`/${c.name} `, richSlashQuery.from, richSlashQuery.to);
      } else {
        const targetDraftKey = activeDraftKeyRef.current;
        const beforeEdit = composerEditSnapshot(targetDraftKey, { start: query.from, end: query.to });
        const next = replaceInvocationTextRange(
          textRef.current,
          invocationsRef.current,
          query.from,
          query.to,
          `/${c.name} `,
        );
        const caret = query.from + c.name.length + 2;
        textRef.current = next.text;
        setText(next.text);
        setComposerSelection(caret);
        recordComposerEdit(
          targetDraftKey,
          beforeEdit,
          composerEditSnapshot(targetDraftKey, { start: caret, end: caret }),
        );
      }
      return;
    }
    if (invocationsRef.current.length > 0 && richSlashQuery) {
      richInputRef.current?.insertInvocation(c, richSlashQuery);
      setRichSlashQuery(null);
      return;
    }
    const targetDraftKey = activeDraftKeyRef.current;
    const beforeEdit = composerEditSnapshot(targetDraftKey, { start: query.from, end: query.to });
    const invocation: ComposerInvocation = {
      id: `composer-invocation-${nextInvocationId.current++}`,
      offset: query.from,
      command: c,
    };
    const next = replaceInvocationTextRange(
      textRef.current,
      invocationsRef.current,
      query.from,
      query.to,
      "",
    );
    textRef.current = next.text;
    invocationsRef.current = [invocation];
    setText(next.text);
    setInvocations([invocation]);
    setRichSlashQuery(null);
    recordComposerEdit(
      targetDraftKey,
      beforeEdit,
      composerEditSnapshot(targetDraftKey, {
        start: query.from,
        end: query.from,
        afterInvocationId: invocation.id,
      }),
    );
    requestActiveDraftFrame(() => richInputRef.current?.setSelectionRange(
      query.from,
      query.from,
      invocation.id,
    ));
  };

  // pickArg replaces just the current token with the suggestion. A "descend" item
  // (e.g. "/skill show ") ends with a space, so the effect re-fetches the next
  // level; a terminal item leaves the menu (next fetch returns nothing).
  const pickArg = (it: SlashArgItem) => {
    if (!argRes) return;
    setTextCaretEnd(slashText.slice(0, argRes.from) + it.insert);
  };

  return {
    slashMatches, argRes, slashQueryKey, commands, slashSelectableIndices, slashCommandDisabled,
    pickCommand, pickArg,
  };
}

export type ComposerCommandsState = ReturnType<typeof useComposerCommands>;
