import { lazy, Suspense } from "react";
import { ComposerModelApplicationRecovery } from "./ModelApplicationRecovery";
import { SessionInputRecovery } from "./SessionInputRecovery";
import { SlashMenu } from "./SlashMenu";
import { ArgMenu } from "./ArgMenu";
import { SessionReferencePicker } from "./SessionReferencePicker";
import { VirtualMenu } from "./VirtualMenu";
import {
  MessageSquare, Folder, FileText, Plus, X, Brain, Square, Search, CornerDownRight, ArrowUp,
} from "lucide-react";
import { PAST_CHATS_MENU_ITEM, useComposerReferences } from "./useComposerReferences";
import { dirEntryMenuLabel } from "./FileReferenceMenu";
import { ComposerPinnedFilesShelf } from "./ComposerPinnedFilesShelf";
import { TeamPrivateHeader } from "./TeamPrivateIdentity";
import { COMPOSER_MIN_HEIGHT, composerMaxHeight, useComposerLayout } from "./useComposerLayout";
import { RichComposerInput, type RichComposerChangeOrigin } from "./RichComposerInput";
import { ContextMenu } from "./ContextMenu";
import { AgentPresetChoice } from "./AgentPresetChoice";
import { Tooltip } from "./Tooltip";
import { PermissionPresetChoice } from "./PermissionPresetChoice";
import { ContextWindowRing } from "./ContextWindowRing";
import { useAppNavigationStore } from "../store/appNavigation";
import { ComposerChoice } from "./ComposerChoice";
import type { ComposerProps } from "./composerTypes";
import { useComposerSession } from "./useComposerSession";
import { useComposerSurfaces } from "./useComposerSurfaces";
import { useComposerDraft } from "./useComposerDraft";
import { useComposerEditHistory } from "./useComposerEditHistory";
import { useComposerInbox } from "./useComposerInbox";
import { useComposerCommands } from "./useComposerCommands";
import { useComposerAttachments } from "./useComposerAttachments";
import { useComposerText } from "./useComposerText";
import { useComposerSubmission } from "./useComposerSubmission";
import { useComposerClipboard } from "./useComposerClipboard";
import { createComposerKeyboardHandler } from "./composerKeyboardHandler";
import { useComposerStatus } from "./useComposerStatus";
import { createComposerControls } from "./composerControls";
import { ComposerIntentMenu } from "./ComposerIntentMenu";
import { ComposerContextItems } from "./ComposerContextItems";

export type { ComposerDraft } from "./composerTypes";
export { composerPickFileEntry } from "./useComposerReferences";

const TeamPermissionChoice = lazy(() => import("./TeamPermissionChoice"));

const ModelSwitcher = lazy(() => import("./ModelSwitcher").then((module) => ({ default: module.ModelSwitcher })));

const ComposerWorkspaceContextBar = lazy(() => import("./ComposerWorkspaceContextBar"));

const RecoveryWaitBanner = lazy(() => import("./RecoveryWaitBanner").then((module) => ({ default: module.RecoveryWaitBanner })));

const AuthenticationRecoveryActions = lazy(() => import("./AuthenticationRecoveryActions").then((module) => ({ default: module.AuthenticationRecoveryActions })));

export type { PersistentComposerDraft } from "../lib/composerDraftTypes";

const ComposerInboxQueue = lazy(() => import("./ComposerInboxQueue").then(module => ({ default: module.ComposerInboxQueue })));

export function Composer(props: ComposerProps) {
  const session = useComposerSession(props);
  const surfaces = useComposerSurfaces({ session });
  const draft = useComposerDraft({ session, surfaces });
  const edits = useComposerEditHistory({ surfaces, draft });
  const inbox = useComposerInbox({ session, draft, edits });
  const slashMenu = useComposerCommands({ session, surfaces, draft, edits });
  const fileHandlers = useComposerAttachments({ session, surfaces, draft });
  const textEdits = useComposerText({ session, draft, edits, fileHandlers });
  const sendActions = useComposerSubmission({
    session, surfaces, draft, edits, inbox, slashMenu,
  });
  const clipboard = useComposerClipboard({ session, surfaces, draft, edits, fileHandlers, textEdits });
  const picker = useComposerReferences({ session, surfaces, draft, edits, slashMenu, fileHandlers, textEdits });
  const onKeyDown = createComposerKeyboardHandler({
    session, surfaces, draft, edits, inbox, slashMenu, fileHandlers, textEdits, sendActions, clipboard,
    picker,
  });
  const turnStatus = useComposerStatus({ session, surfaces, draft });
  const layout = useComposerLayout({ session, surfaces, draft, turnStatus });
  const controls = createComposerControls({ session, surfaces, draft, inbox });

  const {
    decisionPending, heroMode, tabId, savedInput, draftKey, running, t, inboxSessionPath, disabled,
    readOnly, turnId, finishing, runtimeState, pinnedFiles, retry, now, pendingFollowup, workspaceContext,
    teamMember, maintenanceActive, sessionKey, agentPreset, agentPresetLocked, transientDismissSignal,
    setAgentPresetPending, goalModeOn, activeGoal, permissionPreset, workspaceScopeKey,
    fullAccessConfirmationKey, collaborationMode, suspendedByDecision, context, turnCost, turnRateBand,
    currency, cacheHitTokens, cacheMissTokens, balance, modelLabel, ready, onSwitchModel, locale,
    authentication,
  } = session;
  const {
    composerWrapRef, fileInputRef, active, setActive, showPastChats, directPastChats, referenceListId,
    setPastChatQuery, composerCardRef, dragOver, composerPrompt, setComposerPrompt, inputMenuPoint,
    setInputMenuPoint, contentMenuOpen, contentMenuAnchorRef, setContentMenuOpen, openContentMenu,
    intentMenuOpen, intentMenuClosing, intentMenuAnchorRef, creationChrome,
  } = surfaces;
  const {
    remoteApplication, setRemoteApplication, trackPersistentTask, activeDraftKeyRef,
    requestActiveDraftFrame, taRef, pendingGuidance, textRef, cancelSettlingDraftsRef, invocations,
    focusComposerFromContentBlank, richInputRef, text, resetPromptHistoryNavigation, invocationsRef,
    setText, setInvocations, setComposerSelection, lastSelectionRef, setRichSelection, setRichSlashQuery,
    composingRef, lastCompositionEndAt, pendingNativeInputTypeRef, trackImeInputChange, setPlainSelection,
    rememberCaret, measureTaRef,
    followupDraftFingerprint,
  } = draft;
  const { setTextCaretEnd, composerEditSnapshot, recordComposerEdit, syncComposerNativeHistory } = edits;
  const {
    queueEditing, queueScope, inboxSnapshot, acceptInboxSnapshot, refreshInboxQueue, onQueueEditingChange,
    handleCancel,
  } = inbox;
  const { slashMatches, pickCommand, slashCommandDisabled, argRes, pickArg } = slashMenu;
  const { onFileDropCapture, attachFiles, onDrop, onDragOver, onDragLeave } = fileHandlers;
  const { shellModeActive } = textEdits;
  const { submit, performSubmit } = sendActions;
  const { openInputMenu, onPaste, inputMenuItems } = clipboard;
  const {
    menuMode, references, referenceQuery, pickSession, handleReferenceNavigation, closeReferences,
    retryReferences, atMenuItems, atMenuItemKey, openPastChats, pickEntry, suggestions,
  } = picker;
  const {
    waitingPrompt, readStatusText, showRunStrip, runStateText, runStrip, compactSubmitting,
    approvalBarDisabled, runMetrics,
  } = turnStatus;
  const {
    composerHeight, composerResizing, composerAutoExpanded, composerAutoOverflow, composerCardStyle,
    composerResizeValue, onComposerResizeStart, onComposerResizeKeyDown, resetComposerHeight,
    textareaStyle,
  } = layout;
  const {
    composerPlaceholder, composerMetaClass, chooseApprovalMode, taskModeTooltipLabel, stopGoalMode,
    chooseTaskMode, taskModeTriggerLabel, TaskModeIcon, taskModeLabel, hasEffort, effortLabel,
    currentEffort, chooseEffortLevel, effortLevels, submitUnavailableHint, submitTooltip, submitBlocked,
  } = controls;

  return (
    <div
      ref={composerWrapRef}
      data-queue-editing={queueEditing ? "true" : undefined}
      className={[
        "composer-wrap",
        decisionPending ? "composer-wrap--decision-pending" : "",
        heroMode ? "composer-wrap--hero" : "",
      ].filter(Boolean).join(" ")}
      data-native-drop-target=""
      onDropCapture={onFileDropCapture}
    >
      <ComposerModelApplicationRecovery tabId={tabId} local={savedInput} remote={remoteApplication} setRemote={setRemoteApplication} draftKey={draftKey} text={followupDraftFingerprint(draftKey)} running={running} onUseApplied={choice=>trackPersistentTask(activeDraftKeyRef.current,performSubmit(false,choice))}/>
      <SessionInputRecovery input={savedInput} />
      <input
        ref={fileInputRef}
        className="composer-content-file-input"
        type="file"
        multiple
        tabIndex={-1}
        aria-hidden="true"
        onChange={(event) => {
          const files = Array.from(event.currentTarget.files ?? []);
          event.currentTarget.value = "";
          if (files.length > 0) attachFiles(files);
          requestActiveDraftFrame(() => taRef.current?.focus());
        }}
      />
      <ComposerIntentMenu session={session} surfaces={surfaces} draft={draft} picker={picker} controls={controls} />
      {menuMode === "slash" && (
        <SlashMenu
          items={slashMatches}
          activeIndex={active}
          onPick={pickCommand}
          onHover={setActive}
          isDisabled={slashCommandDisabled}
          disabledReason={t("slash.startOnly")}
        />
      )}
      {menuMode === "slasharg" && argRes && (
        <ArgMenu items={argRes.items} activeIndex={active} onPick={pickArg} onHover={setActive} />
      )}
      {(menuMode === "at" || menuMode === "pastChats") && (
        showPastChats ? (
          <SessionReferencePicker search={references} direct={directPastChats} query={referenceQuery}
            listId={referenceListId} active={active} onHighlight={setActive} onPick={pickSession}
            onQuery={value => { setPastChatQuery(value); setActive(0); }}
            onNavigate={handleReferenceNavigation} onClose={closeReferences} onRetry={retryReferences}/>
        ) : menuMode === "at" ? (
          <VirtualMenu
            items={atMenuItems}
            activeIndex={active}
            itemKey={atMenuItemKey}
            renderItem={(it, i) =>
              it.kind === "pastChats" ? (
                <button
                  type="button" role="option" aria-selected={i === active}
                  className={`slashmenu__item${i === active ? " slashmenu__item--active" : ""}`}
                  onMouseDown={event => event.preventDefault()}
                  onClick={() => openPastChats()}
                  onMouseMove={() => setActive(i)}
                >
                  <MessageSquare size={13} className="filemenu__icon" />
                  <span className="slashmenu__name">{PAST_CHATS_MENU_ITEM}</span>
                </button>
              ) : (
                <button
                  role="option"
                  aria-selected={i === active}
                  className={`slashmenu__item ${i === active ? "slashmenu__item--active" : ""}`}
                  onMouseDown={(ev) => {
                    ev.preventDefault();
                    pickEntry(it.entry);
                  }}
                  onMouseMove={() => setActive(i)}
                >
                  {it.entry.isDir ? (
                    <Folder size={13} className="filemenu__icon filemenu__icon--dir" />
                  ) : (
                    <FileText size={13} className="filemenu__icon" />
                  )}
                  <span className="slashmenu__name slashmenu__name--file">
                    {dirEntryMenuLabel(it.entry)}
                    {it.entry.isDir ? "/" : ""}
                  </span>
                </button>
              )
            }
          />
        ) : null
      )}
      <Suspense fallback={null}>
        <ComposerInboxQueue key={queueScope} scope={queueScope} tabId={tabId || ""} sessionPath={inboxSessionPath || ""}
          items={pendingGuidance} snapshot={inboxSnapshot} disabled={Boolean(disabled || readOnly)} running={running}
          onSnapshot={acceptInboxSnapshot} onRefresh={refreshInboxQueue}
          onEditingChange={onQueueEditingChange} turnId={turnId}
          onRestoreDraft={value => setTextCaretEnd([textRef.current, value].filter(Boolean).join("\n\n"))}
          onStop={!finishing && !runtimeState.unknown ? () => void handleCancel() : undefined}
          stopDisabled={runtimeState.cancellable === false || cancelSettlingDraftsRef.current.has(draftKey)} />
      </Suspense>
      <ComposerPinnedFilesShelf tabId={tabId || ""} pinnedFiles={pinnedFiles} />
      <ComposerContextItems session={session} surfaces={surfaces} draft={draft} fileHandlers={fileHandlers} textEdits={textEdits} picker={picker} />
      {retry?.recovery?.waiting && <Suspense fallback={null}><RecoveryWaitBanner retry={retry} now={now} onStop={() => void handleCancel()} stopDisabled={cancelSettlingDraftsRef.current.has(draftKey)} /></Suspense>}
      {pendingFollowup && <div className="composer-pending-receipt" role="status">
        <span className="composer-pending-receipt__text" title={pendingFollowup.display}>{pendingFollowup.display}</span>
        <span>{t("runtime.unconfirmed")}</span>
      </div>}
      <div className={`composer-workspace-frame${workspaceContext ? " composer-workspace-frame--context" : " composer-workspace-frame--plain"}`}>
      {workspaceContext && running && !waitingPrompt && !retry?.recovery?.waiting && !finishing && !runtimeState.unknown ? (
        <span className="composer-glowring" aria-hidden="true"><i /></span>
      ) : null}
      {teamMember ? <TeamPrivateHeader member={teamMember} /> : workspaceContext ? (
        <Suspense fallback={<div className="composer-workspace-bar-fallback" aria-hidden="true" />}>
          <ComposerWorkspaceContextBar context={workspaceContext} />
        </Suspense>
      ) : null}
      <div
        className={`composer-card${composerHeight !== null || composerResizing ? " composer-card--resized" : ""}${composerAutoExpanded ? " composer-card--autosized" : ""}${composerAutoOverflow ? " composer-card--auto-overflow" : ""}${composerResizing ? " composer-card--resizing" : ""}${running && !finishing && !runtimeState.unknown ? (waitingPrompt ? " composer-card--waiting" : " composer-card--running") : ""}`}
        ref={composerCardRef}
        style={composerCardStyle}
      >
        {!workspaceContext && running && !waitingPrompt && !retry?.recovery?.waiting && (
          <span className="composer-glowring" aria-hidden="true"><i /></span>
        )}
        <button
          className="composer-resize-handle"
          type="button"
          role="separator"
          aria-orientation="horizontal"
          aria-label={t("composer.resize")}
          aria-valuemin={COMPOSER_MIN_HEIGHT}
          aria-valuemax={composerMaxHeight()}
          aria-valuenow={composerResizeValue}
          title={t("composer.resize")}
          onPointerDown={onComposerResizeStart}
          onKeyDown={onComposerResizeKeyDown}
          onDoubleClick={resetComposerHeight}
        />
        {(readStatusText || (showRunStrip && runStateText)) && (
          <div className={`composer-run-strip${waitingPrompt ? " composer-run-strip--waiting" : ""}`}>
            {!finishing && !runtimeState.unknown && <span className="composer-run-strip__dot" aria-hidden="true" />}
            <span className="composer-run-strip__text">
              <span className="composer-run-strip__state">{readStatusText || runStateText}</span>
              {runStrip && !compactSubmitting && !maintenanceActive && (
                <span className="composer-run-strip__metrics">
                  {runStrip.stripParts.map((part) => (
                    <span className="composer-run-strip__metric" key={part}>{` ${part}`}</span>
                  ))}
                  {runStrip.stripSpeed && (
                    <span className="composer-run-strip__metric composer-run-strip__metric--optional">{` ${runStrip.stripSpeed}`}</span>
                  )}
                </span>
              )}
            </span>
          </div>
        )}
        <span className="sr-only" role="status">{readStatusText || runStateText}</span>
        <div
          className={`composer${invocations.length > 0 ? " composer--has-invocation" : ""}${dragOver ? " composer--dragover" : ""}${disabled || readOnly ? " composer--disabled" : ""}${shellModeActive ? " composer--shell" : ""}`}
          onDrop={onDrop}
          onDragOver={onDragOver}
          onDragLeave={onDragLeave}
        >
          <div className="composer__input-row">
            <span className="composer__caret">{shellModeActive ? "$" : "›"}</span>
            <div className="composer__content" onMouseDown={focusComposerFromContentBlank}>
              {invocations.length > 0 ? (
                <RichComposerInput
                  ref={richInputRef}
                  {...suggestions}
                  text={text}
                  invocations={invocations}
                  placeholder={composerPlaceholder}
                  disabled={disabled || readOnly}
                  style={textareaStyle}
                  onChange={(
                    nextText,
                    nextInvocations,
                    origin: RichComposerChangeOrigin,
                  ) => {
                    const targetDraftKey = activeDraftKeyRef.current;
                    const beforeEdit = origin.source === "programmatic"
                      ? composerEditSnapshot(targetDraftKey, origin.beforeSelection)
                      : null;
                    resetPromptHistoryNavigation();
                    const hadInvocations = invocationsRef.current.length > 0;
                    textRef.current = nextText;
                    invocationsRef.current = nextInvocations;
                    setText(nextText);
                    setInvocations(nextInvocations);
                    if (beforeEdit) {
                      recordComposerEdit(
                        targetDraftKey,
                        beforeEdit,
                        composerEditSnapshot(targetDraftKey, origin.afterSelection),
                      );
                    } else {
                      syncComposerNativeHistory(targetDraftKey, origin.inputType);
                    }
                    if (composerPrompt) setComposerPrompt(null);
                    if (hadInvocations && nextInvocations.length === 0) {
                      // Removing the last entity unmounts the rich input and
                      // swaps the plain textarea back in; without an explicit
                      // handoff the focused editable disappears and the next
                      // keystrokes land on <body>. RichComposerInput reports
                      // the removal caret through onSelectionChange before
                      // this onChange fires.
                      setComposerSelection(Math.min(lastSelectionRef.current.start, nextText.length));
                    }
                  }}
                  onSelectionChange={(selection, query) => {
                    setRichSelection(selection);
                    setRichSlashQuery(query);
                    lastSelectionRef.current = { start: selection.start, end: selection.end };
                  }}
                  onKeyDown={onKeyDown}
                  onContextMenu={openInputMenu}
                  onPaste={onPaste}
                  onCompositionStart={() => {
                    composingRef.current = true;
                  }}
                  onCompositionEnd={() => {
                    composingRef.current = false;
                    lastCompositionEndAt.current = Date.now();
                  }}
                />
              ) : (
                <>
                  <textarea
                    id="composer-input"
                    {...suggestions}
                    ref={taRef}
                    className="composer__input"
                    aria-label={teamMember ? t(teamMember.groupLabel?"team.seatMessage":"team.messageMember", { name: teamMember.name }) : t("composer.placeholder")} spellCheck={false} autoCorrect="off" autoCapitalize="off"
                    value={composingRef.current ? undefined : text}
                    onInputCapture={(e) => {
                      pendingNativeInputTypeRef.current = (e.nativeEvent as InputEvent).inputType;
                    }}
                    onChange={(e) => {
                      const targetDraftKey = activeDraftKeyRef.current;
                      const inputType = (e.nativeEvent as InputEvent).inputType
                        || pendingNativeInputTypeRef.current;
                      pendingNativeInputTypeRef.current = undefined;
                      trackImeInputChange(e.nativeEvent as InputEvent, inputType, e.target.value);
                      resetPromptHistoryNavigation();
                      textRef.current = e.target.value;
                      setText(e.target.value);
                      const nextSelection = {
                        start: e.target.selectionStart ?? e.target.value.length,
                        end: e.target.selectionEnd ?? e.target.value.length,
                      };
                      lastSelectionRef.current = nextSelection;
                      setPlainSelection(nextSelection);
                      syncComposerNativeHistory(targetDraftKey, inputType);
                      if (composerPrompt) setComposerPrompt(null);
                    }}
                    onSelect={rememberCaret}
                    onClick={rememberCaret}
                    onKeyUp={rememberCaret}
                    onFocus={rememberCaret}
                    onContextMenu={openInputMenu}
                    onPaste={onPaste}
                    onKeyDown={onKeyDown}
                    style={textareaStyle}
                    placeholder={composerPlaceholder}
                    rows={1}
                    disabled={disabled || readOnly}
                  />
                  <textarea
                    ref={measureTaRef} className="composer__input composer__input--measure"
                    value={text} readOnly aria-hidden="true" tabIndex={-1}
                  />
                </>
              )}
            </div>
            {composerPrompt && (
              <span className="composer__prompt" role="status">
                {composerPrompt}
              </span>
            )}
          </div>
        </div>
        <ContextMenu
          open={inputMenuPoint !== null}
          point={inputMenuPoint}
          items={inputMenuItems}
          className="context-menu--composer-input"
          minWidth={64}
          ariaLabel={t("composer.inputActions")}
          onClose={() => setInputMenuPoint(null)}
        />
        <div className={composerMetaClass}>
          <div className="composer-meta__params">
            {tabId && !teamMember && <div className="composer-meta__control composer-meta__control--agent-preset">
              <AgentPresetChoice key={`agent-preset-${tabId}:${sessionKey ?? ""}`} tabId={tabId} sessionKey={sessionKey}
                current={agentPreset} locked={agentPresetLocked} running={running} disabled={disabled || readOnly || decisionPending}
                dismissSignal={transientDismissSignal} onPendingChange={setAgentPresetPending} />
            </div>}
            {!heroMode && (
              <div className="composer-meta__control composer-meta__control--content">
                <Tooltip label={t("composer.contentMenuTitle")} disabled={contentMenuOpen}>
                  <button
                    ref={contentMenuAnchorRef}
                    type="button"
                    className={`composer-content-trigger${contentMenuOpen ? " composer-content-trigger--open" : ""}`}
                    onClick={() => (contentMenuOpen ? setContentMenuOpen(false) : openContentMenu())}
                    disabled={disabled || readOnly || (running && !(goalModeOn && activeGoal))}
                    aria-haspopup="menu"
                    aria-expanded={contentMenuOpen}
                    aria-label={t("composer.contentMenuTitle")}
                  >
                    <Plus size={17} strokeWidth={1.8} aria-hidden="true" />
                  </button>
                </Tooltip>
              </div>
            )}
            {!heroMode && <div className="composer-meta__control composer-meta__control--approval">
              {teamMember ? <Suspense fallback={null}><TeamPermissionChoice key={teamMember.id}
                agentId={teamMember.id} disabled={approvalBarDisabled} dismissSignal={transientDismissSignal} /></Suspense> : <PermissionPresetChoice
                key={`approval-${tabId}`}
                value={permissionPreset}
                disabled={approvalBarDisabled} dismissSignal={transientDismissSignal}
                scopeKey={`${tabId ?? ""}:${sessionKey ?? ""}:${workspaceScopeKey ?? ""}`}
                projectConfirmationKey={fullAccessConfirmationKey}
                onPick={chooseApprovalMode}
              />}
            </div>}
            {!heroMode && collaborationMode !== "normal" && (
              <div className="composer-meta__control composer-meta__control--intent">
                <Tooltip label={taskModeTooltipLabel} disabled={intentMenuOpen || intentMenuClosing}>
                  <button
                    ref={intentMenuAnchorRef}
                    type="button"
                    className="composer-task-mode-trigger composer-task-mode-trigger--removable"
                    onClick={() => { if (goalModeOn && activeGoal) stopGoalMode(); else chooseTaskMode("normal"); }}
                    disabled={disabled || running}
                    aria-label={taskModeTriggerLabel}
                    title={intentMenuOpen || intentMenuClosing || creationChrome ? undefined : taskModeTriggerLabel}
                  >
                    <span className="composer-task-mode-trigger__icon"><TaskModeIcon size={16} aria-hidden="true" /><X className="composer-task-mode-trigger__remove" size={14} aria-hidden="true" /></span>
                    <span className="composer-task-mode-trigger__value">{taskModeLabel}</span>
                  </button>
                </Tooltip>
              </div>
            )}
            <div className="composer-meta__control composer-meta__control--model">
              {!heroMode && (
                <ContextWindowRing
                  enabled={!suspendedByDecision}
                  turnMetrics={runMetrics ?? undefined}
                  context={context}
                  tabId={tabId}
                  turnCost={turnCost}
                  turnRateBand={turnRateBand}
                  currency={currency}
                  cacheHitTokens={cacheHitTokens}
                  cacheMissTokens={cacheMissTokens}
                  balance={balance} dismissSignal={transientDismissSignal}
                />
              )}
              <Suspense fallback={<span className="modelsw__label">{modelLabel}</span>}><ModelSwitcher composerMenu label={modelLabel} tabId={tabId} ready={ready} sessionKey={sessionKey} disabled={disabled || suspendedByDecision} dismissSignal={transientDismissSignal} onPick={onSwitchModel} onManage={() => {
                useAppNavigationStore.getState().setSettingsFocus({ target: "model-access" });
                useAppNavigationStore.getState().setSettingsTarget("models");
              }} /></Suspense>
              {hasEffort && !heroMode && <div className="composer-effort-control">
                <ComposerChoice key={`effort-${tabId}`} label={effortLabel(currentEffort)}
                  ariaLabel={`${t("status.effortTitle")}: ${effortLabel(currentEffort)}`}
                  icon={<Brain size={16} />} showChevron
                  value={currentEffort} disabled={disabled || readOnly || running} dismissSignal={transientDismissSignal}
                  onPick={chooseEffortLevel}
                  options={effortLevels.map(level => ({ value: level, label: effortLabel(level) }))} />
              </div>}
            </div>
            <div className={`composer-toolbar-send${submitUnavailableHint ? " composer-toolbar-send--unavailable" : ""}`}>
              {running && !finishing && !runtimeState.unknown && (
                <Tooltip label={t("composer.stop")}>
                  <button
                    className="composer__btn composer__btn--stop"
                    type="button"
                    onClick={() => void handleCancel()}
                    disabled={runtimeState.cancellable === false || cancelSettlingDraftsRef.current.has(draftKey)}
                    aria-label={t("composer.stop")}
                  >
                    <Square size={12} fill="currentColor" />
                  </button>
                </Tooltip>
              )}
              <Tooltip label={submitUnavailableHint || submitTooltip}>
                <button
                  className={`composer__btn composer__btn--send${running ? " composer__btn--steer" : ""}`}
                  onClick={() => void submit()}
                  disabled={submitBlocked}
                  aria-label={submitTooltip}
                >
                  {pendingFollowup ? <Search size={16} /> : running ? <CornerDownRight size={16} /> : <ArrowUp size={16} />}
                </button>
              </Tooltip>
              {running && !finishing && !maintenanceActive && <button type="button" className="btn btn--small composer__queue-steer" disabled={submitBlocked || Boolean(pendingFollowup)} onClick={() => void submit(true)}>{locale.startsWith("zh") ? "引导当前轮" : "Guide current turn"}</button>}
              {submitUnavailableHint && <span className="composer-toolbar-send__hint">{submitUnavailableHint}</span>}
              {authentication && authentication.status !== "ready" && <Suspense fallback={null}>
                <AuthenticationRecoveryActions
                  authentication={authentication}
                  tabId={tabId}
                />
              </Suspense>}
            </div>
          </div>
        </div>
      </div>
      </div>
    </div>
  );
}
