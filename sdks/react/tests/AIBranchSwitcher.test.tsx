import { useState } from "react";
import { describe, expect, it } from "vitest";

import { AIBranchSwitcher } from "../src/index.js";
import { byLabel, click, render } from "./render.js";

const group = (container: HTMLElement) => container.querySelector<HTMLElement>('[role="group"]');

// A message with `count` versions, whose arrows show another the way a list would.
const Versions = ({ count, start }: { count: number; start: number }) => {
  const [index, setIndex] = useState(start);
  return (
    <AIBranchSwitcher
      count={count}
      index={index}
      onNext={index < count ? () => setIndex(index + 1) : undefined}
      onPrevious={index > 1 ? () => setIndex(index - 1) : undefined}
    />
  );
};

describe("AIBranchSwitcher", () => {
  it("shows which version shows, out of how many, and says so to assistive technology", () => {
    const { container } = render(<AIBranchSwitcher count={3} index={2} onNext={() => undefined} onPrevious={() => undefined} />);

    expect(group(container)?.getAttribute("aria-label")).toBe("Version 2 of 3");
    expect(container.querySelector(".str-agents__branch-switcher__position")?.textContent).toBe("2/3");
  });

  it("renders nothing while there is one version", () => {
    const { container } = render(<AIBranchSwitcher count={1} index={1} onNext={() => undefined} onPrevious={() => undefined} />);

    expect(container.innerHTML).toBe("");
  });

  it("moves through the versions, each arrow disabled at its end", () => {
    const { container } = render(<Versions count={3} start={1} />);
    expect(byLabel(container, "Previous version")).toHaveProperty("disabled", true);

    click(byLabel(container, "Next version"));
    expect(group(container)?.getAttribute("aria-label")).toBe("Version 2 of 3");
    click(byLabel(container, "Next version"));
    expect(group(container)?.getAttribute("aria-label")).toBe("Version 3 of 3");
    expect(byLabel(container, "Next version")).toHaveProperty("disabled", true);
    click(byLabel(container, "Next version"));
    expect(group(container)?.getAttribute("aria-label")).toBe("Version 3 of 3");

    click(byLabel(container, "Previous version"));
    expect(group(container)?.getAttribute("aria-label")).toBe("Version 2 of 3");
  });

  it("disables an arrow that has nothing to call, even inside the range", () => {
    const { container } = render(<AIBranchSwitcher count={3} index={2} onNext={undefined} onPrevious={undefined} />);

    expect(byLabel(container, "Previous version")).toHaveProperty("disabled", true);
    expect(byLabel(container, "Next version")).toHaveProperty("disabled", true);
  });
});
