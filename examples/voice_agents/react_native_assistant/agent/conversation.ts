import type { StateStore } from '@stream-io/state-store';
import type { AgentChat, AgentChatState } from '@stream-io/stream-agents/chat';
import type { LocalMessage } from 'stream-chat';

/** A written conversation with the agent, over the messages of the channel it is kept in. */
export type Chat = AgentChat<LocalMessage>;

export type ChatState = AgentChatState<LocalMessage>;

/** The chat's state for `useStateStore`: a `StateStore` from `@stream-io/state-store`, as the AI components' is. */
export const chatStore = (chat: Chat): StateStore<ChatState> => chat.state;

let keys = 0;
const chatKeys = new WeakMap<Chat, string>();

/** Tells a conversation apart from the one shown before it, for a React key. */
export const keyOf = (chat: Chat) => {
  let key = chatKeys.get(chat);
  if (!key) {
    key = `chat-${++keys}`;
    chatKeys.set(chat, key);
  }
  return key;
};

/** A reply the agent wrote. */
export const isAgentReply = (message: LocalMessage) => message.custom?.ai_generated === true;

/**
 * Calls `used` when a new conversation is used, such as asked something: the router lists it from
 * then on. A first question that never reached the router has its session deleted, and the next
 * one creates another, which is listed in its turn. A conversation carried on is listed already,
 * and isn't waited for. Returns a function that stops waiting.
 */
export const whenUsed = (chat: Chat, used: () => void) => {
  if (chat.id !== undefined) return () => {};
  let listed: string | undefined;
  return chat.state.subscribeWithSelector(
    ({ isUsed, session }) => ({ isUsed, session }),
    ({ isUsed, session }) => {
      // By id: a session reopened after a drop is a new object for the same conversation.
      if (!isUsed || !session || session.id === listed) return;
      listed = session.id;
      used();
    },
  );
};
