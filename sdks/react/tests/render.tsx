import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";

// Tells React the tests wrap their updates in `act`, so it warns about any that are not.
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mounted = new Set<{ root: Root; container: HTMLElement }>();

/** Renders `ui` into a new element of the page, until `cleanup`. */
export const render = (ui: ReactNode) => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const entry = { root, container };
  mounted.add(entry);
  act(() => root.render(ui));
  return {
    container,
    rerender: (next: ReactNode) => act(() => root.render(next)),
    unmount: () => {
      act(() => root.unmount());
      container.remove();
      mounted.delete(entry);
    },
  };
};

/** Unmounts everything `render` mounted. */
export const cleanup = () => {
  for (const { container, root } of mounted) {
    act(() => root.unmount());
    container.remove();
  }
  mounted.clear();
};

export const click = (element: Element) =>
  act(() => {
    element.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
  });

/** Types `value` into a text input as a person would: through its native setter, then an `input` event. */
export const typeInto = (element: HTMLTextAreaElement | HTMLInputElement, value: string) =>
  act(() => {
    const setter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), "value")?.set;
    setter?.call(element, value);
    element.dispatchEvent(new Event("input", { bubbles: true }));
  });

export const keyDown = (element: Element, init: KeyboardEventInit) =>
  act(() => {
    element.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init }));
  });

/** The element labelled `label`, by its `aria-label`, or undefined. */
export const queryByLabel = (container: ParentNode, label: string) =>
  container.querySelector<HTMLElement>(`[aria-label="${CSS.escape(label)}"]`) ?? undefined;

/** The element labelled `label`; throws when there is none. */
export const byLabel = (container: ParentNode, label: string): HTMLElement => {
  const found = queryByLabel(container, label);
  if (!found) {
    throw new Error(`Nothing is labelled "${label}" in: ${(container as Element).innerHTML ?? ""}`);
  }
  return found;
};

/** The buttons whose text is `text`. */
export const buttonsNamed = (container: ParentNode, text: string) =>
  [...container.querySelectorAll("button")].filter((button) => button.textContent?.trim() === text);

/**
 * Checks `check` until it stops throwing, letting React and timers run between tries, or fails
 * with its last error once `timeoutMs` has passed.
 */
export const waitFor = async <T,>(check: () => T, timeoutMs = 3000): Promise<T> => {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    try {
      return check();
    } catch (error) {
      if (Date.now() > deadline) {
        throw error;
      }
    }
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 10)));
  }
};
