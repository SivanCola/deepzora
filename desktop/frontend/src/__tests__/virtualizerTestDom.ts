// jsdom has no layout. These borderless fixtures already model offset sizes,
// while the virtualizer reads the scroll viewport through client sizes.
export function installVirtualizerClientSize(prototype: HTMLElement) {
  Object.defineProperties(prototype, {
    clientWidth: { configurable: true, get(this: HTMLElement) { return this.offsetWidth; } },
    clientHeight: { configurable: true, get(this: HTMLElement) { return this.offsetHeight; } },
  });
}
