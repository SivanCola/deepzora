import type { PersistentComposerDraft, PastedBlock } from "../lib/composerDraftTypes";
import { formatAttachmentDisplayReference, sortComposerAttachments } from "../lib/composerAttachments";
import { invocationRequests, serializeInvocationSubmit, type StructuredInvocationSubmit } from "../lib/invocationDisplay";
import { formatSelectedTextContext, formatSelectionLabel } from "../lib/selectedTextContext";
import { formatWorkspaceReference } from "../lib/workspaceDrag";

export function expandPastedBlocks(text: string, blocks: PastedBlock[]) {
  let expanded = text;
  for (const block of blocks) {
    if (!expanded.includes(block.label)) continue;
    const body = `${block.label}\n\n--- Begin ${block.label} ---\n${block.text}\n--- End ${block.label} ---`;
    expanded = expanded.split(block.label).join(body);
  }
  return expanded;
}

// The display keeps short labels. The model receives the referenced history,
// expanded pastes and actual file paths from the same captured draft.
export function formatComposerMessage(
  snapshot: PersistentComposerDraft,
  { text, invocations }: Pick<PersistentComposerDraft, "text" | "invocations">,
  sessionContext: string,
) {
  const { workspaceRefs, attachments, selectedTextRefs, pastedBlocks } = snapshot;
  const orderedAttachments = sortComposerAttachments(attachments);
  const refs = [
    ...workspaceRefs.map((ref) => formatWorkspaceReference(ref.path, ref.isDir)),
    ...orderedAttachments.map((item) => `@${item.path}`),
  ].join(" ");
  const labels = [
    ...workspaceRefs.map((ref) => formatWorkspaceReference(ref.displayPath || ref.path, ref.isDir)),
    ...orderedAttachments.map(formatAttachmentDisplayReference),
    ...selectedTextRefs.map(formatSelectionLabel),
  ].join(" ");
  const selection = formatSelectedTextContext(selectedTextRefs);
  const display = (value: string) => [value, labels].filter(Boolean).join(" ");
  const input = (value: string) => {
    const body = [expandPastedBlocks(value, pastedBlocks), refs].filter(Boolean).join(" ");
    return [sessionContext + body, selection].filter(Boolean).join("\n\n");
  };
  const invocationText = serializeInvocationSubmit(text, invocations);
  const structured: StructuredInvocationSubmit | undefined = invocations.length
    ? {
        display: display(invocationText),
        input: input(text),
        invocations: invocationRequests(invocations),
      }
    : undefined;
  return { displayText: display(text), submitText: input(invocationText), orderedAttachments, structured };
}
