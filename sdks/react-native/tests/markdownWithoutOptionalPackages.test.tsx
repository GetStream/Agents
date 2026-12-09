import { render, screen } from "@testing-library/react-native";
import { GestureHandlerRootView } from "react-native-gesture-handler";

import { AIMarkdown } from "../src/markdown/AIMarkdown";

// An app with Skia, for something else, but without victory-native: charts can't be drawn. Nor
// has it either clipboard package, so nothing can be copied.
jest.mock("@shopify/react-native-skia", () => ({
  LinearGradient: () => null,
  matchFont: () => ({}),
  vec: (x: number, y: number) => ({ x, y }),
}));
jest.mock("victory-native", () => {
  throw new Error("Cannot find module 'victory-native'");
});
jest.mock(
  "@react-native-clipboard/clipboard",
  () => {
    throw new Error("Cannot find module '@react-native-clipboard/clipboard'");
  },
  { virtual: true },
);
jest.mock(
  "expo-clipboard",
  () => {
    throw new Error("Cannot find module 'expo-clipboard'");
  },
  { virtual: true },
);

const renderMarkdown = (text: string) =>
  render(
    <GestureHandlerRootView>
      <AIMarkdown>{text}</AIMarkdown>
    </GestureHandlerRootView>,
  );

describe("AIMarkdown without its optional packages", () => {
  it("shows a mermaid chart as its code, under its language", () => {
    renderMarkdown('```mermaid\npie\n"Dogs" : 3\n"Cats" : 2\n```');

    expect(screen.getByText("mermaid")).toBeTruthy();
    expect(screen.getByText(/Dogs/)).toBeTruthy();
  });

  it("shows a vega-lite chart as its JSON, under its language", () => {
    const chart = JSON.stringify({
      data: { values: [{ a: "A", b: 1 }] },
      encoding: { x: { field: "a" }, y: { field: "b" } },
      mark: "bar",
    });
    renderMarkdown("```json\n" + chart + "\n```");

    expect(screen.getByText("json")).toBeTruthy();
    expect(screen.getByText(/encoding/)).toBeTruthy();
  });

  it("offers no copy button without a clipboard package", () => {
    renderMarkdown("```js\nconst a = 1;\n```");

    expect(screen.getByText("js")).toBeTruthy();
    expect(screen.queryByLabelText("Copy")).toBeNull();
  });
});
