// The Vega-Lite specs a chart is drawn from, and the check of one written as JSON. Written by hand
// rather than with a schema library: it accepts and rejects what the kit's zod schema did, and
// keeps only the fields that schema kept.

const VL_TYPES = ["quantitative", "ordinal", "nominal", "temporal"] as const;

export type VLType = (typeof VL_TYPES)[number];

// Supported mark types.
const MARK_NAMES = ["bar", "line", "area", "point", "arc"] as const;

export type MarkName = (typeof MARK_NAMES)[number];

/** A mark as an object, such as `{ "type": "line", "point": true }`, with whatever else it says. */
export type MarkDef = { type?: string; [key: string]: unknown };

export type FieldRef = { field: string; type?: VLType };

type BaseVL = {
  archetype: "vegalite";
  $schema?: string;
  data: { values: Record<string, unknown>[] };
  mark?: string | MarkDef;
  layer?: ({ mark: string | MarkDef } & Record<string, unknown>)[];
  marks?: MarkDef[];
  markName: MarkName;
};

export type VegaLiteXY = BaseVL & {
  type: "xy";
  encoding: { x: FieldRef; y: FieldRef; color?: { field?: string; type?: VLType } };
};

export type VegaLitePie = BaseVL & {
  type: "pie";
  encoding: { theta: FieldRef; color?: { field: string; type?: VLType } };
};

export type VegaLite = VegaLiteXY | VegaLitePie;

type Json = Record<string, unknown>;

// What JSON.parse makes of an object: not null, and not an array.
const isObject = (value: unknown): value is Json =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const isVLType = (value: unknown): value is VLType =>
  typeof value === "string" && (VL_TYPES as readonly string[]).includes(value);

const isMarkName = (value: unknown): value is MarkName =>
  typeof value === "string" && (MARK_NAMES as readonly string[]).includes(value);

/** Thrown when a spec is not one a chart is drawn from. */
class InvalidVegaLite extends Error {}

const invalid = (): never => {
  throw new InvalidVegaLite("Not a supported Vega-Lite chart.");
};

const optionalType = (value: Json): { type?: VLType } => {
  if (value.type === undefined) return {};
  return isVLType(value.type) ? { type: value.type } : invalid();
};

const fieldRef = (value: unknown): FieldRef =>
  isObject(value) && typeof value.field === "string"
    ? { field: value.field, ...optionalType(value) }
    : invalid();

/** A mark object: its `type`, when it has one, is text. Kept whole. */
const markDef = (value: unknown): MarkDef =>
  isObject(value) && (value.type === undefined || typeof value.type === "string")
    ? { ...value }
    : invalid();

const mark = (value: unknown): string | MarkDef =>
  typeof value === "string" ? value : markDef(value);

const base = (spec: Json, markName: unknown): BaseVL => {
  if (!isMarkName(markName)) return invalid();
  const { $schema, data, layer, marks } = spec;
  if ($schema !== undefined && typeof $schema !== "string") return invalid();
  if (!isObject(data) || !Array.isArray(data.values)) return invalid();
  const values = data.values.map((row) => (isObject(row) ? { ...row } : invalid()));
  if (layer !== undefined && !Array.isArray(layer)) return invalid();
  if (marks !== undefined && !Array.isArray(marks)) return invalid();
  return {
    archetype: "vegalite",
    ...($schema === undefined ? {} : { $schema }),
    data: { values },
    ...(spec.mark === undefined ? {} : { mark: mark(spec.mark) }),
    ...(layer === undefined
      ? {}
      : {
          layer: layer.map((each) =>
            isObject(each) && "mark" in each ? { ...each, mark: mark(each.mark) } : invalid(),
          ),
        }),
    ...(marks === undefined ? {} : { marks: marks.map(markDef) }),
    markName,
  };
};

const xy = (spec: Json, markName: unknown): VegaLiteXY => {
  const vl = base(spec, markName);
  const { encoding } = spec;
  if (!isObject(encoding)) return invalid();
  const { color } = encoding;
  if (color !== undefined && !isObject(color)) return invalid();
  if (color && color.field !== undefined && typeof color.field !== "string") return invalid();
  return {
    ...vl,
    type: "xy",
    encoding: {
      x: fieldRef(encoding.x),
      y: fieldRef(encoding.y),
      ...(color
        ? {
            color: {
              ...(color.field === undefined ? {} : { field: color.field as string }),
              ...optionalType(color),
            },
          }
        : {}),
    },
  };
};

const pie = (spec: Json, markName: unknown): VegaLitePie => {
  const vl = base(spec, markName);
  const { encoding } = spec;
  if (!isObject(encoding)) return invalid();
  return {
    ...vl,
    type: "pie",
    encoding: {
      theta: fieldRef(encoding.theta),
      ...(encoding.color === undefined ? {} : { color: fieldRef(encoding.color) }),
    },
  };
};

const normalizeMarkName = (m: unknown): string | undefined => {
  if (typeof m === "string") return m.toLowerCase();
  if (isObject(m) && typeof m.type === "string") return m.type.toLowerCase();
  return undefined;
};

const deriveMarkName = (o: Json): string | undefined => {
  // spec.mark (string or MarkDef)
  const direct = normalizeMarkName(o.mark);
  if (direct) return direct;

  // first layer's mark.type
  const layers = Array.isArray(o.layer) ? o.layer : undefined;
  const firstLayer: unknown = layers?.[0];
  const firstLayerMark =
    isObject(firstLayer) && firstLayer.mark ? normalizeMarkName(firstLayer.mark) : undefined;
  if (firstLayerMark) return firstLayerMark;

  // first marks[] item .type
  return Array.isArray(o.marks) && o.marks.length > 0 ? normalizeMarkName(o.marks[0]) : undefined;
};

// A layered chart keeps its encoding, and often its data, in its layers: it is drawn as the first
// layer that draws data the way this renders, with the chart's data when the layer has none.
// Other layers, such as a rule marking a threshold or text labels, are left out.
const withPrimaryLayer = (o: Json): Json => {
  if (o.encoding || !Array.isArray(o.layer)) return o;
  const layer: unknown = o.layer.find(
    (each: unknown) =>
      isObject(each) && each.encoding && isMarkName(normalizeMarkName(each.mark) ?? ""),
  );
  return isObject(layer)
    ? { ...o, data: layer.data ?? o.data, encoding: layer.encoding, mark: layer.mark }
    : o;
};

/**
 * The Vega-Lite spec `raw` describes, as a chart draws it: `pie` for an `arc` mark or a `theta`
 * encoding, else `xy`, with the mark it is drawn with. Undefined when it is not one this draws.
 */
export const parseVegaLiteSpec = (raw: unknown): VegaLite | undefined => {
  const spec = withPrimaryLayer(isObject(raw) ? raw : {});
  const markName = deriveMarkName(spec);
  const isPie = markName === "arc" || (isObject(spec.encoding) && !!spec.encoding.theta);
  try {
    return isPie ? pie(spec, markName) : xy(spec, markName);
  } catch (error) {
    if (error instanceof InvalidVegaLite) return undefined;
    throw error;
  }
};
