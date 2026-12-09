import { describe, expect, it } from "vitest";

import { ToolApprovalCard } from "../src/index.js";
import { approval } from "./fixtures.js";
import { buttonsNamed, click, render } from "./render.js";

const lines = (container: HTMLElement) =>
  [...container.querySelectorAll(".str-agents__tool-approval-card__message")].map((line) => line.textContent);

describe("ToolApprovalCard", () => {
  it("asks with the reason as a sentence, then what allowing it shares", () => {
    const { container } = render(
      <ToolApprovalCard
        approval={approval({ title: "Share your location?", reason: "  to check the local weather ", message: "Only your city is shared." })}
        onDecide={() => undefined}
      />,
    );

    expect(container.querySelector(".str-agents__tool-approval-card__title")?.textContent).toBe("Share your location?");
    expect(lines(container)).toEqual(["To check the local weather.", "Only your city is shared."]);
  });

  it("keeps a reason that already ends a sentence as it is", () => {
    const { container } = render(<ToolApprovalCard approval={approval({ reason: "Is it raining?", message: "" })} onDecide={() => undefined} />);

    expect(lines(container)).toEqual(["Is it raining?"]);
  });

  it("answers with the agent's own button titles, else Allow and Don't Allow", () => {
    const decisions: boolean[] = [];
    const { container, rerender } = render(
      <ToolApprovalCard approval={approval({ allowTitle: "Share" })} onDecide={(allowed) => decisions.push(allowed)} />,
    );
    click(buttonsNamed(container, "Share")[0]!);
    click(buttonsNamed(container, "Don't Allow")[0]!);

    rerender(<ToolApprovalCard approval={approval({ declineTitle: "Keep private" })} onDecide={(allowed) => decisions.push(allowed)} />);
    click(buttonsNamed(container, "Allow")[0]!);
    click(buttonsNamed(container, "Keep private")[0]!);

    expect(decisions).toEqual([true, false, true, false]);
  });

  it("waits while the answer is on its way, and says when it could not be sent, letting the person answer again", () => {
    const decisions: boolean[] = [];
    const { container, rerender } = render(<ToolApprovalCard approval={approval({ isSending: true })} onDecide={(allowed) => decisions.push(allowed)} />);
    expect(buttonsNamed(container, "Allow")[0]).toHaveProperty("disabled", true);
    expect(buttonsNamed(container, "Don't Allow")[0]).toHaveProperty("disabled", true);
    expect(container.firstElementChild?.getAttribute("aria-busy")).toBe("true");
    click(buttonsNamed(container, "Allow")[0]!);
    expect(decisions).toEqual([]);

    rerender(<ToolApprovalCard approval={approval({ failed: true })} onDecide={(allowed) => decisions.push(allowed)} />);
    expect(container.querySelector('[role="alert"]')?.textContent).toBe("Your answer couldn't be sent. Try again.");
    click(buttonsNamed(container, "Allow")[0]!);
    expect(decisions).toEqual([true]);
  });
});
