import type { AIToolCall } from "@stream-io/stream-agents/chat";
import { act } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AIToolCallView, ToolCallsPanel } from "../src/index.js";
import { approval, toolCall } from "./fixtures.js";
import { buttonsNamed, click, render } from "./render.js";

const detailOf = (container: HTMLElement) => container.querySelector(".str-agents__tool-call__detail")?.textContent;
const durationOf = (container: HTMLElement) => container.querySelector(".str-agents__tool-call__duration")?.textContent;

describe("AIToolCallView", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("names the call by its title", () => {
    const { container } = render(<AIToolCallView part={toolCall({ title: "Checking the weather" })} />);

    expect(container.querySelector(".str-agents__tool-call__title")?.textContent).toBe("Checking the weather");
  });

  it.each([
    ["awaiting_approval", "Waiting for approval"],
    ["awaiting_authorization", "Waiting for you to sign in"],
    ["failed", "Didn't complete"],
    ["cancelled", "Cancelled"],
  ] as const)("says what a %s call is waiting for or how it ended", (status, detail) => {
    const { container } = render(<AIToolCallView part={toolCall({ status })} />);

    expect(detailOf(container)).toBe(detail);
    expect(container.firstElementChild?.classList.contains(`str-agents__tool-call--${status}`)).toBe(true);
  });

  it("says nothing under a running or completed call without a detail of its own", () => {
    const { container, rerender } = render(<AIToolCallView part={toolCall({ status: "running" })} />);
    expect(detailOf(container)).toBeUndefined();

    rerender(<AIToolCallView part={toolCall({ status: "completed" })} />);
    expect(detailOf(container)).toBeUndefined();
  });

  it("prefers the call's own detail, and says a declined call was declined", () => {
    const { container, rerender } = render(<AIToolCallView part={toolCall({ status: "failed", detail: "No network" })} />);
    expect(detailOf(container)).toBe("No network");

    rerender(<AIToolCallView part={toolCall({ status: "cancelled", approval: approval({ decision: "declined" }) })} />);
    expect(detailOf(container)).toBe("Declined");
  });

  it("reads a status it does not know as still running", () => {
    const { container } = render(<AIToolCallView part={toolCall({ status: "queued" as AIToolCall["status"] })} />);

    expect(container.firstElementChild?.classList.contains("str-agents__tool-call--running")).toBe(true);
    expect(container.querySelector(".str-agents__tool-call__icon--spinning")).not.toBeNull();
  });

  it("shows how long a finished call took, in tenths below a second", () => {
    const { container, rerender } = render(<AIToolCallView part={toolCall({ status: "completed", durationMs: 420 })} />);
    expect(durationOf(container)).toBe("0.4s");

    rerender(<AIToolCallView part={toolCall({ status: "completed", durationMs: 65_000 })} />);
    expect(durationOf(container)).toBe("1m 5s");
  });

  it("ticks while a call runs, and shows no time while it waits for the person", () => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    const { container, rerender } = render(<AIToolCallView part={toolCall({ status: "running", startedAt })} />);
    expect(durationOf(container)).toBe("0s");

    act(() => vi.advanceTimersByTime(3_000));
    expect(durationOf(container)).toBe("3s");

    rerender(<AIToolCallView part={toolCall({ status: "awaiting_approval", startedAt, durationMs: 3_000 })} />);
    expect(durationOf(container)).toBeUndefined();
  });

  it("stops ticking once the call is done, at the time it took", () => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    const { container, rerender } = render(<AIToolCallView part={toolCall({ status: "running", startedAt })} />);
    act(() => vi.advanceTimersByTime(2_000));

    rerender(<AIToolCallView part={toolCall({ status: "completed", startedAt, durationMs: 2_000 })} />);
    act(() => vi.advanceTimersByTime(5_000));
    expect(durationOf(container)).toBe("2s");
  });
});

describe("ToolCallsPanel", () => {
  const expired = toolCall({
    id: "call-2",
    title: "Connect Linear",
    status: "failed",
    authorization: {
      id: "call-2",
      title: "Connect Linear",
      providerName: "Linear",
      message: "",
      url: undefined,
      connectTitle: undefined,
      declineTitle: undefined,
      status: "expired",
      isSending: false,
      failed: false,
      canRetry: true,
    },
  });

  it("shows a row per call, and offers to try again a sign-in that expired", () => {
    const retried: string[] = [];
    const { container } = render(<ToolCallsPanel onRetryAuthorization={(call) => retried.push(call.id)} toolCalls={[toolCall(), expired]} />);

    expect(container.querySelectorAll(".str-agents__tool-calls__row")).toHaveLength(2);
    const [tryAgain] = buttonsNamed(container, "Try again");
    click(tryAgain!);
    expect(retried).toEqual(["call-2"]);
  });

  it("keeps a sign-in to retry while the rows are hidden, and renders nothing with nothing to show", () => {
    const { container, rerender } = render(<ToolCallsPanel onRetryAuthorization={() => undefined} showToolCalls={false} toolCalls={[toolCall(), expired]} />);
    expect([...container.querySelectorAll(".str-agents__tool-call__title")].map((title) => title.textContent)).toEqual(["Connect Linear"]);

    rerender(<ToolCallsPanel showToolCalls={false} toolCalls={[toolCall()]} />);
    expect(container.innerHTML).toBe("");
  });

  it("offers no retry without a way to retry", () => {
    const { container } = render(<ToolCallsPanel toolCalls={[expired]} />);

    expect(buttonsNamed(container, "Try again")).toHaveLength(0);
  });
});
