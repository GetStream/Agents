// What the generated UI layer and its renderers share. Free of React and of any renderer's
// packages, so what writes an agent's instructions on a server reads it too.
import { isRecord } from "@stream-io/stream-agents/react";
import type { AIUIHost } from "./AIUIHost.js";

/**
 * `value` without the person's secrets, such as a password they typed: each string that holds
 * one has it taken out, wherever it is, so none reaches the agent or what is kept.
 */
export const withoutSecretValues = <T>(value: T, secrets: readonly string[]): T => {
  const shown = secrets.filter((secret) => secret !== "");
  if (!shown.length) return value;
  const clean = (item: unknown): unknown => {
    if (typeof item === "string") {
      return shown.reduce((text, secret) => text.split(secret).join(""), item);
    }
    if (Array.isArray(item)) return item.map(clean);
    if (isRecord(item)) {
      return Object.fromEntries(
        Object.entries(item).map(([key, entry]) => [key, clean(entry)]),
      );
    }
    return item;
  };
  return clean(value) as T;
};

type ClickEvent = {
  /** Which button was pressed: 0 the main one, 1 the middle one, 2 the one for a menu. */
  button?: number;
  preventDefault: () => void;
  stopPropagation: () => void;
  target: EventTarget | null;
  type?: string;
};

/**
 * A click handler that opens the links of a reply's UI the way `host` allows, rather than
 * wherever they point, since the agent writes them. Give it to the element around them as its
 * capturing click and auxclick handler: of the other buttons, only the middle one opens a link,
 * and the one for a menu shows the menu.
 */
export const aiUILinkOpener = (host: AIUIHost | undefined) => (event: ClickEvent) => {
  if (event.type === "auxclick" && event.button !== 1) return;
  const link = (event.target as Element | null)?.closest?.("a[href]");
  if (!link) return;
  event.preventDefault();
  event.stopPropagation();
  host?.open(link.getAttribute("href") ?? "");
};
