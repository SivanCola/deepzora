import type { WorkspaceReference, PersistentComposerTarget } from "../lib/composerDraftTypes";
import type { ComposerDraft, AttachmentDedupKey } from "./composerTypes";
import { type Attachment, baseName } from "../lib/composerAttachments";
import type { ComposerDraftState } from "./useComposerDraft";
import { cloneComposerDraft, emptyComposerDraft } from "./composerDraftState";
import { sha256, ordinaryFileSource } from "../lib/attachDedup";
import { app, onFilesDropped } from "../lib/bridge";
import { desktopHost } from "../lib/desktopHost";
import { splitOversizeAttachments } from "../lib/attachmentLimits";
import { dataURLHash } from "../lib/composerClipboard";
import { useEffect, type DragEvent } from "react";
import { WORKSPACE_REF_DRAG_TYPE, readWorkspaceReferenceDrag } from "../lib/workspaceDrag";
import type { ComposerSessionState } from "./useComposerSession";
import type { ComposerSurfacesState } from "./useComposerSurfaces";

export const loadAttachmentSubmit = () => import("../lib/attachmentSubmit");

type WebkitFileEntry = {
  isDirectory?: boolean;
};

export function workspaceReferenceKey(ref: WorkspaceReference): string {
  return `${ref.isDir ? "dir" : "file"}:${ref.path}`;
}

function draftHasAttachmentDedupKey(draft: ComposerDraft, key: AttachmentDedupKey): boolean {
  return Object.values(draft.attachmentDedupKeys).some((existing) => existing.hash === key.hash && existing.source === key.source);
}

export function useComposerAttachments({
  session,
  surfaces,
  draft,
}: {
  session: ComposerSessionState;
  surfaces: ComposerSurfacesState;
  draft: ComposerDraftState;
}) {
  const { bridgeTarget, t, showToast, bridgeTargetKey } = session;
  const { setDragOver } = surfaces;
  const {
    setWorkspaceRefs,
    workspaceRefsRef,
    requestActiveDraftFrame,
    focusComposerInput,
    attachmentDedupRef,
    attachmentDedupKeysRef,
    attachmentsRef,
    setAttachments,
    activeDraftKeyRef,
    draftsBySessionRef,
    publishPersistentDraft,
    persistentTargetsByDraftRef,
    bridgeTargetsByDraftRef,
    updatePendingPasteForDraft,
    trackPersistentTask,
  } = draft;

  const addWorkspaceReference = (ref: WorkspaceReference) => {
    setWorkspaceRefs((prev) => {
      const key = workspaceReferenceKey(ref);
      if (prev.some((item) => workspaceReferenceKey(item) === key)) return prev;
      const next = [...prev, ref];
      workspaceRefsRef.current = next;
      return next;
    });
    requestActiveDraftFrame(focusComposerInput);
  };

  const rememberAttachment = (path: string, key: AttachmentDedupKey) => {
    attachmentDedupRef.current.add(key.hash, key.source);
    attachmentDedupKeysRef.current[path] = key;
  };

  const forgetAttachment = (path: string) => {
    const key = attachmentDedupKeysRef.current[path];
    if (key) {
      attachmentDedupRef.current.forget(key.hash, key.source);
      delete attachmentDedupKeysRef.current[path];
    }
  };

  const removeAttachment = (path: string) => {
    forgetAttachment(path);
    setAttachments(attachmentsRef.current.filter((x) => x.path !== path));
    requestActiveDraftFrame(focusComposerInput);
  };

  const attachmentSeenInDraft = (targetDraftKey: string, key: AttachmentDedupKey): boolean => {
    if (targetDraftKey === activeDraftKeyRef.current) return attachmentDedupRef.current.seen(key.hash, key.source);
    const draft = draftsBySessionRef.current[targetDraftKey];
    return draft ? draftHasAttachmentDedupKey(draft, key) : false;
  };

  const addAttachmentToDraft = (
    targetDraftKey: string,
    attachment: Attachment,
    key: AttachmentDedupKey,
    owner?: PersistentComposerTarget,
  ): boolean => {
    if (owner?.isCurrent && !owner.isCurrent(owner.draftId, owner.generation)) return false;
    if (owner?.onPatch) {
      owner.onPatch(owner.draftId, owner.generation, (content) => ({
        ...content,
        attachments: content.attachments.some((item) => item.path === attachment.path)
          ? content.attachments
          : [...content.attachments, attachment],
      }));
      if (targetDraftKey === activeDraftKeyRef.current) rememberAttachment(attachment.path, key);
      return true;
    }
    if (targetDraftKey === activeDraftKeyRef.current) {
      if (attachmentDedupRef.current.seen(key.hash, key.source)) return false;
      rememberAttachment(attachment.path, key);
      const next = [...attachmentsRef.current, attachment];
      attachmentsRef.current = next;
      setAttachments(next);
      queueMicrotask(() => publishPersistentDraft(targetDraftKey));
      return true;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    if (draftHasAttachmentDedupKey(draft, key)) return false;
    draft.attachmentDedupKeys[attachment.path] = key;
    draft.attachments = [...draft.attachments, attachment];
    draftsBySessionRef.current[targetDraftKey] = draft;
    publishPersistentDraft(targetDraftKey);
    return true;
  };

  const addWorkspaceReferenceToDraft = (targetDraftKey: string, ref: WorkspaceReference, owner?: PersistentComposerTarget) => {
    if (owner?.isCurrent && !owner.isCurrent(owner.draftId, owner.generation)) return;
    if (owner?.onPatch) {
      owner.onPatch(owner.draftId, owner.generation, (content) => ({
        ...content,
        workspaceRefs: content.workspaceRefs.some((item) => workspaceReferenceKey(item) === workspaceReferenceKey(ref))
          ? content.workspaceRefs
          : [...content.workspaceRefs, ref],
      }));
      return;
    }
    if (targetDraftKey === activeDraftKeyRef.current) {
      addWorkspaceReference(ref);
      queueMicrotask(() => publishPersistentDraft(targetDraftKey));
      return;
    }
    const draft = cloneComposerDraft(draftsBySessionRef.current[targetDraftKey] ?? emptyComposerDraft());
    const key = workspaceReferenceKey(ref);
    if (draft.workspaceRefs.some((item) => workspaceReferenceKey(item) === key)) return;
    draft.workspaceRefs = [...draft.workspaceRefs, ref];
    draftsBySessionRef.current[targetDraftKey] = draft;
    publishPersistentDraft(targetDraftKey);
  };

  const fileDedupKey = async (file: File): Promise<AttachmentDedupKey> => ({
    hash: await sha256(file),
    source: `file:${file.name}:${file.size}:${file.lastModified}`,
  });

  const attachImageFiles = async (files: File[], sourceDraftKey: string) => {
    const owner = persistentTargetsByDraftRef.current[sourceDraftKey];
    const sourceBridgeTarget = bridgeTargetsByDraftRef.current[sourceDraftKey] ?? bridgeTarget;
    const images = files.filter((f) => f.type.startsWith("image/"));
    if (images.length === 0) return;
    // Capability validation happens synchronously inside captureImageTarget,
    // before hashing or FileReader starts work for this owner.
    const attachmentSubmit = await loadAttachmentSubmit();
    const target = await attachmentSubmit.captureImageTarget(app, sourceBridgeTarget);
    try {
      for (const file of images) {
        updatePendingPasteForDraft(sourceDraftKey, 1);
        try {
          const key = await fileDedupKey(file);
          if (attachmentSeenInDraft(sourceDraftKey, key)) continue;
          const staged = await attachmentSubmit.stageImageFile(
            app,
            target,
            `${sourceDraftKey}:${key.hash}:${key.source}`,
            file,
            sourceBridgeTarget.kind === "session" && sourceBridgeTarget.session ? sourceBridgeTarget : undefined,
          );
          addAttachmentToDraft(
            sourceDraftKey,
            {
              path: staged.path,
              previewUrl: staged.previewUrl,
              displayName: file.name,
              draftId: staged.draftId,
              recoveryPath: staged.recoveryPath,
              clientAttachmentId: crypto.randomUUID(),
            },
            key,
            owner,
          );
        } catch {
          console.warn("[composer] failed to attach pasted image");
          if (owner?.onTaskError) owner.onTaskError(owner.draftId, owner.generation, t("composer.attachImageFailed"));
          else if (sourceDraftKey === activeDraftKeyRef.current) showToast(t("composer.attachImageFailed"), "warn");
          // non-fatal: a failed image attach must not block normal text input
        } finally {
          updatePendingPasteForDraft(sourceDraftKey, -1);
        }
      }
    } finally {
      await attachmentSubmit.releaseAttachmentTarget(app, target);
    }
  };

  // Ordinary files use native path references or a raw streaming upload.
  const attachOtherFiles = async (files: File[], sourceDraftKey: string) => {
    const owner = persistentTargetsByDraftRef.current[sourceDraftKey];
    const sourceBridgeTarget = bridgeTargetsByDraftRef.current[sourceDraftKey] ?? bridgeTarget;
    const others = files.filter((f) => !f.type.startsWith("image/"));
    if (others.length === 0) return;
    const attachmentSubmit = await loadAttachmentSubmit();
    const target = await attachmentSubmit.captureAttachmentTarget(app, sourceBridgeTarget, []);
    try {
      for (const file of others) {
        updatePendingPasteForDraft(sourceDraftKey, 1);
        try {
          const nativePath = desktopHost().native.getPathForFile?.(file) || "";
          const key = { hash: "", source: ordinaryFileSource(file, nativePath) };
          if (attachmentSeenInDraft(sourceDraftKey, key)) continue;
          const item = await attachmentSubmit.attachOrdinaryFile(app, target, file, () => nativePath);
          if (item.kind === "workspace") {
            addWorkspaceReferenceToDraft(sourceDraftKey, { path: item.path, isDir: item.isDir, displayPath: item.displayPath }, owner);
          } else {
            addAttachmentToDraft(sourceDraftKey, { path: item.path, displayName: file.name }, key, owner);
          }
        } catch {
          console.warn("[composer] failed to attach pasted file");
          if (owner?.onTaskError) owner.onTaskError(owner.draftId, owner.generation, t("composer.attachFileFailed"));
          else if (sourceDraftKey === activeDraftKeyRef.current) showToast(t("composer.attachFileFailed"), "warn");
          // non-fatal: a failed attach must not block normal text input
        } finally {
          updatePendingPasteForDraft(sourceDraftKey, -1);
        }
      }
    } finally {
      await attachmentSubmit.releaseAttachmentTarget(app, target);
    }
  };

  const attachFiles = (files: File[]) => {
    const sourceDraftKey = activeDraftKeyRef.current;
    const target = persistentTargetsByDraftRef.current[sourceDraftKey];
    if (target?.canEdit && !target.canEdit(target.draftId, target.generation)) return;
    const notify = (message: string) =>
      target?.onTaskError ? target.onTaskError(target.draftId, target.generation, message) : showToast(message, "warn");
    const { accepted, oversize } = splitOversizeAttachments(files);
    for (const { file, limitMiB } of oversize) notify(t("composer.attachTooLarge", { name: file.name, limit: String(limitMiB) }));
    for (const [attach, failure] of [
      [attachImageFiles, "composer.attachImageFailed"],
      [attachOtherFiles, "composer.attachFileFailed"],
    ] as const) {
      void trackPersistentTask(sourceDraftKey, attach(accepted, sourceDraftKey)).catch(() => {
        console.warn("[composer] attachment capability unavailable");
        notify(t(failure));
      });
    }
  };

  const attachNativeClipboardImage = (
    notifyOnError: boolean,
    sourceDraftKey: string,
    owner = persistentTargetsByDraftRef.current[sourceDraftKey],
  ) => {
    const sourceBridgeTarget = bridgeTargetsByDraftRef.current[sourceDraftKey] ?? bridgeTarget;
    const task = (async () => {
      if (owner?.isCurrent && !owner.isCurrent(owner.draftId, owner.generation)) return;
      const attachmentSubmit = await loadAttachmentSubmit();
      const target = await attachmentSubmit.captureAttachmentTarget(app, sourceBridgeTarget, [
        "SaveClipboardImageForTarget",
        "AttachmentDataURLForTarget",
      ]);
      updatePendingPasteForDraft(sourceDraftKey, 1);
      try {
        const path = await app.SaveClipboardImageForTarget!(target);
        const previewUrl = await app.AttachmentDataURLForTarget!(target, path);
        const key = { hash: await dataURLHash(previewUrl), source: `native-clipboard:${path}` };
        if (attachmentSeenInDraft(sourceDraftKey, key)) return;
        addAttachmentToDraft(sourceDraftKey, { path, previewUrl }, key, owner);
      } catch {
        console.warn("[composer] failed to read native clipboard image");
        if (notifyOnError) {
          if (owner?.onTaskError) owner.onTaskError(owner.draftId, owner.generation, t("composer.pasteImageFailed"));
          else if (sourceDraftKey === activeDraftKeyRef.current) showToast(t("composer.pasteImageFailed"), "warn");
        }
      } finally {
        await attachmentSubmit.releaseAttachmentTarget(app, target);
        updatePendingPasteForDraft(sourceDraftKey, -1);
      }
    })();
    return trackPersistentTask(sourceDraftKey, task).catch(() => {
      console.warn("[composer] native clipboard attachment unavailable");
      if (notifyOnError) {
        if (owner?.onTaskError) owner.onTaskError(owner.draftId, owner.generation, t("composer.pasteImageFailed"));
        else showToast(t("composer.pasteImageFailed"), "warn");
      }
    });
  };

  // OS file drops arrive as absolute paths through the native bridge (the webview
  // withholds them from the HTML drop event); the kernel resolves each into a
  // workspace @reference or a stored attachment.
  const attachDroppedPaths = (paths: string[], sourceDraftKey = activeDraftKeyRef.current) => {
    const owner = persistentTargetsByDraftRef.current[sourceDraftKey];
    if (owner?.canEdit && !owner.canEdit(owner.draftId, owner.generation)) return Promise.resolve();
    const sourceBridgeTarget = bridgeTargetsByDraftRef.current[sourceDraftKey] ?? bridgeTarget;
    const task = (async () => {
      setDragOver(false);
      const attachmentSubmit = await loadAttachmentSubmit();
      const target = await attachmentSubmit.captureAttachmentTarget(app, sourceBridgeTarget, ["AttachDroppedForTarget"]);
      try {
        for (const path of paths) {
          updatePendingPasteForDraft(sourceDraftKey, 1);
          try {
            const key = { hash: "", source: `path:${path}` };
            if (attachmentSeenInDraft(sourceDraftKey, key)) continue;
            const item = await app.AttachDroppedForTarget!(target, path);
            if (item.kind === "workspace") {
              addWorkspaceReferenceToDraft(
                sourceDraftKey,
                { path: item.path, isDir: item.isDir, displayPath: item.displayPath },
                owner,
              );
            } else {
              addAttachmentToDraft(
                sourceDraftKey,
                { path: item.path, previewUrl: item.previewUrl, displayName: baseName(path) },
                key,
                owner,
              );
            }
          } catch {
            console.warn("[composer] failed to attach dropped file");
            if (owner?.onTaskError) owner.onTaskError(owner.draftId, owner.generation, t("composer.attachDropFailed"));
            else if (sourceDraftKey === activeDraftKeyRef.current) showToast(t("composer.attachDropFailed"), "warn");
          } finally {
            updatePendingPasteForDraft(sourceDraftKey, -1);
          }
        }
      } finally {
        await attachmentSubmit.releaseAttachmentTarget(app, target);
      }
    })();
    return trackPersistentTask(sourceDraftKey, task).catch(() => {
      console.warn("[composer] dropped attachment capability unavailable");
      if (owner?.onTaskError) owner.onTaskError(owner.draftId, owner.generation, t("composer.attachDropFailed"));
      else showToast(t("composer.attachDropFailed"), "warn");
    });
  };

  useEffect(() => {
    return onFilesDropped((paths) => void attachDroppedPaths(paths, activeDraftKeyRef.current));
  }, [bridgeTargetKey]);

  const hasWorkspaceReferenceDrag = (dataTransfer: DataTransfer): boolean =>
    Array.from(dataTransfer.types).includes(WORKSPACE_REF_DRAG_TYPE);

  const hasFileDrag = (dataTransfer: DataTransfer): boolean =>
    Array.from(dataTransfer.items).some((it) => it.kind === "file") || dataTransfer.files.length > 0;

  const fileDragItems = (dataTransfer: DataTransfer): DataTransferItem[] =>
    Array.from(dataTransfer.items).filter((item) => item.kind === "file");

  const getWebkitFileEntry = (item: DataTransferItem): WebkitFileEntry | null => {
    const getAsEntry = (item as DataTransferItem & { webkitGetAsEntry?: () => WebkitFileEntry | null }).webkitGetAsEntry;
    return typeof getAsEntry === "function" ? getAsEntry.call(item) : null;
  };

  const hasPathlessFileDrop = (dataTransfer: DataTransfer): boolean => {
    const items = fileDragItems(dataTransfer);
    if (items.length === 0) return dataTransfer.files.length > 0;
    return items.some((item) => getWebkitFileEntry(item) === null);
  };

  const stopNativeFileDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.stopPropagation();
    e.nativeEvent.stopImmediatePropagation();
  };

  const onFileDropCapture = (e: DragEvent<HTMLDivElement>) => {
    if (hasWorkspaceReferenceDrag(e.dataTransfer) || !hasFileDrag(e.dataTransfer)) return;
    e.preventDefault();
    if (!hasPathlessFileDrop(e.dataTransfer)) return;
    const files = Array.from(e.dataTransfer.files);
    if (files.length === 0) return;
    stopNativeFileDrop(e);
    setDragOver(false);
    attachFiles(files);
  };

  const onDrop = (e: DragEvent<HTMLDivElement>) => {
    const droppedWorkspaceRef = readWorkspaceReferenceDrag(e.dataTransfer);
    if (droppedWorkspaceRef) {
      e.preventDefault();
      setDragOver(false);
      addWorkspaceReference(droppedWorkspaceRef);
      return;
    }

    // OS file drops deliver no usable bytes/paths here; the native bridge
    // (onFilesDropped -> AttachDropped) handles them. Prevent webview navigation.
    if (hasFileDrag(e.dataTransfer)) {
      e.preventDefault();
      setDragOver(false);
    }
  };

  const onDragOver = (e: DragEvent<HTMLDivElement>) => {
    if (!hasWorkspaceReferenceDrag(e.dataTransfer) && !hasFileDrag(e.dataTransfer)) return;
    e.preventDefault(); // required for the drop event to fire
    e.dataTransfer.dropEffect = "copy";
    setDragOver(true);
  };

  const onDragLeave = () => setDragOver(false);

  return {
    addWorkspaceReference,
    attachFiles,
    attachNativeClipboardImage,
    onFileDropCapture,
    removeAttachment,
    onDrop,
    onDragOver,
    onDragLeave,
  };
}

export type ComposerAttachmentsState = ReturnType<typeof useComposerAttachments>;
