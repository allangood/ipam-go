import "@testing-library/jest-dom/vitest";

// Mantine needs these browser APIs, which jsdom lacks.
Object.defineProperty(window, "matchMedia", {
  writable: true,
  value: (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  }),
});
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
(window as unknown as { ResizeObserver: unknown }).ResizeObserver = ResizeObserverStub;

const wide = window.matchMedia;
afterEach(() => {
  window.matchMedia = wide;
});

// jsdom has no layout; Mantine calls this when a list option is highlighted.
Element.prototype.scrollIntoView ??= () => {};
