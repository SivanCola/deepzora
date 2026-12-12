import { realpathSync } from "node:fs";
import { pathToFileURL } from "node:url";

// A checkout can be reached through symlinks (including /tmp on macOS).
// Node resolves the module URL, but argv[1] may keep the original spelling.
export function isReleaseEntrypoint(meta) {
  if (typeof meta.main === "boolean") return meta.main;
  const script = process.argv[1];
  if (!script || script === "-") return false;
  try {
    return meta.url === pathToFileURL(realpathSync(script)).href;
  } catch {
    return false; // Importing from an eval host need not have a script file.
  }
}
