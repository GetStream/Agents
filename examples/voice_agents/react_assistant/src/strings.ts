import type { AgentStrings } from "@stream-io/stream-agents-react";

/** The words of Stream's views that name the assistant, which here is Juno rather than "the agent". */
export const JUNO_STRINGS: Partial<AgentStrings> = {
  composerPlaceholder: "Ask Juno",
  agentCantHear: "Juno can't hear you right now: speech recognition isn't working.",
  agentCantAnswer: "Juno can't answer right now: its model isn't working.",
  agentCantSpeak: "Juno can't speak right now: its voice isn't working.",
  agentFailed: "Something went wrong on Juno's side.",
};
