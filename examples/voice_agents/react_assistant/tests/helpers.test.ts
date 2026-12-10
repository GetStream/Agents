import { defaultAgentStrings } from "@stream-io/stream-agents-react";
import { troubleText } from "@stream-io/stream-agents-react/voice";
import { describe, expect, it } from "vitest";

import { isoDay, parseDay } from "../src/dates";
import { daySections, dayTitle } from "../src/sections";
import { JUNO_STRINGS } from "../src/strings";

describe("Juno's words in Stream's views", () => {
  const strings = { ...defaultAgentStrings, ...JUNO_STRINGS };

  it("names the part of Juno that failed on a call, in words the person needs", () => {
    expect(troubleText("stt", strings)).toBe("Juno can't hear you right now: speech recognition isn't working.");
    expect(troubleText("tts", strings)).toContain("Juno can't speak");
    expect(troubleText("sts", strings)).toBe(troubleText("llm", strings));
    expect(troubleText("llm", strings)).toContain("Juno can't answer");
    expect(troubleText("", strings)).toBe("Something went wrong on Juno's side.");
  });
});

describe("days", () => {
  it("reads a day the model names, and refuses one that is not a real date", () => {
    expect(isoDay(parseDay("2026-10-16")!)).toBe("2026-10-16");
    expect(parseDay("2026-02-30")).toBeUndefined();
    expect(parseDay("tomorrow")).toBeUndefined();
  });

  it("titles a conversation's day as Today, Yesterday, This week, or its month", () => {
    const now = new Date(2026, 10, 2, 15);
    expect(dayTitle(new Date(2026, 10, 2, 9), now)).toBe("Today");
    expect(dayTitle(new Date(2026, 10, 1, 23), now)).toBe("Yesterday");
    expect(dayTitle(new Date(2026, 9, 29), now)).toBe("This week");
    expect(dayTitle(new Date(2026, 8, 3), now)).toContain("2026");
  });

  it("groups conversations by day in the list's order, a day twice when the order says so", () => {
    const now = new Date(2026, 10, 2, 15);
    const items = [new Date(2026, 10, 2), new Date(2026, 10, 1), new Date(2026, 10, 2)];

    expect(daySections(items, (each) => each, now).map((day) => [day.title, day.items.length])).toEqual([
      ["Today", 1],
      ["Yesterday", 1],
      ["Today", 1],
    ]);
  });
});
