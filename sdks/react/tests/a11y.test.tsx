import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { AgentSessionState, previewMessage } from "@stream-io/stream-agents/chat";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from "vitest";

import {
  AgentSessionView,
  AIReplyActionsView,
  AITypingIndicatorView,
  defaultAgentStrings,
  MessageComposer,
  MessageComposerState,
  SuggestionsView,
  thinkHarderChatOption,
} from "../src/index.js";
import { installFakeSpeechRecognition, uninstallFakeSpeechRecognition } from "./fakeSpeechRecognition.js";
import { approval, toolCall } from "./fixtures.js";
import { byLabel, click, keyDown, render } from "./render.js";

// No axe in this package: these check what its rules would on what the views render, styled by
// the package's stylesheet, which hides what is folded away.

const STYLES = join(process.cwd(), "src/styles");
const stylesheet = document.createElement("style");
stylesheet.textContent = readdirSync(STYLES)
  .filter((file) => file.endsWith(".css"))
  .sort()
  .map((file) => readFileSync(join(STYLES, file), "utf8"))
  .join("\n");

const hiddenFromAssistiveTechnology = (element: Element) => !!element.closest('[aria-hidden="true"]');

// Neither focusable nor read: hidden by the stylesheet, such as folded reasoning.
const hiddenByStyle = (element: Element) => {
  for (let node: Element | null = element; node; node = node.parentElement) {
    if (getComputedStyle(node).display === "none") {
      return true;
    }
  }
  return getComputedStyle(element).visibility === "hidden";
};

const textOf = (element: Element): string =>
  [...element.childNodes]
    .map((node) => {
      if (node.nodeType === Node.TEXT_NODE) {
        return node.textContent ?? "";
      }
      if (!(node instanceof Element) || node.getAttribute("aria-hidden") === "true") {
        return "";
      }
      return node instanceof HTMLImageElement ? node.alt : node.getAttribute("aria-label") ?? textOf(node);
    })
    .join("")
    .trim();

/** The name assistive technology reads for `element`, as far as these views give names. */
const accessibleName = (element: Element): string => {
  const labelledBy = element.getAttribute("aria-labelledby");
  if (labelledBy) {
    return labelledBy
      .split(/\s+/)
      .map((id) => document.getElementById(id)?.textContent?.trim() ?? "")
      .join(" ")
      .trim();
  }
  const label = element.getAttribute("aria-label")?.trim();
  if (label) {
    return label;
  }
  if (element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement) {
    return (element.id && document.querySelector(`label[for="${CSS.escape(element.id)}"]`)?.textContent?.trim()) || element.title.trim();
  }
  if (element instanceof HTMLImageElement) {
    return element.alt.trim();
  }
  return textOf(element) || element.getAttribute("title")?.trim() || "";
};

/** What would fail axe's naming, id and ARIA reference rules in `container`. */
const problemsIn = (container: HTMLElement): string[] => {
  const problems: string[] = [];
  const named = 'button, a[href], textarea, select, input:not([type="hidden"]), [role="img"], img, [role="menu"], [role="menuitem"], [role="menuitemradio"], [role="toolbar"], audio, video';
  for (const element of container.querySelectorAll(named)) {
    if (hiddenFromAssistiveTechnology(element)) {
      continue;
    }
    if (!accessibleName(element)) {
      problems.push(`unnamed ${element.outerHTML.slice(0, 120)}`);
    }
  }
  const ids = [...container.querySelectorAll("[id]")].map((element) => element.id);
  for (const id of new Set(ids.filter((id, index) => ids.indexOf(id) !== index))) {
    problems.push(`duplicate id ${id}`);
  }
  for (const element of container.querySelectorAll("[aria-controls], [aria-labelledby], [aria-describedby]")) {
    for (const attribute of ["aria-controls", "aria-labelledby", "aria-describedby"]) {
      for (const id of element.getAttribute(attribute)?.split(/\s+/).filter(Boolean) ?? []) {
        if (!document.getElementById(id)) {
          problems.push(`${attribute} names missing #${id}`);
        }
      }
    }
  }
  for (const element of container.querySelectorAll('[aria-hidden="true"] :is(a[href], button, textarea, input, [tabindex]:not([tabindex="-1"]))')) {
    if (!(element as HTMLButtonElement).disabled && (element as HTMLElement).tabIndex >= 0 && !hiddenByStyle(element)) {
      problems.push(`focusable inside aria-hidden ${element.outerHTML.slice(0, 120)}`);
    }
  }
  return problems;
};

const conversation = () =>
  AgentSessionState.preview({
    reply: null,
    messages: [
      previewMessage({
        id: "q1",
        role: "user",
        text: "What is the weather in Ohrid, and book me a table?",
        attachments: [{ kind: "image", url: "https://cdn.example.com/lake.png", name: "lake.png", size: undefined, mimeType: "image/png", extraData: {} }],
      }),
      previewMessage({
        id: "r1",
        role: "assistant",
        text: "It is **sunny**, see [the forecast](https://example.com/ohrid).",
        parts: [
          { type: "reasoning", id: "r1", text: "Check the [forecast](https://example.com) first.", summary: "Checked the forecast", isStreaming: false, durationMs: 3_000 },
          { type: "tool", call: toolCall({ id: "c1", status: "completed", durationMs: 420, title: "Checking the weather" }) },
          { type: "tool", call: toolCall({ id: "c2", status: "awaiting_approval", title: "Booking a table", approval: approval({ title: "Book a table?" }) }) },
          {
            type: "tool",
            call: toolCall({
              id: "c3",
              status: "awaiting_authorization",
              title: "Filing an issue",
              authorization: {
                id: "c3",
                title: "Connect Linear",
                providerName: "Linear",
                message: "Sign in to Linear.",
                url: "https://router.example.com/launch/abc",
                connectTitle: undefined,
                declineTitle: undefined,
                status: undefined,
                isSending: false,
                failed: false,
                canRetry: false,
              },
            }),
          },
          { type: "text", text: "It is **sunny**, see [the forecast](https://example.com/ohrid).\n\n```ts\nconst sky = 'clear';\n```" },
          { type: "source", id: "s1", title: "Forecast", url: "https://example.com/ohrid", citation: undefined },
        ],
      }),
    ],
  });

describe("accessibility", () => {
  beforeAll(() => {
    document.head.append(stylesheet);
  });
  afterAll(() => {
    stylesheet.remove();
  });
  beforeEach(() => {
    installFakeSpeechRecognition();
  });
  afterEach(() => {
    uninstallFakeSpeechRecognition();
  });

  it("names everything a person can use in a conversation with reasoning, tool calls, an approval, a sign-in and reply actions", () => {
    const { container } = render(<AgentSessionView actions={["rate"]} componentFactory={{ ReplyActions: AIReplyActionsView }} state={conversation()} />);

    expect(byLabel(container, "Reply actions")).toBeDefined();
    expect(container.textContent).toContain("Book a table?");
    expect(container.textContent).toContain("Connect Linear");
    expect(byLabel(container, "Start dictation")).toBeDefined();
    expect(problemsIn(container)).toEqual([]);
  });

  it("keeps naming everything once the reasoning is opened and the composer's menu is open", () => {
    const composer = new MessageComposerState({ chatOptions: [thinkHarderChatOption(defaultAgentStrings)] });
    const { container } = render(
      <>
        <AgentSessionView state={conversation()} />
        <MessageComposer composerState={composer} state={AgentSessionState.preview({ messages: [], reply: null })} />
      </>,
    );
    click(container.querySelector(".str-agents__reasoning__header")!);
    click([...container.querySelectorAll('[aria-label="Add attachments"]')].at(-1)!);

    expect(container.querySelector('[role="menu"]')).not.toBeNull();
    expect(problemsIn(container)).toEqual([]);
  });

  it("names the starters and the typing indicator, which speaks politely", () => {
    const { container } = render(
      <>
        <SuggestionsView onSuggestionTap={() => undefined} suggestions={["Plan my day", "Summarise my inbox"]} />
        <AITypingIndicatorView text="Working on your calendar" />
      </>,
    );
    const status = container.querySelector('[role="status"]');

    expect(status?.getAttribute("aria-live")).toBe("polite");
    expect(status?.textContent).toBe("Working on your calendar");
    expect(problemsIn(container)).toEqual([]);
  });

  it("makes the add attachments button the one keyboard stop for photos, the file input out of the tab order", () => {
    const { container } = render(<MessageComposer state={AgentSessionState.preview({ messages: [], reply: null })} />);
    const fileInput = container.querySelector<HTMLInputElement>('input[type="file"]')!;
    const button = byLabel(container, "Add attachments");

    expect(fileInput.tabIndex).toBe(-1);
    expect(fileInput.getAttribute("aria-hidden")).toBe("true");
    expect(button.tagName).toBe("BUTTON");
    expect(button.tabIndex).toBe(0);
    expect(byLabel(container, "Send").getAttribute("type")).toBe("submit");
  });

  it("tells assistive technology the add attachments button opens a menu only when it does", () => {
    const state = AgentSessionState.preview({ messages: [], reply: null });
    const { container: plain } = render(<MessageComposer state={state} />);
    const { container: withOptions } = render(<MessageComposer chatOptions={[thinkHarderChatOption(defaultAgentStrings)]} state={state} />);

    expect(byLabel(plain, "Add attachments").hasAttribute("aria-haspopup")).toBe(false);
    expect(byLabel(withOptions, "Add attachments").getAttribute("aria-haspopup")).toBe("menu");
  });

  it("returns focus to the add attachments button when the menu closes with Escape", () => {
    const { container } = render(<MessageComposer chatOptions={[thinkHarderChatOption(defaultAgentStrings)]} state={AgentSessionState.preview({ messages: [], reply: null })} />);
    const button = byLabel(container, "Add attachments");
    // A keyboard user: the button has focus as Enter presses it.
    button.focus();
    click(button);
    expect(container.querySelector('[role="menu"]')?.contains(document.activeElement)).toBe(true);

    keyDown(document.activeElement!, { key: "Escape" });
    expect(container.querySelector('[role="menu"]')).toBeNull();
    expect(document.activeElement).toBe(button);
  });

  it("returns focus to the add attachments button once a way to ask is picked from the menu", () => {
    const { container } = render(<MessageComposer chatOptions={[thinkHarderChatOption(defaultAgentStrings)]} state={AgentSessionState.preview({ messages: [], reply: null })} />);
    const button = byLabel(container, "Add attachments");
    button.focus();
    click(button);

    click(container.querySelector('[role="menuitemradio"]')!);
    expect(container.querySelector('[role="menu"]')).toBeNull();
    expect(document.activeElement).toBe(button);
  });
});
