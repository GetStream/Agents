import { previewMessage } from "@stream-io/stream-agents/chat";
import { render, renderHook, screen } from "@testing-library/react-native";
import type { ReactNode } from "react";
import { StyleSheet } from "react-native";
import type { ReactTestInstance } from "react-test-renderer";

import { UserMessageItem } from "../src/message/UserMessageItem";
import { AgentThemeProvider, defaultAgentTheme, mergeAgentTheme, useAgentTheme } from "../src/theme";

// The colors an app changes for dark mode.
const dark = { colors: { black: "#FFFFFF", grey_whisper: "#27272F", white: "#050509" } };

// The first color drawn behind a piece of text, from the views around it.
const backgroundOf = (node: ReactTestInstance) => {
  for (let at: ReactTestInstance | null = node; at; at = at.parent) {
    const color = StyleSheet.flatten(at.props.style)?.backgroundColor;
    if (color !== undefined) return color;
  }
  return undefined;
};

describe("theme", () => {
  it("is the default theme without a provider", () => {
    const { result } = renderHook(() => useAgentTheme());

    expect(result.current).toBe(defaultAgentTheme);
  });

  it("merges a style deep, without changing the default theme", () => {
    const merged = mergeAgentTheme({ colors: { accent_blue: "red" }, composer: { inputPillHeight: 60 } });

    expect(merged.colors.accent_blue).toBe("red");
    expect(merged.colors.black).toBe("#000000");
    expect(merged.composer.inputPillHeight).toBe(60);
    // The section's other parts stay.
    expect(merged.composer.textInput).toEqual(defaultAgentTheme.composer.textInput);
    expect(defaultAgentTheme.colors.accent_blue).toBe("#005FFF");
    expect(defaultAgentTheme.composer.inputPillHeight).toBe(48);
  });

  it("merges a provider's style over the provider around it", () => {
    const { result } = renderHook(() => useAgentTheme(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <AgentThemeProvider style={{ colors: { grey: "blue" } }}>
          <AgentThemeProvider style={{ colors: { accent_red: "pink" } }}>{children}</AgentThemeProvider>
        </AgentThemeProvider>
      ),
    });

    expect(result.current.colors.grey).toBe("blue");
    expect(result.current.colors.accent_red).toBe("pink");
  });

  it("starts from a whole theme instead of the provider around it, with the style over it", () => {
    const whole = mergeAgentTheme({ colors: { grey: "green" } });
    const { result } = renderHook(() => useAgentTheme(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <AgentThemeProvider style={{ colors: { grey: "blue", accent_red: "pink" } }}>
          <AgentThemeProvider style={{ colors: { black: "#111111" } }} theme={whole}>
            {children}
          </AgentThemeProvider>
        </AgentThemeProvider>
      ),
    });

    expect(result.current.colors.grey).toBe("green");
    expect(result.current.colors.accent_red).toBe("#FF3742");
    expect(result.current.colors.black).toBe("#111111");
  });

  it("draws the conversation's parts in the app's palette when it changes it, as for dark mode", () => {
    const merged = mergeAgentTheme({ ...dark, suggestions: { text: "#FF0000" } });

    expect(merged.message?.userMessageBackground).toBe("#27272F");
    expect(merged.message?.userMessageText).toBe("#FFFFFF");
    expect(merged.conversation?.scrollButtonBackground).toBe("#050509");
    // A part the style sets keeps its own; one drawn in a color it left alone keeps the design's.
    expect(merged.suggestions?.text).toBe("#FF0000");
    expect(merged.chatOptions?.chipText).toBe("#005FFF");
    // Without palette changes, the design's own colors stay, not the palette's.
    expect(mergeAgentTheme({ conversation: {} }).message?.userMessageBackground).toBe("#EBEEF1");
  });

  it("draws the person's bubble in the theme's colors", () => {
    const question = previewMessage({ id: "q1", role: "user", text: "Hi" });
    render(
      <AgentThemeProvider style={dark}>
        <UserMessageItem attachments={[]} message={question} text="Hi" />
      </AgentThemeProvider>,
    );

    const text = screen.getByText("Hi");
    expect(StyleSheet.flatten(text.props.style).color).toBe("#FFFFFF");
    expect(backgroundOf(text)).toBe("#27272F");
  });
});
