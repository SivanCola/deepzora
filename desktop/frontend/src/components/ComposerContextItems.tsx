import {
  sortComposerAttachments, attachmentName, attachmentExt, baseName,
} from "../lib/composerAttachments";
import { ComposerContextCard } from "./ComposerContextCard";
import { workspaceReferenceKey, type ComposerAttachmentsState } from "./useComposerAttachments";
import { formatWorkspaceReference } from "../lib/workspaceDrag";
import { Tooltip } from "./Tooltip";
import { MessageSquare, X, FileText, Eye, Trash2 } from "lucide-react";
import { sessionTurnsLabel } from "../lib/sessionTurnsPresentation";
import { CodeViewer } from "./CodeViewer";
import { languageFor, selectedTextSnippet } from "../lib/selectedTextContext";
import { Markdown } from "./Markdown";
import { ImageViewer } from "./ImageViewer";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";
import type { ComposerDraftState } from "./useComposerDraft";
import type { ComposerTextState } from "./useComposerText";
import type { ComposerReferencesState } from "./useComposerReferences";

export function ComposerContextItems({ session, surfaces, draft, fileHandlers, textEdits, picker }: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
  fileHandlers: ComposerAttachmentsState;
  textEdits: ComposerTextState;
  picker: ComposerReferencesState;
}) {
  const { t, locale } = session;
  const { openComposerImageViewer, imageViewer, closeComposerImageViewer } = surfaces;
  const {
    attachments, workspaceRefs, sessionRefs, selectedTextRefs, selectedTextRefsRef, setSelectedTextRefs,
    requestActiveDraftFrame, focusComposerInput, openPastedLabels,
  } = draft;
  const { removeAttachment } = fileHandlers;
  const {
    removeWorkspaceReference, activePastedBlocks, togglePastedPreview, expandPastedBlock,
    removePastedBlock,
  } = textEdits;
  const { removeSessionRef } = picker;
  return (
    <>
      {(attachments.length > 0 || workspaceRefs.length > 0 || sessionRefs.length > 0 || selectedTextRefs.length > 0) && (
        <div className="composer-context" aria-label={t("composer.contextItems")}>
          {sortComposerAttachments(attachments).map((a) => {
            const imageOnly = Boolean(a.previewUrl) && attachments.every((item) => item.previewUrl) && workspaceRefs.length === 0 && sessionRefs.length === 0;
            return (
              <ComposerContextCard
                key={a.path}
                variant="attachment"
                tooltipLabel={a.previewUrl ? `${t("imageViewer.clickToPreview")} — ${a.path}` : a.path}
                removeLabel={t("composer.removeImage")}
                onRemove={() => removeAttachment(a.path)}
                previewUrl={a.previewUrl}
                onImageClick={a.previewUrl ? () => openComposerImageViewer(a.previewUrl!, attachmentName(a)) : undefined}
                imageOnly={imageOnly}
                name={attachmentName(a)}
                meta={attachmentExt(attachmentName(a)) || t("msg.fileAttachment")}
              />
            );
          })}
          {workspaceRefs.map((ref) => (
            <ComposerContextCard
              key={workspaceReferenceKey(ref)}
              variant="workspace"
              tooltipLabel={ref.displayPath ? formatWorkspaceReference(ref.displayPath, ref.isDir) : formatWorkspaceReference(ref.path, ref.isDir)}
              removeLabel={t("composer.removeReference")}
              onRemove={() => removeWorkspaceReference(ref)}
              folder={Boolean(ref.isDir)}
              label={ref.isDir ? `${baseName(ref.displayPath || ref.path)}/` : baseName(ref.displayPath || ref.path)}
            />
          ))}
          {sessionRefs.map((ref) => (
            <div
              className="composer-context__item composer-context__item--session"
              key={ref.path}
            >
              <Tooltip label={ref.preview || ref.title}>
                <span className="composer-context__label">
                  <MessageSquare size={15} />
                  <span>
                    {ref.title}
                    {sessionTurnsLabel(ref, t) ? ` (${sessionTurnsLabel(ref, t)})` : ""}
                  </span>
                </span>
              </Tooltip>
              <Tooltip label={t("composer.removeSessionReference")}>
                <button
                  type="button"
                  onClick={() => removeSessionRef(ref.path)}
                >
                  <X size={13} />
                </button>
              </Tooltip>
            </div>
          ))}
          {selectedTextRefs.map((reference) => (
            <ComposerContextCard
              key={reference.id}
              variant="selection"
              tooltipLabel={reference.path
                ? <CodeViewer value={reference.text} language={languageFor(reference.path)} maxHeight={240} />
                : reference.source === "terminal"
                  ? <CodeViewer value={reference.text} language="console" maxHeight={240} />
                  : <Markdown text={reference.text} />}
              removeLabel={t("composer.removeSelectedText")}
              onRemove={() => {
                const next = selectedTextRefsRef.current.filter((item) => item.id !== reference.id);
                selectedTextRefsRef.current = next;
                setSelectedTextRefs(next);
                requestActiveDraftFrame(focusComposerInput);
              }}
              name={reference.path ? reference.path.split("/").filter(Boolean).pop() ?? reference.path : selectedTextSnippet(reference.text)}
              meta={reference.path
                ? t("composer.selectedCode")
                : reference.source === "terminal"
                  ? t("composer.selectedTerminal")
                  : reference.source === "browser"
                    ? (locale === "en" ? "Page element" : "页面元素")
                  : t("composer.selectedText")}
              icon={reference.path
                ? <FileText size={20} />
                : <MessageSquare size={20} />}
            />
          ))}
        </div>
      )}
      <ImageViewer
        open={imageViewer.open}
        imageUrl={imageViewer.url}
        imageName={imageViewer.name}
        onClose={closeComposerImageViewer}
      />
      {activePastedBlocks.length > 0 && (
        <div className="composer__pasted">
          {activePastedBlocks.map((block) => {
            const open = openPastedLabels.includes(block.label);
            return (
              <div className="composer__pasted-block" key={block.label}>
                <div className="composer__pasted-head">
                  <FileText size={15} />
                  <span className="composer__pasted-label">{block.label}</span>
                  <div className="composer__pasted-actions">
                    <Tooltip label={t(open ? "composer.pastedHidePreview" : "composer.pastedShowPreview")}>
                      <button type="button" onClick={() => togglePastedPreview(block.label)}>
                        <Eye size={14} />
                      </button>
                    </Tooltip>
                    <Tooltip label={t("composer.pastedExpand")}>
                      <button type="button" onClick={() => expandPastedBlock(block)}>
                        {t("composer.pastedExpand")}
                      </button>
                    </Tooltip>
                    <Tooltip label={t("composer.pastedRemove")}>
                      <button type="button" onClick={() => removePastedBlock(block)}>
                        <Trash2 size={14} />
                      </button>
                    </Tooltip>
                  </div>
                </div>
                {open && <pre className="composer__pasted-preview">{block.text}</pre>}
              </div>
            );
          })}
        </div>
      )}
    </>
  );
}
