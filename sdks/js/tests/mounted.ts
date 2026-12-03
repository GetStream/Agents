import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { Window } from "happy-dom";

/** A component in a browser's document: what it shows now, shown again, and taken down. */
export interface Mounted {
  html(): string;
  render(element: ReactElement): void;
  /** Lets what the component started, such as an effect's request, land and be shown. */
  settle(until: () => boolean): Promise<void>;
  unmount(): void;
}

/**
 * Renders `element` in a browser's document until `unmount`: the hooks read a store through
 * `@stream-io/state-store`'s `useStateStore`, which has nothing to give a server render.
 */
export function mounted(element: ReactElement): Mounted {
  const window = new Window();
  const globals = globalThis as Record<string, unknown>;
  const before = { window: globals["window"], document: globals["document"], act: globals["IS_REACT_ACT_ENVIRONMENT"] };
  Object.assign(globals, { window, document: window.document, IS_REACT_ACT_ENVIRONMENT: true });
  const container = window.document.createElement("div");
  const root = createRoot(container as unknown as Element);
  act(() => root.render(element));
  return {
    html: () => container.innerHTML,
    render: (next) => act(() => root.render(next)),
    settle: async (until) => {
      const deadline = Date.now() + 2000;
      while (!until()) {
        if (Date.now() > deadline) {
          throw new Error(`never settled: ${container.innerHTML}`);
        }
        await act(() => new Promise<void>((resolve) => setTimeout(resolve, 5)));
      }
    },
    unmount: () => {
      act(() => root.unmount());
      Object.assign(globals, { window: before.window, document: before.document, IS_REACT_ACT_ENVIRONMENT: before.act });
    },
  };
}

/** The HTML `element` renders to in a browser's document. */
export function rendered(element: ReactElement): string {
  const shown = mounted(element);
  try {
    return shown.html();
  } finally {
    shown.unmount();
  }
}
