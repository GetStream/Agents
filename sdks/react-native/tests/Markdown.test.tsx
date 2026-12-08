import { fireEvent, render, screen, waitFor } from "@testing-library/react-native";
import type { ComponentProps } from "react";
import { StyleSheet } from "react-native";
import { GestureHandlerRootView } from "react-native-gesture-handler";

import { primitives } from "../src/internal/tokens";
import { AIMarkdown } from "../src/markdown/AIMarkdown";
import { AgentThemeProvider } from "../src/theme";

// What the app's clipboard package was given.
const mockCopied: string[] = [];
jest.mock(
  "@react-native-clipboard/clipboard",
  () => ({ __esModule: true, default: { setString: (text: string) => mockCopied.push(text) } }),
  { virtual: true },
);

// victory-native and Skia draw on a native canvas: these stand-ins show what they were given.
jest.mock("@shopify/react-native-skia", () => ({
  LinearGradient: () => null,
  matchFont: () => ({}),
  vec: (x: number, y: number) => ({ x, y }),
}));
jest.mock("victory-native", () => {
  const { Text, View } = require("react-native");
  const Mark = () => null;
  return {
    Area: Mark,
    Bar: Mark,
    CartesianChart: ({ data, yKeys }: { data: Record<string, unknown>[]; yKeys: string[] }) => (
      <View testID="victory-cartesian-chart">
        {data.map((row) => (
          <Text key={String(row.x)}>{`${String(row.x)}: ${yKeys.map((key) => row[key]).join(", ")}`}</Text>
        ))}
      </View>
    ),
    Line: Mark,
    Pie: { Chart: Mark },
    PolarChart: ({ children }: { children: unknown }) => <View testID="victory-polar-chart">{children}</View>,
    Scatter: Mark,
  };
});

// Code blocks and tables scroll sideways with a gesture, as in an app with gesture handler's root.
const renderMarkdown = (text: string, props: Partial<ComponentProps<typeof AIMarkdown>> = {}) =>
  render(
    <GestureHandlerRootView>
      <AIMarkdown {...props}>{text}</AIMarkdown>
    </GestureHandlerRootView>,
  );

describe("AIMarkdown", () => {
  beforeEach(() => {
    mockCopied.length = 0;
  });

  it("renders headings, emphasis, lists and links, and opens a link pressed", () => {
    const opened: string[] = [];
    renderMarkdown(
      "# Title\n\nSome **bold** and *italic* and ~~gone~~ text.\n\n- one\n- two\n\nthen\n\n1. first\n2. second\n\n[docs](https://getstream.io)",
      { onLink: (url) => void opened.push(url) },
    );

    expect(screen.getByText("Title")).toBeTruthy();
    expect(screen.getByText("bold")).toBeTruthy();
    expect(screen.getByText("italic")).toBeTruthy();
    expect(screen.getByText("one")).toBeTruthy();
    expect(screen.getByText("second")).toBeTruthy();
    expect(screen.getAllByText("\u2022")).toHaveLength(2);
    expect(screen.getByText("2.")).toBeTruthy();

    fireEvent.press(screen.getByText("docs"));
    expect(opened).toEqual(["https://getstream.io"]);
  });

  it("opens a link with the onLink it was given last, not the first", () => {
    const opened: string[] = [];
    const { rerender } = renderMarkdown("[docs](https://getstream.io)", { onLink: () => void opened.push("first") });
    // Rendered again with the same text: a memo that compared only the text kept the first onLink.
    rerender(
      <GestureHandlerRootView>
        <AIMarkdown onLink={() => void opened.push("second")}>[docs](https://getstream.io)</AIMarkdown>
      </GestureHandlerRootView>,
    );
    fireEvent.press(screen.getByText("docs"));
    expect(opened).toEqual(["second"]);
  });

  it("parses nothing again for a new onLink alone, as an inline handler is on every render", () => {
    let parsed = 0;
    // The default text rule's parse, counting the text it parses.
    const rules = { text: { parse: (capture: string[]) => (parsed++, { content: capture[0] }) } };
    const show = (onLink: () => void) => (
      <GestureHandlerRootView>
        <AIMarkdown onLink={onLink} rules={rules}>
          [docs](https://getstream.io)
        </AIMarkdown>
      </GestureHandlerRootView>
    );
    const opened: string[] = [];
    const { rerender } = render(show(() => void opened.push("first")));
    const once = parsed;
    expect(once).toBeGreaterThan(0);

    rerender(show(() => void opened.push("second")));
    // Rules rebuilt for each new handler parsed every reply again on every render.
    expect(parsed).toBe(once);
    fireEvent.press(screen.getByText("docs"));
    expect(opened).toEqual(["second"]);
  });

  it("logs a link that fails to open rather than leaving an unhandled rejection", async () => {
    const unhandled: unknown[] = [];
    const onUnhandled = (reason: unknown) => unhandled.push(reason);
    const logged: string[] = [];
    const log = console.log;
    console.log = (message: string) => logged.push(message);
    process.on("unhandledRejection", onUnhandled);

    try {
      renderMarkdown("[docs](https://getstream.io)", { onLink: () => Promise.reject(new Error("cannot open")) });
      fireEvent.press(screen.getByText("docs"));

      await waitFor(() => expect(logged).toEqual([expect.stringContaining("cannot open")]));
      expect(unhandled).toEqual([]);
    } finally {
      process.off("unhandledRejection", onUnhandled);
      console.log = log;
    }
  });

  it("renders tables, block quotes, inline code and horizontal rules", () => {
    renderMarkdown("| a | b |\n|---|---|\n| 1 | 2 |\n\n> quoted\n\nuse `npm i`\n\n---\n\nafter");

    expect(screen.getByText("a")).toBeTruthy();
    expect(screen.getByText("2")).toBeTruthy();
    expect(screen.getByText("quoted")).toBeTruthy();
    expect(screen.getByText("npm i")).toBeTruthy();
    expect(screen.getByText("after")).toBeTruthy();
  });

  it("renders a code block with its language, and copies what it holds without the fence", () => {
    renderMarkdown("```js\nconst a = 1;\n```");

    expect(screen.getByText("js")).toBeTruthy();
    expect(screen.getByText(/const/)).toBeTruthy();

    fireEvent.press(screen.getByLabelText("Copy"));
    expect(mockCopied).toEqual(["const a = 1;"]);
  });

  it("takes a lone word on the first line of a block without a language as its language", () => {
    renderMarkdown("```\nsql\nSELECT 1;\n```");

    expect(screen.getByText("sql")).toBeTruthy();
    fireEvent.press(screen.getByLabelText("Copy"));
    expect(mockCopied).toEqual(["SELECT 1;"]);
  });

  it("draws a mermaid pie chart with its legend instead of a code block", () => {
    renderMarkdown('```mermaid\npie\n"Dogs" : 3\n"Cats" : 2\n```');

    expect(screen.getByTestId("victory-polar-chart")).toBeTruthy();
    expect(screen.getByText("Dogs")).toBeTruthy();
    expect(screen.getByText("Cats")).toBeTruthy();
    expect(screen.queryByText("mermaid")).toBeNull();
  });

  it("draws a vega-lite chart from a json block, one row a category, and keeps other JSON as code", () => {
    const chart = JSON.stringify({
      data: { values: [{ a: "A", b: 1 }, { a: "B", b: 2 }] },
      encoding: { x: { field: "a" }, y: { field: "b" } },
      mark: "bar",
    });
    renderMarkdown("```json\n" + chart + "\n```");
    expect(screen.getByTestId("victory-cartesian-chart")).toBeTruthy();
    expect(screen.getByText("A: 1")).toBeTruthy();
    expect(screen.getByText("B: 2")).toBeTruthy();
    expect(screen.queryByText("json")).toBeNull();

    renderMarkdown('```json\n{ "hello": "world" }\n```');
    expect(screen.getByText("json")).toBeTruthy();
  });

  it("sizes text from the design tokens, leaving headings and inline code their own size", () => {
    renderMarkdown("## Heading\n\nbody with `code`");

    const fontSizeOf = (text: string) => StyleSheet.flatten(screen.getByText(text).props.style).fontSize;
    expect(fontSizeOf("body with ")).toBe(primitives.typographyFontSizeMd);
    // The size comes from the heading or inline code around the text.
    expect(fontSizeOf("Heading")).toBeUndefined();
    expect(fontSizeOf("code")).toBeUndefined();
  });

  it("takes the theme's markdown styles over its own, keeping the rest of each style", () => {
    render(
      <AgentThemeProvider style={{ markdown: { text: { color: "rgb(1, 2, 3)" } } }}>
        <AIMarkdown>{"Themed"}</AIMarkdown>
      </AgentThemeProvider>,
    );

    expect(StyleSheet.flatten(screen.getByText("Themed").props.style)).toMatchObject({
      color: "rgb(1, 2, 3)",
      fontSize: primitives.typographyFontSizeMd,
    });
  });
  // Regression: a few hundred levels overflowed the stack in the parser or in React, past any
  // error boundary, and took the conversation down with them.
  it.each([
    ["quotes", `${">".repeat(3000)} deep`],
    ["emphasis", `${"**".repeat(800)}x${"**".repeat(800)}`],
  ])("shows Markdown that nests too deep (%s) as plain text", (_, text) => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => undefined);
    try {
      renderMarkdown(text);
      expect(screen.getByText(text)).toBeTruthy();
    } finally {
      warn.mockRestore();
    }
  });

  it("still renders Markdown that nests a few levels", () => {
    renderMarkdown("> outer\n>\n> > inner **bold *both***");
    expect(screen.getByText("outer")).toBeTruthy();
    expect(screen.getByText("both")).toBeTruthy();
    expect(screen.queryByText(/^>/)).toBeNull();
  });
});
