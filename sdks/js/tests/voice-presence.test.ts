import assert from "node:assert/strict";
import { describe, it } from "node:test";

import type { Turn } from "../src/index.js";
import {
  AudioLevel,
  VoiceCaptionTracker,
  VoiceMeter,
  VoicePresence,
  levelFromRms,
  rootMeanSquare,
  sentenceIn,
} from "../src/video.js";

const idle = { agentAudible: false, personSpeaking: false, state: "idle" as const, skills: [], turn: undefined };
const agent = (text: string, id = "t1"): Turn => ({ id, speaker: "agent", text, at: 0 }) as Turn;
const person = (text: string): Turn => ({ id: "p1", speaker: "participant", text, at: 0 }) as Turn;

describe("VoicePresence", () => {
  it("speaks while the agent is heard, after the phase has settled", () => {
    const presence = new VoicePresence(0);

    assert.equal(presence.step({ ...idle, now: 100, agentAudible: true }).kind, "ready");
    assert.equal(presence.step({ ...idle, now: 500, agentAudible: true }).kind, "speaking");
  });

  it("thinks from the moment the person was heard until the agent's voice starts", () => {
    const presence = new VoicePresence(0);
    const heard = person("Hi");

    presence.step({ ...idle, now: 400, turn: heard });
    assert.equal(presence.step({ ...idle, now: 600, turn: heard }).kind, "thinking");
  });

  it("holds a phase long enough that the glow does not flicker", () => {
    const presence = new VoicePresence(0);
    presence.step({ ...idle, now: 400, personSpeaking: true });
    presence.step({ ...idle, now: 600, personSpeaking: true });

    assert.equal(presence.step({ ...idle, now: 700, agentAudible: true }).kind, "listening");
  });
});

describe("VoiceMeter", () => {
  it("counts a voice as talking through the pauses between words, then lets it go", () => {
    const meter = new VoiceMeter(0.04);

    assert.equal(meter.read(0.5, 0), 0.5);
    assert.equal(meter.read(0.01, 300), 0.01);
    assert.equal(meter.read(0.01, 700), undefined);
  });

  it("ignores room noise that never holds long enough to be somebody talking", () => {
    const meter = new VoiceMeter(0.1, 120);

    assert.equal(meter.read(0.3, 0), undefined);
    assert.equal(meter.read(0.3, 150), 0.3);
  });

  it("says nothing while there is no audio to read", () => {
    assert.equal(new VoiceMeter(0.04).read(null, 0), undefined);
  });
});

describe("sentenceIn", () => {
  it("shows the sentence being said, from after the last one that ended", () => {
    assert.equal(sentenceIn("Hi there. How are you?", 22), "How are you?");
  });

  it("holds back a word until all of it has been said", () => {
    assert.equal(sentenceIn("Two meetings today", 8), "Two");
  });

  it("says nothing before the first word is out", () => {
    assert.equal(sentenceIn("Lisbon", 3), "");
  });
});

describe("VoiceCaptionTracker", () => {
  it("reveals the agent's reply at the pace of its voice, not as it was written", () => {
    const captions = new VoiceCaptionTracker();
    const turn = agent("You have two meetings today and a dentist at five.");

    const caption = captions.update({ turn, agentIsAudible: true, agentIsAnswering: true, now: 1000, elapsed: 1000 });

    assert.deepEqual(caption, { text: "You have two", isPerson: false, isVisible: true });
  });

  it("shows the rest once the agent has stopped for good, so a reply never ends half captioned", () => {
    const captions = new VoiceCaptionTracker();
    const turn = agent("Sure. Done.");

    captions.update({ turn, agentIsAudible: true, agentIsAnswering: true, now: 100, elapsed: 100 });
    const caption = captions.update({ turn, agentIsAudible: false, agentIsAnswering: false, now: 2000, elapsed: 1900 });

    assert.equal(caption?.text, "Done.");
  });

  it("shows what the person said once transcribed, in their own style, and lets it go", () => {
    const captions = new VoiceCaptionTracker();
    const said = person("What's this?");

    assert.deepEqual(captions.update({ turn: said, agentIsAudible: false, agentIsAnswering: false, now: 0, elapsed: 0 }), {
      text: "What's this?",
      isPerson: true,
      isVisible: true,
    });
    assert.equal(captions.update({ turn: said, agentIsAudible: false, agentIsAnswering: false, now: 3000, elapsed: 3000 })?.isVisible, false);
  });

  it("is the same caption while nothing about it changes, so a store holding it publishes nothing", () => {
    const captions = new VoiceCaptionTracker();
    const said = person("What's this?");

    const first = captions.update({ turn: said, agentIsAudible: false, agentIsAnswering: false, now: 0, elapsed: 0 });
    const again = captions.update({ turn: said, agentIsAudible: false, agentIsAnswering: false, now: 33, elapsed: 33 });

    assert.equal(again, first);
  });
});

describe("the level of a voice", () => {
  it("measures the RMS of time-domain samples", () => {
    assert.equal(rootMeanSquare(new Uint8Array([128, 128])), 0);
    assert.equal(rootMeanSquare(new Uint8Array([0, 0])), 1);
    assert.ok(Math.abs(rootMeanSquare(new Uint8Array([192, 64])) - 0.5) < 1e-5);
    assert.equal(rootMeanSquare(new Uint8Array(0)), 0);
  });

  it("cuts room noise and spreads speech across 0 to 1", () => {
    assert.equal(levelFromRms(0.005), 0);
    assert.ok(Math.abs(levelFromRms(0.11) - 0.5) < 1e-5);
    assert.equal(levelFromRms(1), 1);
  });
});

describe("AudioLevel", () => {
  it("reads no level, and throws nothing, where the browser refuses to hear the stream", () => {
    const closed: string[] = [];
    class Refusing {
      state = "running";
      createMediaStreamSource(): never {
        throw new Error("NotSupportedError");
      }
      async close() {
        closed.push("closed");
      }
    }
    const scope = globalThis as { window?: unknown };
    scope.window = { AudioContext: Refusing };
    try {
      const level = new AudioLevel({ getAudioTracks: () => [{}] } as unknown as MediaStream);

      assert.equal(level.read(), null);
      level.stop();
      assert.deepEqual(closed, ["closed"], "the refused context is let go of");
    } finally {
      delete scope.window;
    }
  });
});
