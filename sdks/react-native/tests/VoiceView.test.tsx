/**
 * @jest-environment ./tests/skiaEnvironment.js
 */
import { VoiceState } from "@stream-io/stream-agents/video";
import { PermissionsAndroid, Platform, Text } from "react-native";

import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";

import { VoiceView } from "../src/voice";

jest.mock("@shopify/react-native-skia", () =>
  require("@shopify/react-native-skia/lib/module/mock").Mock((globalThis as { CanvasKit?: unknown }).CanvasKit),
);

jest.mock("@stream-io/video-react-native-sdk", () => ({ callManager: { start: jest.fn(), stop: jest.fn() } }));

const mockCallManager = (
  jest.requireMock("@stream-io/video-react-native-sdk") as { callManager: { start: jest.Mock; stop: jest.Mock } }
).callManager;

afterEach(() => {
  jest.clearAllMocks();
  jest.restoreAllMocks();
});

describe("VoiceView", () => {
  it("routes the call to the speaker before starting it, and hands the audio back on hang-up", async () => {
    const order: string[] = [];
    mockCallManager.start.mockImplementation(() => order.push("speaker"));
    const onHangUp = jest.fn();
    const voice = VoiceState.preview({ phase: { kind: "idle" }, onStart: () => order.push("start") });
    render(<VoiceView onHangUp={onHangUp} voice={voice} />);

    fireEvent.press(screen.getByLabelText("Start voice call"));
    await waitFor(() => expect(order).toEqual(["speaker", "start"]));
    expect(mockCallManager.start).toHaveBeenCalledWith({ audioRole: "communicator", deviceEndpointType: "speaker" });
    expect(screen.getByText("Listening")).toBeTruthy();

    fireEvent.press(screen.getByLabelText("Mute microphone"));
    expect(voice.state.getLatestValue().isMuted).toBe(true);
    expect(screen.getByLabelText("Unmute microphone")).toBeTruthy();

    fireEvent.press(screen.getByLabelText("Hang up"));
    expect(onHangUp).toHaveBeenCalled();
    await waitFor(() => expect(mockCallManager.stop).toHaveBeenCalledTimes(1));
    expect(screen.getByLabelText("Start voice call")).toBeTruthy();
  });

  it("starts by itself with autoStart", async () => {
    const onStart = jest.fn();
    render(<VoiceView autoStart voice={VoiceState.preview({ phase: { kind: "idle" }, onStart })} />);
    await waitFor(() => expect(onStart).toHaveBeenCalledTimes(1));
  });

  it("asks for the microphone on Android, and says why it does not start without it", async () => {
    jest.replaceProperty(Platform, "OS", "android");
    jest.spyOn(PermissionsAndroid, "check").mockResolvedValue(false);
    jest.spyOn(PermissionsAndroid, "request").mockResolvedValue(PermissionsAndroid.RESULTS.DENIED);
    const onStart = jest.fn();
    render(<VoiceView voice={VoiceState.preview({ phase: { kind: "idle" }, onStart })} />);

    fireEvent.press(screen.getByLabelText("Start voice call"));
    expect(await screen.findByText("Microphone permission is required to talk to the agent.")).toBeTruthy();
    expect(PermissionsAndroid.request).toHaveBeenCalledWith(PermissionsAndroid.PERMISSIONS.RECORD_AUDIO);
    expect(onStart).not.toHaveBeenCalled();
    expect(mockCallManager.start).not.toHaveBeenCalled();
  });

  it("does not start the call when it goes while the microphone is being asked for", async () => {
    jest.replaceProperty(Platform, "OS", "android");
    jest.spyOn(PermissionsAndroid, "check").mockResolvedValue(false);
    let answer: (result: string) => void = () => undefined;
    jest.spyOn(PermissionsAndroid, "request").mockReturnValue(
      new Promise((resolve) => {
        answer = resolve as (result: string) => void;
      }),
    );
    const onStart = jest.fn();
    const voice = VoiceState.preview({ phase: { kind: "idle" }, onStart });
    const { unmount } = render(<VoiceView autoStart voice={voice} />);
    await waitFor(() => expect(PermissionsAndroid.request).toHaveBeenCalled());

    act(() => unmount());
    await act(async () => answer(PermissionsAndroid.RESULTS.GRANTED));
    expect(onStart).not.toHaveBeenCalled();
    expect(mockCallManager.start).not.toHaveBeenCalled();
    expect(voice.state.getLatestValue().isActive).toBe(false);
  });

  it("shows what the agent is doing, the caption and a tool's question, and answers it", () => {
    const onDecideTool = jest.fn();
    const voice = VoiceState.preview({
      phase: { kind: "working", skills: ["web_search"] },
      caption: { text: "Let me look that up.", isPerson: false, isVisible: true },
      pendingApproval: {
        request: { id: "call_1", approval: { title: "Send the email?" }, reason: "you asked me to" },
        isSending: false,
        failed: false,
      } as never,
      onDecideTool,
    });
    render(<VoiceView voice={voice} />);

    expect(screen.getByText("Working on web search")).toBeTruthy();
    expect(screen.getByText("Let me look that up.")).toBeTruthy();
    expect(screen.getByText("Send the email?")).toBeTruthy();
    fireEvent.press(screen.getByText("Allow"));
    expect(onDecideTool).toHaveBeenCalledWith("call_1", true);
  });

  it("says which part of the agent failed", () => {
    const voice = VoiceState.preview({
      phase: { kind: "ready" },
      error: { kind: "agent", failure: { context: "tts" } } as never,
    });
    render(<VoiceView voice={voice} />);
    expect(screen.getByText("The agent can't speak right now: its voice isn't working.")).toBeTruthy();
  });

  it("shows the slots it is given in place of its own", () => {
    const TopBar = () => <Text>Back to chat</Text>;
    render(<VoiceView viewFactory={{ TopBar }} voice={VoiceState.preview({ phase: { kind: "ready" } })} />);
    expect(screen.getByText("Back to chat")).toBeTruthy();
    expect(screen.getByLabelText("Hang up")).toBeTruthy();
  });

  it("keeps the call's audio when it goes while the call is up, and hands it back once the call is over", async () => {
    const voice = VoiceState.preview({ phase: { kind: "idle" } });
    const { unmount } = render(<VoiceView voice={voice} />);
    fireEvent.press(screen.getByLabelText("Start voice call"));
    await waitFor(() => expect(mockCallManager.start).toHaveBeenCalled());
    act(() => unmount());
    expect(mockCallManager.stop).not.toHaveBeenCalled();

    act(() => voice.hangUp());
    expect(mockCallManager.stop).toHaveBeenCalledTimes(1);
  });

  it("does not route the audio again for a call that is already up", async () => {
    const voice = VoiceState.preview({ phase: { kind: "idle" } });
    act(() => voice.start());
    render(<VoiceView autoStart voice={voice} />);
    await waitFor(() => expect(screen.getByText("Listening")).toBeTruthy());
    expect(mockCallManager.start).not.toHaveBeenCalled();
  });
});
