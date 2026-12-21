export const IPC = {
  contract: "deepzora:contract",
  invoke: "deepzora:invoke",
  event: "deepzora:event",
  serviceState: "deepzora:service-state",
  serviceStateGet: "deepzora:service-state:get",
  processDiagnostics: "deepzora:native:process-diagnostics",
  captureRendererProfile: "deepzora:native:capture-renderer-profile",
  cancelRendererProfile: "deepzora:native:cancel-renderer-profile",
  exportHeapSnapshot: "deepzora:native:export-heap-snapshot",
  rendererDiagnostic: "deepzora:native:renderer-diagnostic",
  openExternal: "deepzora:native:open-external",
  clipboardWrite: "deepzora:native:clipboard-write",
  clipboardRead: "deepzora:native:clipboard-read",
  windowMinimise: "deepzora:native:window-minimise",
  windowToggleMaximise: "deepzora:native:window-toggle-maximise",
  windowIsMaximised: "deepzora:native:window-is-maximised",
  windowClose: "deepzora:native:window-close",
  windowGetBounds: "deepzora:native:window-get-bounds",
  windowSetTheme: "deepzora:native:window-set-theme",
  windowSetBackground: "deepzora:native:window-set-background",
  appZoomGet: "deepzora:native:app-zoom-get",
  appZoomSet: "deepzora:native:app-zoom-set",
  appZoomReset: "deepzora:native:app-zoom-reset",
  graphicsGet: "deepzora:native:graphics-get",
  graphicsSet: "deepzora:native:graphics-set",
} as const;

export type ServicePhase = "starting" | "ready" | "restarting" | "stopping" | "failed" | "exited";

export interface ServiceState {
  phase: ServicePhase;
  generation: string;
  error?: string;
}

export interface ContractInfo {
  protocolVersion: number;
  digest: string;
  commands: readonly string[];
}

export interface EventFrame {
  seq: number;
  generation: string;
  name: string;
  args: unknown[];
}

export type IpcResult = { ok: true; value: unknown } | { ok: false; message: string; code?:number; data?:unknown };

export interface WindowBounds {
  x: number;
  y: number;
  width: number;
  height: number;
  maximised: boolean;
}

export type WindowTheme = "system" | "light" | "dark";

export type HostOS = "darwin" | "windows" | "linux";

export function hostOS(platform: string): HostOS {
  if (platform === "darwin") return "darwin";
  if (platform === "win32") return "windows";
  return "linux";
}
