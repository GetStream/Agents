import { createContext, type ReactNode, useContext, useMemo } from "react";

/**
 * Every word the views show, in English: the counterpart of `L10n` in iOS's `StreamAgentsUI`.
 * A string that takes a value is a function of it. Pass the ones to change, in any language, to
 * `AgentStringsProvider`.
 */
export const defaultAgentStrings = {
  // The session.
  emptyStateTitle: "How can I help?",
  emptyStateMessage: "Ask anything to start the conversation.",
  connecting: "Connecting…",
  connectionFailedTitle: "Couldn't connect",
  offlineTitle: "You're offline",
  offlineMessage: "Check your connection and try again.",
  offlineBanner: "You're offline. Messages will send when you're back.",
  retry: "Retry",
  dismiss: "Dismiss",
  loadingOlderMessages: "Loading older messages",
  scrollToLatest: "Scroll to latest",
  suggestions: "Suggestions",

  // The composer.
  composerPlaceholder: "Ask anything",
  composerInput: "Message",
  send: "Send",
  stopGenerating: "Stop",
  addAttachments: "Add attachments",
  photos: "Photos",
  removeAttachment: (name: string) => `Remove ${name}`,
  unknownFileName: "Unknown file name",
  startDictation: "Start dictation",
  stopDictation: "Stop dictation",
  speechRecognitionDenied: "Speech recognition isn't allowed. Check the browser's permissions.",
  recognizerUnavailable: "Speech recognition isn't available in this browser.",
  chatOptions: "Chat options",
  removeChatOption: (title: string) => `Remove ${title}`,
  thinkHarder: "Think harder",
  thinkHarderDescription: "Takes longer, for a more thorough answer.",
  editing: "Editing",
  cancelEditing: "Cancel editing",

  // Messages.
  image: "Image",
  imageLink: (description: string) => `Image: ${description}`,
  file: "File",
  copy: "Copy",
  copied: "Copied",
  share: "Share",
  regenerate: "Regenerate",
  ratePositive: "Good response",
  rateNegative: "Bad response",
  edit: "Edit",
  editMessage: "Edit message",
  save: "Save",
  cancel: "Cancel",
  previousVersion: "Previous version",
  nextVersion: "Next version",
  versionOf: (index: number, count: number) => `Version ${index} of ${count}`,
  replyActions: "Reply actions",
  search: "Search",
  close: "Close",
  sources: "Sources",
  chartLoading: "Loading chart…",
  chart: (series: readonly string[]) => (series.length ? `Chart: ${series.join(", ")}` : "Chart"),

  // Reasoning.
  thinking: "Thinking…",
  thinkingFor: (duration: string) => `Thinking… ${duration}`,
  thought: "Thought",
  thoughtFor: (duration: string) => `Thought for ${duration}`,
  thoughtProcess: "Thought process",

  // Tool calls.
  toolCallAwaitingApproval: "Waiting for approval",
  toolCallAwaitingAuthorization: "Waiting for you to sign in",
  toolCallFailed: "Didn't complete",
  toolCallCancelled: "Cancelled",
  toolCallDeclined: "Declined",
  allow: "Allow",
  dontAllow: "Don't Allow",
  answerNotSent: "Your answer couldn't be sent. Try again.",
  connect: "Connect",
  connectingAccount: "Connecting…",
  notNow: "Not now",
  connectedTo: (provider: string) => `Connected to ${provider}`,
  notConnected: "Not connected",
  signInExpired: "This sign-in has expired.",
  signInDidntComplete: "The sign-in didn't complete.",
  signInCouldntOpen: "The sign-in couldn't be opened. Try again.",
  tryAgain: "Try again",

  // Voice.
  voiceAgent: (state: string) => `Voice agent: ${state}`,
  voiceConnecting: "Connecting",
  voiceReady: "Ready",
  voiceListening: "Listening",
  voiceThinking: "Thinking",
  voiceSpeaking: "Speaking",
  voiceWorkingOn: (skills: readonly string[]) => `Working on ${skills.join(" and ")}`,
  talk: "Talk",
  startVoiceCall: "Start voice call",
  retryVoiceCall: "Retry voice call",
  muteMicrophone: "Mute microphone",
  unmuteMicrophone: "Unmute microphone",
  hangUp: "Hang up",
  agentCantHear: "The agent can't hear you right now: speech recognition isn't working.",
  agentCantAnswer: "The agent can't answer right now: its model isn't working.",
  agentCantSpeak: "The agent can't speak right now: its voice isn't working.",
  agentFailed: "Something went wrong on the agent's side.",
};

/** The words the views show: `defaultAgentStrings`, or an app's own. */
export type AgentStrings = {
  readonly [Key in keyof typeof defaultAgentStrings]: (typeof defaultAgentStrings)[Key];
};

const AgentStringsContext = createContext<AgentStrings>(defaultAgentStrings);

export type AgentStringsProviderProps = {
  /** The strings to change. The rest stay those of the nearest provider, else English. */
  strings: Partial<AgentStrings>;
  children?: ReactNode;
};

/**
 * Changes the words the views inside it show, such as to another language:
 *
 * ```tsx
 * <AgentStringsProvider strings={{ send: "Envoyer", thinkingFor: (d) => `Réflexion… ${d}` }}>
 *   <AgentSessionView state={state} />
 * </AgentStringsProvider>
 * ```
 */
export const AgentStringsProvider = ({ children, strings }: AgentStringsProviderProps) => {
  const outer = useContext(AgentStringsContext);
  const merged = useMemo(() => ({ ...outer, ...strings }), [outer, strings]);
  return <AgentStringsContext.Provider value={merged}>{children}</AgentStringsContext.Provider>;
};

/** The words the views show here, for a view of the app's own beside them. */
export const useAgentStrings = (): AgentStrings => useContext(AgentStringsContext);
