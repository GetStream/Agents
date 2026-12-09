import { AgentSessionState } from "@stream-io/stream-agents/chat";
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { MessageComposer, MessageComposerState, SpeechToTextButton } from "../src/index.js";
import { FakeSpeechRecognition, installFakeSpeechRecognition, latestRecognition, uninstallFakeSpeechRecognition } from "./fakeSpeechRecognition.js";
import { byLabel, click, queryByLabel, render, typeInto } from "./render.js";

const composerIn = (composer = new MessageComposerState()) => {
  const { container, rerender } = render(<MessageComposer composerState={composer} state={AgentSessionState.preview({ messages: [], reply: null })} />);
  return { container, composer, input: container.querySelector("textarea")!, rerender };
};

describe("SpeechToTextButton", () => {
  afterEach(() => {
    uninstallFakeSpeechRecognition();
    document.documentElement.removeAttribute("lang");
  });

  it("renders nothing in a browser without speech recognition", () => {
    const { container } = composerIn();

    expect(queryByLabel(container, "Start dictation")).toBeUndefined();
    expect(container.querySelector("textarea")).not.toBeNull();
  });

  describe("with speech recognition", () => {
    beforeEach(() => {
      installFakeSpeechRecognition();
    });

    it("listens once pressed, and writes what it hears into the composer as it hears it", () => {
      const { container, input } = composerIn();
      const button = byLabel(container, "Start dictation");
      expect(button.getAttribute("aria-pressed")).toBe("false");

      click(button);
      expect(latestRecognition().starts).toBe(1);
      expect(button.getAttribute("aria-pressed")).toBe("true");
      expect(button.getAttribute("aria-label")).toBe("Stop dictation");

      act(() => latestRecognition().hear(["Book a", false]));
      expect(input.value).toBe("Book a");
      act(() => latestRecognition().hear(["Book a flight", true], [" to Ohrid", false]));
      expect(input.value).toBe("Book a flight to Ohrid");
    });

    it("stops when pressed again", () => {
      const { container } = composerIn();
      click(byLabel(container, "Start dictation"));
      click(byLabel(container, "Stop dictation"));

      expect(latestRecognition().stops).toBe(1);
      expect(byLabel(container, "Start dictation").getAttribute("aria-pressed")).toBe("false");
    });

    it("adds what it hears after what the person typed, and after what they dictated before", () => {
      const { container, input } = composerIn();
      typeInto(input, "Book a flight");

      click(byLabel(container, "Start dictation"));
      act(() => latestRecognition().hear(["to", false]));
      act(() => latestRecognition().hear(["to Ohrid", true]));
      act(() => latestRecognition().stop());
      expect(input.value).toBe("Book a flight to Ohrid");

      click(byLabel(container, "Start dictation"));
      act(() => latestRecognition().hear(["on Friday", true]));
      expect(input.value).toBe("Book a flight to Ohrid on Friday");
    });

    it("listens in the language it is given, else the page's, else American English, for one phrase with live results", () => {
      document.documentElement.lang = "mk-MK";
      render(<SpeechToTextButton lang="de-DE" onTranscript={() => undefined} />);
      expect(latestRecognition().lang).toBe("de-DE");
      expect(latestRecognition().interimResults).toBe(true);
      expect(latestRecognition().continuous).toBe(false);

      render(<SpeechToTextButton onTranscript={() => undefined} />);
      expect(latestRecognition().lang).toBe("mk-MK");

      document.documentElement.removeAttribute("lang");
      render(<SpeechToTextButton onTranscript={() => undefined} />);
      expect(latestRecognition().lang).toBe("en-US");
    });

    it("hands the browser's error code to onError, and says it could not start when the browser refuses", () => {
      const errors: string[] = [];
      const { container } = render(<SpeechToTextButton onError={(error) => errors.push(error)} onTranscript={() => undefined} />);
      click(byLabel(container, "Start dictation"));
      act(() => latestRecognition().fail("not-allowed"));
      expect(byLabel(container, "Start dictation").getAttribute("aria-pressed")).toBe("false");

      latestRecognition().failsToStart = true;
      click(byLabel(container, "Start dictation"));

      expect(errors).toEqual(["not-allowed", "start-failed"]);
    });

    it("keeps one recognizer across renders with new callbacks, calling the latest", () => {
      const heard: string[] = [];
      const { rerender } = render(<SpeechToTextButton onTranscript={(text) => heard.push(`a:${text}`)} />);
      const first = latestRecognition();
      rerender(<SpeechToTextButton onTranscript={(text) => heard.push(`b:${text}`)} />);

      expect(FakeSpeechRecognition.instances).toHaveLength(1);
      expect(first.aborts).toBe(0);
      act(() => first.hear(["hi", true]));
      expect(heard).toEqual(["b:hi"]);
    });

    it("stops showing it listens when its language changes while it listens, and listens again when pressed", () => {
      const { container, rerender } = render(<SpeechToTextButton lang="de-DE" onTranscript={() => undefined} />);
      click(byLabel(container, "Start dictation"));
      const german = latestRecognition();

      rerender(<SpeechToTextButton lang="fr-FR" onTranscript={() => undefined} />);
      expect(german.aborts).toBe(1);
      expect(byLabel(container, "Start dictation").getAttribute("aria-pressed")).toBe("false");

      click(byLabel(container, "Start dictation"));
      expect(latestRecognition().lang).toBe("fr-FR");
      expect(latestRecognition().starts).toBe(1);
    });

    it("lets go of the microphone when it leaves the page", () => {
      const { container, unmount } = render(<SpeechToTextButton onTranscript={() => undefined} />);
      click(byLabel(container, "Start dictation"));

      unmount();
      expect(latestRecognition().aborts).toBe(1);
    });

    it("can't be pressed while disabled", () => {
      const { container } = render(<SpeechToTextButton disabled onTranscript={() => undefined} />);
      click(byLabel(container, "Start dictation"));

      expect(latestRecognition().starts).toBe(0);
    });
  });

  it("uses the prefixed recognizer of Safari and older Chrome", () => {
    installFakeSpeechRecognition({ webkit: true });
    const { container } = render(<SpeechToTextButton onTranscript={() => undefined} />);

    expect(queryByLabel(container, "Start dictation")).toBeDefined();
  });
});
