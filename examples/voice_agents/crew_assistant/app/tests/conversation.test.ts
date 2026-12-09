import type { AIMessage, AIToolCall, MessagePart } from '@stream-io/stream-agents/chat';

import { Conversation, showsAgentReply, withTitles } from '../agent/conversation';
import { EARLIER, FakeChannel, router, settle, until } from './fakes';

jest.mock('../agent/agents', () => ({ crewBackend: async () => ({}) }));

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

    conversation.state.createResponse("I'm not feeling well and need to call out.");
    await until(() => asked.length > 0);
    expect(asked).toEqual([undefined]);
  });

  it('names a new conversation to the drawer once it is asked something, and keeps it on leaving', async () => {
    const { deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    open();

    conversation.state.createResponse('What are the uniform rules?');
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
    conversation.state.createResponse('The fryer shows E-41');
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
    conversation.state.createResponse('What are the uniform rules?');
    await until(() => sessions[0]?.asked.length === 1);

    sessions[0]!.drop();
    conversation.state.open();
    await until(() => asked.length === 2);
    await until(() => shown(conversation).session === (sessions[1] as unknown));

    expect(asked).toEqual([undefined, 'new-1']);
    // The same conversation, so the drawer is told of it once.
    expect(started).toEqual(['new-1']);
  });

  it('asks with a voice memo and no words, which names a new conversation', async () => {
    const { deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    open();

    const memo = { url: 'https://cdn.example.com/memo.aac' };
    conversation.state.createResponse('', { audio: memo });
    await until(() => sessions[0]?.asked.length === 1);

    // The router hears the memo and answers it as a question.
    expect(sessions[0]?.asked[0]).toEqual({
      options: expect.objectContaining({ audio: memo }),
      text: '',
    });
    expect(started).toEqual(['new-1']);
  });

  it('names a conversation opened about an event once the backend has it, and keeps it on leaving', async () => {
    const { deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    const opening = conversation.open();
    open();
    const session = await opening;
    // Open, but nothing has used it yet.
    expect(started).toEqual([]);

    conversation.use(session.id);
    conversation.leave();
    await until(() => sessions[0]!.detached > 0);
    await settle();

    expect(started).toEqual(['new-1']);
    expect(sessions[0]?.deleted).toBe(0);
  });

  it('deletes the session opened for an event the backend never took', async () => {
    const { deps, open, sessions } = router();
    const started: string[] = [];
    const conversation = conversationWith(undefined, deps, (id) => started.push(id));
    const opening = conversation.open();
    open();
    await opening;

    conversation.leave();
    await until(() => sessions[0]?.deleted === 1);
    expect(started).toEqual([]);
  });

  it("says why a session couldn't be opened, rather than wait for it", async () => {
    const deps = {
      open: () => Promise.reject(new Error('The router is down')),
      signIn: async () => true,
    };
    const conversation = conversationWith(undefined, deps, () => undefined);
    await expect(conversation.open()).rejects.toThrow('The router is down');
  });

  it('gives each conversation a key of its own, so the screen shows another one afresh', () => {
    const { deps } = router();
    const first = conversationWith(undefined, deps, () => undefined);
    const second = conversationWith(undefined, deps, () => undefined);
    expect(first.key).not.toBe(second.key);
  });
});

const message = (fields: Partial<AIMessage>): AIMessage => ({
  attachments: [],
  branch: undefined,
  createdAt: undefined,
  id: 'm1',
  isGenerating: false,
  isPending: false,
  parts: [],
  resentFrom: undefined,
  responseId: undefined,
  role: 'assistant',
  text: '',
  ...fields,
});

describe('showsAgentReply', () => {
  it('hides a reply the router created empty until something is written into it', () => {
    expect(showsAgentReply(message({ isGenerating: true }))).toBe(false);
    expect(showsAgentReply(message({ isGenerating: true, text: 'Hi' }))).toBe(true);
    const thinking: MessagePart = {
      durationMs: undefined,
      id: 'r1',
      isStreaming: true,
      summary: undefined,
      text: '',
      type: 'reasoning',
    };
    expect(showsAgentReply(message({ isGenerating: true, parts: [thinking] }))).toBe(true);
    expect(showsAgentReply(message({}))).toBe(true);
    expect(showsAgentReply(message({ role: 'user', text: 'Hi' }))).toBe(false);
  });
});

describe('withTitles', () => {
  const step = (name: string, title: string): MessagePart => ({
    call: {
      approval: undefined,
      authorization: undefined,
      detail: undefined,
      durationMs: undefined,
      executor: 'server',
      id: 'c1',
      name,
      startedAt: undefined,
      status: 'completed',
      title,
    } as AIToolCall,
    type: 'tool',
  });
  const text: MessagePart = { text: 'Hi', type: 'text' };
  const titleOf = (part: MessagePart | undefined) => (part?.type === 'tool' ? part.call.title : undefined);

  it("titles a backend tool's step, which the router titles from its name", () => {
    const titled = withTitles([text, step('search_handbook', 'Search handbook')]);
    expect(titleOf(titled[1])).toBe('Searching the handbook');
    expect(titled[0]).toBe(text);
    // A name with a server's prefix, which the router titles with its underscores as spaces.
    expect(titleOf(withTitles([step('calcom__call_tool', 'Calcom call tool')])[0])).toBe(
      'Using your Cal.com',
    );
  });

  it('leaves the steps alone when nothing needs a title', () => {
    const own = [text, step('search_handbook', 'Looking it up')];
    expect(withTitles(own)).toBe(own);
    const unknown = [step('not_a_crew_tool', 'Not a crew tool')];
    expect(withTitles(unknown)).toBe(unknown);
  });
});
