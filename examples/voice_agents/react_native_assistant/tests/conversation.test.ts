import { StateStore } from '@stream-io/state-store';
import type { LocalMessage } from 'stream-chat';

import { type Chat, isAgentReply, keyOf, whenUsed } from '../agent/conversation';

const chatWith = (id?: string) =>
  ({ id, state: new StateStore<{ isUsed: boolean; session: object | undefined }>({ isUsed: false, session: undefined }) }) as unknown as Chat;

/** A session, as far as telling one conversation from another goes. */
const s1 = { id: 's1' } as never;
const s2 = { id: 's2' } as never;
const s3 = { id: 's3' } as never;

const message = (fields: Partial<LocalMessage>) => ({ id: 'm1', ...fields }) as LocalMessage;

describe('isAgentReply', () => {
  it('reads ai_generated from custom, where stream-chat 10 keeps it', () => {
    expect(isAgentReply(message({ custom: { ai_generated: true } }))).toBe(true);
    expect(isAgentReply(message({ custom: {} }))).toBe(false);
    expect(isAgentReply(message({ ai_generated: true } as Partial<LocalMessage>))).toBe(false);
  });
});

describe('keyOf', () => {
  it('keeps one key per conversation', () => {
    const first = chatWith();
    const second = chatWith();
    expect(keyOf(first)).toBe(keyOf(first));
    expect(keyOf(first)).not.toBe(keyOf(second));
  });
});

describe('whenUsed', () => {
  it('tells once per session a new conversation is used in', () => {
    const chat = chatWith();
    const used = jest.fn();
    const stop = whenUsed(chat, used);
    expect(used).not.toHaveBeenCalled();

    chat.state.partialNext({ isUsed: true, session: s1 });
    chat.state.partialNext({ isUsed: true, session: s1 });
    expect(used).toHaveBeenCalledTimes(1);

    // A first question that never reached the router is asked again in a new session.
    chat.state.partialNext({ isUsed: false, session: undefined });
    chat.state.partialNext({ isUsed: true, session: s2 });
    expect(used).toHaveBeenCalledTimes(2);

    // The same conversation reopened after a drop: a new object, the same id, already listed.
    chat.state.partialNext({ isUsed: true, session: { id: 's2' } as never });
    expect(used).toHaveBeenCalledTimes(2);

    stop();
    chat.state.partialNext({ isUsed: true, session: s3 });
    expect(used).toHaveBeenCalledTimes(2);
  });

  it("doesn't wait for a conversation carried on, which is listed already", () => {
    const chat = chatWith('s1');
    const used = jest.fn();
    whenUsed(chat, used);
    chat.state.partialNext({ isUsed: true, session: s1 });
    expect(used).not.toHaveBeenCalled();
  });
});
