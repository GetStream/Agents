import { type AIMessage, previewMessage } from "@stream-io/stream-agents/chat";
import { act, fireEvent, render, screen } from "@testing-library/react-native";
import type { ReactElement } from "react";

/** The person's message. */
export const user = (id: string, text: string, fields: Partial<AIMessage> = {}) =>
  previewMessage({ id, role: "user", text, ...fields });

/** A reply of the agent's. Its text is its one text part unless `fields` gives its parts. */
export const reply = (id: string, text: string, fields: Partial<AIMessage> = {}) =>
  previewMessage({ id, role: "assistant", text, ...fields });

/** The person's question on its way, as the state shows it until it has its copy. */
export const pending = (id: string, text: string) => previewMessage({ id, role: "user", text, isPending: true });

export const layoutOf = (height: number) => ({ nativeEvent: { layout: { height, width: 400, x: 0, y: 0 } } });

// Jest's fake timers mark the functions they put in place with their clock.
const usesFakeTimers = () => "clock" in setTimeout;

/** Lets the list apply what it measured, which it does on a later tick, under fake timers too. */
export const settle = (ms = 20) =>
  act(async () => {
    if (usesFakeTimers()) await jest.advanceTimersByTimeAsync(ms);
    else await new Promise<void>((resolve) => setTimeout(resolve, ms));
  });

/**
 * Lays the list out as a device would: it renders its rows once it knows its size, and lets them be
 * touched once each one is measured. Measuring rows can bring more into the range it renders, so it
 * goes on until every row is.
 */
export const layOut = async () => {
  const list = screen.queryByTestId("ai-message-list-list");
  if (!list) return;
  act(() => {
    fireEvent(list, "layout", layoutOf(800));
  });
  for (let pass = 0; pass < 10; pass++) {
    const measured = screen.UNSAFE_root.findAll(
      (node) => typeof node.type === "string" && !!node.props.onLayout && node !== list,
    );
    act(() => {
      for (const node of measured) node.props.onLayout(layoutOf(60));
    });
    await settle();
    const waiting = screen.UNSAFE_root.findAll(
      (node) => typeof node.type === "string" && node.props.pointerEvents === "none",
    );
    if (waiting.length === 0) return;
  }
};

/** Renders `ui` and lays its list out; `rerender` lays it out again. */
export const renderList = async (ui: ReactElement) => {
  const result = render(ui);
  await layOut();
  return {
    ...result,
    rerender: async (next: ReactElement) => {
      result.rerender(next);
      await layOut();
    },
  };
};

/** Updates the conversation as the session would, and lays the list out again. */
export const update = async (apply: () => void) => {
  act(apply);
  await layOut();
};

/** React's console.error, as a fixture that keeps what it was handed: a view that throws logs it. */
export const withLoggedErrors = async (run: (logged: unknown[][]) => Promise<void>) => {
  const logged: unknown[][] = [];
  const { error } = console;
  console.error = (...args: unknown[]) => logged.push(args);
  try {
    await run(logged);
  } finally {
    console.error = error;
  }
};
