import { DESKTOP_COMMANDS } from "../generated/desktopContract.generated";
import type { AppBindings } from "./bridgeBindings";
import { traceBridgeCall } from "./bridgeDiagnostics";
import { desktopHost } from "./desktopHost";
import { maybeShare } from "./queryCoalesce";

export type * from "./bridgeBindings";
export * from "./bridgeEvents";

export const COMPACT_RATIO_MIN_PERCENT = 30, COMPACT_RATIO_MAX_PERCENT = 85;

function invokeHost(target: AppBindings, method: string, args: unknown[]): unknown {
  const fn = Reflect.get(target, method);
  if (typeof fn !== "function") return Promise.reject(new Error(`Desktop command unavailable: ${method}`));
  return Reflect.apply(fn, target, args);
}

let previewCommand: typeof import("./browserMock").invokeBrowserMock | undefined;

function invokeBinding(method: string, args: unknown[]): unknown {
  const host = desktopHost();
  if (host.app) return invokeHost(host.app, method, args);
  if (host.kind !== "none") return Promise.reject(new Error("Desktop service unavailable"));
  if (previewCommand) return previewCommand(method, args);
  return import("./browserMock").then(({ invokeBrowserMock }) => {
    previewCommand = invokeBrowserMock;
    // A preload can attach during the import. Never dispatch its command
    // to the sample workspace or use the preview to recover from host errors.
    const current = desktopHost();
    if (current.app) return invokeHost(current.app, method, args);
    if (current.kind !== "none") throw new Error("Desktop service unavailable");
    return invokeBrowserMock(method, args);
  });
}

export const app: AppBindings = new Proxy({} as AppBindings, {
  get(_t, prop) {
    if (typeof prop !== "string") return undefined;
    const host = desktopHost();
    if (host.kind === "none") {
      if (!(DESKTOP_COMMANDS as readonly string[]).includes(prop)) return undefined;
    } else if (!host.app || typeof Reflect.get(host.app, prop) !== "function") {
      return undefined;
    }
    return (...args: unknown[]) => traceBridgeCall(prop, () =>
      maybeShare(prop, args, () => invokeBinding(prop, args)));
  },
});

// openExternal opens a URL in the system browser (so links in rendered markdown
// don't navigate the webview away from the app). Falls back to window.open in the
// browser dev mock.
export function openExternal(url: string): void {
  desktopHost().native.openExternal(url);
}
