// The app's components and tools as A2UI knows them. Free of the A2UI core, so what writes an
// agent's instructions and the renderer both read them.
import type { AIUIComponent } from "../generative-ui/component.js";
import type { AIUIComponentDefinition, AIUIJSONSchema } from "../generative-ui/component-definition.js";
import { aiUISentence, aiUITypeName } from "../generative-ui/helpers.js";
import type { AIUIClientToolDefinition } from "../generative-ui/tools.js";
import { A2UI_VERSION } from "./stream.js";

/**
 * The id of the catalog with the app's components, unless the renderer is given another: the
 * one the agents router and stream-chat-swift's renderer name it by.
 */
export const A2UI_DEFAULT_CATALOG_ID = "getstream.io:app-catalog";

/**
 * The id the web views gave the same catalog before, which A2UI already in a conversation's
 * history may name. A renderer with the default id shows its surfaces too.
 */
export const A2UI_LEGACY_CATALOG_ID = "stream-app-catalog";

/** The ids a surface may name for a renderer whose catalog is `catalogId`. */
export const a2uiAppCatalogIds = (catalogId: string) =>
  catalogId === A2UI_DEFAULT_CATALOG_ID ? [catalogId, A2UI_LEGACY_CATALOG_ID] : [catalogId];

/** The A2UI type of one of the app's components, named as the basic catalog names its own. */
export const a2uiTypeName = aiUITypeName;

const definitionOf = (component: AIUIComponent | AIUIComponentDefinition) =>
  "definition" in component ? component.definition : component;

// A parameter as the agent may write it: the value its schema describes, bound to the data
// model, or worked out by a function.
const dynamic = (schema: AIUIJSONSchema) => ({
  anyOf: [
    schema,
    { $ref: "common_types.json#/$defs/DataBinding" },
    { $ref: "common_types.json#/$defs/FunctionCall" },
  ],
});

/**
 * One of the app's tools as a function of the catalog, which the agent can call from the UI it
 * writes, such as to fill a list with what the tool answers. Its arguments are its input's
 * properties, each, with `bindings`, also bound to the data model or worked out by a function.
 * A tool that declares no input takes any arguments.
 */
const toolFunctionOf = (tool: AIUIClientToolDefinition, bindings: boolean) => {
  const schema = tool.inputSchema ?? { additionalProperties: true };
  const properties =
    typeof schema.properties === "object" && schema.properties !== null
      ? (schema.properties as Record<string, AIUIJSONSchema>)
      : {};
  const required = Array.isArray(schema.required) ? schema.required : [];
  return {
    ...(tool.description ? { description: aiUISentence(tool.description) } : {}),
    properties: {
      "@call": { const: tool.name },
      args: {
        properties: Object.fromEntries(
          Object.entries(properties).map(([name, property]) => [
            name,
            bindings ? dynamic(property) : property,
          ]),
        ),
        required,
        type: "object",
        ...(typeof schema.additionalProperties === "boolean"
          ? { additionalProperties: schema.additionalProperties }
          : {}),
      },
    },
    required: ["@call"],
    returnType: "any",
    type: "object",
  };
};

/**
 * The app's components as an A2UI catalog document: each under its A2UI type, its parameters
 * as its properties and what its events do in its description, since it reports them itself
 * rather than through an A2UI action the agent writes, and its tools as functions. The same as
 * StreamChatA2UI's `PortableComponent`, so an agent writes for every platform alike. With
 * `bindings`, as the renderer reads them, a parameter may also be bound to the data model or
 * worked out by a function; without, as an agent is told them, it is the value its schema
 * describes.
 */
export const a2uiAppCatalogDocument = (
  catalogId: string,
  components: (AIUIComponent | AIUIComponentDefinition)[],
  {
    bindings = true,
    tools = [],
  }: { bindings?: boolean | undefined; tools?: AIUIClientToolDefinition[] | undefined } = {},
) => ({
  catalogId,
  components: Object.fromEntries(
    components.map(definitionOf).map((definition) => {
      const type = a2uiTypeName(definition.name);
      const notes = [definition.description, ...definition.events.map((e) => e.description)]
        .filter((note) => note.trim() !== "")
        .map(aiUISentence);
      return [
        type,
        {
          ...(notes.length ? { description: notes.join(" ") } : {}),
          properties: {
            component: { const: type },
            ...Object.fromEntries(
              definition.parameters.map(({ description, name, type: schema }) => [
                name,
                (bindings ? dynamic : (plain: AIUIJSONSchema) => plain)(
                  description === undefined ? schema : { ...schema, description },
                ),
              ]),
            ),
          },
          // Sorted, as StreamChatA2UI writes it, so every platform describes it alike.
          required: [
            "component",
            ...definition.parameters
              .filter(({ isRequired }) => isRequired)
              .map(({ name }) => name)
              .sort(),
          ],
          type: "object",
        },
      ];
    }),
  ),
  ...(tools.length
    ? {
        functions: Object.fromEntries(
          tools.map((tool) => [tool.name, toolFunctionOf(tool, bindings)]),
        ),
      }
    : {}),
  protocolVersion: A2UI_VERSION,
});
