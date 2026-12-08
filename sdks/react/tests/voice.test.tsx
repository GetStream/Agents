import type { ToolApprovalRequest } from "@stream-io/stream-agents";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import {
  useAudioLevel,
  type VoiceAgentState,
  VoiceCaptions,
  VoiceControls,
  VoiceGlow,
  VoiceIndicator,
  VoiceToolApprovalCard,
  type VoiceVisual,
} from "../src/voice.js";
import { levelFromRms, rootMeanSquare } from "../src/voice/useAudioLevel.js";
import { SET_BY_THE_VIEWS } from "./glowProperties.js";
import { buttonsNamed, byLabel, click, queryByLabel, render, waitFor } from "./render.js";

const STATES: readonly [VoiceAgentState, string][] = [
  ["idle", "Ready"],
  ["connecting", "Connecting"],
  ["listening", "Listening"],
  ["thinking", "Thinking"],
  ["speaking", "Speaking"],
];

const visualOf = (container: HTMLElement) => {
  const visuals = container.querySelectorAll('[role="img"]');
  expect(visuals).toHaveLength(1);
  return visuals[0] as HTMLElement;
};

describe("VoiceIndicator", () => {
  it.each<[VoiceVisual, string]>([
    ["glow", "str-agents__voice-glow"],
    ["wave", "str-agents__voice-wave"],
  ])("draws the %s for each state, named for it, without starting over", (visual, block) => {
    const { container, rerender } = render(<VoiceIndicator label="Ready" state="idle" visual={visual} />);
    const first = visualOf(container);

    for (const [state, label] of STATES) {
      rerender(<VoiceIndicator label={label} state={state} visual={visual} />);
      const shown = visualOf(container);

      expect(shown.classList.contains(block)).toBe(true);
      expect(shown.dataset.state).toBe(state);
      expect(shown.getAttribute("aria-label")).toBe(`Voice agent: ${label}`);
      expect(container.querySelector(".str-agents__voice-indicator__label")?.textContent).toBe(label);
      // The same element: a new state eases the motion it has, rather than drawing a new visual.
      expect(shown).toBe(first);
    }
  });

  it("draws the glow in CSS where the browser has no WebGL", () => {
    const { container } = render(<VoiceIndicator label="" state="speaking" />);

    expect(visualOf(container).dataset.rendering).toBe("css");
  });

  it("leaves the label out when asked to", () => {
    const { container } = render(<VoiceIndicator label="Listening" showStatusLabel={false} state="listening" />);

    expect(container.querySelector(".str-agents__voice-indicator__label")).toBeNull();
  });
});

describe("VoiceGlow", () => {
  it("sets on its elements every custom property the stylesheet leaves to it", async () => {
    const { container } = render(<VoiceGlow audioLevel={() => 0.5} rendering="css" state="speaking" />);
    const setProperties = () =>
      new Set(
        [...container.querySelectorAll<HTMLElement>("[style]")].flatMap((element) =>
          [...(element.getAttribute("style") ?? "").matchAll(/(--str-agents__[\w-]+)\s*:/g)].map((match) => match[1] ?? ""),
        ),
      );

    // A property the stylesheet reads that no view sets would leave the glow unpainted.
    await waitFor(() => expect([...SET_BY_THE_VIEWS].filter((name) => !setProperties().has(name))).toEqual([]));
  });
});

describe("VoiceControls", () => {
  const Call = ({ failed = false }: { failed?: boolean }) => {
    const [isActive, setActive] = useState(false);
    const [isMuted, setMuted] = useState(false);
    return (
      <VoiceControls
        canMute={isActive}
        failed={failed}
        isActive={isActive}
        isMuted={isMuted}
        onHangUp={() => setActive(false)}
        onStart={() => setActive(true)}
        onToggleMute={() => setMuted((muted) => !muted)}
      />
    );
  };

  it("starts the call, mutes and unmutes the microphone, and hangs up", () => {
    const { container } = render(<Call />);
    expect(byLabel(container, "Start voice call").textContent).toBe("Talk");
    expect(queryByLabel(container, "Hang up")).toBeUndefined();

    click(byLabel(container, "Start voice call"));
    const mute = byLabel(container, "Mute microphone");
    expect(mute.getAttribute("aria-pressed")).toBe("false");
    expect(queryByLabel(container, "Start voice call")).toBeUndefined();

    click(mute);
    expect(byLabel(container, "Unmute microphone").getAttribute("aria-pressed")).toBe("true");

    click(byLabel(container, "Hang up"));
    expect(byLabel(container, "Start voice call")).toBeTruthy();
    expect(queryByLabel(container, "Unmute microphone")).toBeUndefined();
  });

  it("offers to retry once joining failed", () => {
    const { container } = render(<Call failed />);

    expect(byLabel(container, "Retry voice call").textContent).toBe("Retry");
  });

  it("offers no call to start once its session has ended", () => {
    const { container } = render(
      <VoiceControls
        canMute={false}
        canStart={false}
        failed={false}
        isActive={false}
        isMuted={false}
        onHangUp={() => undefined}
        onStart={() => undefined}
        onToggleMute={() => undefined}
      />,
    );

    expect((byLabel(container, "Start voice call") as HTMLButtonElement).disabled).toBe(true);
  });

  it("keeps the microphone button off until the call can be muted", () => {
    const { container } = render(
      <VoiceControls
        canMute={false}
        failed={false}
        isActive
        isMuted={false}
        onHangUp={() => undefined}
        onStart={() => undefined}
        onToggleMute={() => undefined}
      />,
    );

    expect((byLabel(container, "Mute microphone") as HTMLButtonElement).disabled).toBe(true);
    expect((byLabel(container, "Hang up") as HTMLButtonElement).disabled).toBe(false);
  });
});

describe("VoiceCaptions", () => {
  const textOf = (container: HTMLElement) => container.querySelector(".str-agents__voice-captions__text") as HTMLElement;

  it("shows the person's words apart from the agent's", () => {
    const { container, rerender } = render(<VoiceCaptions caption={{ text: "What's this?", isPerson: true }} isVisible />);
    expect(textOf(container).textContent).toBe("What's this?");
    expect(textOf(container).classList.contains("str-agents__voice-captions__text--person")).toBe(true);

    rerender(<VoiceCaptions caption={{ text: "A heron.", isPerson: false }} isVisible />);
    expect(textOf(container).textContent).toBe("A heron.");
    expect(textOf(container).classList.contains("str-agents__voice-captions__text--person")).toBe(false);
  });

  it("fades a caption out without dropping its words mid-fade", () => {
    const { container } = render(<VoiceCaptions caption={{ text: "A heron.", isPerson: false }} isVisible={false} />);

    expect(textOf(container).classList.contains("str-agents__voice-captions__text--visible")).toBe(false);
    expect(textOf(container).textContent).toBe("A heron.");
  });
});

describe("VoiceToolApprovalCard", () => {
  const request: ToolApprovalRequest = {
    id: "call-1",
    name: "share_location",
    arguments: "{}",
    approval: { title: "Share your location?", message: "Your city only.", allowTitle: "Share", declineTitle: "Not now" },
    reason: "to find a table nearby",
  };

  const Asking = ({ sendFails }: { sendFails: boolean }) => {
    const [answer, setAnswer] = useState<boolean>();
    if (answer !== undefined) return <p>{answer ? "allowed" : "declined"}</p>;
    return (
      <VoiceToolApprovalCard
        onDecide={(allowed) => {
          if (sendFails) throw new Error("offline");
          setAnswer(allowed);
        }}
        request={request}
      />
    );
  };

  it("asks the tool's question with the agent's reason and its own answers", () => {
    const { container } = render(<Asking sendFails={false} />);

    expect(container.textContent).toContain("Share your location?");
    expect(container.textContent).toContain("To find a table nearby.");
    expect(container.textContent).toContain("Your city only.");
    expect(buttonsNamed(container, "Share")).toHaveLength(1);

    click(buttonsNamed(container, "Not now")[0]!);
    expect(container.textContent).toBe("declined");
  });

  it("says an answer was not sent and lets the person answer again", () => {
    const { container } = render(<Asking sendFails />);

    click(buttonsNamed(container, "Share")[0]!);

    expect(container.querySelector('[role="alert"]')?.textContent).toBe("Your answer couldn't be sent. Try again.");
    expect((buttonsNamed(container, "Share")[0] as HTMLButtonElement).disabled).toBe(false);
  });
});

describe("useAudioLevel", () => {
  // Ported from stream-chat-react's useAudioLevel tests, but those that need an AudioContext.
  it("measures the RMS of time-domain samples", () => {
    expect(rootMeanSquare(new Uint8Array([128, 128]))).toBe(0);
    expect(rootMeanSquare(new Uint8Array([0, 0]))).toBe(1);
    expect(rootMeanSquare(new Uint8Array([192, 64]))).toBeCloseTo(0.5, 5);
    expect(rootMeanSquare(new Uint8Array(0))).toBe(0);
  });

  it("cuts room noise and spreads speech across 0 to 1", () => {
    expect(levelFromRms(0.005)).toBe(0);
    expect(levelFromRms(0.11)).toBeCloseTo(0.5, 5);
    expect(levelFromRms(1)).toBe(1);
  });

  it("reads no level without a stream", () => {
    let read: (() => number | null) | undefined;
    const Reader = () => {
      read = useAudioLevel(null);
      return null;
    };
    render(<Reader />);

    expect(read?.()).toBeNull();
  });
});
