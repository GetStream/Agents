import { describe, expect, it } from "vitest";

import { AI_UI_ACTION_MAX_BYTES, type AIUIAction, aiUIActionJSON, aiUIActionProblem } from "../src/index.js";

const action: AIUIAction = { format: "a2ui", label: "Update the plan", messageId: "reply-1", name: "update_plan", payload: { pace: "relaxed" } };

describe("AIUIAction", () => {
  it("goes to the agent as the JSON its backend reads, the label being the message's text", () => {
    expect(aiUIActionJSON(action)).toEqual({ format: "a2ui", message_id: "reply-1", name: "update_plan", payload: { pace: "relaxed" }, v: 1 });
  });

  it("names what the agent's backend would refuse before it is sent", () => {
    expect(aiUIActionProblem(action)).toBeUndefined();
    expect(aiUIActionProblem({ ...action, messageId: "" })).toMatch(/reply/);
    expect(aiUIActionProblem({ ...action, format: "" })).toMatch(/format/);
    expect(aiUIActionProblem({ ...action, name: "" })).toMatch(/what happened/);
    expect(aiUIActionProblem({ ...action, payload: { notes: "x".repeat(AI_UI_ACTION_MAX_BYTES) } })).toMatch(/at most 8192 bytes/);
    expect(aiUIActionProblem({ ...action, payload: { count: 1n } })).toMatch(/only JSON/);
  });

  it("counts the bytes of the JSON, not its letters", () => {
    // Each "ж" takes two bytes: half as many letters as the limit is already over it.
    expect(aiUIActionProblem({ ...action, payload: { notes: "ж".repeat(AI_UI_ACTION_MAX_BYTES / 2) } })).toMatch(/at most/);
  });
});
