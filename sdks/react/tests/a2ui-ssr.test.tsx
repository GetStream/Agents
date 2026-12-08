// @vitest-environment node
import { renderToString } from "react-dom/server";
import { expect, it } from "vitest";

import { createA2UIRenderer } from "../src/a2ui.js";
import { AIUIHost, AIUIView } from "../src/index.js";

// With `AIUIView`: `MessageList` reads the session with the SDK's `useStateStore`, which has no
// server snapshot, so it renders in the browser only.
it("server-renders a reply's A2UI as a placeholder, without loading the A2UI packages", () => {
  // The A2UI packages define custom elements, which a server has no `HTMLElement` for.
  expect(typeof window).toBe("undefined");
  expect(typeof HTMLElement).toBe("undefined");
  const ui = new AIUIHost({ renderers: [createA2UIRenderer()], send: () => undefined });
  const document = {
    content: '{"version":"1.0","createSurface":{"surfaceId":"s"}}',
    format: "a2ui",
    isStreaming: false,
    version: undefined,
  };
  const html = renderToString(<AIUIView document={document} host={ui} messageId="a1" />);
  expect(html).toContain("str-agents__a2ui--loading");
  // The reply's UI shows in place of its text, rather than the text until the page loads.
  expect(ui.content(document, "a1")).not.toBeNull();
});
