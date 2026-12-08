import type { SessionActivity, Turn } from "@stream-io/stream-agents";

import type { AgentStrings } from "../strings.js";
import type { VoiceAgentState } from "./types.js";

/** What the agent is doing on a call, as `VoiceView` shows it. */
export type VoicePhase =
  | { readonly kind: "ready" }
  | { readonly kind: "listening" }
  | { readonly kind: "thinking" }
  | { readonly kind: "working"; readonly skills: readonly string[] }
  | { readonly kind: "speaking" };

/** The least time a phase is shown before the glow moves on. */
const MIN_PHASE_MS = 400;
/** How long a new phase has to hold before it is shown. */
const SETTLE_MS = 150;
/** How long the line has to stay quiet before the glow goes back to ready. */
const READY_SETTLE_MS = 800;
/** How long a written reply waits for its voice before the glow stops thinking. */
const AWAIT_VOICE_MS = 10_000;

const READY: VoicePhase = { kind: "ready" };

/**
 * Who is talking and what the agent is doing, a phase at a time, as the Android app works it out:
 * a port of the React assistant's `Presence`.
 *
 * The agent speaking comes from its audio, since a reply is written before it is spoken. The
 * person speaking comes from the call, which marks them speaking from the audio it sends after
 * echo cancellation. From the moment the person has been heard until the agent's voice starts,
 * the agent is thinking, including the gap after its reply is written and before it is spoken.
 * A phase is held for at least `MIN_PHASE_MS`, so events arriving close together do not make the
 * glow flicker.
 */
export class VoicePresence {
  phase: VoicePhase = READY;

  private since: number;
  private wanted: VoicePhase = READY;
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
  }): VoicePhase {
    const { now, agentAudible, personSpeaking, state, skills, turn } = input;
    if (turn?.speaker === "agent" && turn.id !== this.writtenTurn) {
      this.writtenTurn = turn.id;
      this.writtenAt = now;
    }
    if (agentAudible && turn?.speaker === "agent") {
      this.spokenTurn = turn.id;
    }

    let target: VoicePhase;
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
    if (
      !samePhase(this.wanted, this.phase) &&
      now - this.since >= MIN_PHASE_MS &&
      now - this.wantedSince >= settle
    ) {
      this.phase = this.wanted;
      this.since = now;
    }
    return this.phase;
  }
}

function samePhase(a: VoicePhase, b: VoicePhase): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "working" && b.kind === "working") {
    return a.skills.join("\n") === b.skills.join("\n");
  }
  return true;
}

/** What the glow is showing, in words. */
export function phaseLabel(phase: VoicePhase, strings: AgentStrings): string {
  switch (phase.kind) {
    case "ready":
      return strings.voiceReady;
    case "listening":
      return strings.voiceListening;
    case "thinking":
      return strings.voiceThinking;
    case "working":
      return strings.voiceWorkingOn(phase.skills.map((skill) => skill.replaceAll("_", " ")));
    case "speaking":
      return strings.voiceSpeaking;
  }
}

/** The motion of a visualization for `phase`. */
export function visualizationState(phase: VoicePhase): VoiceAgentState {
  switch (phase.kind) {
    case "ready":
      return "idle";
    case "listening":
      return "listening";
    case "thinking":
    case "working":
      return "thinking";
    case "speaking":
      return "speaking";
  }
}

/** A failure of the agent's as the person needs to hear it, by the part of the agent that failed. */
export function troubleText(context: string, strings: AgentStrings): string {
  switch (context) {
    case "stt":
      return strings.agentCantHear;
    case "llm":
    case "sts":
      return strings.agentCantAnswer;
    case "tts":
      return strings.agentCantSpeak;
    default:
      return strings.agentFailed;
  }
}
