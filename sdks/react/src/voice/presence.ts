import type { VoicePhase } from "@stream-io/stream-agents/video";

import type { AgentStrings } from "../strings.js";
import type { VoiceAgentState } from "./types.js";

/** What the glow is showing, in words. Nothing while there is no call, or it failed. */
export function phaseLabel(phase: VoicePhase, strings: AgentStrings): string {
  switch (phase.kind) {
    case "idle":
    case "failed":
      return "";
    case "connecting":
      return strings.voiceConnecting;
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
    case "idle":
    case "failed":
    case "ready":
      return "idle";
    case "connecting":
      return "connecting";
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
