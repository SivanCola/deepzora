import { app } from "./bridge";
import { useActivityBarStore } from "../store/activityBar";
import { useLayoutStore } from "../store/layout";
import {
  fileAccessContext,
  resolveFileResource,
  type FileResourceRef,
  type ResolvedFileResource,
} from "./fileResource";
import {
  FileNavigationOwner,
  type FileNavigationOutcome,
  type FileNavigationParams,
} from "./fileNavigationOwner";

/** Every action a file row or preview menu can ask for. */
export type FileAction =
  | "preview" | "source" | "reveal-tree"
  | "open-native" | "reveal-native" | "save-copy";

const asError = (reason: unknown): Error => (reason instanceof Error ? reason : new Error(String(reason)));
const isNavigation = (action: FileAction): action is FileNavigationParams["action"] =>
  action === "preview" || action === "source" || action === "reveal-tree";


/**
 * Bring the dock that presents this resource to the front and return its tab.
 * The dock opens before the navigation record is committed, so the panel that
 * mounts for it already has the record to read on its first render.
 */
export function revealFileResourceDock(_ref: FileResourceRef): string {
  const layout = useLayoutStore.getState();
  const tabId = useActivityBarStore.getState().openEntry("file", "Files");
  layout.setWorkspacePanelOpen(true);
  return tabId;
}

export function createFileNavigationOwner(): FileNavigationOwner {
  return new FileNavigationOwner({ resolve: resolveFileResource, revealDock: revealFileResourceDock });
}

// The owner of the running app instance. The runtime registers the instance it
// holds; a standalone dock (a test or the browser fixture) gets its own, so the
// compatibility entry points below never fall back to module-level state.
let active: FileNavigationOwner | null = null;

export function setFileNavigationOwner(owner: FileNavigationOwner | null): void {
  active = owner;
}

/** The registered instance, or null. Reading never creates one. */
export function currentFileNavigationOwner(): FileNavigationOwner | null {
  return active;
}

export function fileNavigationOwner(): FileNavigationOwner {
  if (!active) active = createFileNavigationOwner();
  return active;
}

/** A direct-action receipt; dock navigation resolves identity before storing it. */
const resourceOf = (ref: FileResourceRef): ResolvedFileResource => ({
  path: ref.path,
  identityPath: ref.path.replace(/\\/g, "/"),
  requestedPath: ref.path,
  access: fileAccessContext(ref),
});

/**
 * Run one action for a caller-supplied file reference. Navigation actions
 * commit a record on the target dock; the others act on the resource directly.
 */
export async function performResourceAction(ref: FileResourceRef, action: FileAction): Promise<FileNavigationOutcome> {
  if (isNavigation(action)) {
    // A workspace path is resolved before it can be revealed, so the
    // resolution that guards this command lives in the owner's open command.
    return Promise.resolve(fileNavigationOwner().open({ ref, params: { action, view: "files" } }));
  }
  try {
    switch (action) {
      case "open-native":
        if (ref.source === "reference") await app.OpenReferencePathForTab(ref.tabId, ref.path);
        else if (ref.source === "presented") await app.OpenPresentedPathForTab(ref.tabId, ref.toolCallId, ref.path);
        else await app.OpenWorkspacePathForTab(ref.tabId, ref.path);
        return { status: "opened", resource: resourceOf(ref) };
      case "reveal-native":
        if (ref.source === "reference") await app.RevealReferencePathForTab(ref.tabId, ref.path);
        else if (ref.source === "presented") await app.RevealPresentedPathForTab(ref.tabId, ref.toolCallId, ref.path);
        else await app.RevealWorkspacePathForTab(ref.tabId, ref.path);
        return { status: "opened", resource: resourceOf(ref) };
      case "save-copy":
        // The dialog completes against the path captured here; a later navigation
        // only takes away the right to report this receipt, never the write.
        if (ref.source === "reference") await app.SaveReferencePathAsForTab(ref.tabId, ref.path);
        else if (ref.source === "presented") await app.SavePresentedPathAsForTab(ref.tabId, ref.toolCallId, ref.path);
        else await app.SaveWorkspacePathAsForTab(ref.tabId, ref.path);
        return { status: "opened", resource: resourceOf(ref) };
    }
  } catch (error) {
    return { status: "failed", error: asError(error) };
  }
}

export function openResource(
  ref: FileResourceRef,
  options: { view: "preview" | "source" },
): Promise<FileNavigationOutcome> {
  return performResourceAction(ref, options.view);
}
