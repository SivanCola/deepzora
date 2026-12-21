---
name: docs-organizer-guide
description: "Organize documents with the portable example plugin: /docs-organizer:organize, drag in the host panel, then apply or cancel."
runAs: inline
---

Run `/docs-organizer:organize` to scan Markdown files under the workspace and publish a host-drawn panel. Desktop hosts render it as a drag-and-drop panel, the CLI prints a numbered list, and SDK/ACP hosts receive the structured panel event. Invoke `/docs-organizer:apply` to write `organize-summary.md` exactly once, or `/docs-organizer:cancel` to dismiss without writing.
