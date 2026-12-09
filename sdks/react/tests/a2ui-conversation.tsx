// What the A2UI and OpenUI tests share: a conversation shown with `MessageList`, as an app shows
// one, and ways to find what a person finds in it.
import { AgentSessionState, type AIMessage, previewMessage } from "@stream-io/stream-agents/chat";

import { type AIUIHost, MessageList } from "../src/index.js";

export const question = previewMessage({ id: "u1", role: "user", text: "Plan a weekend in Ohrid" });

/** The agent's reply `a1`, with UI written in `format`: finished unless it `isStreaming`. */
export const replyWithUI = (
  format: string,
  content: string,
  {
    isStreaming = false,
    text = "A weekend in Ohrid.",
    version,
  }: { isStreaming?: boolean; text?: string; version?: string | undefined } = {},
): AIMessage =>
  previewMessage({
    id: "a1",
    role: "assistant",
    text,
    isGenerating: isStreaming,
    parts: [
      ...(text ? [{ type: "text", text } as const] : []),
      { type: "ui", format, content, isStreaming, version },
    ],
  });

/** The conversation of `messages`, its replies' UI shown by `ui`. */
export const conversation = (messages: AIMessage[], ui: AIUIHost) => (
  <MessageList state={AgentSessionState.preview({ messages, reply: null })} ui={ui} />
);

/** What a screen reader calls `element`: its label, else what it says. */
export const nameOf = (element: Element): string => {
  const labelledBy = element.getAttribute("aria-labelledby");
  if (labelledBy) {
    return labelledBy
      .split(" ")
      .map((id) => document.getElementById(id)?.textContent ?? "")
      .join(" ")
      .trim();
  }
  const label = element.getAttribute("aria-label");
  if (label) return label;
  if (element.tagName === "IMG") return element.getAttribute("alt") ?? "";
  if (element.id) {
    const labels = document.querySelectorAll(`label[for="${CSS.escape(element.id)}"]`);
    if (labels.length) return [...labels].map((found) => found.textContent ?? "").join(" ").trim();
  }
  const around = element.closest("label");
  if (around && around !== element) return (around.textContent ?? "").trim();
  return (element.textContent ?? "").trim();
};

const ROLES: Record<string, string> = {
  button: 'button, [role="button"]',
  checkbox: 'input[type="checkbox"], [role="checkbox"]',
  group: '[role="group"], fieldset',
  heading: "h1, h2, h3, h4, h5, h6",
  img: '[role="img"], img[alt]:not([alt=""])',
  link: "a[href]",
  radiogroup: '[role="radiogroup"]',
  searchbox: 'input[type="search"]',
  tab: '[role="tab"]',
  textbox: 'input:not([type]), input[type="text"], input[type="email"], textarea',
};

/** The elements of `role` in `within` that `name` names: a string they are called, or a pattern. */
export const allByRole = (role: keyof typeof ROLES, name?: string | RegExp, within: ParentNode = document) =>
  [...within.querySelectorAll(ROLES[role] ?? role)].filter(
    (element) =>
      name === undefined || (typeof name === "string" ? nameOf(element) === name : name.test(nameOf(element))),
  ) as HTMLElement[];

/** The one element of `role` that `name` names, or undefined. */
export const queryByRole = (role: keyof typeof ROLES, name?: string | RegExp, within: ParentNode = document) =>
  allByRole(role, name, within)[0];

/** The element of `role` that `name` names; throws when there is none. */
export const byRole = (role: keyof typeof ROLES, name?: string | RegExp, within: ParentNode = document) => {
  const found = queryByRole(role, name, within);
  if (!found) throw new Error(`No ${role} called ${String(name)} in: ${(within as Element).innerHTML ?? document.body.innerHTML}`);
  return found;
};

/** The innermost elements whose own text is `text`. */
export const allByText = (text: string, within: ParentNode = document) =>
  [...within.querySelectorAll("*")].filter(
    (element) =>
      element.textContent?.trim() === text &&
      ![...element.children].some((child) => child.textContent?.trim() === text),
  ) as HTMLElement[];

/** The innermost element whose own text is `text`; throws when there is none. */
export const byText = (text: string, within: ParentNode = document) => {
  const found = allByText(text, within)[0];
  if (!found) throw new Error(`No "${text}" in: ${document.body.innerHTML}`);
  return found;
};

/** The elements of a test id. */
export const allByTestId = (id: string) => [...document.querySelectorAll<HTMLElement>(`[data-testid="${id}"]`)];

/** What the page says, its words joined. */
export const pageText = () => document.body.textContent ?? "";

/** The control a `<label>` saying `text` labels, or one whose `aria-label` is `text`. */
export const byLabelText = (text: string): HTMLElement => {
  for (const label of document.querySelectorAll("label")) {
    if (label.textContent?.trim() !== text) continue;
    const control = label.htmlFor
      ? document.getElementById(label.htmlFor)
      : label.querySelector<HTMLElement>("input, textarea");
    if (control) return control;
  }
  const named = document.querySelector<HTMLElement>(`[aria-label="${CSS.escape(text)}"]`);
  if (named) return named;
  throw new Error(`Nothing is labelled "${text}" in: ${document.body.innerHTML}`);
};

/** What `element`'s `aria-describedby` says. */
export const descriptionOf = (element: Element) =>
  (element.getAttribute("aria-describedby") ?? "")
    .split(" ")
    .map((id) => (id ? (document.getElementById(id)?.textContent ?? "") : ""))
    .join(" ")
    .trim();
