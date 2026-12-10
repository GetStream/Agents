// @vitest-environment happy-dom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { useChatScreen, type ChatScreenDeps } from "../src/chatScreen";
import { ChatView } from "../src/ChatView";
import { ChatScreenContext } from "../src/tripComponents";
import { EARLIER, FakeChannel, router, settle, until, type Message } from "./fakes";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

/** The pages a test mounted, unmounted after it. */
const pages: { root: Root; container: HTMLElement }[] = [];

afterEach(() => {
  for (const { root, container } of pages.splice(0)) {
    act(() => root.unmount());
    container.remove();
  }
});

/** The conversation `sessionId` names, or a new one, on screen as the app's pane shows it. */
function show(sessionId: string | undefined, deps: ChatScreenDeps): HTMLElement {
  function Pane() {
    const screen = useChatScreen({ sessionId, deps, onStarted: () => undefined });
    return screen ? (
      <ChatScreenContext value={screen}>
        <ChatView screen={screen} />
      </ChatScreenContext>
    ) : null;
  }
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  pages.push({ root, container });
  act(() => root.render(<Pane />));
  return container;
}

/**
 * Waits for `find` to find something, through React's updates, failing the test after three
 * seconds: a reply's first card loads its format's runtime.
 */
async function found<T>(find: () => T | null | undefined): Promise<T> {
  const deadline = Date.now() + 3000;
  for (;;) {
    const value = find();
    if (value) return value;
    if (Date.now() > deadline) throw new Error("timed out waiting");
    await act(settle);
  }
}

const click = (element: Element) =>
  act(() => {
    element.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
  });

/** Types into the composer as a person would: through the native setter, then an `input` event. */
function write(page: HTMLElement, value: string) {
  const input = page.querySelector("textarea")!;
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")?.set?.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}

const byLabel = (page: HTMLElement, label: string) => page.querySelector<HTMLElement>(`[aria-label="${label}"]`);

const byText = (page: HTMLElement, selector: string, text: string) =>
  [...page.querySelectorAll<HTMLElement>(selector)].find((element) => element.textContent?.trim() === text);

/** What the failure pill over the composer says, or undefined while there is none. */
const pill = (page: HTMLElement) => page.querySelector(".failure-pill")?.textContent ?? undefined;

describe("ChatView", () => {
  it("opens a new conversation's session while its first question is written", async () => {
    const { deps, asked } = router();
    const page = show(undefined, deps);
    await settle();
    expect(asked).toEqual([]);

    write(page, "Remind me");

    await until(() => asked.length === 1);
    expect(asked).toEqual([undefined]);
  });

  it("asks with more time to reason once Think harder is picked", async () => {
    const { deps, sessions, open } = router();
    const page = show(undefined, deps);
    open();

    click(byLabel(page, "Add attachments")!);
    click(await found(() => byText(page, '[role="menuitemradio"] .str-agents__chat-options__item-title', "Think harder")));
    write(page, "Plan a weekend in Lisbon");
    click(byLabel(page, "Send")!);

    await until(() => sessions[0]?.asked.length === 1);
    expect(sessions[0]?.asked[0]?.text).toBe("Plan a weekend in Lisbon");
    expect(sessions[0]?.asked[0]?.options.reasoningEffort).toBe("high");
  });

  it("asks what the person did in a reply's card, and refuses another while Juno answers", async () => {
    const { deps, sessions, open } = router(new FakeChannel([...EARLIER, CARD]));
    const page = show("session-1", deps);
    open();

    click(await found(() => byText(page, "button", "Book a table")));
    await until(() => sessions[0]?.asked.length === 1);
    expect(sessions[0]?.asked[0]?.text).toBe("Book a table");
    expect(sessions[0]?.asked[0]?.options.uiAction).toMatchObject({ format: "a2ui", message_id: "r2", name: "book" });

    // No reply has come, so Juno is still answering.
    click(byText(page, "button", "Book a table")!);
    await found(() => pill(page));
    expect(pill(page)).toContain("wasn't sent: Juno is still answering");
    await settle();
    expect(sessions[0]?.asked).toHaveLength(1);
  });

  it("says once why a new conversation's session would not open, and not again beside a question that failed for it", async () => {
    const { deps, sessions, open } = router();
    let refuse = true;
    const flaky: ChatScreenDeps = {
      ...deps,
      open: async (sessionId) => (refuse ? Promise.reject(new Error("the router refused the socket")) : deps.open(sessionId)),
    };
    const page = show(undefined, flaky);
    open();

    write(page, "Remind me");
    expect(await found(() => pill(page))).toContain("refused the socket");

    // The question says why it failed, with Retry: the pill does not say it a second time.
    write(page, "Remind me to call mum");
    click(byLabel(page, "Send")!);
    const alert = await found(() => page.querySelector('[role="alert"]'));
    expect(alert.textContent).toContain("refused the socket");
    expect(pill(page)).toBeUndefined();

    refuse = false;
    click(byText(page, "button", "Retry")!);
    await until(() => sessions[0]?.asked.length === 1);
    await act(settle);

    expect(page.querySelector('[role="alert"]')).toBeNull();
    expect(pill(page)).toBeUndefined();
  });

  it("lets go of why the session would not open once writing more opens one", async () => {
    const { deps, sessions, open } = router();
    let refuse = true;
    const flaky: ChatScreenDeps = {
      ...deps,
      open: async (sessionId) => (refuse ? Promise.reject(new Error("the router refused the socket")) : deps.open(sessionId)),
    };
    const page = show(undefined, flaky);
    open();

    write(page, "Remind me");
    expect(await found(() => pill(page))).toContain("refused the socket");

    refuse = false;
    write(page, "Remind me to");
    await until(() => sessions.length === 1);
    await found(() => pill(page) === undefined);

    expect(sessions[0]?.asked).toEqual([]);
  });
});

/** A reply whose card offers a table to book, in A2UI. */
const CARD: Message = {
  id: "r2",
  text: "",
  // Written by the agent, as the session names it: only its own reply shows UI.
  user: { id: "juno" },
  custom: {
    ai_generated: true,
    ai_ui: {
      format: "a2ui",
      version: "1.0",
      status: "complete",
      content: [
        { createSurface: { dataModel: {}, surfaceId: "s" } },
        {
          updateComponents: {
            components: [
              { children: ["book"], component: "Column", id: "root" },
              { action: { event: { context: {}, name: "book" } }, child: "book_label", component: "Button", id: "book" },
              { component: "Text", id: "book_label", text: "Book a table" },
            ],
            surfaceId: "s",
          },
        },
      ]
        .map((message) => JSON.stringify({ version: "1.0", ...message }))
        .join("\n"),
    },
  },
};
