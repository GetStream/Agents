// @vitest-environment node
import { describe, expect, it } from "vitest";

import { defaultAgentStrings } from "../src/strings.js";
import { phaseLabel, troubleText, visualizationState } from "../src/voice/presence.js";

describe("the phase in words", () => {
  it("says what skills are working on, in words, and moves the visual as thinking", () => {
    const working = { kind: "working", skills: ["trip_planning", "recall"] } as const;

    expect(phaseLabel(working, defaultAgentStrings)).toBe("Working on trip planning and recall");
    expect(phaseLabel({ kind: "ready" }, defaultAgentStrings)).toBe("Ready");
    expect(visualizationState(working)).toBe("thinking");
    expect(visualizationState({ kind: "ready" })).toBe("idle");
  });

  it("names no phase while there is no call, and connects while one is joined", () => {
    expect(phaseLabel({ kind: "idle" }, defaultAgentStrings)).toBe("");
    expect(phaseLabel({ kind: "failed" }, defaultAgentStrings)).toBe("");
    expect(phaseLabel({ kind: "connecting" }, defaultAgentStrings)).toBe("Connecting");
    expect(visualizationState({ kind: "connecting" })).toBe("connecting");
    expect(visualizationState({ kind: "failed" })).toBe("idle");
  });

  it("names the part of the agent that failed, in words the person needs", () => {
    expect(troubleText("stt", defaultAgentStrings)).toContain("can't hear you");
    expect(troubleText("tts", defaultAgentStrings)).toContain("can't speak");
    expect(troubleText("sts", defaultAgentStrings)).toBe(troubleText("llm", defaultAgentStrings));
    expect(troubleText("", defaultAgentStrings)).toBe("Something went wrong on the agent's side.");
  });
});

