import type { TerminalExitEvent, TerminalOutputEvent } from "./bridgeEvents";
import type { TabMetaRefreshEvent, TopicActivationEvent, UpdateProgress, WireEvent } from "./types";

// Registration is synchronous even if the preview's first command is still
// loading. Subscribing or disposing never constructs the sample workspace.
function channel<T>() {
  const listeners = new Set<(value: T) => void>();
  return {
    subscribe(listener: (value: T) => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    emit(value: T) {
      listeners.forEach(listener => listener(value));
    },
  };
}

export const previewEvents = {
  agent: channel<WireEvent>(),
  terminalOutput: channel<TerminalOutputEvent>(),
  terminalExit: channel<TerminalExitEvent>(),
  updater: channel<UpdateProgress>(),
  ready: channel<string | undefined>(),
  tree: channel<void>(),
  topic: channel<TopicActivationEvent>(),
  tabMeta: channel<TabMetaRefreshEvent>(),
};
