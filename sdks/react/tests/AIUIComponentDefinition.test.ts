import { describe, expect, it } from "vitest";

import {
  aiUIComponentDefinitionJSON,
  AIUIParameterType,
  decodeAIUIArguments,
  parseAIUIComponentDefinition,
  requiredAIUIParameter,
} from "../src/index.js";
import { aiUICamelCase, aiUIDate } from "../src/generative-ui/AIUIArguments.js";
import { uiComponents } from "./fixtures.js";

describe("parseAIUIComponentDefinition", () => {
  it("reads the portable JSON every platform shares, keeping the parameters' order", () => {
    const [placeCard, tripMap] = uiComponents.map(parseAIUIComponentDefinition);

    expect(placeCard?.parameters.map(({ isRequired, name }) => [name, isRequired])).toEqual([
      ["title", true],
      ["note", false],
    ]);
    expect(placeCard?.parameters[0]?.description).toMatch(/Wikipedia/);
    expect(placeCard?.events).toEqual([{ description: "Tapping the card asks you about the place.", name: "ask_about", parameters: [] }]);
    expect(tripMap?.parameters[0]?.type["type"]).toBe("array");
  });

  it("writes the JSON it reads", () => {
    for (const json of uiComponents) {
      const definition = parseAIUIComponentDefinition(json);
      expect(definition).toBeDefined();
      expect(parseAIUIComponentDefinition(aiUIComponentDefinitionJSON(definition!))).toEqual(definition);
    }
  });

  it("orders the fields an object leaves unordered by name, after those it orders", () => {
    const definition = parseAIUIComponentDefinition({
      name: "card",
      parameters: { properties: { a: { type: "string" }, b: { type: "string" }, c: { type: "string" } }, "x-order": ["c"] },
    });

    expect(definition?.parameters.map(({ name }) => name)).toEqual(["c", "a", "b"]);
    expect(definition?.description).toBe("");
  });

  it("reads none without a name", () => {
    expect([parseAIUIComponentDefinition({ description: "x" }), parseAIUIComponentDefinition({ name: "" })]).toEqual([undefined, undefined]);
  });
});

describe("decodeAIUIArguments", () => {
  const [placeCard = [], tripMap = [], calendarCheck = []] = uiComponents.map((json) => parseAIUIComponentDefinition(json)?.parameters ?? []);

  it("reads the snake_case the agent writes as camelCase", () => {
    expect([aiUICamelCase("place_name"), aiUICamelCase("_private_key_"), aiUICamelCase("title")]).toEqual(["placeName", "_privateKey_", "title"]);
    expect(decodeAIUIArguments({ best_time: "sunset", note: "Best at sunset", title: "Kaneo" }, placeCard)).toEqual({
      bestTime: "sunset",
      note: "Best at sunset",
      title: "Kaneo",
    });
  });

  it("waits while a required argument is missing or of another type, as while it streams in", () => {
    expect(decodeAIUIArguments({ note: "Best at sunset" }, placeCard)).toBeUndefined();
    expect(decodeAIUIArguments({ title: 3 }, placeCard)).toBeUndefined();
    expect(decodeAIUIArguments({ places: [{ latitude: 41.1, name: "Kaneo" }] }, tripMap)).toBeUndefined();
    expect(decodeAIUIArguments({ places: [{ latitude: 41.1, longitude: 20.79, name: "Kaneo" }] }, tripMap)).toEqual({
      places: [{ latitude: 41.1, longitude: 20.79, name: "Kaneo" }],
    });
  });

  it("reads whole days as their start where the person is, and RFC 3339 moments", () => {
    const decoded = decodeAIUIArguments<{ end: Date; start: Date }>({ end: "2026-11-15T18:00:00Z", start: "2026-11-14" }, calendarCheck);

    expect(decoded?.start).toEqual(new Date(2026, 10, 14));
    expect(decoded?.end.toISOString()).toBe("2026-11-15T18:00:00.000Z");
  });

  it("refuses dates the calendar does not have, and loose strings", () => {
    expect(["2026-02-30", "2026-2-3", "next Friday", "1700000000"].map(aiUIDate)).toEqual([undefined, undefined, undefined, undefined]);
    expect(decodeAIUIArguments({ end: "soon", start: "2026-11-14" }, calendarCheck)).toBeUndefined();
  });

  it("checks enumerations, integers and nested objects", () => {
    const parameters = [
      requiredAIUIParameter("pace", AIUIParameterType.enumeration(["relaxed", "busy"])),
      requiredAIUIParameter("days", AIUIParameterType.integer),
      requiredAIUIParameter("stay", AIUIParameterType.object([requiredAIUIParameter("hotel_name", AIUIParameterType.string)])),
    ];

    expect(decodeAIUIArguments({ days: 2, pace: "relaxed", stay: { hotel_name: "Tino" } }, parameters)).toEqual({
      days: 2,
      pace: "relaxed",
      stay: { hotelName: "Tino" },
    });
    expect(decodeAIUIArguments({ days: 2, pace: "lazy", stay: { hotel_name: "Tino" } }, parameters)).toBeUndefined();
    expect(decodeAIUIArguments({ days: 2.5, pace: "busy", stay: { hotel_name: "Tino" } }, parameters)).toBeUndefined();
  });
});
