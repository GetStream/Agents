import type { AIToolAuthorization } from "@stream-io/stream-agents/chat";
import { describe, expect, it } from "vitest";

import { ToolAuthorizationCard } from "../src/index.js";
import { buttonsNamed, click, render } from "./render.js";

const signIn = (fields: Partial<AIToolAuthorization> = {}): AIToolAuthorization => ({
  id: "call-2",
  title: "Connect Linear",
  providerName: "Linear",
  message: "Linear needs you to sign in before the agent files the issue.",
  url: "https://router.example.com/launch/abc",
  connectTitle: undefined,
  declineTitle: undefined,
  status: undefined,
  isSending: false,
  failed: false,
  canRetry: false,
  ...fields,
});

describe("ToolAuthorizationCard", () => {
  it("asks the person to connect, or not now", () => {
    const answers: string[] = [];
    const { container } = render(
      <ToolAuthorizationCard authorization={signIn()} onConnect={() => answers.push("connect")} onDecline={() => answers.push("decline")} />,
    );

    expect(container.querySelector(".str-agents__tool-approval-card__title")?.textContent).toBe("Connect Linear");
    click(buttonsNamed(container, "Connect")[0]!);
    click(buttonsNamed(container, "Not now")[0]!);
    expect(answers).toEqual(["connect", "decline"]);
  });

  it("uses the router's own button titles", () => {
    const { container } = render(
      <ToolAuthorizationCard authorization={signIn({ connectTitle: "Sign in", declineTitle: "Skip" })} onConnect={() => undefined} onDecline={() => undefined} />,
    );

    expect([...container.querySelectorAll("button")].map((button) => button.textContent)).toEqual(["Sign in", "Skip"]);
  });

  it("can't connect before the reply names the page to sign in at", () => {
    const { container } = render(<ToolAuthorizationCard authorization={signIn({ url: undefined })} onConnect={() => undefined} onDecline={() => undefined} />);

    expect(buttonsNamed(container, "Connect")[0]).toHaveProperty("disabled", true);
    expect(buttonsNamed(container, "Not now")[0]).toHaveProperty("disabled", false);
  });

  it("says it is connecting while the answer is on its way, and when the sign-in couldn't open", () => {
    const { container, rerender } = render(<ToolAuthorizationCard authorization={signIn({ isSending: true })} onConnect={() => undefined} onDecline={() => undefined} />);
    expect(buttonsNamed(container, "Connecting…")[0]).toHaveProperty("disabled", true);
    expect(buttonsNamed(container, "Not now")[0]).toHaveProperty("disabled", true);

    rerender(<ToolAuthorizationCard authorization={signIn({ failed: true })} onConnect={() => undefined} onDecline={() => undefined} />);
    expect(container.querySelector('[role="alert"]')?.textContent).toBe("The sign-in couldn't be opened. Try again.");
    expect(buttonsNamed(container, "Connect")[0]).toHaveProperty("disabled", false);
  });

  it.each([
    ["connected", "Connected to Linear"],
    ["declined", "Not connected"],
    ["failed", "The sign-in didn't complete."],
    ["expired", "This sign-in has expired."],
    ["revoked", "The sign-in didn't complete."],
  ])("says how a %s sign-in ended, without buttons", (status, outcome) => {
    const { container } = render(<ToolAuthorizationCard authorization={signIn({ status })} onConnect={() => undefined} onDecline={() => undefined} />);

    expect(container.querySelector('[role="status"]')?.textContent).toBe(outcome);
    expect(container.querySelectorAll("button")).toHaveLength(0);
  });

  it("names the account by the card's title when the router gives no provider name", () => {
    const { container } = render(
      <ToolAuthorizationCard authorization={signIn({ providerName: undefined, title: "GitHub", status: "connected" })} onConnect={() => undefined} onDecline={() => undefined} />,
    );

    expect(container.querySelector('[role="status"]')?.textContent).toBe("Connected to GitHub");
  });
});
