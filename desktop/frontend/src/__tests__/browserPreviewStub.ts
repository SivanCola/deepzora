import { DESKTOP_COMMANDS, type DesktopCommandName } from "../generated/desktopContract.generated";
import { invokeBrowserMock } from "../lib/browserMock";

// Bind directly to the existing preview workspace. Capturing the live bridge
// here would recursively invoke the stub after the Electron host is installed.
export function browserPreviewCommands(names: readonly DesktopCommandName[] = DESKTOP_COMMANDS) {
  return Object.fromEntries(names.map(name => [
    name, (...args: unknown[]) => invokeBrowserMock(name, args),
  ]));
}
