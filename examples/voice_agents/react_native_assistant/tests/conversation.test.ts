import { Conversation } from '../agent/conversation';
import { EARLIER, FakeChannel, router, settle, until } from './fakes';

/** The conversations a test made, left after it. */
const made: Conversation[] = [];

afterEach(() => {
  for (const conversation of made.splice(0)) conversation.leave();
});

const conversationWith = (...args: ConstructorParameters<typeof Conversation>) => {
  const conversation = new Conversation(...args);
  made.push(conversation);
  return conversation;
};

const shown = (conversation: Conversation) => conversation.state.state.getLatestValue();

describe('Conversation', () => {
  it('opens no session for a new conversation until it is asked something', async () => {
    const { asked, deps, open } = router();
    const conversation = conversationWith(undefined, deps, () => undefined);
    open();
    await settle();
    expect(asked).toEqual([]);

    conversation.state.createResponse('Plan a weekend in Lisbon');
    await until(() => asked.length > 0);
    expect(asked).toEqual([undefined]);
  });

  it('names a new conversation to the drawer once it is asked something, and keeps it on leaving', async () => {
    const { deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    open();

    conversation.state.createResponse('Plan a weekend in Lisbon');
    await until(() => sessions[0]?.asked.length === 1);
    conversation.leave();
    await until(() => sessions[0]!.detached > 0);

    expect(started).toEqual(['new-1']);
    // Let go of, not ended: the conversation goes on for the person's other devices.
    expect(sessions[0]?.closed).toBe(0);
    await settle();
    expect(sessions[0]?.deleted).toBe(0);
  });

  it('asks nothing and leaves nothing behind when the person leaves before a new session is created', async () => {
    const { deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    conversation.state.createResponse('Remind me to call mum at 6pm');
    await settle();

    conversation.leave();
    open();
    await until(() => sessions[0]?.deleted === 1);
    await settle();

    // Never an empty conversation in the drawer: the question went nowhere, so its session goes too.
    expect(sessions[0]?.asked).toEqual([]);
    expect(started).toEqual([]);
  });

  it('shows a conversation from the drawer, never names it again, and keeps it on leaving', async () => {
    const { asked, deps, open, sessions } = router(new FakeChannel(EARLIER));
    const started: string[] = [];
    const conversation = conversationWith('session-1', deps, (id) => started.push(id));
    // Carried on at once, and its channel read before its socket opens.
    await until(() => shown(conversation).messages.length === 2);
    expect(asked).toEqual(['session-1']);
    open();
    await until(() => shown(conversation).connection.kind === 'ready');

    conversation.leave();
    await until(() => sessions[0]!.detached > 0);
    await settle();

    expect(started).toEqual([]);
    expect(sessions[0]?.deleted).toBe(0);
    expect(sessions[0]?.closed).toBe(0);
  });

  it("carries a new conversation's session on once its socket dropped, rather than starting another", async () => {
    const { asked, deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    open();
    conversation.state.createResponse('Plan a weekend in Lisbon');
    await until(() => sessions[0]?.asked.length === 1);

    sessions[0]!.drop();
    conversation.state.open();
    await until(() => asked.length === 2);
    await until(() => shown(conversation).session === (sessions[1] as unknown));

    expect(asked).toEqual([undefined, 'new-1']);
    // The same conversation, so the drawer is told of it once.
    expect(started).toEqual(['new-1']);
  });

  it('gives each conversation a key of its own, so the screen shows another one afresh', () => {
    const { deps } = router();
    const first = conversationWith(undefined, deps, () => undefined);
    const second = conversationWith(undefined, deps, () => undefined);
    expect(first.key).not.toBe(second.key);
  });
});
