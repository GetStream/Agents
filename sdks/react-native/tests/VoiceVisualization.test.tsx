/**
 * @jest-environment ./tests/skiaEnvironment.js
 */
import type { ReactNode } from "react";
import { AccessibilityInfo, Pressable } from "react-native";

import type { SkPath } from "@shopify/react-native-skia";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react-native";
import type { ReactTestRendererJSON, ReactTestRendererNode } from "react-test-renderer";

import { AgentStringsProvider } from "../src/strings";
import { type AgentTheme, AgentThemeProvider, type DeepPartial } from "../src/theme";
import { VoiceGlow, VoiceWave, type VoiceVisualizationProps } from "../src/voice";
import { getGlowEffect } from "../src/voice/glowShader";
import { rgbToHsv } from "../src/voice/palette";
import { GLOW_STYLE, WAVE_STYLE } from "../src/voice/styles";
import { useVoiceVisualization } from "../src/voice/useVoiceVisualization";
import { waveColors, wavePath } from "../src/voice/waveGeometry";

// Skia's own mock, drawing with CanvasKit (loaded by the environment above) rather than the GPU.
jest.mock("@shopify/react-native-skia", () =>
  require("@shopify/react-native-skia/lib/module/mock").Mock((globalThis as { CanvasKit?: unknown }).CanvasKit),
);

const themed =
  (style?: DeepPartial<AgentTheme>) =>
  ({ children }: { children: ReactNode }) => (
    <AgentThemeProvider {...(style ? { style } : {})}>{children}</AgentThemeProvider>
  );

const layout = (width: number, height: number) => ({
  nativeEvent: { layout: { height, width, x: 0, y: 0 } },
});

/** The elements of `type` drawn, such as Skia's `skShader`. */
const drawn = (type: string) => {
  const found: ReactTestRendererJSON[] = [];
  const visit = (node: ReactTestRendererNode) => {
    if (typeof node === "string") return;
    if (node.type === type) found.push(node);
    node.children?.forEach(visit);
  };
  const root = screen.toJSON();
  (Array.isArray(root) ? root : root ? [root] : []).forEach(visit);
  return found;
};

const renderVisualization = (
  props: Partial<VoiceVisualizationProps> = {},
  style?: DeepPartial<AgentTheme>,
  visualStyle = GLOW_STYLE,
) =>
  renderHook((hookProps: VoiceVisualizationProps) => useVoiceVisualization(hookProps, visualStyle), {
    initialProps: { state: "idle", ...props },
    wrapper: themed(style),
  });

const hueOf = (color: [number, number, number]) => rgbToHsv(color).hue;

describe("VoiceGlow and VoiceWave", () => {
  it.each([
    ["VoiceGlow", VoiceGlow],
    ["VoiceWave", VoiceWave],
  ])("%s names itself and its state, as on iOS and Android", (_, Component) => {
    const { rerender } = render(<Component state="idle" />);

    const root = screen.getByLabelText("Voice agent");
    expect(root.props.accessibilityRole).toBe("image");
    expect(root.props.accessibilityValue).toEqual({ text: "Ready" });

    rerender(<Component state="speaking" />);
    expect(screen.getByLabelText("Voice agent").props.accessibilityValue).toEqual({ text: "Speaking" });
  });

  it("takes a label and value of its own", () => {
    render(<VoiceGlow accessibilityLabel="Assistant" accessibilityValue={{ text: "Talking" }} state="speaking" />);

    expect(screen.getByLabelText("Assistant").props.accessibilityValue).toEqual({ text: "Talking" });
  });

  it("reads translated state values", () => {
    render(<VoiceGlow state="thinking" stateLabels={{ thinking: "Denkt nach" }} />);

    expect(screen.getByLabelText("Voice agent").props.accessibilityValue).toEqual({ text: "Denkt nach" });
  });

  it("reads its label and states from the strings", () => {
    render(
      <AgentStringsProvider strings={{ voiceAgentLabel: "Sprachagent", voiceListening: "Hört zu" }}>
        <VoiceWave state="listening" />
      </AgentStringsProvider>,
    );

    expect(screen.getByLabelText("Sprachagent").props.accessibilityValue).toEqual({ text: "Hört zu" });
  });

  it.each([
    ["VoiceGlow", VoiceGlow, "skShader"],
    ["VoiceWave", VoiceWave, "skPath"],
  ])("%s draws once it has a size", (_, Component, shape) => {
    render(<Component state="thinking" />);
    expect(drawn(shape)).toHaveLength(0);

    fireEvent(screen.getByLabelText("Voice agent"), "layout", layout(300, 200));

    expect(drawn(shape)).toHaveLength(1);
    expect(screen.getByTestId("voice-visualization-hit-area")).toBeTruthy();
  });

  it("draws the glow with its shader, which Skia compiles once for every glow", () => {
    const effect = getGlowEffect();
    expect(effect).not.toBeNull();
    expect(getGlowEffect()).toBe(effect);

    render(<VoiceGlow state="idle" />);
    fireEvent(screen.getByLabelText("Voice agent"), "layout", layout(300, 300));

    expect(drawn("skShader")[0]?.props.source).toBe(effect);
  });

  it("lets a press on the shape reach a parent", () => {
    let presses = 0;
    render(
      <Pressable onPress={() => presses++}>
        <VoiceGlow state="idle" />
      </Pressable>,
    );
    fireEvent(screen.getByLabelText("Voice agent"), "layout", layout(300, 300));

    const hitArea = screen.getByTestId("voice-visualization-hit-area");
    fireEvent(hitArea, "touchEnd", { nativeEvent: { locationX: 96, locationY: 96 } });
    fireEvent.press(hitArea);

    expect(presses).toBe(1);
  });

  it("keeps the touch area as a real view, so taps on the shape land", () => {
    render(<VoiceWave state="idle" />);
    fireEvent(screen.getByLabelText("Voice agent"), "layout", layout(300, 200));

    expect(screen.getByTestId("voice-visualization-hit-area").props.collapsable).toBe(false);
  });
});

describe("voice visualization motion", () => {
  it("uses its own colors first", () => {
    const { result } = renderVisualization({ colors: ["#ff0000", "nope", "#00ff00"] });

    expect(result.current.driver.value.colors[0]?.hue).toBe(hueOf([1, 0, 0]));
    expect(result.current.driver.value.colors[1]?.hue).toBe(hueOf([0, 1, 0]));
    expect(result.current.driver.value.count).toBe(2);
  });

  it("falls back to the theme, then to the default accent", () => {
    const fromTheme = renderVisualization({ colors: [] }, { voiceVisualization: { colors: ["#00ff00"] } });
    expect(fromTheme.result.current.driver.value.colors[0]?.hue).toBe(hueOf([0, 1, 0]));

    const fallback = renderVisualization({ colors: ["nope"] }, { voiceVisualization: { colors: ["also-nope"] } });
    expect(fallback.result.current.driver.value.colors[0]?.hue).toBe(hueOf([0, 95 / 255, 1]));
  });

  it("draws for a dark backdrop", () => {
    const light = renderVisualization({}, { voiceVisualization: { backdropColor: "#ffffff" } });
    const dark = renderVisualization({}, { voiceVisualization: { backdropColor: "#101010" } });

    expect(light.result.current.dark.value).toBe(0);
    expect(dark.result.current.dark.value).toBe(1);
  });

  it("takes the wave’s smooth level response and the glow’s steady one", () => {
    const glow = renderVisualization({}, undefined, GLOW_STYLE);
    const wave = renderVisualization({}, undefined, WAVE_STYLE);

    expect(glow.result.current.driver.value.levelResponse).toBe(GLOW_STYLE.levelResponse);
    expect(wave.result.current.driver.value.levelResponse).toBe(WAVE_STYLE.levelResponse);
  });

  it("bounces on a tap, unless motion is reduced", async () => {
    // One with the system's Reduce Motion on, one with it off.
    const isReduceMotionEnabled = AccessibilityInfo.isReduceMotionEnabled;
    AccessibilityInfo.isReduceMotionEnabled = () => Promise.resolve(true);
    let reduced: ReturnType<typeof renderVisualization>;
    try {
      reduced = renderVisualization();
      // Lets the setting's promise and the effects it sets off settle.
      await act(async () => {});
    } finally {
      AccessibilityInfo.isReduceMotionEnabled = isReduceMotionEnabled;
    }
    const motion = renderVisualization();
    await act(async () => {});

    act(() => {
      reduced.result.current.tap(0.1, 0.1);
      motion.result.current.tap(0.1, 0.1);
    });

    // Taps run on the UI thread in order: once the second has landed, so has the first.
    await waitFor(() => expect(motion.result.current.driver.value.tapX).toBe(0.1));
    expect(motion.result.current.driver.value.tapAge).toBeLessThan(1);
    expect(reduced.result.current.driver.value.tapX).not.toBe(0.1);
    expect(reduced.result.current.driver.value.tapAge).toBeGreaterThan(1);
  });

  it("draws the wave as one stroke with its ends faded out", () => {
    const { result } = renderVisualization({ state: "speaking" }, undefined, WAVE_STYLE);
    const d = result.current.driver.value;

    const path: SkPath = wavePath(d, 300, 200);
    expect(path.countPoints()).toBe(161);
    expect(path.getPoint(0).x).toBeCloseTo(150 - 0.42 * 200, 4);
    expect(path.getPoint(160).x).toBeCloseTo(150 + 0.42 * 200, 4);

    const stops = waveColors(d, 0);
    expect(stops).toHaveLength(13);
    expect(stops[0]?.[3]).toBe(0);
    expect(stops[12]?.[3]).toBe(0);
    expect(stops[6]?.[3]).toBeCloseTo(1, 4);
  });
});
