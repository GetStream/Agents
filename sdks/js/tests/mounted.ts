import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { Window } from "happy-dom";

/** A component in a browser's document: what it shows now, shown again, and taken down. */
export interface Mounted {
  html(): string;
  render(element: ReactElement): void;
  /** Waits for the component to show what `until` looks for, as after a store changed. */
  settle(until: () => boolean): Promise<void>;
  unmount(): Promise<void>;
}

/**
 * Renders `element` in a browser's document until `unmount`: `useStateStore` of
 * `@stream-io/state-store` has nothing to give a server render.
 */
export function mounted(element: ReactElement): Mounted {
  const window = new Window();
  const globals = globalThis as Record<string, unknown>;
  const before = { window: globals["window"], document: globals["document"] };
  Object.assign(globals, { window, document: window.document });
  /** Runs `change` and what it makes React do, at once. A store changing later is React's to schedule. */
  const acting = (change: () => void): void => {
    globals["IS_REACT_ACT_ENVIRONMENT"] = true;
    try {
      act(change);
    } finally {
      globals["IS_REACT_ACT_ENVIRONMENT"] = false;
    }
  };
  const container = window.document.createElement("div");
  const root = createRoot(container as unknown as Element);
  acting(() => root.render(element));
  return {
    html: () => container.innerHTML,
    render: (next) => acting(() => root.render(next)),
    settle: async (until) => {
      const deadline = Date.now() + 2000;
      while (!until()) {
        if (Date.now() > deadline) {
          throw new Error(`never settled: ${container.innerHTML}`);
        }
        await new Promise((resolve) => setTimeout(resolve, 5));
      }
    },
    unmount: async () => {
      acting(() => root.unmount());
      // What React scheduled for a change it was not shown reads the window when it runs.
      await new Promise((resolve) => setImmediate(resolve));
      Object.assign(globals, { window: before.window, document: before.document, IS_REACT_ACT_ENVIRONMENT: undefined });
    },
  };
}
