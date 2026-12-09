import type { ChatOption } from '@stream-io/stream-agents-react-native';

/** Asks with more time to reason. */
export const THINK_HARDER: ChatOption = {
  description: 'More time to reason before answering',
  id: 'think_harder',
  reasoningEffort: 'high',
  shortTitle: 'Think',
  title: 'Think harder',
};

export const chatOptions = [THINK_HARDER];

/** Starters for an empty conversation. */
export const STARTERS = [
  "What's on my calendar today?",
  'Remind me to call mum at 6pm',
  'Plan a weekend in Lisbon',
  'What should I cook tonight?',
];
