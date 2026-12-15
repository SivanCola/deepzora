import assert from "node:assert/strict";
import { installDesktopHostStub } from "./desktopHostStub";
import { app } from "../lib/bridge";
import { desktopHost } from "../lib/desktopHost";

// Some navigation adapters retain commands before a preload is installed.
const version = app.Version;
assert.equal(Reflect.get(app, "then"), undefined, "preview must never act as a thenable");
Object.defineProperty(globalThis, "window", { configurable: true, value: {} });
const commands: { Version: () => Promise<string>; TranscriptContentForTab?: () => Promise<unknown> } = { Version: async () => "test", TranscriptContentForTab: undefined };
const stub = installDesktopHostStub(commands);
assert.equal(typeof desktopHost().app?.Version, "function");
assert.equal(desktopHost().app?.TranscriptContentForTab, undefined, "an unimplemented optional method must not advertise protocol support");
commands.TranscriptContentForTab = async () => ({});
assert.equal(typeof desktopHost().app?.TranscriptContentForTab, "function", "a newly installed method is discovered without reinstalling the host");
delete commands.TranscriptContentForTab;
assert.equal(desktopHost().app?.TranscriptContentForTab, undefined);
assert.equal(await version(), "test", "an early reference must use the live host");
assert.equal(app.TranscriptContentForTab, undefined, "the preview must not implement missing host capabilities");
commands.Version = async () => { throw new Error("host rejected"); };
await assert.rejects(version(), /host rejected/, "host errors cannot fall through to demo data");
stub.uninstall();
console.log("desktop host stub advertises only callable commands");
