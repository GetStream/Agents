import { parseMermaid } from "../src/markdown/charts/mermaid/parser";
import { formatTimeLabel } from "../src/markdown/charts/utils/format-time-label";
import {
  colorFromLabel,
  hashLabel,
  xorshift32,
} from "../src/markdown/charts/utils/generate-pie-colors";
import { parseJsonChart } from "../src/markdown/charts/utils/parse-json-chart";
import { parseVegaLiteSpec } from "../src/markdown/charts/vega-lite/schema";

describe("chart parsers", () => {
  describe("parseMermaid", () => {
    it("parses a pie chart with a title", () => {
      const spec = parseMermaid('pie\ntitle Pets\n"Dogs" : 386\n"Cats" : 85.5\nRats : 15');

      expect(spec.type).toBe("pie");
      expect(spec.title).toBe("Pets");
      expect(spec.data.map(({ dimension, value }) => ({ dimension, value }))).toEqual([
        { dimension: "Dogs", value: 386 },
        { dimension: "Cats", value: 85.5 },
        { dimension: "Rats", value: 15 },
      ]);
      spec.data.forEach(({ color }) => expect(color).toMatch(/^#[0-9a-f]{6}$/i));
    });

    it("throws on unsupported diagrams", () => {
      expect(() => parseMermaid("graph TD\nA-->B")).toThrow("Unknown mermaid diagram type");
    });
  });

  describe("parseJsonChart", () => {
    it("parses a vega-lite bar chart", () => {
      const spec = parseJsonChart(
        JSON.stringify({
          data: {
            values: [
              { a: "A", b: 28 },
              { a: "B", b: 55 },
              { a: "C", b: "not a number" },
            ],
          },
          encoding: {
            x: { field: "a", type: "nominal" },
            y: { field: "b", type: "quantitative" },
          },
          mark: "bar",
        }),
      );

      expect(spec.type).toBe("bar");
      expect(spec.data).toEqual([
        { color: undefined, dimension: "A", value: 28 },
        { color: undefined, dimension: "B", value: 55 },
      ]);
    });

    it("parses a vega-lite arc chart as a pie chart", () => {
      const spec = parseJsonChart(
        JSON.stringify({
          data: {
            values: [
              { category: "x", value: 4 },
              { category: "y", value: 6 },
            ],
          },
          encoding: {
            color: { field: "category", type: "nominal" },
            theta: { field: "value", type: "quantitative" },
          },
          mark: { type: "arc" },
        }),
      );

      expect(spec.type).toBe("pie");
      expect(spec.data.map(({ dimension, value }) => ({ dimension, value }))).toEqual([
        { dimension: "x", value: 4 },
        { dimension: "y", value: 6 },
      ]);
    });

    it("takes the mark from the first layer", () => {
      const spec = parseJsonChart(
        JSON.stringify({
          data: { values: [{ t: "2024-01-01", v: 1 }] },
          encoding: { x: { field: "t", type: "temporal" }, y: { field: "v" } },
          layer: [{ mark: { type: "line" } }],
        }),
      );

      expect(spec.type).toBe("line");
      expect(spec.isTemporalDim).toBe(true);
      expect(spec.data[0]?.dimension).toBeInstanceOf(Date);
    });

    it("draws a layered chart from its first layer that draws data", () => {
      // As an agent wrote it: the data on the chart, the encoding on its layers, and a rule layer
      // marking a threshold.
      const spec = parseJsonChart(
        JSON.stringify({
          $schema: "https://vega.github.io/schema/vega-lite/v5.json",
          data: {
            values: [
              { date: "2026-10-29", pollutant: "PM2.5", value: 22.2 },
              { date: "2026-10-29", pollutant: "PM10", value: 26.23 },
            ],
          },
          layer: [
            {
              encoding: {
                color: { field: "pollutant", type: "nominal" },
                x: { field: "date", type: "temporal" },
                y: { field: "value", type: "quantitative" },
              },
              mark: { point: true, type: "line" },
            },
            {
              data: { values: [{ y: 15 }] },
              encoding: { y: { field: "y", type: "quantitative" } },
              mark: { strokeDash: [4, 4], type: "rule" },
            },
          ],
          title: "Skopje air pollution",
        }),
      );

      expect(spec.type).toBe("line");
      expect(spec.isTemporalDim).toBe(true);
      expect(spec.data.map(({ color, value }) => ({ color, value }))).toEqual([
        { color: "PM2.5", value: 22.2 },
        { color: "PM10", value: 26.23 },
      ]);
    });

    it("takes a layer’s own data over the chart’s", () => {
      const spec = parseJsonChart(
        JSON.stringify({
          data: { values: [{ a: "x", b: 1 }] },
          layer: [
            {
              data: { values: [{ a: "y", b: 2 }] },
              encoding: { x: { field: "a" }, y: { field: "b" } },
              mark: "bar",
            },
          ],
        }),
      );

      expect(spec.data.map(({ dimension, value }) => ({ dimension, value }))).toEqual([
        { dimension: "y", value: 2 },
      ]);
    });

    it("rejects JSON that is not a supported chart", () => {
      expect(() => parseJsonChart(JSON.stringify({ hello: "world" }))).toThrow(
        "Unknown type of JSON formatted chart.",
      );
      expect(() =>
        parseJsonChart(
          JSON.stringify({
            data: { values: [] },
            encoding: { x: { field: "a" }, y: { field: "b" } },
            mark: "geoshape",
          }),
        ),
      ).toThrow();
    });

    it("rejects invalid JSON with the same error as an unsupported chart", () => {
      expect(() => parseJsonChart("{ not json")).toThrow("Unknown type of JSON formatted chart.");
    });
  });

  // The check of a Vega-Lite spec was a zod schema in the kit: these are what it accepted and
  // rejected, field by field, with what it kept of an accepted one.
  describe("parseVegaLiteSpec", () => {
    const bar = {
      data: { values: [{ a: "A", b: 1 }] },
      encoding: { x: { field: "a", type: "nominal" }, y: { field: "b" } },
      mark: "bar",
    };

    it("keeps only the fields a chart is drawn from, and the mark lower-cased", () => {
      expect(
        parseVegaLiteSpec({
          ...bar,
          $schema: "https://vega.github.io/schema/vega-lite/v5.json",
          encoding: { ...bar.encoding, x: { axis: { title: "A" }, field: "a", type: "nominal" } },
          mark: "BAR",
          title: "Bars",
        }),
      ).toEqual({
        $schema: "https://vega.github.io/schema/vega-lite/v5.json",
        archetype: "vegalite",
        data: { values: [{ a: "A", b: 1 }] },
        encoding: { x: { field: "a", type: "nominal" }, y: { field: "b" } },
        mark: "BAR",
        markName: "bar",
        type: "xy",
      });
    });

    it("reads a theta encoding as a pie, whatever the mark", () => {
      const spec = parseVegaLiteSpec({
        data: { values: [] },
        encoding: { color: { field: "c" }, theta: { field: "v" } },
        mark: "bar",
      });
      expect(spec?.type).toBe("pie");
      expect(spec?.encoding).toEqual({ color: { field: "c" }, theta: { field: "v" } });
    });

    it.each([
      ["a mark it does not draw", { ...bar, mark: "geoshape" }],
      ["no mark at all", { ...bar, mark: undefined }],
      ["a mark whose type is not text", { ...bar, mark: { type: 5 } }],
      ["a field type in another case", { ...bar, encoding: { ...bar.encoding, x: { field: "a", type: "Nominal" } } }],
      ["a field that is not text", { ...bar, encoding: { ...bar.encoding, y: { field: 2 } } }],
      ["no y", { ...bar, encoding: { x: { field: "a" } } }],
      ["a color of a field that is not text", { ...bar, encoding: { ...bar.encoding, color: { field: 1 } } }],
      ["a row that is not an object", { ...bar, data: { values: [1] } }],
      ["no data", { ...bar, data: undefined }],
      ["values that are not a list", { ...bar, data: { values: {} } }],
      ["a $schema that is not text", { ...bar, $schema: 5 }],
      ["a layer without a mark", { ...bar, layer: [{ encoding: bar.encoding }] }],
      ["marks that are not objects", { ...bar, marks: ["bar"] }],
      ["an arc without theta", { ...bar, mark: "arc" }],
      ["a pie color without a field", { data: bar.data, encoding: { color: { type: "nominal" }, theta: { field: "b" } }, mark: "arc" }],
      ["a list", [bar]],
      ["text", "bar"],
    ])("rejects %s", (_case, raw) => {
      expect(parseVegaLiteSpec(JSON.parse(JSON.stringify(raw ?? null)))).toBeUndefined();
    });

    it("accepts a bar color with no field, unlike a pie color", () => {
      expect(
        parseVegaLiteSpec({ ...bar, encoding: { ...bar.encoding, color: { type: "nominal" } } })
          ?.encoding,
      ).toEqual({ ...bar.encoding, color: { type: "nominal" } });
    });
  });

  describe("formatTimeLabel", () => {
    const day = 24 * 60 * 60 * 1000;

    it("labels a chart over days by day and month, and one within a day by time", () => {
      const date = new Date(2026, 9, 29, 13, 5);
      expect(formatTimeLabel(date, 7 * day)).toBe("29 Oct");
      expect(formatTimeLabel(date.getTime(), 7 * day)).toBe("29 Oct");
      expect(formatTimeLabel(date, day / 2)).toBe("13:05");
    });

    it("labels anything else as it is", () => {
      expect(formatTimeLabel("Q1", day)).toBe("Q1");
      expect(formatTimeLabel(new Date("nope"), day)).toBe("Invalid Date");
    });
  });

  describe("colours", () => {
    it("hashes labels case and whitespace insensitively", () => {
      expect(hashLabel(" Dogs ")).toBe(hashLabel("dogs"));
      expect(hashLabel("dogs")).not.toBe(hashLabel("cats"));
    });

    it("produces a deterministic pseudo random sequence in [0, 1]", () => {
      const a = xorshift32(42);
      const b = xorshift32(42);
      for (let i = 0; i < 5; i++) {
        const value = a();
        expect(value).toBe(b());
        expect(value).toBeGreaterThanOrEqual(0);
        expect(value).toBeLessThanOrEqual(1);
      }
    });

    it("gives stable, distinct colours per label", () => {
      const firstRun = ["a", "b", "c"].map((label) => colorFromLabel(label, []));
      const secondRun = ["a", "b", "c"].map((label) => colorFromLabel(label, []));
      expect(firstRun).toEqual(secondRun);

      const usedHues: number[] = [];
      const distinct = ["a", "b", "c", "d"].map((label) => colorFromLabel(label, usedHues));
      expect(new Set(distinct).size).toBe(4);
    });
  });
});
