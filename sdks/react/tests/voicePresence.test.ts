// @vitest-environment node
import type { Turn } from "@stream-io/stream-agents";
import type { VoiceState } from "@stream-io/stream-agents/video";
import { describe, expect, it } from "vitest";

import { defaultAgentStrings } from "../src/strings.js";
import { sentenceIn, VoiceCaptionTracker } from "../src/voice/captions.js";
import { phaseLabel, troubleText, visualizationState, VoicePresence } from "../src/voice/presence.js";
import { VoiceMeter } from "../src/voice/voiceMeter.js";
import { callProgress } from "../src/voice/VoiceView.js";

// Ported from the React assistant's presence, captions and meter tests.

const idle = { agentAudible: false, personSpeaking: false, state: "idle" as const, skills: [], turn: undefined };
const agent = (text: string, id = "t1"): Turn => ({ id, speaker: "agent", text, at: 0 });
const person = (text: string): Turn => ({ id: "p1", speaker: "participant", text, at: 0 });

describe("VoicePresence", () => {
  it("speaks while the agent is heard, after the phase has settled", () => {
    const presence = new VoicePresence(0);

    expect(presence.step({ ...idle, now: 100, agentAudible: true }).kind).toBe("ready");
    expect(presence.step({ ...idle, now: 500, agentAudible: true }).kind).toBe("speaking");
  });

  it("thinks from the moment the person was heard until the agent's voice starts", () => {
    const presence = new VoicePresence(0);
    const heard = person("Hi");

    presence.step({ ...idle, now: 400, turn: heard });
    expect(presence.step({ ...idle, now: 600, turn: heard }).kind).toBe("thinking");
  });

  it("holds a phase long enough that the glow does not flicker", () => {
    const presence = new VoicePresence(0);
    presence.step({ ...idle, now: 400, personSpeaking: true });
    presence.step({ ...idle, now: 600, personSpeaking: true });

    expect(presence.step({ ...idle, now: 700, agentAudible: true }).kind).toBe("listening");
  });

  it("says what skills are working on, in words, and moves the visual as thinking", () => {
    const working = { kind: "working", skills: ["trip_planning", "recall"] } as const;

    expect(phaseLabel(working, defaultAgentStrings)).toBe("Working on trip planning and recall");
    expect(phaseLabel({ kind: "ready" }, defaultAgentStrings)).toBe("Ready");
    expect(visualizationState(working)).toBe("thinking");
    expect(visualizationState({ kind: "ready" })).toBe("idle");
  });

  it("names the part of the agent that failed, in words the person needs", () => {
    expect(troubleText("stt", defaultAgentStrings)).toContain("can't hear you");
    expect(troubleText("tts", defaultAgentStrings)).toContain("can't speak");
    expect(troubleText("sts", defaultAgentStrings)).toBe(troubleText("llm", defaultAgentStrings));
    expect(troubleText("", defaultAgentStrings)).toBe("Something went wrong on the agent's side.");
  });
});

describe("VoiceMeter", () => {
  it("counts a voice as talking through the pauses between words, then lets it go", () => {
    const meter = new VoiceMeter(0.04);

    expect(meter.read(0.5, 0)).toBe(0.5);
    expect(meter.read(0.01, 300)).toBe(0.01);
    expect(meter.read(0.01, 700)).toBeUndefined();
  });

  it("ignores room noise that never holds long enough to be somebody talking", () => {
    const meter = new VoiceMeter(0.1, 120);

    expect(meter.read(0.3, 0)).toBeUndefined();
    expect(meter.read(0.3, 150)).toBe(0.3);
  });

  it("says nothing while there is no audio to read", () => {
    expect(new VoiceMeter(0.04).read(null, 0)).toBeUndefined();
  });
});

describe("sentenceIn", () => {
  it("shows the sentence being said, from after the last one that ended", () => {
    expect(sentenceIn("Hi there. How are you?", 22)).toBe("How are you?");
  });

  it("holds back a word until all of it has been said", () => {
    expect(sentenceIn("Two meetings today", 8)).toBe("Two");
  });

  it("says nothing before the first word is out", () => {
    expect(sentenceIn("Lisbon", 3)).toBe("");
  });
});

describe("VoiceCaptionTracker", () => {
  it("reveals the agent's reply at the pace of its voice, not as it was written", () => {
    const captions = new VoiceCaptionTracker();
    const turn = agent("You have two meetings today and a dentist at five.");

    captions.update({ turn, agentIsAudible: true, agentIsAnswering: true, now: 1000, elapsed: 1000 });

    expect(captions.caption?.text).toBe("You have two");
    expect(captions.isVisible).toBe(true);
  });

  it("shows the rest once the agent has stopped for good, so a reply never ends half captioned", () => {
    const captions = new VoiceCaptionTracker();
    const turn = agent("Sure. Done.");

    captions.update({ turn, agentIsAudible: true, agentIsAnswering: true, now: 100, elapsed: 100 });
    captions.update({ turn, agentIsAudible: false, agentIsAnswering: false, now: 2000, elapsed: 1900 });

    expect(captions.caption?.text).toBe("Done.");
  });

  it("shows what the person said once transcribed, in their own style, and lets it go", () => {
    const captions = new VoiceCaptionTracker();

    captions.update({ turn: person("What's this?"), agentIsAudible: false, agentIsAnswering: false, now: 0, elapsed: 0 });
    expect(captions.caption).toEqual({ text: "What's this?", isPerson: true });
    expect(captions.isVisible).toBe(true);

    captions.update({ turn: person("What's this?"), agentIsAudible: false, agentIsAnswering: false, now: 3000, elapsed: 3000 });
    expect(captions.isVisible).toBe(false);
  });
});

describe("callProgress", () => {
  // Only whether there is a call matters here, not what it is.
  const call = {} as NonNullable<VoiceState["call"]>;
  const failure = new Error("the call could not be joined") as NonNullable<VoiceState["failure"]>;

  it("is on the call whenever the call says so, though this view never asked to join", () => {
    expect(callProgress({ call, failure: undefined }, false, true)).toEqual({
      isOnCall: true,
      isJoining: false,
      isActive: true,
      canStart: true,
      failed: false,
    });
  });

  it("stays on the call when the microphone fails during it", () => {
    expect(callProgress({ call, failure }, false, true)).toMatchObject({ isActive: true, failed: false });
  });

  it("goes back to the start once a join ends without a call, or the call ends", () => {
    expect(callProgress({ call: undefined, failure: undefined }, false, true)).toEqual({
      isOnCall: false,
      isJoining: false,
      isActive: false,
      canStart: true,
      failed: false,
    });
  });

  it("joins again after a failure, and offers to retry once that join is over", () => {
    expect(callProgress({ call: undefined, failure }, true, true)).toMatchObject({ isJoining: true, isActive: true, failed: false });
    expect(callProgress({ call: undefined, failure }, false, true)).toMatchObject({ isJoining: false, isActive: false, failed: true });
  });

  it("offers no call to start, nor to retry, once the session has ended", () => {
    expect(callProgress({ call: undefined, failure: undefined }, false, false)).toMatchObject({ isActive: false, canStart: false });
    expect(callProgress({ call: undefined, failure }, false, false)).toMatchObject({ canStart: false, failed: false });
  });
});
