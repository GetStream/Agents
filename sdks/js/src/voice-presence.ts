import type { Turn } from "./conversation.js";
import type { SessionActivity } from "./state-types.js";

/**
 * Where a call with an agent is, as a screen shows it: the counterpart of the Swift and Kotlin
 * SDKs' `CallConnectionState`.
 *
 * - `idle`: no call, before one is started and after it is hung up.
 * - `connecting`: the agent is being put on the call and this device is joining it.
 * - `ready`: on the call, nobody talking and the agent waiting to be spoken to.
 * - `listening`: the person is talking, or the agent is transcribing what they said.
 * - `thinking`: the agent is answering, or its reply is written and its voice is on its way.
 * - `working`: the agent's skills are working, named in `skills`.
 * - `speaking`: the agent is heard on the call.
 * - `failed`: the call could not be joined, or went; `VoiceState`'s `error` says why.
 */
export type VoicePhase =
  | { readonly kind: "idle" }
  | { readonly kind: "connecting" }
  | { readonly kind: "ready" }
  | { readonly kind: "listening" }
  | { readonly kind: "thinking" }
  | { readonly kind: "working"; readonly skills: readonly string[] }
  | { readonly kind: "speaking" }
  | { readonly kind: "failed" };

/** What the agent is doing while this device is on the call. */
export type OnCallPhase = Extract<VoicePhase, { readonly kind: "ready" | "listening" | "thinking" | "working" | "speaking" }>;

/** The least time a phase is shown before the glow moves on. */
const MIN_PHASE_MS = 400;
/** How long a new phase has to hold before it is shown. */
const SETTLE_MS = 150;
/** How long the line has to stay quiet before the glow goes back to ready. */
const READY_SETTLE_MS = 800;
/** How long a written reply waits for its voice before the glow stops thinking. */
const AWAIT_VOICE_MS = 10_000;

const READY: OnCallPhase = Object.freeze({ kind: "ready" });

/**
 * Who is talking and what the agent is doing, a phase at a time: the Swift SDK's `VoicePhases`.
 *
 * The agent speaking comes from its audio, since a reply is written before it is spoken. The
 * person speaking comes from the call, which marks them speaking from the audio it sends after
 * echo cancellation. From the moment the person has been heard until the agent's voice starts,
 * the agent is thinking, including the gap after its reply is written and before it is spoken.
 * A phase is held for at least `MIN_PHASE_MS`, so events arriving close together do not make the
 * glow flicker.
 */
export class VoicePresence {
  phase: OnCallPhase = READY;

  private since: number;
  private wanted: OnCallPhase = READY;
  private wantedSince: number;
  private spokenTurn: string | undefined;
  private writtenTurn: string | undefined;
  private writtenAt: number;

  constructor(now: number) {
    this.since = now;
    this.wantedSince = now;
    this.writtenAt = now;
  }

  /**
   * Moves on to `now`. `turn` is the latest turn said on the call, if any: what was written
   * before it is left out, so only what is said on the call moves the glow.
   */
  step(input: {
    now: number;
    agentAudible: boolean;
    personSpeaking: boolean;
    state: SessionActivity["kind"];
    skills: readonly string[];
    turn: Turn | undefined;
  }): OnCallPhase {
    const { now, agentAudible, personSpeaking, state, skills, turn } = input;
    if (turn?.speaker === "agent" && turn.id !== this.writtenTurn) {
      this.writtenTurn = turn.id;
      this.writtenAt = now;
    }
    if (agentAudible && turn?.speaker === "agent") {
      this.spokenTurn = turn.id;
    }

    let target: OnCallPhase;
    if (agentAudible) {
      target = { kind: "speaking" };
    } else if (personSpeaking || state === "listening") {
      target = { kind: "listening" };
    } else if (state === "working") {
      target = { kind: "working", skills };
    } else if (state === "responding") {
      target = { kind: "thinking" };
    } else if (turn && turn.speaker !== "agent") {
      // Heard, and nothing written back yet.
      target = { kind: "thinking" };
    } else if (turn && turn.id !== this.spokenTurn && now - this.writtenAt < AWAIT_VOICE_MS) {
      // Written, and not spoken yet: the voice is still on its way.
      target = { kind: "thinking" };
    } else {
      target = READY;
    }

    if (!samePhase(target, this.wanted)) {
      this.wanted = target;
      this.wantedSince = now;
    }
    const settle = this.wanted.kind === "ready" ? READY_SETTLE_MS : SETTLE_MS;
    if (!samePhase(this.wanted, this.phase) && now - this.since >= MIN_PHASE_MS && now - this.wantedSince >= settle) {
      this.phase = this.wanted;
      this.since = now;
    }
    return this.phase;
  }
}

/** Whether two phases show the same: the same kind, and for `working`, the same skills. */
export function samePhase(a: VoicePhase, b: VoicePhase): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "working" && b.kind === "working") {
    return a.skills.join("\n") === b.skills.join("\n");
  }
  return true;
}

/**
 * What is being said on a call, as a caption: `text` a sentence at a time, `isPerson` for the
 * person's own words, and `isVisible` while it is said and a moment after.
 */
export interface VoiceCaption {
  readonly text: string;
  readonly isPerson: boolean;
  readonly isVisible: boolean;
}

/** About how fast the agent speaks, in characters a second. */
const PACE = 15;
/** How long a caption stays up once nothing new is being said, in milliseconds. */
const LINGER = 2_500;
/** How long the agent has to be quiet, with its reply written, for the reply to be over. */
const FINISHED = 1_500;

/**
 * Closed captions for a spoken conversation: what is being said, a sentence at a time, gone a
 * moment after the talking stops: the Swift SDK's `VoiceCaptionTracker`.
 *
 * The agent's reply is written before it is spoken, so its words are revealed at the pace of its
 * voice, counting the time its audio is heard, rather than as they arrive. What the person said
 * appears once it has been transcribed.
 */
export class VoiceCaptionTracker {
  caption: VoiceCaption | undefined;

  private turnId: string | undefined;
  private spoken = 0;
  private lastAudible = Number.NEGATIVE_INFINITY;
  private lastChange = Number.NEGATIVE_INFINITY;

  /** Moves the captions on by `elapsed` milliseconds, at `now`, and returns the caption shown. */
  update(input: {
    turn: Turn | undefined;
    agentIsAudible: boolean;
    agentIsAnswering: boolean;
    now: number;
    elapsed: number;
  }): VoiceCaption | undefined {
    const { turn, agentIsAudible, agentIsAnswering, now, elapsed } = input;
    let next: { text: string; isPerson: boolean } | undefined;
    if (turn?.speaker === "agent") {
      if (turn.id !== this.turnId) {
        this.turnId = turn.id;
        this.spoken = 0;
      }
      if (agentIsAudible) {
        this.spoken += elapsed;
        this.lastAudible = now;
      }
      // Once the agent has stopped for good, whatever the pacing has not reached yet is shown,
      // so a reply never ends half captioned.
      const length = [...turn.text].length;
      const isOver = this.spoken > 0 && !agentIsAnswering && now - this.lastAudible > FINISHED;
      const count = isOver ? length : Math.min(length, Math.floor((this.spoken / 1000) * PACE));
      const sentence = sentenceIn(turn.text, count);
      next = sentence ? { text: sentence, isPerson: false } : undefined;
    } else if (turn) {
      const sentence = sentenceIn(turn.text, [...turn.text].length);
      next = sentence ? { text: sentence, isPerson: true } : undefined;
    }
    const changed = next !== undefined && (next.text !== this.caption?.text || next.isPerson !== this.caption.isPerson);
    if (changed) {
      this.lastChange = now;
    }
    const shown = changed ? next : this.caption;
    if (!shown) {
      return undefined;
    }
    const isVisible = agentIsAudible || now - this.lastChange < LINGER;
    if (changed || isVisible !== this.caption?.isVisible) {
      this.caption = Object.freeze({ text: shown.text, isPerson: shown.isPerson, isVisible });
    }
    return this.caption;
  }
}

/**
 * The sentence being said once the first `count` characters of `text` have been: whole words
 * only, starting after the last sentence that has ended.
 */
export function sentenceIn(text: string, count: number): string {
  const characters = [...text];
  let said = characters.slice(0, count).join("");
  if (count < characters.length) {
    // Hold back a word until all of it has been said.
    const space = said.search(/\s\S*$/);
    said = space >= 0 ? said.slice(0, space) : "";
  }
  let start = 0;
  for (let index = 0; index < said.length - 1; index++) {
    const character = said[index]!;
    if ((".!?".includes(character) || character === "\n") && /\s/.test(said[index + 1]!)) {
      start = index + 1;
    }
  }
  return said.slice(start).trim();
}

/**
 * Whether one side of the call is talking, and how loud, from its audio level as it flows: the
 * gate of the Swift and Kotlin SDKs' `VoiceMeter`.
 *
 * The call's own speaking flags change a few times a second, too coarse to move with the words.
 * The level is read on each tick instead, so a visualization swells on each syllable and settles
 * in each pause. This adds when a voice counts as talking, and when it has stopped.
 */
export class VoiceMeter {
  /** How long a voice counts as talking after it was last heard, so pauses read as pauses. */
  private static readonly HOLD_MS = 600;

  private lastAudible = Number.NEGATIVE_INFINITY;
  private stretchStart = Number.NEGATIVE_INFINITY;

  /**
   * @param audible The level, from 0 to 1, below which the voice counts as silent.
   * @param onset How long the voice has to be heard, in milliseconds, before it counts as talking.
   */
  constructor(
    private readonly audible: number,
    private readonly onset = 0,
  ) {}

  /** The voice's `level` at `now`, from 0 to 1, or undefined when it is not talking. */
  read(level: number | null, now: number): number | undefined {
    if (level === null) {
      return undefined;
    }
    if (level > this.audible) {
      if (now - this.lastAudible >= VoiceMeter.HOLD_MS) {
        this.stretchStart = now;
      }
      this.lastAudible = now;
    }
    if (now - this.lastAudible >= VoiceMeter.HOLD_MS || this.lastAudible - this.stretchStart < this.onset) {
      return undefined;
    }
    return level;
  }
}

/** Below this RMS the signal is treated as room noise. */
const NOISE_FLOOR = 0.01;
/** Maps the RMS of speech at a normal distance (about 0.05 to 0.2) across most of 0 to 1. */
const GAIN = 5;

/** The RMS of a block of 8-bit time-domain samples centred on 128, from 0 to 1. */
export const rootMeanSquare = (samples: Uint8Array): number => {
  if (!samples.length) return 0;
  let sum = 0;
  for (let i = 0; i < samples.length; i++) {
    const value = (samples[i]! - 128) / 128;
    sum += value * value;
  }
  return Math.sqrt(sum / samples.length);
};

/** An RMS as a level from 0 to 1, with room noise cut and speech spread across the range. */
export const levelFromRms = (rms: number): number => Math.min(Math.max((rms - NOISE_FLOOR) * GAIN, 0), 1);

type AudioContextConstructor = new () => AudioContext;

const audioContextClass = (): AudioContextConstructor | undefined => {
  if (typeof window === "undefined") return undefined;
  return window.AudioContext ?? (window as Window & { webkitAudioContext?: AudioContextConstructor }).webkitAudioContext;
};

/**
 * The live level of a `MediaStream`'s audio, from 0 to 1, read when asked: a microphone, or a
 * remote participant's track. Without Web Audio, or a stream with no audio, `read` is null.
 * `stop` tears the audio graph down and leaves the stream's tracks running.
 */
export class AudioLevel {
  private readonly context: AudioContext | undefined;
  private readonly source: MediaStreamAudioSourceNode | undefined;
  private readonly analyser: AnalyserNode | undefined;
  private readonly samples: Uint8Array<ArrayBuffer> | undefined;

  constructor(stream: MediaStream | undefined) {
    const Context = audioContextClass();
    if (!stream || !Context || !stream.getAudioTracks().length) {
      return;
    }
    // A browser can refuse another context, or a track it may not read: the level is then
    // unknown, as without Web Audio, rather than an error thrown at whoever followed the call.
    let context: AudioContext | undefined;
    try {
      context = new Context();
      const source = context.createMediaStreamSource(stream);
      const analyser = context.createAnalyser();
      // About 43 ms at 48 kHz: a few pitch periods of a voice, so the level holds steady on a
      // vowel instead of jittering with each period, as a shorter window would.
      analyser.fftSize = 2048;
      source.connect(analyser);
      this.context = context;
      this.source = source;
      this.analyser = analyser;
      this.samples = new Uint8Array(analyser.fftSize);
    } catch {
      context?.close().catch(() => undefined);
      return;
    }
    // A context made outside a user gesture can start suspended.
    if (context.state === "suspended") context.resume?.().catch(() => undefined);
  }

  read(): number | null {
    if (!this.analyser || !this.samples) return null;
    this.analyser.getByteTimeDomainData(this.samples);
    return levelFromRms(rootMeanSquare(this.samples));
  }

  stop(): void {
    this.source?.disconnect();
    this.analyser?.disconnect();
    if (this.context && this.context.state !== "closed") this.context.close().catch(() => undefined);
  }
}
