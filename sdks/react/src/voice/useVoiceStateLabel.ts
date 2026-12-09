import { useAgentStrings } from "../strings.js";
import type { VoiceAgentState } from "./types.js";

/** The accessible name of a voice visualization: "Voice agent" and what it is doing. */
export const useVoiceStateLabel = (state: VoiceAgentState) => {
  const strings = useAgentStrings();
  const labels: Record<VoiceAgentState, string> = {
    connecting: strings.voiceConnecting,
    idle: strings.voiceReady,
    listening: strings.voiceListening,
    speaking: strings.voiceSpeaking,
    thinking: strings.voiceThinking,
  };
  return strings.voiceAgent(labels[state]);
};
