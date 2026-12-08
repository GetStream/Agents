import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react-native";
import { createRef } from "react";
import { Linking, StyleSheet } from "react-native";

import { AITypingIndicatorView } from "../src/message/AITypingIndicatorView";
import {
  StreamingMessageView,
  type StreamingMessageViewRef,
  useStreamingMessage,
} from "../src/message/StreamingMessageView";
import { AgentThemeProvider } from "../src/theme";

describe("useStreamingMessage", () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it("keeps up with what arrives when no pace is given", () => {
    const { result, rerender } = renderHook(({ text }: { text: string }) => useStreamingMessage({ text }), {
      initialProps: { text: "" },
    });
    const chunk = "x".repeat(250);
    rerender({ text: chunk });
    act(() => {
      jest.advanceTimersByTime(16);
    });
    // 250 letters in 0.4 seconds: 10 a frame.
    expect(result.current.streamedMessageText).toHaveLength(10);
    expect(result.current.isWriting).toBe(true);

    act(() => {
      jest.advanceTimersByTime(420);
    });
    expect(result.current.streamedMessageText).toBe(chunk);
    expect(result.current.isWriting).toBe(false);
  });

  it("types at least a letter a frame when little arrives", () => {
    const { result, rerender } = renderHook(({ text }: { text: string }) => useStreamingMessage({ text }), {
      initialProps: { text: "Hi" },
    });
    rerender({ text: "Hi there" });
    act(() => {
      jest.advanceTimersByTime(16);
    });
    expect(result.current.streamedMessageText).toBe("Hi ");
  });

  it("shows the whole text at once when the animation is skipped", () => {
    const { result, rerender } = renderHook(
      ({ text }: { text: string }) => useStreamingMessage({ letterInterval: 50, renderingLetterCount: 1, text }),
      { initialProps: { text: "" } },
    );
    rerender({ text: "A long answer" });
    act(() => result.current.skipAnimation());
    expect(result.current.streamedMessageText).toBe("A long answer");
    expect(result.current.isWriting).toBe(false);
  });

  it("renders the initial text immediately and animates text appended later", () => {
    const { result, rerender } = renderHook(
      ({ text }: { text: string }) => useStreamingMessage({ letterInterval: 10, renderingLetterCount: 2, text }),
      { initialProps: { text: "Hello" } },
    );
    expect(result.current.streamedMessageText).toBe("Hello");

    rerender({ text: "Hello world" });
    act(() => {
      jest.advanceTimersByTime(10);
    });
    expect(result.current.streamedMessageText).toBe("Hello w");

    act(() => {
      jest.advanceTimersByTime(100);
    });
    expect(result.current.streamedMessageText).toBe("Hello world");
  });

  it("shows another text at once rather than typing it out", () => {
    const { result, rerender } = renderHook(
      ({ text }: { text: string }) => useStreamingMessage({ letterInterval: 10, renderingLetterCount: 2, text }),
      { initialProps: { text: "Hi" } },
    );

    // As when a list reuses the view for another, longer message.
    rerender({ text: "Goodbye, and thanks for all the fish" });
    expect(result.current.streamedMessageText).toBe("Goodbye, and thanks for all the fish");
    act(() => {
      jest.advanceTimersByTime(100);
    });
    expect(result.current.streamedMessageText).toBe("Goodbye, and thanks for all the fish");

    // And one shorter than what was shown.
    rerender({ text: "Bye" });
    expect(result.current.streamedMessageText).toBe("Bye");

    // Text added to the end of it is still typed out.
    rerender({ text: "Bye now" });
    act(() => {
      jest.advanceTimersByTime(10);
    });
    expect(result.current.streamedMessageText).toBe("Bye n");
  });

  it("says whether text is still being typed out", () => {
    const { result, rerender } = renderHook(
      ({ text }: { text: string }) => useStreamingMessage({ letterInterval: 10, renderingLetterCount: 2, text }),
      { initialProps: { text: "Hello" } },
    );
    expect(result.current.isWriting).toBe(false);

    rerender({ text: "Hello world" });
    expect(result.current.isWriting).toBe(true);
    act(() => {
      jest.advanceTimersByTime(100);
    });
    expect(result.current.isWriting).toBe(false);

    // Another text shows at once, so nothing is being typed.
    rerender({ text: "Bye" });
    expect(result.current.isWriting).toBe(false);
  });

  it("optimistically closes a code fence while it is being streamed", () => {
    const { result, rerender } = renderHook(
      ({ text }: { text: string }) => useStreamingMessage({ letterInterval: 10, renderingLetterCount: 4, text }),
      { initialProps: { text: "" } },
    );

    rerender({ text: "```js\ncode" });
    act(() => {
      jest.advanceTimersByTime(10);
    });
    expect(result.current.streamedMessageText).toBe("```j```");
  });
});

describe("StreamingMessageView", () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it("reports when it starts and stops typing", () => {
    const writing: boolean[] = [];
    const onWritingChange = (isWriting: boolean) => void writing.push(isWriting);
    const { rerender } = render(
      <StreamingMessageView letterInterval={10} onWritingChange={onWritingChange} text="Hi" />,
    );
    rerender(<StreamingMessageView letterInterval={10} onWritingChange={onWritingChange} text="Hi there, friend" />);
    act(() => {
      jest.advanceTimersByTime(200);
    });

    expect(writing).toEqual([false, true, false]);
    expect(screen.getByText("Hi there, friend")).toBeTruthy();
  });

  it("shows the whole text at once when its ref skips the animation", () => {
    const ref = createRef<StreamingMessageViewRef>();
    const { rerender } = render(<StreamingMessageView ref={ref} letterInterval={1000} text="Hi" />);
    rerender(<StreamingMessageView ref={ref} letterInterval={1000} text="Hi there, friend" />);
    expect(screen.queryByText("Hi there, friend")).toBeNull();

    act(() => ref.current?.skipAnimation());
    expect(screen.getByText("Hi there, friend")).toBeTruthy();
  });

  it("renders markdown and gives a link pressed, linkified from plain text, to onLink", () => {
    const opened: string[] = [];
    render(<StreamingMessageView onLink={(url) => void opened.push(url)} text={"**Hi** see getstream.io"} />);

    expect(screen.getByText("Hi")).toBeTruthy();
    fireEvent.press(screen.getByText("getstream.io"));
    expect(opened).toEqual(["http://getstream.io"]);
  });

  describe("without onLink", () => {
    const { canOpenURL, openURL } = Linking;
    const opened: string[] = [];
    let canOpen = true;
    // Linking's answer to whether it can open the link, once asked.
    let answer: Promise<boolean> | undefined;

    beforeEach(() => {
      opened.length = 0;
      answer = undefined;
      Linking.canOpenURL = () => {
        answer = Promise.resolve(canOpen);
        return answer;
      };
      Linking.openURL = async (url) => void opened.push(url);
    });

    afterEach(() => {
      Linking.canOpenURL = canOpenURL;
      Linking.openURL = openURL;
    });

    it("opens a link pressed with Linking", async () => {
      canOpen = true;
      render(<StreamingMessageView text={"see getstream.io"} />);

      fireEvent.press(screen.getByText("getstream.io"));

      await waitFor(() => expect(opened).toEqual(["http://getstream.io"]));
    });

    it("leaves a link the device cannot open unopened", async () => {
      canOpen = false;
      render(<StreamingMessageView text={"see getstream.io"} />);

      fireEvent.press(screen.getByText("getstream.io"));

      // What follows the answer runs before this await resumes, as it was chained first.
      await answer;
      expect(answer).toBeDefined();
      expect(opened).toEqual([]);
    });

    it("opens only the web and email links the agent wrote, never another app's", async () => {
      canOpen = true;
      render(
        <StreamingMessageView
          text={
            "[Call us](tel:+123), [text us](sms:+123), [pay](otherapp://pay?to=1), [the file](file:///etc/hosts), " +
            "[write](mailto:hi@example.com) or [read](https://getstream.io/docs)"
          }
        />,
      );

      for (const label of ["Call us", "text us", "pay", "the file", "write", "read"]) {
        fireEvent.press(screen.getByText(label));
      }

      await waitFor(() => expect(opened).toEqual(["mailto:hi@example.com", "https://getstream.io/docs"]));
    });
  });
});

describe("AITypingIndicatorView", () => {
  it("announces what the agent is doing, in the theme's text style over its own", () => {
    render(
      <AgentThemeProvider style={{ aiTypingIndicatorView: { text: { color: "rgb(1, 2, 3)" } } }}>
        <AITypingIndicatorView text="Thinking..." />
      </AgentThemeProvider>,
    );

    const text = screen.getByText("Thinking...");
    expect(text.props.accessibilityLiveRegion).toBe("polite");
    expect(StyleSheet.flatten(text.props.style)).toMatchObject({ color: "rgb(1, 2, 3)" });
  });
});
